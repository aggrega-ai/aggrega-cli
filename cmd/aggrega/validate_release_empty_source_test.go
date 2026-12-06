// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compilerops"
	"github.com/aggrega-ai/aggrega-cli/pkg/validator"
)

// TestValidateReleaseRefusesAnEmptySourceRecipe holds that the Release scope
// does not pass a Release whose closure reaches a Recipe that writes its source
// entry and leaves it empty: the Recipe is refused where every scope loads it,
// and the report names the empty-source condition.
func TestValidateReleaseRefusesAnEmptySourceRecipe(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	releasePath, catalogRoot := writeEmptySourceWorkspace(t, root, "  source: \"\"\n")

	var diag, out bytes.Buffer
	err := validateRelease(context.Background(), resolveTempWorkspace(t, tempWorkspaceOptions{Root: root}), releasePath,
		[]string{catalogRoot}, compilerops.VerbosityDetailed, false, false, &diag, &out)
	if err == nil {
		t.Fatalf("validate --release passed over an empty-source Recipe; output: %s", out.String())
	}
	if !errors.Is(leadingFailure(err), validator.ErrEmptySource()) {
		t.Fatalf("want the empty-source condition leading the report; got: %v\ndiag: %s", err, diag.String())
	}
}
