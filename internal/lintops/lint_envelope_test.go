// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package lintops

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-abi/go/pkg/abi"
	"github.com/aggrega-ai/aggrega-cli/internal/validateops"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// TestLintReportsEnvelopeSchemaFailure lints a Recipe that omits its required
// implements and asserts the run reports the failure its kind's schema raises,
// as an advisory finding, through the same envelope validation the single-entity
// validate scope runs. Default mode keeps every finding advisory, so the run
// still passes; what changes is that it no longer passes in silence. A control
// Recipe naming implements reports no such finding.
func TestLintReportsEnvelopeSchemaFailure(t *testing.T) {
	const preamble = "apiVersion: aggrega.ai/v1beta1\nkind: Recipe\nmetadata:\n  name: server-recipe\n  version: \"1.0.0\"\nspec:\n  capability: helm\n  source: ./chart\n"
	for _, row := range []struct {
		name string
		body string
		want bool
	}{
		{name: "a Recipe missing implements", body: preamble, want: true},
		{name: "a Recipe naming implements", body: preamble + "  implements: core/server\n"},
	} {
		t.Run(row.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "recipe.yaml")
			if err := os.WriteFile(path, []byte(row.body), 0o644); err != nil {
				t.Fatalf("write: %v", err)
			}
			collect := &FindingCollector{}
			var diag bytes.Buffer
			cfg := Config{
				EntityPath:     path,
				PolicyResolver: func(_ string, ws bool) bool { return ws },
				Workspace:      twoAttachmentWorkspace(t, oneLinterAttachment),
				DiagOut:        &diag,
				Out:            &bytes.Buffer{},
				Collect:        collect,
			}
			if err := RunEntity(t.Context(), cfg); err != nil {
				t.Fatalf("default-mode lint must not halt; got: %v", err)
			}
			var schemaFindings []Finding
			for _, f := range collect.Report().Findings {
				if f.RuleID == "" && f.Code != "" {
					schemaFindings = append(schemaFindings, f)
				}
			}
			if !row.want {
				if len(schemaFindings) != 0 {
					t.Fatalf("a schema-valid Recipe reported a schema finding: %+v", schemaFindings)
				}
				return
			}
			if len(schemaFindings) != 1 {
				t.Fatalf("want one schema finding naming implements, got %d in %+v", len(schemaFindings), collect.Report().Findings)
			}
			if got := schemaFindings[0].Severity; got != abi.SeverityWarn {
				t.Errorf("severity = %q, want the advisory severity %q", got, abi.SeverityWarn)
			}
			refusal := validateops.EnvelopeStage("Recipe", []byte(row.body), path)
			if want, _ := cerrors.ShortCodeOf(refusal); schemaFindings[0].Code != want || want == "" {
				t.Errorf("finding code = %q, want the condition validate reports (%q)", schemaFindings[0].Code, want)
			}
			if schemaFindings[0].Message != cerrors.CauseChain(refusal) {
				t.Errorf("lint words the failure %q, validate words it %q", schemaFindings[0].Message, cerrors.CauseChain(refusal))
			}
			if !strings.Contains(diag.String(), "implements") {
				t.Errorf("the report on DiagOut does not name the failure: %q", diag.String())
			}
		})
	}
}
