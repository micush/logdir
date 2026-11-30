package logs

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"logdir/internal/core"
)

// A big reply to another node's question goes gzipped when the asker takes gzip (Go's client does by itself), and decodes to the
// same; a small one, or one to an asker that does not take gzip, goes as it is.
func TestLogReplyGzip(t *testing.T) {
	var msgs []core.LdMsg
	for i := 0; i < 1000; i++ {
		msgs = append(msgs, core.LdMsg{Host: "sw1", Prog: "sshd", Msg: strings.Repeat("Failed password for root from 10.0.0.1 port 22 ssh2 ", 2)})
	}
	big := ldQueryReply{Answer: &LdAnswer{Node: "a", Msgs: msgs}}
	small := ldQueryReply{Answer: &LdAnswer{Node: "a", Msgs: msgs[:2]}}
	send := func(rep ldQueryReply, gz bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/cluster/log/query", nil)
		if gz {
			r.Header.Set("Accept-Encoding", "gzip")
		}
		w := httptest.NewRecorder()
		writeLogReply(w, r, rep)
		return w
	}
	plain, _ := json.Marshal(big)
	w := send(big, true)
	if w.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("a %d-byte reply was not gzipped", len(plain))
	}
	if w.Body.Len()*4 > len(plain) {
		t.Fatalf("gzipped to %d of %d bytes: expected far smaller", w.Body.Len(), len(plain))
	}
	zr, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(zr)
	if string(got) != string(plain) {
		t.Fatal("the gzipped reply does not decode to the same JSON")
	}
	if w := send(small, true); w.Header().Get("Content-Encoding") != "" {
		t.Fatal("a small reply was gzipped")
	}
	if w := send(big, false); w.Header().Get("Content-Encoding") != "" {
		t.Fatal("gzipped for an asker that does not take it")
	}
}
