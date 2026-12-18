// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer"
	"github.com/aggrega-ai/aggrega-cli/pkg/egress"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/lockfile"
	"github.com/aggrega-ai/aggrega-cli/pkg/oci"
	"github.com/aggrega-ai/aggrega-cli/pkg/recipepin"
)

// TestOfflineEgressRoutesToFetchErrorFamily proves the offline-egress refusal
// is classified into the FETCH_ERROR family by the source-resolution error
// classifier, and that the classified message adds the clause only a build has:
// populate the cache from a connected environment. The refusal's own remedy, the
// flag and the key, is carried by the refusal where it is raised.
func TestOfflineEgressRoutesToFetchErrorFamily(t *testing.T) {
	t.Parallel()
	wrapped := fmt.Errorf("fetch referrers: %w", egress.OfflineRefusal())
	ce, ok := renderer.WrapSourceResolutionErrorForTest(wrapped)
	if !ok {
		t.Fatal("wrapped ErrOfflineEgress did not produce a CompilerError")
	}
	if ce.Category() != cerrors.FetchError {
		t.Errorf("Category = %q; want FETCH_ERROR for an offline-egress refusal", ce.Category())
	}
	if !errors.Is(ce, egress.ErrOfflineEgress()) {
		t.Errorf("classified error no longer detects ErrOfflineEgress in its chain")
	}
	text, _ := renderer.WrapSourceResolutionErrorForTest(wrapped)
	if want := "aggrega pull --release <release>"; !strings.Contains(cerrors.CauseChain(text), want) {
		t.Errorf("classified message %q lacks the build's clause %q", cerrors.CauseChain(text), want)
	}
	if got := strings.Count(cerrors.CauseChain(text), egress.OfflineRemedy); got != 1 {
		t.Errorf("classified message carries the refusal's remedy %d times, want once: %q", got, cerrors.CauseChain(text))
	}
}

// These tests cover the orchestrator's category routing for fetch
// failures: a Recipe with a remote source whose lockfile entry is
// missing OR whose cached archive is tampered MUST surface as a
// *cerrors.CompilerError with Category == FetchError, and the
// resulting error message MUST include the operator-actionable
// remediation pointer (`aggrega pull --upgrade` for integrity
// failures; verify URL/version for missing entries).

func TestRenderAll_FetchErrorCategoryOnMissingLockfileEntry(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	// No cache slot seeded; lockfile carries no source-artifact
	// entries. The Recipe's structured source is a remote URI, so the
	// orchestrator routes to resolveSourceForNode, which calls into
	// sourcecache.LookupAndExtract and bottoms out with
	// ErrFetchNotFound.

	input := integrationInput(t, root, "core/compute/api-server", "api", "helm", "sha256:nope", "oci://nonexistent/chart", "9.9.9")
	// Drop the populated SourceArtifacts entry — the integration helper
	// seeds one; for this test we want NO entry matching the Recipe.
	input.Lockfile = &lockfile.Lockfile{
		Version:     1,
		Release:     "./r.yaml",
		GeneratedAt: "2026-05-22T10:00:00Z",
	}
	lookup := structuredSourceRecipeLookup("helm", "helm-oci-chart", "oci://nonexistent/chart", "9.9.9")

	_, err := renderer.RenderAll(context.Background(), input, lookup, testHelmFactory(t))
	if err == nil {
		t.Fatal("expected error when lockfile entry is missing; got nil")
	}
	var compilerErr *cerrors.CompilerError
	if !errors.As(err, &compilerErr) {
		t.Fatalf("error should be a *cerrors.CompilerError; got %T: %v", err, err)
	}
	if compilerErr.Category() != cerrors.FetchError {
		t.Errorf("Category = %q; want FETCH_ERROR (got non-fetch routing for a fetch sentinel)", compilerErr.Category())
	}
}

func TestRenderAll_FetchErrorIncludesRemediationOnTamperedArchive(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	chart := minimalHelmChartContents()
	blob := buildIntegrationTGZ(t, chart)
	digest := integrationDigest(blob)
	seedIntegrationCacheSlot(t, root, "helm-oci-chart", "oci://r/c", "1.0.0", blob, digest)

	// Tamper the blob.tgz AFTER seeding so the metadata.yaml still
	// records the original digest but the on-disk bytes mismatch.
	// LookupAndExtract's first digest gate (blob vs lockfile) catches
	// this and returns ErrFetchIntegrity.
	slot := filepath.Join(root, ".aggrega/cache/source-artifacts/helm-oci-chart")
	// SlotPath would give us the exact directory, but we can write the
	// tampered blob via the well-known relative path under root: scan
	// for the blob.tgz under the slot tree.
	var blobPath string
	_ = filepath.Walk(slot, func(p string, _ os.FileInfo, _ error) error {
		if filepath.Base(p) == "blob.tgz" {
			blobPath = p
		}
		return nil
	})
	if blobPath == "" {
		t.Fatalf("blob.tgz not found under %s", slot)
	}
	if err := os.WriteFile(blobPath, []byte("tampered\n"), 0o644); err != nil {
		t.Fatalf("tamper write: %v", err)
	}

	input := integrationInput(t, root, "core/compute/api-server", "api", "helm", digest, "oci://r/c", "1.0.0")
	lookup := structuredSourceRecipeLookup("helm", "helm-oci-chart", "oci://r/c", "1.0.0")

	_, err := renderer.RenderAll(context.Background(), input, lookup, testHelmFactory(t))
	if err == nil {
		t.Fatal("expected error when archive is tampered; got nil")
	}
	var compilerErr *cerrors.CompilerError
	if !errors.As(err, &compilerErr) {
		t.Fatalf("error should be a *cerrors.CompilerError; got %T", err)
	}
	if compilerErr.Category() != cerrors.FetchError {
		t.Errorf("Category = %q; want FETCH_ERROR for tampered archive", compilerErr.Category())
	}
	if !strings.Contains(compilerErr.Error(), "aggrega pull --upgrade") {
		t.Errorf("error should include 'aggrega pull --upgrade' remediation; got %q", compilerErr.Error())
	}
}

// TestServerErrorRoutesToFetchErrorFamily proves a registry's server error
// classifies as FETCH_ERROR, as the other fetch conditions do.
func TestServerErrorRoutesToFetchErrorFamily(t *testing.T) {
	t.Parallel()
	wrapped := fmt.Errorf("source descent: %w", oci.ErrFetchServerError())
	ce, ok := renderer.WrapSourceResolutionErrorForTest(wrapped)
	if !ok {
		t.Fatal("wrapped ErrFetchServerError did not produce a CompilerError")
	}
	if ce.Category() != cerrors.FetchError {
		t.Errorf("Category = %q; want FETCH_ERROR for a registry server error", ce.Category())
	}
	if !errors.Is(ce, oci.ErrFetchServerError()) {
		t.Errorf("classified error no longer detects ErrFetchServerError in its chain")
	}
}

// TestInterruptedTransferRoutesToFetchErrorFamily proves a transfer that broke
// off classifies as FETCH_ERROR, as the other fetch conditions do.
func TestInterruptedTransferRoutesToFetchErrorFamily(t *testing.T) {
	t.Parallel()
	wrapped := fmt.Errorf("source descent: %w", oci.ErrFetchInterrupted())
	ce, ok := renderer.WrapSourceResolutionErrorForTest(wrapped)
	if !ok {
		t.Fatal("wrapped ErrFetchInterrupted did not produce a CompilerError")
	}
	if ce.Category() != cerrors.FetchError {
		t.Errorf("Category = %q; want FETCH_ERROR for an interrupted transfer", ce.Category())
	}
	if !errors.Is(ce, oci.ErrFetchInterrupted()) {
		t.Errorf("classified error no longer detects ErrFetchInterrupted in its chain")
	}
}

// TestWrapSourceResolutionKeepsTheCategoryACauseCarries proves the
// source-resolution classifier files a failure under the category the condition
// beneath it carries, reads the category off the chain rather than the message,
// and falls back to TRANSLATION_ERROR only where nothing beneath carries one; a
// fetch sentinel stays FETCH_ERROR with its remedy.
func TestWrapSourceResolutionKeepsTheCategoryACauseCarries(t *testing.T) {
	t.Parallel()
	categorised := cerrors.Wrap(recipepin.ErrLocalSourceContentMismatch(), cerrors.CatalogError,
		cerrors.SourceLocation{File: "/ws/recipe.yaml"}, "a local source file moved")
	cases := []struct {
		name string
		err  error
		want cerrors.Category
		is   error
	}{
		{"a catalog-category cause keeps CATALOG_ERROR", fmt.Errorf("resolving: %w", categorised),
			cerrors.CatalogError, recipepin.ErrLocalSourceContentMismatch()},
		{"a plain error stays TRANSLATION_ERROR", errors.New("plain failure"), cerrors.TranslationError, nil},
		{"a fetch sentinel stays FETCH_ERROR", fmt.Errorf("source descent: %w", oci.ErrFetchNotFound()),
			cerrors.FetchError, oci.ErrFetchNotFound()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ce, ok := renderer.WrapSourceResolutionErrorForTest(tc.err)
			if !ok {
				t.Fatal("the wrap did not produce a CompilerError")
			}
			if ce.Category() != tc.want {
				t.Errorf("Category = %q; want %q", ce.Category(), tc.want)
			}
			if tc.is != nil && !errors.Is(ce, tc.is) {
				t.Errorf("the classified error no longer matches its condition")
			}
			if tc.want == cerrors.FetchError && !strings.Contains(cerrors.CauseChain(ce), "remediation:") {
				t.Errorf("a fetch failure lost its remedy: %q", cerrors.CauseChain(ce))
			}
		})
	}
}
