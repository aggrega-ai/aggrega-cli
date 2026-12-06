// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	"errors"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// The rule over an attachment a Release boundary writes with no type.
func TestTheBoundaryAttachmentTypeRuleReportsAnAttachmentNamingNoType(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		deployed string
		raised   []string
	}{
		{
			name: "an empty type is reported at the attachment",
			deployed: `    edge:
      directory: ./output
      features:
        audit:
          type: ""
`,
			raised: []string{".spec.boundaries.edge.features.audit"},
		},
		{
			name: "a type left out is reported at the attachment",
			deployed: `    edge:
      directory: ./output
      features:
        audit:
          description: no type written
`,
			raised: []string{".spec.boundaries.edge.features.audit"},
		},
		{
			name: "a nested boundary names every level, and a typed attachment beside it is not reported",
			deployed: `    edge:
      directory: ./output
      features:
        audit:
          type: core/audit:1.0.0
      boundaries:
        inner:
          directory: ./output
          features:
            tracing:
              type: ""
`,
			raised: []string{".spec.boundaries.edge.boundaries.inner.features.tracing"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			na := normalized(t, socketAggregate(types.OrderedMap[types.FeatureInstance]{}))
			release := loadRelease(t, releaseDocument(tc.deployed))
			view := newNormalizedView(na, release, socketNameRuleCatalog(), nil)
			coordinates := newCoordinateSet(view)

			objections, err := constraint.RunOnBoundaryAttachments[constraint.NormalizedView](
				nil, coordinates, coordinates, view, boundaryAttachmentNamesItsType)
			if err != nil {
				t.Fatalf("the scope walk returned an error: %v", err)
			}
			if got := locatorsOf(objections); !equalStrings(got, tc.raised) {
				t.Errorf("raised sequence = %v; want %v", got, tc.raised)
			}
			for _, o := range objections {
				if !errors.Is(o.Sentinel(), ErrNoRecipeResolved()) {
					t.Errorf("an objection carries %v, want the no-recipe-resolved condition", o.Sentinel())
				}
			}
		})
	}
}
