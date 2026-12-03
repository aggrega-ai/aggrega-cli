// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"errors"
	"strings"
	"testing"
	"text/template"

	"github.com/aggrega-ai/aggrega-cli/internal/gotmpl"
	"github.com/aggrega-ai/aggrega-cli/internal/redact"
)

func declaredSensitiveKeys() redact.Keys {
	return redact.Keys{
		Values:       map[string]bool{"db.password": true},
		Infra:        map[string]bool{"token": true},
		UsesProvides: map[string]map[string]bool{"cache": {"password": true}},
	}
}

func evalDeclaredSensitive(t *testing.T, expr string) (string, error) {
	t.Helper()
	return evalArtifactTemplate("declared-sensitive", "{{ "+expr+" }}", map[string]any{}, "{{", "}}", declaredSensitiveKeys())
}

func TestDeclaredSensitiveHaltsOutsideArtifacts(t *testing.T) {
	_, err := EvalTemplate("value-surface", `{{ declaredSensitive "values" "db.password" }}`, map[string]any{}, declaredSensitiveKeys())
	if err == nil || !strings.Contains(chainText(err), gotmpl.DeclaredSensitiveName) {
		t.Errorf("err = %v; want a halt naming the call", err)
	}
}

func TestDeclaredSensitiveConnectionKey(t *testing.T) {
	for expr, want := range map[string]string{
		`declaredSensitive "uses" "cache" "provides" "password"`: "true",
		`declaredSensitive "uses" "cache" "provides" "host"`:     "false",
	} {
		got, err := evalDeclaredSensitive(t, expr)
		if err != nil || got != want {
			t.Errorf("%s = %q, %v; want %q", expr, got, err, want)
		}
	}
}

func TestDeclaredSensitiveOwnValue(t *testing.T) {
	for expr, want := range map[string]string{
		`declaredSensitive "values" "db.password"`: "true",
		`declaredSensitive "values" "db.host"`:     "false",
		`declaredSensitive "infra" "token"`:        "true",
	} {
		got, err := evalDeclaredSensitive(t, expr)
		if err != nil || got != want {
			t.Errorf("%s = %q, %v; want %q", expr, got, err, want)
		}
	}
}

func TestDeclaredSensitiveAbsentIsFalse(t *testing.T) {
	for _, expr := range []string{
		`declaredSensitive "uses" "missing" "provides" "password"`,
		`declaredSensitive "values" "absent"`,
	} {
		got, err := evalDeclaredSensitive(t, expr)
		if err != nil || got != "false" {
			t.Errorf("%s = %q, %v; want false", expr, got, err)
		}
	}
	got, err := evalArtifactTemplate("empty", `{{ declaredSensitive "values" "db.password" }}`, map[string]any{}, "{{", "}}", redact.Keys{})
	if err != nil || got != "false" {
		t.Errorf("empty set = %q, %v; want false", got, err)
	}
}

func TestDeclaredSensitiveMalformedPathFails(t *testing.T) {
	for _, expr := range []string{
		`declaredSensitive "valeus" "db.password"`,
		`declaredSensitive`,
		`declaredSensitive "values"`,
		`declaredSensitive "values" "a" "b"`,
		`declaredSensitive "uses" "cache" "password"`,
		`declaredSensitive "uses" "cache" "values" "password"`,
		`declaredSensitive "values" 3`,
	} {
		_, err := evalDeclaredSensitive(t, expr)
		if err == nil || !strings.Contains(chainText(err), gotmpl.DeclaredSensitiveName) {
			t.Errorf("%s: err = %v; want a halt naming the call", expr, err)
		}
	}
}

func TestDeclaredSensitiveParsesOnEverySurface(t *testing.T) {
	src := `{{ if declaredSensitive "values" "a" }}x{{ end }}`
	if _, err := gotmpl.ParseTree(src, "{{", "}}"); err != nil {
		t.Fatalf("ParseTree: %v", err)
	}
	tmpl, err := template.New("t").Funcs(gotmpl.Helpers()).Parse(src)
	if err != nil {
		t.Fatalf("Helpers parse: %v", err)
	}
	var sb strings.Builder
	if err := tmpl.Execute(&sb, nil); err == nil || !strings.Contains(chainText(err), gotmpl.DeclaredSensitiveName) {
		t.Errorf("unbound execution: err = %v; want a halt naming the call", err)
	}
}

// chainText joins the text of every error in err's chain, since a halt's own
// sentence sits beneath the wrapper naming the template.
func chainText(err error) string {
	var parts []string
	for ; err != nil; err = errors.Unwrap(err) {
		parts = append(parts, err.Error())
	}
	return strings.Join(parts, ": ")
}
