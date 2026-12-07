// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package wasm

import (
	"reflect"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// The full provider contract is single-sourced at two different schemas: the
// describe-socket schema generates ProviderContract here, and the entity schema
// generates types.PluginSpecProviderContract. No compiler check ties them to
// each other, and the host-side mappers between them copy field by field, so a
// field added to one schema and missed on the other would compile and then be
// dropped silently at the boundary. This guard compares the two top-level field
// sets by Go field name (the wire spells names snake_case and the entity
// camelCase, so the json tags differ by convention). Nested shapes are not
// recursed into; the input-kinds shape has its own guard.
func TestProviderContractFieldSetsMatchAcrossWireAndEntity(t *testing.T) {
	wire := fieldNames(reflect.TypeFor[ProviderContract]())
	entity := fieldNames(reflect.TypeFor[types.PluginSpecProviderContract]())
	if len(wire) == 0 || len(entity) == 0 {
		t.Fatalf("a shape declares no fields (wire %d, entity %d); the guard would compare nothing", len(wire), len(entity))
	}
	if missing := difference(entity, wire); len(missing) > 0 {
		t.Errorf("wasm.ProviderContract is missing field(s) %s, which the entity's provider contract declares",
			strings.Join(missing, ", "))
	}
	if extra := difference(wire, entity); len(extra) > 0 {
		t.Errorf("wasm.ProviderContract declares field(s) %s that the entity's provider contract does not",
			strings.Join(extra, ", "))
	}
}
