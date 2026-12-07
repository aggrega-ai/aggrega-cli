// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package validateops

import (
	"errors"
	"testing"

	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestValidatePluginEntityWellKnownScopeNamesFile holds the single-entity Plugin
// check to carrying the file in the refusal, as the catalog load does.
func TestValidatePluginEntityWellKnownScopeNamesFile(t *testing.T) {
	const doc = `apiVersion: aggrega.ai/v1beta1
kind: Plugin
metadata:
  name: overclaimer
  version: 1.0.0
  pluginType: provider
spec:
  abiVersion: v1beta1
  provider:
    capabilities: [overclaimer]
    wellKnownAnnotations:
      - key: aggrega.ai/image-registry
        purpose: Registry prefix.
        defaultBehavior: No prefix.
        scope: [synthesized]
    contract:
      inputKinds:
        sourced: true
`
	const path = "plugins/overclaimer.yaml"
	err := validatePluginEntity(&EntityResult{}, path, []byte(doc))
	if err == nil {
		t.Fatal("an unclaimed scope was accepted")
	}
	if !errors.Is(err, types.ErrWellKnownAnnotationScope()) {
		t.Fatalf("the refusal lost the condition: %v", err)
	}
	var ce *cerrors.CompilerError
	if !errors.As(err, &ce) {
		t.Fatalf("the refusal is no envelope: %v", err)
	}
	if ce.Category() != cerrors.CatalogError || ce.Source().File != path {
		t.Errorf("category %v, file %q; want CatalogError and %q", ce.Category(), ce.Source().File, path)
	}
}
