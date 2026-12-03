package logs

import (
	"context"
	"net/netip"
	"sort"
	"sync"
	"time"

	"logdir/internal/core"
)

// A sender that sends to more than one gateway (a firewall with a log host at each site) is heard by a node of each of them, and what
// one site's collector has of it is not what another's has.  A search, tail or count made on a node that is at one of the sender's
// gateways takes the sender's messages only from the nodes that heard it on such a gateway: from Noida, the logs of a firewall that
// phx and noid both hear are noid's, not phx's (and not the two mixed).  When the node is at none of the sender's gateways every
// node's messages count, as before.

type ldSite struct {
	mu   sync.Mutex
	at   time.Time
	skip map[string][]string // node ("" this one, else the cluster address) -> senders it leaves out
}

const ldSiteTTL = 20 * time.Second

// gatewaysHere is the gateways this node runs: not paused, not removed from it.
func (s *LdService) gatewaysHere() map[int]bool {
	out := map[int]bool{}
	if s.sup == nil {
		return out
	}
	dc := s.sup.Config()
	if dc == nil {
		return out
	}
	self := core.LocalNodeID()
	for i := range dc.Groups {
		g := &dc.Groups[i]
		if g.Paused || g.PausedAll || dc.NodePaused || core.ContainsStr(g.ExcludedNodes, self) {
			continue
		}
		out[g.GroupID] = true
	}
	return out
}

// siteSkipsFor is the senders each node leaves out of the question m: none for a question that is not a search, a tail or a count,
// and none when the person named the nodes (node=).
func (s *LdService) siteSkipsFor(ctx context.Context, m ldQueryMsg) map[string][]string {
	if m.Op != "search" && m.Op != "tail" && m.Op != "stats" || m.Query.Node != "" {
		return nil
	}
	return s.siteSkips(ctx)
}

// siteSkips is kept for ldSiteTTL: it takes a round to the other nodes, and which gateway hears a sender does not change from one
// question to the next.
func (s *LdService) siteSkips(ctx context.Context) map[string][]string {
	s.site.mu.Lock()
	defer s.site.mu.Unlock()
	if s.site.skip != nil && time.Since(s.site.at) < ldSiteTTL {
		return s.site.skip
	}
	mine := s.gatewaysHere()
	skip := map[string][]string{}
	if len(mine) > 0 {
		st := s.fanEach(ctx, ldQueryMsg{Op: "senders"}, nil)
		var infos []ldSiteInfo
		for _, r := range st.reps {
			node := r.node
			if node == s.fanName() {
				node = ""
			}
			for _, e := range r.Senders {
				if a, err := netip.ParseAddr(e.Addr); err == nil {
					infos = append(infos, ldSiteInfo{node, a.Unmap().String(), e.Gateways})
				}
			}
		}
		skip = ldSiteSkips(infos, mine)
	}
	s.site.skip, s.site.at = skip, time.Now()
	return skip
}

type ldSiteInfo struct {
	node   string
	sender string
	gws    []int // the gateways the node heard it on
}

// ldSiteSkips decides, from what each node heard, who leaves which sender out for a node that runs the gateways mine.
func ldSiteSkips(infos []ldSiteInfo, mine map[int]bool) map[string][]string {
	all := map[string]map[int]bool{}
	for _, in := range infos {
		if all[in.sender] == nil {
			all[in.sender] = map[int]bool{}
		}
		for _, g := range in.gws {
			all[in.sender][g] = true
		}
	}
	skip := map[string][]string{}
	for _, in := range infos {
		gs := all[in.sender]
		if len(gs) < 2 || len(in.gws) == 0 {
			continue // one gateway hears it, or this node cannot say where it heard it: nothing to choose
		}
		anySite := false
		for g := range gs {
			if mine[g] {
				anySite = true
			}
		}
		if !anySite {
			continue
		}
		at := false
		for _, g := range in.gws {
			if mine[g] {
				at = true
			}
		}
		if !at {
			skip[in.node] = append(skip[in.node], in.sender)
		}
	}
	for n := range skip {
		sort.Strings(skip[n])
	}
	return skip
}
