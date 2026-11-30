package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"logdir/internal/cluster"
)

// A question that only reads is asked once more when the link drops it early (a connection reset, a handshake lost): Call fails
// where CallRetry gets the answer.  An answer from the peer, even a refusal, is not asked again, nor is a call with no time left.
func TestCallRetryOnALostConnection(t *testing.T) {
	defer cluster.SetCallRetryWait(10 * time.Millisecond)()
	a, b := newTNode(t, "A"), newTNode(t, "B")
	b.join(a)
	b.sync()
	ask := func(retry bool, px *lossyProxy, path string, timeout time.Duration) error {
		var out map[string]any
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		if retry {
			return b.mg.cl.CallRetry(ctx, a.via(px.addr), "GET", path, nil, &out, timeout)
		}
		return b.mg.cl.Call(ctx, a.via(px.addr), "GET", path, nil, &out, timeout)
	}
	firstCut := func(i int64) int64 { // the first connection is cut before a byte comes back; the next ones go through
		if i == 0 {
			return 0
		}
		return -1
	}
	px := newLossyProxy(t, a.addr, firstCut)
	if err := ask(false, px, "/cluster/status", 10*time.Second); err == nil {
		t.Fatal("Call through a link that drops the first connection: no error (the test link is not lossy)")
	}
	px = newLossyProxy(t, a.addr, firstCut)
	if err := ask(true, px, "/cluster/status", 10*time.Second); err != nil {
		t.Fatalf("CallRetry: %v", err)
	}
	// the lost one, then the second try (and one before it to learn the certificate again: a failed handshake forgets it)
	if n := px.conns.Load(); n < 2 || n > 3 {
		t.Fatalf("CallRetry used %d connections, want 2 or 3", n)
	}
	// a refusal from the peer is its answer: not asked again
	px = newLossyProxy(t, a.addr, func(int64) int64 { return -1 })
	err := ask(true, px, "/cluster/no-such-thing", 10*time.Second)
	var pe *cluster.PeerError
	if err == nil || !errors.As(err, &pe) {
		t.Fatalf("a path the peer refuses: %v", err)
	}
	if n := px.conns.Load(); n != 1 {
		t.Fatalf("a refusal was asked again: %d connections", n)
	}
	// too little time for a second try: not asked again
	px = newLossyProxy(t, a.addr, func(int64) int64 { return 0 })
	if err := ask(true, px, "/cluster/status", 1500*time.Millisecond); err == nil {
		t.Fatal("a link that drops everything: no error")
	}
	if n := px.conns.Load(); n != 1 {
		t.Fatalf("a call with under 2 s left after the pause was asked again: %d connections", n)
	}
}
