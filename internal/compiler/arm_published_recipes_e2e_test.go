// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// End-to-end coverage of the published arm catalog entities that build offline,
// read from the aggrega-hub repository checked out beside this one and built
// through the real pipeline and the real compiled Wasm guest.
//
// The Recipes that wrap a module of the Azure Verified Modules programme source
// a template from a pinned git repository, which a build without a lockfile
// cannot fetch; the renderer's tests hold those against a seeded copy of each
// module's parameter declarations. What builds here are the entities that carry
// their own template: the Key Vault secret FeatureRecipe and the API Management
// Recipe, whose output is read.
//
// These tests skip when the sibling catalog is absent.

package compiler_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/libraryimport"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/pipeline/pipelinetest"
	"github.com/aggrega-ai/aggrega-cli/internal/wasmtest"
	"github.com/aggrega-ai/aggrega-cli/pkg/catalog"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// armPublishedDir is the fixture workspace: an Aggregate per case, one Manifest
// mapping the arm Recipes and the Key Vault secret FeatureRecipe, and a Release
// per case.
const armPublishedDir = "testdata/arm-published"

// armPublishedHub names a path inside the sibling catalog.
func armPublishedHub(p string) string { return flowEscapeHub + "/" + p }

// armPublishedCatalogPaths are the entities the cases resolve from the sibling
// catalog: the gateway and PostgreSQL Components with their arm Recipes, the
// secret Features with the Key Vault FeatureRecipe, the cloudformation
// FeatureRecipes that realize the two generating Features on another capability
// (so a halt on arm names what exists elsewhere), and the schema library their
// values reference. The rendering Plugin is the shared fixture's, whose guest
// resolves from the binary's embedded set.
func armPublishedCatalogPaths() []string {
	return []string{
		"testdata/arm-catalog/arm-renderer.plugin.yaml",
		armPublishedHub("component/core/gateway/azure-api-management/1.0.0/component.yaml"),
		armPublishedHub("component/core/datastore/postgres/1.0.0/component.yaml"),
		armPublishedHub("recipe/arm/azure-api-management/1.0.0/recipe.yaml"),
		armPublishedHub("recipe/arm/postgres-flexible-server/1.0.0/recipe.yaml"),
		armPublishedHub("feature/core/referenced-secret/1.0.0/feature.yaml"),
		armPublishedHub("feature/core/generated-secret/1.0.0/feature.yaml"),
		armPublishedHub("feature/core/random-password/1.0.0/feature.yaml"),
		armPublishedHub("feature-recipe/arm/key-vault-secret/1.0.0/recipe.yaml"),
		armPublishedHub("feature-recipe/cloudformation/generated-secret/1.0.0/recipe.yaml"),
		armPublishedHub("feature-recipe/cloudformation/random-password/1.0.0/recipe.yaml"),
		armPublishedHub("schemalibrary/base-components/1.0.0/library.yaml"),
	}
}

func armPublishedInput(t *testing.T, release string) pipelinetest.Input {
	t.Helper()
	wasmtest.SkipWithoutSiblings(t, flowEscapeHub)
	return pipelinetest.Input{
		ReleasePath:  filepath.Join(armPublishedDir, release),
		CatalogPaths: armPublishedCatalogPaths(),
	}
}

// TestArmGeneratingSecretFormsHaltByName builds a PostgreSQL database whose
// password slot takes each Feature that generates a secret. No arm FeatureRecipe
// realizes either: the template a Release deploys cannot hold a generated value
// without writing it, so the build halts at recipe resolution, with the halt
// naming the capability.
func TestArmGeneratingSecretFormsHaltByName(t *testing.T) {
	t.Parallel()

	for _, feature := range []string{"generated-secret", "random-password"} {
		t.Run(feature, func(t *testing.T) {
			t.Parallel()
			_, err := pipelinetest.BuildE(t, armPublishedInput(t, "release-postgres-"+feature+".yaml"))
			if err == nil {
				t.Fatalf("a build attaching core/%s on arm succeeded, want a halt at recipe resolution", feature)
			}
			if !errors.Is(err, catalog.ErrNoRecipeResolved()) {
				t.Fatalf("the build failed with %s, want a halt wrapping the no-recipe-resolved condition", cerrors.CauseChain(err))
			}
			chain := cerrors.CauseChain(err)
			for _, want := range []string{"core/" + feature, `"arm"`} {
				if !strings.Contains(chain, want) {
					t.Errorf("the halt does not name %s:\n%s", want, chain)
				}
			}
		})
	}
}

// armGatewayTemplate builds one gateway Release and returns the resources of the
// template it assembled.
func armGatewayTemplate(t *testing.T, release string) map[string]any {
	t.Helper()
	result := pipelinetest.Build(t, armPublishedInput(t, release))
	template, _ := findArmTemplate(t, result.Artifacts, "stack")
	return armSection(t, template, "resources")
}

// armResource returns one resource of a decoded template section by symbolic
// name, failing the test when it is absent.
func armResource(t *testing.T, resources map[string]any, symbol string) map[string]any {
	t.Helper()
	body, ok := resources[symbol].(map[string]any)
	if !ok {
		t.Fatalf("the template declares no resource %q; it declares %v", symbol, mapKeys(resources))
	}
	return body
}

// TestArmFragmentEntitiesBuild builds the API Management Recipe with and
// without a provider key and reads what it wrote. With the key attached through
// the Key Vault secret FeatureRecipe, the template writes a named value the
// instance reads from that secret and the backend sends it; without, it writes
// neither and the policy authenticates with the instance's managed identity. The
// instance itself is declared as an existing resource and never deployed.
func TestArmFragmentEntitiesBuild(t *testing.T) {
	t.Parallel()

	t.Run("provider key by Key Vault reference", func(t *testing.T) {
		t.Parallel()
		resources := armGatewayTemplate(t, "release-gateway-key.yaml")

		instance := armResource(t, resources, "GatewayInstance")
		if instance["existing"] != true {
			t.Errorf("the instance is declared %v, want an existing resource", instance["existing"])
		}
		named := armResource(t, resources, "GatewayNamedValue")
		props, _ := named["properties"].(map[string]any)
		keyVault, _ := props["keyVault"].(map[string]any)
		identifier, _ := keyVault["secretIdentifier"].(string)
		for _, want := range []string{"kv-models", "openai-key", "environment().suffixes.keyvaultDns"} {
			if !strings.Contains(identifier, want) {
				t.Errorf("the named value's secret identifier %q does not carry %q", identifier, want)
			}
		}
		if props["secret"] != true {
			t.Errorf("the named value is not marked secret: %v", props["secret"])
		}
		backend := armResource(t, resources, "GatewayBackend")
		backendProps, _ := backend["properties"].(map[string]any)
		credentials, _ := backendProps["credentials"].(map[string]any)
		header, _ := credentials["header"].(map[string]any)
		if _, sent := header["api-key"]; !sent {
			t.Errorf("the backend sends no api-key header; its credentials are %v", credentials)
		}
		policy := armResource(t, resources, "GatewayPolicy")
		policyProps, _ := policy["properties"].(map[string]any)
		if value, _ := policyProps["value"].(string); strings.Contains(value, "authentication-managed-identity") {
			t.Errorf("the policy authenticates with the managed identity while a provider key is attached:\n%s", value)
		}
		for _, symbol := range []string{"GatewayApi", "GatewayOperation"} {
			armResource(t, resources, symbol)
		}
	})

	t.Run("managed identity", func(t *testing.T) {
		t.Parallel()
		resources := armGatewayTemplate(t, "release-gateway-identity.yaml")

		for _, absent := range []string{"GatewayNamedValue"} {
			if _, present := resources[absent]; present {
				t.Errorf("the template declares %q with no provider key attached", absent)
			}
		}
		backend := armResource(t, resources, "GatewayBackend")
		backendProps, _ := backend["properties"].(map[string]any)
		if _, carries := backendProps["credentials"]; carries {
			t.Errorf("the backend carries credentials with no provider key attached: %v", backendProps["credentials"])
		}
		policy := armResource(t, resources, "GatewayPolicy")
		policyProps, _ := policy["properties"].(map[string]any)
		if value, _ := policyProps["value"].(string); !strings.Contains(value, "authentication-managed-identity") {
			t.Errorf("the policy does not authenticate with the managed identity:\n%s", value)
		}
	})
}

// armFeaturesReadPattern matches a read of the attachment set in a mapping's
// template text, in any spelling that names it: `.features` not continued by
// `.<name>` (ranging over it, defaulting it to a dictionary, handing it whole to
// a function), and the key "features" named as a string
// (`optional . "features" dict`, `index $edge "features"`, `dig "features"`). A
// template that binds the set to a variable is flagged at the binding, since
// binding the set is the read. The scan reads template text and does not
// evaluate it: a dot that is the root context only in some positions (`toJson .`
// inside a `with`, `range $k, $v := .`) is indistinguishable from a sub-value by
// its text, so a set dumped through the bare root context is not seen.
var armFeaturesReadPattern = regexp.MustCompile("\\.features(?:[^.A-Za-z_]|$)|[\"'`]features[\"'`]")

// armLeafOfSetPattern matches a read of one named leaf through a nil-safe
// lookup of the set, `optional (optional $ "features" dict) "backup" nil`: a
// Release with no attachment has no `features` key, so this is the exact-leaf
// read spelled so that it does not fail there. The leaf is a string literal
// written directly under `features`, the outer `optional` stands right before the
// inner lookup, and a default follows the literal; the same lookup as an
// argument to any other function reads the set.
var armLeafOfSetPattern = regexp.MustCompile(`optional \(optional [^()\s]+ "features" dict\) "[A-Za-z0-9_]+" [^\s()}]+`)

// armSetRead returns the span of the first read of the attachment set in text,
// leaving a literal-leaf read through a nil-safe lookup out of account.
func armSetRead(text string) []int {
	masked := armLeafOfSetPattern.ReplaceAllStringFunc(text, func(m string) string { return strings.Repeat(" ", len(m)) })
	return armFeaturesReadPattern.FindStringIndex(masked)
}

// armSetReadExemption names one MappingLibrary entry that may range over the
// attachment set, and why. It applies to a Recipe that imports that entry, never
// to a Recipe's own valuesMapping.
type armSetReadExemption struct {
	library, version, entry, reason string
}

// armSetReadExemptions lists the entries that range over the attachment set. A
// Recipe states which attachments it supports as architecture; these entries
// serve every container Recipe, so they walk whatever attached and refuse or
// label from its names, types and labels. An exempt entry also covers the
// entries it chains to, since the scan reads the terminal template of the entry
// a Recipe imports. Each listed entry must account for at least one finding, so
// an entry that stops ranging, or is renamed, fails the test until its
// exemption is removed.
var armSetReadExemptions = []armSetReadExemption{
	{"ContainerAppParameters", "2.1.0", "AppParameters", "ranges over the attachments to refuse a public ingress on an attached Feature that forbids it, a secret reference that names no declared secret, and a secret of a kind the platform cannot read, and to label what is attached; it prints no attachment value"},
	{"ContainerAppParameters", "2.1.0", "JobParameters", "ranges over the attachments for the same refusals and labels as AppParameters, for a Recipe that runs a job"},
}

// armSetReadFinding is one mapping that reads the attachment set. library,
// version and entry are set for a finding through an imported entry, and empty
// for a Recipe's own mapping.
type armSetReadFinding struct {
	message                 string
	library, version, entry string
}

// armExempt reports whether finding falls under one of exemptions and, if so,
// records that exemption as used.
func armExempt(finding armSetReadFinding, exemptions []armSetReadExemption, used map[int]bool) bool {
	if finding.entry == "" {
		return false
	}
	for i, e := range exemptions {
		if e.library == finding.library && e.version == finding.version && e.entry == finding.entry {
			used[i] = true
			return true
		}
	}
	return false
}

// armUnexempted returns the messages of the findings no exemption covers, then a
// message for each exemption that covered none.
func armUnexempted(findings []armSetReadFinding, exemptions []armSetReadExemption) []string {
	used := map[int]bool{}
	var out []string
	for _, finding := range findings {
		if !armExempt(finding, exemptions, used) {
			out = append(out, finding.message)
		}
	}
	for i, e := range exemptions {
		if !used[i] {
			out = append(out, fmt.Sprintf("the exemption for %s %s entry %s matches no finding: remove it", e.library, e.version, e.entry))
		}
	}
	return out
}

// armImportedMapping resolves a `<Library>[:<version>]#/mappings/<Entry>` import
// to the template text the compiler renders for it, through the same resolver a
// build uses, so a chain of field-root `$import:` entries ends at the terminal
// template exactly as it does there. The library is the version a bare reference
// selects, from the catalog's own selection. entryID names the entry the Recipe
// imports. problem is empty on success and otherwise carries the resolver's own
// refusal, so the caller reports it.
func armImportedMapping(libs map[string]types.MappingLibrary, ref string) (text, entryID, problem string) {
	if library, entry, ok := libraryimport.SplitRef(ref, "/mappings/"); ok {
		entryID = library + "#/mappings/" + entry
	}
	text, err := libraryimport.Mapping(ref, libs, nil)
	if err != nil {
		return "", entryID, "imports " + ref + ": " + err.Error()
	}
	return text, entryID, ""
}

// armWholeFeatureReads returns, for every Recipe and FeatureRecipe file under
// the arm directories of the catalog at hub, the findings for a valuesMapping
// that reads the attachment set other than by exact leaf. A valuesMapping that
// imports a MappingLibrary entry is scanned as that entry's template text, and a
// finding names the Recipe and the entry. A file that does not parse, whose
// valuesMapping is neither a string nor such an import, or whose import names a
// library or entry that is absent is reported as a finding as well, so a file the
// scan cannot read never reads as clean.
func armWholeFeatureReads(hub string) (findings []armSetReadFinding, scanned int, err error) {
	// Entries that fail to index are passed over; an import that needed one is
	// then reported as unresolvable.
	cat, _, err := catalog.LoadPassOneTolerant(hub, "", hub)
	if err != nil {
		return nil, 0, err
	}
	libraries := cat.DefaultLibraries().Mappings
	for _, dir := range []string{"recipe/arm", "feature-recipe/arm"} {
		root := filepath.Join(hub, dir)
		if _, statErr := os.Stat(root); errors.Is(statErr, os.ErrNotExist) {
			continue
		}
		walkErr := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || d.Name() != "recipe.yaml" {
				return nil
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			scanned++
			var doc struct {
				Spec struct {
					ValuesMapping any `yaml:"valuesMapping"`
				} `yaml:"spec"`
			}
			if err := yaml.Unmarshal(raw, &doc); err != nil {
				findings = append(findings, armSetReadFinding{message: fmt.Sprintf("%s does not parse: %v", path, err)})
				return nil
			}
			switch mapping := doc.Spec.ValuesMapping.(type) {
			case nil:
			case string:
				if loc := armSetRead(mapping); loc != nil {
					findings = append(findings, armSetReadFinding{message: fmt.Sprintf("%s: valuesMapping reads the attachment set other than by exact leaf, at %q", path, mapping[loc[0]:min(len(mapping), loc[1]+24)])})
				}
			case map[string]any:
				ref, _ := mapping["$import"].(string)
				if len(mapping) != 1 || ref == "" {
					findings = append(findings, armSetReadFinding{message: fmt.Sprintf("%s: valuesMapping is a map the scan cannot read: %v", path, mapping)})
					return nil
				}
				text, entryID, problem := armImportedMapping(libraries, ref)
				if problem != "" {
					findings = append(findings, armSetReadFinding{message: fmt.Sprintf("%s: valuesMapping %s", path, problem)})
					return nil
				}
				if loc := armSetRead(text); loc != nil {
					finding := armSetReadFinding{message: fmt.Sprintf("%s: valuesMapping imports %s, which reads the attachment set other than by exact leaf, at %q", path, entryID, text[loc[0]:min(len(text), loc[1]+24)])}
					if library, entry, ok := libraryimport.SplitRef(ref, "/mappings/"); ok {
						finding.library, finding.entry = library, entry
						finding.version = libraries[library].Metadata.Version
					}
					findings = append(findings, finding)
				}
			default:
				findings = append(findings, armSetReadFinding{message: fmt.Sprintf("%s: valuesMapping is a %T, which the scan cannot read", path, mapping)})
			}
			return nil
		})
		if walkErr != nil {
			return nil, scanned, walkErr
		}
	}
	sort.Slice(findings, func(i, j int) bool { return findings[i].message < findings[j].message })
	return findings, scanned, nil
}

// TestArmRecipesReadAttachmentsByExactLeaf holds that a Recipe's own
// valuesMapping reads attachment values by exact leaf, `.features.<name>...`, so
// a reader of the Recipe sees which attachment each value comes from. It reads
// the set whole in no spelling: ranging over it, defaulting it to a dictionary,
// naming the key "features" in `optional`, `index` or `dig`, or binding it to a
// variable. One named leaf read through a nil-safe lookup, `optional (optional $
// "features" dict) "backup" nil`, is an exact-leaf read: a Release with no
// attachment has no `features` key.
//
// A MappingLibrary entry may range over the attachment set, to refuse a
// combination or to label what is attached. Such an entry is exempt by name in
// armSetReadExemptions, with its reason, and only for the Recipes that import it.
// An exemption that covers no finding fails the test.
//
// The convention is not what keeps a literal from binding. The compiler marks a
// mapping's output sensitive by evaluating it: once as authored, then again with
// every value the withheld set names replaced, and a mapping whose output is the
// same in each is not marked. A loop that reads only attachment names, types or
// labels leaves the output unchanged and marks nothing; a mapping that prints a
// declared-sensitive leaf is marked wherever it reads it from. A fragment
// Recipe's artifact is not a valuesMapping and may test an attachment's presence.
//
// The scan proves itself first: over a copy of the tree it must name a Recipe
// for each spelling of a set read and for a Recipe importing an entry that reads
// the set, directly or through a chain, and name none that reads one leaf or
// imports an entry that does. An exemption covers the finding of the entry it
// names and no other, and a stale exemption is reported.
func TestArmRecipesReadAttachmentsByExactLeaf(t *testing.T) {
	t.Parallel()

	planted := t.TempDir()
	var plantedPaths []string
	write := func(rel, mapping string) string {
		path := filepath.Join(planted, rel, "recipe.yaml")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("creating the planted directory: %v", err)
		}
		body := "spec:\n  valuesMapping: |\n    " + strings.ReplaceAll(mapping, "\n", "\n    ") + "\n"
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatalf("writing the planted Recipe: %v", err)
		}
		plantedPaths = append(plantedPaths, path)
		return path
	}
	ranged := write("recipe/arm/ranged/1.0.0", "{{- range $name, $_ := (default dict .features) }}\nkind: {{ $name }}\n{{- end }}")
	defaulted := write("recipe/arm/defaulted/1.0.0", "{{- $f := default dict .features }}\nkind: x")
	optionalDot := write("recipe/arm/optional-dot/1.0.0", "{{- range $name, $_ := optional . \"features\" dict }}\nkind: {{ $name }}\n{{- end }}")
	indexed := write("recipe/arm/indexed/1.0.0", "{{- range $name, $_ := index $ \"features\" }}\nkind: {{ $name }}\n{{- end }}")
	aliased := write("recipe/arm/aliased/1.0.0", "{{- $features := default dict (optional . \"features\" dict) }}\nkind: {{ len $features }}")
	bare := write("recipe/arm/bare/1.0.0", "kind: {{ .features }}")
	nilSafePrintf := write("recipe/arm/nil-safe-printf/1.0.0", "kind: {{ printf \"%v %s\" (optional $ \"features\" dict) \"x\" }}")
	nilSafeDict := write("recipe/arm/nil-safe-dict/1.0.0", "kind: {{ dict \"k\" (optional $ \"features\" dict) \"v\" 1 | toJson }}")
	nilSafeList := write("recipe/arm/nil-safe-list/1.0.0", "kind: {{ list (optional $ \"features\" dict) \"a\" | toJson }}")
	nilSafeLeaf := write("recipe/arm/nil-safe-leaf/1.0.0", "{{- with optional (optional $ \"features\" dict) \"backup\" nil -}}\nkind: {{ .type }}\n{{- end }}")
	nilSafeSet := write("recipe/arm/nil-safe-set/1.0.0", "{{- range $name, $_ := (optional $ \"features\" dict) -}}\nkind: {{ $name }}\n{{- end }}")
	nilSafeVariable := write("recipe/arm/nil-safe-variable/1.0.0", "{{- with optional (optional $ \"features\" dict) $leaf nil -}}\nkind: x\n{{- end }}")
	handedOn := write("recipe/arm/handed-on/1.0.0", "{{- $out := toJson .features }}\nkind: x")
	nilSafeComputed := write("recipe/arm/nil-safe-computed/1.0.0", "{{- with optional (optional $ \"features\" dict) (printf \"%s\" \"backup\") nil -}}\nkind: x\n{{- end }}")
	rootRanged := write("recipe/arm/root-ranged/1.0.0", "{{- range $name, $_ := $.features }}\nkind: {{ $name }}\n{{- end }}")
	exact := write("recipe/arm/exact/1.0.0", "kind: \"{{ .features.password.type }}\"\nsecret: \"{{ .features.password.provides.name }}\"")
	writeImport := func(rel, ref string) string {
		path := filepath.Join(planted, rel, "recipe.yaml")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("creating the planted directory: %v", err)
		}
		body := "spec:\n  valuesMapping:\n    $import: " + ref + "\n"
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatalf("writing the planted Recipe: %v", err)
		}
		plantedPaths = append(plantedPaths, path)
		return path
	}
	libraryPath := filepath.Join(planted, "mappinglibrary", "planted-mappings", "1.0.0", "library.yaml")
	if err := os.MkdirAll(filepath.Dir(libraryPath), 0o755); err != nil {
		t.Fatalf("creating the planted directory: %v", err)
	}
	library := "apiVersion: aggrega.ai/v1beta1\nkind: MappingLibrary\nmetadata:\n  name: PlantedMappings\n  version: 1.0.0\nspec:\n  mappings:\n" +
		"    RangesFeatures: |\n      {{- range $name, $_ := .features }}\n      kind: {{ $name }}\n      {{- end }}\n" +
		"    ReadsLeaf: |\n      kind: \"{{ .features.password.type }}\"\n" +
		"    ChainsToRange: |\n      $import: PlantedMappings#/mappings/RangesFeatures\n"
	if err := os.WriteFile(libraryPath, []byte(library), 0o644); err != nil {
		t.Fatalf("writing the planted MappingLibrary: %v", err)
	}
	importRanged := writeImport("recipe/arm/import-ranged/1.0.0", "PlantedMappings#/mappings/RangesFeatures")
	importExact := writeImport("recipe/arm/import-exact/1.0.0", "PlantedMappings#/mappings/ReadsLeaf")
	importChained := writeImport("recipe/arm/import-chained/1.0.0", "PlantedMappings#/mappings/ChainsToRange")
	importMissing := writeImport("recipe/arm/import-missing/1.0.0", "PlantedMappings#/mappings/NoSuchEntry")
	findings, scanned, err := armWholeFeatureReads(planted)
	if err != nil {
		t.Fatalf("scanning the planted tree: %v", err)
	}
	if scanned != len(plantedPaths) {
		t.Fatalf("the scan read %d of the %d planted files", scanned, len(plantedPaths))
	}
	const setRead = "valuesMapping reads the attachment set other than by exact leaf"
	// messageFor returns the message of the finding on file, or "" for none.
	messageFor := func(list []string, file string) string {
		for _, m := range list {
			if strings.HasPrefix(m, file+":") {
				return m
			}
		}
		return ""
	}
	var messages []string
	for _, finding := range findings {
		messages = append(messages, finding.message)
	}
	for _, plantedFile := range []string{ranged, defaulted, optionalDot, indexed, aliased, bare, rootRanged, handedOn, nilSafeComputed, nilSafeSet, nilSafeVariable, nilSafePrintf, nilSafeDict, nilSafeList} {
		if m := messageFor(messages, plantedFile); !strings.Contains(m, setRead) {
			t.Fatalf("the scan does not report the planted set read %s, so a clean result proves nothing; its finding is %q", plantedFile, m)
		}
	}
	for _, plantedFile := range []string{importRanged, importChained} {
		if m := messageFor(messages, plantedFile); !strings.Contains(m, "which reads the attachment set other than by exact leaf") {
			t.Fatalf("the scan does not report the planted import %s as a set read; its finding is %q", plantedFile, m)
		}
	}
	if m := messageFor(messages, importMissing); !strings.Contains(m, `entry "NoSuchEntry" in MappingLibrary "PlantedMappings"`) {
		t.Fatalf("the scan does not report the import of an absent entry by the resolver's refusal; its finding is %q", m)
	}
	for _, cleanFile := range []string{exact, importExact, nilSafeLeaf} {
		if m := messageFor(messages, cleanFile); m != "" {
			t.Fatalf("the scan reports a mapping that reads one leaf by exact path, %s: %s", cleanFile, m)
		}
	}

	// An exemption covers its own entry's finding and nothing else; one that
	// covers none is reported.
	plantedExemptions := []armSetReadExemption{
		{"PlantedMappings", "1.0.0", "RangesFeatures", "planted"},
		{"PlantedMappings", "1.0.0", "NoLongerRanges", "planted stale"},
	}
	remaining := armUnexempted(findings, plantedExemptions)
	if m := messageFor(remaining, importRanged); m != "" {
		t.Fatalf("the exemption does not cover the finding of the entry it names: %s", m)
	}
	if m := messageFor(remaining, importChained); !strings.Contains(m, "which reads the attachment set") {
		t.Fatalf("an exemption covers the finding of another entry; the finding is %q", m)
	}
	if m := messageFor(remaining, ranged); !strings.Contains(m, setRead) {
		t.Fatalf("an exemption covers a Recipe's own mapping; its finding is %q", m)
	}
	if !slices.Contains(remaining, "the exemption for PlantedMappings 1.0.0 entry NoLongerRanges matches no finding: remove it") {
		t.Fatalf("a stale exemption is not reported:\n%s", strings.Join(remaining, "\n"))
	}
	if len(remaining) != len(findings) {
		t.Fatalf("exempting one entry left %d reports of %d findings plus one stale exemption", len(remaining), len(findings))
	}

	wasmtest.SkipWithoutSiblings(t, flowEscapeHub)
	hub := wasmtest.SiblingPath(t, "aggrega-hub", "aggrega-catalog")
	findings, scanned, err = armWholeFeatureReads(hub)
	if err != nil {
		t.Fatalf("scanning the sibling catalog: %v", err)
	}
	if scanned == 0 {
		t.Fatalf("the scan found no arm Recipe under %s", hub)
	}
	for _, message := range armUnexempted(findings, armSetReadExemptions) {
		t.Error(message)
	}
}
