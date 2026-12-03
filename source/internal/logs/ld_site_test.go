package logs

import (
	"testing"

	"logdir/internal/core"
)

func TestLdSiteSkips(t *testing.T) {
	infos := []ldSiteInfo{
		{"", "8.8.8.8", []int{2}},
		{"phx", "8.8.8.8", []int{1}},
		{"noid2", "8.8.8.8", []int{2}},
		{"blind", "8.8.8.8", nil},
		{"phx", "10.0.0.1", []int{1}},
	}
	got := ldSiteSkips(infos, map[int]bool{2: true})
	if len(got["phx"]) != 1 || got["phx"][0] != "8.8.8.8" {
		t.Errorf("phx should leave 8.8.8.8 out: %v", got)
	}
	if len(got[""])+len(got["noid2"])+len(got["blind"]) != 0 {
		t.Errorf("only the other site's node leaves it out: %v", got)
	}
	if got := ldSiteSkips(infos, map[int]bool{7: true}); len(got) != 0 {
		t.Errorf("no preference expected: %v", got)
	}
}

func TestSkipSrcFilter(t *testing.T) {
	q := core.LdQuery{MinSev: -1, SkipSrc: []string{"8.8.8.8"}}
	f := q.Filter()
	if f.Match(&core.LdMsg{Src: "8.8.8.8", Msg: "x"}) || !f.Match(&core.LdMsg{Src: "9.9.9.9", Msg: "x"}) {
		t.Error("the skipped sender should be dropped and others kept")
	}
	plain := core.LdQuery{MinSev: -1}
	if plain.Filter().Key() == f.Key() {
		t.Error("the cache key must differ when senders are skipped")
	}
}
