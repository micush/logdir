//go:build 386

package logs

import (
	"syscall"
	"unsafe"
)

// getsockoptBytes reads a socket option into buf and returns its length (connIface).  linux/386 reaches getsockopt
// through socketcall (call 15).
func getsockoptBytes(fd uintptr, level, opt int, buf []byte) (int, syscall.Errno) {
	n := uint32(len(buf))
	args := [5]uintptr{fd, uintptr(level), uintptr(opt), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n))}
	_, _, e := syscall.Syscall(syscall.SYS_SOCKETCALL, 15, uintptr(unsafe.Pointer(&args[0])), 0)
	return int(n), e
}
