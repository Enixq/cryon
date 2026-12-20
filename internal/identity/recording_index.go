package identity

import (
	"Cryon2/internal/domain"
	"fmt"
	"sort"
	"strings"
)

// recordingPresentation supplies a possible uploader alias for indexing only.
// Pairwise matching must still verify the actual artist and recording variant.
func recordingPresentation(t domain.Track) domain.Track {
	for _, sep := range []string{" - ", " – ", " — "} {
		parts := strings.SplitN(t.Title, sep, 2)
		if len(parts) == 2 && artistName(parts[0]) != "" && recordingTitle(parts[1]) != "" {
			t.Title = parts[1]
			t.Artists = []string{parts[0]}
			break
		}
	}
	return t
}

// RecordingKeys only narrows lookup. A key match never establishes identity:
// ISRC, duration and recording variants still require Equivalent.
func RecordingKeys(t domain.Track) []string {
	keys := []string{}
	seen := map[string]bool{}
	if id := strings.ToLower(strings.TrimSpace(t.RecordingMBID)); id != "" {
		keys = append(keys, "recording_mbid:"+id)
		seen["recording_mbid:"+id] = true
	}
	// A parsed uploader title is a lookup alias, never proof that the actual
	// artist should be discarded (e.g. two artists both have "Song - Live").
	for _, presentation := range []domain.Track{t, recordingPresentation(t)} {
		title := recordingTitle(presentation.Title)
		for _, artist := range presentation.Artists {
			artist = artistName(artist)
			if artist == "" || title == "" {
				continue
			}
			key := artist + "|" + title + "|" + recordingVariant(presentation.Title)
			if !seen[key] {
				keys = append(keys, key)
				seen[key] = true
			}
		}
	}
	sort.Strings(keys)
	return keys
}

func recordingSignature(t domain.Track) string {
	return signatureFromKeys(t, RecordingKeys(t))
}

func signatureFromKeys(t domain.Track, keys []string) string {
	v := DescribeVersion(t)
	return fmt.Sprintf("%s|%s|%s|%d|%s|%s", strings.Join(keys, "\x00"), strings.ToUpper(strings.ReplaceAll(t.ISRC, "-", "")), strings.ToLower(strings.TrimSpace(t.RecordingMBID)), t.DurationMs, v.Kind, v.ContentRating)
}

func Equivalent(a, b domain.Track) bool { score, _ := MatchRecording(a, b); return score > 0 }

// WorkKeys identify one musical work while ignoring a recognized version
// suffix such as a remix label. They are used only to keep recommendation
// lists from showing the same work several times. RecordingKeys remains the
// stricter index for history, exclusions and playback-version matching.
func WorkKeys(t domain.Track) []string {
	title := workTitle(t.Title)
	if title == "" {
		return nil
	}
	keys := []string{}
	seen := map[string]bool{}
	for _, artist := range t.Artists {
		parts := strings.FieldsFunc(artist, func(r rune) bool {
			return r == ',' || r == ';' || r == '&'
		})
		for _, part := range parts {
			name := artistName(part)
			if name == "" {
				continue
			}
			key := name + "|" + title
			if !seen[key] {
				seen[key] = true
				keys = append(keys, key)
			}
		}
	}
	if len(keys) == 0 {
		keys = append(keys, "|"+title)
	}
	sort.Strings(keys)
	return keys
}

func WorkEquivalent(a, b domain.Track) bool {
	leftVersion, rightVersion := DescribeVersion(a), DescribeVersion(b)
	if leftVersion.ContentRating != domain.ContentUnknown && rightVersion.ContentRating != domain.ContentUnknown && leftVersion.ContentRating != rightVersion.ContentRating {
		return false
	}
	if leftVersion.Kind != rightVersion.Kind && !((leftVersion.Kind == domain.VersionOriginal && rightVersion.Kind == domain.VersionUnknown) || (rightVersion.Kind == domain.VersionOriginal && leftVersion.Kind == domain.VersionUnknown)) {
		return false
	}
	left := WorkKeys(a)
	right := map[string]bool{}
	for _, key := range WorkKeys(b) {
		right[key] = true
	}
	for _, key := range left {
		if right[key] {
			return true
		}
	}
	return false
}

type WorkIndex struct {
	byKey map[string][]domain.Track
}

func (i *WorkIndex) Add(t domain.Track) {
	if i.byKey == nil {
		i.byKey = map[string][]domain.Track{}
	}
	for _, key := range WorkKeys(t) {
		known := i.byKey[key]
		duplicate := false
		for _, row := range known {
			if WorkEquivalent(row, t) {
				duplicate = true
				break
			}
		}
		if !duplicate {
			i.byKey[key] = append(known, t)
		}
	}
}

func (i *WorkIndex) Contains(t domain.Track) bool {
	if i == nil || len(i.byKey) == 0 {
		return false
	}
	for _, key := range WorkKeys(t) {
		for _, known := range i.byKey[key] {
			if WorkEquivalent(known, t) {
				return true
			}
		}
	}
	return false
}

// RecordingIndex is a request-local lookup for history and explicit exclusions.
// Distinct work keys avoid scanning a large artist's entire catalogue.
type RecordingIndex struct {
	byWork map[string][]domain.Track
	seen   map[string]bool
}

func (i *RecordingIndex) Add(t domain.Track) {
	if i.byWork == nil {
		i.byWork = map[string][]domain.Track{}
		i.seen = map[string]bool{}
	}
	keys := RecordingKeys(t)
	sig := signatureFromKeys(t, keys)
	if i.seen[sig] {
		return
	}
	i.seen[sig] = true
	for _, key := range keys {
		i.byWork[key] = append(i.byWork[key], t)
	}
}
func (i *RecordingIndex) Contains(t domain.Track) bool {
	if i == nil || len(i.byWork) == 0 {
		return false
	}
	for _, key := range RecordingKeys(t) {
		for _, known := range i.byWork[key] {
			if Equivalent(known, t) {
				return true
			}
		}
	}
	return false
}
