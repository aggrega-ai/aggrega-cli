// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	"strings"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// WireAggregateAnnotations walks the Aggregate's subsystem and
// component tree and computes the per-component effective annotation
// set, applying the cascade: subsystem annotations propagate to nested
// subsystems and to contained components; closer-level overrides
// parent per-key; whole-value nils opt out of inherited keys;
// structured-value subkey nils opt out per-subkey.
//
// Returns a map from canonical component path to the post-cascade
// resolved OrderedMap[string]. Canonical component paths use dotted
// notation reflecting the authoring tree structure:
//
//   - Subsystem-contained component:     subsystems.<sub>.components.<name>
//   - Nested-subsystem component:        subsystems.<outer>.subsystems.<inner>.components.<name>
//
// A component authored at the top-level `.spec.components` surface is reached
// through the synthesized default subsystem and keys at
// subsystems.default.components.<name>.
//
// [AggregateAnnotationComponentPath] composes the same key from the dotted
// subsystem path a flattened node carries, so a node's entry is looked up rather
// than recomputed.
//
// The returned map values are the renderer-facing Scalar-projection of
// the post-flatten cascade: only scalar entries surface in the
// projection so consumers (template substitution, etc.) see a
// string-keyed string-valued map. Structured annotations flow through
// the parallel expansion cascade in annotation_expansion.go and
// synthesize Feature attachments rather than entering the render
// context here.
//
// Returns nil when agg is nil.
func WireAggregateAnnotations(na types.NormalizedAggregate) map[string]types.OrderedMap[string] {
	agg := na.Aggregate()
	if agg == nil {
		return nil
	}
	perComponent := map[string]types.OrderedMap[string]{}

	// The accumulator is the cascade: the AnnotationValue sum-type map is carried
	// through the descent so structured-value subkey opt-outs at any scope keep
	// suppressing inherited subkeys for deeper scopes. Scalar-projecting to
	// OrderedMap[string] happens only at the renderer-facing leaf, where the
	// per-component effective set is finalized for template substitution.
	//
	// No visitor callback fails, so the walk cannot.
	_ = types.WalkInstanceTree(agg.Spec.Subsystems, types.SubsystemTree(), "", types.OrderedMap[*types.AnnotationValue]{},
		types.InstanceTreeVisitor[types.Subsystem, types.ComponentInstance, types.OrderedMap[*types.AnnotationValue]]{
			Path: aggregateAnnotationScopePath,
			// Merge the inherited cascade with this subsystem's own annotations per the
			// AnnotationValue rules: whole-value nils opt out wholesale; structured +
			// structured deep-merges per subkey with per-subkey nil opt-out; shape
			// mismatches replace.
			Enter: func(sub types.Subsystem, _, _ string, inherited types.OrderedMap[*types.AnnotationValue]) types.OrderedMap[*types.AnnotationValue] {
				return mergeAnnotationValueMaps(inherited, sub.Annotations)
			},
			// Merge the component's own annotations on top of the subsystem-level
			// cascade, then project to the OrderedMap[string] downstream consumers use.
			Visit: func(comp types.ComponentInstance, name, path string, _ bool, cascade types.OrderedMap[*types.AnnotationValue]) error {
				compAnnotations := mergeAnnotationValueMaps(cascade, comp.Annotations)
				perComponent[aggregateAnnotationComponentPath(path, name)] = types.ScalarOnly(compAnnotations)
				return nil
			},
		})

	return perComponent
}

// AggregateAnnotationComponentPath returns the key [WireAggregateAnnotations]
// files one component's effective annotation set under, given the dotted
// subsystem path [types.JoinSubsystemPath] spells — "a" for a top-level
// subsystem, "a.b" for one nested inside it, the path a flattened node carries —
// and the component's instance name.
//
// The key is composed segment by segment through the same composers the walk
// uses, so a reader holding the dotted path and the walk cannot come to spell one
// component two ways. Splitting on the dot is exact because a subsystem name
// cannot contain one: the Aggregate schema admits only letters, digits, hyphens
// and underscores in a subsystem name.
func AggregateAnnotationComponentPath(subsystemPath, name string) string {
	scope := ""
	for _, segment := range strings.Split(subsystemPath, ".") {
		scope = aggregateAnnotationScopePath(scope, segment, false)
	}
	return aggregateAnnotationComponentPath(scope, name)
}

// AnnotationCoordinates calls visit once for each component [ExpandAnnotations]
// visits, in the order it visits them: every component of the Release's
// boundary tree, then every component of the Aggregate's subsystem tree, which a
// component written at the Aggregate's top level reaches inside the default
// subsystem. visit receives the first two of the coordinates
// [AnnotationProvenanceKey] files that component's side-table entries under —
// the boundary path and the component's name in the Release, the component's
// path and the empty name in the Aggregate — and the names of the attachments
// the component holds, in author order, in a slice visit may keep.
//
// It reads the documents and writes nothing, so asked before the expansion it
// names the attachments the documents declare, and asked after it, those and
// every attachment the expansion added.
func AnnotationCoordinates(rr *ResolveResult, visit func(path, component string, attachments []string)) {
	if rr == nil {
		return
	}
	// No visitor callback fails, so neither walk can.
	if rr.Release != nil {
		_ = types.WalkInstanceTree(rr.Release.Spec.Boundaries, types.BoundaryTree(), "", struct{}{},
			types.InstanceTreeVisitor[types.Boundary, types.BoundaryComponent, struct{}]{
				Path: joinBoundaryPath,
				Visit: func(comp types.BoundaryComponent, name, path string, _ bool, _ struct{}) error {
					visit(path, name, comp.Features.Keys())
					return nil
				},
			})
	}
	if rr.Aggregate != nil {
		_ = types.WalkInstanceTree(types.Normalize(rr.Aggregate).Aggregate().Spec.Subsystems, types.SubsystemTree(), "", struct{}{},
			types.InstanceTreeVisitor[types.Subsystem, types.ComponentInstance, struct{}]{
				Path: aggregateAnnotationScopePath,
				Visit: func(comp types.ComponentInstance, name, path string, _ bool, _ struct{}) error {
					visit(aggregateAnnotationComponentPath(path, name), "", comp.Features.Keys())
					return nil
				},
			})
	}
}

// aggregateAnnotationComponentPath composes the canonical authoring path of one
// component from the path of the subsystem scope holding it:
// "<scope>.components.<name>".
func aggregateAnnotationComponentPath(scopePath, name string) string {
	return scopePath + ".components." + name
}

// aggregateAnnotationScopePath composes the canonical authoring path of one
// annotation scope in the Aggregate's subsystem tree: "subsystems.<s>" at the top
// level and "subsystems.<outer>.subsystems.<inner>" below it. The component leaf
// appends ".components.<name>".
//
// It satisfies [types.InstanceTreeVisitor.Path]; the path does not vary with the
// synthesized flag, because a component folded into the synthesized default keys
// at subsystems.default.components.<name> like any other.
func aggregateAnnotationScopePath(parentPath, name string, _ bool) string {
	if parentPath == "" {
		return "subsystems." + name
	}
	return parentPath + ".subsystems." + name
}
