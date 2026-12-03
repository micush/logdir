package web

import (
	"bufio"
	"compress/gzip"
	"net"
	"net/http"
	"strings"
	"sync"
)

// gzipHandler compresses what the GUI sends to a browser (the page, its scripts and styles, and the JSON of the API) when the browser
// says it takes gzip, which every browser does.  The scripts and styles are about a megabyte, and the lists the API sends are text with the
// same names over and over: over a slow or far link that is most of what is waited for.  Anything else is let through as it is: an archive
// or an image (already packed), a stream of events, a range of a file, an answer with no body.
func gzipHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") || r.Header.Get("Range") != "" || r.Method == http.MethodHead ||
			strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			next.ServeHTTP(rw, r)
			return
		}
		g := &gzWeb{ResponseWriter: rw}
		defer g.close()
		next.ServeHTTP(g, r)
	})
}

var gzPool = sync.Pool{New: func() any { w, _ := gzip.NewWriterLevel(nil, gzip.BestSpeed); return w }}

type gzWeb struct {
	http.ResponseWriter
	zw      *gzip.Writer
	decided bool
}

func gzipable(ct string) bool {
	switch {
	case strings.HasPrefix(ct, "text/event-stream"):
		return false
	case strings.HasPrefix(ct, "text/"), strings.HasPrefix(ct, "application/json"), strings.HasPrefix(ct, "application/javascript"),
		strings.HasPrefix(ct, "image/svg+xml"), strings.HasPrefix(ct, "application/x-ndjson"):
		return true
	}
	return false
}

func (g *gzWeb) decide(code int) {
	if g.decided {
		return
	}
	g.decided = true
	h := g.Header()
	if code < 200 || code == http.StatusNoContent || code == http.StatusNotModified || h.Get("Content-Encoding") != "" || h.Get("Content-Range") != "" ||
		!gzipable(h.Get("Content-Type")) {
		return
	}
	if n := h.Get("Content-Length"); n != "" && len(n) < 3 { // under 100 bytes: not worth it
		return
	}
	h.Del("Content-Length")
	h.Set("Content-Encoding", "gzip")
	h.Add("Vary", "Accept-Encoding")
	if et := h.Get("Etag"); et != "" && !strings.HasPrefix(et, "W/") {
		h.Set("Etag", "W/"+et) // the bytes differ from the plain ones: a weak tag says the same content
	}
	g.zw = gzPool.Get().(*gzip.Writer)
	g.zw.Reset(g.ResponseWriter)
}

func (g *gzWeb) WriteHeader(code int) {
	g.decide(code)
	g.ResponseWriter.WriteHeader(code)
}

func (g *gzWeb) Write(b []byte) (int, error) {
	g.decide(http.StatusOK)
	if g.zw != nil {
		return g.zw.Write(b)
	}
	return g.ResponseWriter.Write(b)
}

func (g *gzWeb) Flush() {
	if g.zw != nil {
		g.zw.Flush()
	}
	if f, ok := g.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (g *gzWeb) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if h, ok := g.ResponseWriter.(http.Hijacker); ok {
		return h.Hijack()
	}
	return nil, nil, http.ErrNotSupported
}

func (g *gzWeb) Unwrap() http.ResponseWriter { return g.ResponseWriter }

func (g *gzWeb) close() {
	if g.zw != nil {
		g.zw.Close()
		gzPool.Put(g.zw)
		g.zw = nil
	}
}
