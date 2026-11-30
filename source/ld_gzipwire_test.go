package main

import (
	"context"
	"net/netip"
	"strings"
	"testing"
	"time"

	"logdir/internal/cluster"
	"logdir/internal/core"
	"logdir/internal/logs"
)

// A search whose reply from the other node is big enough to go gzipped comes back whole: the cluster channel unpacks it.
func TestSearchWithAGzippedReply(t *testing.T) {
	a, b := newTNode(t, "A"), newTNode(t, "B")
	a.join2(t, b)
	a.sync()
	st := logs.NewLdStore(t.TempDir(), "n1")
	st.Load()
	svc := &logs.LdService{Store: st, BySender: map[netip.Addr]*logs.LdSender{}, RefusedAt: map[netip.Addr]time.Time{}, ExpDNS: map[string][]netip.Prefix{}, Cl: a.mg.cl}
	svc.TestCfg.Store(&core.LogsConfig{})
	svc.ExpNets = []logs.LdSenderNet{{P: netip.PrefixFrom(ldSrc, ldSrc.BitLen()), Name: "sw1"}}
	oldSvc := logs.LdSvc
	logs.LdSvc = svc // B answers from the same store (one process): every message comes back twice
	t.Cleanup(func() { logs.LdSvc = oldSvc; cluster.ClosePeerConns() })
	now := time.Now()
	pad := strings.Repeat("x", 120)
	for i := range 600 {
		svc.Handle(ldSrc, netip.Addr{}, "udp", []byte("<14>sw1 sshd: Failed password for root port "+string(rune('a'+i%26))+" "+pad), now.Add(-time.Duration(i)*time.Second))
	}
	q := core.LdQuery{From: now.Add(-time.Hour).UnixMilli(), To: now.Add(time.Minute).UnixMilli(), Q: "password", MinSev: -1, Limit: 1000}
	if err := q.Validate(); err != nil {
		t.Fatal(err)
	}
	res := svc.SearchEach(context.Background(), q, nil)
	if len(res.NodeErrors) != 0 {
		t.Fatalf("node errors: %+v", res.NodeErrors)
	}
	if len(res.Messages) != 1000 { // 600 here + 600 from B, the newest 1000
		t.Fatalf("%d messages, want 1000", len(res.Messages))
	}
}
