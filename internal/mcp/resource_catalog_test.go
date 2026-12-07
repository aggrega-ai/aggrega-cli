// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package mcp

import (
	"regexp"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/entitykind"
)

// TestCatalogResourceDescriptionNamesOnlyResidentKinds proves the catalog://
// template tells a reader only the kinds that can resolve: every kind the
// catalog retains is named in the parenthesised list, and none it does not
// retain is.
func TestCatalogResourceDescriptionNamesOnlyResidentKinds(t *testing.T) {
	desc := catalogResourceTemplate().Description
	m := regexp.MustCompile(`\(([^)]*)\)`).FindStringSubmatch(desc)
	if m == nil {
		t.Fatalf("description has no parenthesised kind list: %q", desc)
	}
	listed := map[string]bool{}
	for _, k := range strings.Split(m[1], ", ") {
		listed[k] = true
	}
	resident := map[string]bool{}
	for _, seg := range entitykind.CatalogResidentSegments() {
		resident[seg] = true
		if !listed[seg] {
			t.Errorf("resident kind %q is not named in %q", seg, m[1])
		}
	}
	for _, seg := range entitykind.Segments() {
		if !resident[seg] && listed[seg] {
			t.Errorf("kind %q is not catalog-resident but is named in %q", seg, m[1])
		}
	}
}
