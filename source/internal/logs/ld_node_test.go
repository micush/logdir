package logs

import (
	"context"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"

	"logdir/internal/core"
)

// node= on the Logs page: a node answers a search, tail or count only when it is the node asked for (its host name, * wildcards,
// case ignored); another node answers with nothing.
func TestLdNodeFilterLocal(t *testing.T) {
	self := core.SelfHost()
	st := NewLdStore(t.TempDir(), self)
	st.Load()
	s := &LdService{Store: st, dns: newLdDNS(), BySender: map[netip.Addr]*LdSender{}, RefusedAt: map[netip.Addr]time.Time{}, ExpDNS: map[string][]netip.Prefix{}}
	s.TestCfg.Store(&core.LogsConfig{Enabled: true})
	src := netip.MustParseAddr("10.9.9.9")
	s.ExpNets = []LdSenderNet{{P: netip.PrefixFrom(src, 32), Name: "sw1"}}
	now := time.Now()
	for i := range 3 {
		s.Handle(src, netip.Addr{}, "udp", []byte("<14>sw1 app: hello "+string(rune('a'+i))), now)
	}
	q := func(node string) core.LdQuery {
		return core.LdQuery{From: now.Add(-time.Hour).UnixMilli(), To: now.Add(time.Minute).UnixMilli(), MinSev: -1, Limit: 100, Node: node}
	}
	for _, c := range []struct {
		node string
		want int
	}{{"", 3}, {self, 3}, {strings.ToUpper(self), 3}, {self[:1] + "*", 3}, {"no-such-node", 0}, {"*-nowhere", 0}} {
		for _, op := range []string{"search", "tail", "stats"} {
			r, ok := s.local(context.Background(), ldQueryMsg{Op: op, Query: q(c.node)})
			if !ok {
				t.Fatalf("%s node=%q: refused", op, c.node)
			}
			n := 0
			switch {
			case r.Answer != nil:
				n = len(r.Answer.Msgs)
			case r.Stats != nil:
				n = int(r.Stats.Total)
			}
			if n != c.want {
				t.Errorf("%s node=%q: %d messages, want %d", op, c.node, n, c.want)
			}
		}
	}
}

// The node that asked drops what a node too old to know node= sent back anyway, by the name in its answer or the address it was
// asked at; an empty answer (a newer node that is not the one) stays.
func TestLdNodeFilterMerge(t *testing.T) {
	s := &LdService{}
	ans := func(node string) *ldQueryReply {
		return &ldQueryReply{Answer: &LdAnswer{Node: node, Msgs: []core.LdMsg{{Msg: "x"}}}}
	}
	cases := []struct {
		pat, addr string
		r         *ldQueryReply
		want      bool
	}{
		{"log2", "10.0.0.2:11155", ans("log2"), true},
		{"LOG*", "10.0.0.2:11155", ans("log2"), true},
		{"log2", "10.0.0.3:11155", ans("log3"), false},
		{"10.0.0.3", "10.0.0.3:11155", ans("log3"), true},
		{"10.0.0.3:11155", "10.0.0.3:11155", ans("log3"), true},
		{"log2", "10.0.0.3:11155", &ldQueryReply{Stats: &LdStatsAnswer{Node: "log3", Total: 5}}, false},
		{"log2", "10.0.0.3:11155", &ldQueryReply{}, true},
	}
	for _, c := range cases {
		if got := s.replyForNode(c.pat, c.addr, c.r); got != c.want {
			t.Errorf("node=%s from %s: kept %v, want %v", c.pat, c.addr, got, c.want)
		}
	}
}

// node= is checked where it comes in: the search API and a saved search.
func TestLdNodeFilterInput(t *testing.T) {
	s := &LdService{}
	for _, c := range []struct {
		v  string
		ok bool
	}{{"log2", true}, {"log*", true}, {"10.0.0.2:11155", true}, {"[2001:db8::1]:11155", true}, {"a b", false}, {"x;rm", false}, {strings.Repeat("a", 256), false}} {
		q, err := s.ParseLdQuery(url.Values{"node": {c.v}})
		if (err == nil) != c.ok || (c.ok && q.Node != c.v) {
			t.Errorf("node=%q: %+v %v", c.v, q.Node, err)
		}
		saved := core.LogSavedCfg{Name: "n", Node: c.v}
		if (saved.Validate() == nil) != c.ok {
			t.Errorf("saved node=%q: %v", c.v, saved.Validate())
		}
	}
}
