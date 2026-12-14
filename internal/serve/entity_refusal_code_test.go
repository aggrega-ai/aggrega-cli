// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package serve

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compilerops"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
)

// unusableContractEntity declares a contract no validator can be built from:
// `items` carries a bare scalar where a schema belongs. The command line
// refuses it under a registered condition and prints that condition's short
// code.
const unusableContractEntity = `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: core/unusable
  version: "1.0.0"
  labels:
    component.aggrega.ai/type: server
spec:
  schema:
    values:
      bad: { type: array, items: nonsense }
      keep: { type: integer }
`

// TestTheEditorDiagnosticCarriesTheShortCodeTheCommandLinePrints drives the
// daemon's validation request over an entity the command line refuses and
// asserts the entry names the same condition: its short code is the one the
// command line prints, and it carries the address where the condition is
// explained.
//
// INVARIANT: an editor shows a refusal under the short code the terminal prints
// for it, in the code slot beside the message.
// CONSEQUENCE: were this to fail, an author searching a code from the editor
// would find a different condition, or none.
func TestTheEditorDiagnosticCarriesTheShortCodeTheCommandLinePrints(t *testing.T) {
	srv, root := entityCheckWorkspace(t)
	const release = "release-recipe.yaml"
	file := filepath.Join(root, "unusable-component.yaml")
	dirs, err := srv.catalogDirsFor(release)
	if err != nil {
		t.Fatalf("catalog directories of %s: %v", release, err)
	}
	named, err := srv.namedCatalogDirsFor(release)
	if err != nil {
		t.Fatalf("named catalog directories of %s: %v", release, err)
	}

	_, coreErr := compilerops.ValidateSingleEntityContent(context.Background(), srv.workspaceRoot,
		srv.wsConfig.ResolvedArtifactCacheDir(), dirs, named, file, []byte(unusableContractEntity), false)
	if coreErr == nil || !errors.Is(coreErr, resolver.ErrSchemaContractCompileFailure()) {
		t.Fatalf("the core did not refuse the contract under its condition: %v", coreErr)
	}
	want := cerrors.QualifiedShortCodeOf(coreErr)
	if want == "" {
		t.Fatalf("the core's refusal carries no short code: %v", coreErr)
	}

	res := validateContentOverTheWire(t, srv, file, unusableContractEntity, release)
	var carried []Diagnostic
	for _, d := range res.Diagnostics {
		if d.ShortCode != "" {
			carried = append(carried, d)
		}
	}
	if len(carried) != 1 {
		t.Fatalf("want one entry naming a condition; the answer carries %q", diagMessages(res.Diagnostics))
	}
	got := carried[0]
	if got.ShortCode != want {
		t.Errorf("the entry's short code is %q; the command line prints %q", got.ShortCode, want)
	}
	if got.CodeDescription == nil || got.CodeDescription.Href == "" {
		t.Errorf("the entry names %q with no address to read about it: %+v", got.ShortCode, got.CodeDescription)
	}
}
