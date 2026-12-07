// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package pipeline

import (
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-abi/go/pkg/abi"

	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
)

// TestAdvisoryFromResolverFindingNamesAThirdDocument pins that the recorded
// advisory keeps the name of a document other than the Aggregate, and stays
// subject-free for a finding about the Aggregate itself.
func TestAdvisoryFromResolverFindingNamesAThirdDocument(t *testing.T) {
	t.Parallel()
	third := &resolver.ResolverError{Entity: "Recipe my-recipe", Field: ".provides.endpoint", Message: "undeclared key"}
	if got := advisoryFromResolverFinding(third, abi.SeverityWarn).Message; !strings.Contains(got, "Recipe my-recipe") {
		t.Errorf("Message = %q; want it to name Recipe my-recipe", got)
	}
	own := &resolver.ResolverError{Entity: "Aggregate shop", Field: ".spec.components", Message: "undeclared key"}
	if got := advisoryFromResolverFinding(own, abi.SeverityWarn).Message; got != own.MessageWithoutSubject() {
		t.Errorf("Message = %q; want the subject-free %q", got, own.MessageWithoutSubject())
	}
}
