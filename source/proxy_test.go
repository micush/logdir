package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"logdir/internal/cluster"
	"logdir/internal/core"
)

// A relayed request is attributed "user via node", needs no cookie or CSRF
// token (the signed cluster channel vouches for it), and cannot reach the
// local-only routes; a plain browser request carrying no session is still refused.
func TestProxyHandlerRunsAsViaUser(t *testing.T) {
	e := newWebEnv(t)
	e.mg.webH = e.ws.Handler()
	call := func(req core.ProxyReq) (int, core.ProxyResp) {
		b, _ := json.Marshal(req)
		rw := httptest.NewRecorder()
		e.mg.peerProxy(rw, httptest.NewRequest("POST", "/cluster/proxy", bytes.NewReader(b)).WithContext(context.Background()),
			cluster.ClusterPeer{Addr: "10.0.0.7:53852"}, b)
		var pr core.ProxyResp
		json.Unmarshal(rw.Body.Bytes(), &pr)
		return rw.Code, pr
	}
	code, pr := call(core.ProxyReq{User: "alice", Method: "GET", Path: "/api/canvas"})
	if code != 200 || pr.Status != 200 {
		t.Fatalf("canvas: %d / %d %s", code, pr.Status, pr.Body)
	}
	// login, session and logout are refused at the envelope level
	for _, p := range []string{"/api/login", "/api/login/state", "/api/session", "/api/logout"} {
		if code, _ := call(core.ProxyReq{User: "alice", Method: "GET", Path: p}); code != http.StatusForbidden {
			t.Errorf("%s relayed (%d)", p, code)
		}
	}
	// the attribution recorded in history is "alice via <node>"
	dc, _, err := e.mg.LiveConfig()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"config": dc, "note": "relayed", "base": "force"})
	_, pr = call(core.ProxyReq{User: "alice", Method: "PUT", Path: "/api/config", CT: "application/json", Body: b})
	if pr.Status != 200 {
		t.Fatalf("put config: %d %s", pr.Status, pr.Body)
	}
	vs := e.mg.versions.List()
	if len(vs) == 0 {
		t.Fatal("no versions recorded")
	}
	if got := vs[0].Actor; got != "alice via 10.0.0.7:53852" {
		t.Errorf("actor = %q", got)
	}
	// a hostile user name is not trusted
	_, pr = call(core.ProxyReq{User: "a b\nc", Method: "GET", Path: "/api/canvas"})
	if pr.Status != 200 {
		t.Errorf("sanitised user: %d", pr.Status)
	}
	// and the bypass is not reachable from outside: no session, no entry
	if r := e.do("GET", "/api/canvas", nil); r.code != 401 {
		t.Errorf("anonymous canvas = %d", r.code)
	}
	if r := e.do("GET", "/api/proxy?node=x&path=/api/canvas", nil); r.code != 401 {
		t.Errorf("anonymous proxy = %d", r.code)
	}
}

// A relayed upload carries raw bytes, not JSON: the browser-facing relay route
// must not insist on a JSON content type (it once did, which broke uploading a
// release archive to another node).
func TestProxyAcceptsRawUploads(t *testing.T) {
	e := newWebEnv(t)
	e.login("alice", "pw")
	r := e.do("POST", "/api/proxy?node=10.0.0.9:22162&path=/api/update/upload", nil, withAuth(e, true), func(q *http.Request) {
		q.Header.Set("Content-Type", "application/octet-stream")
		q.Body = io.NopCloser(bytes.NewReader([]byte("not a real archive")))
		q.ContentLength = 18
	})
	if r.code == http.StatusUnsupportedMediaType {
		t.Fatalf("raw upload refused for its content type: %s", r.raw)
	}
}

// An answer larger than the relay can carry is refused with a plain reason, never handed back cut short (a cut stream of parts
// used to reach the Logs page as half a JSON line).
func TestProxyRefusesAnAnswerTooLargeToRelay(t *testing.T) {
	e := newWebEnv(t)
	size := 0
	e.mg.webH = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "application/x-ndjson")
		rw.Write(bytes.Repeat([]byte("x"), size))
	})
	call := func() core.ProxyResp {
		b, _ := json.Marshal(core.ProxyReq{User: "alice", Method: "GET", Path: "/api/logs/search?stream=1"})
		rw := httptest.NewRecorder()
		e.mg.peerProxy(rw, httptest.NewRequest("POST", "/cluster/proxy", bytes.NewReader(b)).WithContext(context.Background()),
			cluster.ClusterPeer{Addr: "10.0.0.7:53852"}, b)
		var pr core.ProxyResp
		if err := json.Unmarshal(rw.Body.Bytes(), &pr); err != nil {
			t.Fatal(err)
		}
		return pr
	}
	size = maxRelayAnswer
	if pr := call(); pr.Status != 200 || len(pr.Body) != maxRelayAnswer {
		t.Fatalf("at the limit: %d, %d bytes", pr.Status, len(pr.Body))
	}
	size = maxRelayAnswer + 1
	pr := call()
	if pr.Status != http.StatusBadGateway || !bytes.Contains(pr.Body, []byte("larger than 24 MB")) || pr.CT != "application/json" {
		t.Fatalf("over the limit: %d %s %.80s", pr.Status, pr.CT, pr.Body)
	}
	// what the asking node reads back (base64 in JSON) fits what cluster.Call accepts
	b, _ := json.Marshal(core.ProxyResp{Status: 200, Body: bytes.Repeat([]byte("x"), maxRelayAnswer)})
	if len(b) > core.MaxUploadBytes+1<<20 {
		t.Fatalf("a full relayed answer is %d bytes, more than cluster.Call reads", len(b))
	}
}
