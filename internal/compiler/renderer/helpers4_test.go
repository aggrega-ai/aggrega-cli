// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/gotmpl"
	"github.com/aggrega-ai/aggrega-cli/internal/redact"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestPhaseB0_NilRecipe pins phaseB0's early-return when state.Recipe
// is nil — exercises the entry guard arm.
func TestPhaseB0_NilRecipe(t *testing.T) {
	t.Parallel()
	tmplCtx := &types.TemplateContext{}
	state := &PhaseBState{}
	if err := phaseB0(tmplCtx, state, types.OrderedMap[string]{}); err != nil {
		t.Errorf("nil recipe: %v", err)
	}
	if state.PhaseReached != 0 {
		t.Errorf("PhaseReached = %d; want 0", state.PhaseReached)
	}
}

// TestPhaseB1_NilRecipe pins phaseB1's early-return.
func TestPhaseB1_NilRecipe(t *testing.T) {
	t.Parallel()
	tmplCtx := &types.TemplateContext{}
	state := &PhaseBState{}
	if err := phaseB1(tmplCtx, state); err != nil {
		t.Errorf("nil recipe: %v", err)
	}
	if state.PhaseReached != 1 {
		t.Errorf("PhaseReached = %d; want 1", state.PhaseReached)
	}
}

// TestPhaseB1_NoValuesMapping pins phaseB1's no-VM short-circuit:
// state.ResolvedValues is set from ctx.Values flattening.
func TestPhaseB1_NoValuesMapping(t *testing.T) {
	t.Parallel()
	tmplCtx := &types.TemplateContext{}
	tmplCtx.Values.Set("k", "v")
	state := &PhaseBState{
		Recipe: &types.Recipe{},
	}
	if err := phaseB1(tmplCtx, state); err != nil {
		t.Errorf("no VM: %v", err)
	}
	if state.PhaseReached != 1 {
		t.Errorf("PhaseReached = %d; want 1", state.PhaseReached)
	}
}

// TestPhaseB3_EmptyArtifacts pins phaseB3's no-artifacts short-circuit.
func TestPhaseB3_EmptyArtifacts(t *testing.T) {
	t.Parallel()
	tmplCtx := &types.TemplateContext{}
	state := &PhaseBState{Recipe: &types.Recipe{}}
	if err := phaseB3(context.Background(), tmplCtx, state, nil, NodeRenderContext{}); err != nil {
		t.Errorf("empty artifacts: %v", err)
	}
	if state.PhaseReached != 3 {
		t.Errorf("PhaseReached = %d; want 3", state.PhaseReached)
	}
}

// TestPhaseB3_NilRecipe pins phaseB3's early-return.
func TestPhaseB3_NilRecipe(t *testing.T) {
	t.Parallel()
	state := &PhaseBState{}
	if err := phaseB3(context.Background(), &types.TemplateContext{}, state, nil, NodeRenderContext{}); err != nil {
		t.Errorf("nil recipe: %v", err)
	}
}

// TestPhaseB4_NilWorkload pins phaseB4's early-return when no Workload
// is parsed.
func TestPhaseB4_NilWorkload(t *testing.T) {
	t.Parallel()
	state := &PhaseBState{}
	if err := phaseB4(context.Background(), &types.TemplateContext{}, state, nil, NodeRenderContext{}); err != nil {
		t.Errorf("nil workload: %v", err)
	}
	if state.PhaseReached != 4 {
		t.Errorf("PhaseReached = %d; want 4", state.PhaseReached)
	}
}

// TestWalkForTemplate_NilAndScalar pins the zero-input + nil-pointer
// + scalar branches of the reflective walker.
func TestWalkForTemplate_NilAndScalar(t *testing.T) {
	t.Parallel()
	// Invalid reflect.Value.
	if got := walkForTemplate(reflect.Value{}); got != nil {
		t.Errorf("invalid → nil; got %v", got)
	}
	// Nil pointer.
	var nilPtr *int
	if got := walkForTemplate(reflect.ValueOf(nilPtr)); got != nil {
		t.Errorf("nil pointer → nil; got %v", got)
	}
	// Scalar pass-through.
	if got := walkForTemplate(reflect.ValueOf(42)); got != 42 {
		t.Errorf("int → 42; got %v", got)
	}
	if got := walkForTemplate(reflect.ValueOf("hello")); got != "hello" {
		t.Errorf("string → hello; got %v", got)
	}
}

// TestWalkForTemplate_OrderedMapDetection pins the OrderedMap marker-
// interface dispatch via direct invocation with both value and
// pointer-held OrderedMap[any].
func TestWalkForTemplate_OrderedMapDetection(t *testing.T) {
	t.Parallel()
	om := types.NewOrderedMap[any]()
	om.Set("a", "1")
	om.Set("b", 2)

	// *OrderedMap[any] via interface detection.
	got := walkForTemplate(reflect.ValueOf(om))
	m, ok := got.(map[string]any)
	if !ok || m["a"] != "1" || m["b"] != 2 {
		t.Errorf("*OrderedMap → map; got %v", got)
	}

	// OrderedMap[any] value (CanAddr-based detection).
	var omValue types.OrderedMap[any]
	omValue.Set("k", "v")
	// Pass as a value through walkStruct; the marker interface is
	// detected via CanAddr branch when wrapping in a struct.
	type holder struct {
		Inner types.OrderedMap[any]
	}
	h := holder{Inner: omValue}
	got = walkForTemplate(reflect.ValueOf(h))
	hm, ok := got.(map[string]any)
	if !ok {
		t.Fatalf("struct holder → map; got %v", got)
	}
	innerMap, ok := hm["inner"].(map[string]any)
	if !ok || innerMap["k"] != "v" {
		t.Errorf("inner OrderedMap value → map; got %v", hm["inner"])
	}
}

// TestWalkForTemplate_StructAndMapAndSlice pins the three reflection
// kinds.
func TestWalkForTemplate_StructAndMapAndSlice(t *testing.T) {
	t.Parallel()
	// Struct.
	type s struct {
		Name  string `json:"name"`
		Empty string `json:"empty,omitempty"`
		Skip  string `json:"-"`
	}
	got := walkForTemplate(reflect.ValueOf(s{Name: "x"}))
	m, ok := got.(map[string]any)
	if !ok {
		t.Fatalf("struct → map; got %v", got)
	}
	if m["name"] != "x" {
		t.Errorf("name = %v; want x", m["name"])
	}
	if _, has := m["empty"]; has {
		t.Errorf("omitempty empty field should be dropped")
	}
	if _, has := m["-"]; has {
		t.Errorf(`json:"-" should be dropped`)
	}

	// Map (with string-convertible keys).
	got = walkForTemplate(reflect.ValueOf(map[string]int{"a": 1, "b": 2}))
	mm, ok := got.(map[string]any)
	if !ok {
		t.Fatalf("map → map; got %v", got)
	}
	if mm["a"] != 1 {
		t.Errorf("map[a] = %v; want 1", mm["a"])
	}

	// Slice.
	got = walkForTemplate(reflect.ValueOf([]int{1, 2, 3}))
	sl, ok := got.([]any)
	if !ok || len(sl) != 3 {
		t.Errorf("slice → []any of len 3; got %v", got)
	}
}

// TestFieldJSONName_AllParseArms pins the JSON-tag parser: name from
// tag, name as field name when no tag, dash-skip, omitempty, omitzero.
func TestFieldJSONName_AllParseArms(t *testing.T) {
	t.Parallel()
	type s struct {
		Tagged   string `json:"tagged"`
		Omit     string `json:"omit,omitempty"`
		OmitZero string `json:"omitz,omitzero"`
		Skip     string `json:"-"`
		NoTag    string
		Other    string `json:"-,"`
	}
	t1 := reflect.TypeOf(s{})

	cases := []struct {
		field    string
		wantName string
		wantOmit bool
		wantSkip bool
	}{
		{"Tagged", "tagged", false, false},
		{"Omit", "omit", true, false},
		{"OmitZero", "omitz", true, false},
		{"Skip", "", false, true},
		{"NoTag", "notag", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.field, func(t *testing.T) {
			f, _ := t1.FieldByName(tc.field)
			name, omit, skip := fieldJSONName(f)
			if name != tc.wantName || omit != tc.wantOmit || skip != tc.wantSkip {
				t.Errorf("got (%q, %v, %v); want (%q, %v, %v)",
					name, omit, skip, tc.wantName, tc.wantOmit, tc.wantSkip)
			}
		})
	}
	// The `json:"-,"` form is NOT a skip — it's a literal field name "-".
	f, _ := t1.FieldByName("Other")
	name, _, skip := fieldJSONName(f)
	if skip {
		t.Errorf(`json:"-,"  should NOT skip`)
	}
	_ = name
}

// TestTmplCtxValues_Populated pins the success path of the values
// projector by constructing an IRGraph with a valid IRPayload.
func TestTmplCtxValues_Populated(t *testing.T) {
	t.Parallel()
	graph := &types.IRGraph{}
	// ValuesMapping uses json.RawMessage payloads.
	graph.Spec.ValuesMapping.Set("node-x", []byte(`{"k":"v"}`))
	got := tmplCtxValues(graph, "node-x")
	if got.Len() == 0 {
		t.Errorf("populated values should not be empty; got %v", got)
	}
}

// TestTmplCtxInfra_Populated pins the success path of the infra
// projector.
func TestTmplCtxInfra_Populated(t *testing.T) {
	t.Parallel()
	graph := &types.IRGraph{}
	graph.Spec.InfraMapping.Set("node-x", []byte(`{"size":"small"}`))
	got := tmplCtxInfra(graph, "node-x")
	if got.Len() == 0 {
		t.Errorf("populated infra should not be empty; got %v", got)
	}
}

// TestEvaluateBoundaryFRTemplates_LocalsAndProvides pins the success
// path: locals + provides both evaluate; state.Evaluations is populated
// at the key.
func TestEvaluateBoundaryFRTemplates_LocalsAndProvides(t *testing.T) {
	t.Parallel()
	fr := &types.FeatureRecipe{}
	fr.Metadata.Name = "test-fr"
	fr.Spec.Locals.Set("L1", "literal-value")
	fr.Spec.Provides.Set("P1", "{{ .values.something }}")
	frCtx := &types.TemplateContext{}
	frCtx.Values.Set("something", "computed")
	state := NewBoundaryFRState()
	key := boundaryFRKey{BoundaryPath: "infra", FRInstance: "fr-i"}
	if err := evaluateBoundaryFRTemplates(fr, "fr-i", frCtx, state, key, redact.Keys{}, featureProvidesContract{}); err != nil {
		t.Fatalf("eval: %v", err)
	}
	if frCtx.Locals.Len() != 1 {
		t.Errorf("locals not populated; got %v", frCtx.Locals)
	}
	made := state.Evaluations[key]
	if got, _ := made.Provides.Get("P1"); got != "computed" {
		t.Errorf("provides not populated; got %v", made.Provides)
	}
	if got, _ := made.Locals.Get("L1"); got != "literal-value" {
		t.Errorf("locals not stored with the evaluation; got %v", made.Locals)
	}
}

// TestEvaluateBoundaryFRTemplates_LocalsError pins the error branch
// when a local template fails to evaluate.
func TestEvaluateBoundaryFRTemplates_LocalsError(t *testing.T) {
	t.Parallel()
	fr := &types.FeatureRecipe{}
	fr.Metadata.Name = "test-fr"
	fr.Spec.Locals.Set("bad", "{{ .missing | required \"forced fail\" }}")
	frCtx := &types.TemplateContext{}
	state := NewBoundaryFRState()
	key := boundaryFRKey{BoundaryPath: "p", FRInstance: "i"}
	err := evaluateBoundaryFRTemplates(fr, "i", frCtx, state, key, redact.Keys{}, featureProvidesContract{})
	if err == nil {
		t.Errorf("expected error from required-fail template")
	}
}

// TestBoundaryScopeFRTemplateClassificationBranches pins the classification every
// rule over a boundary-scope FeatureRecipe's inline template fields decides from:
// an admitted field, a per-component pillar, a mistyped key beneath a closed
// pillar, and a field that is not a template at all.
//
// It is asserted against the classification rather than against a refusal,
// because the classification is what has one home. Which identity a given fault
// commits, and what the resulting halt says, is the declared rules' own proof.
//
// The field column is part of the input because the classification selects the
// scope by field: the injectMapping rows read the same pillars the others do and
// are classified the other way round.
func TestBoundaryScopeFRTemplateClassificationBranches(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		field string
		text  string
		want  boundaryScopeFRTemplateFault
	}{
		{
			name:  "a reference this surface populates",
			field: "provides[dsn]",
			text:  "{{ .boundary.boundary_name }}",
			want:  boundaryScopeFRTemplateAdmitted,
		},
		{
			name:  "a pillar carried for the per-component path",
			field: "provides[dsn]",
			text:  "{{ .context.inject.env.K }}",
			want:  boundaryScopeFRTemplatePerComponentPillar,
		},
		{
			// The boundary pillar is a closed struct, so the admitted keys come
			// from its own fields and a typo beneath it is a reference that
			// exists nowhere rather than one this surface excludes.
			name:  "a mistyped key beneath a closed pillar",
			field: "provides[dsn]",
			text:  "{{ .boundary.name }}",
			want:  boundaryScopeFRTemplateUnknownRoot,
		},
		{
			name:  "a field that is not a template at all",
			field: "provides[dsn]",
			text:  "{{ .boundary.name ", // unterminated action
			want:  boundaryScopeFRTemplateUnparsed,
		},
		{
			// The injectMapping runs per consuming component, so the pillar the
			// row above refuses is the one it reads.
			name:  "a consumer's pillar in the injectMapping",
			field: featureRecipeFieldInjectMapping,
			text:  "{{ .context.inject.env.K }}",
			want:  boundaryScopeFRTemplateAdmitted,
		},
		{
			// And the boundary view the first row admits is one no consuming
			// component's context carries: a reference its scope does not define,
			// never a per-component pillar.
			name:  "the boundary view in the injectMapping",
			field: featureRecipeFieldInjectMapping,
			text:  "{{ .boundary.path }}",
			want:  boundaryScopeFRTemplateUnknownRoot,
		},
		{
			name:  "a guard on the boundary view in the injectMapping",
			field: featureRecipeFieldInjectMapping,
			text:  "{{ if .boundary }}yes{{ end }}",
			want:  boundaryScopeFRTemplateUnknownRoot,
		},
	} {
		if got := classifyBoundaryScopeFRTemplate(tc.field, tc.text).Fault; got != tc.want {
			t.Errorf("%s classified as fault %d; want %d", tc.name, got, tc.want)
		}
	}
}

// TestEvaluateBoundaryFRTemplates_FailingProvidesHaltChainsItsReason pins that a
// boundary-scope provides that fails to evaluate halts on the same envelope the
// component path builds: the halt heads with its own code, the condition the
// evaluation named stays matchable beneath it, and the one-line chain keeps the
// evaluation's reason, which a rendering that stops at a join would drop.
func TestEvaluateBoundaryFRTemplates_FailingProvidesHaltChainsItsReason(t *testing.T) {
	t.Parallel()
	head, _ := cerrors.ShortCodeOf(ErrProvidesEvaluation())
	fr := &types.FeatureRecipe{}
	fr.Metadata.Name = "test-fr"
	fr.Spec.Provides.Set("P1", `{{ index .values "noport" }}`)
	frCtx := &types.TemplateContext{}
	state := NewBoundaryFRState()
	key := boundaryFRKey{BoundaryPath: "infra", FRInstance: "fr-i"}
	err := evaluateBoundaryFRTemplates(fr, "fr-i", frCtx, state, key, redact.Keys{}, featureProvidesContract{})
	if err == nil {
		t.Fatal("the failing provides rendered; want the provides-evaluation halt")
	}
	if !errors.Is(err, ErrProvidesEvaluation()) {
		t.Fatalf("the halt is not the provides-evaluation condition: %v", err)
	}
	if !errors.Is(err, gotmpl.ErrIndexOfAbsentMapKey()) {
		t.Errorf("the condition the evaluation named is not matchable beneath the halt: %s", cerrors.CauseChain(err))
	}
	wantHead := "[" + string(cerrors.CatalogError) + " " + head + "]"
	got := cerrors.HeadedCauseChain(err)
	if !strings.HasPrefix(got, wantHead) {
		t.Errorf("the one-line form does not open with %q: %s", wantHead, got)
	}
	if !strings.Contains(got, "noport") {
		t.Errorf("the one-line form lost the evaluation's reason: %s", got)
	}
}
