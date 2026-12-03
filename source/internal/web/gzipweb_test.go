package web

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGzipHandler(t *testing.T) {
	big := strings.Repeat(`{"name":"core-sw1","status":"ok"},`, 500)
	mux := http.NewServeMux()
	mux.HandleFunc("/api", func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "application/json")
		io.WriteString(rw, big)
	})
	mux.HandleFunc("/app.js", func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		rw.Header().Set("Etag", `"abc"`)
		io.WriteString(rw, big)
	})
	mux.HandleFunc("/img", func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "image/png")
		io.WriteString(rw, big)
	})
	mux.HandleFunc("/events", func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(rw, big)
	})
	mux.HandleFunc("/gone", func(rw http.ResponseWriter, r *http.Request) { rw.WriteHeader(http.StatusNoContent) })
	h := gzipHandler(mux)
	get := func(path string, gz bool, hdr map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		if gz {
			req.Header.Set("Accept-Encoding", "gzip, deflate, br")
		}
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	for _, p := range []string{"/api", "/app.js"} {
		rec := get(p, true, nil)
		if rec.Header().Get("Content-Encoding") != "gzip" || rec.Body.Len() >= len(big)/4 || rec.Header().Get("Vary") == "" {
			t.Fatalf("%s: not compressed (%q, %d bytes)", p, rec.Header().Get("Content-Encoding"), rec.Body.Len())
		}
		zr, err := gzip.NewReader(rec.Body)
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := io.ReadAll(zr); string(got) != big {
			t.Fatalf("%s: unpacked body differs", p)
		}
	}
	if et := get("/app.js", true, nil).Header().Get("Etag"); et != `W/"abc"` {
		t.Errorf("etag %q", et)
	}
	for _, c := range []struct {
		name, path string
		gz         bool
		hdr        map[string]string
	}{{"no gzip in the request", "/api", false, nil}, {"an image", "/img", true, nil}, {"an event stream", "/events", true, nil}, {"a range", "/api", true, map[string]string{"Range": "bytes=0-9"}}} {
		rec := get(c.path, c.gz, c.hdr)
		if rec.Header().Get("Content-Encoding") != "" || rec.Body.String() != big {
			t.Errorf("%s: was changed", c.name)
		}
	}
	if rec := get("/gone", true, nil); rec.Code != http.StatusNoContent || rec.Header().Get("Content-Encoding") != "" {
		t.Errorf("an answer with no body: %d %q", rec.Code, rec.Header().Get("Content-Encoding"))
	}
}
