// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// Package schemamirror holds a hand-written Go type to the JSON Schema that
// publishes the same contract, position by position and in both directions. It
// is test support: a guard test walks a schema document against a Go type and
// asserts the findings are empty.
//
// The walk pairs a schema position with a Go type: an object with declared
// properties against a struct, by json tag; an object whose entries are data
// against a keyed map, through its additionalProperties; an array against a
// slice, through its items. A position the schema leaves open — an object with
// no declared properties that admits any — is opaque on purpose and ends the
// walk there, as does an interface-typed field and a reference into another
// schema document, which that document's own alignment holds.
package schemamirror

import (
	"reflect"
	"strings"
)

// Findings is what one walk reports.
type Findings struct {
	// Unbound names schema properties the Go type has no field for.
	Unbound []string
	// Undeclared names Go fields the schema does not declare.
	Undeclared []string
}

// Walk pairs one schema position with one Go type and records every
// property-versus-field disagreement beneath it.
func Walk(node any, goType reflect.Type, path string, defs map[string]any, out *Findings) {
	schema, ok := resolve(node, defs)
	if !ok {
		return
	}
	for goType.Kind() == reflect.Pointer {
		goType = goType.Elem()
	}
	switch goType.Kind() {
	case reflect.Interface:
		return
	case reflect.Slice, reflect.Array:
		Walk(schema["items"], goType.Elem(), path+"[]", defs, out)
		return
	case reflect.Map:
		walkEntries(schema, goType.Elem(), path, defs, out)
		return
	case reflect.Struct:
	default:
		return
	}
	if strings.HasPrefix(goType.Name(), "OrderedMap[") {
		values, _ := goType.FieldByName("values")
		walkEntries(schema, values.Type.Elem(), path, defs, out)
		return
	}
	props, declares := schema["properties"].(map[string]any)
	if !declares {
		// An object that declares no property is open by design; a struct read
		// against it carries no contract to compare.
		return
	}
	fields := map[string]reflect.Type{}
	for i := 0; i < goType.NumField(); i++ {
		f := goType.Field(i)
		name := strings.Split(f.Tag.Get("json"), ",")[0]
		if name == "" || name == "-" {
			continue
		}
		fields[name] = f.Type
		if _, declared := props[name]; !declared {
			out.Undeclared = append(out.Undeclared, path+"."+name)
		}
	}
	for name, sub := range props {
		fieldType, bound := fields[name]
		if !bound {
			out.Unbound = append(out.Unbound, path+"."+name)
			continue
		}
		Walk(sub, fieldType, path+"."+name, defs, out)
	}
}

// walkEntries walks a keyed map: every entry the schema names and
// every entry it admits are read as the map's element type.
func walkEntries(schema map[string]any, elem reflect.Type, path string, defs map[string]any, out *Findings) {
	if props, ok := schema["properties"].(map[string]any); ok {
		for name, sub := range props {
			Walk(sub, elem, path+"."+name, defs, out)
		}
	}
	if entry, ok := schema["additionalProperties"].(map[string]any); ok {
		Walk(entry, elem, path+".*", defs, out)
	}
}

// resolve follows a reference within the document and picks the one
// object-shaped arm of a nullable union. It reports false where the walk ends: a
// reference into another schema document, or a position with nothing to compare.
func resolve(node any, defs map[string]any) (map[string]any, bool) {
	schema, ok := node.(map[string]any)
	if !ok {
		return nil, false
	}
	if ref, isRef := schema["$ref"].(string); isRef {
		name, local := strings.CutPrefix(ref, "#/$defs/")
		if !local {
			return nil, false
		}
		return resolve(defs[name], defs)
	}
	if arms, union := schema["oneOf"].([]any); union {
		for _, arm := range arms {
			armSchema, _ := arm.(map[string]any)
			if _, isRef := armSchema["$ref"]; isRef {
				return resolve(armSchema, defs)
			}
			if armSchema["type"] == "object" {
				return resolve(armSchema, defs)
			}
		}
		return nil, false
	}
	return schema, true
}
