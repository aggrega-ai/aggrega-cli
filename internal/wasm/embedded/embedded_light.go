// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//go:build !wasip1 && light

// Package embedded is the compile-time home for Wasm plugins shipped inside
// the CLI binary. This is the light host build of the package: it embeds no
// artifacts, so the binary carries no plugin bytes and stays small. Every
// plugin resolves instead through the later tiers of the plugin-resolution
// cascade (colocated, local, workspace cache, registry), pinned by content
// digest to the lockfile. The registry is empty and Lookup always misses,
// which makes the cascade's embed tier a clean no-op for a light binary.
//
// Splitting the package this way keeps the shipped artifacts out of the light
// binary while the default build still embeds them. The default build's
// registry, decompression, and diagnostic surface live in the sibling file
// gated to the non-light host build.
package embedded

// registry is empty in a light build: no plugin bytes are embedded. Lookup and
// SeedForTest, shared with the default build, read it.
var registry = map[string][]byte{}

// URIs mirrors the default-host signature so plugin enumeration compiles for a
// light build. A light binary embeds no plugins, so it returns no built-in
// references — `plugin list` sees only configured plugins.
func URIs() []string { return nil }

// descriptorRegistry holds descriptors a test seeds; a light binary embeds none.
// LookupDescriptor and SeedDescriptorForTest, shared with the default build, read it.
var descriptorRegistry = map[string][]byte{}

// LookupEntity mirrors the default-host signature so provider resolution
// compiles for a light build. A light binary embeds no entities, so it always
// misses and resolution continues through the catalog/registry tiers.
func LookupEntity(uri string) ([]byte, bool) { return nil, false }

// EntityURIs mirrors the default-host signature so embedded-entity enumeration
// compiles for a light build. A light binary embeds no entities, so it returns
// none.
func EntityURIs() []string { return nil }

// ContentDigests mirrors the default-host signature so an embedded-set retain
// caller compiles for a light build. A light binary embeds no plugins, so it
// returns no digests.
func ContentDigests() []string { return nil }

// MissingGuests mirrors the default-host signature so the command line's check
// for an incomplete embed tier compiles for a light build. A light binary embeds
// no guests by design, so it lacks none.
func MissingGuests() []string { return nil }
