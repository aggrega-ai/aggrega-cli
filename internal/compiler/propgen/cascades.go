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

// The Feature types a Cascades case's attachments name.
const (
	// cascadeDefaulted declares a default in each pillar at two of the keys the
	// leaves are drawn at, one of them nested, and admits any other key.
	cascadeDefaulted = "cascade/defaulted"
	// cascadePlain declares no contract.
	cascadePlain = "cascade/plain"
	// cascadeOther declares no contract either; an attachment naming it beside
	// one of the same name naming another type is a type clash.
	cascadeOther = "cascade/other"
)

// cascadeDefaultKeys are the keys cascadeDefaulted declares a default under:
// `a`, and `x` inside `n`.
var cascadeDefaultKeys = []string{"a", "n", "x"}

// cascadeFeatureDocuments are the Feature documents a Cascades case names. The
// defaulted one writes each pillar as a schema that admits any key, so a leaf
// at any drawn key conforms, and declares its defaults without a type, so a
// scalar and a mapping at a defaulted key both conform.
var cascadeFeatureDocuments = []string{`apiVersion: aggrega.ai/v1beta1
kind: Feature
metadata:
  name: cascade/defaulted
  version: "1.0.0"
spec:
  schema:
    values:
      additionalProperties: true
      properties:
        a: { default: declared-a }
        n:
          properties:
            x: { default: declared-n-x }
    infra:
      additionalProperties: true
      properties:
        a: { default: declared-a }
        n:
          properties:
            x: { default: declared-n-x }
`, `apiVersion: aggrega.ai/v1beta1
kind: Feature
metadata:
  name: cascade/plain
  version: "1.0.0"
spec: {}
`, `apiVersion: aggrega.ai/v1beta1
kind: Feature
metadata:
  name: cascade/other
  version: "1.0.0"
spec: {}
`}

// CascadeFeatures returns a lookup serving the Features a Cascades case's
// attachments name, each by its name and by its name and version joined with a
// colon, and reporting false for any other reference. Each call parses the
// documents afresh, so two builds never share a Feature value.
func CascadeFeatures() func(ref string) (types.Feature, bool) {
	features := make([]types.Feature, 0, len(cascadeFeatureDocuments))
	for _, document := range cascadeFeatureDocuments {
		var f types.Feature
		if err := yaml.Unmarshal([]byte(document), &f); err != nil {
			panic("propgen: a cascade Feature document does not parse: " + err.Error())
		}
		features = append(features, f)
	}
	return func(ref string) (types.Feature, bool) {
		for _, f := range features {
			if ref == f.Metadata.Name || ref == f.Metadata.Name+":"+f.Metadata.Version {
				return f, true
			}
		}
		return types.Feature{}, false
	}
}

// Cascades draws an AttachmentCase whose attachments meet in every tier of the
// cascade and contest one another's leaves.
//
// One or two attachment names are drawn, each with its Feature type, and every
// block of every tier declares each name or not: the components and the
// subsystems of the Aggregate, written at the top of its spec or in a tree of
// subsystems; the components and subsystems of a module the Aggregate imports
// now and then, always in subsystems; the boundaries of the Release, nested now
// and then; and the Release's entry for each component, which sometimes leaves
// the type unwritten. The Aggregate's blocks write values and the Release's
// infra. Now and then a case lets an attachment of the Aggregate or of a
// boundary name a third type, which halts the cascade as a type clash
// (feature-type-mismatch, E0013) where another of the name reached the
// component first, and is refused before it (feature-merge-conflict, E0153)
// where the Aggregate's component and the Release's entry for it name the two.
// An Aggregate attachment now and then carries an inject block over a few
// shared keys.
//
// A block's leaves sit at paths drawn per case from three keys Key draws or the
// defaulted Feature declares (`A`, `B` and `C`) and one key holding a dot
// (`D`): `A`, `B`, `A.C`, `D` and `D` under `A`. So one block's scalar at `A`
// meets another's mapping holding `A.C`, and a leaf may be an empty mapping a
// later block fills. `D`'s first segment is none of the other keys and no key
// the defaulted Feature declares, so no attachment holds `D` beside a nested
// path that spells it: that shape is not drawn, because the build halts on it
// (attachment-leaf-spelled-two-ways, E0397).
//
// Annotations are written on the Aggregate's components and subsystems and on
// the Release's boundaries and entries, as Attachments writes them, opt-outs
// included; a Manifest binds an attachment's name, and sometimes a name no
// block declares, routing to the dot-free paths, so an expansion lands under
// a name other tiers also declare.
//
// Expected is empty: what the build makes of the cascade is held to the model
// of the cascade rather than to a second account written here.
func Cascades() *rapid.Generator[AttachmentCase] {
	return rapid.Custom(func(t *rapid.T) AttachmentCase {
		return (&cascadeDraw{t: t, typeOf: map[string]string{}}).draw()
	})
}

// cascadeLeaf is one leaf a block writes: a scalar, or an empty mapping.
type cascadeLeaf struct {
	path  []string
	empty bool
	value string
}

// cascadeDraw is the state of one Cascades draw.
type cascadeDraw struct {
	t *rapid.T
	// paths are the leaf paths of the case, by their segments.
	paths [][]string
	// names are the attachment names, and typeOf each name's Feature type.
	names  []string
	typeOf map[string]string
	// clashing is whether the case lets an attachment name the other type.
	clashing bool
	// injectKeys are the keys an inject block delivers to.
	injectKeys []string
	// notes writes the annotations and renders the Manifest.
	notes *attachmentDraw
	refs  []string
}

func (c *cascadeDraw) draw() AttachmentCase {
	t := c.t
	for _, e := range compositionCatalogEntries() {
		c.refs = append(c.refs, e.ref)
	}

	segment := Key().Filter(func(s string) bool { return s != "" && !strings.Contains(s, ".") })
	keys := rapid.SliceOfNDistinct(rapid.OneOf(rapid.SampledFrom(cascadeDefaultKeys), segment), 3, 3, rapid.ID[string]).Draw(t, "segment keys")
	head := segment.Filter(func(s string) bool { return !slices.Contains(keys, s) && !slices.Contains(cascadeDefaultKeys, s) }).Draw(t, "dotted key head")
	dotted := head + "." + Key().Draw(t, "dotted key tail")
	a, b, cc := keys[0], keys[1], keys[2]
	c.paths = [][]string{{a}, {b}, {a, cc}, {dotted}, {a, dotted}}

	c.names = rapid.SliceOfNDistinct(name(nameAlphabet), 1, 2, rapid.ID[string]).Draw(t, "attachment names")
	for _, n := range c.names {
		c.typeOf[n] = rapid.SampledFrom([]string{cascadeDefaulted, cascadeDefaulted, cascadePlain}).Draw(t, "feature type")
	}
	c.clashing = rapid.IntRange(0, 7).Draw(t, "type clash") == 0
	c.injectKeys = rapid.SliceOfNDistinct(Key().Filter(func(s string) bool { return s != "" }), 1, 2, rapid.ID[string]).Draw(t, "inject keys")
	c.drawBindings()

	aggregate, modules, ids := c.aggregate()
	release := c.release(ids)
	cd := &compositionDraw{t: t}
	comp := Composition{Aggregate: cd.render(mapping{node: aggregate}), Release: cd.render(mapping{node: release})}
	for _, m := range modules {
		comp.Modules = append(comp.Modules, Module{Type: m.Type, Document: m.Document})
	}
	return AttachmentCase{Composition: comp, Manifest: cd.render(c.notes.manifest())}
}

// drawBindings draws the Manifest's bindings: each attachment name now and then,
// and sometimes a name no block declares, each routing one or two of the
// dot-free paths in values, in infra or in both, no path in both.
func (c *cascadeDraw) drawBindings() {
	t := c.t
	c.notes = &attachmentDraw{t: t, typeOf: c.typeOf}
	var routes []string
	for _, p := range c.paths {
		if slices.ContainsFunc(p, func(s string) bool { return strings.Contains(s, ".") }) {
			continue
		}
		routes = append(routes, strings.Join(p, "."))
	}
	var keys []string
	for _, n := range c.names {
		if rapid.Bool().Draw(t, "attachment name bound") {
			keys = append(keys, n)
		}
	}
	if rapid.IntRange(0, 2).Draw(t, "a name no block declares bound") == 0 {
		other := name(nameAlphabet).Filter(func(s string) bool { return !slices.Contains(c.names, s) }).Draw(t, "bound name")
		c.typeOf[other] = rapid.SampledFrom([]string{cascadeDefaulted, cascadePlain}).Draw(t, "bound feature type")
		keys = append(keys, other)
	}
	for _, k := range keys {
		order := rapid.Permutation(routes).Draw(t, "binding paths")
		nValues := rapid.IntRange(0, 2).Draw(t, "values paths")
		nInfra := rapid.IntRange(0, min(2, len(order)-nValues)).Draw(t, "infra paths")
		if nValues+nInfra == 0 {
			nValues = 1
		}
		c.notes.bindings = append(c.notes.bindings, binding{
			key: k, feature: c.typeOf[k],
			values: order[:nValues], infra: order[nValues : nValues+nInfra],
		})
	}
	unbound := name(nameAlphabet).Filter(func(s string) bool { return !slices.Contains(keys, s) }).Draw(t, "unbound annotation key")
	c.notes.annotationKeys = append(keys, unbound)
}

// aggregate draws the Aggregate document and, now and then, the module it
// imports, and returns them with the identity of every component.
func (c *cascadeDraw) aggregate() (*yaml.Node, []Module, []string) {
	t := c.t
	names := rapid.SliceOfNDistinct(componentName(), 1, 3, rapid.ID[string]).Draw(t, "component names")
	spec := newMapping()
	if rapid.IntRange(0, 2).Draw(t, "components at the top of the spec") == 0 {
		components := newMapping()
		for _, n := range names {
			components.set(n, c.component(true))
		}
		spec.set("components", components.node)
	} else {
		spec.set("subsystems", c.subsystems(names, true).node)
	}
	ids := slices.Clone(names)

	var modules []Module
	if rapid.IntRange(0, 2).Draw(t, "imports a module") == 0 {
		importName := componentName().Draw(t, "import name")
		local := rapid.SliceOfNDistinct(componentName(), 1, 2, rapid.ID[string]).Draw(t, "module component names")
		ref := "./cascade-module.yaml"
		moduleSpec := newMapping().set("subsystems", c.subsystems(local, false).node)
		module := header("Aggregate", "cascade-module").set("spec", moduleSpec.node)
		modules = append(modules, Module{Type: ref, Document: (&compositionDraw{t: t}).render(module)})
		spec.set("aggregates", newMapping().set(importName, newMapping().set("type", text(ref)).node).node)
		for _, l := range local {
			ids = append(ids, qualify(importName, l))
		}
	}
	return header("Aggregate", "cascade").set("spec", spec.node).node, modules, ids
}

// componentName draws a component's or a module import's name that opens and
// closes on a letter or a digit, as the identity a component's resources are
// stamped with must (unusable-component-identity, E0262): a case is about its
// attachments, and a name the rules refuse would end it before the cascade.
func componentName() *rapid.Generator[string] {
	return name(nameAlphabet).Filter(func(s string) bool {
		r := []rune(s)
		return isASCIIAlphanumeric(r[0]) && isASCIIAlphanumeric(r[len(r)-1])
	})
}

// subsystems draws one or two subsystems, the first sometimes holding a nested
// one, each declaring attachments and, in the Aggregate, annotations, and
// places each named component in one of them.
func (c *cascadeDraw) subsystems(names []string, annotated bool) mapping {
	t := c.t
	type slot struct {
		name       string
		node       mapping
		components mapping
		nested     []*slot
	}
	top := rapid.SliceOfNDistinct(name(nameAlphabet), 1, 2, rapid.ID[string]).Draw(t, "subsystem names")
	var all []*slot
	var tree []*slot
	for _, n := range top {
		s := &slot{name: n, node: c.block(types.PillarValues, true, annotated, sideAggregate), components: newMapping()}
		tree = append(tree, s)
		all = append(all, s)
		if rapid.IntRange(0, 2).Draw(t, "nested subsystem") == 0 {
			inner := &slot{name: name(nameAlphabet).Draw(t, "nested subsystem name"), node: c.block(types.PillarValues, true, annotated, sideAggregate), components: newMapping()}
			s.nested = append(s.nested, inner)
			all = append(all, inner)
		}
	}
	for _, n := range names {
		s := all[rapid.IntRange(0, len(all)-1).Draw(t, "subsystem of component")]
		s.components.set(n, c.component(annotated))
	}
	var render func(slots []*slot) mapping
	render = func(slots []*slot) mapping {
		out := newMapping()
		for _, s := range slots {
			s.node.setIf("components", s.components)
			s.node.setIf("subsystems", render(s.nested))
			out.set(s.name, s.node.node)
		}
		return out
	}
	return render(tree)
}

// component draws one component of the Aggregate or a module.
func (c *cascadeDraw) component(annotated bool) *yaml.Node {
	m := c.block(types.PillarValues, true, annotated, sideAggregate)
	out := newMapping().set("type", text(rapid.SampledFrom(c.refs).Draw(c.t, "component type")))
	out.node.Content = append(out.node.Content, m.node.Content...)
	return out.node
}

// release draws the Release: its boundary tree, each boundary declaring
// attachments and annotations, and an entry for every component, each in one
// boundary.
func (c *cascadeDraw) release(ids []string) *yaml.Node {
	t := c.t
	type slot struct {
		name       string
		node       mapping
		components mapping
		nested     []*slot
	}
	top := rapid.SliceOfNDistinct(name(nameAlphabet), 1, 2, rapid.ID[string]).Draw(t, "boundary names")
	var all, tree []*slot
	for _, n := range top {
		s := &slot{name: n, node: c.block(types.PillarInfra, true, true, sideRelease), components: newMapping()}
		tree = append(tree, s)
		all = append(all, s)
		if rapid.IntRange(0, 2).Draw(t, "nested boundary") == 0 {
			inner := &slot{name: name(nameAlphabet).Draw(t, "nested boundary name"), node: c.block(types.PillarInfra, true, true, sideRelease), components: newMapping()}
			s.nested = append(s.nested, inner)
			all = append(all, inner)
		}
	}
	for _, id := range ids {
		s := all[rapid.IntRange(0, len(all)-1).Draw(t, "boundary of component")]
		s.components.set(id, c.block(types.PillarInfra, false, true, sideRelease).node)
	}
	var render func(slots []*slot) mapping
	render = func(slots []*slot) mapping {
		out := newMapping()
		for _, s := range slots {
			s.node.setIf("components", s.components)
			s.node.setIf("boundaries", render(s.nested))
			out.set(s.name, s.node.node)
		}
		return out
	}
	return header("Release", "cascade").set("spec", newMapping().set("boundaries", render(tree).node).node).node
}

// block draws what one block writes: an attachment of each name or not, with
// leaves of pillar, and, where annotated, annotations on the block. typed is
// whether every attachment writes its type; a Release entry sometimes leaves
// it unwritten.
func (c *cascadeDraw) block(pillar string, typed, annotated bool, side string) mapping {
	t := c.t
	out := newMapping()
	features := newMapping()
	for _, n := range c.names {
		if !rapid.Bool().Draw(t, "block declares the name") {
			continue
		}
		attachment := newMapping()
		switch {
		case c.clashing && typed && rapid.IntRange(0, 3).Draw(t, "names the other type") == 0:
			attachment.set("type", text(cascadeOther))
		case typed || rapid.IntRange(0, 3).Draw(t, "writes the type") != 0:
			attachment.set("type", text(c.typeOf[n]))
		}
		switch rapid.IntRange(0, 4).Draw(t, "attachment "+pillar) {
		case 0:
		case 1:
			attachment.set(pillar, &yaml.Node{Kind: yaml.MappingNode, Style: yaml.FlowStyle})
		default:
			attachment.set(pillar, c.tree(c.leaves()))
		}
		if pillar == types.PillarValues && rapid.IntRange(0, 3).Draw(t, "inject") == 0 {
			attachment.set("inject", c.inject())
		}
		features.set(n, attachment.node)
	}
	out.setIf("features", features)
	if annotated {
		c.notes.annotations(out.node, side)
	}
	return out
}

// leaves draws one to three of the case's paths, none holding another, each a
// scalar Key draws or, now and then, an empty mapping.
func (c *cascadeDraw) leaves() []cascadeLeaf {
	t := c.t
	order := rapid.Permutation(c.paths).Draw(t, "leaf paths")
	want := rapid.IntRange(1, 3).Draw(t, "leaf count")
	var out []cascadeLeaf
	for _, p := range order {
		if len(out) == want {
			break
		}
		if slices.ContainsFunc(out, func(l cascadeLeaf) bool { return isPrefix(l.path, p) || isPrefix(p, l.path) }) {
			continue
		}
		l := cascadeLeaf{path: p}
		if rapid.IntRange(0, 3).Draw(t, "empty mapping") == 0 {
			l.empty = true
		} else {
			l.value = Key().Draw(t, "leaf value")
		}
		out = append(out, l)
	}
	return out
}

// isPrefix is whether p's segments begin q's.
func isPrefix(p, q []string) bool {
	return len(p) <= len(q) && slices.Equal(p, q[:len(p)])
}

// tree writes leaves as a mapping, each path as nested mappings, the first
// leaf under a key placing it.
func (c *cascadeDraw) tree(leaves []cascadeLeaf) *yaml.Node {
	root := newMapping()
	for _, l := range leaves {
		m := root
		for _, segment := range l.path[:len(l.path)-1] {
			inner := get(m.node, segment)
			if inner == nil {
				next := newMapping()
				m.set(segment, next.node)
				inner = next.node
			}
			m = mapping{node: inner}
		}
		last := l.path[len(l.path)-1]
		if l.empty {
			m.set(last, &yaml.Node{Kind: yaml.MappingNode, Style: yaml.FlowStyle})
		} else {
			m.set(last, text(l.value))
		}
	}
	return root.node
}

// inject draws an attachment's inject block: one or two entries under `env`,
// over the case's inject keys, each delivering a key the attachment publishes,
// named by `from:` as an attachment's entry must be (attachment-inject-value,
// E0372).
func (c *cascadeDraw) inject() *yaml.Node {
	t := c.t
	keys := rapid.SliceOfNDistinct(rapid.SampledFrom(c.injectKeys), 1, len(c.injectKeys), rapid.ID[string]).Draw(t, "inject entries")
	list := &yaml.Node{Kind: yaml.SequenceNode}
	for _, k := range keys {
		list.Content = append(list.Content, newMapping().set("in", text(k)).set("from", text(Key().Filter(func(s string) bool { return s != "" }).Draw(t, "published key"))).node)
	}
	return newMapping().set("env", list).node
}
