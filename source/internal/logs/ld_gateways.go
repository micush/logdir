package logs

import (
	"net"
	"net/netip"
	"strconv"
	"strings"

	"logdir/internal/core"
)

// Which gateway heard a sender.  A gateway's shared addresses (vip4, vip6, more_vip4, more_vip6) belong to it alone, so a
// message sent to one was heard by that gateway.  An anycast address is different: every site of an anycast service lists
// the same address on its own gateway (DaemonConfig.Validate allows it), so the address alone does not say which one heard
// the message.  The Topology page drew such a sender under every gateway carrying the address.  It is narrowed here, on
// the node that received the message, in this order, each step kept only when it leaves at least one gateway:
//  1. the gateways this node runs (not removed from it, not paused);
//  2. the gateway whose interface the message came in on (a gateway's own virtual-MAC interface, logdir<group>.<slot>,
//     counts as its interface).  When the kernel does not say (TCP), the interface whose subnet holds the sender;
//  3. the gateway whose shared subnet holds the sender.
// What is left after that is drawn on every gateway left: this node cannot tell them apart.

type ldGw struct {
	id    int
	iface string
	nets  []netip.Prefix // the subnets of vip4 and vip6
	here  bool           // this node runs it
}

type ldGatewayMap struct {
	owner map[netip.Addr]int     // a gateway's shared address: that gateway
	any   map[netip.Addr][]*ldGw // an anycast address: the gateways that list it
	// the node's interfaces, read once when first needed
	ifRead  bool
	ifNames map[int]string
	ifNets  map[string][]netip.Prefix
}

func newLdGatewayMap(dc *core.DaemonConfig, self string) *ldGatewayMap {
	m := &ldGatewayMap{owner: map[netip.Addr]int{}, any: map[netip.Addr][]*ldGw{}}
	if dc == nil {
		return m
	}
	for i := range dc.Groups {
		g := &dc.Groups[i]
		gw := &ldGw{id: g.GroupID, iface: g.Interface, here: !g.Paused && !g.PausedAll && !dc.NodePaused}
		for _, id := range g.ExcludedNodes {
			if id == self {
				gw.here = false
			}
		}
		own := append(append([]string{g.VIP4, g.VIP6}, g.MoreVIP4...), g.MoreVIP6...)
		for k, v := range own {
			if v == "" {
				continue
			}
			if p, err := netip.ParsePrefix(v); err == nil {
				m.owner[p.Addr().Unmap()] = g.GroupID
				if k < 2 {
					gw.nets = append(gw.nets, p.Masked())
				}
			} else if a, err := netip.ParseAddr(v); err == nil {
				m.owner[a.Unmap()] = g.GroupID
			}
		}
		for _, v := range g.ExtraVIPs {
			if a, ok := ldBareAddr(v); ok {
				m.any[a] = append(m.any[a], gw)
			}
		}
	}
	return m
}

func ldBareAddr(v string) (netip.Addr, bool) {
	if p, err := netip.ParsePrefix(v); err == nil {
		return p.Addr().Unmap(), true
	}
	a, err := netip.ParseAddr(v)
	return a.Unmap(), err == nil
}

// of is the gateways (group numbers) that heard a message from src sent to d (none when d is no gateway's address).
func (m *ldGatewayMap) of(src netip.Addr, d LdDest) []int {
	if id, ok := m.owner[d.Addr]; ok {
		return []int{id}
	}
	c := m.any[d.Addr]
	if len(c) > 1 {
		c = ldKeep(c, func(g *ldGw) bool { return g.here })
	}
	if len(c) > 1 {
		if name := m.inIface(src, d.If); name != "" {
			c = ldKeep(c, func(g *ldGw) bool { return ldIfaceOf(g, name) })
		}
	}
	if len(c) > 1 {
		c = ldKeep(c, func(g *ldGw) bool {
			for _, p := range g.nets {
				if p.Contains(src) {
					return true
				}
			}
			return false
		})
	}
	out := make([]int, 0, len(c))
	for _, g := range c {
		out = append(out, g.id)
	}
	return out
}

// ldKeep is the gateways for which keep holds, or all of them when it holds for none.
func ldKeep(c []*ldGw, keep func(*ldGw) bool) []*ldGw {
	var out []*ldGw
	for _, g := range c {
		if keep(g) {
			out = append(out, g)
		}
	}
	if len(out) == 0 {
		return c
	}
	return out
}

// ldIfaceOf says whether the interface name is the gateway's interface or one of its virtual-MAC interfaces.
func ldIfaceOf(g *ldGw, name string) bool {
	if name == g.iface {
		return true
	}
	return strings.HasPrefix(name, "logdir"+strconv.Itoa(g.id)+".")
}

// inIface is the name of the interface a message came in on: the one the kernel named (ifx), else the one whose subnet holds
// the sender ("" when neither is known).
func (m *ldGatewayMap) inIface(src netip.Addr, ifx int) string {
	m.readIfaces()
	if ifx > 0 {
		return m.ifNames[ifx]
	}
	best, bits := "", -1
	for name, nets := range m.ifNets {
		for _, p := range nets {
			if p.Contains(src) && p.Bits() > bits && p.Bits() < p.Addr().BitLen() {
				best, bits = name, p.Bits()
			}
		}
	}
	return best
}

// ldIfacesFn lists the node's interfaces: their names by index, and the subnets of each (replaceable in tests).
var ldIfacesFn = func() (map[int]string, map[string][]netip.Prefix) {
	names, nets := map[int]string{}, map[string][]netip.Prefix{}
	ifs, err := net.Interfaces()
	if err != nil {
		return names, nets
	}
	for _, ifc := range ifs {
		names[ifc.Index] = ifc.Name
		as, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range as {
			if p, err := netip.ParsePrefix(a.String()); err == nil {
				nets[ifc.Name] = append(nets[ifc.Name], netip.PrefixFrom(p.Addr().Unmap(), p.Bits()).Masked())
			}
		}
	}
	return names, nets
}

func (m *ldGatewayMap) readIfaces() {
	if !m.ifRead {
		m.ifRead = true
		m.ifNames, m.ifNets = ldIfacesFn()
	}
}
