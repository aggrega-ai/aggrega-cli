// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package rendercore

import (
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderctx"
)

// TestHostRaisedAdvisoriesCarryNoSourceReference holds every advisory this
// package builds to one shape: the host names the subject in the sentence and
// writes no source reference, which only a guest sends.
func TestHostRaisedAdvisoriesCarryNoSourceReference(t *testing.T) {
	t.Parallel()
	for name, d := range map[string]renderctx.Diagnostic{
		"unsupported field":                       UnsupportedFieldDiagnostic("helm", "scheduling"),
		"partial support":                         PartialSupportDiagnostic("helm", "probes", "tcp"),
		"authored but unused":                     AuthoredButUnusedDiagnostic("replicas", "no template reads it"),
		"unhonorable annotation":                  UnhonorableAnnotationDiagnostic("helm", "aggrega.ai/namespace", "sourced"),
		"unhonorable annotation of an attachment": UnhonorableAnnotationDiagnosticFor("att", "helm", "aggrega.ai/namespace", "sourced"),
		"sensitive by value":                      SensitiveByValueDiagnostic("att", "env", "DB_PASSWORD"),
		"sensitivity not conveyed":                SensitivityNotConveyedDiagnostic("gate", "values.dbPassword"),
	} {
		if d.SourceRef != "" {
			t.Errorf("%s: SourceRef %q, want none: the host names the subject in the message (%q)", name, d.SourceRef, d.Message)
		}
		if strings.TrimSpace(d.Message) == "" {
			t.Errorf("%s: the advisory carries no message", name)
		}
	}
}
