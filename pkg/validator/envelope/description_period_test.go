// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package envelope

import (
	"strings"
	"testing"
)

// TestAFindingEndingWithADescriptionPrintsOnePeriodBeforeTheAdvice pins that a
// finding closing with the description its schema writes on the node it failed
// at reads as one sentence before the advice the violation ends with: the
// description's own closing period and the one written before the advice print
// as one, not two.
func TestAFindingEndingWithADescriptionPrintsOnePeriodBeforeTheAdvice(t *testing.T) {
	t.Parallel()

	_, err := ValidateBytes(KindAggregate, []byte(`apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata:
  name: subject
  version: "1.0.0"
spec:
  components:
    app:
      type: core/x
      uses:
        database:
          target: store
`), "subject.yaml")
	if err == nil {
		t.Fatal("a uses entry naming a connection with a bare target must fail the envelope")
	}
	text := err.Error()
	if !strings.Contains(text, "no anyOf branch matched") {
		t.Fatalf("the document must be refused for its uses entry; got %s", text)
	}
	if strings.Contains(text, "..") {
		t.Errorf("a period is printed twice: %s", text)
	}
}
