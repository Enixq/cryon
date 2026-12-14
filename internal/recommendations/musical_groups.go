package recommendations

import (
	"Cryon2/internal/domain"
	"Cryon2/internal/identity"
	"fmt"
	"sort"
)

// Group membership/canonical anchors are independent of arrival order. A DJ
// selector's musical order, however, must survive subsequent playback choice.
func musicalGroups(tracks []domain.Track) []identity.Group {
	key := func(t domain.Track) string {
		return fmt.Sprintf("%s:%s:%s:%d:%s", t.Service, t.ID, trackKey(t), t.DurationMs, t.ISRC)
	}
	order := map[string]int{}
	for n, t := range tracks {
		if _, ok := order[key(t)]; !ok {
			order[key(t)] = n
		}
	}
	groups := identity.GroupTracks(tracks)
	rank := func(g identity.Group) int {
		n := len(tracks)
		for _, v := range g.Candidates {
			n = min(n, order[key(v.Track)])
		}
		return n
	}
	sort.SliceStable(groups, func(i, j int) bool { return rank(groups[i]) < rank(groups[j]) })
	return groups
}
