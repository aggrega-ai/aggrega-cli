// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// Package irtest holds test support for fixtures that build IR values by hand.
//
// A hand-written IR edge is the one IR shape a test constructs field by field,
// so a forgotten field survives in the fixture even when the pipeline would
// always populate it. The helpers here hold such fixtures to the IR schema.
package irtest

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/aggrega-ai/aggrega-cli/pkg/validator/envelope"
)

// RequireConformingEdges fails t, once per offending edge, when an edge does
// not conform to the IR schema. Each edge is placed alone in an otherwise
// minimal IR document and validated through [envelope.ValidateInstance], the
// entry point emitted IR is checked through, so a fixture is held to the same
// reading of the schema. The failure names every schema path the edge
// violates.
//
// It returns the edges unchanged so a literal can be passed through it where it
// is built.
func RequireConformingEdges(t testing.TB, edges ...types.IREdge) []types.IREdge {
	t.Helper()
	for i, e := range edges {
		findings, err := validateEdge(e)
		if err != nil {
			t.Errorf("edge %d (%q -> %q): IR schema engine error: %v", i, e.Source, e.Target, err)
			continue
		}
		if len(findings) == 0 {
			continue
		}
		var b strings.Builder
		for j, f := range findings {
			if j > 0 {
				b.WriteString("; ")
			}
			path := f.FieldPath
			if path == "" {
				path = "(root)"
			}
			fmt.Fprintf(&b, "%s: %s", path, f.Message)
		}
		t.Errorf("edge %d (%q -> %q) does not conform to the IR schema: %s", i, e.Source, e.Target, b.String())
	}
	return edges
}

// ConformingEdge is [RequireConformingEdges] for one edge, returning it so a
// literal can be passed through it where it is built.
func ConformingEdge(t testing.TB, e types.IREdge) types.IREdge {
	t.Helper()
	RequireConformingEdges(t, e)
	return e
}

func validateEdge(e types.IREdge) ([]findingView, error) {
	g := types.IRGraph{
		APIVersion: "aggrega.ai/v1beta1",
		Kind:       types.IRKind,
		Metadata:   types.IRMetadata{AggregateName: "edge-fixture"},
		Spec: types.IRSpec{
			Nodes:                types.OrderedMap[types.IRNode]{},
			Edges:                []types.IREdge{e},
			ValuesMapping:        types.OrderedMap[json.RawMessage]{},
			InfraMapping:         types.OrderedMap[json.RawMessage]{},
			FeatureValuesMapping: types.OrderedMap[types.OrderedMap[types.IRFeatureEntry]]{},
			Provenance: types.IRProvenance{
				SchemaVersion:    "v1beta1",
				CompilerVersion:  "fixture",
				AggregateVersion: "1.0.0",
				ManifestVersion:  "1.0.0",
				ReleaseVersion:   "1.0.0",
			},
		},
	}
	raw, err := json.Marshal(g)
	if err != nil {
		return nil, err
	}
	var instance any
	if err := json.Unmarshal(raw, &instance); err != nil {
		return nil, err
	}
	findings, err := envelope.ValidateInstance(envelope.KindIR, instance)
	if err != nil {
		return nil, err
	}
	out := make([]findingView, len(findings))
	for i, f := range findings {
		out[i] = findingView{FieldPath: f.FieldPath, Message: f.Message}
	}
	return out, nil
}

// findingView is the part of a schema finding a failure message reports.
type findingView struct {
	FieldPath string
	Message   string
}
