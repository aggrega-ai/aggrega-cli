// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/irtest"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderctx"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// partsState is the state of a node named suite after its own render ran in two calls.
// Its Recipe declares worker and api, both naming the socket stores, api also listing
// worker beside it; idle, which has nothing to read; console, which this build
// switches off; and bare, which writes no uses. The render reports the api's pods
// before the worker's. A shipper attachment rendered in the node's turn.
func partsState() *PhaseBState {
	recipe := &types.Recipe{Metadata: types.RecipeMetadata{Name: "suite-recipe", Version: "1.0.0"}}
	recipe.Spec.Capability = "helm"
	recipe.Spec.Components = recipeComponents(
		"worker", types.RecipeComponent{Selector: "part=worker", Uses: []string{"stores", "feeds"}},
		"api", types.RecipeComponent{Selector: "part=api", Uses: []string{"stores", "worker"}},
		"idle", types.RecipeComponent{Selector: "part=idle", Uses: []string{"queues", "idle"}},
		"console", types.RecipeComponent{When: "false", Selector: "part=console", Uses: []string{"portals"}},
		"bare", types.RecipeComponent{Selector: "part=bare"},
	)
	state := NewPhaseBState(recipe, "suite", "shop", "")
	state.setComponents([]ResolvedComponent{{Name: "worker"}, {Name: "api"}, {Name: "idle"}, {Name: "bare"}})
	about := func(component, value string) RenderFact {
		return RenderFact{Name: "pods", Component: component, Value: json.RawMessage(value)}
	}
	state.recordRenderFacts([]RenderFact{
		about("", `["api","worker","bare"]`),
		about("worker", `[]`), about("api", `["api"]`), about("idle", `[]`), about("bare", `["bare"]`),
	})
	state.recordRenderFacts([]RenderFact{about("worker", `["worker"]`), about("api", `[]`)})
	state.recordAttachmentRenderFacts("shipper", factsOf("pods", `["shipper"]`))
	return state
}

const partsWhole = `{"pods":["api","worker","bare","shipper"]}`

// undividedState is the same node rendered through a Recipe declaring no components.
func undividedState() *PhaseBState {
	state := partsState()
	state.Recipe.Spec.Components = types.OrderedMap[types.RecipeComponent]{}
	state.ComponentRenderFacts = types.OrderedMap[[]RenderFact]{}
	return state
}

// TestComponentFacts_ACallersConnectionCarriesWhatDrewIt covers a caller's facts on
// each connection it makes: those of the components whose uses names the socket,
// joined in the Recipe's order, and everything of its own render where no component is
// said to draw the connection. Its attachments' facts are on every one.
func TestComponentFacts_ACallersConnectionCarriesWhatDrewIt(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		edge      types.IREdge
		undivided bool
		want      string
	}{
		{name: "a socket two components name", edge: types.IREdge{Socket: "stores"}, want: `{"pods":["worker","api","shipper"]}`},
		{name: "a socket one component names", edge: types.IREdge{Socket: "feeds"}, want: `{"pods":["worker","shipper"]}`},
		{name: "a socket named by one with nothing to read", edge: types.IREdge{Socket: "queues"}, want: `{"pods":["shipper"]}`},
		{name: "a socket bearing the name of the one component that lists it", edge: types.IREdge{Socket: "idle"}, want: `{"pods":["shipper"]}`},
		{name: "a socket named by one switched off", edge: types.IREdge{Socket: "portals"}, want: `{"pods":["shipper"]}`},
		{name: "a socket no component names", edge: types.IREdge{Socket: "extras"}, want: partsWhole},
		{name: "a socket bearing the name of a component beside the one that lists it", edge: types.IREdge{Socket: "worker"}, want: partsWhole},
		{name: "one an attachment drew", edge: types.IREdge{Socket: "stores", OriginFeature: "feature.parts/shipper", OriginFeatureInstance: "shipper"}, want: partsWhole},
		{name: "one an attachment of no written type drew", edge: types.IREdge{Socket: "stores", OriginFeatureInstance: "shipper"}, want: partsWhole},
		{name: "a caller whose Recipe declares none", edge: types.IREdge{Socket: "stores"}, undivided: true, want: partsWhole},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			state := partsState()
			if tc.undivided {
				state = undividedState()
			}
			tc.edge.Source, tc.edge.Target, tc.edge.Alias = "suite", "store", "main"
			tc.edge.SocketDeclaration = types.SocketDeclarationDeclared
			graph := inboundGraph([]string{"suite", "quiet", "store"}, irtest.RequireConformingEdges(t,
				types.IREdge{Source: "quiet", Target: "store", Socket: "stores", SocketDeclaration: types.SocketDeclarationDeclared},
				tc.edge)...)
			inbound := AssembleInboundEdges("store", graph, nil, nil)
			callers := gatherCallerRenderFacts("store", graph, map[string]renderFactsRecord{"suite": state.renderFactsAsItStands()})
			got, err := usedByWithCallerFacts(inbound, callers)
			if err != nil {
				t.Fatalf("usedByWithCallerFacts: %v", err)
			}
			if len(got) != 2 {
				t.Fatalf("store has %d callers, want 2", len(got))
			}
			if js := contextFactsJSON(t, got[0].RenderFacts); js != `{}` {
				t.Errorf("a caller that reported nothing carries %s", js)
			}
			if js := contextFactsJSON(t, got[1].RenderFacts); js != tc.want {
				t.Errorf("the connection carries %s, want %s", js, tc.want)
			}
		})
	}
}

// TestComponentFacts_ASwitchedOffCallerCarriesNoKeys covers a connection drawn only by
// components this build switches off, of a caller with no attachments: a set of facts
// with no key in it, where one drawn by a component with nothing to read keeps its
// empty list.
func TestComponentFacts_ASwitchedOffCallerCarriesNoKeys(t *testing.T) {
	t.Parallel()
	state := partsState()
	state.AttachmentRenderFacts = types.OrderedMap[[]RenderFact]{}
	graph := inboundGraph([]string{"suite", "store"}, irtest.RequireConformingEdges(t,
		types.IREdge{Source: "suite", Target: "store", Socket: "portals", Alias: "portal", SocketDeclaration: types.SocketDeclarationDeclared},
		types.IREdge{Source: "suite", Target: "store", Socket: "queues", Alias: "queue", SocketDeclaration: types.SocketDeclarationDeclared})...)
	got, err := usedByWithCallerFacts(AssembleInboundEdges("store", graph, nil, nil),
		gatherCallerRenderFacts("store", graph, map[string]renderFactsRecord{"suite": state.renderFactsAsItStands()}))
	if err != nil || len(got) != 2 {
		t.Fatalf("got %d callers, %v; want 2", len(got), err)
	}
	for i, want := range []string{`{}`, `{"pods":[]}`} {
		if js := contextFactsJSON(t, got[i].RenderFacts); js != want {
			t.Errorf("the connection through %s carries %s, want %s", got[i].Socket, js, want)
		}
	}
}

// TestComponentFacts_AConnectionCarriesTheOneItReaches covers a target's facts on each
// connection made to it: one component's alone, with no attachment's beside them, for
// a connection naming it, and the whole target's for any other. The connections are
// one consumer's, so each is told apart from the others of the same target.
func TestComponentFacts_AConnectionCarriesTheOneItReaches(t *testing.T) {
	t.Parallel()
	var uses types.OrderedMap[types.EnrichedEdge]
	rows := []struct{ alias, exported, want string }{
		{"api", "api", `{"pods":["api"]}`},
		{"worker", "worker", `{"pods":["worker"]}`},
		{"with nothing to read", "idle", `{"pods":[]}`},
		{"switched off", "console", `{}`},
		{"whole", "", partsWhole},
	}
	for _, row := range rows {
		uses.Set(row.alias, types.EnrichedEdge{Target: "suite", Socket: "apis", ExportedComponent: row.exported})
	}
	recorded := map[string]renderFactsRecord{"suite": partsState().renderFactsAsItStands()}
	got, err := usesWithTargetFacts(uses, gatherTargetRenderFacts(uses, recorded))
	if err != nil {
		t.Fatalf("usesWithTargetFacts: %v", err)
	}
	for _, row := range rows {
		edge, _ := got.Get(row.alias)
		if js := contextFactsJSON(t, edge.RenderFacts); js != row.want {
			t.Errorf("the connection %q carries %s, want %s", row.alias, js, row.want)
		}
	}
}

// TestComponentFacts_AnUndividedTargetIsNeverReadAsSwitchedOff covers a connection to
// an exported component of a target whose Recipe declares none: the facts are refused
// rather than handed over empty, which a template takes for a component this build
// does not render. The control is the connection to the whole of the same target.
func TestComponentFacts_AnUndividedTargetIsNeverReadAsSwitchedOff(t *testing.T) {
	t.Parallel()
	recorded := map[string]renderFactsRecord{"suite": undividedState().renderFactsAsItStands()}
	for _, exported := range []string{"", "api"} {
		var uses types.OrderedMap[types.EnrichedEdge]
		uses.Set("main", types.EnrichedEdge{Target: "suite", Socket: "apis", ExportedComponent: exported})
		got, err := usesWithTargetFacts(uses, gatherTargetRenderFacts(uses, recorded))
		if exported == "" {
			edge, _ := got.Get("main")
			if js := contextFactsJSON(t, edge.RenderFacts); err != nil || js != partsWhole {
				t.Errorf("the control carries %s, %v; want %s", js, err, partsWhole)
			}
			continue
		}
		if err == nil {
			t.Fatal("the connection to an exported component nothing describes was handed facts")
		}
		for _, want := range []string{`connection "main" to "suite"`, `exported component "api"`, "connect to the whole of it"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("the refusal does not carry %q: %v", want, err)
			}
		}
	}
}

// TestComponentFacts_TheRecordIsTheTurnsOwn holds what a node's turn leaves for the
// attachments rendered after every node: a copy, which nothing reported on the node's
// state afterwards reaches, whether by adding to a component's facts or by writing
// over the ones it already holds.
func TestComponentFacts_TheRecordIsTheTurnsOwn(t *testing.T) {
	t.Parallel()
	state := partsState()
	// Room to grow in place, so an append reaches a record sharing the storage.
	for name, facts := range state.ComponentRenderFacts.All() {
		state.ComponentRenderFacts.Set(name, slices.Grow(facts, 4))
	}
	record, want := state.renderFactsAsItStands(), partsState().renderFactsAsItStands()
	if !reflect.DeepEqual(record.components, want.components) || len(record.components) != 5 {
		t.Fatalf("the record holds %+v, want %+v", record.components, want.components)
	}

	state.recordRenderFacts([]RenderFact{
		{Name: "pods", Component: "api", Value: json.RawMessage(`["late"]`)},
		{Name: "pods", Component: "console", Value: json.RawMessage(`["late"]`)},
	})
	for _, facts := range state.ComponentRenderFacts.All() {
		for i := range facts {
			facts[i].Value = json.RawMessage(`["late"]`)
		}
	}
	state.recordAttachmentRenderFacts("shipper", factsOf("pods", `["late"]`))
	if !reflect.DeepEqual(record, want) {
		t.Errorf("the record came to hold %+v, want what the turn left %+v", record, want)
	}
}

// attachedTo renders attachments on the node suite in its own turn, and returns what
// they rendered and those held for the pass after every node.
func attachedTo(
	t *testing.T, hostCtx *types.TemplateContext, state *PhaseBState, input RendererInput, emitter Provider, attached ...FeatureRecipeRef,
) (attachmentOutput, *heldAttachments) {
	t.Helper()
	out, later, err := phaseB6(context.Background(), hostCtx, state, attached,
		func(string) (Provider, error) { return emitter, nil },
		NodeProvides{}, RecipeLookup{}, NodeRenderContext{NodeID: "suite", BoundaryPath: "shop"},
		nil, inboundGraph([]string{"suite"}), nil, nil, input, nil, true, "compose", false, renderctx.RenderContext{})
	if err != nil {
		t.Fatalf("phaseB6: %v", err)
	}
	return out, later
}

// componentsRead renders one attachment on a node and returns what it printed of its
// host's components, and the context its pipeline steps would read. A held attachment
// renders through the later pass's own entry; its provider reports facts of its own.
func componentsRead(t *testing.T, state *PhaseBState, held bool, exports ...string) (string, *types.TemplateContext) {
	t.Helper()
	hostCtx := &types.TemplateContext{Context: types.ContextBlock{InstanceID: "suite"}}
	input := RendererInput{CatalogLookup: resolver.CatalogLookup{Component: func(string) (types.Component, bool) {
		var component types.Component
		for _, name := range exports {
			component.Spec.ExportedComponents.Set(name, types.ExportedComponent{})
		}
		return component, true
	}}}
	fr := &types.FeatureRecipe{Metadata: types.FeatureRecipeMetadata{Name: "reader", Version: "1.0.0"}}
	fr.Spec.Capability, fr.Spec.Implements, fr.Spec.ReadsCallerRenderFacts = "helm", "core/reader", held
	fr.Spec.Artifacts.Set("read.yaml", types.ArtifactEntry{
		Inline: "read: {{ if .context.components }}{{ toJson .context.components }}{{ else }}absent{{ end }}\n",
	})
	fr.Spec.Pipeline = []types.PipelineStep{{ID: "stamp", Plugin: "mutator/stamp", Function: "mutate", With: "a: b"}}
	emitter := &factReportingEmitter{facts: factsOf("pods", `["reader"]`)}

	out, later := attachedTo(t, hostCtx, state, input, emitter, FeatureRecipeRef{InstanceName: "reader", FeatureRecipe: fr})
	if (later != nil) != held {
		t.Fatalf("the attachment was held for the pass after the walk: %v, want %v", later != nil, held)
	}
	if held {
		before := state.renderFactsAsItStands()
		rendered, err := later.render(context.Background(), nil, types.OrderedMap[renderFactsRecord]{})
		if err != nil {
			t.Fatalf("the later pass: %v", err)
		}
		out = rendered
		if _, reported := state.AttachmentRenderFacts.Get("reader"); !reported {
			t.Fatal("the held attachment reported nothing, so nothing could have leaked")
		}
		if after := state.renderFactsAsItStands(); !reflect.DeepEqual(after.components, before.components) {
			t.Errorf("the held attachment's render changed its host's component facts: %+v, want %+v", after.components, before.components)
		}
	}
	if hostCtx.Context.Components.Len() != 0 {
		t.Errorf("the components were written onto the host's own context: %v", hostCtx.Context.Components.Keys())
	}
	if len(out.deferred) != 1 || out.deferred[0].WithCtx == nil {
		t.Fatalf("want the pipeline deferred once with its context, got %d record(s)", len(out.deferred))
	}
	for name, content := range out.files {
		if strings.HasSuffix(name, "read.yaml") {
			for line := range strings.Lines(string(content)) {
				if read, printed := strings.CutPrefix(line, "read: "); printed {
					return strings.TrimSpace(read), out.deferred[0].WithCtx
				}
			}
		}
	}
	t.Fatalf("the attachment printed nothing: %v", out.files)
	return "", nil
}

// TestComponentFacts_AnAttachmentReadsItsHostsComponents covers .context.components on
// an attachment's templates, whichever pass it renders in: every component the Recipe
// declares, in its order, the one switched off with no fact at all and the one with
// nothing to read with the empty list its provider returned; uses a list even where
// the Recipe writes none; exported read from the Component. A Recipe declaring none
// leaves the key out.
func TestComponentFacts_AnAttachmentReadsItsHostsComponents(t *testing.T) {
	t.Parallel()
	const want = `{` +
		`"worker":{"exported":false,"uses":["stores","feeds"],"render_facts":{"pods":["worker"]}},` +
		`"api":{"exported":true,"uses":["stores","worker"],"render_facts":{"pods":["api"]}},` +
		`"idle":{"exported":false,"uses":["queues","idle"],"render_facts":{"pods":[]}},` +
		`"console":{"exported":true,"uses":["portals"],"render_facts":{}},` +
		`"bare":{"exported":false,"uses":[],"render_facts":{"pods":["bare"]}}}`
	for _, held := range []bool{false, true} {
		read, steps := componentsRead(t, partsState(), held, "api", "console")
		var printed, expected any
		if err := json.Unmarshal([]byte(read), &printed); err != nil {
			t.Fatalf("held %v: read %q: %v", held, read, err)
		}
		if err := json.Unmarshal([]byte(want), &expected); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(printed, expected) {
			t.Errorf("held %v: an artifact read %s, want %s", held, read, want)
		}
		carried, err := json.Marshal(steps.Context.Components)
		if err != nil || string(carried) != want {
			t.Errorf("held %v: a step's context carries %s, %v; want %s", held, carried, err, want)
		}

		read, steps = componentsRead(t, undividedState(), held, "api", "console")
		written, err := json.Marshal(steps.Context)
		if err != nil {
			t.Fatal(err)
		}
		if read != "absent" || strings.Contains(string(written), `"components"`) {
			t.Errorf("held %v: a Recipe declaring no components was read as %s, from %s", held, read, written)
		}
	}
}

// TestComponentFacts_ATemplateWritesOnItsOwnCopy covers the functions that write over
// the map they are given — set, unset, mergeOverwrite — called on everything an
// attachment is handed about its host's components and connections. The template that
// calls them reads what it wrote; the attachment's next entry, and the next attachment,
// read what stood before.
func TestComponentFacts_ATemplateWritesOnItsOwnCopy(t *testing.T) {
	t.Parallel()
	const (
		reads  = `{{ with .context }}{{ toJson (list .components .render_facts .uses .used_by) }}{{ end }}`
		writes = `{{ $_ := unset .context.components "worker" }}{{ $_ := set .context.components.api "exported" "written" }}` +
			`{{ $_ := mergeOverwrite .context.components.bare.render_facts (dict "pods" (list "written")) }}` +
			`{{ $_ := unset .context.render_facts "pods" }}` +
			`{{ range $edge := .context.uses }}{{ $_ := set $edge "render_facts" "written" }}{{ end }}` +
			`{{ range $edge := .context.used_by }}{{ $_ := set $edge "render_facts" "written" }}{{ end }}`
	)
	attached := func(instance string) FeatureRecipeRef {
		fr := &types.FeatureRecipe{Metadata: types.FeatureRecipeMetadata{Name: instance, Version: "1.0.0"}}
		fr.Spec.Capability, fr.Spec.Implements = "helm", "core/"+instance
		fr.Spec.ReadsCallerRenderFacts, fr.Spec.ReadsTargetRenderFacts = true, true
		fr.Spec.Artifacts.Set("before.yaml", types.ArtifactEntry{Inline: "read: " + reads + "\n"})
		fr.Spec.Artifacts.Set("writing.yaml", types.ArtifactEntry{Inline: writes + "read: " + reads + "\n"})
		fr.Spec.Artifacts.Set("after.yaml", types.ArtifactEntry{Inline: "read: " + reads + "\n"})
		return FeatureRecipeRef{InstanceName: instance, FeatureRecipe: fr}
	}

	state := partsState()
	state.InboundEdges = []types.InboundEdge{{ComponentID: "client", Socket: "apis"}}
	hostCtx := &types.TemplateContext{Context: types.ContextBlock{InstanceID: "suite"}}
	hostCtx.Context.Uses.Set("api", types.EnrichedEdge{Target: "peer", Socket: "apis", ExportedComponent: "api"})
	recorded := map[string]renderFactsRecord{"peer": partsState().renderFactsAsItStands()}

	_, later := attachedTo(t, hostCtx, state, RendererInput{}, &factReportingEmitter{}, attached("first"), attached("second"))
	if later == nil {
		t.Fatal("the attachments were not held for the pass that hands them the connections' facts")
	}
	out, err := later.render(context.Background(),
		[]callerRenderFacts{{ComponentID: "client", Own: factsOf("pods", `["client"]`)}},
		gatherTargetRenderFacts(hostCtx.Context.Uses, recorded))
	if err != nil {
		t.Fatalf("the later pass: %v", err)
	}

	read := func(instance, entry string) string {
		for name, content := range out.files {
			if strings.Contains(name, instance) && strings.HasSuffix(name, entry) {
				return string(content)
			}
		}
		t.Fatalf("%s rendered no %s: %v", instance, entry, out.files)
		return ""
	}
	before := read("first", "before.yaml")
	for _, want := range []string{`"worker":{`, `{"pods":["api","worker","bare"]}`, `{"pods":["api"]}`, `{"pods":["client"]}`} {
		if !strings.Contains(before, want) {
			t.Fatalf("the attachment was not handed %s, so writing over it proves nothing: %s", want, before)
		}
	}
	for _, instance := range []string{"first", "second"} {
		writing := read(instance, "writing.yaml")
		if got := strings.Count(writing, "written"); got != 4 || strings.Contains(writing, `"worker":{`) {
			t.Errorf("%s: the template that writes read %d of its 4 writes: %s", instance, got, writing)
		}
		for _, entry := range []string{"before.yaml", "after.yaml"} {
			if got := read(instance, entry); got != before {
				t.Errorf("%s: %s reads\n%s\nwant what stood before anything was written\n%s", instance, entry, got, before)
			}
		}
	}
}
