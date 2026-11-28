//go:build !386

package logs

import (
	"syscall"
	"unsafe"
)

// getsockoptBytes reads a socket option into buf and returns its length (connIface).
func getsockoptBytes(fd uintptr, level, opt int, buf []byte) (int, syscall.Errno) {
	n := uint32(len(buf))
	_, _, e := syscall.Syscall6(syscall.SYS_GETSOCKOPT, fd, uintptr(level), uintptr(opt), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)), 0)
	return int(n), e
}
