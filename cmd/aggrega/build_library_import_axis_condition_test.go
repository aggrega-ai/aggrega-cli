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

// platformArtifactsLibrary is an ArtifactLibrary publishing one bundle of one
// file, the library every artifacts import below is written against.
const platformArtifactsLibrary = `apiVersion: aggrega.ai/v1beta1
kind: ArtifactLibrary
metadata:
  name: PlatformArtifacts
  version: "1.0.0"
spec:
  artifacts:
    Support:
      config.yaml: |
        apiVersion: v1
        kind: ConfigMap
        metadata:
          name: "{{ .context.instance_id }}-support"
        data:
          owner: platform
`

// offlineWorkspaceConfig keeps a build from reaching any registry, so a library
// no catalog directory holds is one nothing holds, on every machine alike.
const offlineWorkspaceConfig = "workspace: {}\noffline: true\n"

// writeArtifactsImportWorkspace lays down the minimal buildable workspace of
// writeValidWorkspace, offline, with PlatformArtifacts in its catalog and its one
// Recipe importing an artifacts entry written as ref. Only ref differs between
// the cases, so a halt is the reference's and nothing else's.
func writeArtifactsImportWorkspace(t *testing.T, root, ref string) (releasePath, catalogRoot string) {
	t.Helper()
	releasePath, catalogRoot = writeValidWorkspace(t, root)
	writeFixture(t, filepath.Join(root, workspaceconfig.ConfigFilename), offlineWorkspaceConfig)
	writeFixture(t, filepath.Join(catalogRoot, "libraries", "platform-artifacts.yaml"), platformArtifactsLibrary)
	recipePath := filepath.Join(catalogRoot, "recipes", "helm", "server.yaml")
	recipe, err := os.ReadFile(recipePath)
	if err != nil {
		t.Fatalf("read the Recipe: %v", err)
	}
	writeFixture(t, recipePath, string(recipe)+"  artifacts:\n    support:\n      $import: \""+ref+"\"\n")
	return releasePath, catalogRoot
}

// writeOfflineEmptySourceWorkspace is writeEmptySourceWorkspace, offline, with
// the Recipe's source entry written and left naming nothing.
func writeOfflineEmptySourceWorkspace(t *testing.T, root string) (releasePath, catalogRoot string) {
	t.Helper()
	releasePath, catalogRoot = writeEmptySourceWorkspace(t, root, "  source: \"\"\n")
	writeFixture(t, filepath.Join(root, workspaceconfig.ConfigFilename), offlineWorkspaceConfig)
	return releasePath, catalogRoot
}

// TestLibraryNotFoundPresentsTheAxisCondition drives `aggrega build` — the first
// build of a workspace, which fills its lockfile before rendering — over a fault
// on each reference axis that declares a condition of its own, and holds the halt
// to that condition: the condition a reader of the build meets first is the one
// the axis declares for the fault, not the one the dependency resolution raises
// for any reference it cannot resolve or read.
//
// The dependency resolution meets each of these references before anything
// renders, so whatever it reports is what the build prints. Each case asserts
// the condition the build leads with, read off the failure through its accessor.
//
// An artifacts import naming a library nothing publishes also stays recognisable
// as a reference nothing resolved, because the remedies a build and a pull attach
// to such a failure key on that condition.
//
// The control builds the same workspace with the reference written correctly and
// finds the imported file in the output, so a refusing case cannot pass on a
// workspace that refuses everything.
func TestLibraryNotFoundPresentsTheAxisCondition(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		write func(t *testing.T, root string) (releasePath, catalogRoot string)
		// want is the condition the build leads with; nil for the control.
		want error
		// unresolved asks that the failure also answer for the condition a
		// reference nothing resolved is recognised by.
		unresolved bool
	}{
		{
			name: "an artifacts import of a library the catalog holds builds",
			write: func(t *testing.T, root string) (string, string) {
				return writeArtifactsImportWorkspace(t, root, "PlatformArtifacts#/artifacts/Support")
			},
		},
		{
			name: "an artifacts import of a library nothing publishes",
			write: func(t *testing.T, root string) (string, string) {
				return writeArtifactsImportWorkspace(t, root, "AbsentArtifacts#/artifacts/Support")
			},
			want:       renderer.ErrArtifactLibraryNotFound(),
			unresolved: true,
		},
		{
			name: "an artifacts import writing the retired version separator",
			write: func(t *testing.T, root string) (string, string) {
				return writeArtifactsImportWorkspace(t, root, "PlatformArtifacts@1.0.0#/artifacts/Support")
			},
			want: renderer.ErrArtifactImportShape(),
		},
		{
			name:  "a Recipe whose source entry names nothing",
			write: writeOfflineEmptySourceWorkspace,
			want:  validator.ErrEmptySource(),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			releasePath, catalogRoot := tc.write(t, root)
			rw := resolveTempWorkspace(t, tempWorkspaceOptions{Root: root})

			err := dispatchBuildWithDiag(context.Background(), rw, releasePath, []string{catalogRoot}, false,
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
					t.Fatal("the control built but wrote no file from the imported bundle, so it shows nothing about the import")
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
			if tc.unresolved && !errors.Is(err, closure.ErrUnresolvableURI()) {
				t.Error("the refusal no longer answers for the unresolvable-reference condition, which the remedies " +
					"for a reference nothing resolved key on")
			}
		})
	}
}
