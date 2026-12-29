// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	"github.com/aggrega-ai/aggrega-cli/internal/wasm"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/pluginpath"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// The proofs in this file cover the site that invokes the rules declared over
// what a build's plugins report about themselves: that it observes the caller's
// cancellation signal per iteration rather than at the end, that it renders what
// the rules raised as a halt carrying each finding's own position, and that it
// asks nothing of a render given no plugin resolution.

// The cancellation fixture. Three components, each carrying two steps of its own
// Recipe pipeline, so a walk stopped after the first component's turn is a
// different number from a walk that ran to the end. Every step is refused, so a
// completed walk raises six objections and a stopped one raises none.
const cancelNodeCount, cancelStepsPerNode = 3, 2

// cancelAxes presents the fixture's nodes and their steps, and nothing else: the
// attachment and boundary axes answer empty, so the walk under observation is the
// first of the four and the withdrawal it sees is its own.
type cancelAxes struct{}

func (cancelAxes) Nodes() []constraint.NodeInstance {
	out := make([]constraint.NodeInstance, 0, cancelNodeCount)
	for _, id := range cancelNodeIDs() {
		out = append(out, constraint.NodeInstance{ID: id, SourceFile: "aggregate.yaml", AuthoredName: id})
	}
	return out
}

func (cancelAxes) PipelineSteps(node string) []constraint.AuthoredCoordinate {
	out := make([]constraint.AuthoredCoordinate, 0, cancelStepsPerNode)
	for _, step := range cancelStepIDs() {
		out = append(out, constraint.AuthoredCoordinate{Value: step, SourceFile: cancelRecipeFile(node)})
	}
	return out
}

// cancelRecipeFile is the file of the Recipe one fixture node binds. Each node
// binds a Recipe of its own, so a refused step is a separate finding in each of
// them; components sharing one Recipe would raise one finding between them.
func cancelRecipeFile(node string) string { return "recipes/" + node + ".yaml" }

func (cancelAxes) Attachments(_ string) []string { return nil }

func (cancelAxes) AttachmentPipelineSteps(_ string, _ string) []constraint.AuthoredCoordinate {
	return nil
}

func (cancelAxes) Boundaries() []constraint.AuthoredCoordinate { return nil }

func (cancelAxes) BoundaryAttachments(_ string) []string { return nil }

func (cancelAxes) BoundaryAttachmentPipelineSteps(_ string, _ string) []constraint.AuthoredCoordinate {
	return nil
}

func cancelNodeIDs() []string { return []string{"node-a", "node-b", "node-c"} }
func cancelStepIDs() []string { return []string{"first", "second"} }

// refusingFacts answers every step's declared targets with a set that names no
// provider, so every subject the walk reaches is refused. It counts the reads so a
// stopped walk is measured by the subjects it reached rather than by the error it
// returned.
//
// It embeds the presentation interface with no value behind it, so a rule reading
// a fact these proofs do not supply panics rather than answering a zero value.
type refusingFacts struct {
	constraint.DescribedView

	reads    *int
	withdraw func()
	// triggerAt is the 1-based read at which the caller withdraws, or 0 for a
	// caller that never does.
	triggerAt int
}

func (f refusingFacts) StepExportScope(_ string, _ string) string { return types.ScopeOwn }

func (f refusingFacts) NodeRenderingProvider(_ string) string { return "helm" }

func (f refusingFacts) StepPluginCompatibleCapabilities(_ string, _ string) []string {
	*f.reads++
	if f.triggerAt != 0 && *f.reads == f.triggerAt && f.withdraw != nil {
		f.withdraw()
	}
	return nil
}

// TestTheDescribedStageWalkStopsOnTheIterationAfterTheSignalTurns proves the
// invocation observes the caller's signal per iteration rather than reporting a
// withdrawal after a completed walk.
//
// # The trigger index is derived from THIS walk's order, not carried
//
// The walk over a node's own pipeline is outermost by node and inner by step, and
// the signal is read once per node — as the first statement of the outer loop's
// body. So a withdrawal inside the FIRST node's first step read is seen at the
// second node's signal read: the first node's remaining steps are evaluated
// (they are inside the iteration already entered) and no later node is entered at
// all. The reached count is therefore exactly one node's worth of steps.
//
// # Why the count and not the error
//
// A walk that ran to the end and reported the withdrawal afterwards returns the
// same error as one that stopped partway. The exact equality below is what
// separates them, and the control beside it is what stops the pair passing on a
// walk that reaches nothing.
func TestTheDescribedStageWalkStopsOnTheIterationAfterTheSignalTurns(t *testing.T) {
	t.Parallel()

	total := cancelNodeCount * cancelStepsPerNode
	if cancelNodeCount < 2 || cancelStepsPerNode < 1 {
		t.Fatalf("the fixture holds %d node(s) of %d step(s); one node's worth and the whole walk are the same number",
			cancelNodeCount, cancelStepsPerNode)
	}

	// CONTROL — an uncancellable caller reaches every step and the rules raise one
	// objection per step. Without this the assertions below would pass on a walk
	// that reached nothing.
	controlReads := 0
	controlErr := runDescribedStageRules(
		context.Background(),
		constraint.DescribedView(refusingFacts{reads: &controlReads}),
		cancelAxes{}, true,
	)
	if controlReads != total {
		t.Fatalf("the control walk reached %d step(s) of %d; the fixture does not present what these proofs assume",
			controlReads, total)
	}
	if controlErr == nil {
		t.Fatal("the control walk raised nothing over a fixture whose every step is refused")
	}
	if errors.Is(controlErr, context.Canceled) {
		t.Fatalf("the control walk reported a withdrawal no caller made: %v", controlErr)
	}

	// THE MEASUREMENT — the caller withdraws inside the first node's first step.
	withdrawn, withdraw := context.WithCancel(context.Background())
	defer withdraw()
	reads := 0
	err := runDescribedStageRules(
		withdrawn,
		constraint.DescribedView(refusingFacts{reads: &reads, withdraw: withdraw, triggerAt: 1}),
		cancelAxes{}, true,
	)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("the walk returned %v for a caller that withdrew, want the withdrawal", err)
	}
	if reads != cancelStepsPerNode {
		t.Errorf("the walk reached %d step(s) for a caller that withdrew during the first node's first step; "+
			"want exactly %d — the first node's own steps and no later node's.\n"+
			"The exact equality is the point: a walk that reached all %d and reported the withdrawal at the "+
			"end returns the same error as one that stopped here.",
			reads, cancelStepsPerNode, total)
	}
	if reads >= total {
		t.Errorf("the walk reached every step of the enumeration (%d of %d), so it reported the "+
			"cancellation at the end rather than observing it per iteration", reads, total)
	}
	t.Logf("the walk reached %d step(s) of %d before stopping, and returned the caller's withdrawal", reads, total)
}

// TestTheDescribedStageHaltCarriesEveryFindingsOwnPosition proves the conversion
// renders each raised objection as a diagnostic of its own, positioned at the
// entity that declares the step and the authored key inside it.
//
// A single message naming several steps can be navigated to none of them, which
// is why the findings are not folded together.
func TestTheDescribedStageHaltCarriesEveryFindingsOwnPosition(t *testing.T) {
	t.Parallel()

	reads := 0
	err := runDescribedStageRules(
		context.Background(),
		constraint.DescribedView(refusingFacts{reads: &reads}),
		cancelAxes{}, true,
	)
	if err == nil {
		t.Fatal("the rules raised nothing over a fixture whose every step is refused")
	}
	if !errors.Is(err, ErrPluginProviderIncompatible()) {
		t.Errorf("the halt does not carry the incompatibility condition: %v", err)
	}

	// The envelope carries the joined set rather than one member, which is the
	// shape a display surface renders every member of. Reading the position off
	// each member is the assertion: an envelope's own Error text is its message
	// alone, so a string search over it would report nothing whichever shape the
	// chain has.
	var envelope *cerrors.CompilerError
	if !errors.As(err, &envelope) {
		t.Fatalf("the halt is not a categorised diagnostic: %v", err)
	}
	joined, isMulti := envelope.Unwrap().(interface{ Unwrap() []error })
	if !isMulti {
		t.Fatalf("the envelope wraps a single error rather than the set the rules raised: %T", envelope.Unwrap())
	}
	members := joined.Unwrap()
	if got, want := len(members), cancelNodeCount*cancelStepsPerNode; got != want {
		t.Fatalf("the envelope carries %d finding(s); want %d — one per refused step", got, want)
	}

	positions := map[string]int{}
	for _, member := range members {
		var finding *cerrors.CompilerError
		if !errors.As(member, &finding) {
			t.Fatalf("a finding is not a categorised diagnostic: %v", member)
		}
		positions[finding.Source().File+" at "+finding.Source().Locator]++
	}
	for _, node := range cancelNodeIDs() {
		for _, step := range cancelStepIDs() {
			position := cancelRecipeFile(node) + " at .spec.pipeline." + step
			if got := positions[position]; got != 1 {
				t.Errorf("the halt positions %d finding(s) at %s; want one — the step in the Recipe that declares it",
					got, position)
			}
		}
	}
}

// TestTheDescribedStageRulesAreNotInvokedWithoutPluginResolution proves a render
// given no plugin resolution is asked nothing.
//
// Such a render validates each pipeline by its presence and runs none of it, and
// no plugin in it is resolved, loaded or described — so the presentation answers
// every plugin fact from nothing, which is indistinguishable from a plugin that
// declares nothing. Invoking rules that read those facts there would refuse every
// step of a configuration that renders today.
func TestTheDescribedStageRulesAreNotInvokedWithoutPluginResolution(t *testing.T) {
	t.Parallel()

	reads := 0
	if err := runDescribedStageRules(
		context.Background(),
		constraint.DescribedView(refusingFacts{reads: &reads}),
		cancelAxes{}, false,
	); err != nil {
		t.Errorf("the rules were invoked over a render with no plugin resolution: %v", err)
	}
	if reads != 0 {
		t.Errorf("the rules read %d plugin fact(s) from a render that resolved no plugin", reads)
	}
}

// The fixture for the two conditions a zero-valued plugin fact conflates. One
// component, two steps naming two plugins, so a walk order exists and the read a
// refusal is recorded at is the earlier of two rather than the only one.
type unaskedPluginAxes struct{ cancelAxes }

func (unaskedPluginAxes) Nodes() []constraint.NodeInstance {
	return []constraint.NodeInstance{{ID: "svc", SourceFile: "aggregate.yaml", AuthoredName: "svc"}}
}

func (unaskedPluginAxes) PipelineSteps(_ string) []constraint.AuthoredCoordinate {
	return []constraint.AuthoredCoordinate{
		{Value: "patch", SourceFile: "recipes/svc.yaml"},
		{Value: "stamp", SourceFile: "recipes/svc.yaml"},
	}
}

// unaskedPluginView presents the fixture's one component through the real
// presentation, with the plugin self-report read replaced by a canned one. Every
// other product is the real thing, so the accessor under observation, the rules,
// and the invocation are all production code.
//
// The lookup is present but never consulted: the presentation reads it only to
// tell a render that resolves no plugin at all from one that does, and a canned
// self-report read stands in for the resolution itself.
func unaskedPluginView(describe StepDescriber) *describedView {
	return &describedView{
		ctx: context.Background(),
		recipes: map[string]*types.Recipe{
			"svc": {Spec: types.RecipeSpec{
				Capability: "helm:1.0.0",
				Pipeline: []types.PipelineStep{
					{ID: "patch", Plugin: "pipeline-step/patch-server:1.0.0", Function: "step"},
					{ID: "stamp", Plugin: "pipeline-step/stamper:2.0.0", Function: "step"},
				},
			}},
		},
		describe: describe,
		lookup: func(string) (pluginpath.ResolvedPlugin, error) {
			return pluginpath.ResolvedPlugin{}, nil
		},
	}
}

// TestAPluginTheHostCouldNotAskIsNotAPluginThatDeclaredNothing holds the two
// conditions apart in one place, because holding them apart is the whole
// property and a proof of either alone leaves them free to be conflated again.
//
// A fact accessor returns a value and never an error, so a plugin the host could
// not resolve, load or describe is answered with an empty compatible-provider
// list — the same answer a plugin that declared an empty list gives. One of those
// is a claim an author made and the other is the absence of any claim, and the
// build owes a different halt for each:
//
//   - asked and not answered: the host's own failure, which is what there is to
//     repair;
//   - answered with nothing: the incompatibility, because an empty list matches
//     no provider.
//
// Asserting only that each arm returns AN error would pass on the regression this
// proof exists for, where the second halt was reported for the first condition.
// So both arms assert the identity of what came back, and each asserts the
// other's halt did NOT.
func TestAPluginTheHostCouldNotAskIsNotAPluginThatDeclaredNothing(t *testing.T) {
	t.Parallel()

	// ASKED AND NOT ANSWERED. The read fails for every step, so the recorded
	// refusal is the first step's in walk order.
	unreachable := errors.New("resolve pipeline-step/patch-server:1.0.0: module closed with context deadline exceeded")
	reads := 0
	refused := runDescribedStageRules(
		context.Background(),
		unaskedPluginView(func(context.Context, types.PipelineStep) (wasm.PluginDescriptor, error) {
			reads++
			return wasm.PluginDescriptor{}, unreachable
		}),
		unaskedPluginAxes{}, true,
	)
	if refused == nil {
		t.Fatal("a step whose plugin the host could not ask was admitted")
	}
	if !errors.Is(refused, unreachable) {
		t.Errorf("the halt does not carry the failure the host met: %v", refused)
	}
	if errors.Is(refused, ErrPluginProviderIncompatible()) {
		t.Errorf("a plugin the host could not ask was reported as declaring no compatible provider, "+
			"which is a claim its author never made: %v", refused)
	}
	// The position is the authored step and the plugin it names: the fault is in
	// the plugin the step reaches, not in a key of the document that reaches it.
	var reported *cerrors.CompilerError
	if !errors.As(refused, &reported) {
		t.Fatalf("the halt is not a categorised diagnostic: %v", refused)
	}
	for _, want := range []string{`"patch"`, `"pipeline-step/patch-server:1.0.0"`} {
		if !strings.Contains(reported.Message(), want) {
			t.Errorf("the halt does not name %s: %q", want, reported.Message())
		}
	}
	if strings.Contains(reported.Message(), "stamper") {
		t.Errorf("the halt names a later step's plugin as well as the first: %q", reported.Message())
	}
	// ANTI-VACUITY. A walk that asked nothing would also raise nothing to
	// conflate, so the reads are counted rather than assumed.
	if reads == 0 {
		t.Error("the rules asked no plugin what it declares, so neither arm below is about anything")
	}

	// ANSWERED WITH NOTHING. The read succeeds and the plugin declares an empty
	// compatible-provider list, which matches no provider — so the step is still
	// refused as incompatible, and that behaviour is not what the arm above
	// changed.
	declaredNothing := runDescribedStageRules(
		context.Background(),
		unaskedPluginView(func(context.Context, types.PipelineStep) (wasm.PluginDescriptor, error) {
			return wasm.PluginDescriptor{Capabilities: nil}, nil
		}),
		unaskedPluginAxes{}, true,
	)
	if declaredNothing == nil {
		t.Fatal("a step whose plugin declares no compatible provider was admitted")
	}
	if !errors.Is(declaredNothing, ErrPluginProviderIncompatible()) {
		t.Errorf("a plugin declaring an empty compatible set did not halt as incompatible: %v", declaredNothing)
	}
	if errors.Is(declaredNothing, unreachable) {
		t.Errorf("a plugin that answered was reported as one the host could not ask: %v", declaredNothing)
	}

	// The two halts are different halts, stated as its own assertion so a future
	// change that made one of them stand for both fails here.
	if refused.Error() == declaredNothing.Error() {
		t.Errorf("both conditions produced one halt (%q), so the build no longer tells them apart", refused.Error())
	}
	t.Logf("asked and not answered → %v", refused)
	t.Logf("answered with nothing  → %v", declaredNothing)
}

// laterPresentation is one stage's presentation after the described one, built
// through its production constructor over a chain rooted at a given described
// presentation, together with one of the stage's own rule invocations.
type laterPresentation struct {
	name string

	// over builds the stage's presentation, and every presentation beneath it,
	// over the described one given. Every constructor is the production one, with
	// retentions holding nothing: the plugin facts under observation are answered
	// by the described presentation at the root, and nothing else is read.
	over func(constraint.DescribedView) constraint.DescribedView

	// invoke runs one of the stage's rule invocations over the presentation, with
	// axes enumerating no subject. No rule is therefore asked anything, so what
	// comes back is the invocation's own reading of the record and nothing a rule
	// raised.
	invoke func(constraint.DescribedView) error
}

// enumeratesNoLaterSubject is every subject axis the later stages' invocations
// below take, each answering empty.
type enumeratesNoLaterSubject struct{}

func (enumeratesNoLaterSubject) NodeEmittedPaths(string) []string               { return nil }
func (enumeratesNoLaterSubject) AssemblyPaths() []constraint.AuthoredCoordinate { return nil }
func (enumeratesNoLaterSubject) AssemblyGroupProviders(string) []string         { return nil }
func (enumeratesNoLaterSubject) Boundaries() []constraint.AuthoredCoordinate    { return nil }
func (enumeratesNoLaterSubject) BoundaryAttachments(string) []string            { return nil }

func hydratedOver(described constraint.DescribedView) constraint.HydratedView {
	return newHydratedView(described, newHydratedProjections(nil))
}

func emittedOver(described constraint.DescribedView) constraint.EmittedView {
	return newEmittedView(hydratedOver(described), newEmittedProjections())
}

func dispatchedOver(described constraint.DescribedView) constraint.DispatchedView {
	return newDispatchedView(emittedOver(described), assemblyGroups{result: &RenderResult{}})
}

func renderedOver(described constraint.DescribedView) constraint.RenderedView {
	return newRenderedView(
		dispatchedOver(described), assembledOutput{result: &RenderResult{}},
	)
}

// laterPresentations is every production presentation that embeds the
// described one, in stage order.
func laterPresentations() []laterPresentation {
	return []laterPresentation{
		{
			name: "hydrated",
			over: func(d constraint.DescribedView) constraint.DescribedView { return hydratedOver(d) },
			invoke: func(p constraint.DescribedView) error {
				return runProvidesContractRule(nil, true, p.(constraint.HydratedView), declaredProvidesContract{})
			},
		},
		{
			name: "emitted",
			over: func(d constraint.DescribedView) constraint.DescribedView { return emittedOver(d) },
			invoke: func(p constraint.DescribedView) error {
				return runNodeEmissionCollisionRule(nil, true, p.(constraint.EmittedView),
					enumeratesNoLaterSubject{}, constraint.NodeInstance{ID: "svc"})
			},
		},
		{
			name: "dispatched",
			over: func(d constraint.DescribedView) constraint.DescribedView { return dispatchedOver(d) },
			invoke: func(p constraint.DescribedView) error {
				return runDispatchedStageRules(context.Background(), p.(constraint.DispatchedView),
					enumeratesNoLaterSubject{}, enumeratesNoLaterSubject{})
			},
		},
		{
			name: "rendered",
			over: func(d constraint.DescribedView) constraint.DescribedView { return renderedOver(d) },
			invoke: func(p constraint.DescribedView) error {
				return runRenderedStageRules(context.Background(), true, p.(constraint.RenderedView),
					enumeratesNoLaterSubject{})
			},
		},
	}
}

// TestEveryPresentationEmbeddingDescribedViewReportsSelfReportRefusals holds
// every later stage's presentation to the record of plugin self-reports the host
// could not obtain.
//
// A later presentation answers a plugin fact by delegating to the presentation
// it extends, so a read through it whose self-report fails is recorded on the
// described presentation at the root of the chain. But each one embeds the
// presentation it extends as an interface, and an embedded interface promotes
// only the methods it declares — the record's reporter is declared by none of
// them. A later presentation that does not pass the record on therefore lets a
// refusal recorded through it be read by nobody, and a rule at that stage would
// be judged from the zero value instead.
//
// So, for each later presentation: it reports the record, the one reading of the
// record answers with the host's own failure rather than an incompatibility, and
// one of that stage's invocations returns the failure. Two controls keep the
// reading honest: a read that was answered leaves nothing to report, and so does
// a presentation through which nothing was read.
func TestEveryPresentationEmbeddingDescribedViewReportsSelfReportRefusals(t *testing.T) {
	t.Parallel()

	unreachable := errors.New("resolve pipeline-step/patch-server:1.0.0: module closed with context deadline exceeded")
	refusedRead := func(reads *int) StepDescriber {
		return func(context.Context, types.PipelineStep) (wasm.PluginDescriptor, error) {
			*reads++
			return wasm.PluginDescriptor{}, unreachable
		}
	}
	answeredRead := func(context.Context, types.PipelineStep) (wasm.PluginDescriptor, error) {
		return wasm.PluginDescriptor{Capabilities: []string{"helm"}}, nil
	}

	for _, stage := range laterPresentations() {
		t.Run(stage.name, func(t *testing.T) {
			t.Parallel()

			// ASKED AND NOT ANSWERED, read through this stage's presentation.
			reads := 0
			p := stage.over(unaskedPluginView(refusedRead(&reads)))
			if p == nil {
				t.Fatalf("the %s presentation refused to build over a present chain", stage.name)
			}
			if _, keepsRecord := p.(selfReportRefusalReporter); !keepsRecord {
				t.Fatalf("the %s presentation (%T) does not report the self-report record, so a "+
					"refusal recorded through it is read by nobody", stage.name, p)
			}
			p.StepPluginCompatibleCapabilities("svc", "patch")
			// ANTI-VACUITY: a read that never reached the plugin records nothing.
			if reads == 0 {
				t.Fatalf("reading a plugin fact through the %s presentation asked no plugin anything", stage.name)
			}
			for _, reading := range []struct {
				name string
				got  error
			}{
				{"the record's reading", selfReportRefusalOf(p)},
				{"the stage's invocation", stage.invoke(p)},
			} {
				if !errors.Is(reading.got, unreachable) {
					t.Errorf("%s over the %s presentation does not carry the failure the host met: %v",
						reading.name, stage.name, reading.got)
				}
				if errors.Is(reading.got, ErrPluginProviderIncompatible()) {
					t.Errorf("%s over the %s presentation reports a plugin the host could not ask as "+
						"declaring no compatible provider: %v", reading.name, stage.name, reading.got)
				}
			}

			// CONTROL: the read was answered, so nothing was refused.
			answered := stage.over(unaskedPluginView(answeredRead))
			answered.StepPluginCompatibleCapabilities("svc", "patch")
			if got := selfReportRefusalOf(answered); got != nil {
				t.Errorf("the %s presentation reports a refusal for a read that was answered: %v", stage.name, got)
			}
			if got := stage.invoke(answered); got != nil {
				t.Errorf("the %s stage's invocation halted over a read that was answered: %v", stage.name, got)
			}

			// CONTROL: nothing was read, so nothing was refused, even though every
			// read would have been.
			unread := stage.over(unaskedPluginView(refusedRead(new(int))))
			if got := selfReportRefusalOf(unread); got != nil {
				t.Errorf("the %s presentation reports a refusal nothing was read for: %v", stage.name, got)
			}
			if got := stage.invoke(unread); got != nil {
				t.Errorf("the %s stage's invocation halted with nothing read: %v", stage.name, got)
			}
		})
	}
}

// enumeratesNoComponent is the enumeration of a finalised graph holding nothing:
// every axis is present and answers empty. The described stage's own coordinates
// are derived over it, so a runner handed them is handed a present enumeration
// that names no subject.
type enumeratesNoComponent struct{}

func (enumeratesNoComponent) Nodes() []constraint.NodeInstance { return nil }
func (enumeratesNoComponent) Attachments(string) []string      { return nil }
func (enumeratesNoComponent) Edges() []constraint.EdgeInstance { return nil }

var _ GraphCoordinates = enumeratesNoComponent{}

// presentationWithoutEnumeration is one invocation of rules over a presentation,
// run twice: once handed the presentation and no enumeration, and once handed the
// presentation and a present enumeration naming no subject.
type presentationWithoutEnumeration struct {
	name    string
	absent  func() error
	present func() error
}

// presentationsWithoutEnumerations is every invocation of rules over a
// presentation whose enumeration travels beside it, at every stage: the described
// stage's runners, the inject readings asked of each node inside the walk, and the
// grouping and assembled-output readings.
func presentationsWithoutEnumerations() []presentationWithoutEnumeration {
	ctx := context.Background()
	answered := func(context.Context, types.PipelineStep) (wasm.PluginDescriptor, error) {
		return wasm.PluginDescriptor{Capabilities: []string{"helm"}}, nil
	}
	view := func() constraint.DescribedView { return unaskedPluginView(answered) }
	axes := func() *describedStageCoordinates {
		return newDescribedStageCoordinates(&types.IRGraph{}, enumeratesNoComponent{}, nil, RecipeLookup{}, nil)
	}
	// Each described runner below branches on the coordinates rather than passing
	// them through: a nil pointer reaching an interface parameter would arrive as a
	// present value, so the absent arm passes the untyped nil the parameter means.
	described := func(name string, run func(constraint.DescribedView, *describedStageCoordinates) error) presentationWithoutEnumeration {
		return presentationWithoutEnumeration{
			name:    name,
			absent:  func() error { return run(view(), nil) },
			present: func() error { return run(view(), axes()) },
		}
	}
	// The inject readings asked of each node take the enumeration and the node it
	// describes, so each is asked twice: without the enumeration, and with one that
	// does not describe the node the walk is at.
	hydrated := func(
		name string,
		run func(constraint.Cancellation, constraint.HydratedView, constraint.AttachmentEnumerator, constraint.NodeInstance) error,
	) []presentationWithoutEnumeration {
		node := constraint.NodeInstance{ID: "svc", AuthoredName: "svc", SourceFile: "aggregate.yaml"}
		present := func() error { return run(nil, hydratedOver(view()), enumeratesNoComponent{}, node) }
		return []presentationWithoutEnumeration{
			{name: name, present: present,
				absent: func() error { return run(nil, hydratedOver(view()), nil, node) }},
			{name: name + " over a node the enumeration does not describe", present: present,
				absent: func() error {
					return run(nil, hydratedOver(view()), enumeratesNoComponent{}, constraint.NodeInstance{})
				}},
		}
	}

	rows := []presentationWithoutEnumeration{
		described("runDescribedStageRules", func(v constraint.DescribedView, c *describedStageCoordinates) error {
			if c == nil {
				return runDescribedStageRules(ctx, v, nil, true)
			}
			return runDescribedStageRules(ctx, v, c, true)
		}),
		described("runBoundaryScopeAttachmentRule", func(v constraint.DescribedView, c *describedStageCoordinates) error {
			if c == nil {
				return runBoundaryScopeAttachmentRule(ctx, v, nil)
			}
			return runBoundaryScopeAttachmentRule(ctx, v, c)
		}),
		described("runAuthoredProvidesRule", func(v constraint.DescribedView, c *describedStageCoordinates) error {
			if c == nil {
				return runAuthoredProvidesRule(ctx, v, nil)
			}
			return runAuthoredProvidesRule(ctx, v, c)
		}),
		described("runRenderedNameRule", func(v constraint.DescribedView, c *describedStageCoordinates) error {
			if c == nil {
				return runRenderedNameRule(ctx, v, nil)
			}
			return runRenderedNameRule(ctx, v, c)
		}),
		described("runCallerRenderFactsRule", func(v constraint.DescribedView, c *describedStageCoordinates) error {
			if c == nil {
				return runCallerRenderFactsRule(ctx, v, nil)
			}
			return runCallerRenderFactsRule(ctx, v, c)
		}),
		described("runTargetRenderFactsRule", func(v constraint.DescribedView, c *describedStageCoordinates) error {
			if c == nil {
				return runTargetRenderFactsRule(ctx, v, nil)
			}
			return runTargetRenderFactsRule(ctx, v, c)
		}),
		described("runExportedComponentRenderFactsRule", func(v constraint.DescribedView, c *describedStageCoordinates) error {
			if c == nil {
				return runExportedComponentRenderFactsRule(ctx, v, nil)
			}
			return runExportedComponentRenderFactsRule(ctx, v, c)
		}),
		described("runArtifactsEntryImportRule", func(v constraint.DescribedView, c *describedStageCoordinates) error {
			if c == nil {
				return runArtifactsEntryImportRule(ctx, v, nil)
			}
			return runArtifactsEntryImportRule(ctx, v, c)
		}),
		described("runValuesMappingImportRule", func(v constraint.DescribedView, c *describedStageCoordinates) error {
			if c == nil {
				return runValuesMappingImportRule(ctx, v, nil)
			}
			return runValuesMappingImportRule(ctx, v, c)
		}),
		described("runWorkloadImportRule", func(v constraint.DescribedView, c *describedStageCoordinates) error {
			if c == nil {
				return runWorkloadImportRule(ctx, v, nil)
			}
			return runWorkloadImportRule(ctx, v, c)
		}),
		described("runAuthoredLocalsRule", func(v constraint.DescribedView, c *describedStageCoordinates) error {
			if c == nil {
				return runAuthoredLocalsRule(ctx, v, nil)
			}
			return runAuthoredLocalsRule(ctx, v, c)
		}),
		described("runAuthoredTemplateFieldRule", func(v constraint.DescribedView, c *describedStageCoordinates) error {
			if c == nil {
				return runAuthoredTemplateFieldRule(ctx, v, nil)
			}
			return runAuthoredTemplateFieldRule(ctx, v, c)
		}),
		described("runAuthoredPathTemplateRule", func(v constraint.DescribedView, c *describedStageCoordinates) error {
			if c == nil {
				return runAuthoredPathTemplateRule(ctx, v, nil)
			}
			return runAuthoredPathTemplateRule(ctx, v, c)
		}),
		described("runOmitsProviderRule", func(v constraint.DescribedView, c *describedStageCoordinates) error {
			if c == nil {
				return runOmitsProviderRule(ctx, v, nil)
			}
			return runOmitsProviderRule(ctx, v, c)
		}),
		described("runComponentsProviderRule", func(v constraint.DescribedView, c *describedStageCoordinates) error {
			if c == nil {
				return runComponentsProviderRule(ctx, v, nil)
			}
			return runComponentsProviderRule(ctx, v, c)
		}),
		described("runBoundaryArtifactsProviderRule", func(v constraint.DescribedView, c *describedStageCoordinates) error {
			if c == nil {
				return runBoundaryArtifactsProviderRule(ctx, v, nil)
			}
			return runBoundaryArtifactsProviderRule(ctx, v, c)
		}),
		described("runCrossBoundaryLinkProviderRule", func(v constraint.DescribedView, c *describedStageCoordinates) error {
			if c == nil {
				_, err := runCrossBoundaryLinkProviderRule(ctx, v, nil)
				return err
			}
			_, err := runCrossBoundaryLinkProviderRule(ctx, v, c)
			return err
		}),
		{
			name: "runDispatchedStageRules without its group axes",
			absent: func() error {
				return runDispatchedStageRules(ctx, dispatchedOver(view()), nil, enumeratesNoLaterSubject{})
			},
			present: func() error {
				return runDispatchedStageRules(ctx, dispatchedOver(view()), enumeratesNoLaterSubject{}, enumeratesNoLaterSubject{})
			},
		},
		{
			name: "runDispatchedStageRules without its boundary attachments",
			absent: func() error {
				return runDispatchedStageRules(ctx, dispatchedOver(view()), enumeratesNoLaterSubject{}, nil)
			},
			present: func() error {
				return runDispatchedStageRules(ctx, dispatchedOver(view()), enumeratesNoLaterSubject{}, enumeratesNoLaterSubject{})
			},
		},
		{
			name: "runRenderedStageRules",
			absent: func() error {
				return runRenderedStageRules(ctx, true, renderedOver(view()), nil)
			},
			present: func() error {
				return runRenderedStageRules(ctx, true, renderedOver(view()), enumeratesNoLaterSubject{})
			},
		},
	}
	rows = append(rows, hydrated("runNodeInjectDeliveryRule", runNodeInjectDeliveryRule)...)
	rows = append(rows, hydrated("runInjectMappingMechanismRule", runInjectMappingMechanismRule)...)
	rows = append(rows, hydrated("runNodeInjectMappingDeliveryRule", runNodeInjectMappingDeliveryRule)...)
	rows = append(rows, hydrated("runInjectMappingUndeliveredKeyRule", runInjectMappingUndeliveredKeyRule)...)
	// Asked only of a node with a component switched off, so its state carries one.
	switchedOff := func(connections constraint.EdgeEnumerator) error {
		recipe := minimalRecipe("shop-chart")
		recipe.Spec.Components = recipeComponents("web", types.RecipeComponent{When: "false", Selector: "tier=web"})
		state := NewPhaseBState(recipe, "svc", "main", "recipe.yaml")
		state.hydrated = newHydratedProjections(nil)
		state.hydratedFacts = newHydratedView(view(), state.hydrated)
		return runConnectedComponentRule(nil, state, connections)
	}
	rows = append(rows, presentationWithoutEnumeration{
		name:    "runConnectedComponentRule",
		absent:  func() error { return switchedOff(nil) },
		present: func() error { return switchedOff(enumeratesNoComponent{}) },
	})
	return rows
}

// TestDescribedStageRunnersRefuseAPresentationWithoutItsEnumeration holds every
// invocation of rules over a presentation to the one arrangement that would let
// it answer with silence: the presentation present and the enumeration of the
// subjects its rules are invoked once per absent.
//
// A rule invoked over no subject reports exactly what a rule that ran and
// approved reports, so each invocation must halt there, with the compiler's own
// internal-error halt: a diagnostic carrying no category and naming no registered
// condition, because no rule ran and nothing an author wrote is at fault. The
// control hands the same invocation a present enumeration naming no subject and
// expects nothing back, so the halt is the absent enumeration's and not the
// presentation's.
func TestDescribedStageRunnersRefuseAPresentationWithoutItsEnumeration(t *testing.T) {
	t.Parallel()

	for _, row := range presentationsWithoutEnumerations() {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()

			if err := withoutPanic(t, row.present); err != nil {
				t.Fatalf("%s halted over a present enumeration naming no subject, so a halt below is "+
					"not attributable to the absent one: %v", row.name, err)
			}
			err := withoutPanic(t, row.absent)
			if err == nil {
				t.Fatalf("%s answered a presentation without its enumeration with silence", row.name)
			}
			var diag *cerrors.CompilerError
			if !errors.As(err, &diag) {
				t.Fatalf("%s refused with %T, not a categorised diagnostic: %v", row.name, err, err)
			}
			if diag.Category() != "" {
				t.Errorf("%s refused under %q, want no category: the fault is the compiler's", row.name, diag.Category())
			}
			if code, coded := cerrors.CodeOf(err); coded {
				t.Errorf("%s refused under the registered condition %s, which a rule raises; no rule ran", row.name, code)
			}
		})
	}
}

// TestARenderHandedAPresentationWithoutItsEnumerationIsRefusedBeforeAnythingRuns
// holds the render itself to the same arrangement, where the presentation is the
// caller's: a render handed the presentation of the finalised graph without the
// enumeration of that graph halts before any provider is asked anything. The
// control is the same input with the enumeration, which renders; the
// counter-control hands neither, which also renders, because a render presenting
// nothing is asked none of the rules declared over a presentation.
func TestARenderHandedAPresentationWithoutItsEnumerationIsRefusedBeforeAnythingRuns(t *testing.T) {
	t.Parallel()

	render := func(input RendererInput) (int, error) {
		asked := 0
		factory := collisionFactory(false)
		_, err := RenderAll(context.Background(), input, collisionLookup(collideNothing),
			func(capability string) (Provider, error) {
				asked++
				return factory(capability)
			})
		return asked, err
	}

	if asked, err := render(collisionInput()); err != nil {
		t.Fatalf("the control render did not complete, so the refusal below is not attributable: %+v", err)
	} else if asked == 0 {
		t.Fatal("the control render asked no provider anything, so 'before anything runs' below proves nothing")
	}

	neither := collisionInput()
	neither.GraphView, neither.GraphCoordinates = nil, nil
	if _, err := render(neither); err != nil {
		t.Fatalf("a render handed neither a presentation nor an enumeration was refused: %+v", err)
	}

	withoutEnumeration := collisionInput()
	withoutEnumeration.GraphCoordinates = nil
	asked, err := render(withoutEnumeration)
	if err == nil {
		t.Fatal("a render handed a presentation without its enumeration completed")
	}
	if asked != 0 {
		t.Errorf("the render asked a provider %d time(s) before refusing its input", asked)
	}
	var diag *cerrors.CompilerError
	if !errors.As(err, &diag) {
		t.Fatalf("the render refused with %T, not a categorised diagnostic: %v", err, err)
	}
	if diag.Category() != "" {
		t.Errorf("the render refused under %q, want no category: the fault is the compiler's", diag.Category())
	}
	if code, coded := cerrors.CodeOf(err); coded {
		t.Errorf("the render refused under the registered condition %s, which a rule raises; no rule ran", code)
	}
}

// withoutPanic runs one invocation and fails the test, rather than the binary,
// when it panics.
func withoutPanic(t *testing.T, run func() error) (err error) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("the invocation panicked: %v", r)
		}
	}()
	return run()
}
