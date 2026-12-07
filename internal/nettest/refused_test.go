// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package nettest

import (
	"errors"
	"net"
	"syscall"
	"testing"
	"time"
)

// TestRefusedLoopbackAddrCannotBeBoundWhileHeld holds the helper to its
// contract: while the address is held, no other socket can bind it and a dial is
// refused; once the test's cleanup has run, the address can be bound again.
func TestRefusedLoopbackAddrCannotBeBoundWhileHeld(t *testing.T) {
	var addr string
	t.Run("held", func(t *testing.T) {
		addr = RefusedLoopbackAddr(t)

		l, err := net.Listen("tcp", addr)
		if err == nil {
			l.Close()
			t.Fatalf("bound %s while the helper holds it; want address in use", addr)
		}
		if !errors.Is(err, syscall.EADDRINUSE) {
			t.Fatalf("bind %s: %v; want address in use", addr, err)
		}

		conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
		if err == nil {
			conn.Close()
			t.Fatalf("dialed %s while the helper holds it; want connection refused", addr)
		}
		if !errors.Is(err, syscall.ECONNREFUSED) {
			t.Fatalf("dial %s: %v; want connection refused", addr, err)
		}
	})

	l, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("bind %s after cleanup: %v; want it released", addr, err)
	}
	l.Close()
}
