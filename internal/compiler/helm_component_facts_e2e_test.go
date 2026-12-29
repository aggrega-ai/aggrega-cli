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
	"slices"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/pipeline/pipelinetest"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer"
)

func componentFactsInput(release string) pipelinetest.Input {
	return pipelinetest.Input{
		ReleasePath:  "testdata/helm-component-facts/" + release,
		CatalogPaths: []string{"testdata/helm-component-facts/catalog"},
	}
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
func inspectedIn(t *testing.T, release string) map[string]inspected {
	t.Helper()
	out := map[string]inspected{}
	inspectors := 0
	for _, d := range emittedDocuments(t, pipelinetest.Build(t, componentFactsInput(release)).Artifacts) {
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
// with its console switched off, and reads what each inspect Feature was handed.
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
		components string
		target     map[string]string
		caller     map[string]string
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
			whole: "suite-api suite-console suite-worker suite-shipper",
		},
		{
			release: "release-console-off.yaml",
			components: "api exported [\"stores\",\"worker\"] suite-api\n" +
				"console exported [\"portals\"] no facts\n" +
				"worker internal [\"stores\",\"feeds\"] suite-worker",
			target: map[string]string{"api": "suite-api", "console": "no facts"},
			caller: map[string]string{
				"stores":  "suite-worker suite-api suite-shipper",
				"feeds":   "suite-worker suite-shipper",
				"portals": "suite-shipper",
			},
			whole: "suite-api suite-worker suite-shipper",
		},
	} {
		t.Run(tc.release, func(t *testing.T) {
			t.Parallel()
			read := inspectedIn(t, tc.release)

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
				{"suite", read["suite"].usedBy, map[string]string{"apis": "client", "apis.api": "client", "apis.console": "client"}},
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

// TestHelmComponentFacts_ARecipeWithNoneIsReadWhole builds the fixture with a Recipe
// rendering the same workloads and declaring no components. client still connects to
// two of what suite exports, with no Feature reading its targets, and the build does
// not halt. Every connection suite makes carries the whole of suite, byte for byte
// what an unnarrowed one carries where the components are declared.
func TestHelmComponentFacts_ARecipeWithNoneIsReadWhole(t *testing.T) {
	t.Parallel()
	undivided, declared := inspectedIn(t, "release-undivided.yaml"), inspectedIn(t, "release.yaml")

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

// TestHelmComponentFacts_AnUndividedTargetHaltsItsReader gives the client of the
// undivided build a Feature that reads its targets' facts. The connection to each
// exported component halts before anything renders, and the one to the whole of suite
// does not. The build above, which differs by that Feature alone, is the control.
func TestHelmComponentFacts_AnUndividedTargetHaltsItsReader(t *testing.T) {
	t.Parallel()
	_, err := pipelinetest.BuildE(t, componentFactsInput("release-undivided-read.yaml"))
	findings := pipelinetest.Findings(err, renderer.ErrComponentFactsUnavailable())
	if len(findings) == 1 {
		// The findings of one rule come joined beneath a finding of their own.
		findings = pipelinetest.Findings(findings[0].Unwrap(), renderer.ErrComponentFactsUnavailable())
	}
	if len(findings) != 2 {
		t.Fatalf("the build carries %d finding(s) of the condition, want one for each exported component: %v", len(findings), err)
	}
	for i, exported := range []string{"api", "console"} {
		message := findings[i].Error()
		for _, want := range []string{
			`connection "` + exported + `"`, `target "suite"`, `exported component "` + exported + `"`,
			`Recipe "parts-suite-undivided:1.0.0"`, `read by "inspect"`,
			".spec.components.client.uses.apis." + exported,
		} {
			if !strings.Contains(message, want) {
				t.Errorf("the finding about %s does not carry %s: %s", exported, want, message)
			}
		}
		t.Logf("REFUSED -> %s", message)
	}
}

// TestHelmComponentFacts_AreDeterministic builds the fixture repeatedly and compares
// every byte.
func TestHelmComponentFacts_AreDeterministic(t *testing.T) {
	t.Parallel()
	pipelinetest.AssertDeterministic(t, componentFactsInput("release.yaml"))
}
