// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package terraformcore_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/plugincondition"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/terraformcore"
)

// sensitiveMappingValues is a mapped node's values holding every shape a module
// input takes: an object carrying an interpolation, a literal string, a number, a
// null, a string that is wholly one interpolation, and a string with an
// interpolation inside literal text. Each literal is a text no sentence of the
// refusal could hold, so its absence from the message is observable.
func sensitiveMappingValues(t *testing.T) []any {
	t.Helper()
	return []any{
		"config", map[string]any{"environment": map[string]any{"LOGIN_API_KEY": "${module.idp.api_key}"}},
		"name", "zq-name-literal",
		"port", int64(48213),
		"retired", nil,
		"token", "${module.idp.api_key}",
		"url", "https://${module.idp.firebase_subdomain}/zq-path",
	}
}

func TestRefuseSensitiveMappingRefusesEveryLiteral(t *testing.T) {
	t.Parallel()
	err := terraformcore.RefuseSensitiveMapping("product", valuesOf(t, sensitiveMappingValues(t)...), true)
	if !errors.Is(err, plugincondition.ErrPluginValueNotRepresentable()) {
		t.Fatalf("want the plugin-value-not-representable condition, got %v", err)
	}
	msg := err.Error()
	for _, want := range []string{"terraform-provider:", `"product"`, `module inputs "config", "name", "port", "retired", "url"`, "root configuration", "interpolation", "secret store"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message %q lacks %s", msg, want)
		}
	}
	if strings.Contains(msg, `"token"`) {
		t.Errorf("message %q names an input bound to one interpolation, which Terraform evaluates", msg)
	}
	for _, value := range []string{"zq-name-literal", "48213", "module.idp", "zq-path", "LOGIN_API_KEY"} {
		if strings.Contains(msg, value) {
			t.Errorf("message %q quotes the value %q", msg, value)
		}
	}
}

func TestRefuseSensitiveMappingNamesOneInputInTheSingular(t *testing.T) {
	t.Parallel()
	err := terraformcore.RefuseSensitiveMapping("product", valuesOf(t, "config", map[string]any{"k": "v"}), true)
	if !errors.Is(err, plugincondition.ErrPluginValueNotRepresentable()) {
		t.Fatalf("want the plugin-value-not-representable condition, got %v", err)
	}
	if !strings.Contains(err.Error(), `module input "config" would`) {
		t.Errorf("message %q does not name the one input in the singular", err)
	}
}

func TestRefuseSensitiveMappingPassesAnUnmarkedMapping(t *testing.T) {
	t.Parallel()
	if err := terraformcore.RefuseSensitiveMapping("product", valuesOf(t, sensitiveMappingValues(t)...), false); err != nil {
		t.Errorf("an unmarked mapping is refused: %v", err)
	}
}

func TestRefuseSensitiveMappingPassesWholeInterpolations(t *testing.T) {
	t.Parallel()
	values := valuesOf(t, "token", "${module.idp.api_key}", "domain", "${module.idp.firebase_subdomain}")
	if err := terraformcore.RefuseSensitiveMapping("product", values, true); err != nil {
		t.Errorf("a marked mapping binding only interpolations is refused: %v", err)
	}
}

func TestInterpolationIsOneInterpolationAndNothingElse(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		value any
		want  bool
	}{
		{"${module.idp.api_key}", true},
		{"${var.name}", true},
		{"${ module.db.port }", true},
		{"${~ module.db.port ~}", true},
		{"${module.a.x}${module.b.y}", false},
		{"postgres://${module.db.host}:5432", false},
		{"${module.db.host} ", false},
		{"$${module.db.host}", false},
		{"%{ if true }${module.db.host}%{ endif }", false},
		{"plain text", false},
		{"", false},
		{"${", false},
		{"${module.db.host", false},
		{int64(8080), false},
		{true, false},
		{nil, false},
		{[]any{"${module.db.host}"}, false},
		{map[string]any{"k": "${module.db.host}"}, false},
	} {
		if got := terraformcore.Interpolation(tc.value); got != tc.want {
			t.Errorf("Interpolation(%#v) = %v, want %v", tc.value, got, tc.want)
		}
	}
}
