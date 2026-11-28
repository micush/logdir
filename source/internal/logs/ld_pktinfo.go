package logs

import (
	"crypto/tls"
	"encoding/binary"
	"net"
	"net/netip"
	"syscall"

	"logdir/internal/core"
)

// ldListenControlUDP is freebindControlUDP, and asks the kernel to say which local address each datagram came in on: a socket bound to
// the wildcard address serves every gateway's address, and the Topology page draws an exporter on the gateway it sends to.
func ldListenControlUDP(network, address string, c syscall.RawConn) error {
	if err := freebindControlUDP(network, address, c); err != nil {
		return err
	}
	c.Control(func(fd uintptr) { // best effort: without it the exporter is just not tied to a gateway
		if network == "udp6" {
			syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IPV6, syscall.IPV6_RECVPKTINFO, 1)
		} else {
			syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_PKTINFO, 1)
		}
	})
	return nil
}

// pktinfoDst is the destination address in the control messages that came with a datagram (invalid when there is none),
// and the index of the interface it came in on (0 when not known).
func pktinfoDst(oob []byte) (netip.Addr, int) {
	msgs, err := syscall.ParseSocketControlMessage(oob)
	if err != nil {
		return netip.Addr{}, 0
	}
	for _, m := range msgs {
		switch {
		case m.Header.Level == syscall.IPPROTO_IP && m.Header.Type == syscall.IP_PKTINFO && len(m.Data) >= 12:
			// struct in_pktinfo: ifindex (4), the address the route chose (4), the address in the packet header (4)
			return netip.AddrFrom4([4]byte(m.Data[8:12])), int(int32(binary.NativeEndian.Uint32(m.Data[0:4])))
		case m.Header.Level == syscall.IPPROTO_IPV6 && m.Header.Type == syscall.IPV6_PKTINFO && len(m.Data) >= 20:
			// struct in6_pktinfo: the address in the packet header (16), ifindex (4)
			a := netip.AddrFrom16([16]byte(m.Data[0:16]))
			return a.Unmap(), int(int32(binary.NativeEndian.Uint32(m.Data[16:20])))
		}
	}
	return netip.Addr{}, 0
}

// freebindControlUDP is freebindControl for UDP sockets.
func freebindControlUDP(network, address string, c syscall.RawConn) error {
	var serr error
	err := c.Control(func(fd uintptr) {
		if network == "udp6" {
			serr = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IPV6, core.SoIPv6Freebind, 1)
		} else {
			serr = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, core.SoIPFreebind, 1)
		}
	})
	if err != nil {
		return err
	}
	return serr
}

// connIface is the index of the interface an accepted TCP connection came in on (0 when not known; the sender's subnet then
// stands in for it, ld_gateways.go): the kernel keeps it for an accepted socket and, once packet info is asked for on that
// socket, gives it as an IP_PKTINFO / IPV6_PKTINFO control message through IP_PKTOPTIONS / IPV6_2292PKTOPTIONS.  Asking on
// the listener is not enough: the accepted socket does not inherit it.
func connIface(c net.Conn) int {
	if tc, ok := c.(*tls.Conn); ok {
		c = tc.NetConn()
	}
	tc, ok := c.(*net.TCPConn)
	if !ok {
		return 0
	}
	rc, err := tc.SyscallConn()
	if err != nil {
		return 0
	}
	level, on, opt := syscall.IPPROTO_IP, syscall.IP_PKTINFO, syscall.IP_PKTOPTIONS
	if a, ok := tc.LocalAddr().(*net.TCPAddr); ok && a.IP.To4() == nil {
		level, on, opt = syscall.IPPROTO_IPV6, syscall.IPV6_RECVPKTINFO, syscall.IPV6_2292PKTOPTIONS
	}
	buf := make([]byte, 256)
	n := 0
	var errno syscall.Errno
	rc.Control(func(fd uintptr) {
		if syscall.SetsockoptInt(int(fd), level, on, 1) != nil {
			errno = syscall.EINVAL
			return
		}
		n, errno = getsockoptBytes(fd, level, opt, buf)
	})
	if errno != 0 || n <= 0 || n > len(buf) {
		return 0
	}
	_, ifx := pktinfoDst(buf[:n])
	return ifx
}
