package identity

import (
	"Cryon2/internal/domain"
	"testing"
)

func TestVersionClassificationNeverInfersOriginalFromSilenceOrExplicit(t *testing.T) {
	for _, test := range []struct {
		suffix string
		kind   domain.VersionKind
		rating domain.ContentRating
	}{
		{"", domain.VersionUnknown, domain.ContentUnknown}, {" (Original Version)", domain.VersionOriginal, domain.ContentUnknown}, {" (Explicit)", domain.VersionUnknown, domain.ContentExplicit},
		{" (Clean Edit)", domain.VersionClean, domain.ContentClean}, {" (Censored Edit)", domain.VersionCensored, domain.ContentUnknown}, {" (Radio Edit)", domain.VersionRadioEdit, domain.ContentUnknown}, {" (Uncensored)", domain.VersionUncensored, domain.ContentUnknown},
		{" (Live at Wembley)", domain.VersionLive, domain.ContentUnknown}, {" (Club Remix)", domain.VersionRemix, domain.ContentUnknown}, {" (Acoustic)", domain.VersionAcoustic, domain.ContentUnknown}, {" (Remastered 2026)", domain.VersionRemaster, domain.ContentUnknown},
		{" (Instrumental)", domain.VersionInstrumental, domain.ContentUnknown}, {" (Sped Up)", domain.VersionSpedUp, domain.ContentUnknown}, {" (Slowed + Reverb)", domain.VersionSlowed, domain.ContentUnknown}, {" (Extended Mix)", domain.VersionOther, domain.ContentUnknown},
		{" (Some Album)", domain.VersionUnknown, domain.ContentUnknown}, {" Clean", domain.VersionUnknown, domain.ContentUnknown},
	} {
		t.Run(test.suffix, func(t *testing.T) {
			got := DescribeVersion(domain.Track{Title: "Song" + test.suffix})
			if got.Kind != test.kind || got.ContentRating != test.rating {
				t.Fatal(got)
			}
		})
	}
	v := DescribeVersion(domain.Track{Title: "Song", VersionInfo: domain.VersionInfo{ContentRating: domain.ContentExplicit}})
	if v.Kind != domain.VersionUnknown {
		t.Fatal(v)
	}
}
func TestWorkAlternativesPreservePhonogramAndRatingIdentity(t *testing.T) {
	original := domain.Track{Title: "Song (Original Version)", Artists: []string{"Artist"}, ISRC: "USAAA2600001", DurationMs: 180000}
	clean := original
	clean.Title = "Song (Clean Edit)"
	clean.ISRC = "USAAA2600002"
	censored := original
	censored.Title = "Song (Censored Edit)"
	censored.ISRC = "USAAA2600003"
	groups := GroupTracks([]domain.Track{original, clean, censored})
	if len(groups) != 3 {
		t.Fatal(groups)
	}
	ids := map[string]bool{}
	for _, g := range groups {
		ids[g.Track.ID] = true
		if g.Track.WorkID != WorkID(original) {
			t.Fatal("work relation lost", g)
		}
	}
	if len(ids) != 3 {
		t.Fatal("recording IDs collapsed")
	}
	if score, _ := MatchRecording(original, clean); score != 0 {
		t.Fatal("edits merged")
	}
	if !EditAlternative(clean, original) {
		t.Fatal("original cannot be found from edit")
	}
	other := original
	other.Title = "Song (Live)"
	if EditAlternative(original, other) {
		t.Fatal("live silently substitutes studio recording")
	}
	unknown := original
	unknown.Title = "Song"
	unknown.ISRC = "USAAA2600099"
	namesake := unknown
	namesake.ISRC = "USAAA2600098"
	if Equivalent(unknown, namesake) || EditAlternative(unknown, namesake) {
		t.Fatal("unknown namesakes merged")
	}
	explicit := domain.Track{Title: "Song", Artists: []string{"Artist"}, DurationMs: 180000, VersionInfo: domain.VersionInfo{ContentRating: domain.ContentExplicit}}
	noExplicit := explicit
	noExplicit.VersionInfo.ContentRating = domain.ContentClean
	gs := GroupTracks([]domain.Track{explicit, noExplicit})
	if len(gs) != 2 || gs[0].Track.ID == gs[1].Track.ID {
		t.Fatal("ratings share canonical recording", gs)
	}
}

func TestUnknownMetadataCannotOverwriteExplicitCleanConstraints(t *testing.T) {
	explicit := domain.Track{Title: "Song", Artists: []string{"Artist"}, DurationMs: 180000, VersionInfo: domain.VersionInfo{ContentRating: domain.ContentExplicit}}
	clean := explicit
	clean.VersionInfo.ContentRating = domain.ContentClean
	unknown := explicit
	unknown.VersionInfo = domain.VersionInfo{}
	rows := []domain.Track{explicit, clean, unknown}
	for _, order := range [][]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
		groups := GroupTracks([]domain.Track{rows[order[0]], rows[order[1]], rows[order[2]]})
		if len(groups) != 2 {
			t.Fatal("unknown bridged incompatible ratings", order, groups)
		}
		for _, g := range groups {
			for _, a := range g.Candidates {
				for _, b := range g.Candidates {
					if !Equivalent(a.Track, b.Track) {
						t.Fatal("incompatible recordings in one group", g)
					}
				}
			}
		}
	}
	index := &RecordingIndex{}
	index.Add(explicit)
	index.Add(clean)
	if !index.Contains(explicit) || !index.Contains(clean) || len(index.seen) != 2 {
		t.Fatal("version metadata lost from recording index")
	}
}
