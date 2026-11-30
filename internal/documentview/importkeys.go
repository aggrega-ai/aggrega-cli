// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package documentview

import (
	"strconv"
	"strings"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// ImportKey is the key that, written as the only key of a field's map where the
// field accepts it, asks for the field's whole content to be read from elsewhere.
// It is a language directive, so a document writing it as a key anywhere else is
// asking for content that nothing supplies.
const ImportKey = "$import"

// importKeyReader collects the paths of the blocks an authored document writes
// `$import` into, in the order it reads them.
//
// It is the one reader of the per-instance blocks of an Aggregate and of a
// Release, so the two kinds are held to one reading of what a block is and what
// writing the key into it means.
type importKeyReader struct {
	blocks []string
}

// join names one level beneath a block's parent path.
func join(parent string, names ...string) string {
	if parent == "" {
		return strings.Join(names, ".")
	}
	return parent + "." + strings.Join(names, ".")
}

// noteImportKey records path when the map writes the key.
func noteImportKey[V any](r *importKeyReader, path string, m *types.OrderedMap[V]) {
	if _, written := m.Get(ImportKey); written {
		r.blocks = append(r.blocks, path)
	}
}

// aggregateInstanceImportKeyBlocks returns the per-instance blocks of an
// Aggregate that write `$import` at their root: subsystems before components, and
// each in the order the document writes them.
func aggregateInstanceImportKeyBlocks(spec *types.AggregateSpec) []string {
	var r importKeyReader
	r.aggregateScope("", &spec.Subsystems, &spec.Components)
	return r.blocks
}

// aggregateScope reads the subsystems and components one scope of an Aggregate
// writes, beneath parent.
func (r *importKeyReader) aggregateScope(
	parent string,
	subsystems *types.OrderedMap[types.Subsystem],
	components *types.OrderedMap[types.ComponentInstance],
) {
	for name, sub := range subsystems.All() {
		at := join(parent, "subsystems", name)
		noteImportKey(r, join(at, "annotations"), &sub.Annotations)
		r.aggregateAttachments(at, &sub.Features)
		r.aggregateScope(at, &sub.Subsystems, &sub.Components)
	}
	for name, c := range components.All() {
		at := join(parent, "components", name)
		noteImportKey(r, join(at, "values"), &c.Values)
		noteImportKey(r, join(at, "annotations"), &c.Annotations)
		r.aggregateAttachments(at, &c.Features)
		for socket, sv := range c.Uses.All() {
			for alias, e := range sv.Verbose.All() {
				edge := join(at, "uses", socket, alias)
				noteImportKey(r, join(edge, "values"), &e.Values)
				for slot, a := range e.Features.All() {
					noteImportKey(r, join(edge, "features", slot, "values"), &a.Values)
				}
			}
		}
	}
}

// aggregateAttachments reads the attachments written under parent's `features`
// and the connections each draws.
func (r *importKeyReader) aggregateAttachments(parent string, features *types.OrderedMap[types.FeatureInstance]) {
	for name, f := range features.All() {
		at := join(parent, "features", name)
		noteImportKey(r, join(at, "values"), &f.Values)
		for socket, sv := range f.Uses.All() {
			for alias, e := range sv.Verbose.All() {
				noteImportKey(r, join(at, "uses", socket, alias, "values"), &e.Values)
			}
		}
	}
}

// releaseInstanceImportKeyBlocks returns the per-instance blocks of a Release
// that write `$import` at their root: boundaries before components, and each in
// the order the document writes them.
func releaseInstanceImportKeyBlocks(spec *types.ReleaseSpec) []string {
	var r importKeyReader
	r.releaseBoundaries("", &spec.Boundaries)
	r.releaseComponents("", &spec.Components)
	return r.blocks
}

// releaseBoundaries reads the boundaries written under parent, and everything
// each routes.
func (r *importKeyReader) releaseBoundaries(parent string, boundaries *types.OrderedMap[types.Boundary]) {
	for name, b := range boundaries.All() {
		at := join(parent, "boundaries", name)
		noteImportKey(r, join(at, "annotations"), &b.Annotations)
		r.releaseAttachments(at, &b.Features)
		r.releaseBoundaries(at, &b.Boundaries)
		r.releaseComponents(at, &b.Components)
		r.releaseRoutings(at, &b.Aggregates)
	}
}

// releaseRoutings reads the sub-module routings written under parent.
func (r *importKeyReader) releaseRoutings(parent string, routings *types.OrderedMap[types.AggregateRouting]) {
	for name, routing := range routings.All() {
		at := join(parent, "aggregates", name)
		r.releaseComponents(at, &routing.Components)
		r.releaseRoutings(at, &routing.Aggregates)
	}
}

// releaseComponents reads the routed components written under parent.
func (r *importKeyReader) releaseComponents(parent string, components *types.OrderedMap[types.BoundaryComponent]) {
	for name, c := range components.All() {
		at := join(parent, "components", name)
		noteImportKey(r, join(at, "annotations"), &c.Annotations)
		noteImportKey(r, join(at, "infra"), &c.Infra)
		r.releaseAttachments(at, &c.Features)
		for socket, aliases := range c.Uses.All() {
			for alias, e := range aliases.All() {
				edge := join(at, "uses", socket, alias)
				noteImportKey(r, join(edge, "infra"), &e.Infra)
				for slot, a := range e.Features.All() {
					noteImportKey(r, join(edge, "features", slot, "infra"), &a.Infra)
				}
			}
		}
	}
}

// releaseAttachments reads the attachments written under parent's `features`.
func (r *importKeyReader) releaseAttachments(parent string, features *types.OrderedMap[types.BoundaryFeature]) {
	for name, f := range features.All() {
		noteImportKey(r, join(parent, "features", name, "infra"), &f.Infra)
	}
}

// featureSelectorImportKeyTerms returns the entries of a Feature's appliesToAnyOf
// list that write a flat key-value map holding `$import` as a key, each named by
// its position in the list.
func featureSelectorImportKeyTerms(spec *types.FeatureSpec) []string {
	var terms []string
	for i := range spec.AppliesToAnyOf {
		term := &spec.AppliesToAnyOf[i]
		if !term.IsMap() {
			continue
		}
		if _, written := term.Labels.Get(ImportKey); written {
			terms = append(terms, "appliesToAnyOf["+strconv.Itoa(i)+"]")
		}
	}
	return terms
}
