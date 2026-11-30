// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package terraformcore_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/rendercore"
	"github.com/aggrega-ai/aggrega-cli/internal/plugincondition"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/terraformcore"
)

// valued builds one contributor at the position a component placed directly
// beneath the assembly gets, carrying the key/value pairs given in order.
func valued(id string, kv ...any) terraformcore.RootComponent {
	var values types.OrderedMap[any]
	for i := 0; i+1 < len(kv); i += 2 {
		values.Set(kv[i].(string), kv[i+1])
	}
	return terraformcore.RootComponent{ID: id, OutputDirectory: componentDir(id), Values: values}
}

func crossRootScope(edges ...rendercore.RenderEdge) terraformcore.RootScope {
	return terraformcore.RootScope{Path: "dist/main/terraform", Edges: edges}
}

func requireUnresolved(t *testing.T, err error) string {
	t.Helper()
	if err == nil {
		t.Fatal("a reference to a module the root does not declare was assembled")
	}
	if !errors.Is(err, plugincondition.ErrPluginRequiredInputUnresolved()) {
		t.Fatalf("not the unresolved-input condition: %v", err)
	}
	return cerrors.CauseChain(err)
}

// TestAssembleRootRefusesAReferenceToAnUndeclaredModuleNamingTheEdge halts on a
// module input reading a module another root declares, once, naming the
// component, the input, the reference, this root and the edge.
func TestAssembleRootRefusesAReferenceToAnUndeclaredModuleNamingTheEdge(t *testing.T) {
	t.Parallel()
	api := valued("api", "config", map[string]any{"environment": map[string]any{"OIDC": "${module.shopper-sign-in.oidc_discovery_url}"}})
	_, err := terraformcore.AssembleRootIn([]terraformcore.RootComponent{api},
		crossRootScope(rendercore.RenderEdge{Source: "api", Target: "shopper-sign-in"}))
	msg := requireUnresolved(t, err)
	for _, want := range []string{"terraform-provider:", `"api"`, `module input "config"`, "module.shopper-sign-in.oidc_discovery_url", "dist/main/terraform", "api -> shopper-sign-in", "another root configuration"} {
		if !strings.Contains(msg, want) {
			t.Errorf("the halt does not say %q: %s", want, msg)
		}
	}
	if strings.Contains(msg, `"OIDC"`) {
		t.Errorf("the halt quotes the argument: %s", msg)
	}
}

// TestAssembleRootRefusesAReferenceToAnUndeclaredModuleWithoutAnEdge uses the
// no-edge wording.
func TestAssembleRootRefusesAReferenceToAnUndeclaredModuleWithoutAnEdge(t *testing.T) {
	t.Parallel()
	_, err := terraformcore.AssembleRootIn([]terraformcore.RootComponent{valued("api", "url", "${module.ghost.url}")}, crossRootScope())
	msg := requireUnresolved(t, err)
	for _, want := range []string{"module.ghost.url", "no module of that name is declared in this root"} {
		if !strings.Contains(msg, want) {
			t.Errorf("the halt does not say %q: %s", want, msg)
		}
	}
	if strings.Contains(msg, "another root configuration") {
		t.Errorf("the halt names an edge there is none of: %s", msg)
	}
}

// TestAssembleRootNamesEveryDanglingReference lists both references of two
// components in one halt.
func TestAssembleRootNamesEveryDanglingReference(t *testing.T) {
	t.Parallel()
	_, err := terraformcore.AssembleRootIn([]terraformcore.RootComponent{
		valued("api", "url", "${module.idp.url}"),
		valued("worker", "key", "x-${module.vault.key}"),
	}, crossRootScope())
	msg := requireUnresolved(t, err)
	first, second := strings.Index(msg, "module.idp.url"), strings.Index(msg, "module.vault.key")
	if first < 0 || second < 0 || first > second {
		t.Errorf("the halt does not name both references in component order: %s", msg)
	}
	for _, want := range []string{`"api"`, `"worker"`, `module input "url"`, `module input "key"`} {
		if !strings.Contains(msg, want) {
			t.Errorf("the halt does not say %q: %s", want, msg)
		}
	}
}

// TestAssembleRootAcceptsReferencesItDeclaresAndLiterals keeps building what the
// root can resolve: a module the same root declares, a literal, and an
// interpolation reading something other than a module.
func TestAssembleRootAcceptsReferencesItDeclaresAndLiterals(t *testing.T) {
	t.Parallel()
	files, err := terraformcore.AssembleRootIn([]terraformcore.RootComponent{
		valued("idp", "name", "idp"),
		valued("api", "url", "${module.idp.url}", "endpoint", "https://login.example.test", "region", "${var.region}"),
	}, crossRootScope(rendercore.RenderEdge{Source: "api", Target: "idp"}))
	if err != nil {
		t.Fatalf("assembly refused: %v", err)
	}
	if !strings.Contains(string(files[0].Content), `"${module.idp.url}"`) {
		t.Errorf("the root does not carry the reference:\n%s", files[0].Content)
	}
}

// TestAssembleRootDoesNotJudgeAnExpressionItCannotParse asserts no panic and no
// halt from this check on an unparseable string.
func TestAssembleRootDoesNotJudgeAnExpressionItCannotParse(t *testing.T) {
	t.Parallel()
	if _, err := terraformcore.AssembleRootIn([]terraformcore.RootComponent{valued("api", "url", "${module.")}, crossRootScope()); errors.Is(err, plugincondition.ErrPluginRequiredInputUnresolved()) {
		t.Fatalf("an expression that does not parse was judged: %v", err)
	}
}

// TestAssembleRootNamesARepeatedReferenceOnce lists one reference read twice by
// one input once.
func TestAssembleRootNamesARepeatedReferenceOnce(t *testing.T) {
	t.Parallel()
	_, err := terraformcore.AssembleRootIn([]terraformcore.RootComponent{valued("api", "url", "${module.x.a}-${module.x.a}")}, crossRootScope())
	msg := requireUnresolved(t, err)
	if n := strings.Count(msg, "module.x.a"); n != 1 {
		t.Errorf("the reference is named %d times, want once: %s", n, msg)
	}
}

// TestAssembleRootNamesAContributorByItsDirectory names a contributor that is not
// a graph component by the directory its files sit in, never by the dispatch
// identity it arrives under.
func TestAssembleRootNamesAContributorByItsDirectory(t *testing.T) {
	t.Parallel()
	var values types.OrderedMap[any]
	values.Set("url", "${module.ghost.url}")
	attached := terraformcore.RootComponent{ID: "feature#api/aux", OutputDirectory: "modules/api--aux", Values: values}
	_, err := terraformcore.AssembleRootIn([]terraformcore.RootComponent{attached}, crossRootScope())
	msg := requireUnresolved(t, err)
	if strings.Contains(msg, "feature#api") {
		t.Errorf("the halt quotes the dispatch identity: %s", msg)
	}
	if !strings.Contains(msg, `"modules/api--aux"`) {
		t.Errorf("the halt does not name the directory: %s", msg)
	}
	var ce *cerrors.CompilerError
	if errors.As(err, &ce) && ce.Source().Instance != "" {
		t.Errorf("the finding carries the dispatch identity as its instance: %q", ce.Source().Instance)
	}
}

// TestAssembleRootPassesAnEscapedReferenceAndAMappedName keeps building an
// escaped literal and a reference under a module name mapped from a dotted id.
func TestAssembleRootPassesAnEscapedReferenceAndAMappedName(t *testing.T) {
	t.Parallel()
	_, err := terraformcore.AssembleRootIn([]terraformcore.RootComponent{
		valued("a.b", "name", "b"),
		valued("api", "escaped", "$${module.ghost.url}", "mapped", "${module.a_b.x}"),
	}, crossRootScope())
	if err != nil {
		t.Fatalf("assembly refused: %v", err)
	}
}
