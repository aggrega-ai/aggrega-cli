// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package lintops

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"oras.land/oras-go/v2/content/memory"

	"github.com/aggrega-ai/aggrega-cli/internal/wasm/embedded"
	"github.com/aggrega-ai/aggrega-cli/internal/wasmtest"
	"github.com/aggrega-ai/aggrega-cli/pkg/oci"
	"github.com/aggrega-ai/aggrega-cli/pkg/pluginpath"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/aggrega-ai/aggrega-cli/pkg/validator"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// memoryRegistryTarget wraps memory.Store with a tag-tracking slice
// so the in-memory registry satisfies registry.TagLister (which
// oras-go's bare memory.Store does not). Mirrors the test wrapper
// at pkg/oci/client_test.go.
type memoryRegistryTarget struct {
	*memory.Store
	tags []string
}

func (m *memoryRegistryTarget) Tags(ctx context.Context, last string, fn func(tags []string) error) error {
	return fn(m.tags)
}

// componentFixtureBytes returns the YAML bytes of one of the lint-
// matrix fixtures (patch/minor/major) for the Component kind. The
// matrix fixtures are deliberately separate from the plugin-side
// rubric fixtures (which carry 2-segment names for legacy reasons
// and would fail the name-shape rule); the matrix needs entities
// clean across ALL rules so the silent-swallow branch can be
// removed and any unexpected halt fails the test.
func componentFixtureBytes(t *testing.T, classification, file string) []byte {
	t.Helper()
	path := filepath.Join(
		"testdata", "lint-matrix", "component", classification, file,
	)
	bytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture %s: %v", path, err)
	}
	return bytes
}

// pushFixtureToTarget pushes a YAML fixture into the in-memory
// registry under the given tag and tracks the tag in the wrapper.
func pushFixtureToTarget(t *testing.T, target *memoryRegistryTarget, kindLower, name, tag string, yaml []byte) {
	t.Helper()
	mediaType := "application/vnd.aggrega." + kindLower + ".v1beta1+yaml"
	_, err := oci.Push(context.Background(), target.Store, tag, mediaType, yaml, nil)
	if err != nil {
		t.Fatalf("Push(%s:%s): %v", name, tag, err)
	}
	target.tags = append(target.tags, tag)
}

// writeEntityFile writes a YAML entity to a temp file and returns
// its path. The proposed entity's version is rewritten to the test
// case's proposedVersion so the matrix can assert PASS/HALT per
// (classification, proposedBump) cell.
func writeEntityFile(t *testing.T, baseYAML []byte, proposedVersion string) string {
	t.Helper()
	mutated := strings.Replace(string(baseYAML), "version: 1.0.0", "version: "+proposedVersion, 1)
	dir := t.TempDir()
	path := filepath.Join(dir, "proposed.yaml")
	if err := os.WriteFile(path, []byte(mutated), 0o644); err != nil {
		t.Fatalf("write proposed: %v", err)
	}
	return path
}

// TestLintPrePublishMatrixComponent exercises the 9-cell matrix for
// the Component kind. The matrix asserts HALT/PASS per (change
// category, proposed bump) cell. Remaining 7 kinds defer to future
// implementation.
func TestLintPrePublishMatrixComponent(t *testing.T) {
	pluginPath := wasmtest.EnsureFixtureBuilt(t, "publishing-linter.wasm")

	cases := []struct {
		changeCategory string // patch | minor | major
		proposedBump   string // PATCH | MINOR | MAJOR
		proposedVer    string // 1.0.1 | 1.1.0 | 2.0.0
		wantHalt       bool
	}{
		// PATCH required: any proposed bump PASSES (over-bump allowed)
		{"patch", "PATCH", "1.0.1", false},
		{"patch", "MINOR", "1.1.0", false},
		{"patch", "MAJOR", "2.0.0", false},
		// MINOR required: PATCH proposed HALTS; MINOR/MAJOR PASSES
		{"minor", "PATCH", "1.0.1", true},
		{"minor", "MINOR", "1.1.0", false},
		{"minor", "MAJOR", "2.0.0", false},
		// MAJOR required: PATCH and MINOR HALT; MAJOR PASSES
		{"major", "PATCH", "1.0.1", true},
		{"major", "MINOR", "1.1.0", true},
		{"major", "MAJOR", "2.0.0", false},
	}

	for _, tc := range cases {
		t.Run(tc.changeCategory+"-"+tc.proposedBump, func(t *testing.T) {
			target := &memoryRegistryTarget{Store: memory.New()}
			previousYAML := componentFixtureBytes(t, tc.changeCategory, "previous.yaml")
			pushFixtureToTarget(t, target, "component", "core/compute/api-server", "1.0.0", previousYAML)

			proposedYAML := componentFixtureBytes(t, tc.changeCategory, "proposed.yaml")
			proposedPath := writeEntityFile(t, proposedYAML, tc.proposedVer)

			cfg := Config{
				EntityPath:     proposedPath,
				PrePublish:     true,
				PluginPath:     pluginPath,
				PolicyResolver: func(_ string, ws bool) bool { return ws },
				FetchTarget:    target,
				Workspace:      resolveTempWorkspace(t),
			}
			err := RunEntity(t.Context(), cfg)
			// NO silent-swallow. Matrix
			// fixtures are clean across all 7 rules; any halt is
			// the schema-evolution one we care about (or a
			// regression we want to surface).
			if tc.wantHalt && err == nil {
				t.Errorf("expected HALT; got PASS")
			}
			if !tc.wantHalt && err != nil {
				t.Errorf("expected PASS; got HALT: %v", err)
			}
		})
	}
}

// TestLintDefaultModeEmitsWarnings pins the default-mode disposition:
// no --pre-publish, no registry consultation, every rule's finding
// downgraded to warn severity.
func TestLintDefaultModeEmitsWarnings(t *testing.T) {
	pluginPath := wasmtest.EnsureFixtureBuilt(t, "publishing-linter.wasm")
	yaml := []byte(`apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: BadName
  version: 1.0.0
  labels:
    component.aggrega.ai/type: server
spec:
  schema:
    values:
      type: object
`)
	dir := t.TempDir()
	entityPath := filepath.Join(dir, "proposed.yaml")
	if err := os.WriteFile(entityPath, yaml, 0o644); err != nil {
		t.Fatalf("write proposed: %v", err)
	}
	cfg := Config{
		EntityPath:     entityPath,
		PrePublish:     false,
		PluginPath:     pluginPath,
		PolicyResolver: func(_ string, ws bool) bool { return ws },
		Workspace:      resolveTempWorkspace(t),
	}
	err := RunEntity(t.Context(), cfg)
	if err != nil {
		t.Errorf("default mode should NOT halt (every finding downgraded to warning); got: %v", err)
	}
}

// TestLintFirstPublicationPassesWithoutPrevious:
// when no previous registry tag exists, the CLI does NOT apply the
// bump-vs-classification check; the schema-evolution finding
// surfaces as informational.
func TestLintFirstPublicationPassesWithoutPrevious(t *testing.T) {
	pluginPath := wasmtest.EnsureFixtureBuilt(t, "publishing-linter.wasm")
	// Empty in-memory registry: no previous tag for this entity.
	target := &memoryRegistryTarget{Store: memory.New()}

	// Use a name-shape-compliant entity so we isolate the
	// first-publication behavior; other rules shouldn't fire.
	yaml := []byte(`apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: core/compute/api-server
  version: 1.0.0
  labels:
    component.aggrega.ai/type: server
    component.aggrega.ai/category: compute
spec:
  schema:
    values:
      type: object
`)
	dir := t.TempDir()
	proposedPath := filepath.Join(dir, "proposed.yaml")
	if err := os.WriteFile(proposedPath, yaml, 0o644); err != nil {
		t.Fatalf("write proposed: %v", err)
	}

	cfg := Config{
		EntityPath:     proposedPath,
		PrePublish:     true,
		PluginPath:     pluginPath,
		PolicyResolver: func(_ string, ws bool) bool { return ws },
		FetchTarget:    target,
		Workspace:      resolveTempWorkspace(t),
	}
	err := RunEntity(t.Context(), cfg)
	if err != nil {
		t.Errorf("first publication should PASS; got HALT: %v", err)
	}
}

// TestResolvePluginBytesOverride: the --plugin flag override reads the
// artifact's bytes directly through the cascade's override path, and carries no
// entity claim and no runtime limits — so the load skips the cross-check and the
// loader applies the platform default caps (the override-path no-regression
// guard).
//
// It also pins the escape hatch's arity against the set-reading resolver: the
// workspace configures TWO linter attachments and the override still resolves
// exactly ONE plugin, that one being the artifact the flag names. An escape hatch
// that fanned out over a configured set would be a different feature.
func TestResolvePluginBytesOverride(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "plugin.wasm")
	content := []byte("\x00asm-fixture-bytes")
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	wsCfg := workspaceconfig.Default()
	wsCfg.Plugins.Linter = []workspaceconfig.PluginRef{
		{URI: "linter/first:1.0.0", Function: "lint_rules"},
		{URI: "linter/second:1.0.0"},
	}
	// The --plugin override is the artifact-direct escape hatch; it never consults
	// the entity model, so a nil entity lookup is fine.
	attachments, err := ResolveLinterPlugins(path, wsCfg, resolver.VerdictPluginTrust{}, nil, nil)
	if err != nil {
		t.Fatalf("ResolveLinterPlugins: %v", err)
	}
	if len(attachments) != 1 {
		t.Fatalf("the --plugin escape hatch must resolve exactly one plugin over a two-attachment config; got %d", len(attachments))
	}
	got := attachments[0].Plugin
	if !bytes.Equal(got.Bytes, content) {
		t.Errorf("got %q; want %q", got.Bytes, content)
	}
	if got.Contract != nil || got.Limits != nil {
		t.Errorf("override path should carry no claim/limits; got capability=%v limits=%v", got.Contract, got.Limits)
	}
	// The flag overrides the socket's uri, not its function: the export stays the
	// one the first configured attachment names.
	if attachments[0].Export != "lint_rules" {
		t.Errorf("override should keep the configured export; got %q", attachments[0].Export)
	}
	spec := resolver.PluginSpec("publishing-linter", got)
	if spec.Contract != nil {
		t.Errorf("override-path spec should skip the cross-check (nil Contract); got %+v", spec.Contract)
	}
	if spec.MaxMemoryPages != 0 || spec.TimeoutMs != 0 {
		t.Errorf("override-path spec should leave caps zero (loader applies default); got pages=%d ms=%d", spec.MaxMemoryPages, spec.TimeoutMs)
	}
}

// TestResolvePluginBytesOCIUnresolvable: the configured linter URI is a
// Plugin entity URI whose bare identity is neither embedded nor cached. The
// linter is a verdict socket, so an entity-URI the pinned / Tier-1 cascade does
// not surface falls through to the pull-populated content cache (cache-not-pin);
// with nothing pulled it halts loudly with the not-found sentinel, exactly as the
// policy socket does.
func TestResolvePluginBytesOCIUnresolvable(t *testing.T) {
	wsCfg := workspaceconfig.Default()
	wsCfg.Plugins.Linter = []workspaceconfig.PluginRef{
		{URI: "core/linter/aggrega-publishing:1.0.0"},
	}
	pluginByURI := func(uri string) (types.Plugin, bool) {
		wp := types.Plugin{}
		wp.Metadata.Name = "aggrega-publishing"
		wp.Metadata.PluginType = "linter"
		return wp, true
	}
	_, err := ResolveLinterPlugins("", wsCfg, resolver.VerdictPluginTrust{}, pluginByURI, nil)
	if err == nil {
		t.Fatal("expected error for uncached OCI artifact; got nil")
	}
	if !errors.Is(err, oci.ErrFetchNotFound()) {
		t.Errorf("error should wrap the not-found sentinel; got: %v", err)
	}
}

// TestResolvePluginBytesEntityNotFound: a configured linter URI that matches no
// local Plugin entity. The linter is a verdict socket, so the reference falls
// through to the pull-populated content cache (cache-not-pin) rather than halting
// on the entity-not-found form; a URI absent from the cache too halts loudly with
// the not-found sentinel, exactly as the policy socket does.
func TestResolvePluginBytesEntityNotFound(t *testing.T) {
	wsCfg := workspaceconfig.Default()
	wsCfg.Plugins.Linter = []workspaceconfig.PluginRef{
		{URI: "core/linter/absent:1.0.0"},
	}
	pluginByURI := func(uri string) (types.Plugin, bool) {
		return types.Plugin{}, false
	}
	_, err := ResolveLinterPlugins("", wsCfg, resolver.VerdictPluginTrust{}, pluginByURI, nil)
	if err == nil {
		t.Fatal("expected error for a non-entity linter URI; got nil")
	}
	if !errors.Is(err, oci.ErrFetchNotFound()) {
		t.Errorf("error should wrap the not-found sentinel; got: %v", err)
	}
}

// TestResolveLinterPluginDefaultsToEmbedded: with neither --plugin nor a
// workspace-config URI, the linter socket resolves the built-in
// publishing-linter from the binary's embed tier — zero-config lint works out
// of the box rather than halting on an unconfigured path.
func TestResolveLinterPluginDefaultsToEmbedded(t *testing.T) {
	wsCfg := workspaceconfig.Default()
	attachments, err := ResolveLinterPlugins("", wsCfg, resolver.VerdictPluginTrust{}, nil, nil)
	if err != nil {
		t.Fatalf("unset linter path should resolve the built-in; got error: %v", err)
	}
	if len(attachments) != 1 {
		t.Fatalf("an empty attachment set should fall back to exactly one built-in; got %d", len(attachments))
	}
	if attachments[0].Export != "" {
		t.Errorf("the built-in fallback names no export of its own; got %q", attachments[0].Export)
	}
	resolved := attachments[0].Plugin
	if resolved.Tier != pluginpath.TierEmbed {
		t.Errorf("built-in linter should resolve from the embed tier; got tier %q", resolved.Tier)
	}
	if resolved.URI != embedded.PublishingLinterURI {
		t.Errorf("resolved URI should be the built-in linter reference; got %q", resolved.URI)
	}
	if len(resolved.Bytes) == 0 {
		t.Error("built-in linter resolved with empty bytes")
	}
}

// TestResolveLinterPluginCarriesEntityRuntimeCap proves the entity-URI path
// threads the Plugin entity's authored capability claim AND runtime caps onto
// the load spec — not the zero/nil the override path carries. A configured
// linter URI resolves through the entity-front to a local-tier .wasm; the entity
// declares an exports claim and an explicit runtime block, and the resulting
// PluginSpec must carry both rather than the platform default. Toolchain-free:
// the .wasm bytes are never loaded — the test asserts the spec the loader would
// consume, which is the load-bearing "the entity cap is applied" proof.
func TestResolveLinterPluginCarriesEntityRuntimeCap(t *testing.T) {
	dir := t.TempDir()
	artifact := filepath.Join(dir, "linter.wasm")
	if err := os.WriteFile(artifact, []byte("\x00asm-not-actually-loaded"), 0o644); err != nil {
		t.Fatalf("write artifact: %v", err)
	}
	wsCfg := workspaceconfig.Default()
	wsCfg.Plugins.Linter = []workspaceconfig.PluginRef{{URI: "core/linter/x:1.0.0"}}
	pluginByURI := func(uri string) (types.Plugin, bool) {
		var wp types.Plugin
		// A local-dev plugin identifies its artifact by an absolute filesystem
		// path, which resolves through the cascade's local tier.
		wp.Metadata.Name = artifact
		wp.Spec.Exports = []types.PluginExport{{Name: "lint_rules"}}
		wp.Spec.Runtime = &types.PluginRuntime{MaxMemoryPages: 32, TimeoutMs: 250}
		return wp, true
	}
	attachments, err := ResolveLinterPlugins("", wsCfg, resolver.VerdictPluginTrust{}, pluginByURI, nil)
	if err != nil {
		t.Fatalf("ResolveLinterPlugins: %v", err)
	}
	if len(attachments) != 1 {
		t.Fatalf("one configured attachment should resolve to one attachment; got %d", len(attachments))
	}
	spec := resolver.PluginSpec("publishing-linter", attachments[0].Plugin)
	if spec.MaxMemoryPages != 32 || spec.TimeoutMs != 250 {
		t.Fatalf("entity runtime caps not threaded; got pages=%d ms=%d (want 32 / 250)", spec.MaxMemoryPages, spec.TimeoutMs)
	}
	if spec.Contract == nil || len(spec.Contract.Exports) != 1 || spec.Contract.Exports[0].Name != "lint_rules" {
		t.Fatalf("entity export claim not threaded; got %+v", spec.Contract)
	}
}

// TestLooksLikeOCIURI pins the OCI URI detection heuristic.
func TestLooksLikeOCIURI(t *testing.T) {
	cases := []struct {
		uri  string
		want bool
	}{
		{"oci://hub.aggrega.ai/plugin/linter/aggrega-publishing:1.0.0", true},
		{"hub.aggrega.ai/plugin/linter/aggrega-publishing:1.0.0", true},
		{"./local/plugin.wasm", false},
		{"plugin.wasm", false},
		{"/abs/path/plugin.wasm", false},
	}
	for _, tc := range cases {
		got := workspaceconfig.LooksLikeOCIURI(tc.uri)
		if got != tc.want {
			t.Errorf("LooksLikeOCIURI(%q): got %v; want %v", tc.uri, got, tc.want)
		}
	}
}

// TestEffectivePolicies pins effectivePolicies' consumption of the policy
// resolver across every workspace suppression flag. Per flag: the workspace value
// passes through when the resolver echoes it, a resolver forcing that flag false
// clears it, and a resolver forcing that flag true sets it. Each cell compares the
// whole Policies value, so a flag that reached another flag's field fails as well
// as one that reached none. The resolver's own tri-state precedence (the cobra
// --X/--no-X flag pairs) is covered separately at the command layer.
//
// The table names each flag rather than reflecting over the config struct,
// because the flag-base name and the Policies field it sets are the two things
// under test and neither is derivable from the other.
func TestEffectivePolicies(t *testing.T) {
	flagBases := []struct {
		flag      string
		workspace func(*workspaceconfig.PublishingDisciplineConfig, bool)
		field     func(*validator.Policies) *bool
	}{
		{"allow-dynamic-refs", func(c *workspaceconfig.PublishingDisciplineConfig, v bool) { c.AllowDynamicRefs = v },
			func(p *validator.Policies) *bool { return &p.AllowDynamicRefs }},
		{"allow-id-overrides", func(c *workspaceconfig.PublishingDisciplineConfig, v bool) { c.AllowIDOverrides = v },
			func(p *validator.Policies) *bool { return &p.AllowIDOverrides }},
		{"allow-direct-x-aggrega-extensions", func(c *workspaceconfig.PublishingDisciplineConfig, v bool) { c.AllowDirectXAggregaExtensions = v },
			func(p *validator.Policies) *bool { return &p.AllowDirectXAggregaExtensions }},
		{"allow-aggrega-ai-prefix", func(c *workspaceconfig.PublishingDisciplineConfig, v bool) { c.AllowAggregaAIPrefix = v },
			func(p *validator.Policies) *bool { return &p.AllowAggregaAiPrefix }},
		{"allow-nonstandard-names", func(c *workspaceconfig.PublishingDisciplineConfig, v bool) { c.AllowNonstandardNames = v },
			func(p *validator.Policies) *bool { return &p.AllowNonstandardNames }},
		{"allow-category-mismatches", func(c *workspaceconfig.PublishingDisciplineConfig, v bool) { c.AllowCategoryMismatches = v },
			func(p *validator.Policies) *bool { return &p.AllowCategoryMismatches }},
		{"allow-undeclared-recipe-provides", func(c *workspaceconfig.PublishingDisciplineConfig, v bool) {
			c.AllowUndeclaredRecipeProvides = v
		}, func(p *validator.Policies) *bool { return &p.AllowUndeclaredRecipeProvides }},
		{"allow-connection-credential-mismatches", func(c *workspaceconfig.PublishingDisciplineConfig, v bool) {
			c.AllowConnectionCredentialMismatches = v
		}, func(p *validator.Policies) *bool { return &p.AllowConnectionCredentialMismatches }},
	}
	for _, tc := range flagBases {
		// only is the Policies value with this flag set and every other flag clear.
		only := func() validator.Policies {
			var p validator.Policies
			*tc.field(&p) = true
			return p
		}
		// forcing overrides this flag alone, echoing the workspace for the rest.
		forcing := func(v bool) func(string, bool) bool {
			return func(flag string, ws bool) bool {
				if flag == tc.flag {
					return v
				}
				return ws
			}
		}
		// Cell 1: workspace=true, resolver echoes workspace → effective=true
		t.Run(tc.flag+"/workspace-true-passthrough", func(t *testing.T) {
			ws := workspaceconfig.PublishingDisciplineConfig{}
			tc.workspace(&ws, true)
			resolve := func(_ string, wsVal bool) bool { return wsVal }
			if out, want := effectivePolicies(ws, resolve), only(); out != want {
				t.Errorf("expected only %s set; got %+v", tc.flag, out)
			}
		})
		// Cell 2: workspace=true, resolver forces false → effective=false
		t.Run(tc.flag+"/resolver-forces-false", func(t *testing.T) {
			ws := workspaceconfig.PublishingDisciplineConfig{}
			tc.workspace(&ws, true)
			if out := effectivePolicies(ws, forcing(false)); out != (validator.Policies{}) {
				t.Errorf("resolver forcing false should clear %s despite workspace=true; got %+v", tc.flag, out)
			}
		})
		// Cell 3: workspace=false, resolver forces true → effective=true
		t.Run(tc.flag+"/resolver-forces-true", func(t *testing.T) {
			ws := workspaceconfig.PublishingDisciplineConfig{}
			tc.workspace(&ws, false)
			if out, want := effectivePolicies(ws, forcing(true)), only(); out != want {
				t.Errorf("resolver forcing true should set only %s despite workspace=false; got %+v", tc.flag, out)
			}
		})
	}
}

// TestProposedBumpSatisfies pins the bump-vs-classification matrix
// at unit-test granularity. The 9-cell matrix exercises the same
// logic end-to-end via TestLintPrePublishMatrixComponent; this
// adds a fast pinning layer.
func TestProposedBumpSatisfies(t *testing.T) {
	cases := []struct {
		proposed, required string
		want               bool
	}{
		{"PATCH", "PATCH", true},
		{"MINOR", "PATCH", true},
		{"MAJOR", "PATCH", true},
		{"PATCH", "MINOR", false},
		{"MINOR", "MINOR", true},
		{"MAJOR", "MINOR", true},
		{"PATCH", "MAJOR", false},
		{"MINOR", "MAJOR", false},
		{"MAJOR", "MAJOR", true},
	}
	for _, tc := range cases {
		t.Run(tc.proposed+"-vs-"+tc.required, func(t *testing.T) {
			got := proposedBumpSatisfies(tc.proposed, tc.required)
			if got != tc.want {
				t.Errorf("proposedBumpSatisfies(%q, %q): got %v; want %v",
					tc.proposed, tc.required, got, tc.want)
			}
		})
	}
}

// TestBumpDirection pins the semver bump-direction helper.
func TestBumpDirection(t *testing.T) {
	cases := []struct {
		prev, prop, want string
	}{
		{"1.0.0", "1.0.1", "PATCH"},
		{"1.0.0", "1.1.0", "MINOR"},
		{"1.0.0", "2.0.0", "MAJOR"},
		{"1.5.3", "1.5.4", "PATCH"},
		{"1.5.3", "1.6.0", "MINOR"},
		{"1.5.3", "2.0.0", "MAJOR"},
		{"1.0.0", "1.0.0", "PATCH"},
	}
	for _, tc := range cases {
		got := bumpDirection(tc.prev, tc.prop)
		if got != tc.want {
			t.Errorf("bumpDirection(%q, %q): got %q; want %q", tc.prev, tc.prop, got, tc.want)
		}
	}
}

// TestDefaultRuleIDs pins the rule iteration slice. Lockstep with
// the plugin's lib.rs dispatcher arms.
func TestDefaultRuleIDs(t *testing.T) {
	defaultRules := defaultRuleIDs(false)
	prePublishRules := defaultRuleIDs(true)

	wantDefault := []string{"annotation-prefix", "name-shape", "dynamic-refs", "id-overrides", "category-matches-directory", "name-matches-directory", "x-aggrega-discouragement", "plugin-default-limits", "secret-slot-declares-sensitive", "sensitive-slot-pins-secret-kind", "provides-declared-by-component", "metrics-credential-annotation-matches-provides"}
	if len(defaultRules) != len(wantDefault) {
		t.Fatalf("default mode rule count: got %d; want %d", len(defaultRules), len(wantDefault))
	}
	for i, r := range wantDefault {
		if defaultRules[i] != r {
			t.Errorf("default[%d]: got %q; want %q", i, defaultRules[i], r)
		}
	}
	if prePublishRules[0] != "schema-evolution" {
		t.Errorf("--pre-publish should prepend schema-evolution; got %v", prePublishRules)
	}
}

// TestLintMissingEntityPath pins the diagnostic for missing entity path.
func TestLintMissingEntityPath(t *testing.T) {
	err := RunEntity(t.Context(), Config{EntityPath: "", Workspace: resolveTempWorkspace(t)})
	if err == nil {
		t.Fatal("expected error for missing entity path; got nil")
	}
	if !strings.Contains(err.Error(), "entity path required") {
		t.Errorf("error should describe missing entity path; got: %v", err)
	}
}

// resolveTempWorkspace resolves an isolated workspace rooted at a fresh temp
// directory that carries a `workspace: {}` marker, and returns it for the tests
// that hand one to a lint operation.
//
// Seeding `workspace: {}` at the temp directory and resolving from there anchors
// the root at the temp directory on the very first step of discovery, so
// resolution never climbs to any ancestor. The result is hermetic against
// whatever configuration happens to sit above the checkout.
func resolveTempWorkspace(t *testing.T) *workspaceconfig.ResolvedWorkspace {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, workspaceconfig.ConfigFilename), []byte("workspace: {}\n"), 0o644); err != nil {
		t.Fatalf("seed config: %v", err)
	}
	rw, err := workspaceconfig.Resolve(dir, "")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	return rw
}

// TestLintOpsRefusesANilWorkspace runs each lint operation with no workspace from
// a directory that is itself a valid workspace. The operations take the workspace
// a caller resolved; a nil is refused rather than resolved from the directory the
// process happens to sit in.
func TestLintOpsRefusesANilWorkspace(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, workspaceconfig.ConfigFilename), []byte("workspace: {}\n"), 0o644); err != nil {
		t.Fatalf("seed config: %v", err)
	}
	t.Chdir(dir)
	var out, diag bytes.Buffer
	const want = "no resolved workspace supplied"

	check := func(name string, err error) {
		t.Helper()
		if err == nil {
			t.Errorf("%s with no workspace: got nil error, want a refusal", name)
		} else if !strings.Contains(err.Error(), want) {
			t.Errorf("%s refusal = %q; want it to contain %q", name, err, want)
		}
	}
	check("RunEntity", RunEntity(t.Context(), Config{EntityPath: filepath.Join(dir, "x.yaml"), Out: &out, DiagOut: &diag}))
	check("RunCatalogWide", RunCatalogWide(t.Context(), nil, nil, nil, &out, &diag, nil))
	check("RunRelease", RunRelease(t.Context(), nil, filepath.Join(dir, "r.yaml"), nil, nil, &out, &diag, nil))
}
