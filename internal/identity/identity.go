// Package identity groups source-specific tracks into canonical musical works
// and ranks their playback candidates according to explicit user preferences.
package identity

import (
	"crypto/sha1"
	"fmt"
	"sort"
	"strings"
	"unicode"

	"Cryon2/internal/domain"
)

// Preferences define deterministic candidate selection without requiring a
// network call or a recommendation model.
type Preferences struct {
	DisabledSources map[domain.ServiceID]bool
	Versions        *VersionPreferences
	PreferLocal     bool
	PreferExplicit  bool
	OfficialOnly    bool
	SourcePriority  map[domain.ServiceID]int
}

// Group represents one canonical work and all source-specific playback choices.
type Group struct {
	Track      domain.CanonicalTrack      `json:"track"`
	Candidates []domain.PlaybackCandidate `json:"candidates"`
}

// GroupTracks deduplicates equivalent source tracks using normalized artist,
// title and a conservative duration tolerance. It intentionally keeps uncertain
// matches separate rather than merging different recordings.
func GroupTracks(tracks []domain.Track) []Group {
	type entry struct {
		track     domain.Track
		keys      []string
		order     string
		signature string
	}
	entries := make([]entry, 0, len(tracks))
	for _, t := range tracks {
		keys := RecordingKeys(t)
		// Complete identities anchor a group before incomplete uploader metadata.
		complete := "1"
		if t.ISRC != "" {
			complete = "0"
		}
		variantOrder := "0"
		if recordingVariant(recordingPresentation(t).Title) != "" || detectVersion(recordingPresentation(t).Title) == domain.VersionExplicit {
			variantOrder = "1"
		}
		signature := signatureFromKeys(t, keys)
		entries = append(entries, entry{t, keys, variantOrder + presentationOrder(t) + complete + "|" + signature + "|" + string(t.Service) + ":" + t.ID, signature})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].order < entries[j].order })
	groups := make([]Group, 0, len(tracks))
	byWork := map[string][]int{}
	constraints := []map[string]domain.Track{}
	for _, e := range entries {
		possible := map[int]bool{}
		for _, key := range e.keys {
			for _, i := range byWork[key] {
				possible[i] = true
			}
		}
		matched := -1
		for i := range possible {
			compatible := true
			for _, known := range constraints[i] {
				if !Equivalent(known, e.track) {
					compatible = false
					break
				}
			}
			if compatible && (matched < 0 || i < matched) {
				matched = i
			}
		}
		c := candidateFor(e.track)
		if matched < 0 {
			canonical := canonicalFor(e.track)
			matched = len(groups)
			c.CanonicalTrackID = canonical.ID
			groups = append(groups, Group{Track: canonical, Candidates: []domain.PlaybackCandidate{}})
			constraints = append(constraints, map[string]domain.Track{})
		}
		c.CanonicalTrackID = groups[matched].Track.ID
		c.IdentityConfidence = 1
		delta := groups[matched].Track.DurationMs - e.track.DurationMs
		if delta < 0 {
			delta = -delta
		}
		if groups[matched].Track.DurationMs <= 0 || e.track.DurationMs <= 0 {
			c.IdentityConfidence = .85
		} else {
			c.IdentityConfidence = 1 - float64(delta)/80000
		}
		groups[matched].Candidates = append(groups[matched].Candidates, c)
		constraints[matched][e.signature] = e.track
		for _, key := range e.keys {
			indexes := byWork[key]
			present := false
			for _, i := range indexes {
				if i == matched {
					present = true
					break
				}
			}
			if !present {
				byWork[key] = append(indexes, matched)
			}
		}
	}
	return groups
}

func presentationOrder(t domain.Track) string {
	for _, sep := range []string{" - ", " – ", " — "} {
		if strings.Contains(t.Title, sep) {
			return "1"
		}
	}
	return "0"
}

// RankCandidates returns available candidates in selection order. The returned
// candidates include a user-visible SelectionReason for diagnostics and UI.
func RankCandidates(candidates []domain.PlaybackCandidate, preferences Preferences) []domain.PlaybackCandidate {
	out := make([]domain.PlaybackCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		if preferences.DisabledSources[candidate.Track.Service] {
			continue
		}
		if preferences.Versions != nil && !VersionAllowed(candidate.Track, *preferences.Versions) {
			continue
		}
		if !candidate.Availability {
			continue
		}
		if preferences.OfficialOnly && !candidate.Official {
			continue
		}
		candidate.SourcePriority += preferences.SourcePriority[candidate.Track.Service]
		candidate.SelectionReason = selectionReason(candidate, preferences)
		out = append(out, candidate)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if preferences.Versions != nil {
			a, b := VersionPriority(out[i].Track, *preferences.Versions), VersionPriority(out[j].Track, *preferences.Versions)
			if a != b {
				return a > b
			}
		}
		return candidateScore(out[i], preferences) > candidateScore(out[j], preferences)
	})
	return out
}

func canonicalFor(track domain.Track) domain.CanonicalTrack {
	artist := firstArtist(track)
	normalizedArtist := Normalize(artist)
	normalizedTitle := Normalize(track.Title)
	seed := normalizedArtist + "|" + normalizedTitle
	// Same titles with incompatible lengths or release variants must not share
	// a canonical ID even when they were conservatively kept in separate groups.
	seed += fmt.Sprintf("|%s|%s|%d|%s|%s", recordingVariant(track.Title), Normalize(track.Album), track.DurationMs, Normalize(track.ISRC), strings.ToLower(strings.TrimSpace(track.RecordingMBID)))
	v := DescribeVersion(track)
	seed += fmt.Sprintf("|%s|%s", v.Kind, v.ContentRating)
	sum := sha1.Sum([]byte(seed))
	return domain.CanonicalTrack{
		WorkID: WorkID(track), VersionInfo: DescribeVersion(track),
		ID:                 fmt.Sprintf("trk_%x", sum[:8]),
		Title:              track.Title,
		NormalizedTitle:    normalizedTitle,
		Artist:             artist,
		NormalizedArtist:   normalizedArtist,
		Album:              track.Album,
		ISRC:               track.ISRC,
		RecordingMBID:      track.RecordingMBID,
		ArtistMBIDs:        append([]string(nil), track.ArtistMBIDs...),
		ReleaseMBID:        track.ReleaseMBID,
		ReleaseGroupMBID:   track.ReleaseGroupMBID,
		DurationMs:         track.DurationMs,
		ArtworkURL:         track.ArtworkURL,
		IdentityConfidence: 1,
		MetadataSource:     track.Service,
	}
}

func candidateFor(track domain.Track) domain.PlaybackCandidate {
	return domain.PlaybackCandidate{
		ID:                 string(track.Service) + ":" + track.ID,
		Track:              track,
		IdentityConfidence: 1,
		Version:            DescribeVersion(track).Kind,
		Explicit:           DescribeVersion(track).ContentRating == domain.ContentExplicit,
		Availability:       track.PlayableKind != domain.PlayableExternal,
		Official:           track.Service != domain.ServiceSoundCloud,
	}
}

func sameWork(canonical domain.CanonicalTrack, track domain.Track) bool {
	anchor := domain.Track{Title: canonical.Title, Artists: []string{canonical.Artist}, Album: canonical.Album, DurationMs: canonical.DurationMs, ISRC: canonical.ISRC, RecordingMBID: canonical.RecordingMBID, ArtistMBIDs: canonical.ArtistMBIDs}
	score, _ := MatchRecording(anchor, track)
	return score > 0
}

func confidence(canonical domain.CanonicalTrack, track domain.Track) float64 {
	if !sameWork(canonical, track) {
		return 0
	}
	if canonical.DurationMs <= 0 || track.DurationMs <= 0 {
		return 0.85
	}
	delta := canonical.DurationMs - track.DurationMs
	if delta < 0 {
		delta = -delta
	}
	return 1 - float64(delta)/80_000
}

func candidateScore(candidate domain.PlaybackCandidate, preferences Preferences) float64 {
	score := candidate.IdentityConfidence*100 + float64(candidate.SourcePriority)
	if candidate.Version == domain.VersionOriginal {
		score += 12
	}
	if candidate.Version == domain.VersionLive || candidate.Version == domain.VersionCover {
		score -= 25
	}
	if preferences.PreferLocal && candidate.Track.Service == domain.ServiceLocal {
		score += 30
	}
	if preferences.PreferExplicit && candidate.Explicit {
		score += 15
	}
	if candidate.Official {
		score += 5
	}
	return score
}

func selectionReason(candidate domain.PlaybackCandidate, preferences Preferences) string {
	if preferences.Versions != nil {
		return VersionSelectionReason(candidate.Track)
	}
	if preferences.PreferLocal && candidate.Track.Service == domain.ServiceLocal {
		return "Выбрана локальная версия по настройке"
	}
	if preferences.PreferExplicit && candidate.Explicit {
		return "Выбрана explicit-версия по настройке"
	}
	if candidate.Version == domain.VersionOriginal || candidate.Version == domain.VersionUnknown {
		return "Выбрана наиболее точная доступная версия"
	}
	return "Выбрана доступная версия с лучшим совпадением"
}

func detectVersion(title string) domain.VersionKind {
	normalized := Normalize(title)
	switch {
	case strings.Contains(normalized, "live"):
		return domain.VersionLive
	case strings.Contains(normalized, "cover"):
		return domain.VersionCover
	case strings.Contains(normalized, "remaster") || strings.Contains(normalized, "remastered"):
		return domain.VersionRemaster
	case strings.Contains(normalized, "remix"):
		return domain.VersionRemix
	case strings.Contains(normalized, "explicit"):
		return domain.VersionExplicit
	case strings.Contains(normalized, "clean"):
		return domain.VersionClean
	default:
		return domain.VersionUnknown
	}
}

func firstArtist(track domain.Track) string {
	if len(track.Artists) == 0 {
		return ""
	}
	return track.Artists[0]
}

// Normalize creates a stable comparison key while preserving all letters and
// digits, including Cyrillic. Featured-artist suffixes and punctuation do not
// change canonical identity.
func Normalize(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if index := strings.Index(value, " feat."); index >= 0 {
		value = value[:index]
	}
	if index := strings.Index(value, " ft."); index >= 0 {
		value = value[:index]
	}
	for _, suffix := range []string{"official audio", "official video", "audio only", "lyrics video"} {
		value = strings.ReplaceAll(value, suffix, "")
	}
	var out strings.Builder
	lastSpace := false
	for _, r := range value {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			out.WriteRune(r)
			lastSpace = false
			continue
		}
		if !lastSpace {
			out.WriteByte(' ')
			lastSpace = true
		}
	}
	return strings.TrimSpace(out.String())
}
