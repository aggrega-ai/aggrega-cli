// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package catalog

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/oci"
)

// TestRecipeCatalogShellRefusesAComponentRead pins that the Catalog shell the lazy
// backing builds, which carries no Component index, refuses every read of that
// index instead of answering as if the workspace held no such Component. The
// workspace holds a Component the eager catalog finds, so an empty answer from the
// shell would read as absence.
func TestRecipeCatalogShellRefusesAComponentRead(t *testing.T) {
	ws := t.TempDir()
	cd := filepath.Join(ws, "catalog")
	writeCatalogFile(t, cd, "base.yaml", ancestryBaseCompYAML)

	// Calibration: the eager catalog holds the Component the shell's reads ask for.
	eager, err := LoadAll(ws, cd)
	if err != nil {
		t.Fatalf("eager load: %v", err)
	}
	if _, ok := eager.componentOfType("core/ancestry/base:1.0.0"); !ok {
		t.Fatal("calibration: the eager catalog does not hold core/ancestry/base:1.0.0")
	}

	shell := NewLazyLookup(ws, ".aggrega/cache", []string{cd}, nil).recipeCatalog()

	reads := map[string]func(){
		"resolveComponentKey": func() { shell.resolveComponentKey("core/ancestry/base:1.0.0") },
		"componentOfType":     func() { shell.componentOfType("core/ancestry/base:1.0.0") },
		"ComponentAncestry":   func() { _, _ = shell.ComponentAncestry("core/ancestry/base:1.0.0") },
		"ComponentVersions":   func() { shell.ComponentVersions("core/ancestry/base") },
		"RecipesImplementing": func() { shell.RecipesImplementing("core/ancestry/base") },
		"WithoutEntitiesAuthoredIn": func() {
			shell.WithoutEntitiesAuthoredIn(func(string) bool { return false })
		},
		"validateSchemaPillarsPass": func() { _ = shell.validateSchemaPillarsPass() },
		"resolveAllExtendsFrom":     func() { shell.resolveAllExtendsFrom(extendsParents{}) },
	}
	for name, read := range reads {
		t.Run(name, func(t *testing.T) {
			defer func() {
				got := fmt.Sprint(recover())
				if !strings.Contains(got, "components not loaded") {
					t.Errorf("%s on the shell must refuse with a components-not-loaded halt; recovered %q", name, got)
				}
			}()
			read()
		})
	}
}

// shellMissPuller reports every registry fetch as a miss.
type shellMissPuller struct{}

func (shellMissPuller) Pull(_ context.Context, reference, tag string) (*oci.PullResult, error) {
	return nil, fmt.Errorf("fetch %s:%s: %w", reference, tag, oci.ErrFetchNotFound())
}

func (shellMissPuller) RegistryPrefix() string { return "hub.aggrega.ai" }

// TestLazyClosureLookupAbsentComponentIsNotFound pins that a Component reference no
// catalog directory holds resolves through the lazy closure lookup as NotFound with
// no error and no panic, under the Component hint and under no hint, even though the
// lookup's tier-1 base is the Component-less shell.
func TestLazyClosureLookupAbsentComponentIsNotFound(t *testing.T) {
	ws := t.TempDir()
	cd := filepath.Join(ws, "catalog")
	writeCatalogFile(t, cd, "base.yaml", ancestryBaseCompYAML)

	lookup := NewLazyLookup(ws, ".aggrega/cache", []string{cd}, nil).
		ClosureLookup(shellMissPuller{}, ws, ".aggrega/cache", nil, nil, nil)

	for _, hint := range []string{"component", ""} {
		t.Run("hint="+hint, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("resolving an absent Component panicked: %v", r)
				}
			}()
			res, err := lookup.ResolveCatalogEntity(context.Background(), "core/absent/nothing:1.0.0", hint)
			if err != nil {
				t.Fatalf("ResolveCatalogEntity: %v", err)
			}
			if !res.NotFound {
				t.Errorf("got resolution %+v; want NotFound", res)
			}
		})
	}
}
