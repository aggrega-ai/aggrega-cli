// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package rendercore

import (
	"errors"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/aggrega-ai/aggrega-cli/pkg/validator"
)

// TestWorkloadReferenceEndpointPairReportsThroughForm pins that a
// form: reference workload without an endpoint is judged by ValidateWorkloadForm,
// whose sentence names what to set. The Workload schema lets that shape
// through, so the specific halt is the one an author reads.
func TestWorkloadReferenceEndpointPairReportsThroughForm(t *testing.T) {
	t.Parallel()

	referenceNoEndpoint := &types.Workload{APIVersion: "aggrega.ai/v1beta1", Kind: "Workload", Form: WorkloadFormReference}

	cases := []struct {
		name string
		w    *types.Workload
		want error
	}{
		{"reference form without endpoint", referenceNoEndpoint, ErrReferenceFormRequiresEndpoint()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if err := validator.ValidateWorkload(tc.w, "", "", ""); err != nil {
				t.Fatalf("the schema stage must defer this pairing to ValidateWorkloadForm, got %v", err)
			}
			if err := ValidateWorkloadForm(tc.w, "node"); !errors.Is(err, tc.want) {
				t.Fatalf("ValidateWorkloadForm: want %v, got %v", tc.want, err)
			}
		})
	}
}
