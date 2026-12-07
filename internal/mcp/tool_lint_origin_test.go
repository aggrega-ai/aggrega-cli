// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package mcp

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/lintops"
)

// TestLintToolFindingCarriesItsOrigin asserts the tool's finding payload answers
// with the linter attachment that raised the finding, under the lint core's own
// key, and omits the key where the finding has none.
func TestLintToolFindingCarriesItsOrigin(t *testing.T) {
	with, err := json.Marshal(lintFindingPayload{Finding: lintops.Finding{Severity: "warn", Message: "m", Origin: "plugin://second"}})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(with), `"origin":"plugin://second"`) {
		t.Errorf("the tool's finding does not carry its origin: %s", with)
	}
	without, err := json.Marshal(lintFindingPayload{Finding: lintops.Finding{Severity: "warn", Message: "m"}})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(without), `"origin"`) {
		t.Errorf("a finding with no origin carries the key: %s", without)
	}
}
