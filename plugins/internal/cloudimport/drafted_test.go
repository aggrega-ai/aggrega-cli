// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package cloudimport

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/plugins/internal/schemadraft"
	"github.com/aggrega-ai/aggrega-pdk/go/pkg/aggrega"
	"github.com/aggrega-ai/aggrega-pdk/go/pkg/importer"
)

// handedInputs names each input of m by its parameter and where it is read.
func handedInputs(m schemadraft.WrappedModule) []string {
	var out []string
	for _, in := range m.Inputs {
		where := "override"
		if in.Source.Pillar == schemadraft.PillarInject {
			where = "inject " + in.Source.Key
		}
		out = append(out, in.Parameter()+" "+where)
	}
	return out
}

// TestModuleNoRowMapsIsDraftedWrapped drafts a module no row maps as a
// Component and a Recipe sourcing the module whole, located by the format and
// written by its module writer: each parameter the node sets is read from
// infra.overrides, the one a neighbour's value is delivered into off the
// inject pipe, the parameter the Recipe binds itself is not carried, and the
// output a neighbour reads is published.
func TestModuleNoRowMapsIsDraftedWrapped(t *testing.T) {
	var handed []schemadraft.WrappedModule
	in := toyInput(t, "toy", "", []string{"module.json"})
	out := Import(in, toyFormat(&handed), toyParse)
	noHalt(t, out.Diagnostics)

	if len(handed) != 1 {
		t.Fatalf("the module writer is handed %d modules, want the one module once", len(handed))
	}
	m := handed[0]
	if m.Type == nil || m.Type.Name != toySearch || m.SourceKind != "toy-module" || m.URL != toyModuleURL ||
		m.Version != "1.2.0" || !reflect.DeepEqual(m.Fixed, []importer.Entry{{Key: "telemetry", Value: "false"}}) {
		t.Errorf("the module writer is handed %+v, want %s from %s at 1.2.0 binding telemetry", m, toySearch,
			toyModuleURL)
	}
	if got, want := handedInputs(m), []string{"name override", "sku override", "replicas override",
		"hostName inject host_name"}; !slices.Equal(got, want) {
		t.Errorf("the module's inputs are %q, want %q", got, want)
	}
	if len(m.Outputs) != 1 || m.Outputs[0].Key != "endpoint" || !slices.Equal(m.Outputs[0].Attribute, []string{"endpoint"}) {
		t.Errorf("the module's outputs are %+v, want endpoint, which the worker reads", m.Outputs)
	}

	name := schemadraft.NameFor(in, toyFormat(nil).Draft, toySearch)
	recipe := fileOf(t, out, "catalog/recipe/toy/toy-search-services/0.1.0/recipe.yaml")
	for _, want := range []string{"  implements: " + name + ":0.1.0\n  source:\n    kind: toy-module\n    url: " +
		toyModuleURL + "\n    version: \"1.2.0\"\n", "telemetry: false"} {
		if !strings.Contains(recipe, want) {
			t.Errorf("the Recipe lacks %q:\n%s", want, recipe)
		}
	}
	fileOf(t, out, "catalog/component/"+name+"/0.1.0/component.yaml")

	aggregate := fileOf(t, out, "aggregate.yaml")
	wantBlock(t, aggregate, "search", `    search:
      type: `+name+`
      uses:
        db:
          db:
            target: db
            inject:
              property:
                - in: "host_name"
                  from: host
`)
	if block := instanceBlock(t, aggregate, "worker"); !strings.Contains(block, "- in: \"search_endpoint\"\n                  from: endpoint\n") {
		t.Errorf("the worker is not delivered the module's output:\n%s", block)
	}
	wantBlock(t, fileOf(t, out, "release.yaml"), "search", `    search:
      infra:
        overrides:
          name: "search-main"
          sku: "basic"
          replicas: 2
`)
	if manifest := fileOf(t, out, "manifest.yaml"); !strings.Contains(manifest, "search: toy/toy-search-services") {
		t.Errorf("the Manifest does not map the module's instance to its drafted Recipe:\n%s", manifest)
	}

	bound := onlyCode(t, out.Diagnostics, CodeValueNotCarried, 1)
	mentions(t, "the warning", bound[0].Message, "telemetry", toyModuleURL)
	i := slices.Index(decisionIDs(out), "search")
	if i < 0 {
		t.Fatalf("no decision names search: %q", decisionIDs(out))
	}
	d := out.Decisions[i]
	if d.Chosen == nil || d.Chosen.Target != name || d.Chosen.Mode != "draft" {
		t.Errorf("the decision on search chooses %+v, want the drafted %s", d.Chosen, name)
	}
	mentions(t, "the rationale", d.Rationale, "drafted:", toyModuleURL)
}

// TestModulesOfOneComponentDraftOnce drafts the modules of one type no row
// maps as one Component and one Recipe, sourcing the module the first by ID
// calls and reading every parameter any of them sets, matched regardless of
// case; each decision names the version the other calls.
func TestModulesOfOneComponentDraftOnce(t *testing.T) {
	var handed []schemadraft.WrappedModule
	out := Import(toyInput(t, "toy", "", []string{"modules.json"}), toyFormat(&handed), toyParse)
	noHalt(t, out.Diagnostics)
	if len(handed) != 1 || handed[0].Version != "1.2.0" {
		t.Fatalf("the module writer is handed %+v, want searchA's module once", handed)
	}
	if got, want := handedInputs(handed[0]), []string{"name override", "sku override", "replicas override"}; !slices.Equal(got, want) {
		t.Errorf("the module's inputs are %q, want %q", got, want)
	}
	var recipes int
	for _, p := range filePaths(out) {
		if strings.HasPrefix(p, "catalog/recipe/") {
			recipes++
		}
	}
	if recipes != 1 {
		t.Errorf("the import writes %q, want one Recipe", filePaths(out))
	}
	wantBlock(t, fileOf(t, out, "release.yaml"), "searchb", `    searchb:
      infra:
        overrides:
          name: "search-b"
          sku: "standard"
          replicas: 3
`)
	for _, d := range out.Decisions {
		mentions(t, "the rationale of "+d.SourceNode.ID, d.Rationale, "searchA", "searchB", "toy/search", "1.2.0",
			"1.3.0")
	}
}

// TestModuleWithNoLocatorHalts halts source-refused on a module no row maps
// where the format has a module writer and nothing locating its module, and
// classes nothing.
func TestModuleWithNoLocatorHalts(t *testing.T) {
	f := toyFormat(nil)
	f.Module = nil
	g := &Graph{Nodes: []*Node{{ID: "search", Type: toySearch, Form: FormModule, Module: &ModuleRef{Path: "toy/search"}}}}
	out, diags := Classify(toyInput(t, "toy", "", nil), f, g)
	if out != nil || len(diags) != 1 || diags[0].Code != string(CodeSourceRefused) {
		t.Fatalf("Classify = %v, %+v; want one source-refused halt and nothing classified", classes(out), diags)
	}
	mentions(t, "the halt", diags[0].Message, "search", toySearch, "importer's authors")
}

// TestModuleSharingAResourcesComponentIsHeldBack holds back a module no row
// maps whose drafted Component would take the name a resource of the same
// import drafts: one Component takes one drafted Recipe, which cannot both
// declare the resource and source the module whole. The resource is drafted,
// the module is neither drafted nor referenced, and the instance reading the
// module names it in a comment.
func TestModuleSharingAResourcesComponentIsHeldBack(t *testing.T) {
	var handed []schemadraft.WrappedModule
	out := Import(toyInput(t, "toy", "", []string{"collision.json"}), toyFormat(&handed), toyParse)
	noHalt(t, out.Diagnostics)
	name := schemadraft.NameFor(toyInput(t, "toy", "", nil), toyFormat(nil).Draft, toySearch)
	if len(handed) != 0 {
		t.Errorf("the module writer is handed %+v, want nothing for the held-back module", handed)
	}
	want := []string{"aggregate.yaml", "release.yaml", "manifest.yaml",
		"catalog/component/" + name + "/0.1.0/component.yaml", "catalog/recipe/toy/toy-search-services/0.1.0/recipe.yaml"}
	var got []string
	for _, p := range filePaths(out) {
		if !strings.Contains(p, "toy-compute-workers") {
			got = append(got, p)
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("the import writes %q, want the resource's Component and Recipe once: %q", filePaths(out), want)
	}
	if recipe := fileOf(t, out, "catalog/recipe/toy/toy-search-services/0.1.0/recipe.yaml"); strings.Contains(recipe,
		"source:") {
		t.Errorf("the drafted Recipe sources the module:\n%s", recipe)
	}
	i := slices.Index(decisionIDs(out), "searchModule")
	if i < 0 {
		t.Fatalf("no decision names searchModule: %q", decisionIDs(out))
	}
	mentions(t, "the decision on searchModule", out.Decisions[i].Rationale, "held back", name, "search",
		"one drafted Recipe")
	mentions(t, "the swap hint", out.Decisions[i].SwapHint, "another name", toyModuleURL)
	if strings.Contains(out.Decisions[i].SwapHint, "mapping_overrides") {
		t.Errorf("the swap hint offers mapping_overrides, which a re-import cannot apply to this import's draft: %s",
			out.Decisions[i].SwapHint)
	}

	exists := onlyCode(t, out.Diagnostics, CodeComponentExists, 1)
	if exists[0].Severity != aggrega.SeverityWarn {
		t.Errorf("component-exists is a %s, want a warning", exists[0].Severity)
	}
	mentions(t, "the warning", exists[0].Message, "searchModule", name, "search", "one drafted Recipe", "another name")
	if strings.Contains(exists[0].Message, "mapping_overrides") || strings.Contains(exists[0].Message, "catalog holds") {
		t.Errorf("the warning offers a remedy that does not fit: %s", exists[0].Message)
	}

	aggregate := fileOf(t, out, "aggregate.yaml")
	if strings.Contains(aggregate, "\n    searchmodule:\n") {
		t.Errorf("the Aggregate writes an instance of the held-back module:\n%s", aggregate)
	}
	block := instanceBlock(t, aggregate, "worker")
	if want := "    # Not connected to searchModule, held back: the Component " + name + " its draft takes is the " +
		"one this import drafts from a resource.\n"; !strings.HasPrefix(block, want) {
		t.Errorf("the worker's instance does not open naming the held-back module %q:\n%s", want, block)
	}
	warnsAbout(t, out.Diagnostics, CodeReferenceNotWired, "worker", "searchModule", "held back")
}

// TestModuleParameterFedBySecretIsLeftOut leaves out of a wrapped module's
// Recipe each parameter a secret feeds — one the format's secret rule names,
// one a secure parameter feeds, one a credential feeds — and warns of each,
// naming the parameter and the module: no value of it is written anywhere.
func TestModuleParameterFedBySecretIsLeftOut(t *testing.T) {
	var handed []schemadraft.WrappedModule
	f := toyFormat(&handed)
	f.Draft.Rules.Secret = func(_ *schemadraft.Type, p *schemadraft.Property) bool {
		return strings.Contains(strings.ToLower(p.Name), "password")
	}
	out := Import(toyInput(t, "toy", "", []string{"secret.json"}), f, toyParse)
	noHalt(t, out.Diagnostics)
	if len(handed) != 1 {
		t.Fatalf("the module writer is handed %d modules, want one", len(handed))
	}
	if got, want := handedInputs(handed[0]), []string{"name override"}; !slices.Equal(got, want) {
		t.Errorf("the module's inputs are %q, want %q", got, want)
	}
	for _, path := range filePaths(out) {
		text := fileOf(t, out, path)
		for _, leaked := range []string{"hunter2-module", "adminPassword", "apiKey", "storageKey"} {
			if strings.Contains(text, leaked) {
				t.Errorf("%s writes %s:\n%s", path, leaked, text)
			}
		}
	}
	notCarried := onlyCode(t, out.Diagnostics, CodeValueNotCarried, 3)
	for i, param := range []string{"adminPassword", "apiKey", "storageKey"} {
		mentions(t, "the warning", notCarried[i].Message, "search", param, toyModuleURL, "secret", "bind "+param)
		if notCarried[i].SourceRef == "" || strings.Contains(notCarried[i].Message, "hunter2") {
			t.Errorf("the warning %+v points at no node or quotes the value", notCarried[i])
		}
	}
	flow := onlyCode(t, out.Diagnostics, CodeCredentialFlow, 1)
	mentions(t, "the credential warning", flow[0].Message, "search", "storageKey", "bind")
	if strings.Contains(flow[0].Message, "reads the property as a secret") {
		t.Errorf("the credential warning says the module's Recipe reads the parameter: %s", flow[0].Message)
	}
}

// TestModuleReadingInsideAParameterIsNotWired delivers a neighbour's value
// into a module's parameter only where the parameter is the value whole: a
// value read inside a parameter is a reference no inject carries, and the
// module writer binds no parameter for it.
func TestModuleReadingInsideAParameterIsNotWired(t *testing.T) {
	var handed []schemadraft.WrappedModule
	out := Import(toyInput(t, "toy", "", []string{"nested.json"}), toyFormat(&handed), toyParse)
	noHalt(t, out.Diagnostics)
	if len(handed) != 1 {
		t.Fatalf("the module writer is handed %d modules, want one", len(handed))
	}
	if got, want := handedInputs(handed[0]), []string{"identity override", "hostName inject host_name"}; !slices.Equal(got, want) {
		t.Errorf("the module's inputs are %q, want %q", got, want)
	}
	warned := onlyCode(t, out.Diagnostics, CodeReferenceNotWired, 1)
	mentions(t, "the warning", warned[0].Message, "search", "identity.ids.0", "identity", "whole")
	block := instanceBlock(t, fileOf(t, out, "aggregate.yaml"), "search")
	if strings.Contains(block, "identity_ids_0") || !strings.Contains(block, `- in: "host_name"`) {
		t.Errorf("the module's instance is delivered\n%s\nwant host_name alone", block)
	}
	if !strings.Contains(block, "# Not wired: search reads db's host at identity.ids.0") {
		t.Errorf("the module's connection does not say why the value inside identity is not wired:\n%s", block)
	}
}

// TestModuleTheFormatDoesNotLocateIsNotCarried classes a module no row maps
// whose source the format does not locate not carried, warns
// linked-source-not-read naming it and its module's prefix, drafts nothing for
// it and drafts the rest.
func TestModuleTheFormatDoesNotLocateIsNotCarried(t *testing.T) {
	var handed []schemadraft.WrappedModule
	out := Import(toyInput(t, "toy", "", []string{"unlocated.json"}), toyFormat(&handed), toyParse)
	noHalt(t, out.Diagnostics)
	if len(handed) != 0 {
		t.Errorf("the module writer is handed %+v, want nothing", handed)
	}
	for _, p := range filePaths(out) {
		if strings.Contains(p, "toy-search-services") {
			t.Errorf("the import drafts %s for the module it does not locate", p)
		}
	}
	fileOf(t, out, "catalog/recipe/toy/toy-compute-workers/0.1.0/recipe.yaml")
	unread := onlyCode(t, out.Diagnostics, CodeLinkedSourceNotRead, 1)
	if unread[0].Severity != aggrega.SeverityWarn || unread[0].SourceRef == "" {
		t.Errorf("linked-source-not-read %+v, want a warning pointing at the module", unread[0])
	}
	mentions(t, "the warning", unread[0].Message, "search", toySearch, "toy.search", "not carried", "mapping_overrides")
	i := slices.Index(decisionIDs(out), "search")
	if i < 0 {
		t.Fatalf("no decision names search: %q", decisionIDs(out))
	}
	mentions(t, "the decision on search", out.Decisions[i].Rationale, "not carried", "toy.search")
	if strings.Contains(fileOf(t, out, "aggregate.yaml"), "\n    search:\n") {
		t.Errorf("the Aggregate writes an instance of the module it does not locate")
	}
	warnsAbout(t, out.Diagnostics, CodeReferenceNotWired, "worker", "search")
}

// TestModuleWithoutVersionWarnsUnpinned drafts a module whose version the
// source does not state with the Recipe's source version left empty, warning
// module-version-unpinned on the module.
func TestModuleWithoutVersionWarnsUnpinned(t *testing.T) {
	out := Import(toyInput(t, "toy", "", []string{"unpinned.json"}), toyFormat(nil), toyParse)
	noHalt(t, out.Diagnostics)
	unpinned := onlyCode(t, out.Diagnostics, CodeModuleVersionUnpinned, 1)
	if unpinned[0].Severity != aggrega.SeverityWarn || unpinned[0].SourceRef != "search" {
		t.Errorf("module-version-unpinned %+v, want a warning on search", unpinned[0])
	}
	mentions(t, "the warning", unpinned[0].Message, toyModuleURL, "spec.source.version")
	recipe := fileOf(t, out, "catalog/recipe/toy/toy-search-services/0.1.0/recipe.yaml")
	if !strings.Contains(recipe, "    url: "+toyModuleURL+"\n    version: \"\"\n") {
		t.Errorf("the Recipe does not leave its source version empty:\n%s", recipe)
	}
}

// TestHeldBackDraftsNothingAndIsNamed holds back a resource whose drafted
// Component the catalog holds: nothing is drafted for it, its decision says
// so, and the instance reading it names it in a comment.
func TestHeldBackDraftsNothingAndIsNamed(t *testing.T) {
	in := toyInput(t, "toy", "", []string{"heldback.json"})
	held := schemadraft.NameFor(in, toyFormat(nil).Draft, toyQueue)
	in = toyInput(t, "toy", "", []string{"heldback.json"}, component(held,
		map[string]string{"component.aggrega.ai/category": "component"}))
	out := Import(in, toyFormat(nil), toyParse)
	noHalt(t, out.Diagnostics)

	for _, p := range filePaths(out) {
		if strings.Contains(p, "toy-messaging-queues") {
			t.Errorf("the import drafts %s for the held-back queue", p)
		}
	}
	for _, e := range out.Entities {
		if e.Name == held {
			t.Errorf("the import emits %+v for the held-back queue", e)
		}
	}
	if got, want := decisionIDs(out), []string{"queue", "worker"}; !slices.Equal(got, want) {
		t.Fatalf("decisions name %q, want %q", got, want)
	}
	mentions(t, "the decision on queue", out.Decisions[0].Rationale, "held back", held)

	aggregate := fileOf(t, out, "aggregate.yaml")
	if strings.Contains(aggregate, "\n    queue:\n") {
		t.Errorf("the Aggregate writes an instance of the held-back queue:\n%s", aggregate)
	}
	block := instanceBlock(t, aggregate, "worker")
	if want := "    # Not connected to queue, held back: the catalog holds the Component " + held +
		" its draft takes.\n"; !strings.HasPrefix(block, want) {
		t.Errorf("the worker's instance does not open naming the held-back queue %q:\n%s", want, block)
	}
	if strings.Contains(block, "uses:") {
		t.Errorf("the worker's instance is connected to the held-back queue:\n%s", block)
	}
	exists := onlyCode(t, out.Diagnostics, CodeComponentExists, 1)
	mentions(t, "the warning", exists[0].Message, "queue", held)
	warnsAbout(t, out.Diagnostics, CodeReferenceNotWired, "worker", "queue", "held back")
	if release := fileOf(t, out, "release.yaml"); strings.Contains(release, "\n    queue:\n") {
		t.Errorf("the Release writes an entry for the held-back queue:\n%s", release)
	}
}

// TestDraftedListOfScalarsIsOneInput drafts a resource writing lists of
// scalars — literals and a parameter's value, at the top and inside an object
// — each as one input at the list's path, under its name in infra.overrides,
// the Release writing the list whole; a list holding a neighbour's value keeps
// its item, into which a connection delivers it.
func TestDraftedListOfScalarsIsOneInput(t *testing.T) {
	read, out := draftedQueue(t, "lists.json")
	inputs := inputNames(read)
	if want := []string{`name from (index .values "name")`, `location from (index .infra "location")`,
		`zones from (index .infra "overrides" "zones")`, `ports from (index .infra "overrides" "ports")`,
		`cors.methods from (index .infra "overrides" "methods")`,
		`peers.0 from (index (default dict .context.inject) "property" "peers_0")`}; !slices.Equal(inputs, want) {
		t.Errorf("the queue's Recipe reads\n%q\nwant\n%q", inputs, want)
	}
	wantBlock(t, fileOf(t, out, "release.yaml"), "queue", `    queue:
      infra:
        location: "westeurope"
        overrides:
          # From the template parameter zone, its literal default.
          zones: ["1", "2", "3"]
          ports: [80, 443]
          methods: ["GET", "PUT"]
`)
}

// draftedQueue imports the toy source, read from testdata/toy, whose queue no
// row maps, and returns the inputs of the queue's drafted Recipe and the
// import's output.
func draftedQueue(t *testing.T, source string) ([]schemadraft.Input, aggrega.ImportOutput) {
	t.Helper()
	var written []schemadraft.Resource
	f := toyFormat(nil)
	draft := fixtureDraft(&written)
	draft.Name, draft.Capability, draft.Syntax = f.Draft.Name, f.Draft.Capability, f.Draft.Syntax
	f.Draft = draft
	out := Import(toyInput(t, "toy", "", []string{source}), f, toyParse)
	noHalt(t, out.Diagnostics)
	if len(written) != 1 {
		t.Fatalf("the writer is handed %d resources, want the queue alone", len(written))
	}
	return written[0].Inputs, out
}

// inputNames names each of inputs by its path and where it is read.
func inputNames(inputs []schemadraft.Input) []string {
	var out []string
	for _, in := range inputs {
		out = append(out, pathText(in.Property.Path)+" from "+in.Source.Template())
	}
	return out
}

// TestDraftedListOfObjectsIsOneInput drafts a list of objects every value in
// which is a scalar — a literal or a parameter's value — as one input at the
// list's path, the Release writing the list whole; a list one of whose items
// holds a neighbour's value keeps each member at its own path, the connection
// delivering into that member.
func TestDraftedListOfObjectsIsOneInput(t *testing.T) {
	read, out := draftedQueue(t, "objects.json")
	inputs := inputNames(read)
	if want := []string{`name from (index .values "name")`, `location from (index .infra "location")`,
		`tags from (index .infra "overrides" "tags")`, `routes.0.to from (index .infra "overrides" "to")`,
		`routes.0.port from (index .infra "overrides" "port")`,
		`routes.1.port from (index .infra "overrides" "routes.1.port")`,
		`routes.1.to from (index (default dict .context.inject) "property" "routes_1_to")`}; !slices.Equal(inputs,
		want) {
		t.Errorf("the queue's Recipe reads\n%q\nwant\n%q", inputs, want)
	}
	block := instanceBlock(t, fileOf(t, out, "release.yaml"), "queue")
	want := "          # From the template parameter stage, its literal default.\n" +
		`          tags: [{"key": "team", "value": "orders"}, {"key": "stage", "value": "prod"}]` + "\n"
	if !strings.Contains(block, want) {
		t.Errorf("the queue's Release entry does not hold\n%s\n%s", want, block)
	}
}

// TestDraftedListHoldingASecretKeepsItsItems drafts a list one of whose items
// a secure parameter feeds item by item — its value, or deploy-time text
// naming it: the secret is an input of its own at its item's path, the text
// is left at its own, and each literal item keeps its own input.
func TestDraftedListHoldingASecretKeepsItsItems(t *testing.T) {
	read, _ := draftedQueue(t, "secretitem.json")
	var got []string
	for _, in := range read {
		got = append(got, fmt.Sprintf("%s %d", pathText(in.Property.Path), in.Source.Pillar))
	}
	want := []string{fmt.Sprintf("name %d", schemadraft.PillarValues), fmt.Sprintf("location %d",
		schemadraft.PillarInfra), fmt.Sprintf("keys.0 %d", schemadraft.PillarOverrides), fmt.Sprintf("keys.1 %d",
		schemadraft.PillarSecret), fmt.Sprintf("seals.0 %d", schemadraft.PillarOverrides), fmt.Sprintf("seals.1 %d",
		schemadraft.PillarOverrides)}
	if !slices.Equal(got, want) {
		t.Errorf("the queue's Recipe reads, by path and pillar,\n%q\nwant\n%q", got, want)
	}
}

// TestWrappedModuleTakesTheModuleSource hands the module writer what the
// format's Module gives beside the source kind and address: the directory of
// the module inside its source, the name of its Component's last segment, the
// type naming it, and the parameters it binds; the version is the one the
// module's node states. The drafted Component takes that name.
func TestWrappedModuleTakesTheModuleSource(t *testing.T) {
	var handed []schemadraft.WrappedModule
	f := toyFormat(&handed)
	f.Module = func(ref ModuleRef) ModuleSource {
		s := toyModule(ref)
		s.Subdir, s.Name, s.TypeName = "modules/search", "finder", toyQueue
		return s
	}
	in := toyInput(t, "toy", "", []string{"module.json"})
	out := Import(in, f, toyParse)
	noHalt(t, out.Diagnostics)
	if len(handed) != 1 {
		t.Fatalf("the module writer is handed %d modules, want one", len(handed))
	}
	m := handed[0]
	if m.Type == nil || m.Type.Name != toyQueue || m.SourceKind != "toy-module" || m.URL != toyModuleURL ||
		m.Version != "1.2.0" || m.Subdir != "modules/search" || m.Name != "finder" || m.AddressOnly != "" ||
		!reflect.DeepEqual(m.Fixed, []importer.Entry{{Key: "telemetry", Value: "false"}}) {
		t.Errorf("the module writer is handed %+v, want %s at %s, 1.2.0, in modules/search, named finder", m,
			toyQueue, toyModuleURL)
	}
	name := schemadraft.NameForModule(in, f.Draft, toyQueue, "finder")
	if !strings.HasSuffix(name, "/finder") {
		t.Fatalf("the Component name %s does not end in the module's name", name)
	}
	fileOf(t, out, "catalog/component/"+name+"/0.1.0/component.yaml")
	if manifest := fileOf(t, out, "manifest.yaml"); !strings.Contains(manifest, "search: toy/finder") {
		t.Errorf("the Manifest does not map the module's instance to the Recipe named finder:\n%s", manifest)
	}
}

// TestModuleOfAnAddressOnlyIsDrafted groups a module whose source the format
// gives a kind and an address and no URL, drafting its Recipe with the url
// left for the author and warning linked-source-not-read once, naming the
// address; a module whose source has no kind is still not carried, whatever
// address it gives.
func TestModuleOfAnAddressOnlyIsDrafted(t *testing.T) {
	const address = "toy/search-from-a-registry"
	var handed []schemadraft.WrappedModule
	f := toyFormat(&handed)
	f.Module = func(ModuleRef) ModuleSource {
		return ModuleSource{Kind: "toy-module", AddressOnly: address}
	}
	out := Import(toyInput(t, "toy", "", []string{"module.json"}), f, toyParse)
	noHalt(t, out.Diagnostics)
	if len(handed) != 1 || handed[0].URL != "" || handed[0].AddressOnly != address {
		t.Fatalf("the module writer is handed %+v, want one module with no URL and the address %s", handed, address)
	}
	unread := onlyCode(t, out.Diagnostics, CodeLinkedSourceNotRead, 1)
	if unread[0].Severity != aggrega.SeverityWarn || unread[0].SourceRef != "search" {
		t.Errorf("linked-source-not-read %+v, want a warning on search", unread[0])
	}
	mentions(t, "the warning", unread[0].Message, address, "spec.source.url")
	recipe := fileOf(t, out, "catalog/recipe/toy/toy-search-services/0.1.0/recipe.yaml")
	if !strings.Contains(recipe, "    url: \n") {
		t.Errorf("the Recipe does not leave its source url empty:\n%s", recipe)
	}

	f.Module = func(ModuleRef) ModuleSource { return ModuleSource{AddressOnly: address} }
	handed = nil
	out = Import(toyInput(t, "toy", "", []string{"module.json"}), f, toyParse)
	noHalt(t, out.Diagnostics)
	if len(handed) != 0 {
		t.Errorf("the module writer is handed %+v for a module with no source kind, want nothing", handed)
	}
	unread = onlyCode(t, out.Diagnostics, CodeLinkedSourceNotRead, 1)
	mentions(t, "the warning", unread[0].Message, "search", "not carried")
	if strings.Contains(fileOf(t, out, "aggregate.yaml"), "\n    search:\n") {
		t.Errorf("the Aggregate writes an instance of the module with no source kind")
	}
}

// TestModuleSourceVersionIsTheOneTheRecipeSources hands the module writer the
// version the format's Module gives where it gives one, in place of the one
// the module's node states, and warns no module-version-unpinned where only
// the format gives one.
func TestModuleSourceVersionIsTheOneTheRecipeSources(t *testing.T) {
	var handed []schemadraft.WrappedModule
	f := toyFormat(&handed)
	f.Module = func(ref ModuleRef) ModuleSource {
		s := toyModule(ref)
		s.Version = "v" + ref.Version
		return s
	}
	out := Import(toyInput(t, "toy", "", []string{"module.json"}), f, toyParse)
	noHalt(t, out.Diagnostics)
	if len(handed) != 1 || handed[0].Version != "v1.2.0" {
		t.Fatalf("the module writer is handed %+v, want one module at v1.2.0", handed)
	}

	f.Module = func(ref ModuleRef) ModuleSource {
		s := toyModule(ref)
		s.Version = "release-7"
		return s
	}
	handed = nil
	in := toyInput(t, "toy", "", []string{"module.json"})
	in.Sources[0].Bytes = []byte(strings.Replace(string(in.Sources[0].Bytes), `"version": "1.2.0"`,
		`"version": ""`, 1))
	out = Import(in, f, toyParse)
	noHalt(t, out.Diagnostics)
	if len(handed) != 1 || handed[0].Version != "release-7" {
		t.Fatalf("the module writer is handed %+v, want one module at release-7", handed)
	}
	onlyCode(t, out.Diagnostics, CodeModuleVersionUnpinned, 0)
}

// TestDraftedResourceRequiresTheProviderItsNodeBelongsTo drafts a resource
// from the source whose node names its provider and the version the source
// locks it at: the drafted module requires that provider at that version,
// and a resource whose node names none requires none.
func TestDraftedResourceRequiresTheProviderItsNodeBelongsTo(t *testing.T) {
	module := func(g *Graph) string {
		t.Helper()
		in := aggrega.ImportInput{Format: "toy", Target: "terraform", Name: "main.tf",
			Catalog: &aggrega.CatalogProjection{}}
		out := Import(in, terraformSourceFormat(g), nil)
		noHalt(t, out.Diagnostics)
		for _, f := range out.Files {
			if strings.HasSuffix(f.Path, "/module/main.tf.json") {
				return f.Content
			}
		}
		t.Fatalf("the import drafts no module: %+v", out.Files)
		return ""
	}
	queue := func(provider *schemadraft.ProviderAddress) *Graph {
		return &Graph{Format: "toy", Read: []string{"main.tf"}, Nodes: []*Node{{ID: "jobs", Type: "aws_sqs_queue",
			Form: FormRaw, Provider: provider, Source: "main.tf:1", Body: []Prop{leaf(text("jobs"), "name")}}}}
	}
	got := module(queue(&schemadraft.ProviderAddress{Namespace: "hashicorp", Type: "aws", Version: "~> 5.40"}))
	mentions(t, "the drafted module", got, `"source": "hashicorp/aws"`, `"version": "~> 5.40"`)
	if got := module(queue(nil)); strings.Contains(got, "required_providers") {
		t.Errorf("a resource naming no provider requires one:\n%s", got)
	}
}

// TestDraftedTogetherFromProvidersApartWarns drafts resources of one type
// belonging to different providers as one Component: the Recipe requires the
// first's provider, and provider-configuration-not-carried names each other
// one and the provider it belongs to, or that it belongs to none.
func TestDraftedTogetherFromProvidersApartWarns(t *testing.T) {
	queue := func(id string, provider *schemadraft.ProviderAddress) *Node {
		return &Node{ID: id, Type: "aws_sqs_queue", Form: FormRaw, Provider: provider, Source: "main.tf:" + id,
			Body: []Prop{leaf(text(id), "name")}}
	}
	east := &schemadraft.ProviderAddress{Namespace: "hashicorp", Type: "aws", Version: "~> 5.40"}
	g := &Graph{Format: "toy", Read: []string{"main.tf"}, Nodes: []*Node{queue("jobs", east),
		queue("mail", &schemadraft.ProviderAddress{Host: "example.com", Namespace: "acme", Type: "aws"}),
		queue("news", east), queue("post", nil)}}
	in := aggrega.ImportInput{Format: "toy", Target: "terraform", Name: "main.tf",
		Catalog: &aggrega.CatalogProjection{}}
	out := Import(in, terraformSourceFormat(g), nil)
	noHalt(t, out.Diagnostics)
	apart := onlyCode(t, out.Diagnostics, CodeProviderConfigurationNotCarried, 2)
	if apart[0].SourceRef != "main.tf:mail" || apart[1].SourceRef != "main.tf:post" {
		t.Errorf("the warnings name %s and %s, want main.tf:mail and main.tf:post", apart[0].SourceRef,
			apart[1].SourceRef)
	}
	mentions(t, "the warning", apart[0].Message, "jobs and mail are drafted as one Component, whose Recipe requires "+
		"what jobs belongs to, the provider hashicorp/aws ~> 5.40, so mail, which belongs to the provider "+
		"example.com/acme/aws, is drafted to deploy as jobs does")
	mentions(t, "the warning", apart[1].Message, "so post, which belongs to no provider, is drafted")
}
