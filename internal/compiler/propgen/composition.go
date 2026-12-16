// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package propgen

import (
	"slices"

	"go.yaml.in/yaml/v3"
	"pgregory.net/rapid"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// ExpectedEdge is one connection of a graph, by the coordinates the properties
// over a composition compare.
type ExpectedEdge struct {
	// Source is the identity of the component the connection is drawn from.
	Source string
	// Target is the target as the graph spells it: qualified with the module's
	// name where a module's own block writes it, and, where it names an export
	// alias rather than a kept component, the name the walk of the module's
	// export list ends at, a component a false `active` removed included. A
	// target naming nothing the composition holds stays as spelled.
	Target string
	// Socket is the socket the connection is written under.
	Socket string
	// Alias is the name the connection is written under, which for an entry of
	// a target list is the target as written.
	Alias string
	// OriginFeatureInstance is the name of the attachment whose block draws the
	// connection, and empty for a component's own block and a Release entry.
	OriginFeatureInstance string
	// OriginRelease is whether a Release entry creates the connection.
	OriginRelease bool
}

// ExpectedGraph is the graph a build makes of a Composition's documents.
type ExpectedGraph struct {
	// Nodes is the identity of every component the documents declare whose
	// `active` keeps it, in author order: the Aggregate's own components, then
	// each imported module's in import order, qualified with the module's name.
	Nodes []string
	// Pruned is the identity of every component declared `active: false`, in
	// the same order.
	Pruned []string
	// Edges is every connection, in the order the build draws them.
	Edges []ExpectedEdge
	// Conflicting holds each Release entry that names a target which is neither
	// the one the connection it configures was written with nor the target that
	// connection reaches: the entry's component, socket and alias, the target it
	// names, and OriginRelease set.
	Conflicting []ExpectedEdge
	// ExportsLoop is whether an imported module's export list holds an alias
	// whose walk through the list comes back to an alias it already left, which
	// halts the build as the module is merged (reexport-cycle), whether or not a
	// document connects to the alias. Such a build draws no connection, so
	// Edges and Conflicting are then empty.
	ExportsLoop bool
}

// Composition is one drawn Aggregate, the modules it imports and the Release
// that deploys it, as the documents an author writes them, with the graph the
// build makes of them.
type Composition struct {
	// Aggregate is the Aggregate document, in YAML.
	Aggregate string
	// Release is the Release document, in YAML, and empty for a build with no
	// Release.
	Release string
	// Modules are the modules the Aggregate imports, in import order.
	Modules []Module
	// Expected is the graph the build makes of the documents.
	Expected ExpectedGraph
}

// Module is one module an Aggregate imports.
type Module struct {
	// Type is the reference the Aggregate's import names the module by.
	Type string
	// Document is the module's Aggregate document, in YAML.
	Document string
}

// featureTypes are the Feature types a drawn attachment names. No catalog
// declares them, so the build reads no socket declaration for an attachment.
var featureTypes = []string{"core/logging", "core/metrics", "core/sidecar"}

// nameAlphabet is the part of keyAlphabet the schemas admit in the name of a
// component, a subsystem, a module, a boundary, a socket, an alias and an
// attachment an Aggregate declares.
var nameAlphabet = keyRunes(func(r rune) bool { return r == '-' || r == '_' || isASCIIAlphanumeric(r) })

// releaseAttachmentAlphabet is the part of keyAlphabet the Release schema
// admits in the name of an attachment a boundary or a boundary's component
// declares: a name's runes plus the dot and the path separator.
var releaseAttachmentAlphabet = keyRunes(func(r rune) bool {
	return r == '-' || r == '_' || r == '.' || r == '/' || isASCIIAlphanumeric(r)
})

func keyRunes(admit func(rune) bool) []rune {
	var out []rune
	for _, r := range keyAlphabet {
		if admit(r) {
			out = append(out, r)
		}
	}
	return out
}

// isName is whether s is spelled from nameAlphabet alone and is not empty.
func isName(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !slices.Contains(nameAlphabet, r) {
			return false
		}
	}
	return true
}

func isASCIIAlphanumeric(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}

// name draws a short name from alphabet, short so that two draws often
// coincide: an alias then equals a target, and a Release entry an existing
// connection.
func name(alphabet []rune) *rapid.Generator[string] {
	return rapid.StringOfN(rapid.SampledFrom(alphabet), 1, 3, -1)
}

// Compositions draws a Composition.
//
// The Aggregate declares one to six components, some `active: false`, either at
// the top of its spec or in a tree of subsystems, and imports up to two modules
// of one to three components each, some exported under an alias. A component's
// type comes from the catalog [CompositionCatalog] serves.
//
// A dependency block is a component's own, an attachment's on a component, or
// an attachment's on a subsystem, on a boundary or on a boundary's component.
// It names sockets the component's type declares and sockets no type declares,
// each in the target-list form or the alias-keyed form. An entry of the second
// may write an empty target, which the build reads as its alias, and may carry
// an inject mapping whose `from:` and `in:` are never empty, since the build
// refuses an empty one on a connection (invalid-inject-key,
// inject-entry-names-no-key). An attachment's name fixes its Feature type, so
// two attachments of one name merge.
//
// Most Compositions carry a Release. It places every active component in one
// of up to two boundaries, nested at most once, and some inactive ones. Its
// entries for a component name only sockets the component's type declares, and
// an entry either configures a connection the Aggregate or an attachment draws,
// naming no target, the target that connection was written with, or another
// one, or creates a connection where it names a target, or names none and
// draws nothing. Only an entry that configures or creates carries `infra`.
//
// A target is a component's identity, active or not, an export alias, or any
// string Key draws. Targets in the Aggregate's blocks and a module's own are
// written as that document names its components, and those in the Release as
// the graph does. So the documents cover more than a build delivers: the rules
// over the finished graph refuse a connection to a removed or an absent
// component (uses-target-not-active, dangling-uses-target) and a Release entry
// naming another target (release-edge-retarget); the topology build and the
// graph assembly draw them. Rarely, a module's export list holds two
// aliases naming each other with no kept component between them, which the
// topology build refuses as it merges the module (reexport-cycle), and
// Expected records that halt.
//
// Expected is computed from the drawn documents alone. It is an independent
// statement of how the build draws a graph and calls no part of the build, so
// where it restates a rule the build also states (a qualified identity, a
// target defaulting to its alias, the walk of a module's export list), it does
// so deliberately, as a second account that a defect in the first cannot move.
func Compositions() *rapid.Generator[Composition] {
	return rapid.Custom(func(t *rapid.T) Composition {
		d := &compositionDraw{t: t, featureTypeOf: map[string]string{}, refOf: map[string]string{}, declared: map[string][]string{}}
		return d.composition()
	})
}

// socket is one socket of a dependency block, in one of its two forms.
type socket struct {
	name    string
	verbose bool
	// targets is the target-list form, as written.
	targets []string
	// entries is the alias-keyed form, in author order.
	entries []verboseEntry
}

type verboseEntry struct {
	alias, target string
	inject        []delivery
}

// delivery is one mechanism of an inject mapping and its entries.
type delivery struct {
	mechanism string
	entries   [][2]string // {in, from}
}

type attachment struct {
	name, featureType string
	uses              []socket
}

type component struct {
	name, ref   string
	active      bool
	uses        []socket
	attachments []attachment
}

type subsystem struct {
	name        string
	attachments []attachment
	components  []component
	subsystems  []subsystem
}

// document is the authored half of an Aggregate's or a module's spec.
type document struct {
	// flat is whether the components are written at the top of the spec rather
	// than in subsystems.
	flat       bool
	components []component
	subsystems []subsystem
	// exports is a module's export table, alias to local component name, in
	// author order.
	exports [][2]string
}

type moduleImport struct {
	name, ref string
	document  document
}

type releaseEntry struct {
	alias, target string
	infra         *string
}

type releaseSocket struct {
	name    string
	entries []releaseEntry
}

type boundaryComponent struct {
	id          string
	attachments []attachment
	uses        []releaseSocket
}

type boundary struct {
	name        string
	attachments []attachment
	components  []boundaryComponent
	boundaries  []boundary
}

// compositionDraw is the state of one Composition draw.
type compositionDraw struct {
	t *rapid.T
	// featureTypeOf fixes the Feature type of each attachment name drawn so far.
	featureTypeOf map[string]string
	// refOf is the catalog type of every component identity drawn, active or not.
	refOf map[string]string
	// declared is the sockets each catalog type declares, in author order.
	declared map[string][]string
}

func (d *compositionDraw) composition() Composition {
	t := d.t
	var refs, allSockets []string
	for _, e := range compositionCatalogEntries() {
		refs = append(refs, e.ref)
		declared := e.component.Spec.UsesSchema.Keys()
		d.declared[e.ref] = declared
		for _, s := range declared {
			if !slices.Contains(allSockets, s) {
				allSockets = append(allSockets, s)
			}
		}
	}

	rootNames := rapid.SliceOfNDistinct(name(nameAlphabet), 1, 6, rapid.ID[string]).Draw(t, "component names")
	moduleNames := rapid.SliceOfNDistinct(name(nameAlphabet), 0, 2, rapid.ID[string]).Draw(t, "module names")
	type drawnModule struct {
		local   []string
		exports [][2]string
	}
	modules := make([]drawnModule, len(moduleNames))
	for i := range moduleNames {
		local := rapid.SliceOfNDistinct(name(nameAlphabet), 1, 3, rapid.ID[string]).Draw(t, "module component names")
		aliases := rapid.SliceOfNDistinct(Key(), 0, 2, rapid.ID[string]).Draw(t, "export aliases")
		exports := make([][2]string, len(aliases))
		for j, alias := range aliases {
			exports[j] = [2]string{alias, d.pick(local, "exported component")}
		}
		modules[i] = drawnModule{local: local, exports: exports}
	}

	// The names each document's blocks may target: the Aggregate's and the
	// Release's name graph identities and export aliases, a module's its own
	// components and aliases.
	graphPool := slices.Clone(rootNames)
	for i, m := range modules {
		for _, local := range m.local {
			graphPool = append(graphPool, qualify(moduleNames[i], local))
		}
		for _, e := range m.exports {
			graphPool = append(graphPool, qualify(moduleNames[i], e[0]))
		}
	}

	root := d.document(rootNames, "", graphPool, allSockets, refs)
	imports := make([]moduleImport, len(moduleNames))
	for i, m := range modules {
		localPool := slices.Clone(m.local)
		for _, e := range m.exports {
			localPool = append(localPool, e[0])
		}
		doc := d.document(m.local, moduleNames[i], localPool, allSockets, refs)
		doc.exports = m.exports
		imports[i] = moduleImport{name: moduleNames[i], ref: "./" + moduleNames[i] + ".yaml", document: doc}
	}

	nodes, pruned := flattenComposition(root, imports)

	var release []boundary
	hasRelease := rapid.IntRange(0, 3).Draw(t, "release") != 0
	if hasRelease {
		release = d.boundaries(nodes, pruned, graphPool, allSockets)
		placements := placementsOf(release)
		drawn := blockEdges(nodes, placements)
		d.releaseEntries(release, drawn, graphPool)
	}

	expected := expectedGraph(nodes, pruned, imports, placementsOf(release))

	c := Composition{
		Aggregate: d.render(aggregateDocument("composition", root, imports)),
		Expected:  expected,
	}
	for _, m := range imports {
		c.Modules = append(c.Modules, Module{Type: m.ref, Document: d.render(aggregateDocument(m.name, m.document, nil))})
	}
	if hasRelease {
		c.Release = d.render(releaseDocument(release))
	}
	return c
}

// pick draws one of choices or, sometimes, any string Key draws.
func (d *compositionDraw) pick(choices []string, label string) string {
	if len(choices) == 0 || rapid.IntRange(0, 4).Draw(d.t, label+" is any string") == 0 {
		return Key().Draw(d.t, label)
	}
	return rapid.SampledFrom(choices).Draw(d.t, label)
}

// document draws the components named, their blocks and attachments, and, unless
// they are written at the top of the spec, the subsystem tree holding them.
func (d *compositionDraw) document(names []string, prefix string, pool, allSockets, refs []string) document {
	t := d.t
	components := make([]component, len(names))
	for i, n := range names {
		ref := rapid.SampledFrom(refs).Draw(t, "component type")
		d.refOf[qualify(prefix, n)] = ref
		declared := d.declared[ref]
		components[i] = component{
			name:        n,
			ref:         ref,
			active:      rapid.IntRange(0, 3).Draw(t, "active") != 0,
			uses:        d.uses(declared, pool),
			attachments: d.attachments(nameAlphabet, 2, declared, pool),
		}
	}
	if rapid.Bool().Draw(t, "components at the top of the spec") {
		return document{flat: true, components: components}
	}
	top := rapid.SliceOfNDistinct(name(nameAlphabet), 1, 2, rapid.ID[string]).Draw(t, "subsystem names")
	subsystems := make([]subsystem, len(top))
	for i, n := range top {
		subsystems[i] = subsystem{name: n, attachments: d.attachments(nameAlphabet, 2, allSockets, pool)}
		if rapid.IntRange(0, 2).Draw(t, "nested subsystem") == 0 {
			subsystems[i].subsystems = []subsystem{{
				name:        name(nameAlphabet).Draw(t, "nested subsystem name"),
				attachments: d.attachments(nameAlphabet, 2, allSockets, pool),
			}}
		}
	}
	var slots []*subsystem
	for i := range subsystems {
		slots = append(slots, &subsystems[i])
		for j := range subsystems[i].subsystems {
			slots = append(slots, &subsystems[i].subsystems[j])
		}
	}
	for _, c := range components {
		s := slots[rapid.IntRange(0, len(slots)-1).Draw(t, "subsystem of component")]
		s.components = append(s.components, c)
	}
	return document{subsystems: subsystems}
}

// uses draws a dependency block naming sockets from declared and sockets no
// type declares.
func (d *compositionDraw) uses(declared, pool []string) []socket {
	t := d.t
	socketName := name(nameAlphabet)
	if len(declared) > 0 {
		socketName = rapid.OneOf(rapid.SampledFrom(declared), name(nameAlphabet))
	}
	names := rapid.SliceOfNDistinct(socketName, 0, 3, rapid.ID[string]).Draw(t, "sockets")
	out := make([]socket, len(names))
	for i, n := range names {
		s := socket{name: n, verbose: rapid.Bool().Draw(t, "alias-keyed form")}
		if !s.verbose {
			count := rapid.IntRange(0, 3).Draw(t, "targets")
			for range count {
				s.targets = append(s.targets, d.pick(pool, "target"))
			}
		} else {
			aliases := rapid.SliceOfNDistinct(name(nameAlphabet), 0, 3, rapid.ID[string]).Draw(t, "aliases")
			for _, alias := range aliases {
				e := verboseEntry{alias: alias}
				if rapid.IntRange(0, 3).Draw(t, "names a target") != 0 {
					e.target = d.pick(pool, "target")
				}
				if rapid.IntRange(0, 2).Draw(t, "inject") == 0 {
					e.inject = d.inject()
				}
				s.entries = append(s.entries, e)
			}
		}
		out[i] = s
	}
	return out
}

// inject draws an inject mapping of one or two mechanisms, each delivering one
// or two keys, with no empty `in:` or `from:`.
func (d *compositionDraw) inject() []delivery {
	t := d.t
	nonEmpty := Key().Filter(func(s string) bool { return s != "" })
	custom := nonEmpty.Filter(func(s string) bool { return isCustomMechanism(s) && s != "all" })
	mechanisms := rapid.SliceOfNDistinct(rapid.OneOf(rapid.SampledFrom(coreMechanisms), custom), 1, 2, rapid.ID[string]).Draw(t, "mechanisms")
	out := make([]delivery, len(mechanisms))
	for i, m := range mechanisms {
		ins := rapid.SliceOfNDistinct(nonEmpty, 1, 2, rapid.ID[string]).Draw(t, "local keys")
		dl := delivery{mechanism: m}
		for _, in := range ins {
			dl.entries = append(dl.entries, [2]string{in, nonEmpty.Draw(t, "provides key")})
		}
		out[i] = dl
	}
	return out
}

// attachments draws up to max attachments named from alphabet, each with a
// dependency block.
func (d *compositionDraw) attachments(alphabet []rune, max int, declared, pool []string) []attachment {
	t := d.t
	names := rapid.SliceOfNDistinct(name(alphabet), 0, max, rapid.ID[string]).Draw(t, "attachment names")
	out := make([]attachment, len(names))
	for i, n := range names {
		featureType, fixed := d.featureTypeOf[n]
		if !fixed {
			featureType = rapid.SampledFrom(featureTypes).Draw(t, "feature type")
			d.featureTypeOf[n] = featureType
		}
		out[i] = attachment{name: n, featureType: featureType, uses: d.uses(declared, pool)}
	}
	return out
}

// boundaries draws the Release's boundary tree and places every active
// component, and some inactive ones, in one boundary of it.
func (d *compositionDraw) boundaries(nodes, pruned []node, pool, allSockets []string) []boundary {
	t := d.t
	top := rapid.SliceOfNDistinct(name(nameAlphabet), 1, 2, rapid.ID[string]).Draw(t, "boundary names")
	tree := make([]boundary, len(top))
	for i, n := range top {
		tree[i] = boundary{name: n, attachments: d.attachments(releaseAttachmentAlphabet, 2, allSockets, pool)}
		if rapid.IntRange(0, 2).Draw(t, "nested boundary") == 0 {
			tree[i].boundaries = []boundary{{
				name:        name(nameAlphabet).Draw(t, "nested boundary name"),
				attachments: d.attachments(releaseAttachmentAlphabet, 2, allSockets, pool),
			}}
		}
	}
	var slots []*boundary
	for i := range tree {
		slots = append(slots, &tree[i])
		for j := range tree[i].boundaries {
			slots = append(slots, &tree[i].boundaries[j])
		}
	}
	place := func(id string) {
		b := slots[rapid.IntRange(0, len(slots)-1).Draw(t, "boundary of component")]
		b.components = append(b.components, boundaryComponent{
			id:          id,
			attachments: d.attachments(releaseAttachmentAlphabet, 1, d.declared[d.refOf[id]], pool),
		})
	}
	for _, n := range nodes {
		place(n.id)
	}
	for _, n := range pruned {
		if rapid.Bool().Draw(t, "inactive component placed") {
			place(n.id)
		}
	}
	return tree
}

// releaseEntries draws the Release's own entries for each placed component.
// drawn is every edge the blocks draw before the Release's entries run, which
// an entry configures where it shares a connection's component, socket and
// alias.
func (d *compositionDraw) releaseEntries(tree []boundary, drawn []edge, pool []string) {
	t := d.t
	walkBoundaries(tree, nil, func(_ []*boundary, b *boundary) {
		for i := range b.components {
			bc := &b.components[i]
			declared := d.declared[d.refOf[bc.id]]
			if len(declared) == 0 {
				continue
			}
			sockets := rapid.SliceOfNDistinct(rapid.SampledFrom(declared), 0, 2, rapid.ID[string]).Draw(t, "release sockets")
			for _, s := range sockets {
				// The aliases of the connections drawn on the socket that the
				// Release schema admits as an entry's key.
				var existing []string
				for _, e := range drawn {
					if e.Source == bc.id && e.Socket == s && isName(e.Alias) && !slices.Contains(existing, e.Alias) {
						existing = append(existing, e.Alias)
					}
				}
				// An existing alias is drawn two times in three, so that entries
				// configuring a connection are frequent.
				aliasName := name(nameAlphabet)
				if len(existing) > 0 {
					aliasName = rapid.OneOf(rapid.SampledFrom(existing), rapid.SampledFrom(existing), name(nameAlphabet))
				}
				aliases := rapid.SliceOfNDistinct(aliasName, 1, 3, rapid.ID[string]).Draw(t, "release aliases")
				rs := releaseSocket{name: s}
				for _, alias := range aliases {
					configured := firstEdge(drawn, bc.id, s, alias)
					entry := releaseEntry{alias: alias}
					switch rapid.IntRange(0, 2).Draw(t, "release target") {
					case 0:
						// No target: the entry configures, or draws nothing.
					case 1:
						if configured >= 0 {
							entry.target = drawn[configured].authoredTarget
						} else {
							entry.target = d.pick(pool, "release target")
						}
					default:
						entry.target = d.pick(pool, "release target")
					}
					if (configured >= 0 || entry.target != "") && rapid.Bool().Draw(t, "release infra") {
						tier := Key().Draw(t, "infra value")
						entry.infra = &tier
					}
					rs.entries = append(rs.entries, entry)
				}
				bc.uses = append(bc.uses, rs)
			}
		}
	})
}

// node is one component flattening meets, with what decides its edges.
type node struct {
	id, prefix string
	component  component
	// scope is the attachments of the subsystems holding the component, outer
	// to inner, each subsystem's in author order.
	scope []attachment
}

// flattenComposition lists the components the documents declare, the
// Aggregate's own then each module's, each document's in author order: a
// subsystem's components before its nested subsystems'. It returns the active
// ones and the inactive ones apart.
func flattenComposition(root document, imports []moduleImport) (nodes, pruned []node) {
	visit := func(doc document, prefix string) {
		emit := func(c component, scope []attachment) {
			n := node{id: qualify(prefix, c.name), prefix: prefix, component: c, scope: scope}
			if c.active {
				nodes = append(nodes, n)
			} else {
				pruned = append(pruned, n)
			}
		}
		if doc.flat {
			for _, c := range doc.components {
				emit(c, nil)
			}
			return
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
		for _, s := range doc.subsystems {
			walk(s, nil)
		}
	}
	visit(root, "")
	for _, m := range imports {
		visit(m.document, m.name)
	}
	return nodes, pruned
}

// qualify spells a component's local name as the graph does: behind the
// prefix of the module contributing it and a dot, or alone for the Aggregate's
// own.
func qualify(prefix, local string) string {
	if prefix == "" {
		return local
	}
	return prefix + "." + local
}

// placement is where the Release puts one component: the boundaries from the
// outermost to the one declaring it, the last, and its entry there.
type placement struct {
	chain []*boundary
	entry *boundaryComponent
}

func walkBoundaries(tree []boundary, outer []*boundary, visit func(chain []*boundary, b *boundary)) {
	for i := range tree {
		b := &tree[i]
		chain := append(slices.Clone(outer), b)
		visit(chain, b)
		walkBoundaries(b.boundaries, chain, visit)
	}
}

func placementsOf(tree []boundary) map[string]placement {
	out := map[string]placement{}
	walkBoundaries(tree, nil, func(chain []*boundary, b *boundary) {
		for i := range b.components {
			out[b.components[i].id] = placement{chain: chain, entry: &b.components[i]}
		}
	})
	return out
}

// edge is an expected connection together with its target as its block wrote
// it: the alias, for an alias-keyed entry naming none.
type edge struct {
	ExpectedEdge
	authoredTarget string
}

// socketEdges lists the connections a dependency block draws from source:
// sockets in author order, each socket's entries in author order. A target is
// qualified with prefix where the block's document names components locally.
func socketEdges(source, prefix, instance string, uses []socket) []edge {
	var out []edge
	for _, s := range uses {
		if !s.verbose {
			for _, target := range s.targets {
				out = append(out, edge{
					ExpectedEdge:   ExpectedEdge{Source: source, Target: qualify(prefix, target), Socket: s.name, Alias: target, OriginFeatureInstance: instance},
					authoredTarget: target,
				})
			}
			continue
		}
		for _, e := range s.entries {
			target := e.target
			if target == "" {
				target = e.alias
			}
			out = append(out, edge{
				ExpectedEdge:   ExpectedEdge{Source: source, Target: qualify(prefix, target), Socket: s.name, Alias: e.alias, OriginFeatureInstance: instance},
				authoredTarget: target,
			})
		}
	}
	return out
}

// blockEdges lists the connections every active component's blocks draw, the
// components in order: the component's own block, its attachments', its
// subsystems' attachments', then, boundary by boundary from the outermost, the
// boundary's attachments' and, at the boundary declaring it, the attachments'
// the Release gives the component. A Release block names graph identities, so
// its targets are not qualified.
func blockEdges(nodes []node, placements map[string]placement) []edge {
	var out []edge
	for _, n := range nodes {
		out = append(out, socketEdges(n.id, n.prefix, "", n.component.uses)...)
		for _, a := range n.component.attachments {
			out = append(out, socketEdges(n.id, n.prefix, a.name, a.uses)...)
		}
		for _, a := range n.scope {
			out = append(out, socketEdges(n.id, n.prefix, a.name, a.uses)...)
		}
		p, placed := placements[n.id]
		if !placed {
			continue
		}
		for i, b := range p.chain {
			for _, a := range b.attachments {
				out = append(out, socketEdges(n.id, "", a.name, a.uses)...)
			}
			if i == len(p.chain)-1 {
				for _, a := range p.entry.attachments {
					out = append(out, socketEdges(n.id, "", a.name, a.uses)...)
				}
			}
		}
	}
	return out
}

// firstEdge is the position of the first of edges connecting source on socket
// under alias, or -1.
func firstEdge(edges []edge, source, socket, alias string) int {
	return slices.IndexFunc(edges, func(e edge) bool {
		return e.Source == source && e.Socket == socket && e.Alias == alias
	})
}

// expectedGraph is the graph the documents describe. After the blocks' edges,
// the Release's entries run component by component in order, socket by socket
// and alias by alias: an entry sharing a drawn connection's component, socket
// and alias configures that connection and leaves it as drawn, and conflicts
// where it names a target that is neither the one the connection was written
// with nor the one it reaches; any other entry naming a target creates a
// connection to it. Last, every target is spelled as the one it reaches,
// which exportsReached states.
func expectedGraph(nodes, pruned []node, imports []moduleImport, placements map[string]placement) ExpectedGraph {
	g := ExpectedGraph{}
	isNode := map[string]bool{}
	for _, n := range nodes {
		g.Nodes = append(g.Nodes, n.id)
		isNode[n.id] = true
	}
	for _, n := range pruned {
		g.Pruned = append(g.Pruned, n.id)
	}

	exportOf, loops := exportsReached(imports, isNode)
	if loops {
		g.ExportsLoop = true
		return g
	}
	// reached is the target a connection to target reaches: a kept component
	// as named, an export alias as where its walk ends, anything else as
	// spelled.
	reached := func(target string) string {
		if resolved, exported := exportOf[target]; exported && !isNode[target] {
			return resolved
		}
		return target
	}

	edges := blockEdges(nodes, placements)
	for _, n := range nodes {
		p, placed := placements[n.id]
		if !placed {
			continue
		}
		for _, s := range p.entry.uses {
			for _, entry := range s.entries {
				if at := firstEdge(edges, n.id, s.name, entry.alias); at >= 0 {
					if entry.target != "" && entry.target != edges[at].authoredTarget && entry.target != reached(edges[at].Target) {
						g.Conflicting = append(g.Conflicting, ExpectedEdge{Source: n.id, Target: entry.target, Socket: s.name, Alias: entry.alias, OriginRelease: true})
					}
					continue
				}
				if entry.target != "" {
					edges = append(edges, edge{
						ExpectedEdge:   ExpectedEdge{Source: n.id, Target: entry.target, Socket: s.name, Alias: entry.alias, OriginRelease: true},
						authoredTarget: entry.target,
					})
				}
			}
		}
	}

	for _, e := range edges {
		e.Target = reached(e.Target)
		g.Edges = append(g.Edges, e.ExpectedEdge)
	}
	return g
}

// exportsReached is where each module's export aliases end, keyed and valued
// as the graph spells them, behind the module's name, and whether some
// module's list loops.
//
// An alias's value is followed through the module's own list. The walk ends at
// a name that is a kept component, at a name that is no alias of the list and
// at an alias naming itself; at any other alias it leads on to that alias's
// value. A component a false `active` removed is no stop: where its name is
// also an alias of the list the walk passes through it, and where it is not the
// walk ends at it. A walk that leads on more times than the list holds aliases
// has left some alias twice, so it never ends: the list loops, and the build
// halts as the module is merged, whether or not anything names the alias.
//
// This restates, deliberately and in a form of its own, the walk the topology
// build performs as it merges a module: it counts steps where the build keeps
// the aliases it has left. The properties hold the build's targets to these,
// and an account calling the build's walk would agree with any defect in it.
func exportsReached(imports []moduleImport, isNode map[string]bool) (map[string]string, bool) {
	out := map[string]string{}
	for _, m := range imports {
		list := map[string]string{}
		for _, e := range m.document.exports {
			list[qualify(m.name, e[0])] = qualify(m.name, e[1])
		}
		for _, e := range m.document.exports {
			at := qualify(m.name, e[1])
			for steps := 0; !isNode[at]; steps++ {
				next, alias := list[at]
				if !alias || next == at {
					break
				}
				if steps == len(list) {
					return nil, true
				}
				at = next
			}
			out[qualify(m.name, e[0])] = at
		}
	}
	return out, false
}

// The documents, rendered from the drawn model. Every key and string is
// written double-quoted, so a name of any spelling reads back as drawn.

func text(s string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Style: yaml.DoubleQuotedStyle, Value: s}
}

type mapping struct{ node *yaml.Node }

func newMapping() mapping { return mapping{node: &yaml.Node{Kind: yaml.MappingNode}} }

func (m mapping) set(key string, value *yaml.Node) mapping {
	m.node.Content = append(m.node.Content, text(key), value)
	return m
}

func (m mapping) setIf(key string, value mapping) mapping {
	if len(value.node.Content) > 0 {
		m.set(key, value.node)
	}
	return m
}

func header(kind, name string) mapping {
	return newMapping().
		set("apiVersion", text("aggrega.ai/v1beta1")).
		set("kind", text(kind)).
		set("metadata", newMapping().set("name", text(name)).set("version", text("1.0.0")).node)
}

func aggregateDocument(name string, doc document, imports []moduleImport) mapping {
	spec := newMapping()
	if doc.flat {
		spec.setIf("components", componentsNode(doc.components))
	} else {
		spec.setIf("subsystems", subsystemsNode(doc.subsystems))
	}
	modules := newMapping()
	for _, m := range imports {
		modules.set(m.name, newMapping().set("type", text(m.ref)).node)
	}
	spec.setIf("aggregates", modules)
	exports := newMapping()
	for _, e := range doc.exports {
		exports.set(e[0], text(e[1]))
	}
	spec.setIf("exportedComponents", exports)
	return header("Aggregate", name).set("spec", spec.node)
}

func componentsNode(components []component) mapping {
	out := newMapping()
	for _, c := range components {
		m := newMapping().set("type", text(c.ref))
		if !c.active {
			m.set("active", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "false"})
		}
		m.setIf("uses", usesNode(c.uses))
		m.setIf("features", attachmentsNode(c.attachments))
		out.set(c.name, m.node)
	}
	return out
}

func subsystemsNode(subsystems []subsystem) mapping {
	out := newMapping()
	for _, s := range subsystems {
		m := newMapping()
		m.setIf("features", attachmentsNode(s.attachments))
		m.setIf("components", componentsNode(s.components))
		m.setIf("subsystems", subsystemsNode(s.subsystems))
		out.set(s.name, m.node)
	}
	return out
}

func attachmentsNode(attachments []attachment) mapping {
	out := newMapping()
	for _, a := range attachments {
		out.set(a.name, newMapping().set("type", text(a.featureType)).setIf("uses", usesNode(a.uses)).node)
	}
	return out
}

func usesNode(uses []socket) mapping {
	out := newMapping()
	for _, s := range uses {
		if !s.verbose {
			list := &yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle}
			for _, target := range s.targets {
				list.Content = append(list.Content, text(target))
			}
			out.set(s.name, list)
			continue
		}
		entries := newMapping()
		for _, e := range s.entries {
			m := newMapping().set("target", text(e.target))
			inject := newMapping()
			for _, dl := range e.inject {
				list := &yaml.Node{Kind: yaml.SequenceNode}
				for _, pair := range dl.entries {
					list.Content = append(list.Content, newMapping().set("in", text(pair[0])).set("from", text(pair[1])).node)
				}
				inject.set(dl.mechanism, list)
			}
			m.setIf("inject", inject)
			entries.set(e.alias, m.node)
		}
		out.set(s.name, entries.node)
	}
	return out
}

func releaseDocument(tree []boundary) mapping {
	return header("Release", "composition").set("spec", newMapping().set("boundaries", boundariesNode(tree).node).node)
}

func boundariesNode(tree []boundary) mapping {
	out := newMapping()
	for _, b := range tree {
		m := newMapping()
		m.setIf("features", attachmentsNode(b.attachments))
		components := newMapping()
		for _, bc := range b.components {
			c := newMapping()
			c.setIf("features", attachmentsNode(bc.attachments))
			uses := newMapping()
			for _, s := range bc.uses {
				entries := newMapping()
				for _, e := range s.entries {
					entry := newMapping()
					if e.target != "" {
						entry.set("target", text(e.target))
					}
					if e.infra != nil {
						entry.set("infra", newMapping().set("tier", text(*e.infra)).node)
					}
					entries.set(e.alias, entry.node)
				}
				uses.set(s.name, entries.node)
			}
			c.setIf("uses", uses)
			components.set(bc.id, c.node)
		}
		m.setIf("components", components)
		m.setIf("boundaries", boundariesNode(b.boundaries))
		out.set(b.name, m.node)
	}
	return out
}

func (d *compositionDraw) render(doc mapping) string {
	out, err := yaml.Marshal(doc.node)
	if err != nil {
		d.t.Fatalf("render a drawn document: %v", err)
	}
	return string(out)
}

// compositionCatalogDocuments are the Component documents a Composition's
// component types name. Two declare dependency sockets, one with a per-edge
// infrastructure contract the Release's `infra` meets, and two declare none.
var compositionCatalogDocuments = []string{`apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: app/svc
  version: "1.0.0"
  labels:
    component.aggrega.ai/type: server
spec:
  usesSchema:
    databases:
      selector: "component.aggrega.ai/type=db"
      infraSchema:
        tier: { type: string }
    caches:
      selector: "component.aggrega.ai/type=cache"
`, `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: app/gateway
  version: "1.0.0"
  labels:
    component.aggrega.ai/type: gateway
spec:
  usesSchema:
    upstreams:
      selector: "component.aggrega.ai/type=server"
      infraSchema:
        tier: { type: string }
    databases:
      selector: "component.aggrega.ai/type=db"
`, `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: app/db
  version: "1.0.0"
  labels:
    component.aggrega.ai/type: db
spec: {}
`, `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: app/cache
  version: "1.0.0"
  labels:
    component.aggrega.ai/type: cache
spec: {}
`}

// catalogEntry is one Component of the composition catalog and the reference
// a document names it by.
type catalogEntry struct {
	ref       string
	component types.Component
}

// compositionCatalogEntries parses the composition catalog, in document order.
// The documents are fixed, so one that does not parse is a defect of this
// package, not of a drawn input.
func compositionCatalogEntries() []catalogEntry {
	out := make([]catalogEntry, 0, len(compositionCatalogDocuments))
	for _, document := range compositionCatalogDocuments {
		var c types.Component
		if err := yaml.Unmarshal([]byte(document), &c); err != nil {
			panic("propgen: a composition catalog document does not parse: " + err.Error())
		}
		out = append(out, catalogEntry{ref: c.Metadata.Name + ":" + c.Metadata.Version, component: c})
	}
	return out
}

// CompositionCatalog returns a lookup serving the Components a Composition's
// documents name, each by its name and version joined with a colon, and
// reporting false for any other reference. Each call parses the catalog afresh,
// so two builds never share a Component value.
func CompositionCatalog() func(ref string) (types.Component, bool) {
	entries := compositionCatalogEntries()
	return func(ref string) (types.Component, bool) {
		for _, e := range entries {
			if e.ref == ref {
				return e.component, true
			}
		}
		return types.Component{}, false
	}
}
