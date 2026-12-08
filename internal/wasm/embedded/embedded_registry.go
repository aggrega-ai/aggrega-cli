// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//go:build !wasip1

package embedded

// The lookups and test seams below are the same for the default and the light
// host build; each build file declares only its own registry and descriptorRegistry
// maps (populated at init in the default build, empty in the light build).

// PackageDir is this package's directory relative to the module root. The
// default build embeds its plugins' guests from under it, and `go generate` run
// on it writes them there.
const PackageDir = "internal/wasm/embedded"

// Lookup returns the embedded bytes for uri and whether the URI is embedded.
// A hit yields a defensive copy so a caller cannot mutate the embedded bytes
// backing every future resolution of the same URI.
func Lookup(uri string) ([]byte, bool) {
	b, ok := registry[uri]
	if !ok {
		return nil, false
	}
	out := make([]byte, len(b))
	copy(out, b)
	return out, true
}

// LookupDescriptor returns the build-extracted describe() descriptor JSON for
// uri and whether one is registered. A hit yields a defensive copy so a caller
// cannot mutate the embedded bytes backing every future lookup of the same URI.
// A miss — an unregistered URI, or a tree built before the descriptor assets
// were generated — returns false, and the caller falls back to loading and
// describing the guest rather than reporting stale or empty metadata.
func LookupDescriptor(uri string) ([]byte, bool) {
	b, ok := descriptorRegistry[uri]
	if !ok {
		return nil, false
	}
	out := make([]byte, len(b))
	copy(out, b)
	return out, true
}

// SeedForTest registers uri→bytes in the embedded set and returns a function
// that removes it, restoring the prior state. It exists so a test in another
// package can register an isolated URI→bytes pair — for example a tampered-bytes
// variant that must not disturb the production embedded set. It is test-only:
// the production wiring populates the registry at init, never through this seam.
func SeedForTest(uri string, b []byte) (restore func()) {
	prev, had := registry[uri]
	registry[uri] = b
	return func() {
		if had {
			registry[uri] = prev
			return
		}
		delete(registry, uri)
	}
}

// SeedDescriptorForTest registers uri→describe() descriptor JSON and returns a
// function that removes it, restoring the prior state. It exists so a test in
// another package can give a URI a descriptor whose version differs from the
// entity that fronts it. It is test-only.
func SeedDescriptorForTest(uri string, b []byte) (restore func()) {
	prev, had := descriptorRegistry[uri]
	descriptorRegistry[uri] = b
	return func() {
		if had {
			descriptorRegistry[uri] = prev
			return
		}
		delete(descriptorRegistry, uri)
	}
}
