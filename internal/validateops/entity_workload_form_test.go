// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package validateops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/rendercore"
)

// TestValidateEntityWorkloadRefusesFormCompanionFaults validates one Workload
// document through the single-entity check, the call the command line, the
// language server and the assistant tools all make, and reads each
// form-companion refusal through its accessor. Every row carries one fault.
func TestValidateEntityWorkloadRefusesFormCompanionFaults(t *testing.T) {
	t.Parallel()
	const head = "apiVersion: aggrega.ai/v1beta1\nkind: Workload\n"
	const compute = "containers:\n  main:\n    image: example.com/app:1\n"
	rows := []struct {
		name string
		doc  string
		want func() error
	}{
		{"reference without endpoint", head + "form: reference\n", rendercore.ErrReferenceFormRequiresEndpoint},
		{"scheduled without schedule", head + "form: scheduled\n" + compute, rendercore.ErrScheduledFormRequiresSchedule},
		{"schedule without scheduled form", head + "schedule: \"@daily\"\n" + compute, rendercore.ErrScheduleRequiresScheduledForm},
		{"suspend without scheduled form", head + "suspend: true\n" + compute, rendercore.ErrSuspendRequiresScheduledForm},
		{"endpoint without reference form", head + "endpoint: example.com\n" + compute, rendercore.ErrEndpointRequiresReferenceForm},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			res, err := validateWorkloadDocument(t, row.doc)
			if !errors.Is(err, row.want()) {
				t.Fatalf("the check did not refuse through the form condition; err = %v, valid = %v", err, res.Valid)
			}
			if res.Valid {
				t.Errorf("a refused Workload is reported valid")
			}
		})
	}

	controls := []struct{ name, doc string }{
		{"reference with endpoint", head + "form: reference\nendpoint: example.com\n"},
		{"plain stateless", head + compute},
		{"scheduled with schedule", head + "form: scheduled\nschedule: \"@daily\"\n" + compute},
	}
	for _, c := range controls {
		t.Run("control "+c.name, func(t *testing.T) {
			t.Parallel()
			res, err := validateWorkloadDocument(t, c.doc)
			if err != nil || !res.Valid {
				t.Fatalf("a coherent Workload was refused: valid = %v, err = %v", res.Valid, err)
			}
		})
	}
}

// validateWorkloadDocument writes doc under a temporary directory and runs the
// single-entity check over it.
func validateWorkloadDocument(t *testing.T, doc string) (EntityResult, error) {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, "workload.yaml")
	if err := os.WriteFile(path, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	return ValidateEntity(context.Background(), root, filepath.Join(root, "cache"), []string{root}, nil, path, false)
}
