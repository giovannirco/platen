//go:build darwin || dragonfly || freebsd || netbsd || openbsd

package mdns

import (
	"errors"
	"net"
	"syscall"
)

func enableLoopback(conn *net.UDPConn) error {
	raw, err := conn.SyscallConn()
	if err != nil {
		return err
	}
	var setErr error
	err = raw.Control(func(fd uintptr) {
		setErr = syscall.SetsockoptByte(int(fd), syscall.IPPROTO_IP, syscall.IP_MULTICAST_LOOP, 1)
	})
	return errors.Join(err, setErr)
}
