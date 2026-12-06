// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package oci

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"oras.land/oras-go/v2/registry/remote/auth"
	"oras.land/oras-go/v2/registry/remote/credentials"
)

// TestOpenCredentialStore_PlaintextPutIsAnExplicitChoice pins the two option
// sets the one constructor serves: with no credential helper configured, a store
// opened without the plaintext choice refuses a write and leaves the
// configuration file as it was, and one opened with it writes the entry.
func TestOpenCredentialStore_PlaintextPutIsAnExplicitChoice(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DOCKER_CONFIG", dir)
	cfgPath := filepath.Join(dir, "config.json")
	cred := auth.Credential{Username: "fake-user", Password: "fake-pass"}
	ctx := context.Background()

	refusing, err := OpenCredentialStore(false)
	if err != nil {
		t.Fatalf("OpenCredentialStore(false): %v", err)
	}
	if err := refusing.Put(ctx, "registry.example.test", cred); !errors.Is(err, credentials.ErrPlaintextPutDisabled) {
		t.Fatalf("Put through a store opened with false = %v; want ErrPlaintextPutDisabled", err)
	}
	if _, statErr := os.Stat(cfgPath); !os.IsNotExist(statErr) {
		t.Fatalf("the refused Put left a configuration file behind (stat error %v)", statErr)
	}

	writing, err := OpenCredentialStore(true)
	if err != nil {
		t.Fatalf("OpenCredentialStore(true): %v", err)
	}
	if err := writing.Put(ctx, "registry.example.test", cred); err != nil {
		t.Fatalf("Put through a store opened with true: %v", err)
	}
	got, err := writing.Get(ctx, "registry.example.test")
	if err != nil || got != cred {
		t.Fatalf("Get after Put = %v, %v; want the stored credential", got, err)
	}
}
