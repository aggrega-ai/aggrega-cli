// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package wasmengine_test

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/propgen"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderctx"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer/wasmengine"
	"github.com/aggrega-ai/aggrega-cli/internal/wasm"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// freshInstanceDrawsPerProvider is the most inputs the fresh-instance property
// draws for one provider, shared evenly between the render shapes it drives.
// Every drawn input costs four guest instantiations and four renders, so the
// bound keeps the whole test within a few minutes.
const freshInstanceDrawsPerProvider = 25

// Each render shape is one way a provider guest renders a node.
const (
	shapeSourced     = "sourced"
	shapeSynthesized = "synthesized"
	shapeArtifacts   = "artifacts"
)

// providerShapes is, for one embedded provider guest, the render shapes the
// property drives it through, each with the skeleton input it varies.
type providerShapes struct {
	leaf   string
	shapes []renderShape
}

// renderShape is one render shape of a provider: a skeleton input taken from a
// test that already drives the guest that way, with the fields the property
// varies drawn fresh for each input.
type renderShape struct {
	name string
	draw func(t *rapid.T, source string) providerInput
	// files is the source the sourced shape renders, written once per provider;
	// nil for a shape that reads no source.
	files map[string]string
}

// providerInput is one drawn render input, in the form the engine's crossing
// for its shape takes.
type providerInput struct {
	shape     string
	nodeCtx   renderer.NodeRenderContext
	values    map[string]any
	workload  *types.Workload
	artifacts renderer.ArtifactsProjection
}

// TestEveryEmbeddedProviderRendersIdenticallyOnFreshInstances holds every
// embedded provider guest to rendering a node from its input alone. For each
// drawn input it renders on engine A, then on engine B, then an unrelated drawn
// input on A, then the first input on A again, and requires the three renders
// of the first input to agree: the same files, byte for byte, with the same
// formats and markings, and the same advisories, derived names and render facts
// reported beside them; or, where the first render refuses, the same condition
// and the same message all three times, and never a trap.
//
// The two engines are built over two loaders, each from
// wasm.NewCachingLoader(nil). Those loaders share the process-wide compilation
// cache, so they share the guest's compiled module and never an instance: A and
// B each instantiate the guest afresh, which is what a fresh instance means here.
// Every guest here declares a reusable instance, so A's three renders run on one
// instance; the test confirms that through A's load count, which is what makes
// the render after the unrelated input a check that no state leaks between calls
// rather than a fourth fresh instance. Nothing on the path memoises a render:
// the engine keeps only the guest's describe() self-report and the instance, so
// the repeat render is the guest's own answer.
//
// Each provider draws at most freshInstanceDrawsPerProvider inputs, shared evenly
// between its shapes.
func TestEveryEmbeddedProviderRendersIdenticallyOnFreshInstances(t *testing.T) {
	for _, p := range embeddedProviderShapes() {
		t.Run(p.leaf, func(t *testing.T) {
			uri := embeddedGuestURI(t, p.leaf)
			requireEveryDeclaredInputKindDriven(t, uri, p)

			sources := map[string]string{}
			for _, s := range p.shapes {
				if s.files != nil {
					sources[s.name] = writeSourceTree(t, s.files)
				}
			}
			drawAny := func(t *rapid.T) providerInput {
				s := rapid.SampledFrom(p.shapes).Draw(t, "unrelatedShape")
				return s.draw(t, sources[s.name])
			}

			perShape := freshInstanceDrawsPerProvider / len(p.shapes)
			for _, s := range p.shapes {
				t.Run(s.name, func(t *testing.T) {
					drawn, rendered := 0, 0
					checkAtMost(t, perShape, func(t *rapid.T) {
						in := s.draw(t, sources[s.name])
						unrelated := drawAny(t)
						drawn++
						if renderedOnFreshInstances(t, uri, in, unrelated) {
							rendered++
						}
					})
					t.Logf("%d of %d drawn inputs rendered; the rest were refused", rendered, drawn)
					if rendered == 0 {
						t.Errorf("every drawn %s input was refused, so the byte comparison held over no rendered output", s.name)
					}
				})
			}
		})
	}
}

// renderedOnFreshInstances renders in on two fresh instances and again after
// unrelated on the first, fails t unless the three outcomes are one, and reports
// whether in rendered rather than being refused.
func renderedOnFreshInstances(t *rapid.T, uri string, in, unrelated providerInput) bool {
	ctx := context.Background()

	loads := 0
	loaderA := wasm.NewCachingLoader(nil)
	loaderA.OnLoad = func(string) { loads++ }
	a := wasmengine.New(embeddedGuestLookup, uri, loaderA)
	defer func() { _ = a.Close(ctx) }()
	b := wasmengine.New(embeddedGuestLookup, uri, wasm.NewCachingLoader(nil))
	defer func() { _ = b.Close(ctx) }()

	first := renderOn(t, a, in)
	fresh := renderOn(t, b, in)
	renderOn(t, a, unrelated)
	again := renderOn(t, a, in)

	requireSameOutcome(t, "a second fresh instance", first, fresh)
	requireSameOutcome(t, "the first instance after an unrelated input", first, again)
	// One plugin for the describe() self-report and one instance for all three
	// renders: anything more means A's renders did not share an instance.
	if loads != 2 {
		t.Fatalf("engine A constructed %d plugins over three renders, want 2 (its describe() and one instance every render shares)", loads)
	}
	return first.refusal == nil
}

// outcome is everything one render hands back: the files as text, every
// advisory, derived name and render fact the node's sinks received, or the
// refusal.
type outcome struct {
	text    string
	refusal *refusal
}

// refusal is a refused render as its accessors and its message report it.
type refusal struct {
	code, shortCode, plugin, message string
}

// renderOn renders in on e through its shape's crossing and records the outcome.
// A failure that names no condition, or names a guest trap or exit, fails t:
// a refusal is the guest's or the host's reported condition, never a crash.
func renderOn(t *rapid.T, e *wasmengine.Engine, in providerInput) outcome {
	var b strings.Builder
	nodeCtx := in.nodeCtx
	nodeCtx.WarningSink = func(d renderer.Diagnostic) { fmt.Fprintf(&b, "warning %s\n", mustJSON(d)) }
	nodeCtx.UnsupportedFieldSink = func(d renderer.Diagnostic) { fmt.Fprintf(&b, "unsupported-field %s\n", mustJSON(d)) }
	nodeCtx.DerivedKeySink = func(k types.OrderedMap[[]string]) { fmt.Fprintf(&b, "derived %s\n", mustJSON(k)) }
	nodeCtx.RenderFactSink = func(facts []renderer.RenderFact) {
		for _, f := range facts {
			fmt.Fprintf(&b, "fact %s %s\n", f.Name, f.Value)
		}
	}

	ctx := context.Background()
	var err error
	switch in.shape {
	case shapeSourced:
		var files []renderer.RenderedFile
		files, err = e.Render(ctx, in.values, nodeCtx)
		for _, f := range files {
			fmt.Fprintf(&b, "file %q format=%q\n%s\n", f.Path, f.Format, f.Content)
		}
	case shapeSynthesized:
		var files []renderer.EmittedFile
		files, err = e.SynthesizeWorkload(ctx, nil, in.workload, nodeCtx)
		writeEmitted(&b, files)
	case shapeArtifacts:
		var files []renderer.EmittedFile
		files, err = e.EmitArtifacts(ctx, in.artifacts, nodeCtx)
		writeEmitted(&b, files)
	default:
		t.Fatalf("no crossing renders the shape %q", in.shape)
	}
	if err == nil {
		return outcome{text: b.String()}
	}

	r := refusalOf(err)
	if r.code == "" || r.code == conditionCode(wasm.ErrWasmGuestPanic()) || r.code == conditionCode(wasm.ErrWasmPluginExited()) {
		t.Fatalf("the %s render failed without a reported condition, as a trap or an exit does: %s", in.shape, cerrors.CauseChain(err))
	}
	return outcome{text: b.String(), refusal: &r}
}

// refusalOf reads a refused render through the accessors every condition
// answers to, and its message.
func refusalOf(err error) refusal {
	code, _ := cerrors.CodeOf(err)
	short, _ := cerrors.ShortCodeOf(err)
	plugin, _ := cerrors.RaisingPluginOf(err)
	return refusal{code: code, shortCode: short, plugin: plugin, message: err.Error()}
}

// conditionCode is the code a registered condition reports.
func conditionCode(condition error) string {
	code, _ := cerrors.CodeOf(condition)
	return code
}

func writeEmitted(b *strings.Builder, files []renderer.EmittedFile) {
	for _, f := range files {
		fmt.Fprintf(b, "file %q format=%q origin=%v intermediate=%t\n%s\n", f.Name, f.Format, f.Origin, f.Intermediate, f.Body)
	}
}

// requireSameOutcome fails t unless got is the outcome want is, naming where got
// was rendered.
func requireSameOutcome(t *rapid.T, where string, want, got outcome) {
	switch {
	case want.refusal == nil && got.refusal != nil:
		t.Fatalf("the input rendered on the first instance and was refused on %s: %s (%s)", where, got.refusal.message, got.refusal.code)
	case want.refusal != nil && got.refusal == nil:
		t.Fatalf("the input was refused on the first instance (%s: %s) and rendered on %s", want.refusal.code, want.refusal.message, where)
	case want.refusal != nil && *want.refusal != *got.refusal:
		t.Fatalf("the refusal differs on %s:\n  first: %+v\n  there: %+v", where, *want.refusal, *got.refusal)
	}
	if want.text != got.text {
		line, w, g := firstDifferingLine(want.text, got.text)
		t.Fatalf("the render differs on %s, first at line %d:\n  first: %q\n  there: %q", where, line, w, g)
	}
}

// firstDifferingLine returns the first line, counted from 1, at which a and b
// differ, and that line of each.
func firstDifferingLine(a, b string) (int, string, string) {
	al, bl := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := 0; i < max(len(al), len(bl)); i++ {
		var x, y string
		if i < len(al) {
			x = al[i]
		}
		if i < len(bl) {
			y = bl[i]
		}
		if x != y || i >= len(al) || i >= len(bl) {
			return i + 1, x, y
		}
	}
	return 0, "", ""
}

func mustJSON(v any) string {
	out, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("unencodable %T: %v", v, err)
	}
	return string(out)
}

// checkAtMost runs prop through rapid.Check over at most n drawn inputs. rapid
// reads its iteration count from its command-line setting alone, so the setting
// is lowered for this one check and restored after it; a lower setting given on
// the command line stands.
func checkAtMost(t *testing.T, n int, prop func(*rapid.T)) {
	t.Helper()
	setting := flag.Lookup("rapid.checks")
	if setting == nil {
		t.Fatal("rapid registers no rapid.checks setting, so the iteration bound cannot be applied")
	}
	was := setting.Value.String()
	current, err := strconv.Atoi(was)
	if err != nil {
		t.Fatalf("rapid.checks is %q, not a count: %v", was, err)
	}
	if current > n {
		if err := setting.Value.Set(strconv.Itoa(n)); err != nil {
			t.Fatalf("lower rapid.checks to %d: %v", n, err)
		}
		defer func() { _ = setting.Value.Set(was) }()
	}
	rapid.Check(t, prop)
}

// requireEveryDeclaredInputKindDriven fails t when the guest declares an input
// kind none of p's shapes drives, so a kind a guest gains is never left out of
// the property unnoticed.
func requireEveryDeclaredInputKindDriven(t *testing.T, uri string, p providerShapes) {
	t.Helper()
	kinds := wasmengine.New(embeddedGuestLookup, uri, wasm.NewCachingLoader(nil)).Contract()
	driven := func(shape string) bool {
		return slices.ContainsFunc(p.shapes, func(s renderShape) bool { return s.name == shape })
	}
	for _, k := range []struct {
		declared bool
		shape    string
	}{
		{kinds.Sourced, shapeSourced},
		{kinds.Synthesized, shapeSynthesized},
		{kinds.ArtifactsStandalone, shapeArtifacts},
	} {
		if k.declared && !driven(k.shape) {
			t.Errorf("the %s guest declares the %s input kind and no shape here drives it", p.leaf, k.shape)
		}
	}
}

// writeSourceTree writes files, keyed by slash-separated relative path, under a
// fresh directory and returns it.
func writeSourceTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for _, rel := range slices.Sorted(maps.Keys(files)) {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("create %s: %v", filepath.Dir(full), err)
		}
		if err := os.WriteFile(full, []byte(files[rel]), 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}
	return root
}

// drawNodeContext draws the node context every shape hands its guest: the
// node's id, its boundary path and sync wave, its labels as the guest context's
// annotation buckets carry them, its output labels, and the provenance strings.
func drawNodeContext(t *rapid.T) renderer.NodeRenderContext {
	boundary := propgen.Key().Draw(t, "boundaryPath")
	wave := rapid.IntRange(-5, 5).Draw(t, "syncWave")
	segments := strings.Split(boundary, "/")
	return renderer.NodeRenderContext{
		NodeID:           propgen.Key().Draw(t, "nodeID"),
		BoundaryPath:     boundary,
		SyncWave:         wave,
		RecipeName:       propgen.Key().Draw(t, "recipeName"),
		RecipeVersion:    propgen.Key().Draw(t, "recipeVersion"),
		LabelComponentID: propgen.Key().Draw(t, "labelComponentID"),
		DerivedNameBasis: propgen.Key().Draw(t, "derivedNameBasis"),
		ProviderName:     propgen.Key().Draw(t, "providerName"),
		ProviderVersion:  propgen.Key().Draw(t, "providerVersion"),
		OutputLabels:     drawStrings(t, "outputLabels"),
		Provenance: renderer.ProvenanceContext{
			CompilerVersion:  propgen.Key().Draw(t, "compilerVersion"),
			AggregateName:    propgen.Key().Draw(t, "aggregateName"),
			AggregateVersion: propgen.Key().Draw(t, "aggregateVersion"),
			ReleaseName:      propgen.Key().Draw(t, "releaseName"),
			Environment:      propgen.Key().Draw(t, "environment"),
		},
		GuestContext: renderctx.RenderContext{
			Annotations: renderctx.RenderAnnotations{
				Aggregate: drawOrderedStrings(t, "aggregateLabels"),
				Release:   drawOrderedStrings(t, "releaseLabels"),
			},
			Boundary: renderctx.BoundaryContext{
				Name:     segments[len(segments)-1],
				Path:     segments,
				SyncWave: wave,
			},
		},
	}
}

// drawStrings draws a string map over propgen.Key, nil when it draws no key.
func drawStrings(t *rapid.T, label string) map[string]string {
	keys := rapid.SliceOfNDistinct(propgen.Key(), 0, 3, rapid.ID[string]).Draw(t, label+"Keys")
	if len(keys) == 0 {
		return nil
	}
	m := make(map[string]string, len(keys))
	for _, k := range keys {
		m[k] = propgen.Key().Draw(t, label+"Value")
	}
	return m
}

// drawOrderedStrings draws an ordered string map over propgen.Key.
func drawOrderedStrings(t *rapid.T, label string) types.OrderedMap[string] {
	var m types.OrderedMap[string]
	for _, k := range rapid.SliceOfNDistinct(propgen.Key(), 0, 3, rapid.ID[string]).Draw(t, label+"Keys") {
		m.Set(k, propgen.Key().Draw(t, label+"Value"))
	}
	return m
}

// drawValues draws a values map over propgen.Key whose values are scalars and,
// while depth lasts, nested maps of the same kind.
func drawValues(t *rapid.T, label string, depth int) map[string]any {
	keys := rapid.SliceOfNDistinct(propgen.Key(), 0, 3, rapid.ID[string]).Draw(t, label+"Keys")
	m := make(map[string]any, len(keys))
	for _, k := range keys {
		m[k] = drawValue(t, label, depth)
	}
	return m
}

func drawValue(t *rapid.T, label string, depth int) any {
	kinds := []string{"string", "integer", "boolean"}
	if depth > 0 {
		kinds = append(kinds, "map")
	}
	switch rapid.SampledFrom(kinds).Draw(t, label+"Kind") {
	case "string":
		return propgen.Key().Draw(t, label+"String")
	case "integer":
		return rapid.Int64().Draw(t, label+"Integer")
	case "boolean":
		return rapid.Bool().Draw(t, label+"Boolean")
	default:
		return drawValues(t, label+"Map", depth-1)
	}
}

// quoted is s as a double-quoted scalar, which YAML, JSON and HCL all read back
// as s for every character propgen.Key draws.
func quoted(s string) string {
	return mustJSON(s)
}

// sourcedInput draws a sourced render of the source at root, with values drawn
// by values.
func sourcedInput(t *rapid.T, root string, values func(*rapid.T) map[string]any) providerInput {
	nodeCtx := drawNodeContext(t)
	nodeCtx.Source = root
	return providerInput{shape: shapeSourced, nodeCtx: nodeCtx, values: values(t)}
}

// anyValues draws values of any shape a provider that reads them freely
// accepts.
func anyValues(t *rapid.T) map[string]any { return drawValues(t, "values", 2) }

// synthesizedInput draws a workload synthesis of the single-container workload
// TestRenderPathReusesInstanceForReusableGuest synthesizes, with its image tag
// and its container's variables drawn.
func synthesizedInput(t *rapid.T, _ string) providerInput {
	w := minimalSynthWorkload()
	c, _ := w.Containers.Get("main")
	c.Image = "app:" + propgen.Key().Draw(t, "imageTag")
	c.Variables = drawOrderedStrings(t, "variables")
	w.Containers.Set("main", c)
	return providerInput{shape: shapeSynthesized, nodeCtx: drawNodeContext(t), workload: w}
}

// artifactsInput draws an artifacts placement of one entry whose body body
// builds around a drawn string, with the entry's provenance labels and
// annotations drawn.
func artifactsInput(t *rapid.T, name, origin string, body func(string) string) providerInput {
	entry := renderer.ArtifactProjectionEntry{
		Name:        name,
		Origin:      origin,
		Content:     []byte(body(propgen.Key().Draw(t, "artifactString"))),
		Labels:      drawStrings(t, "artifactLabels"),
		Annotations: drawStrings(t, "artifactAnnotations"),
	}
	return providerInput{
		shape:     shapeArtifacts,
		nodeCtx:   drawNodeContext(t),
		artifacts: renderer.ArtifactsProjection{Entries: []renderer.ArtifactProjectionEntry{entry}},
	}
}

// helmChart is the minimal chart TestRenderAll_BuildsStructuredHelmSource and
// TestRenderAll_BuildsStructuredHelmChartSource render.
var helmChart = map[string]string{
	"Chart.yaml":                "apiVersion: v2\nname: minimal\nversion: 0.1.0\n",
	"values.yaml":               "image: app:1.0.0\nreplicas: 1\n",
	"templates/deployment.yaml": "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: {{ .Release.Name }}\nspec:\n  replicas: {{ .Values.replicas }}\n  template:\n    spec:\n      containers:\n        - name: app\n          image: {{ .Values.image }}\n",
}

// embeddedProviderShapes is every embedded provider guest with the render shapes
// the property drives it through. Each skeleton is the input of the test its
// comment names.
func embeddedProviderShapes() []providerShapes {
	return []providerShapes{
		{leaf: "arm", shapes: []renderShape{
			// The template and the binding of
			// TestRenderAll_ArmBindingChecksALiteralAgainstItsParameter, every
			// parameter bound to a drawn value it admits.
			{name: shapeSourced, files: map[string]string{"main.json": armTemplate}, draw: func(t *rapid.T, root string) providerInput {
				return sourcedInput(t, root, func(t *rapid.T) map[string]any {
					return map[string]any{
						"sku":           rapid.SampledFrom([]string{"Standard_B1ms", "Standard_B2s"}).Draw(t, "sku"),
						"capacity":      rapid.IntRange(1, 8).Draw(t, "capacity"),
						"zoneRedundant": rapid.Bool().Draw(t, "zoneRedundant"),
						"tags":          drawValues(t, "tags", 2),
						"adminPassword": map[string]any{"reference": map[string]any{
							"keyVault":   map[string]any{"id": "/vaults/kv"},
							"secretName": propgen.Key().Draw(t, "secretName"),
						}},
					}
				})
			}},
			// The db.yaml body of TestRenderAll_ArmConnectionToASensitiveProvidesKey,
			// its name drawn.
			{name: shapeArtifacts, draw: func(t *rapid.T, _ string) providerInput {
				return artifactsInput(t, "db.yaml", "inline", func(s string) string {
					return "resources:\n  Db:\n    type: Microsoft.DBforPostgreSQL/flexibleServers\n    apiVersion: \"2024-08-01\"\n    name: " + quoted(s) + "\n    location: \"[resourceGroup().location]\"\n"
				})
			}},
		}},
		{leaf: "cloudformation", shapes: []renderShape{
			// The template and the binding of
			// TestRenderAll_CloudFormationBindsASourcedTemplatesParametersAndKeepsItsTransform,
			// both bound parameters drawn.
			{name: shapeSourced, files: map[string]string{"api.yaml": cfnTemplate}, draw: func(t *rapid.T, root string) providerInput {
				return sourcedInput(t, root, func(t *rapid.T) map[string]any {
					return map[string]any{
						"FunctionMemory": rapid.IntRange(128, 10240).Draw(t, "functionMemory"),
						"StageName":      propgen.Key().Draw(t, "stageName"),
					}
				})
			}},
			// The logs.yaml body of
			// TestRenderAll_CloudFormationOmitsLeftOutResourceIsNotDeclared, its log
			// group's name drawn.
			{name: shapeArtifacts, draw: func(t *rapid.T, _ string) providerInput {
				return artifactsInput(t, "logs.yaml", "inline", func(s string) string {
					return "Resources:\n  Logs:\n    Type: AWS::Logs::LogGroup\n    Properties:\n      LogGroupName: " + quoted(s) + "\n"
				})
			}},
		}},
		{leaf: "compose", shapes: []renderShape{
			// The fragment of TestRenderAll_BuildsStructuredComposeSource, with
			// drawn values overlaid on it.
			{name: shapeSourced, files: map[string]string{"compose.yaml": "services:\n  api:\n    image: nginx:1.27\n    ports:\n      - \"8080:8080\"\n"}, draw: func(t *rapid.T, root string) providerInput {
				return sourcedInput(t, root, anyValues)
			}},
			// The workload of TestRenderFacts_AGuestReportingNothingLeavesTheSinkUncalled.
			{name: shapeSynthesized, draw: synthesizedInput},
			// The overlay.yaml body of TestRenderAll_ArtifactsOnlyRendersViaCompose,
			// its sidecar's image drawn.
			{name: shapeArtifacts, draw: func(t *rapid.T, _ string) providerInput {
				return artifactsInput(t, "overlay.yaml", "inline", func(s string) string {
					return "services:\n  api-sidecar-8080:\n    image: " + quoted(s) + "\nvolumes:\n  api-data:\n    driver: local\n"
				})
			}},
		}},
		{leaf: "helm", shapes: []renderShape{
			// The chart of TestRenderAll_BuildsStructuredHelmSource, with drawn
			// values merged over its own.
			{name: shapeSourced, files: helmChart, draw: func(t *rapid.T, root string) providerInput {
				return sourcedInput(t, root, anyValues)
			}},
			// The workload of TestRenderPathReusesInstanceForReusableGuest.
			{name: shapeSynthesized, draw: synthesizedInput},
			// The networkpolicy.yaml body of TestRenderAll_ArtifactsOnlyRecipeRendersViaHelm,
			// its name drawn.
			{name: shapeArtifacts, draw: func(t *rapid.T, _ string) providerInput {
				return artifactsInput(t, "networkpolicy.yaml", "inline", func(s string) string {
					return "apiVersion: networking.k8s.io/v1\nkind: NetworkPolicy\nmetadata:\n  name: " + quoted(s) + "\nspec:\n  podSelector: {}\n  policyTypes:\n    - Ingress\n"
				})
			}},
		}},
		{leaf: "helm-chart", shapes: []renderShape{
			// The chart of TestRenderAll_BuildsStructuredHelmChartSource.
			{name: shapeSourced, files: helmChart, draw: func(t *rapid.T, root string) providerInput {
				return sourcedInput(t, root, anyValues)
			}},
			// The imported crd.yaml of TestHelmChartArtifactsImport_EndToEnd, the
			// placement a chart's artifacts take beside its source, its name drawn.
			{name: shapeArtifacts, draw: func(t *rapid.T, _ string) providerInput {
				return artifactsInput(t, "crd.yaml", "import", func(s string) string {
					return "apiVersion: apiextensions.k8s.io/v1\nkind: CustomResourceDefinition\nmetadata:\n  name: " + quoted(s) + "\nspec:\n  group: example.com\n  scope: Namespaced\n"
				})
			}},
		}},
		{leaf: "terraform", shapes: []renderShape{
			// The module of TestRenderAll_TerraformSourcedModuleWithValues, with
			// drawn values.
			{name: shapeSourced, files: terraformModule, draw: func(t *rapid.T, root string) providerInput {
				return sourcedInput(t, root, anyValues)
			}},
			// The two bodies of
			// TestEmitArtifacts_EachPlacedFileKeepsTheFormatTheGuestDeclared, native
			// and JSON, their database engine drawn.
			{name: shapeArtifacts, draw: func(t *rapid.T, _ string) providerInput {
				if rapid.Bool().Draw(t, "jsonBody") {
					return artifactsInput(t, "main.tf.json", "inline", func(s string) string {
						return `{"resource":{"aws_db_instance":{"db":{"engine":` + quoted(s) + `}}}}` + "\n"
					})
				}
				return artifactsInput(t, "main.tf", "inline", func(s string) string {
					return "resource \"aws_db_instance\" \"db\" {\n  engine = " + quoted(s) + "\n}\n"
				})
			}},
		}},
	}
}

// armTemplate is the template of TestRenderAll_ArmBindsASourcedTemplatesParameters.
const armTemplate = `{
  "$schema": "https://schema.management.azure.com/schemas/2019-04-01/deploymentTemplate.json#",
  "languageVersion": "2.0",
  "contentVersion": "1.0.0.0",
  "parameters": {
    "sku": {"type": "string", "allowedValues": ["Standard_B1ms", "Standard_B2s"]},
    "capacity": {"type": "int", "minValue": 1, "maxValue": 8},
    "zoneRedundant": {"type": "bool"},
    "tags": {"type": "object"},
    "adminPassword": {"type": "securestring"},
    "location": {"type": "string", "defaultValue": "[resourceGroup().location]"},
    "comment": {"type": "string", "nullable": true}
  },
  "resources": {
    "server": {
      "type": "Microsoft.DBforPostgreSQL/flexibleServers",
      "apiVersion": "2024-08-01",
      "name": "[format('db-{0}', uniqueString(resourceGroup().id))]",
      "location": "[parameters('location')]",
      "sku": {"name": "[parameters('sku')]"}
    }
  }
}
`

// cfnTemplate is the SAM template of
// TestRenderAll_CloudFormationBindsASourcedTemplatesParametersAndKeepsItsTransform.
const cfnTemplate = `AWSTemplateFormatVersion: "2010-09-09"
Transform: AWS::Serverless-2016-10-31
Parameters:
  FunctionMemory:
    Type: Number
    Default: 128
  StageName:
    Type: String
  Untouched:
    Type: String
    Default: kept
Resources:
  Handler:
    Type: AWS::Serverless::Function
    Properties:
      Runtime: python3.12
      Handler: index.handler
      InlineCode: "def handler(event, context): return 'ok'"
      MemorySize: !Ref FunctionMemory
      Environment:
        Variables:
          STAGE: !Sub "${StageName}-api"
          OTHER: !Ref Untouched
`

// terraformModule is the module of TestRenderAll_TerraformSourcedModuleWithValues.
var terraformModule = map[string]string{
	"variables.tf": `variable "db_name" {
  type = string
}

variable "rds_endpoint" {
  type = string
}

variable "allocated_storage" {
  type    = number
  default = 10
}

variable "multi_az" {
  type    = bool
  default = false
}
`,
	"main.tf": `resource "aws_db_instance" "app" {
  identifier        = var.db_name
  allocated_storage = var.allocated_storage
  multi_az          = var.multi_az
}

output "endpoint" {
  value = var.rds_endpoint
}
`,
	"modules/net/net.tf": `resource "aws_security_group" "db" {
  name = "db-sg"
}
`,
}
