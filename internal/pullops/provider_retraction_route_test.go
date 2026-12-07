// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package pullops

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/catalog"
)

// TestProviderRetractionRouteNamesTheHandAuthoredEntry holds the halt a provider
// binding meets when every published version is withdrawn to name the way forward:
// the plugins.providers entry the author writes with an explicit version.
func TestProviderRetractionRouteNamesTheHandAuthoredEntry(t *testing.T) {
	cause := fmt.Errorf("%w: registry.example/plugin/helm: retracted: 1.0.0 (gone)", catalog.ErrAllVersionsRetracted())
	got := withProviderRetractionRoute(cause).Error()
	for _, want := range []string{"plugins.providers", ".aggrega-config.yaml", "explicit version", "provider/<name>:<version>"} {
		if !strings.Contains(got, want) {
			t.Errorf("route must name %q; got %q", want, got)
		}
	}
}

// TestProviderRetractionRouteKeepsTheHaltIdentity holds the wrapped halt to the
// same sentinel the unwrapped one carries, and leaves any other failure untouched.
func TestProviderRetractionRouteKeepsTheHaltIdentity(t *testing.T) {
	cause := fmt.Errorf("%w: registry.example/plugin/helm: retracted: 1.0.0", catalog.ErrAllVersionsRetracted())
	if !errors.Is(withProviderRetractionRoute(cause), catalog.ErrAllVersionsRetracted()) {
		t.Fatal("the routed halt must still be ErrAllVersionsRetracted")
	}
	other := errors.New("registry unreachable")
	if got := withProviderRetractionRoute(other); got != other {
		t.Fatalf("an unrelated failure must pass through unchanged; got %v", got)
	}
	if withProviderRetractionRoute(nil) != nil {
		t.Fatal("nil must stay nil")
	}
}
