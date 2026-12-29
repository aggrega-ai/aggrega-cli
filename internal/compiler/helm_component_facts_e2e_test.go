// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// End-to-end proof of what a Feature's templates read where a Recipe declares
// components, through the real pipeline and the embedded helm provider. suite is one
// chart and one artifact rendering api, console and worker; client connects to it
// three ways, and store and archive are what it connects to. An inspect Feature on
// each prints the components of its host and the render facts on every connection.

package compiler_test

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/pipeline/pipelinetest"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/topology"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

func componentFactsInput(release string) pipelinetest.Input {
	return componentFactsIn("testdata/helm-component-facts", release)
}

// componentFactsIn is componentFactsInput over a copy of the fixture.
func componentFactsIn(dir, release string) pipelinetest.Input {
	return pipelinetest.Input{
		ReleasePath:  filepath.Join(dir, release),
		CatalogPaths: []string{filepath.Join(dir, "catalog")},
	}
}

// edited is one replacement in a file of the fixture, of text the file holds once.
type edited struct{ file, old, new string }

// consoleUnconnected takes the one connection the fixture's Aggregate draws to console
// out of it.
var consoleUnconnected = edited{"aggregate.yaml", "          console: { target: suite.console }\n", ""}

// editedComponentFacts copies the fixture and makes each edit in the copy.
func editedComponentFacts(t *testing.T, edits ...edited) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "fixture")
	copyDirTree(t, "testdata/helm-component-facts", dir)
	for _, e := range edits {
		path := filepath.Join(dir, e.file)
		authored, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Count(string(authored), e.old) != 1 {
			t.Fatalf("%s does not hold %q once", e.file, e.old)
		}
		if err := os.WriteFile(path, []byte(strings.Replace(string(authored), e.old, e.new, 1)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// inspected is what one inspect Feature printed: the components of its host as it
// read them, and the facts on each connection, by alias for the ones its host makes
// and by socket for the ones made to it, with the exported component one names.
type inspected struct {
	components   string
	uses, usedBy map[string]string
}

// inspectedIn reads what every inspect Feature of a build printed, by its host. No
// print may show an inspector: it renders in the same pass as the readers, after
// every component.
func inspectedIn(t *testing.T, in pipelinetest.Input) map[string]inspected {
	t.Helper()
	out := map[string]inspected{}
	inspectors := 0
	for _, d := range emittedDocuments(t, pipelinetest.Build(t, in).Artifacts) {
		if strings.HasSuffix(d.Metadata.Name, "-inspector") {
			inspectors++
		}
		host, printed := d.Data["host"]
		if d.Kind != "ConfigMap" || !printed {
			continue
		}
		read := inspected{components: d.Data["components"], uses: map[string]string{}, usedBy: map[string]string{}}
		for body, into := range map[string]map[string]string{"uses": read.uses, "used_by": read.usedBy} {
			for line := range strings.Lines(d.Data[body]) {
				if strings.TrimSpace(line) == "" {
					continue
				}
				fields := strings.SplitN(strings.TrimSpace(line), " ", 3)
				if len(fields) != 3 {
					t.Fatalf("%s printed a connection as %q", host, line)
				}
				if _, twice := into[fields[0]]; twice {
					t.Fatalf("%s printed two connections under %q", host, fields[0])
				}
				into[fields[0]] = fields[2]
			}
		}
		if whole := d.Data["components"] + d.Data["uses"] + d.Data["used_by"]; strings.Contains(whole, "inspector") {
			t.Errorf("%s read what an attachment held for the same pass rendered:\n%s", host, whole)
		}
		out[host] = read
		t.Logf("%s read\ncomponents %s\nuses\n%s\nused_by\n%s", host, d.Data["components"], d.Data["uses"], d.Data["used_by"])
	}
	if inspectors != len(out) || len(out) == 0 {
		t.Fatalf("%d inspect Features printed and %d rendered a workload", len(out), inspectors)
	}
	return out
}

// podsIn names the workloads whose pod labels a printed set of facts holds, in the
// order it lists them: "no facts" for a set with no keys at all.
func podsIn(t *testing.T, facts string) string {
	t.Helper()
	var held map[string][]struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal([]byte(facts), &held); err != nil {
		t.Fatalf("read %q: %v", facts, err)
	}
	if len(held) == 0 {
		return "no facts"
	}
	names := make([]string, 0, len(held["pod_template_labels"]))
	for _, entry := range held["pod_template_labels"] {
		names = append(names, entry.Name)
	}
	return strings.Join(names, " ")
}

// componentsIn writes a printed .context.components as one line for each component:
// its name, whether it is exported, its uses and its pods.
func componentsIn(t *testing.T, printed string) string {
	t.Helper()
	var held map[string]struct {
		Exported    *bool            `json:"exported"`
		Uses        *json.RawMessage `json:"uses"`
		RenderFacts json.RawMessage  `json:"render_facts"`
	}
	if err := json.Unmarshal([]byte(printed), &held); err != nil {
		t.Fatalf("read %q: %v", printed, err)
	}
	var out []string
	for _, name := range slices.Sorted(maps.Keys(held)) {
		c := held[name]
		if c.Exported == nil || c.Uses == nil {
			t.Fatalf("component %s was printed without exported or uses: %s", name, printed)
		}
		exported := "internal"
		if *c.Exported {
			exported = "exported"
		}
		out = append(out, strings.Join([]string{name, exported, string(*c.Uses), podsIn(t, string(c.RenderFacts))}, " "))
	}
	return strings.Join(out, "\n")
}

// TestHelmComponentFacts_AFeatureReadsEachComponentApart builds the fixture whole and
// with its console switched off and nothing connected to it, and reads what each
// inspect Feature was handed.
//
// The socket stores is named by the worker and the api, which the api also has beside
// it; feeds by the worker alone; portals by the console alone; extras by none. The
// shipper Feature renders in suite's own turn, so its workload is on every connection
// suite makes, and it draws suite's connection to archive through a socket named
// stores as well.
func TestHelmComponentFacts_AFeatureReadsEachComponentApart(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		release    string
		edits      []edited
		components string
		target     map[string]string
		caller     map[string]string
		callers    map[string]string
		whole      string
	}{
		{
			release: "release.yaml",
			components: "api exported [\"stores\",\"worker\"] suite-api\n" +
				"console exported [\"portals\"] suite-console\n" +
				"worker internal [\"stores\",\"feeds\"] suite-worker",
			target: map[string]string{"api": "suite-api", "console": "suite-console"},
			caller: map[string]string{
				"stores":  "suite-worker suite-api suite-shipper",
				"feeds":   "suite-worker suite-shipper",
				"portals": "suite-console suite-shipper",
			},
			callers: map[string]string{"apis": "client", "apis.api": "client", "apis.console": "client"},
			whole:   "suite-api suite-console suite-worker suite-shipper",
		},
		{
			release: "release-console-off.yaml",
			edits:   []edited{consoleUnconnected},
			components: "api exported [\"stores\",\"worker\"] suite-api\n" +
				"console exported [\"portals\"] no facts\n" +
				"worker internal [\"stores\",\"feeds\"] suite-worker",
			target: map[string]string{"api": "suite-api"},
			caller: map[string]string{
				"stores":  "suite-worker suite-api suite-shipper",
				"feeds":   "suite-worker suite-shipper",
				"portals": "suite-shipper",
			},
			callers: map[string]string{"apis": "client", "apis.api": "client"},
			whole:   "suite-api suite-worker suite-shipper",
		},
	} {
		t.Run(tc.release, func(t *testing.T) {
			t.Parallel()
			read := inspectedIn(t, componentFactsIn(editedComponentFacts(t, tc.edits...), tc.release))

			if got := componentsIn(t, read["suite"].components); got != tc.components {
				t.Errorf("suite's components read as\n%s\nwant\n%s", got, tc.components)
			}
			for _, host := range []string{"client", "store", "archive"} {
				if got := read[host].components; got != "absent" {
					t.Errorf("%s, whose Recipe declares no components, was handed some: %s", host, got)
				}
			}

			tc.target["whole"] = tc.whole
			tc.caller["extras"] = tc.whole
			for _, side := range []struct {
				host      string
				got, want map[string]string
			}{
				{"client", read["client"].uses, tc.target},
				{"store", read["store"].usedBy, tc.caller},
				{"archive", read["archive"].usedBy, map[string]string{"stores": tc.whole}},
				{"suite", read["suite"].usedBy, tc.callers},
			} {
				got := map[string]string{}
				for name, facts := range side.got {
					got[name] = podsIn(t, facts)
				}
				if !maps.Equal(got, side.want) {
					t.Errorf("%s read its connections as %v, want %v", side.host, got, side.want)
				}
			}
		})
	}
}

// selectorsIn writes the controller selectors a printed set of facts holds, one line
// for each controller: its name, what it selects by and each workload of another
// component that selects too.
func selectorsIn(t *testing.T, facts string) string {
	t.Helper()
	var held struct {
		Controllers []struct {
			Name        string            `json:"name"`
			MatchLabels map[string]string `json:"match_labels"`
			AlsoSelects []struct {
				Component string `json:"component"`
				Kind      string `json:"kind"`
				Name      string `json:"name"`
			} `json:"also_selects"`
		} `json:"controller_selectors"`
	}
	if err := json.Unmarshal([]byte(facts), &held); err != nil {
		t.Fatalf("read %q: %v", facts, err)
	}
	var out []string
	for _, c := range held.Controllers {
		var labels []string
		for _, key := range slices.Sorted(maps.Keys(c.MatchLabels)) {
			labels = append(labels, key+"="+c.MatchLabels[key])
		}
		line := c.Name + " " + strings.Join(labels, ",")
		for _, a := range c.AlsoSelects {
			line += " also " + a.Component + ":" + a.Kind + "/" + a.Name
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// TestHelmComponentFacts_AControllerSelectorNamesWhatElseItSelects builds suite from
// a Recipe whose api and sandbox select their pods by one shared label. The client
// reads api and console apart, and is told of the other components' workloads the
// api's selector picks; the console's selector picks only its own, and the whole of
// suite says nothing of the kind. A template reading the key tests for it first.
func TestHelmComponentFacts_AControllerSelectorNamesWhatElseItSelects(t *testing.T) {
	const reader = `    shared.yaml: |
      apiVersion: v1
      kind: ConfigMap
      metadata:
        name: {{ .context.instance_id }}-shared
      data:
        also: |
          {{- range $alias, $edge := .context.uses }}
          {{- range optional $edge.render_facts "controller_selectors" (list) }}
          {{- if hasKey . "also_selects" }}
          {{- range .also_selects }}
          {{ $alias }} {{ .component }} {{ .name }}
          {{- end }}
          {{- end }}
          {{- end }}
          {{- end }}
`
	in := componentFactsInput("release-shared.yaml")
	in.CatalogPaths = stageColocatedCatalog(t, in.CatalogPaths, nil)
	path := filepath.Join(in.CatalogPaths[0], "feature-recipes", "inspect.yaml")
	authored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(authored, reader...), 0o644); err != nil {
		t.Fatal(err)
	}

	read := map[string]string{}
	for _, d := range emittedDocuments(t, pipelinetest.Build(t, in).Artifacts) {
		if d.Metadata.Name == "client-shared" {
			read["also"] = strings.TrimSpace(d.Data["also"])
		}
		if d.Metadata.Name != "client-inspect" {
			continue
		}
		t.Logf("client read\nuses\n%s", d.Data["uses"])
		for line := range strings.Lines(d.Data["uses"]) {
			if fields := strings.SplitN(strings.TrimSpace(line), " ", 3); len(fields) == 3 {
				read[fields[0]] = selectorsIn(t, fields[2])
			}
		}
	}
	want := map[string]string{
		"api":     "suite-api app=suite also console:Deployment/suite-console also sandbox:Deployment/suite-sandbox",
		"console": "suite-console part=console",
		"also":    "api console suite-console\napi sandbox suite-sandbox",
	}
	for name, lines := range want {
		if read[name] != lines {
			t.Errorf("client read %s as %q, want %q", name, read[name], lines)
		}
	}
	if got := read["whole"]; strings.Contains(got, " also ") || !strings.Contains(got, "suite-sandbox app=suite") {
		t.Errorf("client read the whole of suite as\n%s", got)
	}
}

// TestHelmComponentFacts_ARecipeWithNoneIsReadWhole builds the fixture with a Recipe
// rendering the same workloads and declaring no components. client still connects to
// two of what suite exports, with no Feature reading its targets, and the build does
// not halt. Every connection suite makes carries the whole of suite, byte for byte
// what an unnarrowed one carries where the components are declared.
func TestHelmComponentFacts_ARecipeWithNoneIsReadWhole(t *testing.T) {
	t.Parallel()
	undivided, declared := inspectedIn(t, componentFactsInput("release-undivided.yaml")), inspectedIn(t, componentFactsInput("release.yaml"))

	if got := undivided["suite"].components; got != "absent" {
		t.Errorf("suite, whose Recipe declares no components, was handed some: %s", got)
	}
	whole := declared["archive"].usedBy["stores"]
	if got := undivided["archive"].usedBy["stores"]; got != whole || got == "" {
		t.Errorf("archive read its caller as\n%s\nwant what it reads where the components are declared\n%s", got, whole)
	}
	sockets := slices.Sorted(maps.Keys(undivided["store"].usedBy))
	if !slices.Equal(sockets, []string{"extras", "feeds", "portals", "stores"}) {
		t.Fatalf("store read connections through %v", sockets)
	}
	for _, socket := range sockets {
		if got := undivided["store"].usedBy[socket]; got != whole {
			t.Errorf("store read its caller through %s as\n%s\nwant the whole of it\n%s", socket, got, whole)
		}
	}
}

// eachFinding returns every finding of the condition a refusal carries. Several of one
// rule come joined beneath a finding of their own, which is not one of them.
func eachFinding(err, condition error) []*cerrors.CompilerError {
	found := pipelinetest.Findings(err, condition)
	if len(found) == 1 {
		if joined := pipelinetest.Findings(found[0].Unwrap(), condition); len(joined) > 0 {
			return joined
		}
	}
	return found
}

// TestHelmComponentFacts_AnUndividedTargetHaltsItsReader gives the client a Feature
// that reads its targets' facts, over a suite whose Recipe declares no components. Each
// connection to an exported component halts before anything renders, and the one to the
// whole of suite does not.
//
// The first row's build differs from release-undivided.yaml, which renders, by the
// reader alone. In the second a Feature on the client draws the connection; in the third
// the reader is attached to the boundary and renders once for each component in it.
func TestHelmComponentFacts_AnUndividedTargetHaltsItsReader(t *testing.T) {
	t.Parallel()
	type refused struct{ alias, exported, position string }
	written := []refused{
		{"api", "api", ".spec.components.client.uses.apis.api"},
		{"console", "console", ".spec.components.client.uses.apis.console"},
	}
	for _, tc := range []struct {
		release string
		want    []refused
	}{
		{"release-undivided-read.yaml", written},
		{"release-undivided-drawn.yaml", []refused{
			{"probe", "api", ".spec.components.client.features.prober.uses.probes.probe"},
		}},
		{"release-undivided-boundary.yaml", written},
	} {
		t.Run(tc.release, func(t *testing.T) {
			t.Parallel()
			_, err := pipelinetest.BuildE(t, componentFactsInput(tc.release))
			findings := eachFinding(err, renderer.ErrComponentFactsUnavailable())
			if len(findings) != len(tc.want) {
				t.Fatalf("the build carries %d finding(s) of the condition, want %d: %v", len(findings), len(tc.want), err)
			}
			for i, connection := range tc.want {
				message := findings[i].Error()
				t.Logf("REFUSED -> %s", message)
				for _, want := range []string{
					`connection "` + connection.alias + `"`, `target "suite"`, `exported component "` + connection.exported + `"`,
					`Recipe "parts-suite-undivided:1.0.0"`, `read by "inspect"`,
				} {
					if !strings.Contains(message, want) {
						t.Errorf("the finding about %s does not carry %s: %s", connection.alias, want, message)
					}
				}
				if at := findings[i].Source().Locator; at != connection.position {
					t.Errorf("the finding about %s is positioned at %s, want %s", connection.alias, at, connection.position)
				}
			}
		})
	}
}

// TestHelmComponentFacts_ASwitchedOffTargetHaltsWhoeverConnectsToIt switches the
// suite's console off and connects to it from each document that can draw a connection.
// The build halts at the entry that draws it, naming the component, what exports it and
// the Recipe whose when read false, and nothing halts at the connections to the api and
// to the whole suite. The two builds of the test above are the controls: one connection
// to the console while it is on, and the console off with none.
func TestHelmComponentFacts_ASwitchedOffTargetHaltsWhoeverConnectsToIt(t *testing.T) {
	t.Parallel()
	const boundary = ".spec.boundaries.shop.components.client"
	inRelease := func(drawn string) edited {
		return edited{"release-console-off.yaml", "        client:\n", "        client:\n" + drawn}
	}
	for _, tc := range []struct {
		name   string
		edits  []edited
		module bool
		// what the finding quotes, and where it is positioned
		target, alias, socket, exporter, position string
	}{
		{name: "the Aggregate",
			target: "suite.console", alias: "console", socket: "apis", exporter: "suite",
			position: ".spec.components.client.uses.apis.console"},
		{name: "the Release",
			edits:  []edited{consoleUnconnected, inRelease("          uses:\n            apis:\n              late: { target: suite.console }\n")},
			target: "suite.console", alias: "late", socket: "apis", exporter: "suite",
			position: boundary + ".uses.apis.late"},
		{name: "an attachment",
			edits: []edited{consoleUnconnected,
				{"release-console-off.yaml", "        client:\n          features:\n", "        client:\n          features:\n" +
					"            prober:\n              type: feature.parts/prober\n              uses:\n                probes:\n                  probe: { target: suite.console }\n"},
				{"manifest.yaml", "        feature.parts/shipper: parts-shipper:1.0.0\n", "        feature.parts/shipper: parts-shipper:1.0.0\n        feature.parts/prober: parts-prober:1.0.0\n"}},
			target: "suite.console", alias: "probe", socket: "probes", exporter: "suite",
			position: boundary + ".features.prober.uses.probes.probe"},
		{name: "a module", module: true,
			target: "suite.console", alias: "console", socket: "apis", exporter: "kit.suite",
			position: ".spec.components.client.uses.apis.console"},
		{name: "through a module's alias", module: true, edits: []edited{
			{"catalog/aggregates/kit.yaml", "          console: { target: suite.console }\n", ""},
			{"aggregate-module.yaml", "      type: core/parts/client\n", "      type: core/parts/client\n      uses:\n        apis:\n          panel: { target: kit.panel }\n"}},
			target: "kit.panel", alias: "panel", socket: "apis", exporter: "kit.suite",
			position: ".spec.components.outer.uses.apis.panel"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			release := "release-console-off.yaml"
			if tc.module {
				release = "release-module-console-off.yaml"
			}
			_, err := pipelinetest.BuildE(t, componentFactsIn(editedComponentFacts(t, tc.edits...), release))
			findings := eachFinding(err, topology.ErrUsesPrunedComponent())
			if len(findings) != 1 {
				t.Fatalf("the build carries %d finding(s) of the condition, want one: %v", len(findings), err)
			}
			message := findings[0].Error()
			t.Logf("REFUSED -> %s", message)
			for _, want := range []string{
				`("` + tc.target + `", `, `connection "` + tc.alias + `"`, `wired into socket "` + tc.socket + `"`,
				`exported component "console"`, `exported by "` + tc.exporter + `"`, `switched off by Recipe "parts-suite:1.0.0"`,
				`switch "console" on in the configuration of "` + tc.exporter + `", or drop the connection`,
			} {
				if !strings.Contains(message, want) {
					t.Errorf("the finding does not carry %s: %s", want, message)
				}
			}
			if strings.Contains(message, "active") {
				t.Errorf("the finding speaks of an active toggle nobody wrote: %s", message)
			}
			if at := findings[0].Source().Locator; at != tc.position {
				t.Errorf("the finding is positioned at %s, want %s", at, tc.position)
			}
		})
	}
}

// TestHelmComponentFacts_AVariableReadsAHostsComponents builds a Feature that declares
// neither read and reads its host's components beside the connections, in an artifact
// and in a pipeline step's gate. Through a variable both read what they name: the
// artifact prints the pods, and the step runs on suite and not on client, which has no
// components. Read off the dot, either one is taken for a target's facts, and the
// refusal spells the variable form.
func TestHelmComponentFacts_AVariableReadsAHostsComponents(t *testing.T) {
	const variable = "range $name, $c := .context.components }}{{ range $c.render_facts."
	const dot = "range .context.components }}{{ range .render_facts."
	for _, tc := range []struct {
		name, line string // the line of the FeatureRecipe that reads off the dot
		want       error
		field      string
	}{
		{name: "both through a variable"},
		{name: "the artifact off the dot", line: `        pods: "{{ `, want: renderer.ErrTargetRenderFactsNotDeclared(), field: "artifacts[names.yaml]"},
		{name: "the step off the dot", line: `      when: '{{ if .context.uses }}{{ `, want: renderer.ErrPipelineStepReadsTargetRenderFacts(), field: "pipeline[stamp].when"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := componentFactsInput("release-names.yaml")
			in.CatalogPaths = stageColocatedCatalog(t, in.CatalogPaths, map[string]string{
				"pipeline-step/patch": "pipeline-step-patch-rust.wasm",
			})
			t.Parallel()
			if tc.want != nil {
				path := filepath.Join(in.CatalogPaths[0], "feature-recipes", "names.yaml")
				authored, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if strings.Count(string(authored), tc.line+variable) != 1 {
					t.Fatalf("the fixture does not write %q once", tc.line+variable)
				}
				edited := strings.Replace(string(authored), tc.line+variable, tc.line+dot, 1)
				if err := os.WriteFile(path, []byte(edited), 0o644); err != nil {
					t.Fatal(err)
				}
				_, err = pipelinetest.BuildE(t, in)
				findings := pipelinetest.Findings(err, tc.want)
				if len(findings) != 1 {
					t.Fatalf("the build carries %d finding(s) of the condition, want one: %v", len(findings), err)
				}
				message := findings[0].Error()
				for _, want := range []string{tc.field, "{{ range $name, $c := .context.components }} with $c.render_facts"} {
					if !strings.Contains(message, want) {
						t.Errorf("the refusal does not carry %q: %s", want, message)
					}
				}
				t.Logf("REFUSED -> %s", message)
				return
			}

			pods, stamped := map[string]string{}, 0
			for _, d := range emittedDocuments(t, pipelinetest.Build(t, in).Artifacts) {
				if host, names := strings.CutSuffix(d.Metadata.Name, "-names"); names {
					pods[host] = strings.TrimSpace(d.Data["pods"])
				}
				if d.Metadata.Name == "pipeline-emitted" {
					stamped++
				}
			}
			if want := map[string]string{"suite": "suite-api suite-console suite-worker", "client": ""}; !maps.Equal(pods, want) {
				t.Errorf("the artifacts read the pods %v, want %v", pods, want)
			}
			if stamped != 1 {
				t.Errorf("the step ran on %d host(s), want suite alone", stamped)
			}
		})
	}
}

// TestHelmComponentFacts_AreDeterministic builds the fixture repeatedly and compares
// every byte.
func TestHelmComponentFacts_AreDeterministic(t *testing.T) {
	t.Parallel()
	pipelinetest.AssertDeterministic(t, componentFactsInput("release.yaml"))
}
