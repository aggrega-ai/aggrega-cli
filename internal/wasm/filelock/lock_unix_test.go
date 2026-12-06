// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//go:build unix

package filelock

import (
	"path/filepath"
	"testing"
)

// TestTryLockFailsWhileAnotherHolderHasIt proves TryLock never waits: while one
// holder has the lock a second attempt reports false at once, and after the
// release a third attempt gets it.
func TestTryLockFailsWhileAnotherHolderHasIt(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "try.lock")

	release, ok := TryLock(lockPath)
	if !ok {
		t.Fatal("the first TryLock on a free lock file reported false")
	}
	if _, second := TryLock(lockPath); second {
		t.Fatal("a second TryLock took the lock while the first still held it")
	}
	release()

	release, third := TryLock(lockPath)
	if !third {
		t.Fatal("TryLock reported false after the holder released")
	}
	release()
}
