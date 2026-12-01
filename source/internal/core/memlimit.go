package core

import (
	"math"
	"os"
	"runtime/debug"
)

// LdProcPct is the share of the machine's memory the whole logdir process may use: the Memory cap (capPct, 0 = the default),
// at most 92 %, so a setting of 100 still leaves the system some room.  Before v69 this was the cache's share and the process was
// given 20 points more, so "Memory cap 50 %" let logdir use 70 % (plus whatever else the host runs); now 50 % is 50 % for logdir.
func LdProcPct(capPct int) int {
	if capPct <= 0 {
		capPct = LdDefaultMemPct
	}
	if capPct > 92 {
		capPct = 92
	}
	return capPct
}

// LdCachePct is the cache of closed hours' share: the process's share less the room searches need for the hours they read from
// files and the rest of the process (20 points, or half the cap when the cap is under 40, so a small cap still caches something).
func LdCachePct(capPct int) int {
	p := LdProcPct(capPct)
	room := 20
	if p/2 < room {
		room = p / 2
	}
	return p - room
}

// goMemLimit is the soft limit given to Go's garbage collector, in bytes: the Memory cap (LdProcPct), so the collector works
// harder as the process nears it instead of letting a big search push it past.  The cache's cap is LdCachePct below it, checked
// once a minute; the gap is the room searches have.  0 total (the memory is not known) is no limit.
func goMemLimit(total uint64, capPct int) int64 {
	if total == 0 {
		return math.MaxInt64
	}
	return int64(total / 100 * uint64(LdProcPct(capPct)))
}

// applyGoMemLimit sets the limit, unless the operator set GOMEMLIMIT in the environment.
func ApplyGoMemLimit(total uint64, capPct int) {
	if os.Getenv("GOMEMLIMIT") != "" {
		return
	}
	debug.SetMemoryLimit(goMemLimit(total, capPct))
}
