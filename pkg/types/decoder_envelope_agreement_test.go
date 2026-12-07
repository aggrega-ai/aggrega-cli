// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package types_test

import (
	"errors"
	"fmt"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/aggrega-ai/aggrega-cli/pkg/validator/envelope"
)

// agreementRow is one structural refusal the typed decoder raises, with a
// whole document of the owning kind carrying exactly that one fault.
type agreementRow struct {
	name      string
	kind      envelope.Kind
	doc       string
	into      func() any
	condition error
}

// disagreement reports how the envelope schema and a bare typed decode differ on
// the row's document, or "" when both refuse it and the decoder refuses it under
// the row's condition.
func disagreement(row agreementRow) string {
	_, envErr := envelope.ValidateBytes(row.kind, []byte(row.doc), "agreement.yaml")
	decErr := yaml.Unmarshal([]byte(row.doc), row.into())
	switch {
	case envErr == nil && decErr == nil:
		return fmt.Sprintf("%s: neither layer refuses the fixture", row.name)
	case envErr == nil:
		return fmt.Sprintf("%s: the envelope accepts a fixture the decoder refuses: %v", row.name, decErr)
	case decErr == nil:
		return fmt.Sprintf("%s: the decoder accepts a fixture the envelope refuses: %v", row.name, envErr)
	case !errors.Is(decErr, row.condition):
		return fmt.Sprintf("%s: the decoder refuses under another condition: %v", row.name, decErr)
	}
	return ""
}

const agreementRecipeHead = `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: agreement
  version: 1.0.0
spec:
  capability: helm
  implements: core/server
  source: ./chart
`

// TestDecoderAndEnvelopeRefuseTheSameShape holds the typed decoders' structural
// refusals to the envelope schema's: for each, a document carrying exactly that
// one fault is refused by envelope.ValidateBytes and by a bare decode into the
// type under the decoder's own condition. Both layers exist because a typed
// decode is reached without the envelope (tests, embedded callers).
func TestDecoderAndEnvelopeRefuseTheSameShape(t *testing.T) {
	t.Parallel()
	rows := []agreementRow{
		{"E0188 an artifacts entry written as a list", envelope.KindRecipe,
			agreementRecipeHead + "  valuesMapping: |\n    {}\n  artifacts:\n    policy.yaml:\n      - a\n",
			func() any { return &types.Recipe{} }, types.ErrArtifactEntryShape()},
		{"E0189 an artifact library entry written as a scalar", envelope.KindArtifactLibrary,
			"apiVersion: aggrega.ai/v1beta1\nkind: ArtifactLibrary\nmetadata:\n  name: Bad\n  version: 1.0.0\nspec:\n  artifacts:\n    Bundle: not-a-mapping\n",
			func() any { return &types.ArtifactLibrary{} }, types.ErrArtifactLibraryEntryShape()},
		{"E0191 a mapping library entry written as a list", envelope.KindMappingLibrary,
			"apiVersion: aggrega.ai/v1beta1\nkind: MappingLibrary\nmetadata:\n  name: Bad\n  version: 1.0.0\nspec:\n  mappings:\n    Entry:\n      - a\n",
			func() any { return &types.MappingLibrary{} }, types.ErrMappingEntryNotScalar()},
		{"E0193 parameters written as a list", envelope.KindRelease,
			"apiVersion: aggrega.ai/v1beta1\nkind: Release\nmetadata:\n  name: agreement\n  environment: prod\n  version: 1.0.0\nspec:\n  aggregate: my-app\n  manifest: my-manifest\n  parameters:\n    - a\n  boundaries:\n    prod:\n      directory: ./output\n",
			func() any { return &types.Release{} }, types.ErrParametersShape()},
		{"E0197 valuesMapping written as a list", envelope.KindRecipe,
			agreementRecipeHead + "  valuesMapping:\n    - a\n",
			func() any { return &types.Recipe{} }, types.ErrValuesMappingShape()},
		{"E0199 a workload library entry written as a map", envelope.KindWorkloadLibrary,
			"apiVersion: aggrega.ai/v1beta1\nkind: WorkloadLibrary\nmetadata:\n  name: Bad\n  version: 1.0.0\nspec:\n  workloads:\n    Entry:\n      a: 1\n",
			func() any { return &types.WorkloadLibrary{} }, types.ErrWorkloadEntryNotScalar()},
		{"E0200 workload written as a list", envelope.KindRecipe,
			"apiVersion: aggrega.ai/v1beta1\nkind: Recipe\nmetadata:\n  name: agreement\n  version: 1.0.0\nspec:\n  capability: helm\n  implements: core/server\n  workload:\n    - a\n",
			func() any { return &types.Recipe{} }, types.ErrWorkloadTemplateShape()},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			if msg := disagreement(row); msg != "" {
				t.Fatal(msg)
			}
		})
	}
}

// TestDisagreementNamesAFixtureOnlyOneLayerRefuses shows the comparison itself
// fails when the layers differ: a document the envelope accepts decoded by a
// target that refuses it, and a document neither layer refuses.
func TestDisagreementNamesAFixtureOnlyOneLayerRefuses(t *testing.T) {
	t.Parallel()
	valid := agreementRecipeHead + "  valuesMapping: |\n    {}\n"
	planted := agreementRow{"planted: envelope accepts, decoder refuses", envelope.KindRecipe, valid,
		func() any { return &refusesEverything{} }, types.ErrValuesMappingShape()}
	if msg := disagreement(planted); msg == "" {
		t.Error("a fixture the envelope accepts and the decoder refuses was reported as agreement")
	}
	both := agreementRow{"planted: both accept", envelope.KindRecipe, valid,
		func() any { return &types.Recipe{} }, types.ErrValuesMappingShape()}
	if msg := disagreement(both); msg == "" {
		t.Error("a fixture neither layer refuses was reported as agreement")
	}
}

// refusesEverything is a decode target standing in for a decoder stricter than
// the envelope.
type refusesEverything struct{}

func (*refusesEverything) UnmarshalYAML(*yaml.Node) error { return types.ErrValuesMappingShape() }
