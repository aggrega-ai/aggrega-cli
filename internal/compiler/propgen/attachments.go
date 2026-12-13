// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package propgen

import (
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
	"pgregory.net/rapid"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// ExpectedLeaf is one leaf of an attachment's values or infra as the graph
// holds it: its value and the authoring act that wrote it.
type ExpectedLeaf struct {
	// Value is the leaf's value as the documents write it.
	Value string
	// Origin is explicit for a leaf an attachment block writes, and annotation
	// for one a Manifest binding expands an annotation into.
	Origin types.AttachmentOrigin
	// Side is the document an annotation-origin leaf's annotation is written in,
	// aggregate or release, and empty for an explicit leaf.
	Side string
	// AnnotationKey is the annotation an annotation-origin leaf comes from, and
	// empty for an explicit leaf.
	AnnotationKey string
}

// ExpectedAttachment is one attachment a node holds.
type ExpectedAttachment struct {
	// Type is the attachment's Feature type.
	Type string
	// Origin is explicit where every leaf is explicit, annotation where every
	// leaf comes from the expansion of one annotation on one side, and mixed
	// where the leaves come from more than one source: an attachment block and
	// an expansion, or the expansions of one annotation written in both the
	// Aggregate and the Release. An attachment with no leaf takes the origin of
	// the first contribution to it.
	Origin types.AttachmentOrigin
	// AnnotationKey is the annotation an annotation-origin attachment comes from,
	// and empty for any other origin.
	AnnotationKey string
	// Values and Infra are the attachment's leaves, by dotted path.
	Values, Infra map[string]ExpectedLeaf
}

// AttachmentCase is a Composition whose attachments carry values and infra and
// whose documents carry annotations, the Manifest binding some of those
// annotations to Features, and the attachments the graph holds.
type AttachmentCase struct {
	// Composition is the composition, its documents carrying the attachments'
	// leaves and the annotations. Its expected graph still holds: neither adds,
	// removes or redirects a connection.
	Composition Composition
	// Manifest is the Manifest document, in YAML. It declares the annotation
	// bindings and nothing else.
	Manifest string
	// Expected is, for every component the graph holds, the attachments it
	// holds by name, empty where it holds none.
	Expected map[string]map[string]ExpectedAttachment
}

// leafPaths are the paths an attachment's leaves and a binding's routes are
// drawn from. Two sit under one parent, so a merge meets two leaves inside one
// nested mapping; none is the parent of another, so no leaf replaces a subtree.
var leafPaths = []string{"a", "b", "n.x", "n.y"}

// The two documents an annotation is written in, as a leaf's provenance names
// them.
const (
	sideAggregate = "aggregate"
	sideRelease   = "release"
)

// Attachments draws an AttachmentCase.
//
// It draws a Composition and writes into its documents: leaves under the
// attachments a component, a subsystem, a boundary and a boundary's component
// declare, values on the Aggregate's and a module's and infra on the
// Release's; annotations on components, subsystems, boundaries and the
// Release's component entries, in every document; and a Manifest binding some
// annotation keys to a Feature, each routing to values paths, infra paths or
// both. An annotation is written as null or an empty mapping, which opt its
// key out, or as a value the rules over an authored annotation accept: a
// scalar where the binding declares one path and it lies in the writing
// document's pillar, a scalar where no binding names the key, or a mapping of
// subkeys the binding routes in that pillar. A binding key is often the name of
// an attachment, and an attachment's name fixes its Feature type, so a binding
// names the type an attachment of its key already carries.
//
// Attachments a connection carries are not drawn: a connection's slots are the
// ones its socket declares, and the catalog [CompositionCatalog] serves
// declares none.
//
// Expected is computed from the documents alone, as an independent statement of
// where a graph's attachments come from, and calls no part of the build: it
// restates the attachment tiers, the annotation cascade, the routing of an
// annotation through its binding and the leaf merge deliberately, as a second
// account a defect in the first cannot move. The tiers, for one component:
//
//  1. a module's component: its own attachments, then those of the module's
//     subsystems holding it, outermost first, ranked below everything the
//     importing Aggregate declares, and with no annotation expanded (the
//     annotations a module writes reach no binding);
//  2. the Aggregate's component: its own attachments, then the expansions of
//     its annotations, as its subsystems and it write them, under every name it
//     does not already hold an attachment of;
//  3. the Aggregate's subsystems holding it, outermost first;
//  4. the Release's boundaries holding it, outermost first;
//  5. the Release's entry for it: its own attachments, then the expansions of
//     its annotations, as its boundaries and it write them, under every name the
//     entry does not already hold an attachment of.
//
// Every tier but the annotation expansions is explicit. A leaf goes to the
// explicit contribution that writes it with the highest rank, the last of
// several equal ones; a contribution on the importing documents outranks one
// in a module, then one naming the component outranks one reaching it through
// a subsystem or a boundary. A leaf no explicit contribution writes goes to the
// expansion that writes it.
func Attachments() *rapid.Generator[AttachmentCase] {
	return rapid.Custom(func(t *rapid.T) AttachmentCase {
		c := Compositions().Draw(t, "composition")
		d := &attachmentDraw{t: t, typeOf: map[string]string{}}

		aggregate := d.parse(c.Aggregate)
		modules := make([]*yaml.Node, len(c.Modules))
		for i, m := range c.Modules {
			modules[i] = d.parse(m.Document)
		}
		var release *yaml.Node
		if c.Release != "" {
			release = d.parse(c.Release)
		}
		for _, doc := range append([]*yaml.Node{aggregate, release}, modules...) {
			d.collectTypes(doc)
		}
		d.drawBindings()

		components := d.aggregateComponents(aggregate, "")
		importName := map[string]string{}
		for _, e := range pairs(get(get(aggregate, "spec"), "aggregates")) {
			importName[scalarAt(e.value, "type")] = e.key
		}
		for i, m := range c.Modules {
			components = append(components, d.aggregateComponents(modules[i], importName[m.Type])...)
		}
		placements := map[string]releasePlacement{}
		if release != nil {
			d.releasePlacements(get(get(release, "spec"), "boundaries"), nil, placements)
		}

		expected := map[string]map[string]ExpectedAttachment{}
		for _, id := range c.Expected.Nodes {
			at := slices.IndexFunc(components, func(ac aggregateComponent) bool { return ac.id == id })
			if at < 0 {
				t.Fatalf("the graph's component %q is in no drawn document", id)
			}
			p, placed := placements[id]
			expected[id] = expectedAttachments(components[at], p, placed, d.bindings)
		}

		cd := &compositionDraw{t: t}
		c.Aggregate = cd.render(mapping{node: aggregate})
		c.Modules = slices.Clone(c.Modules)
		for i := range c.Modules {
			c.Modules[i].Document = cd.render(mapping{node: modules[i]})
		}
		if release != nil {
			c.Release = cd.render(mapping{node: release})
		}
		return AttachmentCase{Composition: c, Manifest: cd.render(d.manifest()), Expected: expected}
	})
}

type leaf struct{ path, value string }

type authoredAttachment struct {
	name, featureType string
	leaves            []leaf
}

// annotationValue is one annotation's value as written: an opt-out, spelled
// null or as an empty mapping, a scalar, or a mapping of subkeys.
type annotationValue struct {
	optOut, emptyMapping bool
	scalar               *string
	subkeys              []leaf
}

type annotationEntry struct {
	key   string
	value annotationValue
}

// scope is what one block of a document writes for the components it reaches:
// its attachments, in author order, and its annotations.
type scope struct {
	attachments []authoredAttachment
	annotations []annotationEntry
}

// binding is one Manifest annotation binding.
type binding struct {
	key, feature  string
	values, infra []string
}

// aggregateComponent is one component an Aggregate document declares, with the
// blocks that reach it there.
type aggregateComponent struct {
	id     string
	module bool
	own    scope
	// chain is the subsystems holding the component, outermost first.
	chain []scope
}

// releasePlacement is where the Release places one component: the boundaries
// from the outermost to the one declaring it, and its entry there.
type releasePlacement struct {
	chain []scope
	entry scope
}

// attachmentDraw is the state of one AttachmentCase draw.
type attachmentDraw struct {
	t *rapid.T
	// names is every attachment name the documents declare, in encounter order,
	// and typeOf the Feature type each, and each binding key, is fixed to.
	names  []string
	typeOf map[string]string
	// bindings are the Manifest's bindings, and annotationKeys the keys an
	// annotation is written under: every binding key and one no binding names.
	bindings       []binding
	annotationKeys []string
}

func (d *attachmentDraw) parse(document string) *yaml.Node {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(document), &doc); err != nil || len(doc.Content) != 1 {
		d.t.Fatalf("a drawn document does not parse: %v\n%s", err, document)
	}
	return doc.Content[0]
}

type pair struct {
	key   string
	value *yaml.Node
}

// pairs lists a mapping's entries in document order, and none for a node that
// is absent or no mapping.
func pairs(m *yaml.Node) []pair {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	out := make([]pair, 0, len(m.Content)/2)
	for i := 0; i+1 < len(m.Content); i += 2 {
		out = append(out, pair{key: m.Content[i].Value, value: m.Content[i+1]})
	}
	return out
}

func get(m *yaml.Node, key string) *yaml.Node {
	for _, p := range pairs(m) {
		if p.key == key {
			return p.value
		}
	}
	return nil
}

func scalarAt(m *yaml.Node, key string) string {
	if v := get(m, key); v != nil {
		return v.Value
	}
	return ""
}

// collectTypes records the Feature type of every attachment a document
// declares.
func (d *attachmentDraw) collectTypes(n *yaml.Node) {
	if n == nil {
		return
	}
	for _, p := range pairs(n) {
		if p.key == "features" {
			for _, a := range pairs(p.value) {
				if _, seen := d.typeOf[a.key]; !seen {
					d.names = append(d.names, a.key)
					d.typeOf[a.key] = scalarAt(a.value, "type")
				}
			}
		}
		d.collectTypes(p.value)
	}
}

// drawBindings draws up to three bindings, keyed by attachment names two times
// in three, each routing one or two paths in values, in infra or in both, no
// path in both.
func (d *attachmentDraw) drawBindings() {
	t := d.t
	keyName := name(nameAlphabet)
	if len(d.names) > 0 {
		keyName = rapid.OneOf(rapid.SampledFrom(d.names), rapid.SampledFrom(d.names), name(nameAlphabet))
	}
	keys := rapid.SliceOfNDistinct(keyName, 0, 3, rapid.ID[string]).Draw(t, "binding keys")
	for _, k := range keys {
		feature, fixed := d.typeOf[k]
		if !fixed {
			feature = rapid.SampledFrom(featureTypes).Draw(t, "bound feature type")
			d.typeOf[k] = feature
		}
		paths := rapid.Permutation(leafPaths).Draw(t, "binding paths")
		nValues := rapid.IntRange(0, 2).Draw(t, "values paths")
		nInfra := rapid.IntRange(0, 2).Draw(t, "infra paths")
		if nValues+nInfra == 0 {
			nValues = 1
		}
		d.bindings = append(d.bindings, binding{
			key: k, feature: feature,
			values: paths[:nValues], infra: paths[nValues : nValues+nInfra],
		})
	}
	unbound := name(nameAlphabet).Filter(func(s string) bool { return !slices.Contains(keys, s) }).Draw(t, "unbound annotation key")
	d.annotationKeys = append(slices.Clone(keys), unbound)
}

func (d *attachmentDraw) binding(key string) (binding, bool) {
	at := slices.IndexFunc(d.bindings, func(b binding) bool { return b.key == key })
	if at < 0 {
		return binding{}, false
	}
	return d.bindings[at], true
}

// aggregateComponents writes leaves and annotations into an Aggregate
// document, the root one where prefix is empty and a module's otherwise, and
// lists the components it declares.
func (d *attachmentDraw) aggregateComponents(doc *yaml.Node, prefix string) []aggregateComponent {
	spec := get(doc, "spec")
	var out []aggregateComponent
	emit := func(name string, node *yaml.Node, chain []scope) {
		out = append(out, aggregateComponent{
			id: qualify(prefix, name), module: prefix != "",
			own: d.block(node, types.PillarValues, sideAggregate), chain: chain,
		})
	}
	for _, c := range pairs(get(spec, "components")) {
		emit(c.key, c.value, nil)
	}
	var walk func(subsystems *yaml.Node, chain []scope)
	walk = func(subsystems *yaml.Node, chain []scope) {
		for _, s := range pairs(subsystems) {
			inner := append(slices.Clone(chain), d.block(s.value, types.PillarValues, sideAggregate))
			for _, c := range pairs(get(s.value, "components")) {
				emit(c.key, c.value, inner)
			}
			walk(get(s.value, "subsystems"), inner)
		}
	}
	walk(get(spec, "subsystems"), nil)
	return out
}

// releasePlacements writes leaves and annotations into a Release's boundary
// tree and records where it places each component.
func (d *attachmentDraw) releasePlacements(boundaries *yaml.Node, chain []scope, into map[string]releasePlacement) {
	for _, b := range pairs(boundaries) {
		inner := append(slices.Clone(chain), d.block(b.value, types.PillarInfra, sideRelease))
		for _, c := range pairs(get(b.value, "components")) {
			into[c.key] = releasePlacement{chain: inner, entry: d.block(c.value, types.PillarInfra, sideRelease)}
		}
		d.releasePlacements(get(b.value, "boundaries"), inner, into)
	}
}

// block writes leaves of pillar under each attachment a block declares, and
// annotations on the block, and returns what it then writes.
func (d *attachmentDraw) block(node *yaml.Node, pillar, side string) scope {
	var s scope
	for _, a := range pairs(get(node, "features")) {
		s.attachments = append(s.attachments, authoredAttachment{
			name: a.key, featureType: scalarAt(a.value, "type"), leaves: d.leaves(a.value, pillar),
		})
	}
	s.annotations = d.annotations(node, side)
	return s
}

// leaves writes nothing, an empty mapping or one to three leaves under pillar
// on an attachment, and returns the leaves written.
func (d *attachmentDraw) leaves(attachment *yaml.Node, pillar string) []leaf {
	t := d.t
	switch rapid.IntRange(0, 3).Draw(t, "attachment "+pillar) {
	case 0:
		return nil
	case 1:
		setKey(attachment, pillar, &yaml.Node{Kind: yaml.MappingNode, Style: yaml.FlowStyle})
		return nil
	}
	paths := rapid.SliceOfNDistinct(rapid.SampledFrom(leafPaths), 1, 3, rapid.ID[string]).Draw(t, "leaf paths")
	out := make([]leaf, len(paths))
	for i, p := range paths {
		out[i] = leaf{path: p, value: Key().Draw(t, "leaf value")}
	}
	setKey(attachment, pillar, leavesNode(out))
	return out
}

// leavesNode writes leaves as a mapping, a dotted path as nested mappings.
func leavesNode(leaves []leaf) *yaml.Node {
	out := newMapping()
	var parents []string
	var nested []mapping
	for _, l := range leaves {
		head, rest, dotted := strings.Cut(l.path, ".")
		if !dotted {
			out.set(head, text(l.value))
			continue
		}
		at := slices.Index(parents, head)
		if at < 0 {
			parents = append(parents, head)
			nested = append(nested, newMapping())
			at = len(nested) - 1
			out.set(head, nested[at].node)
		}
		nested[at].set(rest, text(l.value))
	}
	return out.node
}

func setKey(m *yaml.Node, key string, value *yaml.Node) {
	m.Content = append(m.Content, text(key), value)
}

// annotations writes up to two annotations on a block, under keys bound and
// unbound, and returns them.
func (d *attachmentDraw) annotations(node *yaml.Node, side string) []annotationEntry {
	t := d.t
	keys := rapid.SliceOfNDistinct(rapid.SampledFrom(d.annotationKeys), 0, 2, rapid.ID[string]).Draw(t, "annotation keys")
	if len(keys) == 0 {
		return nil
	}
	out := make([]annotationEntry, len(keys))
	written := newMapping()
	for i, k := range keys {
		v := d.annotationValue(k, side)
		out[i] = annotationEntry{key: k, value: v}
		written.set(k, annotationNode(v))
	}
	setKey(node, "annotations", written.node)
	return out
}

const (
	writeOptOut = iota
	writeScalar
	writeStructured
)

// annotationValue draws a value for an annotation under key written in side's
// document that the rules over an authored annotation accept.
func (d *attachmentDraw) annotationValue(key, side string) annotationValue {
	t := d.t
	// A scalar spelled "null" or "~" is read as the null opt-out wherever it is
	// written, which the opt-out drawn here already covers.
	scalar := Key().Filter(func(s string) bool { return s != "" && s != "null" && s != "~" })
	b, bound := d.binding(key)
	if !bound {
		if rapid.IntRange(0, 2).Draw(t, "unbound annotation opts out") == 0 {
			return d.optOut()
		}
		s := scalar.Draw(t, "unbound annotation value")
		return annotationValue{scalar: &s}
	}
	paths := sidePaths(b, side)
	choices := []int{writeOptOut}
	if len(b.values)+len(b.infra) == 1 && len(paths) == 1 {
		choices = append(choices, writeScalar, writeScalar)
	}
	if len(paths) > 0 {
		choices = append(choices, writeStructured, writeStructured)
	}
	switch rapid.SampledFrom(choices).Draw(t, "annotation shape") {
	case writeScalar:
		s := rapid.OneOf(rapid.Just(""), scalar).Draw(t, "annotation value")
		return annotationValue{scalar: &s}
	case writeStructured:
		subkeys := rapid.SliceOfNDistinct(rapid.SampledFrom(paths), 1, len(paths), rapid.ID[string]).Draw(t, "annotation subkeys")
		out := annotationValue{}
		for _, sk := range subkeys {
			out.subkeys = append(out.subkeys, leaf{path: sk, value: Key().Draw(t, "annotation subvalue")})
		}
		return out
	}
	return d.optOut()
}

func (d *attachmentDraw) optOut() annotationValue {
	return annotationValue{optOut: true, emptyMapping: rapid.Bool().Draw(d.t, "opt-out spelled as an empty mapping")}
}

// sidePaths is the paths a binding routes in the pillar of side's document.
func sidePaths(b binding, side string) []string {
	if side == sideRelease {
		return b.infra
	}
	return b.values
}

func annotationNode(v annotationValue) *yaml.Node {
	switch {
	case v.scalar != nil:
		return text(*v.scalar)
	case len(v.subkeys) > 0:
		m := newMapping()
		for _, sk := range v.subkeys {
			m.set(sk.path, text(sk.value))
		}
		return m.node
	case v.emptyMapping:
		return &yaml.Node{Kind: yaml.MappingNode, Style: yaml.FlowStyle}
	}
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
}

// manifest renders the Manifest declaring the drawn bindings.
func (d *attachmentDraw) manifest() mapping {
	list := func(paths []string) *yaml.Node {
		n := &yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle}
		for _, p := range paths {
			n.Content = append(n.Content, text(p))
		}
		return n
	}
	annotations := newMapping()
	for _, b := range d.bindings {
		maps := newMapping()
		if len(b.values) > 0 {
			maps.set("values", list(b.values))
		}
		if len(b.infra) > 0 {
			maps.set("infra", list(b.infra))
		}
		annotations.set(b.key, newMapping().set("feature", text(b.feature)).set("maps", maps.node).node)
	}
	features := newMapping().set("annotations", annotations.node)
	return header("Manifest", "composition").
		set("spec", newMapping().set("mappings", newMapping().set("features", features.node).node).node)
}

// rank is the authoring scope a contribution comes from: authority first, a
// declaration on the importing documents above one in a module, then reach, a
// declaration naming the component above one reaching it through a subsystem
// or a boundary.
type rank struct{ authority, reach int }

func (r rank) below(o rank) bool {
	if r.authority != o.authority {
		return r.authority < o.authority
	}
	return r.reach < o.reach
}

// contribution is one attachment as one tier contributes it to one component.
type contribution struct {
	name, featureType string
	origin            types.AttachmentOrigin
	side, key         string
	rank              rank
	values, infra     []leaf
}

func (c contribution) leaf(pillar, path string) (string, bool) {
	leaves := c.values
	if pillar == types.PillarInfra {
		leaves = c.infra
	}
	at := slices.IndexFunc(leaves, func(l leaf) bool { return l.path == path })
	if at < 0 {
		return "", false
	}
	return leaves[at].value, true
}

func explicit(attachments []authoredAttachment, r rank, pillar string) []contribution {
	out := make([]contribution, len(attachments))
	for i, a := range attachments {
		out[i] = contribution{name: a.name, featureType: a.featureType, origin: types.OriginExplicit, rank: r}
		if pillar == types.PillarInfra {
			out[i].infra = a.leaves
		} else {
			out[i].values = a.leaves
		}
	}
	return out
}

// effective is the annotations in force at the end of levels, outermost first:
// a later level's value replaces an earlier one, two mappings merge subkey by
// subkey with the later winning, and an opt-out removes the key.
func effective(levels [][]annotationEntry) []annotationEntry {
	var out []annotationEntry
	for _, level := range levels {
		for _, a := range level {
			at := slices.IndexFunc(out, func(e annotationEntry) bool { return e.key == a.key })
			switch {
			case a.value.optOut:
				if at >= 0 {
					out = slices.Delete(out, at, at+1)
				}
			case at < 0:
				out = append(out, a)
			case out[at].value.scalar != nil || a.value.scalar != nil:
				out[at] = a
			default:
				merged := slices.Clone(out[at].value.subkeys)
				for _, sk := range a.value.subkeys {
					if i := slices.IndexFunc(merged, func(l leaf) bool { return l.path == sk.path }); i >= 0 {
						merged[i] = sk
					} else {
						merged = append(merged, sk)
					}
				}
				out[at] = annotationEntry{key: a.key, value: annotationValue{subkeys: merged}}
			}
		}
	}
	return out
}

// expansions is the attachments the bindings expand the annotations in force
// into, for a block holding the attachments held: one per bound key the block
// holds no attachment of, its leaves the paths the value routes to in side's
// pillar. A scalar routes to the binding's one path where it declares one, and
// an empty scalar writes no leaf; a mapping routes each subkey to the path it
// names.
func expansions(side string, levels [][]annotationEntry, held scope, bindings []binding, r rank) []contribution {
	var out []contribution
	for _, a := range effective(levels) {
		at := slices.IndexFunc(bindings, func(b binding) bool { return b.key == a.key })
		if at < 0 {
			continue
		}
		if slices.ContainsFunc(held.attachments, func(h authoredAttachment) bool { return h.name == a.key }) {
			continue
		}
		b := bindings[at]
		paths := sidePaths(b, side)
		var leaves []leaf
		if s := a.value.scalar; s != nil {
			if *s != "" && len(b.values)+len(b.infra) == 1 && len(paths) == 1 {
				leaves = []leaf{{path: paths[0], value: *s}}
			}
		} else {
			for _, sk := range a.value.subkeys {
				if slices.Contains(paths, sk.path) {
					leaves = append(leaves, sk)
				}
			}
		}
		c := contribution{name: a.key, featureType: b.feature, origin: types.OriginAnnotation, side: side, key: a.key, rank: r}
		if side == sideRelease {
			c.infra = leaves
		} else {
			c.values = leaves
		}
		out = append(out, c)
	}
	return out
}

const (
	authorityModule    = 0
	authorityImporting = 1
	reachShared        = 0
	reachComponent     = 1
)

// expectedAttachments is the attachments a component holds, from the blocks
// that reach it, in tier order.
func expectedAttachments(c aggregateComponent, p releasePlacement, placed bool, bindings []binding) map[string]ExpectedAttachment {
	authority := authorityImporting
	if c.module {
		authority = authorityModule
	}
	levels := func(chain []scope, own scope) [][]annotationEntry {
		var out [][]annotationEntry
		for _, s := range chain {
			out = append(out, s.annotations)
		}
		return append(out, own.annotations)
	}
	contributions := explicit(c.own.attachments, rank{authority, reachComponent}, types.PillarValues)
	if !c.module {
		contributions = append(contributions,
			expansions(sideAggregate, levels(c.chain, c.own), c.own, bindings, rank{authority, reachComponent})...)
	}
	for _, s := range c.chain {
		contributions = append(contributions, explicit(s.attachments, rank{authority, reachShared}, types.PillarValues)...)
	}
	if placed {
		for _, s := range p.chain {
			contributions = append(contributions, explicit(s.attachments, rank{authorityImporting, reachShared}, types.PillarInfra)...)
		}
		contributions = append(contributions, explicit(p.entry.attachments, rank{authorityImporting, reachComponent}, types.PillarInfra)...)
		contributions = append(contributions,
			expansions(sideRelease, levels(p.chain, p.entry), p.entry, bindings, rank{authorityImporting, reachComponent})...)
	}

	out := map[string]ExpectedAttachment{}
	var names []string
	for _, ct := range contributions {
		if !slices.Contains(names, ct.name) {
			names = append(names, ct.name)
		}
	}
	for _, n := range names {
		var of []contribution
		for _, ct := range contributions {
			if ct.name == n {
				of = append(of, ct)
			}
		}
		a := ExpectedAttachment{
			Type:   of[0].featureType,
			Values: owned(of, types.PillarValues),
			Infra:  owned(of, types.PillarInfra),
		}
		a.Origin, a.AnnotationKey = origin(of[0], a.Values, a.Infra)
		out[n] = a
	}
	return out
}

// owned is each leaf of pillar the contributions write, held by the explicit
// contribution of the highest rank, the last of equals, or where none is
// explicit by the expansion that writes it.
func owned(of []contribution, pillar string) map[string]ExpectedLeaf {
	out := map[string]ExpectedLeaf{}
	var paths []string
	for _, ct := range of {
		leaves := ct.values
		if pillar == types.PillarInfra {
			leaves = ct.infra
		}
		for _, l := range leaves {
			if !slices.Contains(paths, l.path) {
				paths = append(paths, l.path)
			}
		}
	}
	for _, path := range paths {
		for _, wanted := range []types.AttachmentOrigin{types.OriginExplicit, types.OriginAnnotation} {
			var owner *contribution
			var value string
			for i := range of {
				v, writes := of[i].leaf(pillar, path)
				if !writes || of[i].origin != wanted || (owner != nil && of[i].rank.below(owner.rank)) {
					continue
				}
				owner, value = &of[i], v
			}
			if owner != nil {
				out[path] = ExpectedLeaf{Value: value, Origin: owner.origin, Side: owner.side, AnnotationKey: owner.key}
				break
			}
		}
	}
	return out
}

// origin is an attachment's origin from its leaves, or from the first
// contribution to it where it has none.
func origin(first contribution, values, infra map[string]ExpectedLeaf) (types.AttachmentOrigin, string) {
	if len(values)+len(infra) == 0 {
		return first.origin, first.key
	}
	explicitLeaf := false
	var sources []string
	for _, pillar := range []map[string]ExpectedLeaf{values, infra} {
		for _, l := range pillar {
			if l.Origin == types.OriginExplicit {
				explicitLeaf = true
				continue
			}
			if source := l.Side + "\x00" + l.AnnotationKey; !slices.Contains(sources, source) {
				sources = append(sources, source)
			}
		}
	}
	switch {
	case len(sources) == 0:
		return types.OriginExplicit, ""
	case !explicitLeaf && len(sources) == 1:
		_, key, _ := strings.Cut(sources[0], "\x00")
		return types.OriginAnnotation, key
	}
	return types.OriginMixed, ""
}
