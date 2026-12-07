// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package armcore

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/aggrega-ai/aggrega-cli/internal/jsonpointer"
	"github.com/aggrega-ai/aggrega-cli/internal/plugincondition"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/armcore/armexpr"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/sensitivemapping"
)

// The parameter attributes the binding reads, and the parameter types it
// converts a literal to.
const (
	paramType          = "type"
	paramRef           = "$ref"
	paramDefault       = "defaultValue"
	paramNullable      = "nullable"
	paramAllowedValues = "allowedValues"
	paramMinLength     = "minLength"
	paramMaxLength     = "maxLength"
	paramMinValue      = "minValue"
	paramMaxValue      = "maxValue"

	typeString       = "string"
	typeInt          = "int"
	typeBool         = "bool"
	typeArray        = "array"
	typeObject       = "object"
	typeSecureString = "securestring"
	typeSecureObject = "secureobject"

	// definitionsPrefix is the start of a $ref into the template's definitions.
	definitionsPrefix = "#/" + sectionDefinitions + "/"
)

// bindParameters reads a node's values mapping as the parameters of the nested
// deployment that carries template, and returns the properties.parameters block.
//
// Each key names a parameter the template declares, without regard to case, as
// ARM reads parameter names, and is written under the declared spelling. A
// string that is wholly an expression is written as the parameter's value and
// evaluated by ARM in the parent template's scope. An object that is exactly a
// Key Vault secret reference is written as the parameter's entry, for a
// securestring or secureObject parameter only. Any other value is a literal: it
// is converted to the parameter's declared type and checked against its
// allowedValues, length and value limits, except that a parameter typed by a
// $ref into definitions takes it as written for ARM to check. Every string of a
// value is ARM text at any depth: one inside a list or object that ARM reads as
// an expression must parse and is kept as written, and text the binding itself
// produces by converting a number or boolean to a string is written with
// ArmLiteral. A literal is refused for a secure
// parameter, and for every parameter when the mapping's output depends on a sensitive value. A
// parameter with no default that admits no null and has no key is refused,
// because a nested deployment's parameters cannot be supplied when it runs.
func bindParameters(n SourcedNode, template map[string]any) (map[string]any, error) {
	where := fmt.Sprintf("the template sourced for instance %q", n.Identity)
	declared, _ := template[sectionParameters].(map[string]any)
	definitions, _ := template[sectionDefinitions].(map[string]any)
	supplied, err := suppliedValues(n)
	if err != nil {
		return nil, err
	}

	declaredByFold := map[string]string{}
	for _, name := range sortedKeys(declared) {
		if _, taken := declaredByFold[strings.ToLower(name)]; !taken {
			declaredByFold[strings.ToLower(name)] = name
		}
	}
	keyByDeclared := map[string]string{}
	keyByFold := map[string]string{}
	var unknown []string
	for _, key := range sortedKeys(supplied) {
		fold := strings.ToLower(key)
		if other, dup := keyByFold[fold]; dup {
			return nil, refuse(plugincondition.ErrPluginOutputNameCollision,
				fmt.Sprintf("the values mapping of %s writes the keys %q and %q, which ARM reads as one parameter name without regard to case; write one of them", where, other, key))
		}
		keyByFold[fold] = key
		name, ok := declaredByFold[fold]
		if !ok {
			unknown = append(unknown, key)
			continue
		}
		keyByDeclared[name] = key
	}
	if len(unknown) > 0 {
		return nil, refuse(plugincondition.ErrPluginRequiredInputUnresolved,
			fmt.Sprintf("the values mapping of %s names %s, which the template does not declare as a parameter; %s; correct the key",
				where, quoted(unknown), declares(sortedKeys(declared))))
	}

	bindings := map[string]any{}
	sensitiveLiterals := sensitivemapping.NewLiterals(n.SensitiveValues)
	var unbound []string
	for _, name := range sortedKeys(declared) {
		decl, _ := declared[name].(map[string]any)
		key, mapped := keyByDeclared[name]
		if !mapped {
			if _, hasDefault := decl[paramDefault]; !hasDefault && decl[paramNullable] != true {
				unbound = append(unbound, name)
			}
			continue
		}
		entry, literal, err := bindOne(where, name, decl, definitions, supplied[key])
		if err != nil {
			return nil, err
		}
		sensitiveLiterals.Add(name, literal)
		bindings[name] = entry
	}
	if err := sensitiveLiterals.Refusal(sensitivemapping.Wording{
		Provider: "arm-provider",
		Mapping:  "the values mapping of " + where,
		Inputs:   parameterList,
		Output:   "the template",
		Remedy:   "bind each to an expression or a Key Vault reference",
	}); err != nil {
		return nil, err
	}
	if len(unbound) > 0 {
		return nil, refuse(plugincondition.ErrPluginRequiredInputUnresolved,
			fmt.Sprintf("%s has no value mapped to %s, which declares no default and does not admit null; a nested deployment's parameters cannot be supplied when it runs, so map each one, writing %s to read a top-level parameter the Recipe's artifacts fragment declares",
				where, parameterList(unbound), parameterReads(unbound)))
	}
	return bindings, nil
}

// suppliedValues returns the values mapping as a tree of plain JSON values:
// objects, lists, strings, booleans and numbers kept as written. A value that
// cannot be written as JSON, such as a number that is not one, is refused naming
// its key.
func suppliedValues(n SourcedNode) (map[string]any, error) {
	deep := n.Values.TemplateAlphabeticalMapDeep()
	out := make(map[string]any, len(deep))
	for _, key := range sortedKeys(deep) {
		raw, err := json.Marshal(deep[key])
		if err != nil {
			return nil, valueNotRepresentable(fmt.Sprintf("arm-provider: the value mapped to %q in the values mapping of the template sourced for instance %q cannot be written as JSON; map a value JSON can hold", key, n.Identity))
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		var v any
		if err := dec.Decode(&v); err != nil {
			return nil, valueNotRepresentable(fmt.Sprintf("arm-provider: the value mapped to %q in the values mapping of the template sourced for instance %q cannot be read back as JSON; map a value JSON can hold", key, n.Identity))
		}
		out[key] = v
	}
	return out, nil
}

// bindOne returns the properties.parameters entry for one value and whether the
// value was a literal.
func bindOne(where, name string, decl, definitions map[string]any, value any) (entry any, literal bool, err error) {
	notRepresentable := func(format string, args ...any) error {
		return refuse(plugincondition.ErrPluginValueNotRepresentable,
			fmt.Sprintf("the value mapped to parameter %q of %s ", name, where)+fmt.Sprintf(format, args...))
	}
	typ, byRef := parameterType(decl, definitions)
	secure := isSecureType(typ)

	if value == nil {
		if decl[paramNullable] != true {
			return nil, true, notRepresentable("is null, and the parameter does not declare nullable; map a value, or declare the parameter nullable")
		}
		return map[string]any{"value": nil}, true, nil
	}
	pointer := "/" + jsonpointer.Escape(name) + "/value"
	if text, ok := value.(string); ok && armexpr.IsExpression(text) {
		if err := checkStrings(text, pointer); err != nil {
			return nil, false, withParameter(notRepresentable, err)
		}
		return map[string]any{"value": text}, false, nil
	}
	if isKeyVaultReference(value) {
		if !secure {
			return nil, false, notRepresentable("is a Key Vault reference, which ARM accepts only for a securestring or secureObject parameter; declare the parameter as one, or map an expression")
		}
		return value, false, nil
	}
	if secure {
		return nil, true, notRepresentable("is a literal for a %s parameter, which would write the secret into the template as text; map a Key Vault reference or an expression", typeName(decl, definitions))
	}
	if err := checkStrings(value, pointer); err != nil {
		return nil, true, withParameter(notRepresentable, err)
	}
	if byRef || typ == "" {
		return map[string]any{"value": value}, true, nil
	}

	converted, ok := convertLiteral(typ, value)
	if !ok {
		return nil, true, notRepresentable("is not %s, the declared type %q of the parameter; map a value of that type", article(typ), typ)
	}
	if constraint := violatedConstraint(decl, converted); constraint != "" {
		return nil, true, notRepresentable("does not satisfy the %s of the parameter, which ARM would refuse when the deployment runs; map a value the parameter admits", constraint)
	}
	return map[string]any{"value": converted}, true, nil
}

// parameterType returns the lower-cased type a parameter declares and whether it
// declares it through a $ref into the template's definitions. A $ref is followed
// one hop; a $ref that resolves to nothing has no type.
func parameterType(decl, definitions map[string]any) (typ string, byRef bool) {
	if t, ok := decl[paramType].(string); ok {
		return strings.ToLower(t), false
	}
	ref, ok := decl[paramRef].(string)
	if !ok {
		return "", false
	}
	if name, ok := strings.CutPrefix(ref, definitionsPrefix); ok {
		if d, ok := definitions[name].(map[string]any); ok {
			t, _ := d[paramType].(string)
			return strings.ToLower(t), true
		}
	}
	return "", true
}

// isSecureType reports whether a lower-cased parameter type, as parameterType
// returns it, is one ARM keeps out of a deployment's history: securestring or
// secureObject.
func isSecureType(typ string) bool {
	return typ == typeSecureString || typ == typeSecureObject
}

// typeName returns the type a parameter declares, as written, for a sentence.
func typeName(decl, definitions map[string]any) string {
	if t, ok := decl[paramType].(string); ok {
		return t
	}
	if ref, ok := decl[paramRef].(string); ok {
		if name, ok := strings.CutPrefix(ref, definitionsPrefix); ok {
			if d, ok := definitions[name].(map[string]any); ok {
				if t, ok := d[paramType].(string); ok {
					return t
				}
			}
		}
	}
	return "secure"
}

// isKeyVaultReference reports whether v is exactly an object of the form
// {reference: {keyVault: {id}, secretName[, secretVersion]}}, the shape ARM reads
// as a Key Vault secret in place of a parameter's value.
func isKeyVaultReference(v any) bool {
	top, ok := v.(map[string]any)
	if !ok || len(top) != 1 {
		return false
	}
	ref, ok := top["reference"].(map[string]any)
	if !ok {
		return false
	}
	for k := range ref {
		if k != "keyVault" && k != "secretName" && k != "secretVersion" {
			return false
		}
	}
	vault, ok := ref["keyVault"].(map[string]any)
	if !ok || len(vault) != 1 {
		return false
	}
	if _, ok := vault["id"].(string); !ok {
		return false
	}
	if _, ok := ref["secretName"].(string); !ok {
		return false
	}
	if version, present := ref["secretVersion"]; present {
		if _, ok := version.(string); !ok {
			return false
		}
	}
	return true
}

// convertLiteral converts a literal to the declared type: text for a string, a
// whole number for an int, true or false for a bool, a list for an array and an
// object for an object. A scalar of another kind is read as ARM reads the same
// scalar written in a parameters file: a number or boolean given to a string
// parameter becomes its text, and text given to an int or bool parameter must
// read as one. A type the binding does not convert is returned as written.
func convertLiteral(typ string, v any) (any, bool) {
	switch typ {
	case typeString:
		switch x := v.(type) {
		case string:
			return x, true
		case json.Number:
			return ArmLiteral(x.String()), true
		case bool:
			return ArmLiteral(strconv.FormatBool(x)), true
		}
	case typeInt:
		switch x := v.(type) {
		case json.Number:
			if i, err := strconv.ParseInt(x.String(), 10, 64); err == nil {
				return json.Number(strconv.FormatInt(i, 10)), true
			}
		case string:
			if i, err := strconv.ParseInt(x, 10, 64); err == nil {
				return json.Number(strconv.FormatInt(i, 10)), true
			}
		}
	case typeBool:
		switch x := v.(type) {
		case bool:
			return x, true
		case string:
			if b, err := strconv.ParseBool(strings.ToLower(x)); err == nil && (strings.EqualFold(x, "true") || strings.EqualFold(x, "false")) {
				return b, true
			}
		}
	case typeArray:
		if x, ok := v.([]any); ok {
			return x, true
		}
	case typeObject:
		if x, ok := v.(map[string]any); ok {
			return x, true
		}
	default:
		return v, true
	}
	return nil, false
}

// violatedConstraint returns the name of the first constraint of a parameter that
// a converted literal does not satisfy, or "" when it satisfies them all.
func violatedConstraint(decl map[string]any, v any) string {
	if allowed, ok := decl[paramAllowedValues].([]any); ok {
		got := canonical(v)
		admitted := false
		for _, a := range allowed {
			if canonical(a) == got {
				admitted = true
				break
			}
		}
		if !admitted {
			return paramAllowedValues
		}
	}
	size := -1
	switch x := v.(type) {
	case string:
		size = utf8.RuneCountInString(x)
	case []any:
		size = len(x)
	}
	if size >= 0 {
		if limit, ok := limitOf(decl[paramMinLength]); ok && float64(size) < limit {
			return paramMinLength
		}
		if limit, ok := limitOf(decl[paramMaxLength]); ok && float64(size) > limit {
			return paramMaxLength
		}
	}
	if num, ok := v.(json.Number); ok {
		n, err := num.Float64()
		if err == nil {
			if limit, ok := limitOf(decl[paramMinValue]); ok && n < limit {
				return paramMinValue
			}
			if limit, ok := limitOf(decl[paramMaxValue]); ok && n > limit {
				return paramMaxValue
			}
		}
	}
	return ""
}

// limitOf reads a constraint's number.
func limitOf(v any) (float64, bool) {
	switch x := v.(type) {
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case float64:
		return x, true
	}
	return 0, false
}

// canonical writes a value as JSON with sorted keys, so two values compare equal
// exactly when they hold the same data.
func canonical(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(b)
}

// withParameter restates a refusal the fragment reader raised for a string of a
// bound value as a refusal naming the parameter, keeping its sentence.
func withParameter(notRepresentable func(string, ...any) error, err error) error {
	return notRepresentable("is refused: %s", strings.TrimPrefix(messageOf(err), "arm-provider: "))
}

// article returns a type name with the article a sentence needs.
func article(typ string) string {
	if typ == typeInt || typ == typeArray || typ == typeObject {
		return "an " + typ
	}
	return "a " + typ
}

// quoted writes names as a quoted, comma-separated list.
func quoted(names []string) string {
	q := make([]string, len(names))
	for i, n := range names {
		q[i] = strconv.Quote(n)
	}
	return strings.Join(q, ", ")
}

// parameterList writes names as "parameter "a"" or "parameters "a", "b"".
func parameterList(names []string) string {
	if len(names) == 1 {
		return "parameter " + quoted(names)
	}
	return "parameters " + quoted(names)
}

// declares says which parameters a template declares.
func declares(names []string) string {
	if len(names) == 0 {
		return "the template declares no parameters"
	}
	return "the template declares " + quoted(names)
}

// parameterReads writes the expression that reads each named top-level
// parameter, as a comma-separated list.
func parameterReads(names []string) string {
	reads := make([]string, len(names))
	for i, n := range names {
		reads[i] = "[parameters(" + StringLiteral(n) + ")]"
	}
	return strings.Join(reads, ", ")
}
