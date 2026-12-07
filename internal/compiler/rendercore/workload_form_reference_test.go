// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package rendercore

import (
	"errors"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/aggrega-ai/aggrega-cli/pkg/validator"
)

// TestWorkloadReferenceEndpointPairReportsThroughForm pins that the pairing of
// form: reference and endpoint is judged by ValidateWorkloadForm, whose
// sentence names what to change, in both directions: a reference workload
// without an endpoint, and an endpoint on another form. The Workload schema
// lets both shapes through, so the specific halt is the one an author reads.
// The workload on another form carries containers, which the schema still
// requires there.
func TestWorkloadReferenceEndpointPairReportsThroughForm(t *testing.T) {
	t.Parallel()

	referenceNoEndpoint := &types.Workload{APIVersion: "aggrega.ai/v1beta1", Kind: "Workload", Form: WorkloadFormReference}
	statelessWithEndpoint := &types.Workload{APIVersion: "aggrega.ai/v1beta1", Kind: "Workload", Form: WorkloadFormStateless, Endpoint: "api.example.com"}
	statelessWithEndpoint.Containers.Set("main", types.ContainerSpec{Image: "app:1.0"})

	cases := []struct {
		name string
		w    *types.Workload
		want error
	}{
		{"reference form without endpoint", referenceNoEndpoint, ErrReferenceFormRequiresEndpoint()},
		{"endpoint on a form other than reference", statelessWithEndpoint, ErrEndpointRequiresReferenceForm()},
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
