// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//go:build integration

package main

// End-to-end proofs, through the real command tree, that what `aggrega import`
// drafts from a Terraform configuration builds back into a Terraform root
// module: the configuration is imported as the terraform core importer the
// binary carries, naming no target, over a workspace whose catalog folder holds
// the standard catalog, and `aggrega pin`, `aggrega pull`, `aggrega validate`
// and `aggrega build --verify-determinism` run over the drafts, none of which
// is edited. A value the import owes is answered in the answers file the import
// writes.

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/aggrega-ai/aggrega-cli/internal/embeddedentities"
	"github.com/aggrega-ai/aggrega-cli/internal/importops"
	"github.com/aggrega-ai/aggrega-cli/internal/importops/importopstest"
)

// terraformAnswers are the answers a case gives, by drafted file and key path.
type terraformAnswers map[string]map[string]string

// terraformSource copies the fixture directory testdata/terraform/<name> into a
// directory of its own, so no file an import writes beside its source reaches
// the repository, and returns the copy's absolute path.
func terraformSource(t *testing.T, name string) string {
	t.Helper()
	return armTemplateSource(t, filepath.Join(terraformFixtureDir(t), filepath.FromSlash(name)))
}

// terraformImportAndAnswer imports the configuration at source into a fresh
// workspace holding the standard catalog at hub and returns its root. Where
// answers is empty the import succeeds; otherwise it exits 1 writing an
// answers file listing exactly the values answers names, each unanswered, and
// a sync of the drafts over the file answered succeeds, so no draft is edited.
func terraformImportAndAnswer(t *testing.T, hub, source string, answers terraformAnswers) string {
	t.Helper()
	root := armBuildWorkspace(t, hub)
	code, stdout, commentary, process := runImportAtTheRoot(t, root, source)
	if len(answers) == 0 {
		if code != 0 {
			t.Fatalf("the import exited %d:\n%s\n%s\n%s", code, stdout, commentary, process)
		}
		return root
	}
	if code != 1 {
		t.Fatalf("the import owing values exited %d, want 1:\n%s\n%s\n%s", code, stdout, commentary, process)
	}
	answersPath := filepath.Join(source, importops.AnswersFileName)
	body, err := os.ReadFile(answersPath)
	if err != nil {
		t.Fatalf("read the answers file the import wrote: %v", err)
	}
	var listed terraformAnswers
	if err := yaml.Unmarshal(body, &listed); err != nil {
		t.Fatalf("the answers file does not read as drafted files of key paths: %v\n%s", err, body)
	}
	unanswered := terraformAnswers{}
	for file, keys := range answers {
		unanswered[file] = map[string]string{}
		for key := range keys {
			unanswered[file][key] = ""
		}
	}
	if !reflect.DeepEqual(listed, unanswered) {
		t.Fatalf("the answers file lists %v, want exactly %v, unanswered", listed, unanswered)
	}
	answered, err := yaml.Marshal(answers)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(answersPath, answered, 0o644); err != nil {
		t.Fatal(err)
	}
	if code, stdout, commentary, process := runImportAtTheRoot(t, root, source, "--sync"); code != 0 {
		t.Fatalf("the answered sync exited %d:\n%s\n%s\n%s", code, stdout, commentary, process)
	}
	return root
}

// pinDraftedModules runs `aggrega pin` over each Recipe the import drafted
// whose module sits beside it, as the Recipe's own comment directs, the
// working directory being the workspace root. extra are arguments added to each
// pin.
func pinDraftedModules(t *testing.T, root string, extra ...string) {
	t.Helper()
	for _, rel := range writtenRecipes(t, root) {
		mustRunDriftCommand(t, "the pin of "+rel, append([]string{"pin", rel}, extra...)...)
	}
}

// writtenRecipes returns the Recipes the import drafted beneath root that no
// pin has yet recorded, by path relative to it.
func writtenRecipes(t *testing.T, root string) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(root, "catalog", "recipe", "terraform", "*", "*", "recipe.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var recipes []string
	for _, path := range paths {
		if _, err := os.Stat(filepath.Join(filepath.Dir(path), "entity.lock")); err == nil {
			continue
		}
		if !strings.Contains(string(mustReadFile(t, path)), "Draft Recipe realizing") {
			continue
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			t.Fatal(err)
		}
		recipes = append(recipes, filepath.ToSlash(rel))
	}
	slices.Sort(recipes)
	return recipes
}

// buildTheTerraformDrafts pins the drafted modules, pulls, validates the
// catalog and the Release and builds with the determinism check, as run at the
// workspace root. extra are arguments added to the pins and the pull.
func buildTheTerraformDrafts(t *testing.T, root string, extra ...string) {
	t.Helper()
	t.Chdir(root)
	pinDraftedModules(t, root, extra...)
	mustRunDriftCommand(t, "the pull", append([]string{"pull", "--release", "release.yaml"}, extra...)...)
	mustRunDriftCommand(t, "the validation of the catalog", "validate")
	mustRunDriftCommand(t, "the validation of the Release", "validate", "--release", "release.yaml")
	mustRunDriftCommand(t, "the build", "build", "--release", "release.yaml", "--verify-determinism")
}

// terraformBuild imports the fixture, builds the drafts and returns the
// workspace's root.
func terraformBuild(t *testing.T, hub, fixture string, answers terraformAnswers) string {
	t.Helper()
	root := terraformImportAndAnswer(t, hub, terraformSource(t, fixture), answers)
	buildTheTerraformDrafts(t, root)
	return root
}

// moduleBlocks returns the names of the module blocks the built root
// configuration declares, in the order it writes them.
func moduleBlocks(t *testing.T, root string) []string {
	t.Helper()
	body := mustReadFile(t, filepath.Join(root, "dist", "terraform", "aggrega.modules.tf"))
	var names []string
	for _, m := range regexp.MustCompile(`(?m)^module "([^"]+)" \{`).FindAllStringSubmatch(string(body), -1) {
		names = append(names, m[1])
	}
	return names
}

// aggregateComponentNames returns the names under spec.components of the
// Aggregate the import drafted in root, in the order the file declares them.
func aggregateComponentNames(t *testing.T, root string) []string {
	t.Helper()
	var doc yaml.Node
	if err := yaml.Unmarshal(mustReadFile(t, filepath.Join(root, "aggregate.yaml")), &doc); err != nil {
		t.Fatal(err)
	}
	var names []string
	if len(doc.Content) == 1 {
		if components := mappingValue(mappingValue(doc.Content[0], "spec"), "components"); components != nil {
			for i := 0; i+1 < len(components.Content); i += 2 {
				names = append(names, components.Content[i].Value)
			}
		}
	}
	if len(names) == 0 {
		t.Fatal("the drafted Aggregate declares no components")
	}
	return names
}

// builtFile reads the file at path beneath the built boundary's directory.
func builtFile(t *testing.T, root, path string) string {
	t.Helper()
	return string(mustReadFile(t, filepath.Join(root, "dist", "terraform", filepath.FromSlash(path))))
}

// builtBoundaryText returns every file a build wrote beneath the output
// directory, each under its path.
func builtBoundaryText(t *testing.T, root string) string {
	t.Helper()
	var all strings.Builder
	err := filepath.WalkDir(filepath.Join(root, "dist"), func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return walkErr
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		all.WriteString(path + "\n" + string(body) + "\n")
		return nil
	})
	if err != nil {
		t.Fatalf("read the built files: %v", err)
	}
	return all.String()
}

// terraformDrafts reads every file an import wrote beneath root that is not a
// copy of the standard catalog, by path.
func terraformDrafts(t *testing.T, root string) map[string]string {
	t.Helper()
	drafts := map[string]string{}
	for _, name := range []string{"aggregate.yaml", "release.yaml", "manifest.yaml"} {
		drafts[name] = string(mustReadFile(t, filepath.Join(root, name)))
	}
	recipes, err := filepath.Glob(filepath.Join(root, "catalog", "recipe", "terraform", "*", "0.1.0", "recipe.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, recipe := range recipes {
		body := string(mustReadFile(t, recipe))
		if !strings.Contains(body, "Draft Recipe realizing") {
			continue
		}
		rel, err := filepath.Rel(root, recipe)
		if err != nil {
			t.Fatal(err)
		}
		drafts[filepath.ToSlash(rel)] = body
	}
	return drafts
}

// TestTerraformImportBuildsBack imports one configuration of each cloud with no
// target and builds the drafts. Every configuration declares a variable whose
// default is null, which the drafted Aggregate leaves out without failing to
// validate or build. The Amazon configuration owes the two messages of a
// guardrail, which the case gives in the answers file the import writes. Each
// root module holds every mapped instance as its Recipe renders it, the
// resource drafted from the source as a module of its own and nothing for the
// substrate the operator owns. The Amazon root module carries the source's
// text written with a doubled dollar sign, which Terraform reads as the text
// ${literal}, as it was written, both through the Amazon Cognito Recipe, which
// escapes the values it reads, and through the resource drafted from the
// source, and the text {{ braces }} as written. Two imports and two builds
// write byte-identical drafts and output.
func TestTerraformImportBuildsBack(t *testing.T) {
	embeddedentities.Require(t)
	withCLIRegistrations(t, nil)
	importopstest.CarryImporters(t, terraformImporterURI)
	isolateFromThisMachine(t)
	hub := siblingCatalogRootForExamples(t)

	cases := []struct {
		fixture string
		answers terraformAnswers
		modules []string
		// parameter is the variable the configuration declares with a null
		// default, which an instance reads.
		parameter string
		// carries are the files of the built boundary and the text each holds.
		carries map[string][]string
		// absent is text no built file holds.
		absent []string
	}{
		{
			fixture: "build-back/aws",
			answers: terraformAnswers{"aggregate.yaml": {
				"spec.components.safe.values.blocked_input_messaging":   "The request is blocked.",
				"spec.components.safe.values.blocked_outputs_messaging": "The answer is blocked.",
			}},
			modules:   []string{"greeting", "ledger", "orders", "safe", "users"},
			parameter: "ledger_database",
			carries: map[string][]string{
				"aggrega.modules.tf": {`value = "hello {{ name }}, the text $${keep} stays"`},
				"modules/users/main.tf": {
					`aws_cognito_user_pool`, `tags           = {"note":"keeps $${literal} and {{ braces }}","team":"orders"}`,
				},
				"modules/ledger/main.tf": {`aws_db_instance`},
				"modules/safe/main.tf":   {`aws_bedrock_guardrail`, `The request is blocked.`, `The answer is blocked.`},
			},
			absent: []string{"aws_vpc", "10.0.0.0/16"},
		},
		{
			fixture:   "build-back/azure",
			modules:   []string{"api", "archive", "settings"},
			parameter: "settings_name",
			carries: map[string][]string{
				"aggrega.modules.tf": {`keeps $${literal} and {{ braces }}`, `"resource_group_name":"rg-orders"`},
			},
			absent: []string{"azurerm_resource_group"},
		},
		{
			fixture:   "build-back/google",
			modules:   []string{"api", "jobs", "orders", "token"},
			parameter: "queue_name",
			carries: map[string][]string{
				"aggrega.modules.tf":         {`"project_id":"acme-orders"`, `secret_id = "orders-token"`},
				"modules/token/main.tf.json": {`"auto": {}`, `"labels": "${var.labels}"`},
			},
		},
	}
	for _, tc := range cases {
		t.Run(filepath.Base(tc.fixture), func(t *testing.T) {
			first := terraformBuild(t, hub, tc.fixture, tc.answers)
			got := moduleBlocks(t, first)
			if sorted := slices.Sorted(slices.Values(got)); !slices.Equal(sorted, tc.modules) {
				t.Errorf("the root module declares %v, want %v", sorted, tc.modules)
			}
			if want := aggregateComponentNames(t, first); !slices.Equal(got, want) {
				t.Errorf("the root module declares %v, want the order the Aggregate declares its components, %v", got, want)
			}
			for path, texts := range tc.carries {
				body := builtFile(t, first, path)
				for _, text := range texts {
					if !strings.Contains(body, text) {
						t.Errorf("%s does not hold %q:\n%s", path, text, body)
					}
				}
			}
			built := builtBoundaryText(t, first)
			for _, text := range tc.absent {
				if strings.Contains(built, text) {
					t.Errorf("the built boundary holds %q, which nothing the source declares asks for", text)
				}
			}
			aggregate := string(mustReadFile(t, filepath.Join(first, "aggregate.yaml")))
			if want := "  parameters:\n    " + tc.parameter + ":\n      type: string\n"; !strings.Contains(aggregate, want) ||
				!strings.Contains(aggregate, "      default: null\n") ||
				!strings.Contains(aggregate, "{{ .parameters."+tc.parameter+" }}") {
				t.Errorf("the Aggregate does not declare the optional variable %s as a parameter whose default is null, "+
					"read by the instance that takes its value:\n%s", tc.parameter, aggregate)
			}

			second := terraformBuild(t, hub, tc.fixture, tc.answers)
			if a, b := terraformDrafts(t, first), terraformDrafts(t, second); !reflect.DeepEqual(a, b) {
				t.Errorf("two imports of one configuration drafted different files:\n%v\nagainst\n%v", a, b)
			}
			if a, b := treeFingerprint(t, filepath.Join(first, "dist")), treeFingerprint(t, filepath.Join(second, "dist")); !reflect.DeepEqual(a, b) {
				t.Errorf("two builds of one configuration wrote different files")
			}
		})
	}
}

// TestTerraformFromSourceDraftReceivesNeighbourValue imports a configuration
// whose resources the catalog maps no Component to, one reading the value of
// another, and builds the drafts after the pins: the root configuration's
// module of the reading resource carries the other's output in the variable
// the import injected it at.
func TestTerraformFromSourceDraftReceivesNeighbourValue(t *testing.T) {
	embeddedentities.Require(t)
	withCLIRegistrations(t, nil)
	importopstest.CarryImporters(t, terraformImporterURI)
	isolateFromThisMachine(t)
	hub := siblingCatalogRootForExamples(t)

	root := terraformBuild(t, hub, "from-source", nil)
	got := moduleBlocks(t, root)
	if sorted, want := slices.Sorted(slices.Values(got)), []string{"api", "office", "schema", "users"}; !slices.Equal(sorted, want) {
		t.Fatalf("the root module declares %v, want %v", sorted, want)
	}
	if want := aggregateComponentNames(t, root); !slices.Equal(got, want) {
		t.Fatalf("the root module declares %v, want the order the Aggregate declares its components, %v", got, want)
	}
	modules := builtFile(t, root, "aggrega.modules.tf")
	block := modules[strings.Index(modules, `module "api"`):strings.Index(modules, `module "office"`)]
	if !regexp.MustCompile(`(?m)^  schema\s+= "\$\{module\.schema\.value\}"$`).MatchString(block) {
		t.Errorf("module \"api\" does not carry the output of module \"schema\" in the variable it was injected at:\n%s", block)
	}
}

// gitModuleRepository lays a bare git repository at a fresh directory holding
// the module files and tagged ref, and returns the repository's directory. The
// repository is read through a file URL, so nothing reaches the network.
func gitModuleRepository(t *testing.T, ref string, files map[string]string) string {
	t.Helper()
	work := t.TempDir()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(work, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bare := filepath.Join(t.TempDir(), "module.git")
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.email=author@example.com", "-c", "user.name=Author",
			"-c", "init.defaultBranch=main"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	git(work, "init", "-q")
	git(work, "add", ".")
	git(work, "commit", "-q", "-m", "module")
	git(work, "tag", ref)
	git(work, "clone", "-q", "--bare", work, bare)
	return bare
}

// TestTerraformWrappedModuleBuildsFromALocalGitRepository imports a
// configuration calling a module from a git repository no row maps, the
// repository read through a file URL: the import drafts a Recipe wrapping the
// module at that address and tag, which is pinned, pulled and built, and a
// resource reading the module's output receives it through the root
// configuration.
func TestTerraformWrappedModuleBuildsFromALocalGitRepository(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	embeddedentities.Require(t)
	withCLIRegistrations(t, nil)
	importopstest.CarryImporters(t, terraformImporterURI)
	isolateFromThisMachine(t)
	hub := siblingCatalogRootForExamples(t)

	repo := gitModuleRepository(t, "v1.0.0", map[string]string{"main.tf": `variable "name" {
  type = string
}

resource "aws_sqs_queue" "this" {
  name = var.name
}

output "queue_url" {
  value = aws_sqs_queue.this.url
}
`})
	source := terraformSource(t, "wrapped")
	configuration := string(mustReadFile(t, filepath.Join(source, "main.tf")))
	if err := os.WriteFile(filepath.Join(source, "main.tf"),
		[]byte(strings.ReplaceAll(configuration, "REPOSITORY", "git::file://"+filepath.ToSlash(repo)+"?ref=v1.0.0")), 0o644); err != nil {
		t.Fatal(err)
	}
	root := terraformImportAndAnswer(t, hub, source, nil)
	// The workspace is offline, which refuses every fetch; the file URL the
	// Recipe names is read from this machine, so the steps that fetch it run
	// with the network allowed.
	buildTheTerraformDrafts(t, root, "--offline=false")

	if got, want := moduleBlocks(t, root), []string{"jobs", "jobs-url"}; !slices.Equal(got, want) {
		t.Fatalf("the root module declares %v, want %v", got, want)
	}
	modules := builtFile(t, root, "aggrega.modules.tf")
	if !strings.Contains(modules, `value = "${module.jobs.queue_url}"`) {
		t.Errorf("the root configuration does not hand the wrapped module's output to its reader:\n%s", modules)
	}
	if got := builtBoundaryText(t, root); !strings.Contains(got, "aws_sqs_queue") {
		t.Errorf("the build holds no file of the wrapped module's own")
	}
}
