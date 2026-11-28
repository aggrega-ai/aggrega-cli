// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package tfimport

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/plugins/internal/cloudimport"
	"github.com/aggrega-ai/aggrega-pdk/go/pkg/aggrega"
)

// expanded reads files as graphOf does, the root module in the imported
// directory, failing t on what the read reports, and returns the graph with
// its repetitions expanded as the core expands them, the labels keyLabels
// gives the graph read, and what expanding reports.
func expanded(t *testing.T, files []file) (*cloudimport.Graph, map[string]string, []aggrega.Diagnostic) {
	t.Helper()
	g, diags := graphOf(t, files, ".")
	noDiagnostics(t, diags)
	labels := keyLabels(g)
	return g, labels, cloudimport.Expand(g)
}

// repeatOfNode returns the repetition of the node of g of the ID id, failing
// t where it has none.
func repeatOfNode(t *testing.T, g *cloudimport.Graph, id string) *cloudimport.Repetition {
	t.Helper()
	r := nodeOf(t, g, id).Repeat
	if r == nil {
		t.Fatalf("%s does not repeat", id)
	}
	return r
}

// notExpanded fails t unless diags is one repetition-not-expanded warning
// naming id, and g holds the node id once, no instance of it.
func notExpanded(t *testing.T, g *cloudimport.Graph, diags []aggrega.Diagnostic, id string) {
	t.Helper()
	naming(t, diags, cloudimport.CodeRepetitionNotExpanded, id)
	nodeOf(t, g, id)
	for _, other := range ids(g) {
		if strings.HasPrefix(other, id+"-") {
			t.Fatalf("nodes %q hold an instance of %s, want it drafted once", ids(g), id)
		}
	}
}

func TestCountLiteralExpands(t *testing.T) {
	for _, row := range []struct{ name, text string }{
		{"main.tf", "resource \"aws_sqs_queue\" \"q\" {\n  count         = 3\n  name          = \"q-${count.index}\"\n" +
			"  delay_seconds = count.index\n}\n"},
		{"main.tf.json", `{"resource": {"aws_sqs_queue": {"q": {"count": 3, "name": "q-${count.index}", ` +
			`"delay_seconds": "${count.index}"}}}}`},
	} {
		g, labels, diags := expanded(t, filesOf(row.name, row.text))
		noDiagnostics(t, diags)
		want := []string{"aws_sqs_queue.q-0", "aws_sqs_queue.q-1", "aws_sqs_queue.q-2"}
		if got := ids(g); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: nodes = %q, want %q", row.name, got, want)
		}
		for i, id := range want {
			n := nodeOf(t, g, id)
			if got := propValue(t, n, "name"); !reflect.DeepEqual(got, cloudimport.Text(fmt.Sprintf("q-%d", i))) {
				t.Errorf("%s: %s's name = %#v, want q-%d", row.name, id, got, i)
			}
			if got := propValue(t, n, "delay_seconds"); !reflect.DeepEqual(got, lit(fmt.Sprint(i))) {
				t.Errorf("%s: %s's delay_seconds = %#v, want %d", row.name, id, got, i)
			}
			if n.Source != row.name+":1" || n.Type != "aws_sqs_queue" || n.Repeat != nil {
				t.Errorf("%s: %s = %+v, want an aws_sqs_queue read at %s:1, repeating no more", row.name, id, n,
					row.name)
			}
			if got := labels[id]; got != fmt.Sprintf("q-%d", i) {
				t.Errorf("%s: %s is labelled %q, want q-%d", row.name, id, got, i)
			}
		}
	}
}

func TestForEachSetAndMapExpand(t *testing.T) {
	set := func(t *testing.T, g *cloudimport.Graph) {
		t.Helper()
		if got, want := ids(g), []string{"aws_sqs_queue.q-a", "aws_sqs_queue.q-b"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("nodes = %q, want %q", got, want)
		}
		for _, key := range []string{"a", "b"} {
			n := nodeOf(t, g, "aws_sqs_queue.q-"+key)
			if got := propValue(t, n, "name"); !reflect.DeepEqual(got, cloudimport.Text(key)) {
				t.Errorf("each.key of %s = %#v, want %s", n.ID, got, key)
			}
			if got := propValue(t, n, "tags"); !reflect.DeepEqual(got, cloudimport.Text(key)) {
				t.Errorf("each.value of %s = %#v, want %s", n.ID, got, key)
			}
		}
	}
	for _, row := range []struct{ name, file, text string }{
		{"a literal set of text", "main.tf", "resource \"aws_sqs_queue\" \"q\" {\n  for_each = toset([\"b\", \"a\", " +
			"\"b\"])\n  name     = each.key\n  tags     = each.value\n}\n"},
		{"a local value", "main.tf", "locals {\n  names = toset([\"b\", \"a\"])\n  queues = local.names\n}\n\n" +
			"resource \"aws_sqs_queue\" \"q\" {\n  for_each = local.queues\n  name     = each.key\n" +
			"  tags     = each.value\n}\n"},
		{"JSON", "main.tf.json", `{"resource": {"aws_sqs_queue": {"q": {"for_each": "${toset([\"b\", \"a\"])}", ` +
			`"name": "${each.key}", "tags": "${each.value}"}}}}`},
	} {
		t.Run(row.name, func(t *testing.T) {
			g, _, diags := expanded(t, filesOf(row.file, row.text))
			noDiagnostics(t, diags)
			set(t, g)
		})
	}
	for _, row := range []struct{ name, file, text string }{
		{"a literal map", "main.tf", "resource \"aws_sqs_queue\" \"q\" {\n  for_each = {\n    slow = { delay = 90 }\n" +
			"    fast = { delay = 0 }\n  }\n  name          = each.key\n  delay_seconds = each.value.delay\n}\n"},
		{"JSON", "main.tf.json", `{"resource": {"aws_sqs_queue": {"q": {"for_each": {"slow": {"delay": 90}, ` +
			`"fast": {"delay": 0}}, "name": "${each.key}", "delay_seconds": "${each.value.delay}"}}}}`},
	} {
		t.Run(row.name, func(t *testing.T) {
			g, labels, diags := expanded(t, filesOf(row.file, row.text))
			noDiagnostics(t, diags)
			if got, want := ids(g), []string{"aws_sqs_queue.q-fast", "aws_sqs_queue.q-slow"}; !reflect.DeepEqual(got, want) {
				t.Fatalf("nodes = %q, want the keys in lexical order, %q", got, want)
			}
			for key, delay := range map[string]string{"fast": "0", "slow": "90"} {
				n := nodeOf(t, g, "aws_sqs_queue.q-"+key)
				if got := propValue(t, n, "name"); !reflect.DeepEqual(got, cloudimport.Text(key)) {
					t.Errorf("each.key of %s = %#v, want %s", n.ID, got, key)
				}
				if got := propValue(t, n, "delay_seconds"); !reflect.DeepEqual(got, lit(delay)) {
					t.Errorf("each.value.delay of %s = %#v, want %s", n.ID, got, delay)
				}
				if got := labels[n.ID]; got != "q-"+key {
					t.Errorf("%s is labelled %q, want q-%s", n.ID, got, key)
				}
			}
		})
	}
}

func TestCountFromVariableDraftedOnce(t *testing.T) {
	for _, repeat := range []string{"count = var.n", "for_each = var.queues"} {
		g, _, diags := expanded(t, filesOf("main.tf", "variable \"n\" {\n  default = 2\n}\n\nvariable \"queues\" {\n"+
			"  default = { a = 1 }\n}\n\nresource \"aws_sqs_queue\" \"q\" {\n  "+repeat+"\n  name = \"q\"\n}\n"))
		notExpanded(t, g, diags, "aws_sqs_queue.q")
		if got := propValue(t, nodeOf(t, g, "aws_sqs_queue.q"), "name"); !reflect.DeepEqual(got, cloudimport.Text("q")) {
			t.Errorf("%s: name = %#v, want q", repeat, got)
		}
	}
}

func TestCountPastTheBudgetDraftedOnce(t *testing.T) {
	t.Run("one count", func(t *testing.T) {
		g, _, diags := expanded(t, filesOf("main.tf", fmt.Sprintf("resource \"aws_sqs_queue\" \"q\" {\n  count = %d\n}\n",
			cloudimport.MaxExpansion+1)))
		notExpanded(t, g, diags, "aws_sqs_queue.q")
	})
	t.Run("across the read", func(t *testing.T) {
		// The first queue's instances spend all but ten of the read's
		// budget, which the second's eleven pass.
		g, _, diags := expanded(t, filesOf("main.tf", fmt.Sprintf("resource \"aws_sqs_queue\" \"a\" {\n  count = %d\n}\n\n"+
			"resource \"aws_sqs_queue\" \"b\" {\n  for_each = toset([%s])\n}\n", cloudimport.MaxExpansion-10,
			quotedKeys(11))))
		notExpanded(t, g, diags, "aws_sqs_queue.b")
		if got := len(g.Nodes); got != cloudimport.MaxExpansion-10+1 {
			t.Fatalf("%d nodes, want each instance of a and b once", got)
		}
	})
}

// quotedKeys returns n distinct keys, each quoted, joined by commas.
func quotedKeys(n int) string {
	keys := make([]string, n)
	for i := range keys {
		keys[i] = fmt.Sprintf("%q", fmt.Sprintf("k%d", i))
	}
	return strings.Join(keys, ", ")
}

func TestConditionalCountIsActive(t *testing.T) {
	variables := "variable \"enabled\" {\n  type = bool\n}\n\nvariable \"name\" {\n  type = string\n}\n\n"
	for _, count := range []string{"var.enabled ? 1 : 0", "(var.enabled ? 1 : 0)", "\"${var.enabled ? 1 : 0}\""} {
		g, labels, diags := expanded(t, filesOf("main.tf", variables+"resource \"aws_sqs_queue\" \"q\" {\n  count = "+
			count+"\n  name  = \"q-${count.index}\"\n}\n"))
		noDiagnostics(t, diags)
		if got, want := ids(g), []string{"aws_sqs_queue.q-0"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: nodes = %q, want %q", count, got, want)
		}
		n := nodeOf(t, g, "aws_sqs_queue.q-0")
		if !reflect.DeepEqual(n.Condition, cloudimport.Param{Name: "enabled"}) {
			t.Errorf("%s: condition = %#v, want the parameter enabled", count, n.Condition)
		}
		if got := propValue(t, n, "name"); !reflect.DeepEqual(got, cloudimport.Text("q-0")) {
			t.Errorf("%s: name = %#v, want q-0", count, got)
		}
		if got := labels[n.ID]; got != "q-0" {
			t.Errorf("%s: labelled %q, want q-0", count, got)
		}
	}
	g, _, diags := expanded(t, filesOf("main.tf.json", `{"variable": {"enabled": {"type": "bool"}}, "resource": `+
		`{"aws_sqs_queue": {"q": {"count": "${var.enabled ? 1 : 0}"}}}}`))
	noDiagnostics(t, diags)
	if n := nodeOf(t, g, "aws_sqs_queue.q-0"); !reflect.DeepEqual(n.Condition, cloudimport.Param{Name: "enabled"}) {
		t.Errorf("JSON: condition = %#v, want the parameter enabled", n.Condition)
	}
	for _, count := range []string{
		"var.name ? 1 : 0",
		"var.enabled ? 2 : 0",
		"var.enabled ? 0 : 1",
		"var.name != \"\" ? 1 : 0",
		"!var.enabled ? 1 : 0",
	} {
		g, _, diags := expanded(t, filesOf("main.tf", variables+"resource \"aws_sqs_queue\" \"q\" {\n  count = "+count+
			"\n}\n"))
		notExpanded(t, g, diags, "aws_sqs_queue.q")
		if c := nodeOf(t, g, "aws_sqs_queue.q").Condition; c != nil {
			t.Errorf("%s: condition = %#v, want none", count, c)
		}
	}
}

func TestCountZeroDraftsNone(t *testing.T) {
	for _, row := range []struct{ by, repeat string }{
		{"count", "count = 0"},
		{"for_each", "for_each = {}"},
		{"for_each", "for_each = toset([])"},
	} {
		g, diags := graphOf(t, filesOf("main.tf", "resource \"aws_sns_topic\" \"t\" {}\n\n"+
			"resource \"aws_sqs_queue\" \"q\" {\n  "+row.repeat+"\n  name = \"q\"\n}\n"), ".")
		noDiagnostics(t, diags)
		r := repeatOfNode(t, g, "aws_sqs_queue.q")
		if r.Keys == nil || len(r.Keys) != 0 {
			t.Fatalf("%s: keys = %#v, want none, stated literally", row.repeat, r.Keys)
		}
		note := "The resource aws_sqs_queue.q at main.tf:3 repeats over no key, its " + row.by + " deploying no " +
			"instance, so nothing is drafted for it."
		if !reflect.DeepEqual(g.Notes, []string{note}) {
			t.Errorf("%s: notes = %q, want %q", row.repeat, g.Notes, note)
		}
		naming(t, cloudimport.Expand(g), cloudimport.CodeResourceNotCarried, "aws_sqs_queue.q")
		if got, want := ids(g), []string{"aws_sns_topic.t"}; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: nodes = %q, want %q", row.repeat, got, want)
		}
	}
}

func TestIndexedReferenceSelectsTheInstance(t *testing.T) {
	g, _, diags := expanded(t, fixture(t, "lower/index"))
	noDiagnostics(t, diags)
	for _, id := range []string{"aws_sqs_queue.q-a", "aws_sqs_queue.q-b", "aws_sqs_queue.main-0", "aws_sqs_queue.main-1",
		"aws_sqs_queue.dlq-0", "aws_sqs_queue.dlq-1"} {
		nodeOf(t, g, id)
	}
	outputs := map[string]cloudimport.Value{}
	for _, o := range g.Outputs {
		outputs[o.Name] = o.Value
	}
	if want := (cloudimport.Ref{Node: "aws_sqs_queue.q-a", Attr: []string{"arn"}}); !reflect.DeepEqual(outputs["a_arn"], want) {
		t.Errorf("aws_sqs_queue.q[\"a\"].arn reads %#v, want %#v", outputs["a_arn"], want)
	}
	for _, i := range []string{"0", "1"} {
		dlq := "aws_sqs_queue.dlq-" + i
		edges := slices.DeleteFunc(cloudimport.Edges(g), func(e cloudimport.Edge) bool { return e.From != dlq })
		want := []cloudimport.Edge{{From: dlq, To: "aws_sqs_queue.main-" + i, Kind: cloudimport.EdgeRef,
			Path: []string{"redrive_policy", "deadLetterTargetArn"}, Attr: []string{"arn"}}}
		if !reflect.DeepEqual(edges, want) {
			t.Errorf("%s reads %+v, want the sibling of its own index, %+v", dlq, edges, want)
		}
	}
}

// TestRepeatedInstanceNamedLikeADeclaredResourceTerraform reads a count and
// a for_each beside a resource declared under the name an instance of theirs
// would take, and a topic reading that instance by its key: the declared
// resource keeps its ID, the instance takes one of its own, and the topic,
// whose reference names the declared resource's ID, reads that resource, of
// which expanding warns reference-not-wired once, naming the instance and the
// declared resource, each by its ID and where the configuration writes it.
func TestRepeatedInstanceNamedLikeADeclaredResourceTerraform(t *testing.T) {
	for _, row := range []struct{ name, repeat, key, other string }{
		{"count", "count = 2", "1", "0"},
		{"for_each", "for_each = toset([\"a\", \"b\"])", "a", "b"},
	} {
		t.Run(row.name, func(t *testing.T) {
			index := row.key
			if row.name == "for_each" {
				index = `"` + row.key + `"`
			}
			g, _, diags := expanded(t, filesOf("main.tf", "resource \"aws_sqs_queue\" \"q\" {\n  "+row.repeat+"\n}\n\n"+
				"resource \"aws_sqs_queue\" \"q-"+row.key+"\" {\n  name = \"declared\"\n}\n\n"+
				"resource \"aws_sns_topic\" \"t\" {\n  name = aws_sqs_queue.q["+index+"].arn\n}\n"))
			declared, instance := "aws_sqs_queue.q-"+row.key, "aws_sqs_queue.q-"+row.key+"-2"
			want := []string{"aws_sns_topic.t", declared, instance, "aws_sqs_queue.q-" + row.other}
			slices.Sort(want)
			if got := ids(g); !reflect.DeepEqual(got, want) {
				t.Fatalf("nodes = %q, want %q", got, want)
			}
			if got := propValue(t, nodeOf(t, g, declared), "name"); !reflect.DeepEqual(got, cloudimport.Text("declared")) {
				t.Errorf("%s's name = %#v, want the declared resource's", declared, got)
			}
			ref := cloudimport.Ref{Node: declared, Attr: []string{"arn"}}
			if got := propValue(t, nodeOf(t, g, "aws_sns_topic.t"), "name"); !reflect.DeepEqual(got, ref) {
				t.Errorf("the topic reads %#v, want %#v", got, ref)
			}
			naming(t, diags, cloudimport.CodeReferenceNotWired, "the instance of aws_sqs_queue.q ",
				" as "+instance+" (main.tf:1)", declared+" (main.tf:5) takes "+declared+" ",
				"reads "+declared+" in its place")
			if diags[0].SourceRef != "main.tf:1" {
				t.Errorf("source ref = %q, want main.tf:1", diags[0].SourceRef)
			}
		})
	}
}

// queueModule is a local module of a queue named by its variable name, its
// delay its variable delay, and its URL its output url.
const queueModule = "variable \"name\" {}\n\nvariable \"delay\" {\n  default = 0\n}\n\n" +
	"resource \"aws_sqs_queue\" \"this\" {\n  name          = var.name\n  delay_seconds = var.delay\n}\n\n" +
	"output \"url\" {\n  value = aws_sqs_queue.this.url\n}\n"

func TestLocalModuleCallRepetitionExpands(t *testing.T) {
	url := func(instance string) cloudimport.Ref {
		return cloudimport.Ref{Node: "module." + instance + ".aws_sqs_queue.this", Attr: []string{"url"}}
	}
	for _, row := range []struct {
		name, call, read string
		keys             []string
		names            []cloudimport.Value
		delays           []cloudimport.Value
		reads            string
	}{
		{"count", "count = 2\n  name  = \"q-${count.index}\"\n  delay = count.index", "module.q[1].url",
			[]string{"0", "1"}, []cloudimport.Value{cloudimport.Text("q-0"), cloudimport.Text("q-1")},
			[]cloudimport.Value{lit("0"), lit("1")}, "q-1"},
		{"a map", "for_each = {\n    slow = 90\n    fast = 0\n  }\n  name  = each.key\n  delay = each.value",
			`module.q["slow"].url`, []string{"fast", "slow"},
			[]cloudimport.Value{cloudimport.Text("fast"), cloudimport.Text("slow")},
			[]cloudimport.Value{lit("0"), lit("90")}, "q-slow"},
		{"a set", "for_each = toset([\"b\", \"a\"])\n  name  = each.value", `module.q["a"].url`, []string{"a", "b"},
			[]cloudimport.Value{cloudimport.Text("a"), cloudimport.Text("b")},
			[]cloudimport.Value{lit("0"), lit("0")}, "q-a"},
	} {
		t.Run(row.name, func(t *testing.T) {
			g, diags := graphOf(t, filesOf(
				"main.tf", "module \"q\" {\n  source = \"./q\"\n  "+row.call+"\n}\n\nresource \"aws_sns_topic\" \"t\" {\n"+
					"  name       = "+row.read+"\n  depends_on = [module.q]\n}\n\n"+
					"resource \"aws_sns_topic\" \"u\" {\n  depends_on = ["+strings.TrimSuffix(row.read, ".url")+"]\n}\n",
				"q/main.tf", queueModule,
			), ".")
			noDiagnostics(t, diags)
			want := []string{"aws_sns_topic.t", "aws_sns_topic.u"}
			var instances []string
			for _, key := range row.keys {
				instances = append(instances, "module.q-"+key+".aws_sqs_queue.this")
			}
			if got := ids(g); !reflect.DeepEqual(got, append(want, instances...)) {
				t.Fatalf("nodes = %q, want %q", got, append(want, instances...))
			}
			for i, id := range instances {
				n := nodeOf(t, g, id)
				if got := propValue(t, n, "name"); !reflect.DeepEqual(got, row.names[i]) {
					t.Errorf("%s's name = %#v, want %#v", id, got, row.names[i])
				}
				if got := propValue(t, n, "delay_seconds"); !reflect.DeepEqual(got, row.delays[i]) {
					t.Errorf("%s's delay_seconds = %#v, want %#v", id, got, row.delays[i])
				}
			}
			topic := nodeOf(t, g, "aws_sns_topic.t")
			if got := propValue(t, topic, "name"); !reflect.DeepEqual(got, url(row.reads)) {
				t.Errorf("%s reads %#v, want that instance's output, %#v", row.read, got, url(row.reads))
			}
			if !reflect.DeepEqual(topic.DependsOn, instances) {
				t.Errorf("depends_on = [module.q] names %q, want every instance's queue, %q", topic.DependsOn, instances)
			}
			if got, want := nodeOf(t, g, "aws_sns_topic.u").DependsOn, []string{"module." + row.reads +
				".aws_sqs_queue.this"}; !reflect.DeepEqual(got, want) {
				t.Errorf("a dependency on one instance names %q, want %q", got, want)
			}
		})
	}
	t.Run("a variable's condition", func(t *testing.T) {
		g, diags := graphOf(t, filesOf(
			"main.tf", "variable \"enabled\" {\n  type = bool\n}\n\nmodule \"q\" {\n  source = \"./q\"\n"+
				"  count  = var.enabled ? 1 : 0\n  name   = \"q\"\n}\n",
			"q/main.tf", queueModule,
		), ".")
		naming(t, diags, cloudimport.CodeRepetitionNotExpanded, "module.q at main.tf:5", "read once", "no active")
		if got, want := ids(g), []string{"module.q.aws_sqs_queue.this"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("nodes = %q, want the module read once, %q", got, want)
		}
		if c := nodeOf(t, g, "module.q.aws_sqs_queue.this").Condition; c != nil {
			t.Errorf("condition = %#v, want none", c)
		}
	})
	t.Run("past the budget", func(t *testing.T) {
		g, diags := graphOf(t, filesOf(
			"main.tf", fmt.Sprintf("module \"q\" {\n  source = \"./q\"\n  count  = %d\n  name   = \"q\"\n}\n",
				cloudimport.MaxExpansion+1),
			"q/main.tf", queueModule,
		), ".")
		naming(t, diags, cloudimport.CodeRepetitionNotExpanded, "module.q at main.tf:1", "read once")
		if got, want := ids(g), []string{"module.q.aws_sqs_queue.this"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("nodes = %q, want the module read once, %q", got, want)
		}
	})
	t.Run("past the nested bound", func(t *testing.T) {
		// Each instance of a module of a hundred resources costs a hundred:
		// a hundred and one of them pass the bound, which one fits under.
		g, diags := graphOf(t, filesOf(
			"main.tf", "module \"w\" {\n  source = \"./wide\"\n  count  = 101\n}\n",
			"wide/main.tf", repeated(100, "r", ""),
		), ".")
		naming(t, diags, cloudimport.CodeRepetitionNotExpanded, "module.w at main.tf:1", "over 101 keys",
			fmt.Sprint(cloudimport.MaxNestedResources), "read once")
		if len(g.Nodes) != 100 || !strings.HasPrefix(g.Nodes[0].ID, "module.w.") {
			t.Fatalf("%d nodes, first %s; want the module's hundred resources once", len(g.Nodes), g.Nodes[0].ID)
		}
	})
	t.Run("the budget across the instances", func(t *testing.T) {
		// Two instances spend two expansions; the first's queues spend all
		// but one of the rest, which the second's pass.
		g, diags := graphOf(t, filesOf(
			"main.tf", "module \"q\" {\n  source = \"./q\"\n  count  = 2\n}\n",
			"q/main.tf", fmt.Sprintf("resource \"aws_sqs_queue\" \"this\" {\n  count = %d\n}\n",
				(cloudimport.MaxExpansion-2)/2+1),
		), ".")
		noDiagnostics(t, diags)
		if r := repeatOfNode(t, g, "module.q-0.aws_sqs_queue.this"); len(r.Keys) != (cloudimport.MaxExpansion-2)/2+1 {
			t.Errorf("the first instance's queue deploys %d instances, want each of its count", len(r.Keys))
		}
		notExpanded(t, g, cloudimport.Expand(g), "module.q-1.aws_sqs_queue.this")
	})
}
