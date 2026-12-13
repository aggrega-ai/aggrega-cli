// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package rendercore

import (
	"reflect"
	"testing"

	"pgregory.net/rapid"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/propgen"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderctx"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// drawOrderedStrings draws an ordered map of strings keyed by propgen.Key.
func drawOrderedStrings(t *rapid.T, label string) types.OrderedMap[string] {
	var m types.OrderedMap[string]
	keys := rapid.SliceOfNDistinct(propgen.Key(), 0, 4, func(k string) string { return k }).Draw(t, label+"Keys")
	for _, k := range keys {
		m.Set(k, propgen.Key().Draw(t, label+"Value"))
	}
	return m
}

// drawProjectedContext draws a NodeRenderContext over every field the node
// projection carries.
func drawProjectedContext(t *rapid.T) NodeRenderContext {
	ctx := NodeRenderContext{
		NodeID:           propgen.Key().Draw(t, "nodeID"),
		SensitiveValues:  rapid.Bool().Draw(t, "sensitiveValues"),
		ValuesMapped:     rapid.Bool().Draw(t, "valuesMapped"),
		BoundaryPath:     propgen.Key().Draw(t, "boundaryPath"),
		SyncWave:         rapid.IntRange(-5, 5).Draw(t, "syncWave"),
		RecipeName:       propgen.Key().Draw(t, "recipeName"),
		RecipeVersion:    propgen.Key().Draw(t, "recipeVersion"),
		LabelComponentID: propgen.Key().Draw(t, "labelComponentID"),
		DerivedNameBasis: propgen.Key().Draw(t, "derivedNameBasis"),
		ProviderName:     propgen.Key().Draw(t, "providerName"),
		ProviderVersion:  propgen.Key().Draw(t, "providerVersion"),
		Provenance: ProvenanceContext{
			CompilerVersion: propgen.Key().Draw(t, "compilerVersion"),
			AggregateName:   propgen.Key().Draw(t, "aggregateName"),
			Environment:     propgen.Key().Draw(t, "environment"),
		},
	}
	if rapid.Bool().Draw(t, "hasOutputLabels") {
		ctx.OutputLabels = map[string]string{}
		for _, k := range rapid.SliceOfN(propgen.Key(), 1, 3).Draw(t, "outputLabelKeys") {
			ctx.OutputLabels[k] = propgen.Key().Draw(t, "outputLabelValue")
		}
	}
	aliases := rapid.SliceOfNDistinct(propgen.Key(), 0, 3, func(k string) string { return k }).Draw(t, "aliases")
	for _, a := range aliases {
		ctx.Attachments.Set(a, types.IRFeatureEntry{
			Type:            propgen.Key().Draw(t, "featureType"),
			ResolvedVersion: propgen.Key().Draw(t, "featureVersion"),
		})
	}
	return ctx
}

func TestNodeContextFromInputRebuildsEveryProjectedField(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		ctx := drawProjectedContext(t)

		var values types.OrderedMap[any]
		if rapid.Bool().Draw(t, "hasValues") {
			for _, k := range rapid.SliceOfNDistinct(propgen.Key(), 1, 3, func(k string) string { return k }).Draw(t, "valueKeys") {
				values.Set(k, propgen.Key().Draw(t, "value"))
			}
		}

		var w *types.Workload
		sensitiveWorkload := false
		if rapid.Bool().Draw(t, "hasWorkload") {
			w = &types.Workload{Kind: propgen.Key().Draw(t, "workloadKind")}
			sensitiveWorkload = rapid.Bool().Draw(t, "sensitiveWorkload")
		}

		var annotations renderctx.RenderAnnotations
		annotations.Aggregate = drawOrderedStrings(t, "aggregate")
		annotations.Release = drawOrderedStrings(t, "release")
		annotations.Catalog = drawOrderedStrings(t, "catalog")
		yamlIndent := rapid.IntRange(2, 9).Draw(t, "yamlIndent")

		omits := rapid.SliceOfN(rapid.Custom(func(t *rapid.T) OmitEntry {
			return OmitEntry{
				Kind:      propgen.Key().Draw(t, "omitKind"),
				Name:      propgen.Key().Draw(t, "omitName"),
				Namespace: propgen.Key().Draw(t, "omitNamespace"),
				Subchart:  propgen.Key().Draw(t, "omitSubchart"),
				Sensitive: rapid.Bool().Draw(t, "omitSensitive"),
			}
		}), 0, 3).Draw(t, "omits")

		in := RenderNodeInput{
			Node:    NodeProjection(ctx, values, w),
			Context: renderctx.RenderContext{Annotations: annotations, YAMLIndent: yamlIndent},
			Omits:   omits,
		}
		if w != nil {
			in.WorkloadProjection = &WorkloadProjection{Workload: *w, SensitiveWorkload: sensitiveWorkload}
		}

		got := NodeContextFromInput(in)

		if got.NodeID != ctx.NodeID || got.BoundaryPath != ctx.BoundaryPath || got.SyncWave != ctx.SyncWave ||
			got.RecipeName != ctx.RecipeName || got.RecipeVersion != ctx.RecipeVersion ||
			got.LabelComponentID != ctx.LabelComponentID || got.DerivedNameBasis != ctx.DerivedNameBasis ||
			got.ProviderName != ctx.ProviderName || got.ProviderVersion != ctx.ProviderVersion {
			t.Fatalf("a copied scalar moved: got %+v, want the context %+v", got, ctx)
		}
		if got.Provenance.CompilerVersion != ctx.Provenance.CompilerVersion ||
			got.Provenance.AggregateName != ctx.Provenance.AggregateName ||
			got.Provenance.Environment != ctx.Provenance.Environment {
			t.Fatalf("provenance moved: got %+v, want %+v", got.Provenance, ctx.Provenance)
		}
		if !reflect.DeepEqual(got.OutputLabels, ctx.OutputLabels) {
			t.Fatalf("OutputLabels = %v, want %v", got.OutputLabels, ctx.OutputLabels)
		}
		if !reflect.DeepEqual(got.Attachments, ctx.Attachments) {
			t.Fatalf("Attachments = %v, want %v", got.Attachments, ctx.Attachments)
		}

		// The projection states a marking only where it carries values.
		wantMarked := ctx.SensitiveValues && values.Len() > 0
		if got.SensitiveValues != wantMarked {
			t.Fatalf("SensitiveValues = %v, want %v (context %v, %d values)", got.SensitiveValues, wantMarked, ctx.SensitiveValues, values.Len())
		}
		wantMapped := ctx.ValuesMapped && values.Len() > 0
		if got.ValuesMapped != wantMapped {
			t.Fatalf("ValuesMapped = %v, want %v (context %v, %d values)", got.ValuesMapped, wantMapped, ctx.ValuesMapped, values.Len())
		}

		if got.SensitiveWorkload != (w != nil && sensitiveWorkload) {
			t.Fatalf("SensitiveWorkload = %v, want %v", got.SensitiveWorkload, w != nil && sensitiveWorkload)
		}
		if got.YAMLIndent != yamlIndent {
			t.Fatalf("YAMLIndent = %d, want %d", got.YAMLIndent, yamlIndent)
		}

		// The platform annotations are the aggregate bucket with the release
		// bucket written over it.
		wantAnnotations := map[string]string{}
		for k, v := range annotations.Aggregate.All() {
			wantAnnotations[k] = v
		}
		for k, v := range annotations.Release.All() {
			wantAnnotations[k] = v
		}
		if !reflect.DeepEqual(got.Annotations, wantAnnotations) {
			t.Fatalf("Annotations = %v, want %v", got.Annotations, wantAnnotations)
		}

		if len(got.Omits) != len(omits) {
			t.Fatalf("%d omits rebuilt, want %d", len(got.Omits), len(omits))
		}
		for i, o := range omits {
			r := got.Omits[i]
			if r.Position != i || r.Entry.Kind != o.Kind || r.Entry.Name != o.Name ||
				r.Entry.Namespace != o.Namespace || r.Entry.Subchart != o.Subchart {
				t.Fatalf("omit %d = %+v, want the entry %+v at position %d", i, r, o, i)
			}
			if r.Withheld.Any() != o.Sensitive {
				t.Fatalf("omit %d withheld = %v, want its mark %v", i, r.Withheld.Any(), o.Sensitive)
			}
		}
	})
}

// projectionFieldsRebuilt lists each IRNodeProjection field NodeContextFromInput
// rebuilds into the render context.
var projectionFieldsRebuilt = []string{
	"ID", "Features", "SensitiveValues", "ValuesMapped", "BoundaryPath", "SyncWave",
	"RecipeName", "RecipeVersion", "LabelComponentID", "DerivedNameBasis", "OutputLabels", "Provenance",
}

// projectionFieldsDerived lists each IRNodeProjection field it does not rebuild,
// with the reason.
var projectionFieldsDerived = map[string]string{
	"Values":                "travels on the render input and is read from there, not from the context",
	"SensitiveRenderedKeys": "derived from the declared sensitivity and the values, so a guest never rebuilds it",
	"Type":                  "withheld: the host always emits it empty",
	"ResolvedRecipe":        "withheld: the host always emits it empty",
	"Uses":                  "withheld: the host never populates it",
}

func TestNodeContextFromInputReadsEveryProjectionField(t *testing.T) {
	rebuilt := map[string]bool{}
	for _, f := range projectionFieldsRebuilt {
		rebuilt[f] = true
	}
	typ := reflect.TypeOf(IRNodeProjection{})
	for i := 0; i < typ.NumField(); i++ {
		name := typ.Field(i).Name
		_, derived := projectionFieldsDerived[name]
		switch {
		case rebuilt[name] && derived:
			t.Errorf("projection field %s is in both the rebuilt table and the derived table", name)
		case !rebuilt[name] && !derived:
			t.Errorf("projection field %s is in neither the rebuilt table nor the derived table", name)
		}
	}
	for _, name := range projectionFieldsRebuilt {
		if _, ok := typ.FieldByName(name); !ok {
			t.Errorf("rebuilt table names %s, which IRNodeProjection no longer carries", name)
		}
	}
	for name, reason := range projectionFieldsDerived {
		if _, ok := typ.FieldByName(name); !ok {
			t.Errorf("derived table names %s, which IRNodeProjection no longer carries", name)
		}
		if reason == "" {
			t.Errorf("derived field %s carries no reason", name)
		}
	}
}
