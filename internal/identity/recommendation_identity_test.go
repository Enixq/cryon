package identity

import (
	"Cryon2/internal/domain"
	"testing"
)

func TestRecordingGroupsRespectVersionsISRCAndDuration(t *testing.T) {
	base := domain.Track{ID: "a", Service: domain.ServiceYandex, Title: "Song", Artists: []string{"Artist"}, DurationMs: 180000, ISRC: "US-AAA-26-00001"}
	copy := base
	copy.ID = "b"
	copy.Service = domain.ServiceLocal
	copy.ISRC = "USAAA2600001"
	copy.DurationMs += 1000
	for _, variant := range []string{"Song (Live)", "Song (Remastered)", "Song (Remix)", "Song (Acoustic)"} {
		v := base
		v.Title = variant
		if len(GroupTracks([]domain.Track{base, v})) != 2 {
			t.Fatal("variant merged", variant)
		}
	}
	wrong := base
	wrong.ISRC = "USAAA2600002"
	if len(GroupTracks([]domain.Track{base, wrong})) != 2 {
		t.Fatal("different ISRC merged")
	}
	long := base
	long.ISRC = ""
	long.DurationMs = 250000
	groups := GroupTracks([]domain.Track{base, long})
	if len(groups) != 2 || groups[0].Track.ID == groups[1].Track.ID {
		t.Fatal("duration variants share identity", groups)
	}
	groups = GroupTracks([]domain.Track{base, copy})
	if len(groups) != 1 || len(groups[0].Candidates) != 2 {
		t.Fatal("equivalent recording lost alternatives", groups)
	}
	other := base
	other.Artists = []string{"Other"}
	if len(GroupTracks([]domain.Track{base, other})) != 2 {
		t.Fatal("same title other artist merged")
	}
}

func TestWorkEquivalentCollapsesRemixLabelsButKeepsArtistsSeparate(t *testing.T) {
	first := domain.Track{Title: "Ay (W2D Remix)", Artists: []string{"10AGE", "Ramil'"}}
	second := domain.Track{Title: "Ay (REMIX SANIMANY)", Artists: []string{"10AGE", "Ramil'"}}
	other := domain.Track{Title: "Ay (REMIX SANIMANY)", Artists: []string{"Другой артист"}}
	if !WorkEquivalent(first, second) {
		t.Fatal("разные названия одного ремикса должны считаться одним произведением")
	}
	if WorkEquivalent(first, other) {
		t.Fatal("одинаковое название у другого исполнителя не должно склеиваться")
	}
	index := &WorkIndex{}
	index.Add(first)
	if !index.Contains(second) {
		t.Fatal("WorkIndex не нашёл второй вариант произведения")
	}
}
