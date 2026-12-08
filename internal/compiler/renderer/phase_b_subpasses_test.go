// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	"github.com/aggrega-ai/aggrega-cli/internal/redact"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/recipepin"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/aggrega-ai/aggrega-cli/pkg/validator"
)

// minimalCtx returns a TemplateContext with the minimum non-nil substructure
// the sub-pass functions read from.
func minimalCtx() *types.TemplateContext {
	return &types.TemplateContext{
		Context: types.ContextBlock{InstanceID: "test-node"},
		Values:  types.OrderedMap[any]{},
		Infra:   types.OrderedMap[any]{},
	}
}

func minimalRecipe(name string) *types.Recipe {
	return &types.Recipe{
		APIVersion: "aggrega.ai/v1beta1",
		Kind:       "Recipe",
		Metadata:   types.RecipeMetadata{Name: name, Version: "1.0.0"},
		Spec:       types.RecipeSpec{Capability: "helm", Implements: "core/test:1.0.0"},
	}
}

// ----- TestPhaseB_ContextAvailabilityMatrix -----

// Verifies the per-sub-pass availability matrix per chapter 16 §5.2:
// .source is nil before B.0; populated from B.0 onward.
// .workload is nil before B.2; populated from B.2 onward (when declared).
func TestPhaseB_ContextAvailabilityMatrix(t *testing.T) {
	t.Parallel()

	ctx := minimalCtx()
	r := minimalRecipe("test")
	r.Spec.Source = "./chart"
	r.Spec.ValuesMapping = types.ValuesMapping{Inline: `{"image": "demo:1"}`}
	state := NewPhaseBState(r, "test-node", "default", "recipe.yaml")
	emptyLocals := types.OrderedMap[string]{}

	// Before B.0: .source nil, .workload nil.
	if ctx.Source != nil {
		t.Errorf("before B.0: ctx.Source must be nil, got %v", ctx.Source)
	}
	if ctx.Workload != nil {
		t.Errorf("before B.0: ctx.Workload must be nil")
	}

	// After B.0: .source populated; .workload still nil.
	if err := phaseB0(ctx, state, emptyLocals); err != nil {
		t.Fatalf("phaseB0: %v", err)
	}
	if ctx.Source == nil {
		t.Errorf("after B.0: ctx.Source must be populated")
	}
	if ctx.Workload != nil {
		t.Errorf("after B.0: ctx.Workload must still be nil")
	}
	if state.PhaseReached != 0 {
		t.Errorf("after B.0: state.PhaseReached = %d, want 0", state.PhaseReached)
	}

	// After B.1: .source still populated; .workload still nil; ResolvedValues set.
	if err := phaseB1(ctx, state); err != nil {
		t.Fatalf("phaseB1: %v", err)
	}
	if state.ResolvedValues == nil {
		t.Errorf("after B.1: state.ResolvedValues must be populated")
	}
	if ctx.Workload != nil {
		t.Errorf("after B.1: ctx.Workload must still be nil")
	}
	if state.PhaseReached != 1 {
		t.Errorf("after B.1: state.PhaseReached = %d, want 1", state.PhaseReached)
	}

	// After B.2 (no workload declared): .workload still nil — sourced-mode
	// Recipe doesn't trigger workload parsing.
	emptySlots := validator.WorkloadSlots{}
	if err := phaseB2(ctx, state, emptySlots); err != nil {
		t.Fatalf("phaseB2: %v", err)
	}
	if ctx.Workload != nil {
		t.Errorf("after B.2 with no workload: ctx.Workload must remain nil")
	}
	if state.PhaseReached != 2 {
		t.Errorf("after B.2: state.PhaseReached = %d, want 2", state.PhaseReached)
	}
}

// Verifies the matrix when a workload IS declared: ctx.Workload populates
// from B.2 onward. Companion to TestPhaseB_ContextAvailabilityMatrix which
// covers the no-workload case.
func TestPhaseB_ContextAvailabilityMatrix_WorkloadPopulates(t *testing.T) {
	t.Parallel()

	ctx := minimalCtx()
	r := minimalRecipe("test")
	r.Spec.Workload = types.WorkloadTemplate{Inline: `apiVersion: aggrega.ai/v1beta1
kind: Workload
containers:
  main:
    image: app:1.0
`}
	state := NewPhaseBState(r, "test-node", "default", "recipe.yaml")
	emptyLocals := types.OrderedMap[string]{}
	emptySlots := validator.WorkloadSlots{}

	if err := phaseB0(ctx, state, emptyLocals); err != nil {
		t.Fatalf("phaseB0: %v", err)
	}
	// Before B.2: ctx.Workload still nil.
	if ctx.Workload != nil {
		t.Errorf("before B.2: ctx.Workload must be nil")
	}

	if err := phaseB1(ctx, state); err != nil {
		t.Fatalf("phaseB1: %v", err)
	}
	if ctx.Workload != nil {
		t.Errorf("after B.1: ctx.Workload must still be nil")
	}

	if err := phaseB2(ctx, state, emptySlots); err != nil {
		t.Fatalf("phaseB2: %v", err)
	}
	// After B.2: ctx.Workload populates.
	if ctx.Workload == nil {
		t.Fatal("after B.2 with workload declared: ctx.Workload must be populated")
	}
	main, ok := ctx.Workload.Containers.Get("main")
	if !ok || main.Image != "app:1.0" {
		t.Errorf("ctx.Workload.Containers.main: %+v", main)
	}
}

// ----- TestPhaseB2_WorkloadValidationFlow -----

// Verifies B.2's three-stage flow: yaml.Unmarshal + ValidateWorkload +
// ValidateWorkloadAttachments. Each stage's failure mode produces a distinct
// error type.
func TestPhaseB2_WorkloadValidationFlow_ValidPasses(t *testing.T) {
	t.Parallel()
	ctx := minimalCtx()
	r := minimalRecipe("test")
	r.Spec.Workload = types.WorkloadTemplate{Inline: `apiVersion: aggrega.ai/v1beta1
kind: Workload
containers:
  main:
    image: app:1.0
`}
	state := NewPhaseBState(r, "test", "default", "recipe.yaml")
	emptySlots := validator.WorkloadSlots{}

	// Run prerequisites (B.0, B.1) so the template eval has a complete ctx.
	emptyLocals := types.OrderedMap[string]{}
	if err := phaseB0(ctx, state, emptyLocals); err != nil {
		t.Fatalf("phaseB0: %v", err)
	}
	if err := phaseB1(ctx, state); err != nil {
		t.Fatalf("phaseB1: %v", err)
	}

	if err := phaseB2(ctx, state, emptySlots); err != nil {
		t.Fatalf("phaseB2: %v", err)
	}
	if state.ParsedWorkload == nil {
		t.Fatal("state.ParsedWorkload must be populated")
	}
	if ctx.Workload == nil {
		t.Fatal("ctx.Workload must be populated")
	}
	main, ok := state.ParsedWorkload.Containers.Get("main")
	if !ok || main.Image != "app:1.0" {
		t.Errorf("parsed workload main container: %+v", main)
	}
}

func TestPhaseB2_WorkloadValidationFlow_BadServiceTypeFails(t *testing.T) {
	t.Parallel()
	ctx := minimalCtx()
	r := minimalRecipe("test")
	r.Spec.Workload = types.WorkloadTemplate{Inline: `apiVersion: aggrega.ai/v1beta1
kind: Workload
containers:
  main:
    image: app:1.0
services:
  api:
    type: Bogus
    ports:
      web: 8080
`}
	state := NewPhaseBState(r, "test", "default", "recipe.yaml")
	emptySlots := validator.WorkloadSlots{}

	emptyLocals := types.OrderedMap[string]{}
	_ = phaseB0(ctx, state, emptyLocals)
	_ = phaseB1(ctx, state)

	err := phaseB2(ctx, state, emptySlots)
	if !errors.Is(err, validator.ErrWorkloadValidation()) {
		t.Fatalf("expected ErrWorkloadValidation, got %v", err)
	}
}

// TestPhaseB2_WorkloadTemplateStrayTopLevelKeyFails pins that the rendered
// workload document is checked as the bytes the template produced. The Workload
// schema closes the document to its declared top-level keys, so a stray or
// misspelled one is a violation — but a decode into the typed model discards
// any key the model does not name, which makes the violation unobservable from
// the decoded value alone. The stray key here is the whole point of the test:
// remove it and nothing distinguishes this case from a valid workload.
func TestPhaseB2_WorkloadTemplateStrayTopLevelKeyFails(t *testing.T) {
	t.Parallel()
	ctx := minimalCtx()
	r := minimalRecipe("test")
	r.Spec.Workload = types.WorkloadTemplate{Inline: `apiVersion: aggrega.ai/v1beta1
kind: Workload
replicaz: 3
containers:
  main:
    image: app:1.0
`}
	state := NewPhaseBState(r, "test", "default", "recipe.yaml")
	emptySlots := validator.WorkloadSlots{}

	emptyLocals := types.OrderedMap[string]{}
	_ = phaseB0(ctx, state, emptyLocals)
	_ = phaseB1(ctx, state)

	err := phaseB2(ctx, state, emptySlots)
	if !errors.Is(err, validator.ErrWorkloadValidation()) {
		t.Fatalf("expected ErrWorkloadValidation for a stray top-level key, got %v", err)
	}
	if !strings.Contains(err.Error(), "replicaz") {
		t.Errorf("error must name the offending key; got %v", err)
	}
}

// TestPhaseB2_WorkloadTemplateUnknownPortKeyReportsWorkloadValidation pins that a
// container port written as a map carrying a key the port form does not name
// halts under the Workload validation condition, so the halt prints its short
// code, and that the printed cause still names the key.
func TestPhaseB2_WorkloadTemplateUnknownPortKeyReportsWorkloadValidation(t *testing.T) {
	t.Parallel()
	ctx := minimalCtx()
	r := minimalRecipe("test")
	r.Spec.Workload = types.WorkloadTemplate{Inline: `apiVersion: aggrega.ai/v1beta1
kind: Workload
containers:
  main:
    image: app:1.0
    ports:
      web:
        port: 8080
        range: 8000-8010
`}
	state := NewPhaseBState(r, "test", "default", "recipe.yaml")
	emptySlots := validator.WorkloadSlots{}

	emptyLocals := types.OrderedMap[string]{}
	_ = phaseB0(ctx, state, emptyLocals)
	_ = phaseB1(ctx, state)

	err := phaseB2(ctx, state, emptySlots)
	if !errors.Is(err, validator.ErrWorkloadValidation()) {
		t.Fatalf("expected ErrWorkloadValidation for an unknown key in a port map, got %v", err)
	}
	var wve *validator.WorkloadValidationError
	if !errors.As(err, &wve) || len(wve.Findings) != 1 || !strings.Contains(wve.Findings[0].Constraint, "range") {
		t.Errorf("the finding must carry the decode cause naming the key; got %#v", wve)
	}
}

// TestPhaseB2_WorkloadTemplateEmptyRequiredValueFails pins the complementary
// direction: a value the document carries as an explicit empty string satisfies
// the schema in the document and vanishes when the document is decoded into the
// typed model, where the schema then reports it missing. So the render path runs
// both checks deliberately — neither one subsumes the other, and deleting
// either loses a rejection class the remaining one cannot see.
func TestPhaseB2_WorkloadTemplateEmptyRequiredValueFails(t *testing.T) {
	t.Parallel()
	ctx := minimalCtx()
	r := minimalRecipe("test")
	r.Spec.Workload = types.WorkloadTemplate{Inline: `apiVersion: aggrega.ai/v1beta1
kind: Workload
containers:
  main:
    image: ""
`}
	state := NewPhaseBState(r, "test", "default", "recipe.yaml")
	emptySlots := validator.WorkloadSlots{}

	emptyLocals := types.OrderedMap[string]{}
	_ = phaseB0(ctx, state, emptyLocals)
	_ = phaseB1(ctx, state)

	err := phaseB2(ctx, state, emptySlots)
	if !errors.Is(err, validator.ErrWorkloadValidation()) {
		t.Fatalf("expected ErrWorkloadValidation for an empty required value, got %v", err)
	}
	if !strings.Contains(err.Error(), "image") {
		t.Errorf("error must name the missing property; got %v", err)
	}
}

func TestPhaseB2_WorkloadValidationFlow_FeaturesSchemaFails(t *testing.T) {
	t.Parallel()
	ctx := minimalCtx()
	r := minimalRecipe("test")
	r.Spec.Workload = types.WorkloadTemplate{Inline: `apiVersion: aggrega.ai/v1beta1
kind: Workload
containers:
  main:
    image: app:1.0
    attachments:
      DB:
        from: undeclared-slot
        as: env
`}
	state := NewPhaseBState(r, "test", "default", "recipe.yaml")

	// Slots: only "other" exists; the workload references "undeclared-slot".
	slots := types.OrderedMap[types.AttachmentSlot]{}
	slots.Set("other", types.AttachmentSlot{Inject: []string{"env"}})

	emptyLocals := types.OrderedMap[string]{}
	_ = phaseB0(ctx, state, emptyLocals)
	_ = phaseB1(ctx, state)

	err := phaseB2(ctx, state, validator.WorkloadSlots{Own: slots})
	if !errors.Is(err, validator.ErrWorkloadFeaturesSchema()) {
		t.Fatalf("expected ErrWorkloadFeaturesSchema, got %v", err)
	}
}

// envPairSlots declares the credential slot the env-pair fixtures below name,
// with env delivery permitted, and puts its fill's published locators on ctx —
// so the slot checks and the referenceability check that run beside the
// environment check pass, and a refusal can only come from the pair itself.
func envPairSlots(ctx *types.TemplateContext) validator.WorkloadSlots {
	slots := types.OrderedMap[types.AttachmentSlot]{}
	slots.Set("credential", types.AttachmentSlot{Inject: []string{"env"}})
	locators := types.OrderedMap[string]{}
	locators.Set("name", "app-db")
	locators.Set("key", "password")
	ctx.Features.Set("credential", types.TemplateAttachment{Type: "example/credential", Provides: locators})
	return validator.WorkloadSlots{Own: slots}
}

// envPairDescribedFacts stands in for the earlier presentation the mid-render one
// extends. It carries no value behind the interface: the rule asked below reads a
// mid-render fact only, so any earlier-stage read panics rather than answering a
// zero value.
type envPairDescribedFacts struct{ constraint.DescribedView }

// envPairRender runs the sub-passes up to and including the Workload's own over a
// Recipe whose Workload is the given text, records the mid-render state into a
// retention presented the way a build presents it, and asks the rule declared over
// the Workload at the seam a build asks it at — the same order the node walk runs
// them in. It returns the state and what the rule raised.
//
// The sub-passes are required to pass: a refusal from any of them would mean the
// rule below was never asked, and a test reading that as the rule's verdict would
// be reading the wrong check.
func envPairRender(t *testing.T, ctx *types.TemplateContext, workload string) (*PhaseBState, error) {
	t.Helper()
	r := minimalRecipe("test")
	r.Spec.Workload = types.WorkloadTemplate{Inline: workload}
	state := NewPhaseBState(r, "test", "default", "recipe.yaml")
	state.hydrated = newHydratedProjections(nil)
	state.hydratedFacts = newHydratedView(envPairDescribedFacts{}, state.hydrated)
	if state.hydratedFacts == nil {
		t.Fatal("the mid-render presentation was not built, so the rule below would never be asked")
	}
	slots := envPairSlots(ctx)

	emptyLocals := types.OrderedMap[string]{}
	if err := phaseB0(ctx, state, emptyLocals); err != nil {
		t.Fatalf("phaseB0: %v", err)
	}
	if err := phaseB1(ctx, state); err != nil {
		t.Fatalf("phaseB1: %v", err)
	}
	if err := phaseB2(ctx, state, slots); err != nil {
		t.Fatalf("phaseB2 refused the fixture, so the rule over the Workload is never asked: %v", err)
	}
	state.hydrated.recordNode(state)
	return state, runWorkloadEnvironmentRule(nil, state)
}

// TestTheWorkloadEnvironmentRuleHaltsAPairPhaseB2Admits pins that a container
// naming one environment variable both as a variable and as an env-delivered
// attachment passes the Workload's own sub-pass — the checks there admit it — and
// is refused at the seam after it, under the condition that names exactly that,
// positioned at the Recipe's Workload key and naming the variable and the
// container. That seam is before the artifacts pass and workload synthesis, so the
// pair never reaches a provider.
func TestTheWorkloadEnvironmentRuleHaltsAPairPhaseB2Admits(t *testing.T) {
	t.Parallel()
	state, err := envPairRender(t, minimalCtx(), `apiVersion: aggrega.ai/v1beta1
kind: Workload
containers:
  main:
    image: app:1.0
    variables:
      DB_PASSWORD: plain
    attachments:
      DB_PASSWORD:
        from: credential
        as: env
`)
	if state.ParsedWorkload == nil {
		t.Fatal("phaseB2 published no Workload, so the recording the rule reads holds no container")
	}
	if !errors.Is(err, validator.ErrDuplicateContainerEnvironmentVariable()) {
		t.Fatalf("expected the duplicate-environment-variable condition, got %v", err)
	}
	var ce *cerrors.CompilerError
	if !errors.As(err, &ce) {
		t.Fatalf("the halt is not a positioned diagnostic: %T %v", err, err)
	}
	if got := ce.Source(); got.File != "recipe.yaml" || got.Locator != ".spec.workload" {
		t.Errorf("the halt is positioned at %q; want the Recipe's Workload key, recipe.yaml at .spec.workload",
			got.String())
	}
	const want = `a container declares one environment variable twice ("DB_PASSWORD", container "main"). ` +
		"Rename one of the two, or write them under complementary template conditions so that only one of them renders"
	if got := ce.Message(); got != want {
		t.Errorf("the halt reads\n  %s\nwant\n  %s", got, want)
	}
}

// TestTheWorkloadEnvironmentRulePassesAGuardedPair pins the other half: a template
// writing the variable and the attachment under complementary conditions renders
// only one of them, and the rendered Workload is what the rule reads, so either
// side of the condition passes and carries the name exactly once.
//
// The recorded names are read back as well, so a pass here cannot be a rule that
// was never asked about a container: the container is recorded with the name in
// exactly one of its two lists.
func TestTheWorkloadEnvironmentRulePassesAGuardedPair(t *testing.T) {
	t.Parallel()
	const guarded = `apiVersion: aggrega.ai/v1beta1
kind: Workload
containers:
  main:
    image: app:1.0
{{- if .values.useCredential }}
    attachments:
      DB_PASSWORD:
        from: credential
        as: env
{{- else }}
    variables:
      DB_PASSWORD: plain
{{- end }}
`
	for _, useCredential := range []bool{true, false} {
		t.Run(map[bool]string{true: "the attachment renders", false: "the variable renders"}[useCredential], func(t *testing.T) {
			t.Parallel()
			ctx := minimalCtx()
			ctx.Values.Set("useCredential", useCredential)
			state, err := envPairRender(t, ctx, guarded)
			if err != nil {
				t.Fatalf("a guarded pair renders one of the two and must pass; got %v", err)
			}
			containers := state.hydratedFacts.ParsedNodeWorkloadEnvironmentNames("test")
			if len(containers) != 1 || containers[0].Init || containers[0].Name != "main" {
				t.Fatalf("recorded containers %+v; want the one main container", containers)
			}
			asAttachment := slices.Contains(containers[0].EnvAttachments, "DB_PASSWORD")
			asVariable := slices.Contains(containers[0].Variables, "DB_PASSWORD")
			if asAttachment != useCredential || asVariable == useCredential {
				t.Errorf("recorded DB_PASSWORD as attachment=%v, as variable=%v; want exactly the %s",
					asAttachment, asVariable, map[bool]string{true: "attachment", false: "variable"}[useCredential])
			}
		})
	}
}

// ----- TestPhaseB3_NoArtifactsNoOp -----
//
// Positive cases for the artifacts evaluator live in artifacts_test.go.
// This guard verifies the no-artifacts fast path remains a clean no-op.

func TestPhaseB3_NoArtifacts_NoError(t *testing.T) {
	t.Parallel()
	r := minimalRecipe("test")
	state := NewPhaseBState(r, "test", "default", "recipe.yaml")

	if err := phaseB3(context.Background(), minimalCtx(), state, stubEngine{}, NodeRenderContext{}); err != nil {
		t.Errorf("expected no error when no artifacts declared, got %v", err)
	}
	if state.PhaseReached != 3 {
		t.Errorf("PhaseReached after B.3 = %d, want 3", state.PhaseReached)
	}
}

// ----- the rule over a node's own emitted names -----

// nodeEmissionVerdict drives the rule declared over one node's own emission across
// the emission it is handed, and returns the render's halt.
//
// It records the emission into a real retention, presents it through the real
// presentation, and asks the rule through the framework's own traversal over the
// real coordinate axis — so what these cases exercise is the production path rather
// than the predicate in isolation. The caller-presentation flag is true, because
// these cases are about what the rule decides rather than about the arrangement that
// would make it skip.
func nodeEmissionVerdict(t *testing.T, files []EmittedFile) error {
	t.Helper()
	state := NewPhaseBState(minimalRecipe("test"), "test", "default", "recipe.yaml")
	state.EmittedFiles = files

	retention := newEmittedProjections()
	retention.recordNode(state)
	view := newEmittedView(stubHydratedForEmitted{}, retention)
	if view == nil {
		t.Fatal("no view was built over the retention, so a verdict from it would certify nothing")
	}
	axis := retention.coordinates()
	if axis == nil {
		t.Fatal("no coordinate axis was built over the retention")
	}
	// The traversal must reach a subject. An axis that selected none would report no
	// objection and read exactly like a rule that ran and approved.
	if visited := len(axis.NodeEmittedPaths("test")); visited == 0 {
		t.Fatal("the traversal would visit no emitted name; a verdict from it would certify nothing")
	}
	return runNodeEmissionCollisionRule(
		context.Background().Err, true, view, axis,
		constraint.NodeInstance{ID: "test", SourceFile: "aggregate.yaml"},
	)
}

// Verifies the rule is scoped to two blocks meeting on ONE name, and not to two
// blocks emitting names that merely resemble each other. Two attachments emitting a
// file called "deployment.yaml" under their own "features/<host>/<instance>/"
// prefix do not meet: the name each carries is the whole path, so the two differ.
func TestNodeEmission_DistinctPrefixedNames_NoCollision(t *testing.T) {
	t.Parallel()
	err := nodeEmissionVerdict(t, []EmittedFile{
		{Name: "features/api/mon/deployment.yaml", Origin: EmitOriginSource, Body: []byte("a")},
		{Name: "features/api/log/deployment.yaml", Origin: EmitOriginSource, Body: []byte("b")},
	})
	if err != nil {
		t.Errorf("names that differ do not meet, so the rule must not fire, got %v", err)
	}
}

// Verifies two blocks meeting on one name halt, and that the diagnostic names both
// the output name and the two blocks — which is what makes the finding actionable,
// since a name alone does not say which of two blocks to rename.
func TestNodeEmission_TwoBlocksOnOneName_Halts(t *testing.T) {
	t.Parallel()
	err := nodeEmissionVerdict(t, []EmittedFile{
		{Name: "deployment.yaml", Origin: EmitOriginSource, Body: []byte("a")},
		{Name: "deployment.yaml", Origin: EmitOriginWorkload, Body: []byte("b")},
	})
	if !errors.Is(err, validator.ErrRecipeFilenameCollisionAcrossInputKinds()) {
		t.Fatalf("expected ErrRecipeFilenameCollisionAcrossInputKinds, got %v", err)
	}
	msg := err.Error()
	if !strings.Contains(msg, "deployment.yaml") {
		t.Errorf("the diagnostic should name the output name, got: %v", msg)
	}
	if !strings.Contains(msg, "source") || !strings.Contains(msg, "workload") {
		t.Errorf("the diagnostic should name both contributing blocks, got: %v", msg)
	}
}

// Verifies that ONE block emitting several files under one name does not fire the
// rule. That is one authoring decision rather than two blocks meeting, and the
// retention records such a block as a single contributor for exactly that reason;
// duplicate keys inside one artifacts block are refused when the document is
// decoded.
func TestNodeEmission_OneBlockRepeatingAName_NoCollision(t *testing.T) {
	t.Parallel()
	err := nodeEmissionVerdict(t, []EmittedFile{
		{Name: "config.yaml", Origin: EmitOriginArtifactsInline, Body: []byte("a")},
		{Name: "config.yaml", Origin: EmitOriginArtifactsInline, Body: []byte("b")},
	})
	if err != nil {
		t.Errorf("one block repeating a name is one contributor, so the rule must not fire, got %v", err)
	}
}

// ----- phaseB4 dispatch -----

// Verifies phaseB4 is a no-op when no Workload was parsed.
func TestPhaseB4_NoWorkload_NoOp(t *testing.T) {
	t.Parallel()
	ctx := minimalCtx()
	r := minimalRecipe("test")
	state := NewPhaseBState(r, "test", "default", "recipe.yaml")
	// state.ParsedWorkload remains nil.

	if err := phaseB4(context.Background(), ctx, state, nil, NodeRenderContext{}); err != nil {
		t.Errorf("phaseB4 with nil workload should be a no-op, got %v", err)
	}
	if len(state.EmittedFiles) != 0 {
		t.Errorf("EmittedFiles should remain empty, got %d", len(state.EmittedFiles))
	}
	if state.PhaseReached != 4 {
		t.Errorf("PhaseReached after B.4 = %d, want 4", state.PhaseReached)
	}
}

// ----- NewPhaseBState -----

func TestNewPhaseBState_FieldsPopulated(t *testing.T) {
	t.Parallel()
	r := minimalRecipe("test")
	state := NewPhaseBState(r, "node-id", "boundary-x", "/tmp/recipe.yaml")

	if state.Recipe != r {
		t.Errorf("Recipe pointer mismatch")
	}
	if state.NodeID != "node-id" {
		t.Errorf("NodeID: %q", state.NodeID)
	}
	if state.BoundaryPath != "boundary-x" {
		t.Errorf("BoundaryPath: %q", state.BoundaryPath)
	}
	if state.RecipePath != "/tmp/recipe.yaml" {
		t.Errorf("RecipePath: %q", state.RecipePath)
	}
	if state.RecipeName != "test" {
		t.Errorf("RecipeName: %q", state.RecipeName)
	}
	if state.RecipeVersion != "1.0.0" {
		t.Errorf("RecipeVersion: %q", state.RecipeVersion)
	}
	if state.PhaseReached != -1 {
		t.Errorf("PhaseReached should start at -1, got %d", state.PhaseReached)
	}
}

func TestNewPhaseBState_NilRecipe(t *testing.T) {
	t.Parallel()
	state := NewPhaseBState(nil, "node-id", "default", "")
	if state.Recipe != nil {
		t.Errorf("Recipe should be nil")
	}
	if state.RecipeName != "" {
		t.Errorf("RecipeName should be empty for nil recipe, got %q", state.RecipeName)
	}
}

// TestFeatureRecipeInputKindRefusalNamesTheCapabilityWithoutItsPin renders a
// FeatureRecipe whose capability carries a version pin against a provider that
// claims no input kind, and reads the refusal: it names the provider as the
// annotation advisory beside it does, by its engine kind, with the pin left off.
func TestFeatureRecipeInputKindRefusalNamesTheCapabilityWithoutItsPin(t *testing.T) {
	t.Parallel()

	const capability = "helm:9.9.9"
	fr := &types.FeatureRecipe{}
	fr.Spec.Capability = capability
	fr.Spec.Artifacts.Set("policy.yaml", types.ArtifactEntry{})

	_, _, err := renderFeatureRecipeFiles(
		context.Background(), &contractProvider{caps: ProviderInputKinds{}}, fr, &types.TemplateContext{},
		NodeRenderContext{NodeID: "web"}, nil, nil, "", recipepin.Pins{}, attachmentIdentity{}, nodeSubject("web"), nil,
		types.OrderedMap[types.AttachmentSlot]{}, nil, nil, types.OrderedMap[string]{}, nil, nil, redact.Keys{},
	)
	if err == nil {
		t.Fatal("the render completed over a provider claiming no input kind; want a refusal")
	}
	if !errors.Is(err, ErrUnsupportedInputKind()) {
		t.Fatalf("the refusal does not carry the input-kind condition: %v", err)
	}
	chain := cerrors.CauseChain(err)
	if want := `"` + ProviderEngineKind(capability) + `"`; !strings.Contains(chain, want) {
		t.Errorf("the refusal does not name the provider as %s.\nfull refusal: %s", want, chain)
	}
	if strings.Contains(chain, "9.9.9") {
		t.Errorf("the refusal carries the capability's version pin.\nfull refusal: %s", chain)
	}
}
