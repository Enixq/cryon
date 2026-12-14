package identity

import (
	"Cryon2/internal/domain"
	"fmt"
	"reflect"
	"testing"
)

func TestRegressionGroupingIndependentOfUploaderOrder(t *testing.T) {
	proper := domain.Track{ID: "p", Service: domain.ServiceYandex, Title: "Song", Artists: []string{"Artist"}, DurationMs: 180000, PlayableKind: domain.PlayableStream}
	uploaded := proper
	uploaded.ID = "u"
	uploaded.Service = domain.ServiceSoundCloud
	uploaded.Title = "Artist - Song"
	uploaded.Artists = []string{"Upload channel"}
	forward := GroupTracks([]domain.Track{proper, uploaded})
	reverse := GroupTracks([]domain.Track{uploaded, proper})
	t.Logf("proper-first=%d uploader-first=%d", len(forward), len(reverse))
	if len(forward) != 1 || len(reverse) != 1 {
		t.Error("equivalent recordings grouped differently depending on source order")
	}
}

func TestRecordingConstraintsAllPermutations(t *testing.T) {
	a := domain.Track{ID: "a", Title: "Song", Artists: []string{"Artist"}, DurationMs: 180000}
	b, c := a, a
	b.ID = "b"
	c.ID = "c"
	b.ISRC = "USAAA2600001"
	c.ISRC = "USAAA2600002"
	var expected []Group
	for _, order := range [][]domain.Track{{a, b, c}, {a, c, b}, {b, a, c}, {b, c, a}, {c, a, b}, {c, b, a}} {
		groups := GroupTracks(order)
		if len(groups) != 2 {
			t.Fatalf("incompatible recordings grouped: %+v", groups)
		}
		for _, g := range groups {
			for _, left := range g.Candidates {
				for _, right := range g.Candidates {
					if !Equivalent(left.Track, right.Track) {
						t.Fatal("incompatible group members", g)
					}
				}
			}
		}
		if expected == nil {
			expected = groups
		} else if !reflect.DeepEqual(expected, groups) {
			t.Fatal("permutation changed group membership/anchors")
		}
	}
}

func BenchmarkGroupTracksDistribution(b *testing.B) {
	for _, shape := range []string{"100_artists", "1_artist", "skewed", "incomplete_duplicates"} {
		b.Run(shape, func(b *testing.B) {
			tracks := make([]domain.Track, 600)
			for i := range tracks {
				artist := fmt.Sprintf("Artist %d", i%100)
				title := fmt.Sprintf("Song %d", i)
				duration := 180000
				if shape == "1_artist" || shape == "skewed" && i < 540 {
					artist = "Same"
				}
				if shape == "incomplete_duplicates" {
					artist = "Same"
					title = fmt.Sprintf("Song %d", i%20)
					duration = 0
					if i%2 == 0 {
						title = "Same - " + title
						artist = "Uploader"
					}
				}
				tracks[i] = domain.Track{ID: fmt.Sprint(i), Title: title, Artists: []string{artist}, DurationMs: duration}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				GroupTracks(tracks)
			}
		})
	}
}

func TestRegressionMissingISRCMustNotBridgeIncompatibleRecordings(t *testing.T) {
	a := domain.Track{ID: "a", Service: domain.ServiceLocal, Title: "Song", Artists: []string{"Artist"}, DurationMs: 180000, PlayableKind: domain.PlayableStream}
	b, c := a, a
	b.ID = "b"
	c.ID = "c"
	b.ISRC = "USAAA2600001"
	c.ISRC = "USAAA2600002"
	if score, _ := MatchRecording(b, c); score != 0 {
		t.Fatal("fixture ISRC mismatch ignored")
	}
	groups := GroupTracks([]domain.Track{a, b, c})
	t.Logf("groups=%d versionsInFirst=%d", len(groups), len(groups[0].Candidates))
	if len(groups) < 2 {
		t.Error("missing-ISRC anchor merged incompatible known ISRCs")
	}
}

func TestUploaderAliasCannotReplaceKnownDifferentArtists(t *testing.T) {
	a := domain.Track{Title: "Song - Live", Artists: []string{"First Artist"}, DurationMs: 180000}
	b := a
	b.Artists = []string{"Second Artist"}
	if Equivalent(a, b) || len(GroupTracks([]domain.Track{a, b})) != 2 {
		t.Fatal("parsed title replaced actual artists")
	}
	uploaded := a
	uploaded.Title = "First Artist - Song - Live"
	uploaded.Artists = []string{"Upload channel"}
	if !Equivalent(a, uploaded) || len(GroupTracks([]domain.Track{uploaded, a})) != 1 {
		t.Fatal("legitimate uploader representation lost")
	}
}
