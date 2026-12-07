// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	"errors"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/validator"
)

// TestUnresolvedExtendsParentNamesTheDeclaringFile pins that the refusal of an
// extends parent that cannot be resolved names the file of the document whose
// extends line is at fault in the file slot of its source, with the key as the
// locator, for a Release and for a Manifest alike.
func TestUnresolvedExtendsParentNamesTheDeclaringFile(t *testing.T) {
	t.Parallel()
	t.Run("a Release", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeReleaseFile(t, dir, "child.yaml", releaseDoc("child", "./nope.yaml"))
		head := loadReleaseLink(t, dir, "child.yaml")
		_, err := ReleaseExtendsChain("", dir, head)
		assertFaultAt(t, err, head.Path)
	})
	t.Run("a Manifest", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeManifestFile(t, dir, "child.yaml", "apiVersion: aggrega.ai/v1beta1\nkind: Manifest\nmetadata:\n  name: child\n  version: 1.0.0\nspec:\n  extends: ./nope.yaml\n  mappings:\n    components:\n      type:\n        core/x: x:1.0.0\n")
		child, err := ResolveManifest("", dir, "", "./child.yaml")
		if err != nil {
			t.Fatalf("resolve child: %v", err)
		}
		_, err = ResolveManifestExtends("", dir, "", child)
		assertFaultAt(t, err, child.Path)
	})
}

func assertFaultAt(t *testing.T, err error, wantFile string) {
	t.Helper()
	if !errors.Is(err, validator.ErrInheritanceMerge()) {
		t.Fatalf("refusal = %v; want the unresolved-parent condition", err)
	}
	var ve *validator.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("refusal = %v; want a validation failure", err)
	}
	source := ve.ToCompilerError().Source()
	if source.File != wantFile {
		t.Errorf("file slot = %q, want %q", source.File, wantFile)
	}
	if source.Locator != ".spec.extends" {
		t.Errorf("locator slot = %q, want %q", source.Locator, ".spec.extends")
	}
}
