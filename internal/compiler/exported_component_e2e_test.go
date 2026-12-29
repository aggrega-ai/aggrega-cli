// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// End-to-end proof of what a connection to a component another one exports reads.
// Every build runs the real pipeline over a workspace of its own: `dify`, whose
// type exports `api`, `console`, `everything`, which carries no list of keys, and
// `worker`, whose list is empty; and `app`, whose Recipe writes what it can read of each connection into its output.

package compiler_test

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/pipeline/pipelinetest"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/rendercore"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
)

const exportedSuiteComponent = `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: example/suite
  version: 1.0.0
  labels:
    component.aggrega.ai/type: server
spec:
  exportedComponents:
    api:
      provides: [host, port]
    console:
      provides: [console_host, console_port]
    everything: {}
    worker:
      provides: []
  schema:
    provides:
      protocol: { type: string, required: true }
      host: { type: string, required: true }
      port: { type: string, required: true }
      console_host: { type: string, required: true }
      console_port: { type: string, required: true }
`

const exportedReaderComponent = `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: example/reader
  version: 1.0.0
  labels:
    component.aggrega.ai/type: server
spec:
  usesSchema:
    apis:
      selector: "component.aggrega.ai/type=server"
      inject: [env]
`

// exportedReaderFeature is an attachment drawing a connection of its own.
const exportedReaderFeature = `apiVersion: aggrega.ai/v1beta1
kind: Feature
metadata:
  name: example/probe
  version: 1.0.0
spec:
  usesSchema:
    apis:
      selector: "component.aggrega.ai/type=server"
      inject: [env]
`

// exportedProvider is one provider's half of the workspace: the plugin entity it
// renders through and the two Recipes' bodies beneath their capability.
type exportedProvider struct {
	name   string
	plugin string
	suite  string
	reader string
}

// exportedCompose's reader writes, per connection, the exported component it is
// shown and the keys it can read, which a template ranges over by name, then what
// its inject blocks delivered.
var exportedCompose = exportedProvider{
	name:   "compose",
	plugin: "pipeline/testdata/delivery-key-origin/catalog/base/plugins/compose-renderer.yaml",
	suite: `  provides:
    protocol: http
    host: "{{ .context.instance_id }}"
    port: "5001"
    console_host: "{{ .context.instance_id }}-console"
    console_port: "3000"
  workload: |
    apiVersion: aggrega.ai/v1beta1
    kind: Workload
    containers:
      main:
        image: suite:1.0
        ports:
          p: 5001
`,
	reader: `  workload: |
    apiVersion: aggrega.ai/v1beta1
    kind: Workload
    containers:
      main:
        image: reader:1.0
        variables:
          READS: '{{ range $alias, $edge := .context.uses }}[{{ $alias }} of {{ $edge.target }}/{{ optional $edge "exported_component" "whole" }}:{{ range $key, $value := $edge.provides }} {{ $key }}={{ $value }}{{ end }}]{{ end }}'
          DELIVERED: '{{ range $name, $value := optional (default dict .context.inject) "env" dict }}{{ $name }}={{ $value }};{{ end }}'
        ports:
          p: 8080
`,
}

// exportedBuild is what one row varies: the consumer's block beneath its type,
// and whether the two components are placed in two boundaries.
type exportedBuild struct {
	provider exportedProvider
	app      string
	apart    bool
}

func (b exportedBuild) input(t *testing.T) pipelinetest.Input {
	t.Helper()
	dir := t.TempDir()
	placement := `    one:
      directory: ./dist/one
      components:
        dify: {}
        app: {}
`
	if b.apart {
		placement = `    one:
      directory: ./dist/one
      components:
        dify: {}
    two:
      directory: ./dist/two
      components:
        app: {}
`
	}
	recipe := func(name, implements, body string) string {
		return "apiVersion: aggrega.ai/v1beta1\nkind: Recipe\nmetadata:\n  name: " + name + "\n  version: 1.0.0\n" +
			"spec:\n  capability: " + b.provider.name + "\n  implements: " + implements + ":1.0.0\n" + body
	}
	for rel, content := range map[string]string{
		"aggregate.yaml": `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata:
  name: exported-app
  version: "1.0.0"
spec:
  components:
    dify:
      type: example/suite
    app:
      type: example/reader
` + b.app,
		"manifest.yaml": `apiVersion: aggrega.ai/v1beta1
kind: Manifest
metadata:
  name: exported-manifest
  version: "1.0.0"
spec:
  mappings:
    components:
      type:
        example/suite:1.0.0: suite:1.0.0
        example/reader:1.0.0: reader:1.0.0
    features:
      type:
        example/probe:1.0.0: probe:1.0.0
`,
		"release.yaml": `apiVersion: aggrega.ai/v1beta1
kind: Release
metadata:
  name: exported-release
  environment: production
  version: "1.0.0"
spec:
  aggregate: ./aggregate.yaml
  manifest: ./manifest.yaml
  boundaries:
` + placement,
		"catalog/components/suite.yaml":  exportedSuiteComponent,
		"catalog/components/reader.yaml": exportedReaderComponent,
		"catalog/features/probe.yaml":    exportedReaderFeature,
		"catalog/recipes/suite.yaml":     recipe("suite", "example/suite", b.provider.suite),
		"catalog/recipes/reader.yaml":    recipe("reader", "example/reader", b.provider.reader),
		"catalog/recipes/modules/suite/main.tf": `output "host" {
  value = "suite.example.com"
}
`,
		"catalog/recipes/modules/reader/main.tf": `variable "config" {
  type    = any
  default = {}
}
`,
		"catalog/feature-recipes/probe.yaml": "apiVersion: aggrega.ai/v1beta1\nkind: FeatureRecipe\nmetadata:\n  name: probe\n  version: 1.0.0\n" +
			"spec:\n  capability: " + b.provider.name + "\n  implements: example/probe:1.0.0\n",
	} {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	return pipelinetest.Input{
		ReleasePath:  filepath.Join(dir, "release.yaml"),
		CatalogPaths: []string{filepath.Join(dir, "catalog"), b.provider.plugin},
	}
}

// connectedTo writes one connection of the consumer under the alias `main`,
// delivering the given key as HOST where one is given.
func connectedTo(target, from string) string {
	entry := "      uses:\n        apis:\n          main:\n            target: " + target + "\n"
	if from == "" {
		return entry
	}
	return entry + "            inject:\n              env:\n                - in: HOST\n                  from: " + from + "\n"
}

// outputUnder returns the built files whose path carries the given fragment, each
// behind its path, in path order.
func outputUnder(t *testing.T, artifacts map[string][]byte, fragment string) string {
	t.Helper()
	var out strings.Builder
	for _, path := range sortedArtifactKeys(artifacts) {
		if strings.Contains(path, fragment) {
			out.WriteString("== " + path + "\n" + string(artifacts[path]) + "\n")
		}
	}
	if out.Len() == 0 {
		t.Fatalf("no built file under %q; built %v", fragment, sortedArtifactKeys(artifacts))
	}
	return out.String()
}

// TestExportedComponentReadsItsOwnKeys builds the consumer against the whole
// component and against each it exports, and reads from the output which exported
// component the template was shown, which keys it could read and what the inject
// block delivered.
func TestExportedComponentReadsItsOwnKeys(t *testing.T) {
	t.Parallel()

	const every = " console_host=dify-console console_port=3000 host=dify port=5001 protocol=http"
	for _, tc := range []struct {
		name string
		app  string
		want []string
	}{
		{name: "the whole component", app: connectedTo("dify", "host"),
			want: []string{"[main of dify/whole:" + every + "]", "HOST=dify;"}},
		{name: "one listing its keys", app: connectedTo("dify.api", "host"),
			want: []string{"[main of dify/api: host=dify port=5001]", "HOST=dify;"}},
		{name: "another listing its keys", app: connectedTo("dify.console", "console_host"),
			want: []string{"[main of dify/console: console_host=dify-console console_port=3000]", "HOST=dify-console;"}},
		{name: "one with no list reads every declared key", app: connectedTo("dify.everything", "protocol"),
			want: []string{"[main of dify/everything:" + every + "]", "HOST=http;"}},
		{name: "one with an empty list reads none", app: connectedTo("dify.worker", ""),
			want: []string{"[main of dify/worker:]"}},
		{name: "two in one list, each under its target's name",
			app: "      uses:\n        apis: [dify.api, dify.console]\n",
			want: []string{"[dify.api of dify/api: host=dify port=5001]" +
				"[dify.console of dify/console: console_host=dify-console console_port=3000]"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			result := pipelinetest.Build(t, exportedBuild{provider: exportedCompose, app: tc.app}.input(t))
			built := outputUnder(t, result.Artifacts, "dist/one")
			for _, want := range tc.want {
				if !strings.Contains(built, want) {
					t.Errorf("the consumer's output does not carry %q:\n%s", want, built)
				}
			}
		})
	}
}

// TestExportedComponentInvalidInjectKey delivers, from each exported component, a
// key only another part of the whole provides: one finding, naming the exported
// component and the keys it provides, whichever block wrote the connection. The
// rows above are the controls.
func TestExportedComponentInvalidInjectKey(t *testing.T) {
	t.Parallel()

	const lists = `exported component "console", which provides "console_host, console_port"`
	for _, tc := range []struct {
		name string
		app  string
		want string
	}{
		{name: "the component's own block", app: connectedTo("dify.console", "host"), want: lists},
		{name: "an attachment's block", want: lists,
			app: "      features:\n        probe:\n          type: example/probe\n" +
				strings.ReplaceAll("\n"+strings.TrimSuffix(connectedTo("dify.console", "host"), "\n"), "\n", "\n    ")[1:] + "\n"},
		{name: "a key nothing provides", app: connectedTo("dify.api", "hots"),
			want: `exported component "api", which provides "host, port"`},
		{name: "a component providing nothing", app: connectedTo("dify.worker", "host"),
			want: `exported component "worker", which provides "none"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := pipelinetest.BuildE(t, exportedBuild{provider: exportedCompose, app: tc.app}.input(t))
			findings := pipelinetest.Findings(err, resolver.ErrInvalidInjectKey())
			if len(findings) != 1 {
				t.Fatalf("the halt carries %d invalid-inject-key finding(s); want exactly 1; got %v", len(findings), err)
			}
			if !strings.Contains(findings[0].Error(), tc.want) {
				t.Errorf("the finding does not say %s; got: %s", tc.want, findings[0].Error())
			}
		})
	}
}

// exportedTerraform's reader takes the delivered host as a module input.
var exportedTerraform = exportedProvider{
	name:   "terraform",
	plugin: "testdata/terraform-cross-root/catalog/terraform-renderer.plugin.yaml",
	suite: `  source: ./modules/suite
  provides:
    protocol: https
    host: "suite.example.com"
    port: "443"
    console_host: "console.example.com"
    console_port: "8443"
`,
	reader: `  source: ./modules/reader
  valuesMapping: |
    config:
      host: "{{ .context.uses.main.provides.host }}"
      delivered: "{{ .context.inject.env.HOST }}"
`,
}

// exportedCloudFormation's reader stores what it reads off each connection, whole,
// so a value crossing two stacks becomes an import of the producer's export.
var exportedCloudFormation = cloudFormationReading(map[string]string{
	"Host":        `{{ .context.uses.main.provides.host }}`,
	"ConsoleHost": `{{ .context.uses.side.provides.console_host }}`,
})

// cloudFormationReading is the CloudFormation half of the workspace whose reader
// stores each given template's value in a parameter of its own. A value read off
// the connection `side` is stored only where that connection is drawn.
func cloudFormationReading(values map[string]string) exportedProvider {
	reader := "  artifacts:\n    template.yaml: |\n      Resources:\n"
	for _, resource := range slices.Sorted(maps.Keys(values)) {
		parameter := "        " + resource + ":\n          Type: AWS::SSM::Parameter\n          Properties:\n" +
			"            Type: String\n            Value: " + values[resource] + "\n"
		if strings.Contains(values[resource], ".uses.side.") {
			parameter = "        {{- if hasKey .context.uses \"side\" }}\n" + parameter + "        {{- end }}\n"
		}
		reader += parameter
	}
	return exportedProvider{
		name:   "cloudformation",
		plugin: "testdata/cloudformation-two-boundary/catalog/cloudformation-renderer.plugin.yaml",
		suite: `  provides:
    protocol: https
    host: "!GetAtt Suite.TopicName"
    port: "443"
    console_host: "!Ref Suite"
    console_port: "8443"
  artifacts:
    template.yaml: |
      Resources:
        Suite:
          Type: AWS::SNS::Topic
      provides:
        host: !GetAtt Suite.TopicName
        console_host: !Ref Suite
`,
		reader: reader,
	}
}

// exportsOf returns what a CloudFormation stack exports: each export's name and
// the value it publishes.
func exportsOf(t *testing.T, stack map[string]any) map[string]string {
	t.Helper()
	exports := map[string]string{}
	outputs := mustCfnMap(t, stack, "Outputs")
	for name := range outputs {
		output := mustCfnMap(t, outputs, name)
		if export, linked := output["Export"].(map[string]any); linked {
			exports[fmt.Sprint(export["Name"])] = fmt.Sprint(output["Value"])
		}
	}
	return exports
}

// importOf returns the name of the export the reader's parameter imports.
func importOf(t *testing.T, stack map[string]any, resource string) string {
	t.Helper()
	parameter := mustCfnMap(t, mustCfnMap(t, stack, "Resources"), resource)
	return fmt.Sprint(mustCfnMap(t, mustCfnMap(t, parameter, "Properties"), "Value")["Fn::ImportValue"])
}

// TestExportedComponentAcrossBoundaries places the two components in two
// boundaries. A connection to the exported component carries across what one to
// the whole component carries: the same value into the other Terraform root, and
// the same export and import between two CloudFormation stacks, whether the
// consumer reads the connection or takes the value it delivers.
func TestExportedComponentAcrossBoundaries(t *testing.T) {
	t.Parallel()

	linked := []string{"Fn::ImportValue", "--dify--host"}
	for _, tc := range []struct {
		name     string
		provider exportedProvider
		from     string
		carries  []string
	}{
		{name: "terraform", provider: exportedTerraform, from: "host", carries: []string{"suite.example.com"}},
		{name: "cloudformation, read off the connection", provider: exportedCloudFormation, carries: linked},
		{name: "cloudformation, delivered", from: "host", carries: linked,
			provider: cloudFormationReading(map[string]string{"Host": `{{ .context.inject.env.HOST }}`})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			whole := pipelinetest.Build(t, exportedBuild{provider: tc.provider, app: connectedTo("dify", tc.from), apart: true}.input(t))
			exported := pipelinetest.Build(t, exportedBuild{provider: tc.provider, app: connectedTo("dify.api", tc.from), apart: true}.input(t))

			consumer := outputUnder(t, exported.Artifacts, "dist/two")
			for _, want := range tc.carries {
				if !strings.Contains(consumer, want) {
					t.Errorf("the consumer's output does not carry %q:\n%s", want, consumer)
				}
			}
			for _, boundary := range []string{"dist/one", "dist/two"} {
				if got, want := outputUnder(t, exported.Artifacts, boundary), outputUnder(t, whole.Artifacts, boundary); got != want {
					t.Errorf("%s differs from what a connection to the whole component builds:\n--- exported ---\n%s\n--- whole ---\n%s",
						boundary, got, want)
				}
			}
		})
	}
}

// TestExportedComponentTwoLinksOnOneSocket connects one consumer twice to one
// target, on one socket, from another stack. Each value is imported from the
// export publishing what its own connection reads, a key both connections read is
// exported once, and no placeholder is left.
func TestExportedComponentTwoLinksOnOneSocket(t *testing.T) {
	t.Parallel()

	sharedKey := cloudFormationReading(map[string]string{
		"Host":     `{{ .context.uses.main.provides.host }}`,
		"SideHost": `{{ .context.uses.side.provides.host }}`,
	})
	for _, tc := range []struct {
		name       string
		provider   exportedProvider
		main, side string
		publishes  map[string]string
		exports    int
	}{
		{name: "two exported components, a key each", provider: exportedCloudFormation,
			main: "dify.api", side: "dify.console", exports: 2,
			publishes: map[string]string{"Host": "TopicName", "ConsoleHost": "Ref"}},
		{name: "the whole component and one it exports, a key they share", provider: sharedKey,
			main: "dify", side: "dify.api", exports: 1,
			publishes: map[string]string{"Host": "TopicName", "SideHost": "TopicName"}},
		{name: "the whole component twice, a key they share", provider: sharedKey,
			main: "dify", side: "dify", exports: 1,
			publishes: map[string]string{"Host": "TopicName", "SideHost": "TopicName"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			app := connectedTo(tc.main, "") + "          side:\n            target: " + tc.side + "\n"
			result := pipelinetest.Build(t, exportedBuild{provider: tc.provider, app: app, apart: true}.input(t))

			producer, _ := findCfnStack(t, result.Artifacts, "dist/one")
			exports := exportsOf(t, producer)
			if len(exports) != tc.exports {
				t.Errorf("the producer exports %v; want %d export(s)", exports, tc.exports)
			}
			consumer, written := findCfnStack(t, result.Artifacts, "dist/two")
			for resource, want := range tc.publishes {
				if imported := importOf(t, consumer, resource); !strings.Contains(exports[imported], want) {
					t.Errorf("%s imports %q, which publishes %q; want the export of the value naming %s; exports: %v",
						resource, imported, exports[imported], want, exports)
				}
			}
			if strings.Contains(string(written), rendercore.CrossBoundaryLinkSentinelPrefix) {
				t.Errorf("the consumer's output keeps a link placeholder:\n%s", written)
			}
		})
	}
}
