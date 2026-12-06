// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package compilerops

import (
	"context"
	"errors"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/closure"
)

// TestValidateRefusesALibraryGateWithNoLookup: a closure resolved without its
// library axes and handed to Validate with no lookup to fold them through is
// refused at the library gate, and nothing past the gate runs. A missing lookup
// read as nothing to fold would pass every Release whatever it imports.
func TestValidateRefusesALibraryGateWithNoLookup(t *testing.T) {
	view, releasePath, workspaceRoot, wsCfg := fixtureWorkspace(t)
	resolved, cerr := ResolveValidationClosure(context.Background(), ValidationClosureInputs{
		View: view, ReleasePath: releasePath, WorkspaceRoot: workspaceRoot, WorkspaceConfig: wsCfg,
	})
	if cerr != nil {
		t.Fatalf("ResolveValidationClosure: stage=%d %v", cerr.Stage, cerr)
	}
	if resolved.LibrariesResolved {
		t.Fatal("the validation closure was resolved with its library axes, so the gate would not run and the case shows nothing")
	}

	vr := Validate(context.Background(), ValidateInputs{
		View:            view,
		Closure:         resolved.Closure,
		Release:         resolved.Release,
		ReleasePath:     releasePath,
		Manifest:        resolved.Manifest,
		AggBytes:        resolved.AggBytes,
		AggregatePath:   resolved.AggregatePath,
		WorkspaceRoot:   workspaceRoot,
		WorkspaceConfig: wsCfg,
		CompilerVersion: "test",
	})
	if !errors.Is(vr.LibraryError, closure.ErrNoAggregateLoader()) {
		t.Fatalf("library gate with no lookup = %v, want the refusal of a lookup that cannot serve the fold", vr.LibraryError)
	}
	if vr.Tier4 != nil || vr.RunErr != nil {
		t.Errorf("the pipeline ran past a refused library gate (Tier4 %v, run error %v)", vr.Tier4 != nil, vr.RunErr)
	}
}
