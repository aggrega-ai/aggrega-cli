// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package topology

import (
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
)

// placementRemedies is the remedy each placement and resolution condition's
// findings carry. The registered sentence states the fault; the finding says
// what to change where it was raised.
var placementRemedies = map[string]string{
	"unplaced-sub-module":           "Route it into a boundary under `aggregates`, or name its components there under `components`",
	"unplaced-component":            "Name it under a boundary's `components`, or place the sub-module that contributes it under `aggregates`",
	"unresolved-boundary-component": "Correct the name, or remove the entry",
}

// assertPlacementRemedy fails unless every violation carries the remedy declared
// for the condition it reports.
func assertPlacementRemedy(t *testing.T, code string, violations []*resolver.ResolverError) {
	t.Helper()
	want, ok := placementRemedies[code]
	if !ok {
		t.Fatalf("no remedy declared for %q", code)
	}
	if len(violations) == 0 {
		t.Fatalf("no violations to read the remedy from for %q", code)
	}
	for _, v := range violations {
		if !strings.Contains(v.Advice, want) {
			t.Errorf("%s finding advice = %q; want it to carry %q", code, v.Advice, want)
		}
		if !strings.Contains(v.Error(), want) {
			t.Errorf("%s finding renders %q; want it to carry %q", code, v.Error(), want)
		}
	}
}
