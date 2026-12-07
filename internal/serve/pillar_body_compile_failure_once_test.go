// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package serve

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/validator"
)

// TestTheEntityCheckStatesAPillarBodyCompileFailureOnce holds the editor's entry
// for a Component whose schema pillar body does not compile to carry the
// compact-form failure, once: the entry prints the refusal's own sentence, so the
// failure must be in that sentence and nowhere else in the entry.
func TestTheEntityCheckStatesAPillarBodyCompileFailureOnce(t *testing.T) {
	t.Parallel()
	srv, root := entityCheckWorkspace(t)
	file := filepath.Join(root, "variant-sized", "component", "db.yaml")
	content := strings.Replace(mustRead(t, file), "    infra:\n",
		"    infra:\n      port: { type: object, min: 5 }\n", 1)
	if content == mustRead(t, file) {
		t.Fatal("the edit changed nothing, so the buffer would not carry the fault")
	}

	// The compact-form failure, without the position its own text names, which
	// follows the document it was read from.
	const failure = "(keyword \"min\"): constraint applies to integer/number/string/array; declared type is `object`"
	res := validateContentOverTheWire(t, srv, file, content, "release-sized.yaml")
	var carrying []Diagnostic
	for _, d := range res.Diagnostics {
		if strings.Contains(d.Message, "body failed to compile to JSON Schema 2020-12") {
			carrying = append(carrying, d)
		}
	}
	if len(carrying) != 1 {
		t.Fatalf("want one entry for the body that does not compile; the answer carries %q", diagMessages(res.Diagnostics))
	}
	if want := conditionCodesOf(validator.ErrSchemaPillarBodyCompile()).Code; want == "" || carrying[0].Code != want {
		t.Errorf("the entry names condition %q, want the refusal's own %q", carrying[0].Code, want)
	}
	if n := strings.Count(carrying[0].Message, failure); n != 1 {
		t.Errorf("the entry states the compact-form failure %d times, want once:\n%s", n, carrying[0].Message)
	}
}
