// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package lintops

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/pluginpath"
	"github.com/aggrega-ai/aggrega-cli/pkg/validator"
)

// originRun dispatches one input at the echoing guest through the given
// attachments and returns the findings the collector holds for the run, the same
// path a lint run reports through.
func originRun(t *testing.T, attachments []LinterAttachment) (*FindingCollector, []attributedDiagnostic) {
	t.Helper()
	inputs := []validator.LinterInput{{
		RuleID:     "origin-probe",
		EntityKind: "Component",
		Proposed:   json.RawMessage(`{"kind":"Component"}`),
	}}
	raw, err := dispatchLinterAttachments(context.Background(), attachments, inputs)
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	aggregated := aggregateFindings(raw)
	collect := &FindingCollector{}
	collect.addAttributed(aggregated, "entity.yaml")
	return collect, aggregated
}

func originAttachments(t *testing.T, uris ...string) []LinterAttachment {
	t.Helper()
	guest, err := os.ReadFile(echoGuestPath(t))
	if err != nil {
		t.Fatalf("read echo guest: %v", err)
	}
	var out []LinterAttachment
	for _, uri := range uris {
		out = append(out, LinterAttachment{Plugin: pluginpath.ResolvedPlugin{Bytes: guest, URI: uri}})
	}
	return out
}

// TestFindingsNameTheirAttachment drives two linter attachments over one guest
// that answers every input with the same finding, and asserts the report holds
// two findings whose origin differs, in authored order, on the structured report
// and on the human row alike.
func TestFindingsNameTheirAttachment(t *testing.T) {
	collect, aggregated := originRun(t, originAttachments(t, "plugin://first", "plugin://second"))
	findings := collect.Report().Findings
	if len(findings) != 2 {
		t.Fatalf("want 2 findings, one per attachment, got %d", len(findings))
	}
	if findings[0].Message != findings[1].Message {
		t.Fatalf("the probe guest must answer both attachments alike, got %q and %q", findings[0].Message, findings[1].Message)
	}
	if findings[0].Origin != "plugin://first" || findings[1].Origin != "plugin://second" {
		t.Errorf("origins = %q, %q; want the first and second attachment in authored order", findings[0].Origin, findings[1].Origin)
	}

	encoded, err := json.Marshal(findings[1])
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(encoded), `"origin":"plugin://second"`) {
		t.Errorf("the structured finding does not carry its origin: %s", encoded)
	}

	var human bytes.Buffer
	if _, err := reportFindings(downgradeToWarning(aggregated), "Component", "entity.yaml", &human); err != nil {
		t.Fatalf("report: %v", err)
	}
	rows := strings.Split(strings.TrimSpace(human.String()), "\n")
	if len(rows) != 2 || !strings.HasSuffix(rows[0], "(origin: plugin://first)") || !strings.HasSuffix(rows[1], "(origin: plugin://second)") {
		t.Errorf("the human rows do not name their attachments:\n%s", human.String())
	}
}

// TestFindingsOfOneAttachmentCarryNoOrigin pins the unchanged reading: with a
// single linter attachment every finding has the one source, so the report
// carries no origin and the structured key is absent.
func TestFindingsOfOneAttachmentCarryNoOrigin(t *testing.T) {
	collect, _ := originRun(t, originAttachments(t, "plugin://only"))
	findings := collect.Report().Findings
	if len(findings) != 1 {
		t.Fatalf("want 1 finding, got %d", len(findings))
	}
	encoded, err := json.Marshal(findings[0])
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if findings[0].Origin != "" || strings.Contains(string(encoded), `"origin"`) {
		t.Errorf("a single attachment's finding carries an origin: %s", encoded)
	}
}
