// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	"errors"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/digest"
	"github.com/aggrega-ai/aggrega-cli/pkg/oci"
	"github.com/aggrega-ai/aggrega-cli/pkg/pluginpath"
)

// TestVerdictLookupFallsThroughWhenTheCascadeHoldsNoArtifact holds the combinator
// to its contract against the REAL cascade rather than a stand-in error: a verdict
// gate the entity-fronted cascade cannot serve — its artifact is in none of the
// tiers — resolves from the pull-populated cache instead, and a real fault in the
// base (bytes that do not match a recorded digest) halts without consulting the
// cache.
//
// The base is built the way the build builds it, so whatever condition the cascade
// raises when it runs out of tiers is the one this reads; a combinator that stopped
// recognising that condition would turn every cache-served verdict gate into a halt,
// and this is the test that would say so.
func TestVerdictLookupFallsThroughWhenTheCascadeHoldsNoArtifact(t *testing.T) {
	const artifactRef = "governance/verdict-probe"

	exhausted := pluginpath.NewResolver(pluginpath.ResolutionContext{
		WorkspaceRoot: t.TempDir(),
		CacheDir:      ".aggrega/cache",
	}, pluginpath.PinPostureNone, pluginpath.PinMaps{})

	drifted := func() pluginpath.Resolver {
		ws := t.TempDir()
		if err := oci.WriteCached(ws, ".aggrega/cache", oci.PluginArtifactKind(), artifactRef, "", []byte("drifted-bytes")); err != nil {
			t.Fatalf("seed cache: %v", err)
		}
		return pluginpath.NewResolver(pluginpath.ResolutionContext{WorkspaceRoot: ws, CacheDir: ".aggrega/cache"},
			pluginpath.PinPostureLockfile, pluginpath.PinMaps{Pins: map[string]string{
				artifactRef: digest.ContentDigest([]byte("the-recorded-bytes")),
			}})
	}()

	cases := []struct {
		name         string
		base         pluginpath.Lookup
		wantFallback bool
	}{
		{"the cascade holds the artifact in no tier", exhausted.Resolve, true},
		{"the cascade's bytes do not match the recorded digest", drifted.Resolve, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			consulted := false
			lookup := VerdictLookup(tc.base, func(string) (pluginpath.ResolvedPlugin, error) {
				consulted = true
				return pluginpath.ResolvedPlugin{URI: artifactRef, Bytes: []byte("cache-served")}, nil
			})
			got, err := lookup(artifactRef)
			if consulted != tc.wantFallback {
				t.Fatalf("cache consulted = %v; want %v (base error: %v)", consulted, tc.wantFallback, err)
			}
			if tc.wantFallback {
				if err != nil || string(got.Bytes) != "cache-served" {
					t.Fatalf("want the cache-served plugin; got %+v, %v", got, err)
				}
				return
			}
			if !errors.Is(err, oci.ErrFetchIntegrity()) {
				t.Fatalf("a drifted base must halt with its own integrity fault; got %v", err)
			}
		})
	}
}

// TestDualAttachedPluginIsGovernedByTheLockfilePinAtTheVerdictSocket pins the
// base-first order of VerdictLookup for a plugin attached at a verdict role and
// a transform role. The test hands a pluginpath resolver with a lockfile pin
// straight to VerdictLookup, which asks the base resolver first; with the pin
// present the base answers, so the trust-record cache read is not consulted.
// The dual-attached plugin reaches this base-first path because its lockfile
// row answers in the cascade; the test does not run that cascade itself. A
// change that made the verdict socket consult the record here would fail this
// test, and is a decision to take deliberately.
func TestDualAttachedPluginIsGovernedByTheLockfilePinAtTheVerdictSocket(t *testing.T) {
	const artifactRef = "governance/dual-attached"
	lockfilePinned := []byte("the-lockfile-pinned-bytes")

	ws := t.TempDir()
	if err := oci.WriteCached(ws, ".aggrega/cache", oci.PluginArtifactKind(), artifactRef, "", lockfilePinned); err != nil {
		t.Fatalf("seed cache: %v", err)
	}
	base := pluginpath.NewResolver(pluginpath.ResolutionContext{WorkspaceRoot: ws, CacheDir: ".aggrega/cache"},
		pluginpath.PinPostureLockfile, pluginpath.PinMaps{Pins: map[string]string{
			artifactRef: digest.ContentDigest(lockfilePinned),
		}})

	consulted := false
	lookup := VerdictLookup(base.Resolve, func(string) (pluginpath.ResolvedPlugin, error) {
		consulted = true
		return pluginpath.ResolvedPlugin{}, ErrVerdictPluginTrustMismatch()
	})
	got, err := lookup(artifactRef)
	if err != nil {
		t.Fatalf("the lockfile-pinned plugin did not resolve at the verdict socket: %v", err)
	}
	if consulted {
		t.Error("the record-comparing cache read ran for a plugin the lockfile pins")
	}
	if string(got.Bytes) != string(lockfilePinned) {
		t.Errorf("bytes = %q; want the lockfile-pinned bytes", got.Bytes)
	}
}
