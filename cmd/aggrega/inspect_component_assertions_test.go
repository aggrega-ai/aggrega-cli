// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// componentWithAssertions declares two named assertions, the later-sorting one first, so a
// name-sorted render would fail the author-order check.
const componentWithAssertions = `apiVersion: aggrega.ai/v1alpha1
kind: Component
metadata:
  name: assert-demo
  version: 1.0.0
spec:
  assertions:
    zeta_rule: "{{ true }}"
    alpha_rule: "{{ true }}"
`

// componentWithoutAssertions is the same Component with the assertions block removed; it is the only
// difference from componentWithAssertions in the test that checks the absent section.
const componentWithoutAssertions = `apiVersion: aggrega.ai/v1alpha1
kind: Component
metadata:
  name: assert-demo
  version: 1.0.0
spec:
  usesSchema: {}
`

func renderComponentFileForTest(t *testing.T, data string, level inspectLevel) string {
	t.Helper()
	var buf bytes.Buffer
	opts := inspectOptions{level: level, out: &buf, colorize: newColorizer(colorNever, &buf, false)}
	if err := renderComponentFile(context.Background(), nil, "component.yaml", []byte(data), nil, opts); err != nil {
		t.Fatalf("renderComponentFile(level %v): %v", level, err)
	}
	return buf.String()
}

// TestInspectComponentDetailNamesItsAssertionsInAuthorOrder pins that the detail level lists the
// Component's assertion names in the order the author declared them.
func TestInspectComponentDetailNamesItsAssertionsInAuthorOrder(t *testing.T) {
	out := renderComponentFileForTest(t, componentWithAssertions, levelDetail)
	want := "Assertions:\n  - zeta_rule\n  - alpha_rule\n"
	if !strings.Contains(out, want) {
		t.Fatalf("detail output lacks %q; got:\n%s", want, out)
	}
}

// TestInspectComponentWithoutAssertionsPrintsNoAssertionsSection pins that a Component declaring no
// assertions prints no Assertions section at the detail level, and that the default level prints
// none for either Component.
func TestInspectComponentWithoutAssertionsPrintsNoAssertionsSection(t *testing.T) {
	if out := renderComponentFileForTest(t, componentWithoutAssertions, levelDetail); strings.Contains(out, "Assertions:") {
		t.Errorf("detail output for a Component with no assertions names an Assertions section:\n%s", out)
	}
	if out := renderComponentFileForTest(t, componentWithAssertions, levelDefault); strings.Contains(out, "Assertions:") {
		t.Errorf("default-level output names an Assertions section; assertions show at detail only:\n%s", out)
	}
	if out := renderComponentFileForTest(t, componentWithoutAssertions, levelDefault); strings.Contains(out, "Assertions:") {
		t.Errorf("default-level output for a Component with no assertions names an Assertions section:\n%s", out)
	}
}

// TestInspectComponentDetailListsInheritedAssertionsFirst pins the catalog-name path's contract: the
// resolved Component carries the inherited assertions first, and the detail level lists them in that
// order. The file-path renderer does not resolve the extends chain, so this drives renderComponentStructured
// with a resolved-shape Component directly.
func TestInspectComponentDetailListsInheritedAssertionsFirst(t *testing.T) {
	comp := types.Component{}
	comp.Spec.Assertions.Set("base_rule", "{{ true }}")
	comp.Spec.Assertions.Set("own_rule", "{{ true }}")

	var buf bytes.Buffer
	opts := inspectOptions{level: levelDetail, out: &buf, colorize: newColorizer(colorNever, &buf, false)}
	if err := renderComponentStructured(comp, "extending@1.0.0", "", opts); err != nil {
		t.Fatalf("renderComponentStructured: %v", err)
	}
	want := "Assertions:\n  - base_rule\n  - own_rule\n"
	if !strings.Contains(buf.String(), want) {
		t.Fatalf("detail output lacks %q; got:\n%s", want, buf.String())
	}
}
