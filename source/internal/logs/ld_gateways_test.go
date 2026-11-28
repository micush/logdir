package logs

import (
	"context"
	"net"
	"net/netip"
	"reflect"
	"strconv"
	"testing"
	"time"

	"logdir/internal/core"
)

// Two sites of one anycast service: each gateway lists the same anycast address.  A sender is drawn under the gateway it was
// heard on, not under both (the bug: the Topology page matched by address alone).
func TestLdGatewaysAnycastSharedBySites(t *testing.T) {
	old := ldIfacesFn
	defer func() { ldIfacesFn = old }()
	ldIfacesFn = func() (map[int]string, map[string][]netip.Prefix) {
		return map[int]string{1: "lo", 2: "eth0", 3: "eth1", 4: "logdir155.1", 5: "eth9"},
			map[string][]netip.Prefix{
				"lo":   {netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("192.0.2.53/32")},
				"eth0": {netip.MustParsePrefix("10.1.0.0/24")},
				"eth1": {netip.MustParsePrefix("10.2.0.0/24")},
				"eth9": {netip.MustParsePrefix("10.9.0.0/24")},
			}
	}
	dc := &core.DaemonConfig{Groups: []core.GroupConfig{
		{GroupID: 154, Interface: "eth0", VIP4: "10.1.0.10/24", MoreVIP4: []string{"10.1.0.11"}, ExtraVIPs: []string{"192.0.2.53"}},
		{GroupID: 155, Interface: "eth1", VIP4: "10.2.0.10/24", ExtraVIPs: []string{"192.0.2.53"}},
		{GroupID: 156, Interface: "eth1", VIP4: "10.3.0.10/24", ExtraVIPs: []string{"192.0.2.99"}},
	}}
	any := netip.MustParseAddr("192.0.2.53")
	src1, src2, routed := netip.MustParseAddr("10.1.0.50"), netip.MustParseAddr("10.2.0.50"), netip.MustParseAddr("172.16.5.5")
	cases := []struct {
		name string
		self string
		mod  func(*core.DaemonConfig)
		src  netip.Addr
		d    LdDest
		want []int
	}{
		{"own shared address", "n1", nil, src2, LdDest{netip.MustParseAddr("10.1.0.10"), 3}, []int{154}},
		{"more_vip4", "n1", nil, src2, LdDest{netip.MustParseAddr("10.1.0.11"), 0}, []int{154}},
		{"anycast, in on eth0", "n1", nil, routed, LdDest{any, 2}, []int{154}},
		{"anycast, in on eth1", "n1", nil, routed, LdDest{any, 3}, []int{155}},
		{"anycast, in on a vMAC interface", "n1", nil, routed, LdDest{any, 4}, []int{155}},
		{"anycast, TCP: the interface whose subnet holds the sender", "n1", nil, src1, LdDest{any, 0}, []int{154}},
		{"anycast, TCP from the other subnet", "n1", nil, src2, LdDest{any, 0}, []int{155}},
		{"anycast, only one gateway runs here", "n1", func(dc *core.DaemonConfig) { dc.Groups[0].ExcludedNodes = []string{"n1"} }, src1, LdDest{any, 2}, []int{155}},
		{"anycast, one paused here", "n1", func(dc *core.DaemonConfig) { dc.Groups[1].Paused = true }, src2, LdDest{any, 3}, []int{154}},
		{"anycast, in on an interface no gateway uses: the sender's subnet", "n1", nil, src2, LdDest{any, 5}, []int{155}},
		{"anycast, nothing tells them apart", "n1", nil, routed, LdDest{any, 5}, []int{154, 155}},
		{"anycast of one gateway", "n1", nil, routed, LdDest{netip.MustParseAddr("192.0.2.99"), 2}, []int{156}},
		{"no gateway's address", "n1", nil, src1, LdDest{netip.MustParseAddr("10.1.0.5"), 2}, []int{}},
	}
	for _, c := range cases {
		d := *dc
		d.Groups = append([]core.GroupConfig(nil), dc.Groups...)
		if c.mod != nil {
			c.mod(&d)
		}
		got := newLdGatewayMap(&d, c.self).of(c.src, c.d)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

// The status of a sender carries the gateways, never null (the page tells a node that sends it from an older one by that).
func TestLdSendersCarryGateways(t *testing.T) {
	s := &LdService{dns: newLdDNS(), BySender: map[netip.Addr]*LdSender{}, RefusedAt: map[netip.Addr]time.Time{}, ExpDNS: map[string][]netip.Prefix{}}
	now := time.Now()
	m := core.LdMsg{Host: "sw1"}
	s.noteSender(netip.MustParseAddr("10.1.0.50"), LdDest{netip.MustParseAddr("10.1.0.10"), 2}, "udp", &m, 10, now)
	s.noteSender(netip.MustParseAddr("10.1.0.50"), LdDest{netip.MustParseAddr("10.1.0.10"), 3}, "udp", &m, 10, now)
	info := s.Senders()
	if len(info) != 1 || info[0].Gateways == nil || len(info[0].Gateways) != 0 || !reflect.DeepEqual(info[0].To, []string{"10.1.0.10"}) {
		t.Fatalf("senders: %+v", info)
	}
}

// The interface a message came in on is known for UDP (IP_PKTINFO) and for TCP (IP_PKTOPTIONS on the accepted socket).
func TestLdArrivalInterface(t *testing.T) {
	lo, err := net.InterfaceByName("lo")
	if err != nil {
		t.Skip("no lo")
	}
	pc, err := (&net.ListenConfig{Control: ldListenControlUDP}).ListenPacket(context.Background(), "udp4", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	c, err := net.Dial("udp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(pc.LocalAddr().(*net.UDPAddr).Port)))
	if err != nil {
		t.Fatal(err)
	}
	c.Write([]byte("x"))
	c.Close()
	buf, oob := make([]byte, 16), make([]byte, 256)
	pc.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, oobn, _, _, err := pc.(*net.UDPConn).ReadMsgUDPAddrPort(buf, oob)
	if err != nil {
		t.Fatal(err)
	}
	if dst, ifx := pktinfoDst(oob[:oobn]); dst != netip.MustParseAddr("127.0.0.1") || ifx != lo.Index {
		t.Errorf("udp: %v on %d, want 127.0.0.1 on %d", dst, ifx, lo.Index)
	}
	ln, err := (&net.ListenConfig{Control: core.FreebindControl}).Listen(context.Background(), "tcp4", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		if c, err := net.Dial("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(ln.Addr().(*net.TCPAddr).Port))); err == nil {
			c.Write([]byte("x"))
			time.Sleep(200 * time.Millisecond)
			c.Close()
		}
	}()
	tc, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer tc.Close()
	if ifx := connIface(tc); ifx != lo.Index {
		t.Errorf("tcp: interface %d, want %d", ifx, lo.Index)
	}
}
