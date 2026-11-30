// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package sensitivemapping

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/plugincondition"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// testWording is a provider's wording with every part distinct, so each part's
// place in the sentence is observable.
func testWording() Wording {
	return Wording{
		Provider: "zq-provider",
		Location: cerrors.SourceLocation{Instance: "zq-node"},
		Mapping:  "the zq mapping",
		Inputs: func(names []string) string {
			q := make([]string, len(names))
			for i, n := range names {
				q[i] = strconv.Quote(n)
			}
			return "zq inputs " + strings.Join(q, ", ")
		},
		Output: "the zq output",
		Remedy: "zq remedy",
	}
}

func TestLiteralsRefuseEveryLiteralOfAMarkedMapping(t *testing.T) {
	t.Parallel()
	l := NewLiterals(true)
	l.Add("zeta", true)
	l.Add("alpha", true)
	l.Add("evaluated", false)
	l.Add("zeta", true)
	err := l.Refusal(testWording())
	if !errors.Is(err, plugincondition.ErrPluginValueNotRepresentable()) {
		t.Fatalf("want the plugin-value-not-representable condition, got %v", err)
	}
	var ce *cerrors.CompilerError
	if !errors.As(err, &ce) {
		t.Fatalf("want a compiler error, got %T", err)
	}
	const want = `zq-provider: the zq mapping reads a value declared sensitive, so a literal it produces is refused, and zq inputs "alpha", "zeta" would write a literal into the zq output as it stands; zq remedy`
	if ce.Message() != want {
		t.Errorf("message:\n got %q\nwant %q", ce.Message(), want)
	}
	if ce.Source().Instance != "zq-node" {
		t.Errorf("location instance = %q, want the wording's", ce.Source().Instance)
	}
	if strings.Contains(err.Error(), "evaluated") {
		t.Errorf("message %q names an input bound to a value the target evaluates", err)
	}
}

func TestLiteralsPassAnUnmarkedMapping(t *testing.T) {
	t.Parallel()
	l := NewLiterals(false)
	l.Add("alpha", true)
	if err := l.Refusal(testWording()); err != nil {
		t.Errorf("an unmarked mapping's literal is refused: %v", err)
	}
}

func TestLiteralsPassAMarkedMappingBindingNoLiteral(t *testing.T) {
	t.Parallel()
	l := NewLiterals(true)
	l.Add("alpha", false)
	l.Add("beta", false)
	if err := l.Refusal(testWording()); err != nil {
		t.Errorf("a marked mapping binding only evaluated values is refused: %v", err)
	}
	if err := NewLiterals(true).Refusal(testWording()); err != nil {
		t.Errorf("a marked mapping binding nothing is refused: %v", err)
	}
}
