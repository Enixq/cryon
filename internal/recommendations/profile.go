package recommendations

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"Cryon2/internal/domain"
	"Cryon2/internal/identity"
	"Cryon2/internal/intelligence"
)

// Profile is a request snapshot. Building it once avoids SQL and JSON decoding
// inside the per-candidate ranking loop. No network enrichment is required.
type Profile struct {
	Snapshot         *TasteSnapshot     `json:"snapshot,omitempty"`
	Artists          map[string]float64 `json:"artists"`
	Tags             map[string]float64 `json:"tags"`
	Albums           map[string]float64 `json:"albums"`
	Session          map[string]float64 `json:"session"`
	SessionTags      map[string]float64 `json:"sessionTags"`
	NegativeArtists  map[string]float64 `json:"negativeArtists"`
	NegativeTags     map[string]float64 `json:"negativeTags"`
	ExplicitArtists  map[string]float64 `json:"explicitArtists"`
	RecentArtists    map[string]float64 `json:"recentArtists"`
	Confidence       float64            `json:"confidence"`
	Evidence         int                `json:"evidence"`
	Warnings         []string           `json:"warnings"`
	playedRecordings map[string]map[string]timedRecording
	ratings          feedback
	knownIndex       *identity.RecordingIndex
	blockedIndex     *identity.RecordingIndex
	cooldownIndex    *identity.RecordingIndex
	known            map[string]bool
	knownRecordings  map[string]bool
	played           map[string]int64
	exposed          map[string]int64
	blockedTracks    map[string]bool
	blockedArtists   map[string]bool
	feedback         map[string]float64
	library          []domain.Track
	seeds            []string
	seedWeights      map[string]float64
	seedTracks       []domain.Track
}

func unit(v float64) float64 { return math.Max(0, math.Min(1, v)) }
func albumKey(t domain.Track) string {
	return identity.Normalize(firstTrackArtist(t)) + "|" + identity.Normalize(t.Album)
}
func firstTrackArtist(t domain.Track) string {
	if len(t.Artists) > 0 {
		return t.Artists[0]
	}
	return ""
}
func normalizeProfile(m map[string]float64) {
	peak := 3.0
	for _, v := range m {
		peak = math.Max(peak, v)
	}
	if peak == 0 {
		return
	}
	for k, v := range m {
		m[k] = unit(v / peak)
	}
}

func (e *Engine) CollectionProfile(ctx context.Context, now time.Time) Profile {
	v2 := e.v2Enabled(ctx)
	observations := []tasteObservation{}
	adapterFeedback := []tasteObservation{}
	observe := func(track domain.Track, weight, recent, session float64) {
		if v2 {
			observations = append(observations, tasteObservation{Track: track, Weight: weight, Recent: recent, Session: session})
		}
	}
	p := Profile{Artists: map[string]float64{}, Tags: map[string]float64{}, Albums: map[string]float64{}, Session: map[string]float64{}, SessionTags: map[string]float64{}, NegativeArtists: map[string]float64{}, NegativeTags: map[string]float64{}, known: map[string]bool{}, played: map[string]int64{}, exposed: map[string]int64{}, blockedTracks: map[string]bool{}, blockedArtists: map[string]bool{}, feedback: map[string]float64{}}
	p.playedRecordings = map[string]map[string]timedRecording{}
	p.knownIndex = &identity.RecordingIndex{}
	p.blockedIndex = &identity.RecordingIndex{}
	p.cooldownIndex = &identity.RecordingIndex{}
	p.ExplicitArtists = map[string]float64{}
	p.RecentArtists = map[string]float64{}
	p.seedWeights = map[string]float64{}
	fb := e.loadFeedback(ctx)
	p.ratings = fb
	for _, r := range fb.Records {
		if r.Score < 0 {
			p.blockedIndex.Add(r.Track)
		}
	}
	var reactions []struct {
		Event intelligence.FeedbackEvent `json:"event"`
		Track intelligence.TrackSummary  `json:"track"`
	}
	raw, _, err := e.storeSetting(ctx, "intelligence.private.reactions")
	if err != nil {
		p.Warnings = append(p.Warnings, "behavior_unavailable")
	}
	if raw != "" && json.Unmarshal([]byte(raw), &reactions) != nil {
		p.Warnings = append(p.Warnings, "behavior_invalid")
	}
	intents := []domain.Track{}
	intentEvents := map[string]intelligence.FeedbackEvent{}
	for i, r := range reactions {
		if r.Event.At.After(now) || r.Event.At.IsZero() {
			continue
		}
		if r.Event.Kind != intelligence.FeedbackDislike && r.Event.Kind != intelligence.FeedbackLike && r.Event.Kind != intelligence.FeedbackUnlike && r.Event.Kind != intelligence.FeedbackFavoriteAdded {
			continue
		}
		id := fmt.Sprint(i)
		intents = append(intents, domain.Track{ID: id, Title: r.Track.Title, Artists: r.Track.Artists, ISRC: r.Track.ISRC, DurationMs: r.Track.DurationMS})
		intentEvents[id] = r.Event
	}
	for _, group := range identity.GroupTracks(intents) {
		var latest intelligence.FeedbackEvent
		var recording domain.Track
		for _, c := range group.Candidates {
			event := intentEvents[c.Track.ID]
			if event.At.After(latest.At) {
				latest = event
				recording = c.Track
			}
		}
		if latest.Kind == intelligence.FeedbackDislike {
			p.blockedIndex.Add(recording)
		}
	}
	display := map[string]string{}
	evidence := map[string]bool{}
	add := func(t domain.Track, weight float64, session bool) {
		if weight <= 0 || p.blockedIndex.Contains(t) || recordingFeedbackScore(fb, t) < 0 {
			return
		}
		if !session {
			p.seedWeights[trackKey(t)] += weight
		}
		for _, a := range t.Artists {
			k := identity.Normalize(a)
			if k == "" {
				continue
			}
			display[k] = a
			if session {
				p.Session[k] += weight
			} else {
				p.Artists[k] += weight
				p.known[k] = true
			}
		}
		for tag, v := range djTagVector(append([]string{t.Genre}, t.Tags...)) {
			if session {
				p.SessionTags[tag] += weight * v
			} else {
				p.Tags[tag] += weight * v
			}
		}
		if !session && t.Album != "" {
			p.Albums[albumKey(t)] += weight
		}
	}
	if e.favFn != nil {
		rows, err := e.favFn(ctx)
		if err != nil {
			p.Warnings = append(p.Warnings, "favorites_unavailable")
		}
		for _, t := range rows {
			observe(t, .65, 0, 0)
			add(t, 3, false)
			for _, a := range t.Artists {
				p.ExplicitArtists[identity.Normalize(a)] += 3
			}
			evidence[trackKey(t)] = true
			p.library = append(p.library, t)
			p.remember(t)
		}
	}
	if e.histFn != nil {
		rows, err := e.histFn(ctx, 10000)
		if err != nil {
			p.Warnings = append(p.Warnings, "history_unavailable")
		}
		counts := map[string]int{}
		for _, row := range rows {
			t := row.Track
			k := trackKey(t)
			age := now.Sub(time.UnixMilli(row.PlayedAtMs))
			if row.PlayedAtMs <= 0 || age < 0 || age > 730*24*time.Hour {
				continue
			}
			if age <= 48*time.Hour && row.State != "displayed" && row.State != "queued" && row.State != "generated" && row.State != "delivered" {
				p.cooldownIndex.Add(t)
			}
			if v2 {
				weight := listeningUtility(row)
				observe(t, weight*math.Exp2(-age.Hours()/(180*24)), math.Max(0, weight)*math.Exp2(-age.Hours()/(7*24)), math.Max(0, weight)*math.Exp2(-age.Hours()/2))
			}
			if row.PlayedAtMs > p.played[k] {
				p.played[k] = row.PlayedAtMs
			}
			p.remember(t)
			signature := fmt.Sprintf("%s|%s|%d", trackKey(t), t.ISRC, t.DurationMs)
			for _, key := range identity.RecordingKeys(t) {
				if p.playedRecordings[key] == nil {
					p.playedRecordings[key] = map[string]timedRecording{}
				}
				if previous := p.playedRecordings[key][signature]; previous.at < row.PlayedAtMs {
					p.playedRecordings[key][signature] = timedRecording{t, row.PlayedAtMs}
				}
			}
			// A start is weak evidence. Saturate repeats so a loop cannot own the profile.
			// Measured starts/seeks/errors are not taste evidence. Legacy history
			// retains its old weak weight; actual qualified listening is stronger.
			if row.EventID != "" && !row.Qualified {
				continue
			}
			counts[k]++
			if counts[k] > 5 {
				continue
			}
			w := .25 * math.Exp2(-age.Hours()/(180*24)) / math.Sqrt(float64(counts[k]))
			if row.Qualified {
				w *= 3
			}
			add(t, w, false)
			if counts[k] > 1 {
				evidence[k] = true
			}
			if age < 30*24*time.Hour {
				for _, a := range t.Artists {
					p.RecentArtists[identity.Normalize(a)] += w
				}
			}
			p.remember(t)
			if age < 2*time.Hour {
				add(t, w*.25, true)
			}
			if len(p.library) < 2000 {
				p.library = append(p.library, t)
				p.remember(t)
			}
		}
	}
	if e.plFn != nil && e.plTracksFn != nil {
		lists, err := e.plFn(ctx)
		if err != nil {
			p.Warnings = append(p.Warnings, "playlists_unavailable")
		}
		seen := map[string]bool{}
		for _, list := range lists[:min(len(lists), 20)] {
			rows, err := e.plTracksFn(ctx, list.ID)
			if err != nil {
				p.Warnings = append(p.Warnings, "playlist_tracks_unavailable")
				continue
			}
			for _, t := range rows {
				if !seen[trackKey(t)] {
					observe(t, .25, 0, 0)
					add(t, 2, false)
					seen[trackKey(t)] = true
					evidence[trackKey(t)] = true
					p.library = append(p.library, t)
					p.remember(t)
				}
			}
		}
	}
	if e.localFn != nil {
		rows, err := e.localFn(ctx)
		if err != nil {
			p.Warnings = append(p.Warnings, "local_library_unavailable")
		}
		counts := map[string]int{}
		for _, r := range rows {
			t := domain.Track{ID: r.ID, Service: domain.ServiceLocal, Title: r.Title, Artists: r.Artists, Album: r.Album, PlayableKind: domain.PlayableStream}
			p.library = append(p.library, t)
			p.remember(t)
			k := identity.Normalize(firstTrackArtist(t))
			counts[k]++
			if counts[k] <= 3 {
				evidence[trackKey(t)] = true
				add(t, .5, false)
			}
		}
	}
	covered := map[string]bool{}
	for _, r := range fb.Records {
		if v2 && r.Score != 0 {
			observation := tasteObservation{Track: r.Track, Weight: float64(r.Score)}
			adapterFeedback = append(adapterFeedback, observation)
			observe(r.Track, float64(r.Score), 0, 0)
		}
		covered[trackKey(r.Track)] = true
		if r.Score < 0 {
			p.blockedIndex.Add(r.Track)
		} else if r.Score > 0 {
			add(r.Track, 3*float64(r.Score), false)
			p.library = append(p.library, r.Track)
			p.remember(r.Track)
			evidence[trackKey(r.Track)] = true
		}
	}
	for k, v := range fb.Tracks {
		p.feedback[k] = float64(v)
		if v < 0 {
			if strings.HasSuffix(k, "|*") {
				p.blockedArtists[strings.TrimSuffix(k, "|*")] = true
			} else {
				p.blockedTracks[k] = true
				if !covered[k] {
					parts := strings.SplitN(k, "|", 2)
					if len(parts) == 2 {
						p.blockedIndex.Add(domain.Track{Artists: []string{parts[0]}, Title: parts[1]})
					}
				}
			}
		}
	}
	for name, v := range fb.Artists {
		k := identity.Normalize(name)
		if v > 0 {
			p.Artists[k] += 3 * float64(v)
			p.ExplicitArtists[k] += 3 * float64(v)
			p.known[k] = true
			display[k] = fb.Names[name]
			if display[k] == "" {
				display[k] = name
			}
		} else if v < 0 {
			p.NegativeArtists[k] += float64(-v)
			display[k] = name
		}
	}
	w := e.behaviorWeights(ctx)
	lastUnlike := map[string]time.Time{}
	for _, r := range reactions {
		if !r.Event.At.After(now) && r.Event.Kind == intelligence.FeedbackUnlike && r.Event.At.After(lastUnlike[trackKey(domain.Track{Title: r.Track.Title, Artists: r.Track.Artists})]) {
			lastUnlike[trackKey(domain.Track{Title: r.Track.Title, Artists: r.Track.Artists})] = r.Event.At
		}
	}
	ids := map[string]bool{}
	skipCounts := map[string]int{}
	negativeCounts := map[string]int{}
	negativeTagCounts := map[string]int{}
	for _, r := range reactions {
		age := now.Sub(r.Event.At)
		if ids[r.Event.ID] || r.Event.At.IsZero() || age < 0 || age > 730*24*time.Hour {
			continue
		}
		ids[r.Event.ID] = true
		t := domain.Track{Title: r.Track.Title, Artists: r.Track.Artists, Album: r.Track.Album, Tags: r.Track.Tags, ISRC: r.Track.ISRC, DurationMs: r.Track.DurationMS}
		if service, id, ok := strings.Cut(r.Track.ID, ":"); ok {
			t.Service, t.ID = domain.ServiceID(service), id
		}
		k := trackKey(t)
		signal := w.Signal(r.Event) * math.Exp2(-age.Hours()/(w.HalfLifeDays*24))
		if r.Event.Kind == intelligence.FeedbackLike && lastUnlike[k].After(r.Event.At) {
			signal = 0
		}
		if r.Event.Kind == intelligence.FeedbackSkip && r.Event.DurationMS > 0 && r.Event.PlayedMS < r.Event.DurationMS/4 {
			skipCounts[k]++
			if skipCounts[k] >= 3 {
				signal = -.15 * math.Exp2(-age.Hours()/(w.HalfLifeDays*24))
			}
		}
		if signal > 0 {
			add(t, signal, false)
			if t.Service != "" && t.ID != "" {
				p.library = append(p.library, t)
			}
			if r.Event.Kind == intelligence.FeedbackLike || r.Event.Kind == intelligence.FeedbackFavoriteAdded {
				for _, a := range t.Artists {
					p.ExplicitArtists[identity.Normalize(a)] += signal
				}
			}
			if age < 30*24*time.Hour {
				for _, a := range t.Artists {
					p.RecentArtists[identity.Normalize(a)] += signal
				}
			}
			evidence[k] = true
			p.remember(t)
			if age < 2*time.Hour {
				add(t, signal, true)
			}
		}
		if signal < 0 {
			for _, a := range t.Artists {
				ak := identity.Normalize(a)
				negativeCounts[ak]++
				if r.Event.Kind == intelligence.FeedbackSkip {
					negativeCounts[ak] = max(negativeCounts[ak], skipCounts[k])
				}
				p.NegativeArtists[ak] += -signal
			}
			for tag, v := range djTagVector(t.Tags) {
				negativeTagCounts[tag]++
				p.NegativeTags[tag] += -signal * v
			}
		}
	}
	// Negative directions need repeated evidence; a single rejected track is not
	// a rejection of its entire genre or artist.
	for k := range p.NegativeArtists {
		if negativeCounts[k] < 3 && fb.Artists[feedbackArtistKey(display[k])] > -3 {
			delete(p.NegativeArtists, k)
		}
	}
	for tag, count := range negativeTagCounts {
		if count < 3 {
			delete(p.NegativeTags, tag)
		}
	}
	if raw, _, err := e.storeSetting(ctx, "reco.exposures"); err == nil {
		_ = json.Unmarshal([]byte(raw), &p.exposed)
		if p.exposed == nil {
			p.exposed = map[string]int64{}
		}
	}
	p.Evidence = len(evidence)
	p.knownRecordings = evidence
	// Ten distinct positives yield ~63% confidence; one event remains <10%.
	p.Confidence = 1 - math.Exp(-float64(p.Evidence)/10)
	for _, m := range []map[string]float64{p.Artists, p.Tags, p.Albums, p.Session, p.SessionTags, p.NegativeArtists, p.NegativeTags, p.ExplicitArtists, p.RecentArtists} {
		normalizeProfile(m)
	}
	keys := make([]string, 0, len(p.Artists))
	for k := range p.Artists {
		if p.Artists[k] > 0 {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		if p.Artists[keys[i]] == p.Artists[keys[j]] {
			return keys[i] < keys[j]
		}
		return p.Artists[keys[i]] > p.Artists[keys[j]]
	})
	for _, k := range keys {
		if p.blockedArtists[k] || p.Artists[k] <= p.NegativeArtists[k] {
			continue
		}
		name := display[k]
		if name == "" {
			name = k
		}
		p.seeds = append(p.seeds, name)
	}
	p.prepareSeeds()
	if v2 {
		eligible := observations[:0]
		for _, observation := range observations {
			if observation.Weight < 0 || (!p.recordingBlocked(observation.Track) && !trackArtistBlocked(observation.Track, p.blockedArtists)) {
				eligible = append(eligible, observation)
			}
		}
		p.Snapshot = buildTasteSnapshot(eligible)
		p.Snapshot.Adapter = e.preferenceAdapter(ctx, adapterFeedback)
		support := 0
		for _, interest := range p.Snapshot.Interests {
			support += interest.Support
		}
		p.Evidence = support
		p.Confidence = 1 - math.Exp(-float64(support)/10)
		if seeds := p.Snapshot.balancedSeeds(48); len(seeds) > 0 {
			p.seedTracks = seeds
			p.seeds = nil
			seen := map[string]bool{}
			for _, seed := range seeds {
				for _, artist := range seed.Artists {
					key := identity.Normalize(artist)
					if key != "" && !seen[key] {
						seen[key] = true
						p.seeds = append(p.seeds, artist)
					}
				}
			}
		}
	}
	return p
}

func (p Profile) SeedArtists(limit int) []string {
	return append([]string{}, p.seeds[:min(max(0, limit), len(p.seeds))]...)
}
