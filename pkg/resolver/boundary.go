// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// BoundaryInfra is the per-component context produced by walking the Release
// boundary tree. Downstream phases (renderer, IR builder) look up a component's
// boundary context by component instance name; the keying contract is enforced
// by WireBoundaryInfra returning a map keyed by the leaf component name.
//
// A component belongs to exactly one boundary — a name declared in more than one
// is rejected at Release load — so the keying is unambiguous by construction and
// no per-name arbitration happens here.
//
// Annotations carry the full cascaded result: parent boundary annotations
// merged with the current boundary's own annotations, then merged with the
// BoundaryComponent.annotations of the component itself. Each layer overrides
// the previous per key.
//
// BoundaryPath is the slash-separated traversal path to the boundary that
// contained the component (e.g. "aws-prod/eks-main/payments").
//
// Directory and SubDirectory are the output-path hints declared on the
// boundary that contained the component; they do not inherit from parent
// boundaries. SubDirectory follows component-overrides-boundary precedence:
// a non-empty BoundaryComponent.subDirectory wins over the boundary's value.
//
// SyncWave is the deployment wave inherited from the IMMEDIATE containing
// boundary's syncWave field. Default 0 (signed integer; negative permitted).
// Nested boundaries do NOT inherit from outer boundaries — each boundary
// declares its own SyncWave. Operators wanting "all of outer is wave 1,
// including its inner sub-boundary" declare syncWave: 1 on both. The IR
// builder reads bi.SyncWave to populate IRNode.SyncWave per-component.
type BoundaryInfra struct {
	Infra types.OrderedMap[any] // physical sizing from boundary_component.infra

	// Annotations is the renderer-facing Scalar projection of the
	// post-cascade annotation set for this component scope. Only
	// scalar annotation values surface here; structured annotation
	// values are excluded by construction (they participate in the
	// cascade but flow through Feature expansion rather than
	// template substitution). Consumers needing the full
	// AnnotationValue shape — including structured values for
	// per-subkey routing or attribution — read fresh from the
	// authoring types at rr.Release.Spec.Boundaries.<...>.Annotations
	// rather than from this field. The annotation-expansion phase
	// does exactly that.
	Annotations types.OrderedMap[string]

	BoundaryPath string // e.g. "aws-prod/eks-main/payments"
	Directory    string // resolved output directory
	SubDirectory string // resolved sub-directory
	SyncWave     int    // deployment wave from the containing boundary's syncWave (default 0)
	Synthesized  bool   // true when the containing boundary is the compiler-synthesized default (routes output to dist/ flat)
}

// WireBoundaryInfra walks the recursive Release boundary tree and produces
// two outputs:
//
//   - perComponent: a map keyed by component instance name, each entry a
//     full BoundaryInfra struct including the cascaded annotations with
//     BoundaryComponent.Annotations layered on top.
//   - perBoundary: a map keyed by slash-separated boundary path
//     (e.g. "aws-prod/eks-main/payments"), each entry the cascaded
//     annotation set effective at that boundary level — parent boundaries'
//     annotations merged with the boundary's own annotations, but WITHOUT
//     the per-component overrides. Used by orchestrator-time chart-name
//     match checks (a single chart-name applies per assembly path; the
//     check operates at boundary granularity, not per-component).
//
// The walk is depth-first over Release.spec.boundaries. At each boundary:
//
//   - The current boundary's annotations are merged onto the inherited
//     parent annotations (per-key last-write-wins). The merged set is
//     recorded into perBoundary at the current path.
//   - Every component declared at the boundary is recorded into
//     perComponent. Per-component annotations are merged onto the cascaded
//     boundary annotations as a third layer (per-key last-write-wins).
//   - Nested boundaries are recursed with the cascaded annotations as the
//     inherited input.
//
// Components may appear at any depth in the boundary tree, but each name appears
// at exactly one boundary: a name declared in more than one is rejected at
// Release load, so the walk never overwrites a perComponent entry.
//
// Returns (nil, nil) when release is nil.
//
// This is the two-map projection of [WireBoundaryContexts], for a caller that
// needs no routed-module contexts.
func WireBoundaryInfra(nr types.NormalizedRelease) (map[string]*BoundaryInfra, map[string]types.OrderedMap[string]) {
	perComponent, perBoundary, _ := WireBoundaryContexts(nr)
	return perComponent, perBoundary
}

// WireBoundaryContexts is the full result of the boundary-tree walk
// [WireBoundaryInfra] projects: the same per-component and per-boundary maps,
// plus perRoutedModule — the context a boundary confers on every component of a
// sub-module it routes in, keyed by that module's dotted prefix.
//
// The third map exists because a routing entry that names no components is the
// primary way a Release routes a sub-module, and a sub-module's components exist
// only once its own document is loaded. A build loads it first and names its
// components under the entry ([ResolveInputs.PlaceRoutedComponents]), so they
// reach this walk as entries of their own; where nothing loaded the module, the
// placement is recorded against the module, and the components it covers are
// matched up once they are known — by [RoutedInfraFor], against the module each
// carries.
//
// Its entries are built from the same boundary scope the per-component entries
// are, carrying no per-component overrides, because that is exactly what a
// routing entry contributes: a component routed in with nothing said about it
// must come out indistinguishable from the same component named directly with an
// empty body.
func WireBoundaryContexts(nr types.NormalizedRelease) (
	perComponent map[string]*BoundaryInfra,
	perBoundary map[string]types.OrderedMap[string],
	perRoutedModule map[string]*BoundaryInfra,
) {
	release := nr.Release()
	if release == nil {
		return nil, nil, nil
	}
	perComponent = map[string]*BoundaryInfra{}
	perBoundary = map[string]types.OrderedMap[string]{}
	perRoutedModule = map[string]*BoundaryInfra{}
	// The cascade carries the pointer-tristate so YAML `null` can opt out an
	// inherited annotation; the post-cascade [BoundaryInfra.Annotations] and
	// perBoundary maps exposed to downstream phases are the flattened
	// OrderedMap[string] form — nil entries are filtered out (opt-out applied) and
	// non-nil entries are dereferenced. No visitor callback fails, so the walk
	// cannot.
	_ = types.WalkInstanceTree(release.Spec.Boundaries, types.BoundaryTree(), "", boundaryScope{},
		types.InstanceTreeVisitor[types.Boundary, types.BoundaryComponent, boundaryScope]{
			Path: joinBoundaryPath,
			Enter: func(b types.Boundary, _, path string, inherited boundaryScope) boundaryScope {
				// Merge annotations under the AnnotationValue sum-type cascade: parent
				// cascades down, boundary's own annotations override. IsEmpty entries on
				// the overlay opt out of the inherited binding wholesale; structured
				// overlays per-subkey-merge with structured parents; shape mismatches
				// replace. The merge primitive handles all four cases.
				merged := mergeAnnotationValueMaps(inherited.annotations, b.Annotations)

				// Record the boundary-level cascade BEFORE per-component overrides. The
				// renderer-facing surface consumes the Scalar-projection — only scalar
				// entries surface as template substitution; structured annotations flow
				// through Feature expansion only and do not enter the
				// .parent_boundary.annotations / .context.annotations.* render context.
				perBoundary[path] = types.ScalarOnly(merged)

				// A sub-module routed in here confers this boundary's context on every
				// component it contains. Recorded per module, from the same scope a
				// directly-named component reads, with no per-component layer — a
				// routing entry says where components go and nothing about any one of
				// them.
				for _, module := range types.BoundaryRoutedModules(b) {
					perRoutedModule[module] = &BoundaryInfra{
						Annotations:  types.ScalarOnly(merged),
						BoundaryPath: path,
						Directory:    b.Directory,
						SubDirectory: b.SubDirectory,
						SyncWave:     b.SyncWave,
						Synthesized:  b.Synthesized,
					}
				}

				return boundaryScope{annotations: merged, boundary: b}
			},
			Visit: func(comp types.BoundaryComponent, name, path string, synthesized bool, scope boundaryScope) error {
				// BoundaryComponent.Annotations override the boundary chain per key.
				compAnnotations := mergeAnnotationValueMaps(scope.annotations, comp.Annotations)
				perComponent[name] = &BoundaryInfra{
					Infra:        comp.Infra,
					Annotations:  types.ScalarOnly(compAnnotations),
					BoundaryPath: path,
					Directory:    scope.boundary.Directory,
					SubDirectory: resolveSubDirectory(scope.boundary.SubDirectory, comp.SubDirectory),
					SyncWave:     scope.boundary.SyncWave,
					Synthesized:  synthesized,
				}
				return nil
			},
		})
	return perComponent, perBoundary, perRoutedModule
}

// RoutedInfraFor returns the boundary context a node inherits from the routed
// sub-module that contains it, given the map [WireBoundaryContexts] produced and
// the dotted prefix of the module the node came from.
//
// A node whose module was not routed, or that came from no module at all, returns
// false and keeps whatever context it already had.
//
// When a module is routed and a module nested inside it is routed as well, the
// nested one is the more specific instruction and wins. Within one document that
// only ever arises when both name the same boundary, because routing one module's
// components into two boundaries is rejected when the Release loads — so the
// choice cannot change which boundary a node lands in and cannot depend on the
// order the map is read in.
func RoutedInfraFor(perRoutedModule map[string]*BoundaryInfra, sourceAggregate string) (*BoundaryInfra, bool) {
	if len(perRoutedModule) == 0 || sourceAggregate == "" {
		return nil, false
	}
	var best *BoundaryInfra
	longest := -1
	for module, infra := range perRoutedModule {
		if infra == nil || !types.IsUnderModulePrefix(sourceAggregate, module) {
			continue
		}
		if len(module) > longest {
			best, longest = infra, len(module)
		}
	}
	return best, best != nil
}

// boundaryScope is the per-boundary state the infra cascade carries down the
// Release boundary tree: the effective annotation cascade at that boundary, plus
// the boundary itself, whose directory and sync-wave fields land on every
// component routed into it.
type boundaryScope struct {
	annotations types.OrderedMap[*types.AnnotationValue]
	boundary    types.Boundary
}

func resolveSubDirectory(boundaryLevel, componentLevel string) string {
	if componentLevel != "" {
		return componentLevel
	}
	return boundaryLevel
}

// mergeAnnotationValueMaps composes the annotation cascade: base is
// the parent scope's effective set, overlay is the current scope's
// local annotations. The merge applies four rules per overlay entry,
// in author order:
//
//  1. Overlay value is empty (nil pointer OR non-nil pointer to an
//     AnnotationValue with both fields empty — the third state the
//     defensive UnmarshalYAML null branch can produce) → delete the
//     key from the inherited result. Whole-value opt-out. The
//     belt-and-suspenders predicate is [types.AnnotationValue.IsEmpty]
//     so the merge stays correct against future integration changes
//     in the unmarshaller.
//  2. Overlay is Scalar OR inherited is Scalar (shape mismatch or
//     both-scalar) → overlay replaces the inherited entry wholesale.
//     Scalar and Structured carry different shapes; no merge is
//     attempted across them, and the closer cascade level wins.
//  3. Both overlay and inherited are Structured → per-subkey deep
//     merge: union of subkeys in author order; child subkey nil
//     deletes the merged subkey (per-subkey opt-out); child subkey
//     non-nil overwrites the inherited subkey; subkeys present only
//     in the inherited side stand unchanged.
//  4. Key absent from base → overlay introduces the entry (new key).
//
// The output's key order follows base author order with overlay-only
// keys appended in their overlay author order — consistent with the
// "child appends after base" iteration. Same input produces
// byte-identical output across runs.
func mergeAnnotationValueMaps(base, overlay types.OrderedMap[*types.AnnotationValue]) types.OrderedMap[*types.AnnotationValue] {
	result := types.OrderedMap[*types.AnnotationValue]{}
	for k, v := range base.All() {
		result.Set(k, v)
	}
	for k, overlayValue := range overlay.All() {
		if overlayValue.IsEmpty() {
			result.Delete(k)
			continue
		}
		inherited, hasInherited := result.Get(k)
		if !hasInherited || inherited == nil || inherited.IsScalar() || overlayValue.IsScalar() {
			result.Set(k, overlayValue)
			continue
		}
		// Both inherited and overlay are Structured: per-subkey deep merge.
		merged := types.OrderedMap[any]{}
		for sk, sv := range inherited.Structured.All() {
			merged.Set(sk, sv)
		}
		for sk, sv := range overlayValue.Structured.All() {
			if sv == nil {
				merged.Delete(sk)
				continue
			}
			merged.Set(sk, sv)
		}
		result.Set(k, &types.AnnotationValue{Structured: merged})
	}
	return result
}

// flattenAnnotationValueMap materializes the post-cascade resolved
// annotation set for expansion-side consumers. Nil-pointer entries
// (whole-value opt-out signals already exercised through the merge
// chain) are filtered; non-nil entries are returned as
// AnnotationValue values (pointer indirection collapsed) preserving
// their Scalar / Structured shape. Author order is preserved through
// the filter.
//
// The returned OrderedMap[AnnotationValue] is the contract surface
// the annotation-expansion phase consumes. Render-context template
// substitution sites consume the parallel string-projection via
// [types.ScalarOnly] applied to the pre-flatten map — structured
// values flow through expansion only, not through template
// substrate.
func flattenAnnotationValueMap(m types.OrderedMap[*types.AnnotationValue]) types.OrderedMap[types.AnnotationValue] {
	result := types.OrderedMap[types.AnnotationValue]{}
	for k, v := range m.All() {
		if v.IsEmpty() {
			continue
		}
		result.Set(k, *v)
	}
	return result
}

// WalkReleaseBoundaries visits every boundary a Release declares with the path
// it is named by, descending into nested scopes, in the document's own order.
//
// A scope normalization synthesized is not visited: the operator declared no such
// scope, so a coordinate naming one would name a key the document does not
// contain. Its children are still descended into, from the empty path, so a
// component placed beneath it is reached by the path the document would spell.
//
// It descends through [types.WalkInstanceTree] over [types.BoundaryTree], composing
// each path through [constraint.JoinBoundaryScope], so it visits the scopes the
// instance-tree walk visits, in its order, under the path the other readers of
// the boundary tree compose. The stages after resolution enumerate a Release's
// boundaries by it, and the presentations answering a fact keyed by a boundary
// read through it too, so a rule is never invoked at a coordinate the
// presentation could not answer.
func WalkReleaseBoundaries(release *types.Release, visit func(path string, b types.Boundary)) {
	if release == nil {
		return
	}
	rel := types.NormalizeRelease(release).Release()
	if rel == nil {
		return
	}
	// The visitor has no callback that fails, so the walk cannot.
	_ = types.WalkInstanceTree(rel.Spec.Boundaries, types.BoundaryTree(), "", struct{}{},
		types.InstanceTreeVisitor[types.Boundary, types.BoundaryComponent, struct{}]{
			Path: constraint.JoinBoundaryScope,
			Enter: func(b types.Boundary, _, path string, acc struct{}) struct{} {
				if !b.Synthesized {
					visit(path, b)
				}
				return acc
			},
		})
}
