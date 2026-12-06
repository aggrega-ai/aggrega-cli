// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//go:build unix

package filelock

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// Acquire takes an exclusive advisory lock on lockPath and returns a release
// function the caller invokes once the work the lock guards has finished. The
// acquire BLOCKS until the lock is available, so a second holder waits its turn
// rather than proceeding unprotected.
//
// The lock file's parent directory is created if it does not exist, so a caller
// can name a lock inside a scratch area that no build has populated yet.
//
// It is best-effort: on any failure to create the directory, open the file or
// take the lock it returns a release that does nothing, degrading to no
// cross-process serialization rather than failing the caller.
//
// The lock is advisory, so it serializes only participants that ask for it. It
// therefore protects a directory from concurrent writers that all route through
// this helper, and not from an unrelated process writing the same directory
// directly.
func Acquire(lockPath string) func() {
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o755); err != nil {
		return func() {}
	}
	return Lock(lockPath)
}

// Lock is Acquire without the directory creation: it BLOCKS until it holds an
// exclusive lock on lockPath and returns the release function, and it creates
// the lock file but never a directory. A lock file whose directory does not
// exist cannot be opened, so the lock degrades to a release that does nothing.
//
// It is best-effort in the same way as Acquire: any failure to open the file or
// take the lock returns a release that does nothing.
func Lock(lockPath string) func() {
	release, _ := lock(lockPath, unix.LOCK_EX)
	return release
}

// LockShared is the reader's half of a lock whose writers hold it exclusively.
// On unix it takes nothing and returns a release that does nothing: a rename
// replaces a file's name while a reader holds the old file open, and that reader
// goes on reading the bytes it opened, so a reader can neither make a writer's
// rename fail nor be refused by one. The writers' own exclusive lock is what
// keeps the file whole. On Windows the same call takes a shared lock.
func LockShared(lockPath string) func() {
	return func() {}
}

// TryLock takes an exclusive lock on lockPath WITHOUT waiting for it and
// reports whether it did. When another holder has the lock it returns at once,
// reporting false, so a caller guarding work that only one participant needs to
// do can skip it rather than queue behind it. Like Lock, it creates the lock
// file but never a directory.
//
// Any failure to open the file or take the lock also reports false, with a
// release that does nothing, so the caller's skip path covers an unusable lock
// file as well as a held one.
func TryLock(lockPath string) (func(), bool) {
	return lock(lockPath, unix.LOCK_EX|unix.LOCK_NB)
}

// lock is the one place a lock is taken on unix. It opens lockPath, creating
// the file if needed, and flocks it with how, which chooses between waiting for
// the lock and failing at once when it is held. On any failure it returns a
// release that does nothing and false.
func lock(lockPath string, how int) (func(), bool) {
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return func() {}, false
	}
	fd := int(f.Fd())
	if err := unix.Flock(fd, how); err != nil {
		_ = f.Close()
		return func() {}, false
	}
	return func() {
		_ = unix.Flock(fd, unix.LOCK_UN)
		_ = f.Close()
	}, true
}
