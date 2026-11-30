// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package terraformcore

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/sensitivemapping"
	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

// sensitiveMappingRemedy is what a refused mapping is told to bind instead.
const sensitiveMappingRemedy = "bind each to one interpolation, such as ${module.<name>.<output>}, which Terraform evaluates, " +
	"or read no value declared sensitive in the mapping and deliver a credential from a secret store, such as a referenced secret"

// RefuseSensitiveMapping refuses the module inputs a component's values mapping
// binds to a literal when marked reports that the mapping's output depends on a
// value an author declared sensitive. A module input's value is written into the
// root configuration, as the argument of the component's module block, and from
// there the module writes it wherever it uses the input: a container's
// environment, a resource's settings, the state. The mark covers the mapping's
// output as a whole, so the rule in [sensitivemapping] applies: every input bound
// to a literal is named in one refusal, quoting no value. An input bound to one
// interpolation ([Interpolation]) passes, because Terraform evaluates it and the
// root configuration carries the reference, never the value.
//
// It reads values in the order the payload carries them and returns nil for an
// unmarked mapping.
func RefuseSensitiveMapping(component string, values types.OrderedMap[any], marked bool) error {
	literals := sensitivemapping.NewLiterals(marked)
	for name, value := range values.All() {
		literals.Add(name, !Interpolation(value))
	}
	return literals.Refusal(sensitivemapping.Wording{
		Provider: "terraform-provider",
		Mapping:  fmt.Sprintf("the values mapping of the module sourced for component %q", component),
		Inputs:   moduleInputList,
		Output:   "the root configuration",
		Remedy:   sensitiveMappingRemedy,
	})
}

// Interpolation reports whether value is a string Terraform reads, as a module
// block argument, as exactly one interpolation and nothing else, such as
// ${module.db.endpoint}. Such an argument takes the type and the value of the
// expression inside it when the engine evaluates the configuration, so the root
// configuration carries the expression and never what it evaluates to.
//
// The string is read with HCL's own template grammar, after the escape
// [ModuleArgumentExpression] writes it with, so it is judged as the engine reads
// the emitted argument. Literal text around an interpolation, a second
// interpolation, a directive, an escaped $${ and a string that does not parse are
// not one interpolation, and nor is any value that is not a string.
func Interpolation(value any) bool {
	text, ok := value.(string)
	if !ok || !strings.HasPrefix(text, "${") {
		return false
	}
	escaped := strings.ReplaceAll(text, hclDirectiveIntroducer, hclDirectiveEscape)
	expr, diags := hclsyntax.ParseTemplate([]byte(escaped), "", hcl.InitialPos)
	if diags.HasErrors() {
		return false
	}
	_, wrapped := expr.(*hclsyntax.TemplateWrapExpr)
	return wrapped
}

// moduleInputList writes names as `module input "a"` or `module inputs "a", "b"`.
func moduleInputList(names []string) string {
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = strconv.Quote(n)
	}
	if len(names) == 1 {
		return "module input " + quoted[0]
	}
	return "module inputs " + strings.Join(quoted, ", ")
}
