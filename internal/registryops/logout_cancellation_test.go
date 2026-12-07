// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package registryops

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"oras.land/oras-go/v2/registry/remote/auth"
)

// TestAnInterruptedLogoutLeavesTheStoreAsItFoundIt states that a removal whose
// context is withdrawn before the write reaches the plaintext credential file
// changes nothing there. The file store ignores its context, so Logout itself
// must check it immediately before the delete.
func TestAnInterruptedLogoutLeavesTheStoreAsItFoundIt(t *testing.T) {
	dir := t.TempDir()
	const reg = "registry.example.com"
	store := dockerStoreIn(t, dir)
	if err := store.Put(context.Background(), reg, auth.Credential{Username: "alice", Password: "s3cret"}); err != nil {
		t.Fatalf("seeding the store: %v", err)
	}
	file := filepath.Join(dir, "config.json")
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("reading the seeded store file: %v", err)
	}

	withdrawn, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = Logout(withdrawn, LogoutOptions{Registry: reg, Store: dockerStoreIn(t, dir)})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("a withdrawn logout returned %v; want an error wrapping context.Canceled", err)
	}
	after, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("reading the store file after the interrupted logout: %v", err)
	}
	if !bytes.Equal(before, after) {
		t.Errorf("an interrupted logout rewrote the store file; it must stay byte-identical")
	}

	// Control: a live context removes the entry, so the assertions above are
	// about the withdrawal and not about a logout that never works.
	if _, err := Logout(context.Background(), LogoutOptions{Registry: reg, Store: dockerStoreIn(t, dir)}); err != nil {
		t.Fatalf("the live-context control failed: %v", err)
	}
	got, err := dockerStoreIn(t, dir).Get(context.Background(), reg)
	if err != nil {
		t.Fatalf("Get after the control logout: %v", err)
	}
	if got.Username != "" || got.Password != "" {
		t.Fatalf("the live-context control left the credential in place; it must remove it")
	}
}
