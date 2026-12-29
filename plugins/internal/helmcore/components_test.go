// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package helmcore_test

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/rendercore"
	"github.com/aggrega-ai/aggrega-cli/internal/redact"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/helmcore"
	"helm.sh/helm/v4/pkg/chart/common"
	chart "helm.sh/helm/v4/pkg/chart/v2"
)

// workloadDoc is one workload whose pod template carries the labels app=<app>
// and one container port.
func workloadDoc(apiVersion, kind, name, app string) string {
	return "apiVersion: " + apiVersion + "\nkind: " + kind + "\nmetadata:\n  name: " + name + "\nspec:\n" +
		"  selector:\n    matchLabels:\n      app: " + app + "\n" +
		"  template:\n    metadata:\n      labels:\n        app: " + app + "\n        tier: back\n" +
		"    spec:\n      containers:\n        - name: main\n          ports:\n            - containerPort: 80\n"
}

func serviceDoc(name, selector string) string {
	return "apiVersion: v1\nkind: Service\nmetadata:\n  name: " + name + "\nspec:\n  selector: {" + selector + "}\n"
}

// renderedFiles renders a chart of the given templates, in file-name order.
func renderedFiles(t *testing.T, namespace string, docs ...string) []rendercore.RenderedFile {
	t.Helper()
	templates := make([]*common.File, len(docs))
	for i, doc := range docs {
		templates[i] = &common.File{Name: "templates/" + string(rune('a'+i)) + ".yaml", Data: []byte(doc)}
	}
	ch := &chart.Chart{Metadata: &chart.Metadata{APIVersion: "v2", Name: "parts", Version: "0.1.0"}, Templates: templates}
	nc := nodeCtx("x", "in-memory")
	if namespace != "" {
		nc.Annotations = map[string]string{rendercore.AnnotationNamespace: namespace}
	}
	rendered, err := helmcore.RenderChart(context.Background(), ch, map[string]any{}, nc,
		helmcore.NewHermeticValuesValidator(forbidFetch(t)))
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	return filesOf(rendered)
}

func partsFiles(t *testing.T) []rendercore.RenderedFile {
	t.Helper()
	return renderedFiles(t, "",
		workloadDoc("apps/v1", "Deployment", "web", "web"),
		workloadDoc("apps/v1", "Deployment", "worker", "worker"),
		workloadDoc("batch/v1", "Job", "migrate", "migrate"),
		serviceDoc("web", "app: web"),
	)
}

func selections(pairs ...string) []rendercore.ComponentSelection {
	var out []rendercore.ComponentSelection
	for i := 0; i < len(pairs); i += 2 {
		out = append(out, rendercore.ComponentSelection{Name: pairs[i], Selector: pairs[i+1]})
	}
	return out
}

func sorted(t *testing.T, files []rendercore.RenderedFile, components []rendercore.ComponentSelection) ([]rendercore.RenderFact, *rendercore.ComponentReport) {
	t.Helper()
	_, facts, report, err := helmcore.ReportEmittedByComponent(files, "default", rendercore.RenderNodeInput{Components: components})
	if err != nil {
		t.Fatalf("ReportEmittedByComponent: %v", err)
	}
	return facts, report
}

// factOf is the value of one component's fact, the whole node's under "".
func factOf(t *testing.T, facts []rendercore.RenderFact, component, name string) string {
	t.Helper()
	for _, f := range facts {
		if f.Component == component && f.Name == name {
			return string(f.Value)
		}
	}
	t.Fatalf("no fact %q for component %q", name, component)
	return ""
}

func assertReport(t *testing.T, got *rendercore.ComponentReport, want rendercore.ComponentReport) {
	t.Helper()
	if got == nil || !reflect.DeepEqual(*got, want) {
		t.Fatalf("report = %#v, want %#v", got, want)
	}
}

func TestComponentsLabelEachFact(t *testing.T) {
	t.Parallel()
	files := partsFiles(t)
	_, whole, err := helmcore.ReportEmitted(files, "default")
	if err != nil {
		t.Fatal(err)
	}
	facts, report := sorted(t, files, selections("worker", "app=worker", "web", "app=web", "jobs", "app=migrate"))

	if !reflect.DeepEqual(facts[:len(whole)], whole) {
		t.Errorf("the whole-node facts moved: %v", facts[:len(whole)])
	}
	var order []string
	for _, f := range facts[len(whole):] {
		order = append(order, f.Component+"/"+f.Name)
	}
	var want []string
	for _, c := range []string{"worker", "web", "jobs"} {
		for _, n := range renderFactNames {
			want = append(want, c+"/"+n)
		}
	}
	if !reflect.DeepEqual(order, want) {
		t.Fatalf("labelled facts = %v, want %v", order, want)
	}
	if got := factOf(t, facts, "web", "container_ports"); !strings.Contains(got, `"name":"web"`) || strings.Contains(got, "worker") {
		t.Errorf("web container_ports = %s", got)
	}
	if got := factOf(t, facts, "web", "service_selectors"); !strings.Contains(got, `"name":"web"`) {
		t.Errorf("web service_selectors = %s", got)
	}
	if got := factOf(t, facts, "worker", "service_selectors"); got != "[]" {
		t.Errorf("worker service_selectors = %s", got)
	}
	assertReport(t, report, rendercore.ComponentReport{Matched: []int{1, 1, 1}, Unassigned: []string{}, Shared: []string{}})
}

func TestAWorkloadNoSelectorMatchesIsReported(t *testing.T) {
	t.Parallel()
	files := renderedFiles(t, "y", workloadDoc("apps/v1", "Deployment", "x-web", "web"))
	facts, report := sorted(t, files, selections("api", "app=api"))
	want := []string{`Deployment "x-web" in namespace "y" with pod labels app=web, tier=back`}
	if !reflect.DeepEqual(report.Unassigned, want) {
		t.Fatalf("unassigned = %q", report.Unassigned)
	}
	if got := factOf(t, facts, "api", "pod_template_labels"); got != "[]" {
		t.Errorf("api pod_template_labels = %s", got)
	}
}

func TestAWorkloadTwoSelectorsMatchIsReported(t *testing.T) {
	t.Parallel()
	facts, report := sorted(t, partsFiles(t), selections("web", "app=web", "back", "tier=back,app=web", "rest", "app in (worker,migrate)"))
	want := []string{`Deployment "web", matched by components "web", "back", with pod labels app=web, tier=back`}
	if !reflect.DeepEqual(report.Shared, want) {
		t.Fatalf("shared = %q", report.Shared)
	}
	if !reflect.DeepEqual(report.Matched, []int{1, 1, 2}) || len(report.Unassigned) != 0 {
		t.Errorf("matched = %v, unassigned = %q", report.Matched, report.Unassigned)
	}
	for _, c := range []string{"web", "back"} {
		for _, n := range renderFactNames {
			if got := factOf(t, facts, c, n); got != "[]" {
				t.Errorf("%s %s = %s", c, n, got)
			}
		}
	}
}

func TestASelectorMatchingNothingCountsZero(t *testing.T) {
	t.Parallel()
	_, report := sorted(t, partsFiles(t), selections("all", "tier=back", "none", "app=absent"))
	assertReport(t, report, rendercore.ComponentReport{Matched: []int{3, 0}, Unassigned: []string{}, Shared: []string{}})
}

func TestNoComponentsChangesNoBytes(t *testing.T) {
	t.Parallel()
	files := renderedFiles(t, "",
		"apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: web\nspec:\n  selector:\n    matchLabels:\n      app: web\n"+
			"  template:\n    metadata:\n      labels:\n        app: web\n    spec:\n      containers:\n        - name: main\n"+
			"          ports:\n            - containerPort: 80\n",
		serviceDoc("web", "app: web"),
	)
	wantFacts := []rendercore.RenderFact{
		{Name: "pod_template_labels", Value: []byte(`[{"kind":"Deployment","name":"web","labels":{"app":"web"}}]`)},
		{Name: "controller_selectors", Value: []byte(`[{"kind":"Deployment","name":"web","match_labels":{"app":"web"}}]`)},
		{Name: "service_selectors", Value: []byte(`[{"name":"web","selector":{"app":"web"}}]`)},
		{Name: "container_ports", Value: []byte(`[{"kind":"Deployment","name":"web","container":"main","ports":[{"container_port":80}]}]`)},
		{Name: "pod_template_volumes", Value: []byte(`[{"kind":"Deployment","name":"web","containers":[]}]`)},
	}
	wantDeclared := `{"resource-names:Deployment--default":["web"],"resource-names:Service--default":["web"]}`
	for _, components := range [][]rendercore.ComponentSelection{nil, {}} {
		declared, facts, report, err := helmcore.ReportEmittedByComponent(files, "default", rendercore.RenderNodeInput{Components: components})
		if err != nil {
			t.Fatal(err)
		}
		if report != nil {
			t.Errorf("report = %#v, want none", report)
		}
		if !reflect.DeepEqual(facts, wantFacts) {
			for _, f := range facts {
				t.Errorf("fact %q of component %q = %s", f.Name, f.Component, f.Value)
			}
		}
		got, err := json.Marshal(&declared)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != wantDeclared {
			t.Errorf("declared names = %s", got)
		}
	}
}

func TestComponentsSortAWorkloadOfAnotherKindAndOneInAList(t *testing.T) {
	t.Parallel()
	rollout := workloadDoc("argoproj.io/v1alpha1", "Rollout", "canary", "canary")
	replication := workloadDoc("v1", "ReplicationController", "old", "old")
	listed := "apiVersion: v1\nkind: List\nitems:\n  - " +
		strings.ReplaceAll(strings.TrimSuffix(workloadDoc("apps/v1", "Deployment", "inner", "inner"), "\n"), "\n", "\n    ") + "\n"
	for name, doc := range map[string]struct{ doc, kind, resource, app string }{
		"a kind not listed":        {rollout, "Rollout", "canary", "canary"},
		"a replication controller": {replication, "ReplicationController", "old", "old"},
		"an item of a list":        {listed, "Deployment", "inner", "inner"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files := renderedFiles(t, "", doc.doc, serviceDoc("front", "app: "+doc.app))
			_, whole, err := helmcore.ReportEmitted(files, "default")
			if err != nil {
				t.Fatal(err)
			}
			line := doc.kind + ` "` + doc.resource + `"`
			labels := " with pod labels app=" + doc.app + ", tier=back"

			facts, report := sorted(t, files, selections("one", "app="+doc.app))
			assertReport(t, report, rendercore.ComponentReport{Matched: []int{1}, Unassigned: []string{}, Shared: []string{}})
			if !reflect.DeepEqual(facts[:len(whole)], whole) {
				t.Errorf("the whole-node facts moved: %v", facts[:len(whole)])
			}
			for _, fact := range renderFactNames {
				got := factOf(t, facts, "one", fact)
				if fact == "service_selectors" {
					if !strings.Contains(got, `"name":"front"`) {
						t.Errorf("%s = %s", fact, got)
					}
				} else if got != "[]" {
					t.Errorf("%s = %s, and the whole node has no such fact", fact, got)
				}
			}

			_, report = sorted(t, files, selections("one", "app=absent"))
			assertReport(t, report, rendercore.ComponentReport{Matched: []int{0}, Unassigned: []string{line + labels}, Shared: []string{}})

			_, report = sorted(t, files, selections("one", "app="+doc.app, "two", "tier=back"))
			assertReport(t, report, rendercore.ComponentReport{Matched: []int{1, 1}, Unassigned: []string{},
				Shared: []string{line + `, matched by components "one", "two",` + labels}})
		})
	}
}

func TestComponentsReadACronJobAndABarePod(t *testing.T) {
	t.Parallel()
	files := renderedFiles(t, "",
		"apiVersion: batch/v1\nkind: CronJob\nmetadata:\n  name: nightly\nspec:\n  jobTemplate:\n    spec:\n      template:\n"+
			"        metadata:\n          labels:\n            app: nightly\n        spec:\n          containers: []\n",
		"apiVersion: v1\nkind: Pod\nmetadata:\n  name: probe\n  labels:\n    app: probe\nspec:\n  containers: []\n",
	)
	facts, report := sorted(t, files, selections("cron", "app=nightly", "pod", "app=probe"))
	assertReport(t, report, rendercore.ComponentReport{Matched: []int{1, 1}, Unassigned: []string{}, Shared: []string{}})
	if got := factOf(t, facts, "pod", "pod_template_labels"); !strings.Contains(got, `"name":"probe"`) {
		t.Errorf("pod pod_template_labels = %s", got)
	}
}

// labelledDoc is a Deployment named web whose pod template carries the labels.
func labelledDoc(labels string) string {
	return "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: web\nspec:\n  template:\n" +
		"    metadata:\n      labels: {" + labels + "}\n    spec:\n      containers: []\n"
}

// reportOf is the report on files for one render's input.
func reportOf(t *testing.T, files []rendercore.RenderedFile, in rendercore.RenderNodeInput) rendercore.ComponentReport {
	t.Helper()
	_, _, report, err := helmcore.ReportEmittedByComponent(files, "default", in)
	if err != nil || report == nil {
		t.Fatalf("report = %v, err = %v", report, err)
	}
	return *report
}

func TestComponentsKeepAValueAChartPutInALabelOutOfTheReport(t *testing.T) {
	t.Parallel()
	ch := &chart.Chart{
		Metadata:  &chart.Metadata{APIVersion: "v2", Name: "parts", Version: "0.1.0"},
		Templates: []*common.File{{Name: "templates/a.yaml", Data: []byte(labelledDoc("app: web, note: {{ .Values.note }}"))}},
	}
	rendered, err := helmcore.RenderChart(context.Background(), ch, map[string]any{"note": "hunter2"}, nodeCtx("x", "in-memory"),
		helmcore.NewHermeticValuesValidator(forbidFetch(t)))
	if err != nil {
		t.Fatal(err)
	}
	report := reportOf(t, filesOf(rendered), rendercore.RenderNodeInput{
		Components: selections("api", "app=api"),
		Node:       rendercore.IRNodeProjection{SensitiveRenderedKeys: map[string]string{"note": "infra.note"}},
	})
	hidden := redact.Placeholder()
	want := []string{`Deployment "web" with pod labels app=` + hidden + `, note=` + hidden}
	if !reflect.DeepEqual(report.Unassigned, want) {
		t.Fatalf("unassigned = %q", report.Unassigned)
	}
}

func TestComponentsWithholdEveryLabelValueWhereAnythingIsSensitive(t *testing.T) {
	t.Parallel()
	hidden := redact.Placeholder()
	for name, mark := range map[string]func(*rendercore.RenderNodeInput){
		"the values as a whole": func(in *rendercore.RenderNodeInput) { in.Node.SensitiveValues = true },
		"a rendered key": func(in *rendercore.RenderNodeInput) {
			in.Node.SensitiveRenderedKeys = map[string]string{"note": "infra.note"}
		},
		"the workload": func(in *rendercore.RenderNodeInput) {
			in.WorkloadProjection = &rendercore.WorkloadProjection{SensitiveWorkload: true}
		},
		"an artifact entry": func(in *rendercore.RenderNodeInput) {
			in.ArtifactsProjection = &rendercore.ArtifactsProjection{Entries: []rendercore.ArtifactProjectionEntry{
				{Name: "plain.yaml"}, {Name: "marked.yaml", SensitiveContent: true},
			}}
		},
		"a selection": func(in *rendercore.RenderNodeInput) { in.Components[0].Sensitive = true },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			// The first selection names no label any row's sentence carries, so a
			// marked selection withholds no key.
			in := rendercore.RenderNodeInput{Components: selections("none", "absent=1", "one", "app=web", "two", "app=web")}
			mark(&in)
			shared := reportOf(t, renderedFiles(t, "y", labelledDoc("app: web, note: hunter2")), in)
			want := []string{`Deployment "web" in namespace "y", matched by components "one", "two", with pod labels app=` + hidden + `, note=` + hidden}
			if !reflect.DeepEqual(shared.Shared, want) {
				t.Errorf("shared = %q", shared.Shared)
			}
			in.Components = in.Components[:1]
			unassigned := reportOf(t, renderedFiles(t, "y", labelledDoc("app: web, note: hunter2")), in)
			want = []string{`Deployment "web" in namespace "y" with pod labels app=` + hidden + `, note=` + hidden}
			if !reflect.DeepEqual(unassigned.Unassigned, want) {
				t.Errorf("unassigned = %q", unassigned.Unassigned)
			}
		})
	}
}

func TestComponentsWithholdALabelKeyOnlyASensitiveSelectorNames(t *testing.T) {
	t.Parallel()
	hidden := redact.Placeholder()
	components := selections("secret", "hunter2=x,app=web", "plain", "app=api")
	components[0].Sensitive = true
	report := reportOf(t, renderedFiles(t, "", labelledDoc("app: web, hunter2: y")), rendercore.RenderNodeInput{Components: components})
	want := []string{`Deployment "web" with pod labels app=` + hidden + `, ` + hidden + `=` + hidden}
	if !reflect.DeepEqual(report.Unassigned, want) {
		t.Fatalf("unassigned = %q", report.Unassigned)
	}
}

func TestComponentsQuoteEveryLabelWhereNothingIsSensitive(t *testing.T) {
	t.Parallel()
	report := reportOf(t, renderedFiles(t, "", labelledDoc("app: web, note: hunter2")), rendercore.RenderNodeInput{
		Components:          selections("api", "app=api"),
		WorkloadProjection:  &rendercore.WorkloadProjection{},
		ArtifactsProjection: &rendercore.ArtifactsProjection{Entries: []rendercore.ArtifactProjectionEntry{{Name: "plain.yaml"}}},
		Node:                rendercore.IRNodeProjection{SensitiveRenderedKeys: map[string]string{}},
	})
	want := []string{`Deployment "web" with pod labels app=web, note=hunter2`}
	if !reflect.DeepEqual(report.Unassigned, want) {
		t.Fatalf("unassigned = %q", report.Unassigned)
	}
}

func TestComponentsKeepAServiceSpanningTwoForTheWholeNode(t *testing.T) {
	t.Parallel()
	files := renderedFiles(t, "",
		workloadDoc("apps/v1", "Deployment", "web", "web"),
		workloadDoc("apps/v1", "Deployment", "worker", "worker"),
		serviceDoc("both", "tier: back"),
		serviceDoc("nothing", "app: absent"),
	)
	facts, _ := sorted(t, files, selections("web", "app=web", "worker", "app=worker"))
	whole := factOf(t, facts, "", "service_selectors")
	if !strings.Contains(whole, `"name":"both"`) || !strings.Contains(whole, `"name":"nothing"`) {
		t.Errorf("whole service_selectors = %s", whole)
	}
	for _, c := range []string{"web", "worker"} {
		if got := factOf(t, facts, c, "service_selectors"); got != "[]" {
			t.Errorf("%s service_selectors = %s", c, got)
		}
	}
}

func TestComponentsRefuseASelectorThatDoesNotParse(t *testing.T) {
	t.Parallel()
	_, _, _, err := helmcore.ReportEmittedByComponent(partsFiles(t), "default", rendercore.RenderNodeInput{Components: selections("api", "app in hidden")})
	if err == nil || !strings.Contains(err.Error(), `component "api"`) || strings.Contains(err.Error(), "hidden") {
		t.Fatalf("err = %v", err)
	}
}

// writingNamespace writes a namespace into a document's metadata.
func writingNamespace(doc, namespace string) string {
	return strings.Replace(doc, "metadata:\n", "metadata:\n  namespace: "+namespace+"\n", 1)
}

func TestComponentsMatchAServiceByTheNamespaceEachResourceLandsIn(t *testing.T) {
	t.Parallel()
	// The chart writes the fallback namespace on the Service and none on the
	// Deployment, so both land in it.
	files := renderedFiles(t, "",
		workloadDoc("apps/v1", "Deployment", "web", "web"),
		writingNamespace(serviceDoc("web", "app: web"), "default"),
	)
	facts, _ := sorted(t, files, selections("web", "app=web"))
	if got := factOf(t, facts, "web", "service_selectors"); !strings.Contains(got, `"name":"web"`) {
		t.Errorf("web service_selectors = %s", got)
	}
}

func TestComponentsKeepAServiceOfAnotherNamespaceForTheWholeNode(t *testing.T) {
	t.Parallel()
	files := renderedFiles(t, "",
		writingNamespace(workloadDoc("apps/v1", "Deployment", "web", "web"), "apps"),
		writingNamespace(serviceDoc("elsewhere", "app: web"), "edge"),
		serviceDoc("unwritten", "app: web"),
	)
	facts, report := sorted(t, files, selections("web", "app=web"))
	if got := factOf(t, facts, "web", "service_selectors"); got != "[]" {
		t.Errorf("web service_selectors = %s", got)
	}
	assertReport(t, report, rendercore.ComponentReport{Matched: []int{1}, Unassigned: []string{}, Shared: []string{}})
}

// partDoc is a workload whose selector is matchLabels, left out where that is
// "none", and whose pod template carries podLabels.
func partDoc(apiVersion, kind, name, matchLabels, podLabels string) string {
	selector := "  selector:\n    matchLabels: {" + matchLabels + "}\n"
	if matchLabels == "none" {
		selector = ""
	}
	return "apiVersion: " + apiVersion + "\nkind: " + kind + "\nmetadata:\n  name: " + name + "\nspec:\n" + selector +
		"  template:\n    metadata:\n      labels: {" + podLabels + "}\n    spec:\n      containers: []\n"
}

func deploymentDoc(name, matchLabels, podLabels string) string {
	return partDoc("apps/v1", "Deployment", name, matchLabels, podLabels)
}

func TestComponentsNameTheOtherWorkloadsAControllerSelectorPicks(t *testing.T) {
	t.Parallel()
	api := deploymentDoc("api", "app: suite", "app: suite, part: api")
	sandbox := deploymentDoc("sandbox", "app: suite", "app: suite, part: sandbox")
	listed := "apiVersion: v1\nkind: List\nitems:\n  - " +
		strings.ReplaceAll(strings.TrimSuffix(writingNamespace(deploymentDoc("inner", "none", "app: suite, part: sandbox"), "default"), "\n"), "\n", "\n    ") + "\n"
	const alone = `[{"kind":"Deployment","name":"api","match_labels":{"app":"suite"}}]`
	selecting := func(matchLabels, others string) string {
		return `[{"kind":"Deployment","name":"api","match_labels":` + matchLabels + `,"also_selects":[` + others + `]}]`
	}
	const other = `{"component":"sandbox","kind":"Deployment","name":"sandbox"}`
	components := selections("api", "part=api", "sandbox", "part=sandbox")

	for name, tc := range map[string]struct {
		docs       []string
		components []rendercore.ComponentSelection
		want       string
	}{
		"a selector two components share": {
			docs: []string{api, sandbox}, want: selecting(`{"app":"suite"}`, other),
		},
		"an unlisted kind and an item of a list, in document order": {
			docs: []string{
				partDoc("argoproj.io/v1alpha1", "Rollout", "canary", "none", "app: suite, part: sandbox"),
				api, listed, sandbox,
			},
			want: selecting(`{"app":"suite"}`, other+`,{"component":"sandbox","kind":"Deployment","name":"inner","namespace":"default"},`+
				`{"component":"sandbox","kind":"Rollout","name":"canary"}`),
		},
		"a selector that tells the parts apart": {
			docs: []string{deploymentDoc("api", "part: api", "app: suite, part: api"), sandbox},
			want: `[{"kind":"Deployment","name":"api","match_labels":{"part":"api"}}]`,
		},
		"another workload of the same component": {
			docs: []string{api, deploymentDoc("twin", "none", "app: suite, part: api")},
			want: alone[:len(alone)-1] + `,{"kind":"Deployment","name":"twin"}]`,
		},
		"another namespace": {
			docs: []string{api, writingNamespace(sandbox, "elsewhere")}, want: alone,
		},
		"a workload matched by no component": {
			docs: []string{api, deploymentDoc("stray", "none", "app: suite")}, want: alone,
		},
		"a pod template with no labels": {
			docs:       []string{api, deploymentDoc("bare", "none", "")},
			components: selections("api", "part=api", "sandbox", "!part"),
			want:       alone,
		},
		"empty match_labels selects every pod": {
			docs:       []string{deploymentDoc("api", "", "part: api"), deploymentDoc("bare", "none", "")},
			components: selections("api", "part=api", "sandbox", "!part"),
			want:       selecting(`{}`, `{"component":"sandbox","kind":"Deployment","name":"bare"}`),
		},
		"no match_labels": {
			docs: []string{deploymentDoc("api", "none", "app: suite, part: api"), sandbox},
			want: `[{"kind":"Deployment","name":"api"}]`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if tc.components == nil {
				tc.components = components
			}
			facts, _ := sorted(t, renderedFiles(t, "", tc.docs...), tc.components)
			if got := factOf(t, facts, "api", "controller_selectors"); got != tc.want {
				t.Errorf("api controller_selectors = %s, want %s", got, tc.want)
			}
			if got := factOf(t, facts, "", "controller_selectors"); strings.Contains(got, "also_selects") {
				t.Errorf("the whole node's controller_selectors = %s", got)
			}
		})
	}
}
