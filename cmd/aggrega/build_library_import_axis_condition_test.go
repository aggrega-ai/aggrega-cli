// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/buildops"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer"
	"github.com/aggrega-ai/aggrega-cli/pkg/closure"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/validator"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// The two Recipes of libraryImportWorkspace, which between them import from a
// library on each template axis: svc its workload and an artifacts entry, web its
// values mapping.
const (
	svcRecipePath = "catalog/recipe/helm/svc/1.0.0/recipe.yaml"
	webRecipePath = "catalog/recipe/helm-chart/web/1.0.0/recipe.yaml"
)

// libraryImportEdit rewrites one reference of libraryImportWorkspace: in the
// Recipe at path, the text from becomes to.
type libraryImportEdit struct {
	path, from, to string
}

// writeEditedLibraryImportWorkspace lays libraryImportWorkspace down with every
// library held, applies edit where it names a reference, and pins the web
// Recipe's local chart, which a pull reads only once its author has pinned it.
// It returns the workspace resolved at its root and the Release's path.
//
// Only the one reference differs between the cases, so a halt is that
// reference's and nothing else's.
func writeEditedLibraryImportWorkspace(t *testing.T, edit libraryImportEdit) (*workspaceconfig.ResolvedWorkspace, string) {
	t.Helper()
	rw, releasePath := writeLibraryImportWorkspace(t, "")
	root := filepath.Dir(releasePath)
	if edit.path != "" {
		path := filepath.Join(root, edit.path)
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", edit.path, err)
		}
		if !strings.Contains(string(body), edit.from) {
			t.Fatalf("%s does not carry %q, so the case would rewrite nothing", edit.path, edit.from)
		}
		writeFixture(t, path, strings.Replace(string(body), edit.from, edit.to, 1))
	}
	if err := pinRun(context.Background(), io.Discard, rw, filepath.Join(root, webRecipePath), false); err != nil {
		t.Fatalf("pin the web Recipe: %v", err)
	}
	return rw, releasePath
}

// TestLibraryNotFoundPresentsTheAxisCondition drives `aggrega build` — the first
// build of a workspace, which fills its lockfile before rendering — over a fault
// on each reference axis that declares conditions of its own, and holds the halt
// to the axis's condition: the condition a reader of the build meets first is the
// one the axis declares for the fault, which is the one a check of the Recipe on
// its own reports, not the one the dependency resolution raises for any reference
// it cannot resolve or read.
//
// The dependency resolution meets each of these references before anything
// renders, so whatever it reports is what the build prints. Each case asserts the
// condition the build leads with, read off the failure through its accessor, and
// that the failure still answers for the resolution's own condition for that
// fault, because the remedies a build and a pull attach to a reference nothing
// resolved key on it.
//
// The control builds the same workspace with every reference written correctly
// and finds the imported bundle file in the output, so a refusing case cannot
// pass on a workspace that refuses everything.
func TestLibraryNotFoundPresentsTheAxisCondition(t *testing.T) {
	t.Parallel()
	type buildCase struct {
		name  string
		write func(t *testing.T) (*workspaceconfig.ResolvedWorkspace, string)
		// want is the condition the build leads with; nil for the control.
		want error
		// walk is the resolution's own condition for the fault, which the failure
		// still answers for; nil where the fault is not the resolution's to meet.
		walk error
	}
	edited := func(edit libraryImportEdit) func(t *testing.T) (*workspaceconfig.ResolvedWorkspace, string) {
		return func(t *testing.T) (*workspaceconfig.ResolvedWorkspace, string) {
			return writeEditedLibraryImportWorkspace(t, edit)
		}
	}
	cases := []buildCase{
		{
			name:  "every library held builds",
			write: edited(libraryImportEdit{}),
		},
		{
			name:  "an artifacts import of a library nothing publishes",
			write: edited(libraryImportEdit{svcRecipePath, "PlatformArtifacts#", "AbsentArtifacts#"}),
			want:  renderer.ErrArtifactLibraryNotFound(),
			walk:  closure.ErrUnresolvableURI(),
		},
		{
			name:  "an artifacts import writing the retired version separator",
			write: edited(libraryImportEdit{svcRecipePath, "PlatformArtifacts#", "PlatformArtifacts@1.0.0#"}),
			want:  renderer.ErrArtifactImportShape(),
			walk:  closure.ErrInvalidLibraryRef(),
		},
		{
			name:  "a values-mapping import of a library nothing publishes",
			write: edited(libraryImportEdit{webRecipePath, "BaseMappings#", "AbsentMappings#"}),
			want:  renderer.ErrMappingLibraryNotFound(),
			walk:  closure.ErrUnresolvableURI(),
		},
		{
			name:  "a values-mapping import writing the retired version separator",
			write: edited(libraryImportEdit{webRecipePath, "BaseMappings#", "BaseMappings@1.0.0#"}),
			want:  renderer.ErrMappingImportShape(),
			walk:  closure.ErrInvalidLibraryRef(),
		},
		{
			name:  "a workload import of a library nothing publishes",
			write: edited(libraryImportEdit{svcRecipePath, "BaseWorkloads#", "AbsentWorkloads#"}),
			want:  renderer.ErrWorkloadLibraryNotFound(),
			walk:  closure.ErrUnresolvableURI(),
		},
		{
			name:  "a workload import writing the retired version separator",
			write: edited(libraryImportEdit{svcRecipePath, "BaseWorkloads#", "BaseWorkloads@1.0.0#"}),
			want:  renderer.ErrWorkloadImportShape(),
			walk:  closure.ErrInvalidLibraryRef(),
		},
		{
			name: "a Recipe whose source entry names nothing",
			write: func(t *testing.T) (*workspaceconfig.ResolvedWorkspace, string) {
				root := t.TempDir()
				releasePath, _ := writeEmptySourceWorkspace(t, root, "  source: \"\"\n")
				writeFixture(t, filepath.Join(root, workspaceconfig.ConfigFilename), "workspace: {}\noffline: true\n")
				return resolveTempWorkspace(t, tempWorkspaceOptions{Root: root}), releasePath
			},
			want: validator.ErrEmptySource(),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rw, releasePath := tc.write(t)
			root := filepath.Dir(releasePath)

			err := dispatchBuildWithDiag(context.Background(), rw, releasePath, nil, false,
				buildDiagOptions{}, rootedBuildOptions(t, root, buildops.RunOptions{AutoPull: true}), io.Discard, io.Discard)

			if tc.want == nil {
				if err != nil {
					t.Fatalf("the control was refused: %s", cerrors.CauseChain(err))
				}
				imported := false
				for path, body := range readTree(t, filepath.Join(root, "dist")) {
					if strings.HasSuffix(path, "config.yaml") && strings.Contains(body, "owner: platform") {
						imported = true
					}
				}
				if !imported {
					t.Fatal("the control built but wrote no file from the imported bundle, so it shows nothing about the imports")
				}
				return
			}
			if err == nil {
				t.Fatal("the build succeeded over a reference it cannot resolve")
			}
			t.Logf("the refusal as a build reports it:\n%s", formatCompilerError(err))
			want, ok := cerrors.CodeOf(tc.want)
			if !ok {
				t.Fatalf("the condition %v carries no code, so the comparison would be vacuous", tc.want)
			}
			got, _ := cerrors.CodeOf(leadingFailure(err))
			if got != want {
				t.Errorf("the build leads with condition %q, want %q", got, want)
			}
			if tc.walk != nil && !errors.Is(err, tc.walk) {
				t.Errorf("the refusal no longer answers for the resolution's own condition %v, which the readers "+
					"explaining such a failure key on", tc.walk)
			}
		})
	}
}
