package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"

	"logdir/internal/cluster"
	"logdir/internal/core"
	"logdir/internal/web"
)

// maxRelayAnswer is the most of an answer a node hands back through the relay.  It goes back base64 inside JSON, and the asking node
// reads at most core.MaxUploadBytes+1 MB of that (cluster.Call), so 24 MB is what fits.
const maxRelayAnswer = 24 << 20

// peerProxy runs on the TARGET node (peer-authenticated).
func (m *Mgmt) peerProxy(rw http.ResponseWriter, r *http.Request, caller cluster.ClusterPeer, body []byte) {
	var req core.ProxyReq
	if err := json.Unmarshal(body, &req); err != nil {
		core.JsonError(rw, http.StatusBadRequest, "bad request")
		return
	}
	if err := web.ProxyAllowed(req.Method, req.Path); err != nil {
		core.JsonError(rw, http.StatusForbidden, err.Error())
		return
	}
	h := m.webH
	if h == nil {
		core.JsonError(rw, http.StatusServiceUnavailable, "the web interface is not running on that node")
		return
	}
	user := req.User
	if len(user) > web.MaxUsernameLen || user == "" || strings.ContainsAny(user, " \r\n\t") {
		user = "unknown"
	}
	s := &web.Session{User: user + " via " + caller.Addr, ReadOnly: req.RO, Mcp: req.MCP, Raw: req.Raw, Hop: true}
	ctx := context.WithValue(r.Context(), web.ProxyCtxKey{}, s)
	in, err := http.NewRequestWithContext(ctx, req.Method, req.Path, bytes.NewReader(req.Body))
	if err != nil {
		core.JsonError(rw, http.StatusBadRequest, "bad request")
		return
	}
	in.ContentLength = int64(len(req.Body))
	if req.CT != "" {
		in.Header.Set("Content-Type", req.CT)
	}
	if host, _, err := net.SplitHostPort(caller.Addr); err == nil {
		in.RemoteAddr = net.JoinHostPort(host, "0")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, in)
	res := rec.Result()
	out, _ := io.ReadAll(io.LimitReader(res.Body, maxRelayAnswer+1))
	if len(out) > maxRelayAnswer { // never hand back a cut answer as if it were whole: say so
		b, _ := json.Marshal(map[string]any{"ok": false, "error": "the answer is larger than 24 MB, too large to pass through another node: narrow it, or open this node's own GUI"})
		core.WriteJSON(rw, http.StatusOK, core.ProxyResp{Status: http.StatusBadGateway, CT: "application/json", Body: b})
		return
	}
	core.WriteJSON(rw, http.StatusOK, core.ProxyResp{
		Status: res.StatusCode, CT: res.Header.Get("Content-Type"),
		Disp: res.Header.Get("Content-Disposition"), Body: out,
	})
}
