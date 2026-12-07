// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package topology

import (
	"errors"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
)

// TestContestedDiagnosticPairsFireInTheirDeclaredOrder holds the order of every
// contested pair this stage decides by the order it asks its rules in: two
// conditions that one fault in the input makes both fire, of which only the group
// asked first reaches the author. The order is stated where the rules are asked,
// and this table is what fails when the two are reordered.
//
// A row carries one fault, and it is the fault both conditions claim. Each row
// asserts the condition the author is told about through its accessor, and that
// the other condition is not the one told, beside a control the same Release
// without the fault builds clean.
//
// A pair whose later rule stands down on the input the earlier one owns holds in
// either order and owes no row here: the rule over what a Release entry reaches
// passes over an entry on a component the composition does not hold, so the
// boundary-resolution rule names that component whichever is asked first, and
// TestReleaseNamingTwoAbsentComponentsReportsBoth holds what it reports.
func TestContestedDiagnosticPairsFireInTheirDeclaredOrder(t *testing.T) {
	t.Parallel()

	// The gateway's gpt connection, as the developer wrote it, fills the one slot
	// its socket declares.
	const declared = "models:\n  gpt:\n    target: gpt\n    features:\n      credential:\n        type: core/referenced-secret\n"

	cases := []struct {
		name string
		// fault and control are the gateway's entry in the Release with the fault
		// and without it.
		fault, control string
		// told is the condition the author meets; withheld is the condition the
		// same fault raises when its rule is asked first.
		told, withheld error
	}{
		{
			// A name one edit from the declared slot, written to size the
			// developer's attachment. Read as an attachment only the Release makes,
			// it lacks a type, and the remedy that reading names — add one — leaves
			// the misspelt name in place. The name is the earlier fault, and
			// correcting it is the edit the author meant to make.
			name:     "an attachment under a name the socket declares no slot for, naming no type",
			fault:    "uses:\n  models:\n    gpt:\n      features:\n        credentail:\n          infra:\n            rotation: hourly\n",
			control:  "uses:\n  models:\n    gpt:\n      features:\n        credential:\n          infra:\n            rotation: hourly\n",
			told:     resolver.ErrConnectionAttachmentSlotUndeclared(),
			withheld: ErrReleaseConnectionAttachmentUntyped(),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			build := func(gwBlock string) error {
				var err error
				func() {
					defer func() {
						if r := recover(); r != nil {
							t.Fatalf("the build panicked: %v", r)
						}
					}()
					_, err = buildResultWithCatalog(t, connectionCatalog(t), rootDocument(declared),
						releaseFor(false, gwBlock, ""), "")
				}()
				return err
			}

			if err := build(tc.control); err != nil {
				t.Fatalf("the Release without the fault must build, or the row does not show which "+
					"fault was told: %v", err)
			}
			err := build(tc.fault)
			if err == nil {
				t.Fatal("the fault must halt")
			}
			t.Logf("the build refused with: %v", err)
			if !errors.Is(err, tc.told) {
				t.Errorf("the author must be told %v; got %v", tc.told, err)
			}
			if errors.Is(err, tc.withheld) {
				t.Errorf("the author is told %v, which the same fault raises only when its rule is "+
					"asked first; got %v", tc.withheld, err)
			}
		})
	}
}
