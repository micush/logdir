package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"time"

	"logdir/internal/core"
)

// get_host_stats: the machine each cluster node runs on (Monitor ▸ Host): CPU, load, memory, swap, disk I/O, filesystems and
// interfaces.  The node serving the endpoint answers for the whole cluster: it reads its own figures and asks every other
// reachable node for its own through /api/proxy, as the GUI's node picker does.  The caller still cannot pick a node; "now"
// is the answering node's own reading, in the shape the other directors' get_host_stats has (netdir's director driver reads it),
// and "nodes" has one entry per node.

// hostStatsRanges are the ranges the tool takes; the averages and peaks are over this window.
var hostStatsRanges = []string{"15m", "1h", "6h", "1d", "7d", "30d"}

// hostNodeStats is one node's entry in get_host_stats.
type hostNodeStats struct {
	Name      string        `json:"name"`
	Addr      string        `json:"addr,omitempty"`
	Role      core.Role     `json:"role"`
	ThisNode  bool          `json:"this_node"`
	Reachable bool          `json:"reachable"`
	Now       *core.HostNow `json:"now,omitempty"`
	CPUAvg    *float64      `json:"cpu_avg_pct,omitempty"`
	CPUPeak   *float64      `json:"cpu_peak_pct,omitempty"`
	MemAvg    *float64      `json:"mem_avg_pct,omitempty"`
	MemPeak   *float64      `json:"mem_peak_pct,omitempty"`
	Error     string        `json:"error,omitempty"`
}

func hostStatsTool() mcpTool {
	return mcpTool{name: "get_host_stats", title: "Host statistics of every node", noNode: true,
		desc: "The machine each cluster node runs on, measured by logdir itself every 10 s (Monitor ▸ Host): CPU in use across all cores (cpu_pct), " +
			"cores, load average (1, 5, 15 min), memory and swap (bytes and mem_pct), the busiest disk's I/O time (io_pct), each filesystem (mount, total, used, pct) " +
			"and each interface (up, speed, rx/tx bits per second). nodes has one entry per node with its latest reading (now) and the average and peak of CPU and memory over range; " +
			"a node that cannot be reached has reachable false or an error. now at the top is the answering node's own reading. A value of -1 means not measured yet.",
		props: []core.McpProp{{Name: "range", Typ: "string", Desc: "Window for the averages and peaks. Default 1h.", Enum: hostStatsRanges}},
		run:   hostStatsRun}
}

func hostStatsRun(c *mcpCtx) (any, error) {
	rng := c.str("range")
	if rng == "" {
		rng = "1h"
	}
	if !core.ContainsStr(hostStatsRanges, rng) {
		return nil, fmt.Errorf("range %q: one of 15m, 1h, 6h, 1d, 7d, 30d", rng)
	}
	path := "/api/host?from=" + url.QueryEscape(rng)
	out := map[string]any{"range": rng}
	var nodes []hostNodeStats
	for _, p := range c.peers() {
		n := hostNodeStats{Name: p.Hostname, Addr: p.Addr, Role: p.Role, ThisNode: p.Self, Reachable: p.Reachable || p.Self}
		if n.Role == "" {
			n.Role = "replica"
			if p.IsPrimary {
				n.Role = "primary"
			}
		}
		if !n.Reachable {
			nodes = append(nodes, n)
			continue
		}
		relay := p.Addr
		if p.Self {
			relay = ""
		}
		r, err := hostQuery(c, path, relay)
		if err != nil {
			n.Error = err.Error()
			nodes = append(nodes, n)
			continue
		}
		now := r.Now
		hostNowLists(&now)
		n.Now = &now
		n.CPUAvg, n.CPUPeak = seriesAvg(r.CPU), seriesPeak(r.CPUMax, r.CPU)
		n.MemAvg, n.MemPeak = seriesAvg(r.Mem), seriesPeak(r.Mem)
		if p.Self {
			out["node"] = p.Hostname
			out["now"] = now
		}
		nodes = append(nodes, n)
	}
	if nodes == nil {
		nodes = []hostNodeStats{}
	}
	out["nodes"] = nodes
	if _, has := out["now"]; !has {
		return nil, errors.New("this node has no host reading yet (the first one is taken 10 s after the start)")
	}
	return out, nil
}

// hostQuery asks one node (relay "" for this one) for /api/host, with a time limit so one slow node does not hold up the rest.
func hostQuery(c *mcpCtx, path, relay string) (*core.HostResult, error) {
	type res struct {
		b   json.RawMessage
		err error
	}
	ch := make(chan res, 1)
	go func() { b, err := c.call("GET", path, nil, relay); ch <- res{b, err} }()
	select {
	case r := <-ch:
		if r.err != nil {
			return nil, r.err
		}
		var h core.HostResult
		if err := json.Unmarshal(r.b, &h); err != nil {
			return nil, fmt.Errorf("unreadable answer: %v", err)
		}
		if h.Now.At == 0 {
			return nil, errors.New("no host reading yet")
		}
		return &h, nil
	case <-time.After(hostQueryTimeout):
		return nil, errors.New("no answer in time")
	case <-c.ctx.Done():
		return nil, c.ctx.Err()
	}
}

var hostQueryTimeout = 8 * time.Second

// hostNowLists makes the lists of a reading serialise as [] (never null).
func hostNowLists(n *core.HostNow) {
	if n.FS == nil {
		n.FS = []core.FsUsage{}
	}
	if n.Ifaces == nil {
		n.Ifaces = []core.IfaceNow{}
	}
}

// seriesAvg is the mean of the points that have data (>= 0), rounded to 2 places; nil when none has.
func seriesAvg(s []float64) *float64 {
	var sum float64
	var n int
	for _, v := range s {
		if v >= 0 {
			sum += v
			n++
		}
	}
	if n == 0 {
		return nil
	}
	a := core.Round2(sum / float64(n))
	return &a
}

// seriesPeak is the highest point with data over all the series given; nil when none has.
func seriesPeak(ss ...[]float64) *float64 {
	p := math.Inf(-1)
	for _, s := range ss {
		for _, v := range s {
			if v >= 0 && v > p {
				p = v
			}
		}
	}
	if math.IsInf(p, -1) {
		return nil
	}
	p = core.Round2(p)
	return &p
}
