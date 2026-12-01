package core

import (
	"math"
	"testing"
)

func TestGoMemLimit(t *testing.T) {
	const gb = 1 << 30
	if got := goMemLimit(0, 90); got != math.MaxInt64 {
		t.Errorf("unknown memory: %d, want no limit", got)
	}
	if got, want := goMemLimit(3*gb, 0), int64(3*gb/100*50); got != want {
		t.Errorf("default cap: %d, want %d", got, want)
	}
	if got, want := goMemLimit(3*gb, 40), int64(3*gb/100*40); got != want {
		t.Errorf("40%% cap: %d, want %d", got, want)
	}
	if got, want := goMemLimit(3*gb, 100), int64(3*gb/100*92); got != want {
		t.Errorf("100%% cap is held at 92%%: %d, want %d", got, want)
	}
}

func TestLdCachePctLeavesRoomUnderTheCap(t *testing.T) {
	for capPct, want := range map[int]int{0: 30, 50: 30, 30: 15, 10: 5, 1: 1, 70: 50, 100: 72} {
		if got := LdCachePct(capPct); got != want {
			t.Errorf("cache share of a %d %% cap is %d, want %d", capPct, got, want)
		}
		if LdCachePct(capPct) > LdProcPct(capPct) {
			t.Errorf("cache share above the process share at %d", capPct)
		}
	}
}
