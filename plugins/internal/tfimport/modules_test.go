// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package tfimport

import (
	"fmt"
	"path"
	"reflect"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/plugins/internal/cloudimport"
	"github.com/aggrega-ai/aggrega-pdk/go/pkg/aggrega"
)

// filesOf returns the files named and written by pairs, a name followed by
// its text, in the order given.
func filesOf(pairs ...string) []file {
	var out []file
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, file{Name: pairs[i], Bytes: []byte(pairs[i+1])})
	}
	return out
}

// graphOf reads files as an import of the root module in the directory root
// reads them — every directory holding configuration, the root module's
// variables and variable files, its record of the installed modules and its
// providers with its dependency lock file, failing t on what any of these
// reads reports — and returns the graph buildGraph reads from them, with what
// it reports.
func graphOf(t *testing.T, files []file, root string) (*cloudimport.Graph, []aggrega.Diagnostic) {
	t.Helper()
	dirs := map[string]*config{}
	for _, u := range units(files) {
		dir := path.Clean(u.Path)
		cfg, diags := readDir(dir, files)
		if len(diags) != 0 || cfg == nil {
			t.Fatalf("readDir(%s) = %v, %+v", dir, cfg != nil, diags)
		}
		dirs[dir] = cfg
	}
	top := dirs[root]
	if top == nil {
		t.Fatalf("no configuration in %s", root)
	}
	vars, diags := readParams(top, files, hostParse)
	noDiagnostics(t, diags)
	installed, diags := readInstalled(root, files, hostParse)
	noDiagnostics(t, diags)
	provs, diags := readProviders(top, lockOf(root, files), hostParse)
	noDiagnostics(t, diags)
	return buildGraph(top, dirs, installed, vars, provs)
}

// fixtureGraph reads testdata/modules/<dir> as graphOf does, the root module
// in its directory root.
func fixtureGraph(t *testing.T, dir, root string) (*cloudimport.Graph, []aggrega.Diagnostic) {
	t.Helper()
	return graphOf(t, fixture(t, "modules/"+dir), root)
}

// ids returns the IDs of g's nodes, in order.
func ids(g *cloudimport.Graph) []string {
	out := []string{}
	for _, n := range g.Nodes {
		out = append(out, n.ID)
	}
	return out
}

// nodeOf returns the node of g of the ID id.
func nodeOf(t *testing.T, g *cloudimport.Graph, id string) *cloudimport.Node {
	t.Helper()
	for _, n := range g.Nodes {
		if n.ID == id {
			return n
		}
	}
	t.Fatalf("no node %s among %q", id, ids(g))
	return nil
}

// propValue returns the value of the top-level property name of n's body.
func propValue(t *testing.T, n *cloudimport.Node, name string) cloudimport.Value {
	t.Helper()
	for _, p := range n.Body {
		if p.Name == name {
			return p.Value
		}
	}
	t.Fatalf("%s holds no property %s: %+v", n.ID, name, n.Body)
	return nil
}

// naming fails t unless diags is one diagnostic of code, with the severity
// the vocabulary gives it, naming each of names, and returns its message.
func naming(t *testing.T, diags []aggrega.Diagnostic, code cloudimport.Code, names ...string) string {
	t.Helper()
	d := onlyCode(t, diags, code)
	for _, name := range names {
		if !strings.Contains(d.Message, name) {
			t.Fatalf("message %q does not name %s", d.Message, name)
		}
	}
	return d.Message
}

func TestKeysFromNameLabels(t *testing.T) {
	g := &cloudimport.Graph{Nodes: []*cloudimport.Node{
		{ID: "aws_db_instance.main", Type: "aws_db_instance", Form: cloudimport.FormRaw},
		{ID: "aws_db_instance.orders", Type: "aws_db_instance", Form: cloudimport.FormRaw},
		{ID: "aws_ecs_service.main", Type: "aws_ecs_service", Form: cloudimport.FormRaw},
		{ID: "aws_sqs_queue.q", Type: "aws_sqs_queue", Form: cloudimport.FormRaw,
			Repeat: &cloudimport.Repetition{Keys: []string{"a", "b"}}},
		{ID: "data.aws_vpc.network", Type: "aws_vpc", Form: cloudimport.FormRaw, Existing: true},
		{ID: "module.app.module.rds", Type: "terraform-aws-modules/rds/aws", Form: cloudimport.FormModule},
		{ID: "module.db.aws_db_instance.this", Type: "aws_db_instance", Form: cloudimport.FormRaw},
	}}
	labels := keyLabels(g)
	for id, want := range map[string]string{
		"aws_db_instance.orders":         "orders",
		"module.db.aws_db_instance.this": "db-this",
		"aws_sqs_queue.q-a":              "q-a",
		"aws_sqs_queue.q-b":              "q-b",
		"aws_db_instance.main":           "db-instance-main",
		"aws_ecs_service.main":           "ecs-service-main",
		"data.aws_vpc.network":           "network",
		"module.app.module.rds":          "app-rds",
	} {
		if got := labels[id]; got != want {
			t.Errorf("label of %s = %q, want %q", id, got, want)
		}
	}
	if diags := cloudimport.Expand(g); len(diags) != 0 {
		t.Fatalf("Expand reports %+v", diags)
	}
	format := cloudimport.Format{Key: func(id string) string { return labels[id] }}
	want := []string{"db-instance-main", "orders", "ecs-service-main", "q-a", "q-b", "network", "app-rds", "db-this"}
	if got := format.Keys(g.Nodes); !reflect.DeepEqual(got, want) {
		t.Fatalf("keys of %q = %q, want %q", ids(g), got, want)
	}
}

func TestKeysFromNameLabelsSharedByAnInstance(t *testing.T) {
	g := &cloudimport.Graph{Nodes: []*cloudimport.Node{
		{ID: "aws_sns_topic.q-a", Type: "aws_sns_topic", Form: cloudimport.FormRaw},
		{ID: "aws_sqs_queue.q", Type: "aws_sqs_queue", Form: cloudimport.FormRaw,
			Repeat: &cloudimport.Repetition{Keys: []string{"a", "b"}}},
		{ID: "module.main", Type: "terraform-aws-modules/rds/aws", Form: cloudimport.FormModule},
		{ID: "aws_db_instance.main", Type: "aws_db_instance", Form: cloudimport.FormRaw},
	}}
	want := map[string]string{
		"aws_sns_topic.q-a":    "sns-topic-q-a",
		"aws_sqs_queue.q":      "sqs-queue-q",
		"aws_sqs_queue.q-a":    "sqs-queue-q-a",
		"aws_sqs_queue.q-b":    "sqs-queue-q-b",
		"module.main":          "module-main",
		"aws_db_instance.main": "db-instance-main",
	}
	if got := keyLabels(g); !reflect.DeepEqual(got, want) {
		t.Fatalf("labels = %v, want %v", got, want)
	}
}

func TestLocalModuleBindsVariablesAndOutputs(t *testing.T) {
	g, diags := fixtureGraph(t, "bind", ".")
	naming(t, diags, cloudimport.CodeValueNotCarried, "variable engine", "module.db", "modules/db/")
	if got, want := ids(g), []string{"aws_sqs_queue.events", "module.db.aws_db_instance.this"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("nodes = %q, want %q", got, want)
	}
	db := nodeOf(t, g, "module.db.aws_db_instance.this")
	if db.Type != "aws_db_instance" || db.Form != cloudimport.FormRaw || db.Source != "modules/db/main.tf:14" {
		t.Errorf("node = %+v, want an aws_db_instance written at modules/db/main.tf:14", db)
	}
	identifier := cloudimport.Concat([]cloudimport.Value{cloudimport.Text("orders-"), cloudimport.Param{Name: "env"}})
	if got := propValue(t, db, "identifier"); !reflect.DeepEqual(got, identifier) {
		t.Errorf("identifier = %#v, want the argument lowered in the caller's scope, %#v", got, identifier)
	}
	if got := propValue(t, db, "allocated_storage"); !reflect.DeepEqual(got, lit("20")) {
		t.Errorf("allocated_storage = %#v, want the variable's default 20", got)
	}
	engine := left(t, "engine", propValue(t, db, "engine"))
	if want := "it reads the variable engine of module.db, which the module call sets no value of"; engine.Owed != want ||
		engine.Text != "var.engine" {
		t.Errorf("engine is left as %#v, want var.engine owing %q", engine, want)
	}
	address := cloudimport.Ref{Node: "module.db.aws_db_instance.this", Attr: []string{"address"}}
	events := nodeOf(t, g, "aws_sqs_queue.events")
	wantBody := []cloudimport.Prop{
		{Name: "name", Value: address},
		{Name: "tags", Props: []cloudimport.Prop{{Name: "port", Value: lit("5432")}}},
	}
	if !reflect.DeepEqual(events.Body, wantBody) {
		t.Errorf("body = %#v, want the module's outputs, %#v", events.Body, wantBody)
	}
	if want := []cloudimport.Output{{Name: "db_address", Value: address}}; !reflect.DeepEqual(g.Outputs, want) {
		t.Errorf("outputs = %#v, want %#v", g.Outputs, want)
	}
	if want := []cloudimport.Parameter{{Name: "env", Type: "string"}}; !reflect.DeepEqual(g.Params, want) {
		t.Errorf("parameters = %#v, want %#v", g.Params, want)
	}
	if want := []string{"main.tf", "modules/db/main.tf"}; !reflect.DeepEqual(g.Read, want) || g.Format != formatName ||
		len(g.NotRead) != 0 || len(g.Notes) != 0 {
		t.Errorf("format %s, read %q, not read %q, notes %q; want terraform, %q and nothing else", g.Format, g.Read,
			g.NotRead, g.Notes, want)
	}
}

func TestLocalModuleArgumentNamingNoVariableNotRead(t *testing.T) {
	g, diags := graphOf(t, filesOf(
		"main.tf", "module \"q\" {\n  source = \"./modules/q\"\n  name   = \"jobs\"\n  colour = \"blue\"\n}\n",
		"modules/q/main.tf", "variable \"name\" {}\n\nresource \"aws_sqs_queue\" \"this\" {\n  name = var.name\n}\n",
	), ".")
	naming(t, diags, cloudimport.CodeValueNotCarried, "argument colour", "module.q", "main.tf:1", "modules/q/")
	if got := propValue(t, nodeOf(t, g, "module.q.aws_sqs_queue.this"), "name"); !reflect.DeepEqual(got,
		cloudimport.Text("jobs")) {
		t.Fatalf("name = %#v, want jobs", got)
	}
}

func TestLocalModuleOutputNotDeclaredIsLeft(t *testing.T) {
	g, diags := graphOf(t, filesOf(
		"main.tf", "module \"q\" {\n  source = \"./modules/q\"\n}\n\nresource \"aws_sqs_queue\" \"jobs\" {\n"+
			"  name = module.q.missing\n}\n",
		"modules/q/main.tf", "resource \"aws_sqs_queue\" \"this\" {\n  name = \"this\"\n}\n",
	), ".")
	noDiagnostics(t, diags)
	o := left(t, "module.q.missing", propValue(t, nodeOf(t, g, "aws_sqs_queue.jobs"), "name"))
	if want := "it reads the output missing of module.q, which its module modules/q/ does not declare"; o.Owed != want {
		t.Fatalf("owes %q, want %q", o.Owed, want)
	}
}

func TestLocalModuleOutputsReadingThemselvesAreLeft(t *testing.T) {
	g, diags := graphOf(t, filesOf(
		"main.tf", "module \"a\" {\n  source = \"./modules/a\"\n  x      = module.b.out\n}\n\n"+
			"module \"b\" {\n  source = \"./modules/b\"\n  y      = module.a.out\n}\n",
		"modules/a/main.tf", "variable \"x\" {}\n\noutput \"out\" {\n  value = var.x\n}\n\n"+
			"resource \"aws_sqs_queue\" \"q\" {\n  name = var.x\n}\n",
		"modules/b/main.tf", "variable \"y\" {}\n\noutput \"out\" {\n  value = var.y\n}\n",
	), ".")
	noDiagnostics(t, diags)
	o := left(t, "var.x", propValue(t, nodeOf(t, g, "module.a.aws_sqs_queue.q"), "name"))
	if want := "it reads the output out of module.a, which the arguments of the module calls read in turn, a cycle " +
		"the import does not follow"; o.Owed != want {
		t.Fatalf("owes %q, want %q", o.Owed, want)
	}
}

func TestLocalModuleDependenciesReachEachResource(t *testing.T) {
	g, diags := fixtureGraph(t, "depends", ".")
	noDiagnostics(t, diags)
	db := []string{"module.db.aws_db_instance.this", "module.db.aws_db_parameter_group.this"}
	for id, want := range map[string][]string{
		"aws_iam_role.db":                       nil,
		"aws_sqs_queue.jobs":                    db,
		"module.db.aws_db_instance.this":        {"module.db.aws_db_parameter_group.this", "aws_iam_role.db"},
		"module.db.aws_db_parameter_group.this": {"aws_iam_role.db"},
	} {
		if got := nodeOf(t, g, id).DependsOn; !reflect.DeepEqual(got, want) {
			t.Errorf("%s depends on %q, want %q", id, got, want)
		}
	}
}

func TestNestedLocalModules(t *testing.T) {
	g, diags := fixtureGraph(t, "nested", ".")
	noDiagnostics(t, diags)
	want := []string{"data.aws_region.current", "module.app.aws_ecs_service.this",
		"module.app.module.db.aws_db_instance.this", "module.app.module.db.data.aws_caller_identity.current"}
	if got := ids(g); !reflect.DeepEqual(got, want) {
		t.Fatalf("nodes = %q, want %q", got, want)
	}
	for _, row := range []struct{ id, typ, source string }{
		{"data.aws_region.current", "aws_region", "main.tf:10"},
		{"module.app.module.db.data.aws_caller_identity.current", "aws_caller_identity", "modules/db/main.tf:13"},
	} {
		if n := nodeOf(t, g, row.id); !n.Existing || n.Type != row.typ || n.Form != cloudimport.FormRaw ||
			n.Source != row.source {
			t.Errorf("node = %+v, want the data source %s read and not created, written at %s", n, row.typ, row.source)
		}
	}
	for _, id := range want[1:3] {
		if nodeOf(t, g, id).Existing {
			t.Errorf("%s is marked existing, want a resource the configuration creates", id)
		}
	}
	address := cloudimport.Ref{Node: "module.app.module.db.aws_db_instance.this", Attr: []string{"address"}}
	if got := propValue(t, nodeOf(t, g, "module.app.module.db.aws_db_instance.this"), "identifier"); !reflect.DeepEqual(got,
		cloudimport.Text("orders")) {
		t.Errorf("identifier = %#v, want the root's argument passed through module.app", got)
	}
	app := nodeOf(t, g, "module.app.aws_ecs_service.this")
	wantBody := []cloudimport.Prop{
		{Name: "name", Value: cloudimport.Text("app")},
		{Name: "tags", Props: []cloudimport.Prop{{Name: "db", Value: address}}},
	}
	if !reflect.DeepEqual(app.Body, wantBody) || app.Source != "modules/app/main.tf:10" {
		t.Errorf("node = %+v, want the body %#v written at modules/app/main.tf:10", app, wantBody)
	}
	if want := []cloudimport.Output{{Name: "db", Value: address}}; !reflect.DeepEqual(g.Outputs, want) {
		t.Errorf("outputs = %#v, want %#v", g.Outputs, want)
	}
	if want := []string{"main.tf", "modules/app/main.tf", "modules/db/main.tf"}; !reflect.DeepEqual(g.Read, want) {
		t.Errorf("read %q, want %q", g.Read, want)
	}
}

func TestLocalModuleCycleRefused(t *testing.T) {
	g, diags := fixtureGraph(t, "cycle", ".")
	if g != nil {
		t.Fatalf("graph = %+v, want none", g)
	}
	sourceRefused(t, diags, "module.a (modules/a/), which calls module.a.module.b (modules/b/), which calls "+
		"module.a.module.b.module.a (modules/a/)", "modules/b/main.tf:1")
}

func TestLocalModuleOutsideTheImportNotRead(t *testing.T) {
	g, diags := fixtureGraph(t, "outside", ".")
	naming(t, diags, cloudimport.CodeLinkedSourceNotRead, "module.shared", "../shared", "main.tf:1")
	if got, want := ids(g), []string{"aws_sqs_queue.jobs"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("nodes = %q, want %q", got, want)
	}
	o := left(t, "module.shared.queue_name", propValue(t, g.Nodes[0], "name"))
	if want := "it reads the output queue_name of the module call module.shared, whose module ../shared lies " +
		"outside the imported directory"; o.Owed != want || o.Text != "module.shared.queue_name" {
		t.Fatalf("left as %#v, want module.shared.queue_name owing %q", o, want)
	}
}

func TestLocalModuleNamingNoConfigurationNotRead(t *testing.T) {
	g, diags := graphOf(t, filesOf(
		"main.tf", "module \"jobs\" {\n  source = \"./modules/jobs\"\n}\n\nresource \"aws_sqs_queue\" \"q\" {\n"+
			"  name = module.jobs.name\n}\n",
		"modules/jobs/README.md", "a directory holding no configuration file\n",
	), ".")
	naming(t, diags, cloudimport.CodeLinkedSourceNotRead, "module.jobs", "modules/jobs/")
	o := left(t, "module.jobs.name", propValue(t, nodeOf(t, g, "aws_sqs_queue.q"), "name"))
	if want := "it reads the output name of the module call module.jobs, whose module ./modules/jobs holds no " +
		"configuration file the import was handed"; o.Owed != want {
		t.Fatalf("owes %q, want %q", o.Owed, want)
	}
}

func TestModuleCallWithoutLiteralSourceNotRead(t *testing.T) {
	g, diags := graphOf(t, filesOf(
		"main.tf", "variable \"src\" {}\n\nmodule \"x\" {\n  source = var.src\n}\n\n"+
			"resource \"aws_sqs_queue\" \"q\" {\n  name = module.x.name\n}\n",
	), ".")
	naming(t, diags, cloudimport.CodeLinkedSourceNotRead, "module.x", "main.tf:3", "literal source")
	if got, want := ids(g), []string{"aws_sqs_queue.q"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("nodes = %q, want %q", got, want)
	}
	o := left(t, "module.x.name", propValue(t, g.Nodes[0], "name"))
	if want := "it reads the output name of the module call module.x, which writes no literal source"; o.Owed != want {
		t.Fatalf("owes %q, want %q", o.Owed, want)
	}
}

func TestDuplicateAddressRefused(t *testing.T) {
	g, diags := graphOf(t, filesOf(
		"main.tf", "resource \"aws_sqs_queue\" \"jobs\" {\n  name = \"a\"\n}\n",
		"queues.tf", "resource \"aws_sqs_queue\" \"jobs\" {\n  name = \"b\"\n}\n",
	), ".")
	if g != nil {
		t.Fatalf("graph = %+v, want none", g)
	}
	sourceRefused(t, diags, "aws_sqs_queue.jobs twice, at main.tf:1 and at queues.tf:1")
}

// repeated returns a module of the resources or the module calls of the
// source given, n of them, each named by prefix and its index.
func repeated(n int, prefix, source string) string {
	var b strings.Builder
	for i := range n {
		if source == "" {
			fmt.Fprintf(&b, "resource \"null_resource\" \"%s%d\" {}\n", prefix, i)
			continue
		}
		fmt.Fprintf(&b, "module \"%s%d\" {\n  source = %q\n}\n", prefix, i, source)
	}
	return b.String()
}

func TestFlatteningHoldsTheSharedBounds(t *testing.T) {
	t.Run("resources", func(t *testing.T) {
		// Eleven calls of a module of ten calls of a module of a hundred
		// resources: the calls read as each module's own count of
		// resources, data sources and calls fits under the bound, nine
		// thousand nine hundred resources in all, and no more.
		g, diags := graphOf(t, filesOf(
			"main.tf", repeated(11, "mid", "./modules/mid"),
			"modules/mid/main.tf", repeated(10, "leaf", "../leaf"),
			"modules/leaf/main.tf", repeated(100, "r", ""),
		), ".")
		want := cloudimport.Report(cloudimport.CodeResourceNotCarried, "")
		if len(diags) != 2 {
			t.Fatalf("diagnostics = %+v, want two resource-not-carried", diags)
		}
		for i, call := range []string{"module.mid9.module.leaf9 at modules/mid/main.tf:28", "module.mid10 at main.tf:31"} {
			if d := diags[i]; d.Code != want.Code || d.Severity != want.Severity || !strings.Contains(d.Message, call) ||
				!strings.Contains(d.Message, fmt.Sprint(cloudimport.MaxNestedResources)) {
				t.Errorf("diagnostic %d = %+v, want resource-not-carried naming %s and the bound", i, d, call)
			}
		}
		if len(g.Nodes) != 9900 {
			t.Fatalf("%d nodes, want 9900", len(g.Nodes))
		}
	})
	large := strings.Repeat("x", cloudimport.MaxValueSize+1)
	t.Run("argument", func(t *testing.T) {
		g, diags := graphOf(t, filesOf(
			"main.tf", "module \"q\" {\n  source = \"./modules/q\"\n  name   = \""+large+"\"\n}\n",
			"modules/q/main.tf", "variable \"name\" {}\n\nresource \"aws_sqs_queue\" \"this\" {\n  name = var.name\n}\n",
		), ".")
		naming(t, diags, cloudimport.CodeValueNotCarried, "argument name", "module.q", cloudimport.TooLarge())
		o := left(t, "var.name", propValue(t, nodeOf(t, g, "module.q.aws_sqs_queue.this"), "name"))
		if !strings.HasSuffix(o.Owed, cloudimport.TooLarge()) || o.Text != "var.name" {
			t.Fatalf("left as %#v, want var.name owing that its argument is too large", o)
		}
	})
	t.Run("output", func(t *testing.T) {
		g, diags := graphOf(t, filesOf(
			"main.tf", "module \"q\" {\n  source = \"./modules/q\"\n}\n\nresource \"aws_sqs_queue\" \"jobs\" {\n"+
				"  name = module.q.big\n}\n",
			"modules/q/main.tf", "output \"big\" {\n  value = \""+large+"\"\n}\n",
		), ".")
		naming(t, diags, cloudimport.CodeValueNotCarried, "output big", "modules/q/", "modules/q/main.tf:1",
			cloudimport.TooLarge())
		o := left(t, "module.q.big", propValue(t, nodeOf(t, g, "aws_sqs_queue.jobs"), "name"))
		if !strings.HasSuffix(o.Owed, cloudimport.TooLarge()) || o.Text != "module.q.big" {
			t.Fatalf("left as %#v, want module.q.big owing that the output is too large", o)
		}
	})
}

// TestRegistryModuleIsOneNode reads a registry module call as one node of
// the module form, its body the call's own arguments; its providers argument,
// handing the module an aliased configuration, is named not carried.
func TestRegistryModuleIsOneNode(t *testing.T) {
	g, diags := fixtureGraph(t, "registry", ".")
	notCarried(t, diags, []string{"the module call module.db at main.tf:5", "google = google.eu",
		"providers argument"})
	source := "registry.terraform.io/GoogleCloudPlatform/sql-db/google//modules/postgresql"
	want := &cloudimport.Node{
		ID:     "module.db",
		Type:   "terraform-google-modules/sql-db/google//modules/postgresql",
		Form:   cloudimport.FormModule,
		Module: &cloudimport.ModuleRef{Path: source, Version: "20.0.0"},
		Body: []cloudimport.Prop{
			{Name: "name", Value: cloudimport.Text("orders")},
			{Name: "database_version", Value: cloudimport.Text("POSTGRES_15")},
		},
		DependsOn: []string{"google_project_service.sql"},
		Source:    "main.tf:5",
	}
	if got := nodeOf(t, g, "module.db"); !reflect.DeepEqual(got, want) {
		t.Fatalf("node =\n%#v\nwant\n%#v", got, want)
	}
	if got, want := ids(g), []string{"google_project_service.sql", "module.db"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("nodes = %q, want %q", got, want)
	}
}

func TestGitOCIPrivateAndOtherModules(t *testing.T) {
	g, diags := fixtureGraph(t, "sources", ".")
	noDiagnostics(t, diags)
	for _, row := range []struct {
		call, source, version string
		body                  []cloudimport.Prop
	}{
		{"git", "git::https://example.com/network.git//vpc?ref=v1.2.0", "",
			[]cloudimport.Prop{{Name: "cidr", Value: cloudimport.Text("10.0.0.0/16")}}},
		{"github", "github.com/acme/terraform-aws-queue?ref=v2.0.0", "", nil},
		{"oci", "oci://registry.example.com/modules/net?tag=1.2.0", "", nil},
		{"private", "app.terraform.io/acme/vpc/aws", "3.1.0", nil},
		{"archive", "https://example.com/modules/vpc.zip", "", nil},
		{"bucket", "s3::https://s3.amazonaws.com/acme-modules/vpc.zip", "", nil},
	} {
		n := nodeOf(t, g, "module."+row.call)
		want := cloudimport.ModuleRef{Path: row.source, Version: row.version}
		if n.Form != cloudimport.FormModule || n.Module == nil || *n.Module != want || n.Type != row.source ||
			!reflect.DeepEqual(n.Body, row.body) {
			t.Errorf("module.%s = %+v (module %+v), want the module %+v typed by its source, its body %#v", row.call,
				n, n.Module, want, row.body)
		}
	}
	if len(g.Nodes) != 6 {
		t.Fatalf("nodes = %q, want one for each call", ids(g))
	}
}

func TestModuleVersionExactRangeAndInstalled(t *testing.T) {
	for _, row := range []struct {
		constraint, version string
		exact               bool
	}{
		{"6.1.0", "6.1.0", true},
		{"= 6.1.0", "6.1.0", true},
		{"=6.1.0-rc.1", "6.1.0-rc.1", true},
		{" v6.1.0 ", "6.1.0", true},
		{"~> 6.0", "", false},
		{">= 6.1.0", "", false},
		{"6.1", "", false},
		{"6.1.0, < 7.0.0", "", false},
	} {
		if v, exact := exactVersion(row.constraint); v != row.version || exact != row.exact {
			t.Errorf("exactVersion(%q) = %q, %v; want %q, %v", row.constraint, v, exact, row.version, row.exact)
		}
	}
	g, diags := fixtureGraph(t, "versions", ".")
	noDiagnostics(t, diags)
	for call, want := range map[string]string{
		"exact":      "6.1.0",
		"pinned":     "6.1.0",
		"ranged":     "6.1.0",
		"tofu":       "6.2.0",
		"unrecorded": "",
	} {
		if got := nodeOf(t, g, "module."+call).Module.Version; got != want {
			t.Errorf("module.%s version = %q, want %q", call, got, want)
		}
	}
	if want := []string{"main.tf", ".terraform/modules/modules.json"}; !reflect.DeepEqual(g.Read, want) ||
		len(g.Notes) != 0 {
		t.Errorf("read %q, notes %q; want %q and no note", g.Read, g.Notes, want)
	}
}

func TestStaleInstalledRecordNotUsed(t *testing.T) {
	g, diags := fixtureGraph(t, "stale", ".")
	noDiagnostics(t, diags)
	if got := nodeOf(t, g, "module.rds").Module.Version; got != "" {
		t.Errorf("version = %q, want none", got)
	}
	want := []string{"The module call module.rds names terraform-aws-modules/rds/aws, and " +
		".terraform/modules/modules.json records it installed from " +
		"registry.terraform.io/terraform-aws-modules/rds-aurora/aws, another module, so the version that record " +
		"holds is not read: terraform init has not run since the call changed."}
	if !reflect.DeepEqual(g.Notes, want) {
		t.Fatalf("notes = %q, want %q", g.Notes, want)
	}
}

// TestInstalledRecordOfASourceOfNoRegistryIsNotCompared reads a git
// shorthand call whose record writes the source expanded, as terraform init
// writes it: the two are not compared, so no note says the call changed; a
// record of a git source for a call naming a registry address is another
// module, and the note names it.
func TestInstalledRecordOfASourceOfNoRegistryIsNotCompared(t *testing.T) {
	for _, row := range []struct {
		source, recorded string
		noted            bool
	}{
		{"github.com/acme/terraform-aws-net?ref=v1.0.0", "git::https://github.com/acme/terraform-aws-net.git?ref=v1.0.0",
			false},
		{"terraform-aws-modules/vpc/aws", "git::https://github.com/acme/terraform-aws-net.git?ref=v1.0.0", true},
	} {
		installed := installedModules{File: ".terraform/modules/modules.json", Modules: []installedModule{
			{Key: "net", Source: row.recorded, Dir: ".terraform/modules/net"},
		}}
		cfg, diags := readDir(".", filesOf("main.tf", "module \"net\" {\n  source = \""+row.source+"\"\n}\n"))
		noDiagnostics(t, diags)
		g, diags := buildGraph(cfg, map[string]*config{".": cfg}, installed, variables{}, providers{})
		noDiagnostics(t, diags)
		if got := nodeOf(t, g, "module.net").Module.Version; got != "" {
			t.Errorf("%s: version %q, want none", row.source, got)
		}
		if noted := len(g.Notes) == 1 && strings.Contains(g.Notes[0], "terraform init has not run since the call "+
			"changed"); noted != row.noted || !row.noted && len(g.Notes) != 0 {
			t.Errorf("%s recorded as %s: notes %q, want a note %v", row.source, row.recorded, g.Notes, row.noted)
		}
	}
}

func TestStaleInstalledRecordOfTheRootIsNoCall(t *testing.T) {
	installed := installedModules{File: ".terraform/modules/modules.json", Modules: []installedModule{
		{Key: "", Source: "", Dir: "."},
	}}
	files := filesOf("main.tf", "module \"db\" {\n  source = \"terraform-aws-modules/rds/aws\"\n}\n")
	cfg, diags := readDir(".", files)
	noDiagnostics(t, diags)
	g, diags := buildGraph(cfg, map[string]*config{".": cfg}, installed, variables{}, providers{})
	noDiagnostics(t, diags)
	if got := nodeOf(t, g, "module.db").Module.Version; got != "" || len(g.Notes) != 0 {
		t.Fatalf("version %q, notes %q; want neither, the root's record being no call's", got, g.Notes)
	}
}

func TestModuleVersionRecordThatDoesNotParseHalts(t *testing.T) {
	for _, text := range []string{`{"Modules": [`, `{"Modules": {"Key": "db"}}`} {
		files := filesOf("main.tf", "", ".terraform/modules/modules.json", text)
		installed, diags := readInstalled(".", files, hostParse)
		if len(diags) != 1 || diags[0].Code != kitParseFailed.Code || diags[0].Severity != kitParseFailed.Severity ||
			diags[0].SourceRef != ".terraform/modules/modules.json" || installed.File != "" || installed.Modules != nil {
			t.Fatalf("%s: read %+v, reported %+v; want parse-failed naming the record", text, installed, diags)
		}
	}
}

func TestEnvsLayoutFromTheCommonAncestor(t *testing.T) {
	g, diags := fixtureGraph(t, "layout", "envs/prod")
	noDiagnostics(t, diags)
	if got, want := ids(g), []string{"module.db.aws_db_instance.this", "module.db.module.label"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("nodes = %q, want %q", got, want)
	}
	if got := propValue(t, nodeOf(t, g, "module.db.aws_db_instance.this"), "identifier"); !reflect.DeepEqual(got,
		cloudimport.Text("orders-prod")) {
		t.Errorf("identifier = %#v, want orders-prod", got)
	}
	label := nodeOf(t, g, "module.db.module.label")
	if want := (cloudimport.ModuleRef{Path: "cloudposse/label/null", Version: "0.25.0"}); *label.Module != want ||
		label.Type != "cloudposse/label/null" || label.Source != "modules/db/main.tf:5" {
		t.Errorf("node = %+v (module %+v), want the module %+v recorded under db.label", label, label.Module, want)
	}
	if want := []string{"envs/dev/"}; !reflect.DeepEqual(g.NotRead, want) {
		t.Errorf("not read %q, want %q", g.NotRead, want)
	}
	want := []string{"envs/prod/main.tf", "modules/db/main.tf", "envs/prod/.terraform/modules/modules.json"}
	if !reflect.DeepEqual(g.Read, want) {
		t.Errorf("read %q, want %q", g.Read, want)
	}
}

func TestSkippedFilesAreNamedAsNotRead(t *testing.T) {
	g, diags := fixtureGraph(t, "skipped", ".")
	noDiagnostics(t, diags)
	reason := " (an override file, whose blocks Terraform merges into the blocks of the same address, which the " +
		"import cannot do)"
	if want := []string{"db_override.tf.json" + reason, "override.tf" + reason, ".terraform/"}; !reflect.DeepEqual(g.NotRead, want) {
		t.Errorf("not read %q, want %q", g.NotRead, want)
	}
	want := []string{"The block moved at main.tf:5 is not read: the draft carries nothing it declares."}
	if !reflect.DeepEqual(g.Notes, want) {
		t.Errorf("notes %q, want %q", g.Notes, want)
	}
	if got := ids(g); !reflect.DeepEqual(got, []string{"aws_sqs_queue.jobs"}) || !reflect.DeepEqual(g.Read,
		[]string{"main.tf"}) {
		t.Errorf("nodes %q, read %q; want the queue of main.tf alone", got, g.Read)
	}
	if body := nodeOf(t, g, "aws_sqs_queue.jobs").Body; len(body) != 1 {
		t.Errorf("body = %#v, want the name main.tf writes alone", body)
	}
}

func TestLocalModuleRepeatingOverNoKeyNotRead(t *testing.T) {
	module := "variable \"name\" {}\n\nresource \"aws_db_instance\" \"this\" {\n  identifier = var.name\n}\n\n" +
		"output \"address\" {\n  value = aws_db_instance.this.address\n}\n"
	for _, row := range []struct{ by, file, text string }{
		{"count", "main.tf", "module \"db\" {\n  source = \"./db\"\n  name   = \"orders\"\n  count  = 0\n}\n"},
		{"for_each", "main.tf", "module \"db\" {\n  source   = \"./db\"\n  name     = \"orders\"\n  for_each = {}\n}\n"},
		{"count", "main.tf.json", `{"module": {"db": {"source": "./db", "name": "orders", "count": 0}}}`},
		{"for_each", "main.tf.json", `{"module": {"db": {"source": "./db", "name": "orders", "for_each": {}}}}`},
	} {
		g, diags := graphOf(t, filesOf(row.file, row.text, "db/main.tf", module), ".")
		naming(t, diags, cloudimport.CodeResourceNotCarried, "module.db at "+row.file+":1", row.by, "./db")
		if len(g.Nodes) != 0 || !reflect.DeepEqual(g.Read, []string{row.file}) {
			t.Errorf("%s: nodes %q, read %q; want nothing of the module drafted or read", row.text, ids(g), g.Read)
		}
	}
	g, diags := graphOf(t, filesOf(
		"main.tf", "module \"db\" {\n  source = \"./db\"\n  count  = 0\n}\n\nresource \"aws_sqs_queue\" \"q\" {\n"+
			"  name = module.db[0].address\n}\n",
		"db/main.tf", module,
	), ".")
	naming(t, diags, cloudimport.CodeResourceNotCarried, "module.db")
	o := left(t, "module.db[0].address", propValue(t, nodeOf(t, g, "aws_sqs_queue.q"), "name"))
	if want := "it reads the output address of the module call module.db, which deploys no instance, its count " +
		"repeating over no key"; o.Owed != want {
		t.Fatalf("owes %q, want %q", o.Owed, want)
	}
}

func TestLocalModuleRepeatedIsReadOnce(t *testing.T) {
	module := "variable \"name\" {}\n\nresource \"aws_sqs_queue\" \"this\" {\n  name = var.name\n}\n\n" +
		"output \"url\" {\n  value = aws_sqs_queue.this.url\n}\n"
	url := cloudimport.Ref{Node: "module.q.aws_sqs_queue.this", Attr: []string{"url"}}
	for _, row := range []struct{ by, repeat, read, why string }{
		{"count", "count = var.n", "module.q[1].url", "which the import does not expand"},
		{"for_each", "for_each = var.queues", `module.q["jobs"].url`, "which the import does not expand"},
		{"count", "count = var.enabled ? 1 : 0", "module.q[0].url", "no active on each resource it flattens"},
		{"count", "count = local.n", "module.q[0].url", "which the import does not expand"},
	} {
		g, diags := graphOf(t, filesOf(
			"main.tf", "variable \"queues\" {}\nvariable \"n\" {}\nvariable \"enabled\" {\n  type = bool\n}\n\n"+
				"locals {\n  n = module.other.n\n}\n\nmodule \"q\" {\n  source = \"./q\"\n  name   = \"jobs\"\n  "+
				row.repeat+"\n}\n\nresource \"aws_sns_topic\" \"t\" {\n  name = "+row.read+"\n}\n",
			"q/main.tf", module,
		), ".")
		naming(t, diags, cloudimport.CodeRepetitionNotExpanded, "module.q at main.tf:11", row.by, "read once", row.why)
		if got, want := ids(g), []string{"aws_sns_topic.t", "module.q.aws_sqs_queue.this"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: nodes = %q, want the module's queue once, %q", row.repeat, got, want)
		}
		if got := propValue(t, nodeOf(t, g, "aws_sns_topic.t"), "name"); !reflect.DeepEqual(got, url) {
			t.Errorf("%s reads %#v, want the output of the call read once, %#v", row.read, got, url)
		}
	}
}

// manyValues returns a module of n variables with a default, a locals block
// of n local values and one queue.
func manyValues(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "variable \"v%d\" {\n  default = %d\n}\n", i, i)
	}
	b.WriteString("locals {\n")
	for i := range n {
		fmt.Fprintf(&b, "  l%d = %d\n", i, i)
	}
	b.WriteString("}\n\nresource \"aws_sqs_queue\" \"this\" {\n  name = \"q\"\n}\n")
	return b.String()
}

func TestLocalModuleVariablesAndLocalValuesCountTowardTheSharedBound(t *testing.T) {
	// Each instance of the module costs its five hundred variables, its five
	// hundred local values and its queue: nine of the twenty calls fit under
	// the bound, which resources alone would leave nineteen under.
	g, diags := graphOf(t, filesOf(
		"main.tf", repeated(20, "w", "./wide"),
		"wide/main.tf", manyValues(500),
	), ".")
	if len(g.Nodes) != 9 {
		t.Fatalf("%d nodes, want 9: %q", len(g.Nodes), ids(g))
	}
	want := cloudimport.Report(cloudimport.CodeResourceNotCarried, "")
	if len(diags) != 11 {
		t.Fatalf("%d diagnostics, want one for each of the 11 calls past the bound: %+v", len(diags), diags)
	}
	for i, d := range diags {
		if call := fmt.Sprintf("module.w%d at main.tf:%d", 9+i, 3*(9+i)+1); d.Code != want.Code ||
			d.Severity != want.Severity || !strings.Contains(d.Message, call) {
			t.Errorf("diagnostic %d = %+v, want resource-not-carried naming %s", i, d, call)
		}
	}
}

func TestLocalModuleUnsetVariableReportedOncePerCall(t *testing.T) {
	// Thirty instances of mid each read leaf through one call setting none of
	// its forty variables: each is reported once, for that call.
	var leaf strings.Builder
	for i := range 40 {
		fmt.Fprintf(&leaf, "variable \"v%d\" {}\n", i)
	}
	leaf.WriteString("resource \"aws_sqs_queue\" \"this\" {\n  name = var.v0\n}\n")
	g, diags := graphOf(t, filesOf(
		"main.tf", repeated(30, "mid", "./mid"),
		"mid/main.tf", "module \"leaf\" {\n  source = \"../leaf\"\n}\n",
		"leaf/main.tf", leaf.String(),
	), ".")
	if len(g.Nodes) != 30 || len(diags) != 40 {
		t.Fatalf("%d nodes, %d diagnostics; want 30 and one for each unset variable", len(g.Nodes), len(diags))
	}
	want := cloudimport.Report(cloudimport.CodeValueNotCarried, "")
	for i, d := range diags {
		if v := fmt.Sprintf("variable v%d,", i); d.Code != want.Code || d.Severity != want.Severity ||
			!strings.Contains(d.Message, "module.leaf at mid/main.tf:1") || !strings.Contains(d.Message, v) {
			t.Errorf("diagnostic %d = %+v, want value-not-carried naming module.leaf at mid/main.tf:1 and %s", i, d, v)
		}
	}
}

func TestLocalModuleAndRegistryModuleKeepAProviderArgument(t *testing.T) {
	g, diags := graphOf(t, filesOf(
		"main.tf", "module \"q\" {\n  source   = \"./q\"\n  provider = \"aws\"\n}\n\n"+
			"module \"r\" {\n  source   = \"acme/queue/aws\"\n  version  = \"1.0.0\"\n  provider = \"aws\"\n}\n",
		"q/main.tf", "variable \"provider\" {}\n\nresource \"aws_sqs_queue\" \"this\" {\n  name = var.provider\n}\n",
	), ".")
	noDiagnostics(t, diags)
	aws := cloudimport.Text("aws")
	if got := propValue(t, nodeOf(t, g, "module.q.aws_sqs_queue.this"), "name"); !reflect.DeepEqual(got, aws) {
		t.Errorf("the variable provider is bound to %#v, want aws", got)
	}
	if got, want := nodeOf(t, g, "module.r").Body, []cloudimport.Prop{{Name: "provider", Value: aws}}; !reflect.DeepEqual(got, want) {
		t.Errorf("module.r body = %#v, want %#v", got, want)
	}
}

// TestLocalModuleRepeatedLeavesACallNamedLikeItsInstance expands a call
// beside a module call named as its instance of the key 1 would be: that
// instance takes the next free name, and module.q[1] and module.q-1 each read
// their own call.
func TestLocalModuleRepeatedLeavesACallNamedLikeItsInstance(t *testing.T) {
	g, diags := graphOf(t, filesOf(
		"main.tf", "module \"q\" {\n  source = \"./q\"\n  count  = 2\n}\n\n"+
			"module \"q-1\" {\n  source  = \"acme/queue/aws\"\n  version = \"1.0.0\"\n}\n\n"+
			"resource \"aws_sns_topic\" \"t\" {\n  name  = module.q-1.url\n  topic = module.q[1].url\n}\n",
		"q/main.tf", "resource \"aws_sqs_queue\" \"this\" {}\n\noutput \"url\" {\n  value = aws_sqs_queue.this.url\n}\n",
	), ".")
	noDiagnostics(t, diags)
	if got, want := ids(g), []string{"aws_sns_topic.t", "module.q-0.aws_sqs_queue.this", "module.q-1",
		"module.q-1-2.aws_sqs_queue.this"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("nodes = %q, want %q", got, want)
	}
	topic := nodeOf(t, g, "aws_sns_topic.t")
	if got, want := propValue(t, topic, "name"), (cloudimport.Ref{Node: "module.q-1", Attr: []string{"url"}}); !reflect.DeepEqual(got, want) {
		t.Errorf("module.q-1.url reads %#v, want the output of the module call q-1, %#v", got, want)
	}
	want := cloudimport.Ref{Node: "module.q-1-2.aws_sqs_queue.this", Attr: []string{"url"}}
	if got := propValue(t, topic, "topic"); !reflect.DeepEqual(got, want) {
		t.Errorf("module.q[1].url reads %#v, want the output of the instance 1 of q, %#v", got, want)
	}
}

// TestModuleCallProvidersHandTheMappedConfiguration follows a local module
// call's providers argument: a resource of the module selecting the default
// configuration deploys through the configuration the call hands it, takes
// that configuration's project rather than the root default's, and is named
// deploying through the alias, whose setting the draft does not carry; a
// resource of the root module keeps the default configuration's project. The
// same holds in either syntax, an AWS module's resource handed an alias
// carrying nothing.
func TestModuleCallProvidersHandTheMappedConfiguration(t *testing.T) {
	g, diags := graphOf(t, filesOf(
		"main.tf", `provider "google" {
  project = "a"
}

provider "google" {
  alias                 = "eu"
  project               = "b"
  user_project_override = true
}

module "app" {
  source    = "./app"
  providers = {
    google = google.eu
  }
}

resource "google_cloud_run_v2_service" "root" {
  name = "root"
}
`,
		"app/main.tf", "resource \"google_cloud_run_v2_service\" \"api\" {\n  name = \"api\"\n}\n",
	), ".")
	notCarried(t, diags,
		[]string{"the resource module.app.google_cloud_run_v2_service.api at app/main.tf:1", "deploys through the " +
			"provider configuration google.eu, which the module call module.app hands its module",
			"carries project", "default configuration for user_project_override"},
		[]string{"provider block google.eu at main.tf:5", "sets user_project_override"})
	for id, project := range map[string]string{"module.app.google_cloud_run_v2_service.api": "b",
		"google_cloud_run_v2_service.root": "a"} {
		if got := overridesOf(t, g, nodeOf(t, g, id), "project_id")["project_id"]; !reflect.DeepEqual(got,
			cloudimport.Text(project)) {
			t.Errorf("%s places project_id %#v, want %q", id, got, project)
		}
	}

	for _, row := range []struct{ file, root, module string }{
		{"main.tf", "provider \"aws\" {\n  alias  = \"us_east_1\"\n  region = \"us-east-1\"\n}\n\n" +
			"module \"cdn\" {\n  source    = \"./cdn\"\n  providers = {\n    aws = aws.us_east_1\n  }\n}\n",
			"resource \"aws_acm_certificate\" \"cert\" {\n  domain_name = \"example.com\"\n}\n"},
		{"main.tf.json", `{"provider": {"aws": {"alias": "us_east_1", "region": "us-east-1"}}, "module": {"cdn": ` +
			`{"source": "./cdn", "providers": {"aws": "aws.us_east_1"}}}}`,
			"resource \"aws_acm_certificate\" \"cert\" {\n  domain_name = \"example.com\"\n}\n"},
	} {
		_, diags := graphOf(t, filesOf(row.file, row.root, "cdn/main.tf", row.module), ".")
		notCarried(t, diags,
			[]string{"the resource module.cdn.aws_acm_certificate.cert at cdn/main.tf:1", "provider configuration " +
				"aws.us_east_1, which the module call module.cdn hands its module", "an alias the draft does not carry"},
			[]string{"provider block aws.us_east_1 at " + row.file + ":", "sets region"})
	}
}

// TestPublishedModuleCallProvidersNamedWhereTheDraftCannotHandThem names a
// published module call's providers argument not carried where it hands the
// module an aliased configuration the module selects, even the caller's
// default, and says nothing where it hands the default as the default.
func TestPublishedModuleCallProvidersNamedWhereTheDraftCannotHandThem(t *testing.T) {
	call := func(handing string) []file {
		return filesOf("main.tf", "provider \"aws\" {\n  region = \"eu-west-1\"\n}\n\nmodule \"vpc\" {\n"+
			"  source    = \"terraform-aws-modules/vpc/aws\"\n  version   = \"5.0.0\"\n  providers = {\n    "+
			handing+"\n  }\n}\n\nresource \"aws_sqs_queue\" \"jobs\" {}\n")
	}
	namingTheCall := func(diags []aggrega.Diagnostic) []aggrega.Diagnostic {
		var out []aggrega.Diagnostic
		for _, d := range diags {
			if strings.Contains(d.Message, "the module call module.vpc") {
				out = append(out, d)
			}
		}
		return out
	}
	_, diags := graphOf(t, call("aws.primary = aws"), ".")
	notCarried(t, namingTheCall(diags), []string{"the module call module.vpc at main.tf:5", "aws.primary = aws",
		"providers argument"})
	_, diags = graphOf(t, call("aws = aws"), ".")
	if named := namingTheCall(diags); len(named) != 0 {
		t.Errorf("a call handing the default as the default is named: %+v", named)
	}
}
