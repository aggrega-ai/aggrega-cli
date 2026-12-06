// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package pipeline

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// releaseWithComponents builds a minimal resolved Release carrying one boundary
// and the named components, so a test can address two coordinates in it.
func releaseWithComponents(boundary string, components ...string) *types.Release {
	b := types.Boundary{}
	for _, name := range components {
		b.Components.Set(name, types.BoundaryComponent{})
	}
	rel := &types.Release{}
	rel.Spec.Boundaries.Set(boundary, b)
	return rel
}

// injection is one annotation-transform injection carrying a string value.
func injection(boundary, component, key, value string) AnnotationInjection {
	raw, _ := json.Marshal(value)
	return AnnotationInjection{BoundaryPath: boundary, ComponentName: component, AnnotationKey: key, AnnotationValue: raw}
}

// TestAnnotationInjectionsRefuseDuplicateTarget proves that an
// annotation-transform output carrying two injections for one boundary path,
// component and annotation key halts with ErrAnnotationInjectionDuplicateTarget,
// naming the role, the target and both injections' positions, and that the
// refused output leaves the Release untouched. A pair carrying one value twice is
// refused too: the target is what the two share, not the value.
func TestAnnotationInjectionsRefuseDuplicateTarget(t *testing.T) {
	cases := []struct {
		name   string
		second string
	}{
		{name: "different values", second: "b"},
		{name: "the same value", second: "a"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rr := &resolver.ResolveResult{Release: releaseWithComponent("edge", "api")}
			_, targetSet := annotationTargets(rr.Release)

			out := AnnotationTransformOutput{Injections: []AnnotationInjection{
				injection("edge", "api", "k", "a"),
				injection("edge", "api", "k", tc.second),
			}}
			err := applyAnnotationInjections(rr, out, targetSet, "proof://x")
			if err == nil {
				t.Fatalf("two injections setting annotation %q on edge/api: expected a halt, got nil", "k")
			}
			if !errors.Is(err, ErrAnnotationInjectionDuplicateTarget()) {
				t.Fatalf("halt not errors.Is ErrAnnotationInjectionDuplicateTarget: %v", err)
			}
			if errors.Is(err, ErrAnnotationInjectionRejected()) {
				t.Fatalf("a duplicate target is its own condition, not the coordinate-or-value refusal: %v", err)
			}
			for _, want := range []string{
				"annotation-transform",
				`injections 0 and 1`,
				`annotation "k"`,
				`boundary "edge"`,
				`component "api"`,
			} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("halt does not name %s: %v", want, err)
				}
			}

			b, _ := rr.Release.Spec.Boundaries.Get("edge")
			comp, _ := b.Components.Get("api")
			if _, ok := comp.Annotations.Get("k"); ok {
				t.Errorf("a refused output applied annotation %q", "k")
			}
			if _, ok := comp.Annotations.Get(injectedByAnnotationKey); ok {
				t.Errorf("a refused output stamped %s", injectedByAnnotationKey)
			}
			if len(rr.AnnotationProvenance) != 0 {
				t.Errorf("a refused output seeded the provenance side-table: %v", rr.AnnotationProvenance)
			}
		})
	}
}

// TestAnnotationInjectionsAcceptDistinctTargets is the control beside the
// refusal: injections sharing a component but not a key, or a key but not a
// component, name different targets, and every one of them is applied. A single
// injection and an empty list pass as well, the empty list without a panic.
func TestAnnotationInjectionsAcceptDistinctTargets(t *testing.T) {
	cases := []struct {
		name       string
		injections []AnnotationInjection
		applied    [][2]string
	}{
		{
			name:       "one component, two keys",
			injections: []AnnotationInjection{injection("edge", "api", "k", "a"), injection("edge", "api", "j", "b")},
			applied:    [][2]string{{"api", "k"}, {"api", "j"}},
		},
		{
			name:       "one key, two components",
			injections: []AnnotationInjection{injection("edge", "api", "k", "a"), injection("edge", "web", "k", "b")},
			applied:    [][2]string{{"api", "k"}, {"web", "k"}},
		},
		{
			name:       "a single injection",
			injections: []AnnotationInjection{injection("edge", "api", "k", "a")},
			applied:    [][2]string{{"api", "k"}},
		},
		{
			name:       "an empty list",
			injections: []AnnotationInjection{},
		},
		{
			name: "no list",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rr := &resolver.ResolveResult{Release: releaseWithComponents("edge", "api", "web")}
			_, targetSet := annotationTargets(rr.Release)

			out := AnnotationTransformOutput{Injections: tc.injections}
			if err := applyAnnotationInjections(rr, out, targetSet, "proof://x"); err != nil {
				t.Fatalf("injections naming distinct targets: unexpected halt: %v", err)
			}
			b, _ := rr.Release.Spec.Boundaries.Get("edge")
			for _, at := range tc.applied {
				comp, _ := b.Components.Get(at[0])
				if _, ok := comp.Annotations.Get(at[1]); !ok {
					t.Errorf("annotation %q not applied to component %q", at[1], at[0])
				}
			}
		})
	}
}
