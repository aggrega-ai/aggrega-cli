// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package propgen

import (
	"slices"
	"strconv"

	"go.yaml.in/yaml/v3"
	"pgregory.net/rapid"
)

// NestedCompositions draws a Composition whose modules import modules of their
// own.
//
// The composition serves two or three modules, each by a reference of its own.
// The Aggregate imports the first and sometimes another, and a module most often
// imports the one after it and sometimes one further on, so the components sit
// up to three levels of modules below the Aggregate, and one module may be
// imported by two documents. An import's `active` is absent, true or false, so
// a module is now and then toggled off, together with every module below it.
// Now and then a module imports itself or a module before it, which on a branch
// already holding that module is a circular import.
//
// Each document declares one to three components, some `active: false`, at the
// top of its spec or in a tree of subsystems that declare attachments, with the
// dependency blocks Compositions draws; a module's component in a subsystem
// declaring attachments is frequent. Now and then two subsystems of one document
// declare one component name.
//
// A module exports up to two aliases, each naming one of its components, a
// component of a module it imports, an alias a module it imports exports (a
// re-export), an alias of its own list, itself included, or any string Key
// draws, which names nothing and stays as written. The composition follows an
// alias naming another alias, of the module's own list or of a module it
// imports, through the chain to where it lands, and a document connecting to
// the alias reaches what a module re-exporting it reaches; an alias naming
// itself ends at that name, a component a false toggle removed included. Now
// and then a module's two aliases name each other, a chain that comes back on
// itself and halts the walk as the module is merged, whether a document
// connects to one of them, a module re-exports one, or nothing names either.
// The documents' targets name components, the components of imported modules
// and the aliases those modules export, as the document writing them spells
// them.
//
// Most Compositions carry a Release placing every component the walk reaches,
// with the boundaries, attachments and entries Compositions draws.
//
// Expected is empty: the documents cover the composition's halts as well as its
// successes, and what the build makes of them is held to the model of
// flattening rather than to a second account written here.
func NestedCompositions() *rapid.Generator[Composition] {
	return rapid.Custom(func(t *rapid.T) Composition {
		d := &compositionDraw{t: t, featureTypeOf: map[string]string{}, refOf: map[string]string{}, declared: map[string][]string{}}
		return (&nestedDraw{compositionDraw: d}).composition()
	})
}

// nestedImport is one module import a document writes: its name, the module it
// names by index, and its toggle, nil where it writes none.
type nestedImport struct {
	name   string
	module int
	active *bool
}

// nestedDocument is one document of a nested composition: the Aggregate's or a
// module's.
type nestedDocument struct {
	// name is the document's metadata name, and ref the reference an import
	// names a module by, empty for the Aggregate.
	name, ref string
	doc       document
	imports   []nestedImport
}

// nestedDraw is the state of one NestedCompositions draw.
type nestedDraw struct {
	*compositionDraw
	modules []nestedDocument
}

func (n *nestedDraw) composition() Composition {
	t := n.t
	var refs, allSockets []string
	for _, e := range compositionCatalogEntries() {
		refs = append(refs, e.ref)
		declared := e.component.Spec.UsesSchema.Keys()
		n.declared[e.ref] = declared
		for _, s := range declared {
			if !slices.Contains(allSockets, s) {
				allSockets = append(allSockets, s)
			}
		}
	}

	count := rapid.IntRange(2, 3).Draw(t, "module count")
	n.modules = make([]nestedDocument, count)
	// Deepest first, so a module's exports and targets may name what the
	// modules it imports export.
	for i := count - 1; i >= 0; i-- {
		n.modules[i] = n.document(i, refs, allSockets)
	}
	root := n.document(-1, refs, allSockets)

	nodes, pruned := n.flatten(root)
	var placedNodes, placedPruned []node
	seen := map[string]bool{}
	for _, list := range []struct {
		from []node
		into *[]node
	}{{nodes, &placedNodes}, {pruned, &placedPruned}} {
		for _, nd := range list.from {
			// Two declarations of one identity are one entry of the Release.
			if seen[nd.id] {
				continue
			}
			seen[nd.id] = true
			*list.into = append(*list.into, nd)
		}
	}
	var graphPool []string
	for _, nd := range append(slices.Clone(placedNodes), placedPruned...) {
		graphPool = append(graphPool, nd.id)
	}

	c := Composition{Aggregate: n.render(root)}
	for _, m := range n.modules {
		c.Modules = append(c.Modules, Module{Type: m.ref, Document: n.render(m)})
	}
	if rapid.IntRange(0, 3).Draw(t, "release") != 0 && len(placedNodes) > 0 {
		release := n.boundaries(placedNodes, placedPruned, graphPool, allSockets)
		n.releaseEntries(release, blockEdges(placedNodes, placementsOf(release)), graphPool)
		c.Release = n.compositionDraw.render(releaseDocument(release))
	}
	return c
}

// document draws the module at index, or the Aggregate for index -1: its
// imports, its components and their blocks, and a module's exports.
func (n *nestedDraw) document(index int, refs, allSockets []string) nestedDocument {
	t := n.t
	nd := nestedDocument{name: "composition"}
	if index >= 0 {
		nd.name = "module-" + strconv.Itoa(index)
		nd.ref = "./" + nd.name + ".yaml"
	}

	// The modules imported: the Aggregate imports the first, a module most often
	// the next; either sometimes imports one further on, and a module now and
	// then one at or before its own index.
	var targets []int
	switch {
	case index < 0:
		targets = append(targets, 0)
	case index+1 < len(n.modules) && rapid.IntRange(0, 2).Draw(t, "imports the next module") != 0:
		targets = append(targets, index+1)
	}
	if further := index + 2; further < len(n.modules) && rapid.IntRange(0, 2).Draw(t, "imports a module further on") == 0 {
		targets = append(targets, further)
	}
	if index >= 0 && rapid.IntRange(0, 7).Draw(t, "circular import") == 0 {
		targets = append(targets, rapid.IntRange(0, index).Draw(t, "module imported again"))
	}
	importNames := rapid.SliceOfNDistinct(name(nameAlphabet), len(targets), len(targets), rapid.ID[string]).Draw(t, "import names")
	for i, module := range targets {
		imp := nestedImport{name: importNames[i], module: module}
		switch rapid.IntRange(0, 5).Draw(t, "import active") {
		case 0:
			off := false
			imp.active = &off
		case 1:
			on := true
			imp.active = &on
		}
		nd.imports = append(nd.imports, imp)
	}

	names := rapid.SliceOfNDistinct(name(nameAlphabet), 1, 3, rapid.ID[string]).Draw(t, "component names")
	// The names this document's blocks and exports may reach: its own
	// components, and the components and aliases of each module it imports
	// whose document is drawn, as this document spells them.
	pool := slices.Clone(names)
	var reexports []string
	for _, imp := range nd.imports {
		if imp.module <= index {
			continue
		}
		m := n.modules[imp.module]
		for _, local := range componentNames(m.doc) {
			pool = append(pool, qualify(imp.name, local))
		}
		for _, e := range m.doc.exports {
			pool = append(pool, qualify(imp.name, e[0]))
			reexports = append(reexports, qualify(imp.name, e[0]))
		}
	}
	nd.doc = n.compositionDraw.document(names, nd.name, pool, allSockets, refs)
	n.declareTwice(&nd.doc)
	if index >= 0 {
		nd.doc.exports = n.exports(names, pool, reexports)
	}
	return nd
}

// declareTwice now and then copies one component of a document into a second
// subsystem of it, so two subsystems declare one name.
func (n *nestedDraw) declareTwice(doc *document) {
	slots := subsystemSlots(doc.subsystems)
	if len(slots) < 2 || rapid.IntRange(0, 5).Draw(n.t, "two subsystems declare one name") != 0 {
		return
	}
	var held []int
	for i, s := range slots {
		if len(s.components) > 0 {
			held = append(held, i)
		}
	}
	if len(held) == 0 {
		return
	}
	from := held[rapid.IntRange(0, len(held)-1).Draw(n.t, "subsystem declaring first")]
	to := rapid.IntRange(0, len(slots)-2).Draw(n.t, "subsystem declaring again")
	if to >= from {
		to++
	}
	c := slots[from].components[rapid.IntRange(0, len(slots[from].components)-1).Draw(n.t, "component declared twice")]
	slots[to].components = append(slots[to].components, c)
}

// subsystemSlots lists every subsystem of a tree, each before the subsystems
// nested in it.
func subsystemSlots(tree []subsystem) []*subsystem {
	var out []*subsystem
	for i := range tree {
		out = append(out, &tree[i])
		out = append(out, subsystemSlots(tree[i].subsystems)...)
	}
	return out
}

// componentNames lists the names of the components a document declares, each
// once, in author order.
func componentNames(doc document) []string {
	var out []string
	add := func(cs []component) {
		for _, c := range cs {
			if !slices.Contains(out, c.name) {
				out = append(out, c.name)
			}
		}
	}
	add(doc.components)
	for _, s := range subsystemSlots(doc.subsystems) {
		add(s.components)
	}
	return out
}

// exports draws a module's export list: up to two aliases, each naming a local
// component, a name from pool, an alias re-exported from a module it imports,
// an alias of the list, itself included, or any string Key draws. Now and then
// the two aliases name each other.
func (n *nestedDraw) exports(local, pool, reexports []string) [][2]string {
	t := n.t
	aliases := rapid.SliceOfNDistinct(rapid.OneOf(name(nameAlphabet), name(nameAlphabet), name(nameAlphabet), Key()), 0, 2, rapid.ID[string]).Draw(t, "export aliases")
	out := make([][2]string, len(aliases))
	if len(aliases) == 2 && rapid.IntRange(0, 3).Draw(t, "aliases name each other") == 0 {
		out[0] = [2]string{aliases[0], aliases[1]}
		out[1] = [2]string{aliases[1], aliases[0]}
		return out
	}
	for i, alias := range aliases {
		var target string
		switch rapid.IntRange(0, 5).Draw(t, "export target") {
		case 0, 1:
			target = rapid.SampledFrom(local).Draw(t, "exported component")
		case 2:
			target = rapid.SampledFrom(pool).Draw(t, "exported name")
		case 3:
			if len(reexports) > 0 {
				target = rapid.SampledFrom(reexports).Draw(t, "re-exported alias")
			} else {
				target = rapid.SampledFrom(local).Draw(t, "exported component")
			}
		case 4:
			target = rapid.SampledFrom(aliases).Draw(t, "alias of the list")
		default:
			target = Key().Draw(t, "export naming nothing")
		}
		out[i] = [2]string{alias, target}
	}
	return out
}

// flatten lists the components the walk from the Aggregate reaches, active and
// inactive apart, each document's own before the modules it imports, a module
// toggled off contributing nothing, and a module already on the branch ending
// the walk of that branch.
func (n *nestedDraw) flatten(root nestedDocument) (nodes, pruned []node) {
	var visit func(nd nestedDocument, prefix string, branch []int)
	visit = func(nd nestedDocument, prefix string, branch []int) {
		emit := func(c component, scope []attachment) {
			id := qualify(prefix, c.name)
			n.refOf[id] = c.ref
			entry := node{id: id, prefix: prefix, component: c, scope: scope}
			if c.active {
				nodes = append(nodes, entry)
			} else {
				pruned = append(pruned, entry)
			}
		}
		for _, c := range nd.doc.components {
			emit(c, nil)
		}
		var walk func(s subsystem, inherited []attachment)
		walk = func(s subsystem, inherited []attachment) {
			scope := append(slices.Clone(inherited), s.attachments...)
			for _, c := range s.components {
				emit(c, scope)
			}
			for _, child := range s.subsystems {
				walk(child, scope)
			}
		}
		for _, s := range nd.doc.subsystems {
			walk(s, nil)
		}
		for _, imp := range nd.imports {
			if imp.active != nil && !*imp.active {
				continue
			}
			if slices.Contains(branch, imp.module) {
				return
			}
			visit(n.modules[imp.module], qualify(prefix, imp.name), append(slices.Clone(branch), imp.module))
		}
	}
	visit(root, "", nil)
	return nodes, pruned
}

// render writes a document of the composition: its spec as Compositions writes
// one, and its imports, each with its toggle where it writes one.
func (n *nestedDraw) render(nd nestedDocument) string {
	doc := aggregateDocument(nd.name, nd.doc, nil)
	imports := newMapping()
	for _, imp := range nd.imports {
		entry := newMapping().set("type", text(n.modules[imp.module].ref))
		if imp.active != nil {
			entry.set("active", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(*imp.active)})
		}
		imports.set(imp.name, entry.node)
	}
	mapping{node: get(doc.node, "spec")}.setIf("aggregates", imports)
	return n.compositionDraw.render(doc)
}
