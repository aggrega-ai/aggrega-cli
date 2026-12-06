// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package oci

import (
	"context"

	"oras.land/oras-go/v2/registry/remote/auth"
	"oras.land/oras-go/v2/registry/remote/credentials"

	"github.com/aggrega-ai/aggrega-cli/internal/credentialfailure"
)

// OpenCredentialStore opens the credential store every caller shares: the
// Docker-compatible configuration the registry tools read, with a credential
// helper when one is configured. allowPlaintextPut states whether a write may
// fall back to the plaintext configuration file when no helper is available;
// only the sign-in command says true, so every other caller reads and removes
// entries without ever being able to create a plaintext one. The error is the
// store's own, which can quote what the configuration file holds: a caller
// reports the failure in its own fixed words and never prints the error's text.
func OpenCredentialStore(allowPlaintextPut bool) (*credentials.DynamicStore, error) {
	return credentials.NewStoreFromDocker(credentials.StoreOptions{AllowPlaintextPut: allowPlaintextPut})
}

// storeCredential is the credential function the registry client authenticates
// with. It reads the entry for the host the registry asked about, exactly as the
// store's own credential function does, and reports a failure to read it in the
// fixed sentence credentialfailure.Unreadable composes, naming the host and the
// store's configuration file — never in the store's own words, which can quote
// the entry.
//
// A host with no entry is not a failure: the store answers it with an empty
// credential and no error, and that answer passes through unchanged.
func storeCredential(store *credentials.DynamicStore) auth.CredentialFunc {
	read := credentials.Credential(store)
	configPath := store.ConfigPath()
	return func(ctx context.Context, hostport string) (auth.Credential, error) {
		cred, err := read(ctx, hostport)
		if err != nil {
			return auth.EmptyCredential, credentialfailure.Unreadable(hostport, configPath, err)
		}
		return cred, nil
	}
}
