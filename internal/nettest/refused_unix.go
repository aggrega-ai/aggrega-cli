//go:build unix

// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package nettest

import (
	"net/netip"
	"syscall"
	"testing"
)

// refusedLoopbackAddr binds a TCP socket to an ephemeral loopback port and never
// listens on it. A bound, non-listening socket refuses connections and keeps the
// port; it is closed when the test ends.
func refusedLoopbackAddr(t testing.TB) string {
	t.Helper()
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatalf("open a socket: %v", err)
	}
	t.Cleanup(func() { _ = syscall.Close(fd) })
	if err := syscall.Bind(fd, &syscall.SockaddrInet4{Addr: [4]byte{127, 0, 0, 1}}); err != nil {
		t.Fatalf("bind a loopback port: %v", err)
	}
	sa, err := syscall.Getsockname(fd)
	if err != nil {
		t.Fatalf("read the bound address: %v", err)
	}
	in4, ok := sa.(*syscall.SockaddrInet4)
	if !ok {
		t.Fatalf("bound address is %T; want an IPv4 address", sa)
	}
	return netip.AddrPortFrom(netip.AddrFrom4(in4.Addr), uint16(in4.Port)).String()
}
