//go:build !unix

// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package nettest

import (
	"net"
	"testing"
)

// refusedLoopbackAddr binds a loopback port and releases it at once. This
// platform offers no way to hold a port without listening, so a sibling test can
// in principle inherit the port between the release and the caller's dial.
func refusedLoopbackAddr(t testing.TB) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("bind a loopback port: %v", err)
	}
	addr := l.Addr().String()
	if err := l.Close(); err != nil {
		t.Fatalf("release the loopback port: %v", err)
	}
	return addr
}
