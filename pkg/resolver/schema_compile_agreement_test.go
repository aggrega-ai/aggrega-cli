// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/compactform"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"go.yaml.in/yaml/v3"
)

// agreementLibrary is a SchemaLibrary entry set the candidate schemas below
// reach from more than one pillar: a shared definitions block, an anchor, and a
// recursive definition.
const agreementLibrary = `apiVersion: aggrega.ai/v1beta1
kind: SchemaLibrary
metadata:
  name: Shared
  version: 1.0.0
spec:
  schemas:
    Port:
      port: { type: integer }
    Tree:
      $defs:
        node:
          type: object
          properties:
            child: { $ref: "#/$defs/node" }
      $ref: "#/$defs/node"
    Anchored:
      $defs:
        a: { $anchor: dup, type: string }
      properties:
        x: { $ref: "#dup" }
`

// compileEachPillarThenWhole compiles every pillar body on its own, as the load
// does, and then the whole schema node, as the contract producers do. perPillar
// is whether every pillar compiled; whole is the whole compile's error.
func compileEachPillarThenWhole(
	t *testing.T, src string, wholeLibs, pillarLibs map[string]types.SchemaLibrary,
) (perPillar bool, whole error) {
	t.Helper()
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(src), &doc); err != nil {
		t.Fatalf("schema fixture parse: %v", err)
	}
	root := doc.Content[0]
	perPillar = true
	for i := 0; i+1 < len(root.Content); i += 2 {
		opts := []compactform.CompileOption{compactform.WithConsumerFile("schema.yaml")}
		if pillarLibs != nil {
			opts = append(opts, compactform.WithSchemaLibraries(pillarLibs))
		}
		if _, err := compactform.Compile(root.Content[i+1], opts...); err != nil {
			perPillar = false
		}
	}
	var wholeOpts []compactform.CompileOption
	if wholeLibs != nil {
		wholeOpts = append(wholeOpts, compactform.WithSchemaLibraries(wholeLibs))
	}
	_, whole = compactform.Compile(root, wholeOpts...)
	return perPillar, whole
}

func agreementLibraries(t *testing.T) map[string]types.SchemaLibrary {
	t.Helper()
	var lib types.SchemaLibrary
	if err := yaml.Unmarshal([]byte(agreementLibrary), &lib); err != nil {
		t.Fatalf("library fixture parse: %v", err)
	}
	return map[string]types.SchemaLibrary{lib.Metadata.Name: lib}
}

// TestWholeSchemaCompileAgreesWithPerPillarCompile holds that a schema whose every
// pillar compiles on its own also compiles as one document, so the load's
// per-pillar compile bounds the whole-schema compiles the contract producers run.
func TestWholeSchemaCompileAgreesWithPerPillarCompile(t *testing.T) {
	t.Parallel()
	libs := agreementLibraries(t)
	candidates := []struct{ name, src string }{
		{"a library $ref reachable from two pillars", `
values:
  $ref: "Shared#/schemas/Port"
infra:
  $ref: "Shared#/schemas/Port"
`},
		{"a YAML anchor aliased across pillars", `
values:
  shared: &shared { type: string }
infra:
  other: *shared
provides:
  third: *shared
`},
		{"a duplicate $anchor reached from two pillars", `
values:
  $ref: "Shared#/schemas/Anchored"
infra:
  $ref: "Shared#/schemas/Anchored"
`},
		{"a recursive definition reached from two pillars", `
values:
  $ref: "Shared#/schemas/Tree"
provides:
  $ref: "Shared#/schemas/Tree"
`},
		{"inline $defs repeated in two pillars", `
values:
  $defs: { n: { type: string } }
  properties:
    a: { $ref: "#/$defs/n" }
infra:
  $defs: { n: { type: integer } }
  properties:
    a: { $ref: "#/$defs/n" }
`},
	}
	for _, c := range candidates {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			perPillar, whole := compileEachPillarThenWhole(t, c.src, libs, libs)
			if !perPillar {
				t.Fatal("fixture is invalid: a pillar failed to compile on its own")
			}
			if whole != nil {
				t.Fatalf("every pillar compiles but the whole schema fails: %v", whole)
			}
		})
	}
}

// TestWholeSchemaCompileAgreementCanFail plants the disagreement the test above
// guards against, so its assertion is shown able to fail: the pillars compile
// with their library while the whole is compiled without it, and a malformed
// $ref fails both.
func TestWholeSchemaCompileAgreementCanFail(t *testing.T) {
	t.Parallel()
	libs := agreementLibraries(t)
	const src = `
values:
  $ref: "Shared#/schemas/Port"
infra:
  $ref: "Shared#/schemas/Port"
`
	perPillar, whole := compileEachPillarThenWhole(t, src, nil, libs)
	if !perPillar || whole == nil {
		t.Fatalf("planted disagreement not observed: perPillar=%v whole=%v", perPillar, whole)
	}

	const malformed = `
values:
  $ref: "Shared#/schemas/NoSuchEntry"
`
	perPillar, whole = compileEachPillarThenWhole(t, malformed, libs, libs)
	if perPillar || whole == nil {
		t.Fatalf("malformed $ref should fail per-pillar and whole: perPillar=%v whole=%v", perPillar, whole)
	}
}
