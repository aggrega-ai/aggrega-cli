// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package catalog

import (
	"os"
	"regexp"
	"sort"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/entitykind"
)

// loaderRetainedKinds reads the kinds the loader writes retained bytes for from
// the loader's own source: one entry per kind named at an entityBytes write.
func loaderRetainedKinds(t *testing.T) []string {
	t.Helper()
	src, err := os.ReadFile("catalog.go")
	if err != nil {
		t.Fatalf("read loader source: %v", err)
	}
	seen := map[string]bool{}
	for _, m := range regexp.MustCompile(`c\.entityBytes\[entityBytesKey\("([A-Za-z]+)"`).FindAllSubmatch(src, -1) {
		seen[string(m[1])] = true
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// residentDrift returns the disagreements between the kinds the index marks
// resident and the kinds the loader retains.
func residentDrift(resident map[string]bool, retained []string) []string {
	var drift []string
	got := map[string]bool{}
	for _, k := range retained {
		got[k] = true
		if !resident[k] {
			drift = append(drift, "the loader retains "+k+" but the kind index does not mark it resident")
		}
	}
	var marked []string
	for k := range resident {
		marked = append(marked, k)
	}
	sort.Strings(marked)
	for _, k := range marked {
		if !got[k] {
			drift = append(drift, "the kind index marks "+k+" resident but the loader does not retain it")
		}
	}
	return drift
}

func residentKindSet() map[string]bool {
	out := map[string]bool{}
	for _, e := range entitykind.Entries() {
		if e.CatalogResident {
			out[string(e.Kind)] = true
		}
	}
	return out
}

// TestEveryResidentKindIsServedByTheCatalogIndex proves the kind index's
// catalog-resident mark and the loader's retained kinds are the same set, and
// that the comparison fails when the table is wrong.
func TestEveryResidentKindIsServedByTheCatalogIndex(t *testing.T) {
	retained := loaderRetainedKinds(t)
	if len(retained) == 0 {
		t.Fatal("found no retained kind in the loader source; the pattern no longer matches it")
	}
	if drift := residentDrift(residentKindSet(), retained); len(drift) != 0 {
		t.Fatalf("resident kinds disagree with the loader: %v", drift)
	}

	flipped := residentKindSet()
	flipped[string(entitykind.Release)] = true
	if drift := residentDrift(flipped, retained); len(drift) != 1 {
		t.Fatalf("a table marking Release resident reported %v, want exactly one disagreement", drift)
	}
	delete(flipped, string(entitykind.Release))
	delete(flipped, string(entitykind.Plugin))
	if drift := residentDrift(flipped, retained); len(drift) != 1 {
		t.Fatalf("a table without Plugin reported %v, want exactly one disagreement", drift)
	}
}
