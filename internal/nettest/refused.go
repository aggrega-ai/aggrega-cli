// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// Package nettest holds helpers for tests that need a network condition.
package nettest

import "testing"

// RefusedLoopbackAddr returns a loopback address nothing listens on, so a
// connection to it is refused by this machine and nothing leaves it. The address
// stays held until the test's cleanup runs: no other test or process can bind it
// in the meantime.
//
// Closing the port instead, however quickly, lets a sibling test or another
// package's process inherit it and answer, which is why it is held. Where the
// platform cannot hold a port without listening, the fallback in
// refused_other.go releases it.
func RefusedLoopbackAddr(t testing.TB) string {
	t.Helper()
	return refusedLoopbackAddr(t)
}
