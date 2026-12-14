// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// Package redact holds the one replacement text every human-readable surface
// substitutes for a datum an author declared sensitive, and the appliers that
// perform the substitution without changing the shape of what is displayed.
//
// The boundary this package sits on is narrow and deliberate: it covers what
// the tool PRINTS for a human to read — the per-pass trace, the inspect layouts
// and the text of a refusal raised while a template is evaluated — and never what
// the tool WRITES. A rendered artifact is emitted verbatim, because it is the
// deployable and a placeholder inside it would break what is deployed rather than
// protect it.
//
// Nothing here decides WHAT is sensitive. The facts it consumes are read from
// their own single homes upstream — the sensitive-leaf declarations on an
// entity's schema, the per-delivery-key marking the graph carries on an
// attachment, and the reading of which template outputs were computed from a
// declared leaf — and arrive as a Keys set. No value is inspected and no
// meaning is read out of a key's name.
package redact

import "github.com/aggrega-ai/aggrega-cli/pkg/types"

// placeholder is the replacement text, declared exactly once in the whole
// module. Every surface reaches it through Placeholder; a surface that spelled
// its own would make "is this value redacted consistently?" unanswerable, and
// the two would drift the first time one gained a length hint or a type
// suffix. TestPlaceholderLiteralHasOneHome enforces the single spelling.
const placeholder = "<redacted>"

// Placeholder returns the fixed text that stands in for a declared-sensitive
// value on a human-readable surface. It is deliberately shape-free: it carries
// no length, no type and no hash of the value it replaces, so nothing about
// the hidden datum can be recovered from what is printed.
func Placeholder() string { return placeholder }

// alternate is the second replacement text an evaluation substitutes for every
// datum a set names, beside placeholder, to tell whether what a template produces
// depends on such a datum. It differs from placeholder in length and shares no
// character with it, so a template printing a value's length, a character of it
// from a position both texts have, or a value equal to one of the two texts
// produces a different output over one of them. It never reaches an output: what
// a template produces over it is compared and discarded, and no surface displays
// it.
const alternate = "#SUBSTITUTED-DATUM#"

// SubstitutionTexts returns the two replacement texts an evaluation substitutes
// in turn for every datum a set names, through SubstituteTreeWith, to tell
// whether a template's output depends on one: the placeholder first, then a
// second text of another length sharing no character with it. What a template
// produces over them for that question is compared and discarded.
func SubstitutionTexts() [2]string { return [2]string{placeholder, alternate} }

// withheldProjection stands in for a WHOLE projection the display cannot show,
// rather than for one value inside it. Like placeholder it is declared exactly
// once in the module — two spellings would make "was this withheld, or simply
// absent?" unanswerable, which is the one question a reader of a shortened
// display has to be able to answer.
//
// It says what happened and how to see the data anyway. A projection that simply
// vanished would be a hole the reader cannot see, and a reader who cannot tell an
// omission from an empty result will read the display as complete.
// TestWithheldProjectionLiteralHasOneHome enforces the single spelling.
//
// The invocation it names is the WHOLE runnable one, not just the flag that
// selects the behaviour. This text is written into a file rather than printed
// beside a prompt, so its reader meets it long after the build and has nothing
// on screen to complete it from; an invocation short of a required flag halts,
// and a halt is what a reader of a shortened display reads as a broken tool.
const withheldProjection = "<withheld: rendered from data an author declared sensitive, and could not be " +
	"re-rendered with that data substituted; re-run with " +
	"`aggrega build --release <release> --trace --trace-unredacted` to capture it in the clear>"

// WithheldProjection returns the fixed text that stands in for a whole
// projection a human-readable surface cannot show, naming the invocation that
// shows it.
//
// It replaces a projection rather than a value because some displayed data is
// not addressable by key: a rendered document's fields carry no link back to the
// declarations the template read to produce them, so there is no key to
// substitute at. The first answer for such a projection is a re-render against a
// substituted context, which keeps the document's shape; this text is the fallback
// for the case where that re-render could not be produced at all.
func WithheldProjection() string { return withheldProjection }

// substitutedProjection announces a projection a display shows as a RE-RENDER
// rather than as a capture of what the build emitted. Like the two texts above it
// is declared exactly once — a second spelling would let one surface's
// announcement gain a qualifier the other's did not, and this text's whole job is
// to be precise about what the reader is looking at.
//
// The announcement is deliberately narrow about its own guarantee. It says which
// data was substituted (the data a declaration names) and which two ways the
// re-render can differ from the emitted document (a template that branches on a
// value's content, and data no declaration names) — never that no sensitive value
// remains, which is a promise the substitution cannot keep.
//
// The replacement text is composed from placeholder rather than spelled again, so
// the two cannot drift and the single-home census still finds exactly one
// spelling of each. TestSubstitutedProjectionLiteralHasOneHome enforces this one.
//
// It carries no apostrophe, and that is a constraint rather than a style choice.
// The text is emitted inside a YAML document, where a single-quoted scalar escapes
// an apostrophe by doubling it — so a reader searching a capture for this exact
// text would not find it, and neither would a test.
//
// Like the withholding statement above it names the whole runnable invocation
// rather than the flag alone, and for the same reason: it is read from a file,
// where there is nothing on screen to complete a partial command from.
const substitutedProjection = "<re-rendered: the same template evaluated against a context whose " +
	"declared-sensitive data reads as `" + placeholder + "`, so this is not the document the build " +
	"emitted; a template that branches on the content of a value renders differently here, and data " +
	"no declaration names is carried through unchanged. Re-run with `aggrega build --release <release> " +
	"--trace --trace-unredacted` to capture the emitted document.>"

// SubstitutedProjection returns the fixed text a human-readable surface prints
// beside a projection it shows as a re-render with declared-sensitive data
// substituted, so a reader is never told that a re-render is the emitted document.
func SubstitutedProjection() string { return substitutedProjection }

// withheldMarkerKey is the sole key of the object a STRUCTURED surface leaves
// where a value used to be. Like the three texts above it is declared exactly
// once in the module, and for the same reason: two spellings would make "was
// this withheld, or simply absent?" unanswerable, which is the one question a
// reader of a shortened display has to be able to answer.
// TestWithheldMarkerKeyHasOneHome enforces the single spelling.
//
// A structured surface cannot use the placeholder, and that is a property of
// the surface rather than a preference. The texts above replace a value a
// reader meets as text; a structured surface emits a document whose values
// carry types, so putting a string where an object or a number sat changes the
// shape of the document — and leaves a reader unable to tell the substitution
// from a value whose author happened to write that same text.
//
// A removed value needs SOME representation, because dropping the key would
// drop the field's path with it and the reader would no longer learn that the
// field exists at all. The representation may not be one an author could have
// written, which rules out every plain scalar. Null is the trap worth naming:
// a reader that renders it prints the readable word where the authored value
// used to be, which is a confident wrong answer in place of a correct refusal.
// A single-key object is a shape a reader recognises before it reads any value
// out of it.
//
// An author who writes this exact shape into their own configuration has that
// value withheld and is told it was withheld. That is over-withholding, which
// cannot leak.
const withheldMarkerKey = "aggrega_withheld"

// WithheldReason says WHY a structured surface withheld a value. It is a
// distinct type rather than a bare string so a surface reaches for one of the
// three below instead of inventing a fourth wording that a reader would not
// recognise and would have to fall back on.
//
// Each is a different statement about the graph, and a reader words them apart,
// because saying "this is a secret" about a leaf its author left readable would
// assert something the graph does not.
type WithheldReason string

const (
	// WithheldDeclared — the entity attached here declares this leaf, or one
	// above it, to carry sensitive material.
	WithheldDeclared WithheldReason = "declared"

	// WithheldAttachment — the sensitivity marking arrived in a shape this
	// surface cannot read, so no leaf under it can be judged and every one of
	// them is withheld.
	WithheldAttachment WithheldReason = "attachment"

	// WithheldUnreadable — the value is in no shape this surface can read.
	WithheldUnreadable WithheldReason = "unreadable"
)

// WithheldMarkerKey returns the sole key of the withheld marker, for a surface
// that has to recognise one rather than build one.
func WithheldMarkerKey() string { return withheldMarkerKey }

// WithheldMarker returns the object a structured surface leaves where a value
// was, carrying the reason so a reader can still say why a field is absent.
//
// A reason this package does not define falls back to WithheldAttachment,
// which is the reading that claims least: it says the marking could not be read
// rather than asserting anything about what the author declared at this path.
// The fallback is here, on the producing side, so a reader never has to decide
// what an unrecognised reason meant.
//
// A fresh map is built per call rather than a shared one being handed out.
// Two positions holding one map value would let a YAML encoder emit the second
// as an alias of the first, which is a shape a reader joining on the marker key
// would have to resolve before it could recognise the marker at all.
func WithheldMarker(reason WithheldReason) map[string]string {
	switch reason {
	case WithheldDeclared, WithheldUnreadable:
	default:
		reason = WithheldAttachment
	}
	return map[string]string{withheldMarkerKey: string(reason)}
}

// WorkloadDisplay records what a human-readable surface does with the rendered
// workload projection. It is the one display decision a Keys set carries, because
// a rendered workload is the one projection no key-addressed substitution can
// reach: its fields carry no link back to the declarations the template read to
// produce them.
//
// The zero value shows the document the build emitted, which is what a node
// declaring nothing gets — and what a capture with its withholding turned off
// gets, since that mode hands every surface an empty set.
type WorkloadDisplay uint8

const (
	// WorkloadVerbatim shows the document the build emitted.
	WorkloadVerbatim WorkloadDisplay = iota

	// WorkloadSubstituted shows a re-render of the same template against a
	// context whose declared-sensitive data reads as the placeholder, announced
	// by SubstitutedProjection so a reader cannot mistake it for the emitted
	// document.
	WorkloadSubstituted

	// WorkloadUnavailable shows WithheldProjection, for the case where the
	// re-render could not be produced.
	WorkloadUnavailable
)

// DeliveryKeys names delivery keys by mechanism and then by delivery key. It is
// the shape every delivery route reports in and the shape the delivery pipe is
// displayed in, so a route's marking and the pipe it covers join by key without
// either side reshaping the other.
type DeliveryKeys map[string]map[string]bool

// Keys names, for one node, which data a surface must replace. It is a
// description of declarations and of what was computed from them, assembled by
// NodeKeys from the upstream facts; it holds no values and answers no question
// about what a datum means.
//
// Values and Infra are keyed by the flat-dotted property path from the pillar
// root — the spelling types.FlattenLeaves produces and the authored leaf
// declarations use, so the two join by key. The delivery marking is keyed by
// mechanism and then by delivery key, which is the shape every delivery route
// reports in and the shape the delivery pipe is displayed in.
//
// The delivery marking is deliberately UNEXPORTED, and that is the boundary the
// whole package sits on rather than a style choice. Three withholding gaps of one
// family have been found by probing, each the same shape — a route that puts
// material on a node's delivery pipe and that the assembly did not read — so the
// marking has to be unreachable except through NodeKeys. Unexporting it makes the
// compiler, rather than a comment, the thing that stops a second assembler from
// existing: no package outside this one can mark a delivery key at all, so a
// route added later has to arrive as an argument to the one constructor. What that
// cannot force is the plumbing of a route into that constructor in the first
// place, so a route added later owes its own reading and its own test.
//
// Locals and Source name DERIVED withholding rather than declared: a template
// output computed from a declared-sensitive datum lands under a key nobody
// marked, so identifying it takes a reading of the template's references rather
// than a leaf declaration. Locals is keyed by the local's own name, which is how
// the resolved block is displayed. Source is keyed by the source field's name,
// with WholeSourceKey standing for a source declared as a single string.
//
// UsesProvides names ANOTHER entity's declarations. A uses edge carries its
// target's resolved provides into the consuming node's display, so what governs
// those values is the target Component's schema, not the consumer's. It is keyed
// by the edge's alias — the consumer's own local name for the connection, which
// is how the edge is displayed — and then by the target's provides key. Only the
// provides sub-map is covered by it; an edge's per-connection values and infra
// are a different pillar with a different owner.
//
// UsesConnections names that different pillar: the leaves of each connection's
// own values and infra the edge's marking names, which the per-edge contract the
// CONSUMING component declares on the socket governs. It is keyed by alias, as
// the edge is displayed, and read from the graph's edge rather than from any
// declaration, so a display of the connection withholds exactly the leaves the
// graph withholds.
//
// UsesAttachments names the declarations of the Features attached ON a
// connection, which the edge displays under its features entry. Each is governed
// by its own Feature's schema — the same declarations that govern an attachment
// the node holds itself — so it is keyed by alias, then by the slot the
// attachment fills on the connection's socket, which is how the edge displays it.
//
// ConnectionSockets names, by alias, the socket each connection UsesAttachments
// names is wired into, for a context that reads a connection under its socket
// rather than at context.uses.<alias> — an assertion's, at uses.<socket>.<alias>.
// Where a connection's socket is named, its attachments' declarations govern that
// position too, so one statement of what each attachment declares serves both
// spellings of the connection. Empty for a context that reads no connection under
// its socket.
//
// Features names the declarations of the Features attached to the node itself,
// keyed by the instance name each is attached under — how a template reads one,
// at .features.<name> — each governed by its own Feature's schema. Provides names
// the node's own resolved provides keys its Component declares sensitive, read at
// .provides.<key>. NodeKeys fills neither, because the per-pass pillar projection
// shows neither pillar. A node's set is widened by both before it governs a
// template's text — what a refusal may carry, and the re-render of a workload a
// capture shows — because a template can read either.
//
// Lists names what the set withholds inside a LIST a template reads, entry by
// entry, and the locals computed from it. It is held apart from every other field
// for one reason, which PluginMarking states: it reaches what a failure's text may
// say and not the marking a rendering plugin is handed.
//
// Workload is the one entry that names a whole projection rather than keys
// within it, and it records what the display DOES with that projection rather
// than which of its keys are withheld — a rendered workload is a parsed document
// whose fields carry no link back to the declarations the template read to
// produce them, so no key-addressed substitution can reach a datum interpolated
// into it.
type Keys struct {
	Values            map[string]bool
	Infra             map[string]bool
	Locals            map[string]bool
	Source            map[string]bool
	UsesProvides      map[string]map[string]bool
	UsesConnections   map[string]ConnectionKeys
	UsesAttachments   map[string]map[string]AttachmentKeys
	ConnectionSockets map[string]string
	Features          map[string]AttachmentKeys
	Provides          map[string]bool
	Lists             ListKeys
	Workload          WorkloadDisplay

	// inject is the delivery marking. See the type's own documentation for why
	// it is not exported.
	inject DeliveryKeys
}

// AttachmentKeys names, for one attachment, what its Feature's schema declares
// sensitive: the leaf paths of its values and infra pillars, spelled as Values and
// Infra are on Keys, and the keys of the provides it publishes. Each set is the
// declaration as read, with no intersection against what the attachment carries,
// so the same attachment is withheld the same way whichever build displays it.
type AttachmentKeys struct {
	Values   map[string]bool
	Infra    map[string]bool
	Provides map[string]bool
}

// Any reports whether the attachment's Feature declares anything sensitive in
// any of the three pillars an attachment is displayed with.
func (a AttachmentKeys) Any() bool {
	return len(a.Values) > 0 || len(a.Infra) > 0 || len(a.Provides) > 0
}

// AnyWithheld reports whether the set names any datum a template could READ. It
// is the input side of a whole-projection reading — a display re-renders or
// withholds a document because the document's template referenced something in
// here — and it is the guard that makes a substituted context worth building.
//
// Workload is deliberately excluded. It is the OUTPUT of such a reading, so a
// reading that consulted it would depend on its own result.
func (k Keys) AnyWithheld() bool {
	return len(k.Values) > 0 || len(k.Infra) > 0 || len(k.inject) > 0 ||
		len(k.Locals) > 0 || len(k.Source) > 0 || len(k.UsesProvides) > 0 ||
		len(k.UsesConnections) > 0 || len(k.UsesAttachments) > 0 || len(k.Features) > 0 ||
		len(k.Provides) > 0 || k.Lists.Any()
}

// ListKeys names what a set withholds inside the lists a template reads — a
// boundary's connections and attachments, the connections made to a node — and
// the locals computed from any of it.
//
// Entries is keyed by the dotted path a template reads a list at, spelled as every
// other coordinate is (boundary.internal_uses_edges, context.used_by), and holds
// one element per entry of that list, in the list's own order: what that entry
// carries that an author declared sensitive, in the three pillars an entry is read
// with, spelled as an attachment's declarations are. An entry its governing entity
// declares nothing for holds the zero value.
//
// Each entry is governed by its OWN entity — a connection's target Component, a
// connecting node's Component, a boundary attachment's Feature — which is why the
// list is addressed per entry rather than by one declaration for the whole list.
// The positions are only meaningful against the list they were read from, so the
// caller reads them off the very list the template's data carries.
//
// Locals names the entries of a locals block computed from a datum Entries names,
// beyond those Keys.Locals already names; a local is withheld when either names it.
type ListKeys struct {
	Entries map[string][]AttachmentKeys
	Locals  map[string]bool
}

// Any reports whether the set names anything inside a list, or any local computed
// from one.
func (l ListKeys) Any() bool {
	if len(l.Locals) > 0 {
		return true
	}
	for _, entries := range l.Entries {
		for _, entry := range entries {
			if entry.Any() {
				return true
			}
		}
	}
	return false
}

// PluginMarking returns the set a marking handed to a rendering plugin is read
// against: this set without what it names inside lists.
//
// A marking is more than a statement about failure text. A plugin may refuse input
// it otherwise accepts because the marking says a value was read from a declared
// datum, and a read of a whole list reaches every entry of it — so widening the
// marking by what a set names inside lists would halt builds that are accepted
// without it. What a set names inside lists therefore governs the host's own
// reading of a failure, what a refusal may say, and leaves every marking a plugin
// receives exactly what the rest of the set makes it. What the set names inside
// lists never raises a plugin marking, but it is replaced in the evaluations that
// decide whether a flagged values mapping keeps its mark.
func (k Keys) PluginMarking() Keys {
	k.Lists = ListKeys{}
	return k
}

// Empty reports whether the set names nothing and no projection is displayed
// differently. A caller holding an empty set can skip every applier: each one
// returns its input unchanged, so a node with no declared sensitivity produces
// byte-identical output to a build predating the axis.
func (k Keys) Empty() bool {
	return !k.AnyWithheld() && k.Workload == WorkloadVerbatim
}

// WholeSourceKey is the Keys.Source entry that marks a source declared as a
// single string. Such a source is one unnamed field, so there is no field name to
// key it by.
//
// It cannot be confused with a structured source's field because the two shapes
// are mutually exclusive: a source is a string or a structured object, never
// both, so only one of the two lookups ever runs for a given source. The spelling
// is declared here rather than at the site that computes the set, so the producer
// and the applier cannot disagree about it.
const WholeSourceKey = ""

// Leaf reports whether the named pillar leaf is withheld. The path is the
// flat-dotted chain from the pillar root, without the pillar prefix. An
// unrecognised pillar name reports false rather than guessing.
//
// A leaf is withheld when a declaration names it OR names an object containing
// it, which is asked through the one home for that rule rather than restated
// here. Only the pillar SELECTION is local, and it has to be: this package sits
// below the reader of authored declarations rather than beside it, so the
// selection cannot be shared without inverting that dependency. The rule
// itself — the part that could drift into a different answer — is shared.
func (k Keys) Leaf(pillar, path string) bool {
	switch pillar {
	case "values":
		return types.PathCoveredBy(path, k.Values)
	case "infra":
		return types.PathCoveredBy(path, k.Infra)
	}
	return false
}

// Delivery reports whether the named delivery key of the named mechanism
// carries material inherited from a sensitive declaration.
func (k Keys) Delivery(mechanism, key string) bool {
	return k.inject[mechanism][key]
}

// AnyDelivery reports whether any delivery key of any mechanism is withheld. It
// is what a read of the whole delivery pipe reaches, so a template referencing
// the pipe without naming a mechanism is answered by this.
func (k Keys) AnyDelivery() bool {
	for _, deliveries := range k.inject {
		if len(deliveries) > 0 {
			return true
		}
	}
	return false
}

// AnyDeliveryIn reports whether any delivery key of the named mechanism is
// withheld — what a read of one mechanism without naming a key reaches.
func (k Keys) AnyDeliveryIn(mechanism string) bool {
	return len(k.inject[mechanism]) > 0
}

// InjectPipe returns a copy of a delivery pipe with every delivery key this set
// marks replaced by the placeholder. It is a method rather than a free function
// because the marking it reads is not reachable from outside this package: the
// applier and the set that governs it travel together, so no surface can display
// the pipe against a marking it assembled itself.
func (k Keys) InjectPipe(in types.InjectPipe) types.InjectPipe {
	return injectPipe(in, k.inject)
}

// Pillar returns a copy of a values-or-infra pillar with every declared
// sensitive leaf's value replaced by the placeholder. The key survives: a
// reader debugging a build must still see that the leaf exists and that
// something was withheld, because a display whose structure differs from the
// real one is a worse debugging surface than no display at all.
//
// The input is never mutated. The pillar this reads is the same map the render
// context carries into the artifacts, so an in-place substitution here would
// reach the deployable — the copy is what keeps redaction on the display side
// of the boundary rather than upstream of rendering.
//
// A path names a leaf, so a sensitive declaration on an intermediate object
// replaces that whole subtree with the placeholder rather than descending into
// it. When paths is empty the input is returned as-is.
func Pillar(in types.OrderedMap[any], paths map[string]bool) types.OrderedMap[any] {
	if len(paths) == 0 || in.Len() == 0 {
		return in
	}
	return replacePillar("", in, paths, func() any { return placeholder })
}

// PillarStructured is Pillar for a surface that emits a document rather than
// text: every declared sensitive leaf's value is replaced by the withheld
// marker instead of by the placeholder, so the substitution stays
// distinguishable from an authored string and the document keeps a shape a
// reader can walk.
//
// It shares the descent with Pillar rather than restating it. The two differ
// only in what they leave behind, and a second walk would be free to drift into
// reaching a different set of leaves than the text surface reaches — which is
// the one difference between the two surfaces that must never exist.
func PillarStructured(in types.OrderedMap[any], paths map[string]bool, reason WithheldReason) types.OrderedMap[any] {
	if len(paths) == 0 || in.Len() == 0 {
		return in
	}
	return replacePillar("", in, paths, func() any { return WithheldMarker(reason) })
}

// replacePillar walks a pillar and replaces every marked leaf with whatever
// replacement builds. The replacement is a constructor rather than a value so
// each marked leaf gets its own, which keeps a document encoder from emitting
// the second and later ones as aliases of the first.
func replacePillar(prefix string, in types.OrderedMap[any], paths map[string]bool, replacement func() any) types.OrderedMap[any] {
	out := types.OrderedMap[any]{}
	for k, v := range in.All() {
		path := k
		if prefix != "" {
			path = prefix + "." + k
		}
		if paths[path] {
			out.Set(k, replacement())
			continue
		}
		// The descent mirrors types.FlattenLeaves exactly — same two nested
		// map shapes, same "empty map is a leaf" rule — so a declared path
		// that the flattener can produce is a path this walk can reach.
		switch n := v.(type) {
		case *types.OrderedMap[any]:
			if n == nil || n.Len() == 0 {
				out.Set(k, v)
				continue
			}
			nested := replacePillar(path, *n, paths, replacement)
			out.Set(k, &nested)
		case types.OrderedMap[any]:
			if n.Len() == 0 {
				out.Set(k, v)
				continue
			}
			out.Set(k, replacePillar(path, n, paths, replacement))
		default:
			out.Set(k, v)
		}
	}
	return out
}

// injectPipe returns a copy of a delivery pipe with every marked delivery key's
// value replaced by the placeholder, preserving mechanism order, key order and
// every unmarked entry.
//
// The mapping onto a typed mechanism is exact rather than approximate: that
// mechanism's pillar is one flat merged map across every route that delivers into
// it, and a second source setting a key already present either halts the build or
// replaces that one entry, so a delivery key identifies exactly one entry within
// its mechanism on a node.
//
// The input is never mutated. When marked is empty the input is returned
// as-is.
func injectPipe(in types.InjectPipe, marked DeliveryKeys) types.InjectPipe {
	if len(marked) == 0 {
		return in
	}
	out := in
	out.Env = replaceFlat(in.Env, marked["env"])
	out.File = replaceFlat(in.File, marked["file"])
	out.Arg = replaceFlat(in.Arg, marked["arg"])
	// `all` is the host-built union of every mechanism, custom ones included,
	// rather than an authored pillar, so the same datum reappears here and the
	// union must not become the hole that re-prints what a mechanism hid. The
	// lookup is the union of every mechanism's marking, deliberately wider than
	// exact: which mechanism won a same-named key in the merge is the merge's
	// own precedence rule, and reproducing it here would put that rule in a
	// second place. Withholding both is the safe side of that trade, and it costs
	// only the union view of one key authored under two mechanisms.
	out.All = replaceFlat(in.All, unionMarked(marked))
	if in.Additional.Len() > 0 {
		additional := types.OrderedMap[types.OrderedMap[string]]{}
		for mechanism, deliveries := range in.Additional.All() {
			additional.Set(mechanism, replaceFlat(deliveries, marked[mechanism]))
		}
		out.Additional = additional
	}
	return out
}

// Locals returns a copy of a node's resolved locals block with every withheld
// entry's value replaced by the placeholder, preserving author order and every
// entry that is not withheld.
//
// A local is withheld because its template READ a declared-sensitive datum, not
// because anything about the resolved string was examined: a local's value is
// arbitrary text that the compiler cannot and does not inspect, so the only way
// a computed secret is identifiable at all is through the reference the author
// wrote. The key survives for the same reason it survives in a pillar — a reader
// debugging a build must still see that the local exists.
//
// The input is never mutated. When keys is empty the input is returned as-is.
func Locals(in types.OrderedMap[string], keys map[string]bool) types.OrderedMap[string] {
	return replaceFlat(in, keys)
}

// Source returns a copy of a resolved Recipe source with every withheld field's
// value replaced by the placeholder, keeping every other field verbatim.
//
// Two shapes carry a template and so can carry a computed secret: a source
// declared as a single string, withheld under WholeSourceKey, and a structured
// source whose string-valued fields are each evaluated, withheld under their own
// field names. Any other shape reached this display having had no template
// evaluated against it, so nothing can have been computed from a declaration and
// it is returned untouched.
//
// The input is never mutated. When keys is empty the input is returned as-is.
func Source(in any, keys map[string]bool) any {
	if len(keys) == 0 || in == nil {
		return in
	}
	switch s := in.(type) {
	case string:
		if keys[WholeSourceKey] {
			return placeholder
		}
		return in
	case map[string]any:
		// The copy walks a Go map, whose iteration order is randomised; the result
		// is itself an unordered map, so that order cannot reach a displayed byte —
		// the display's serializer is what fixes key order.
		out := make(map[string]any, len(s))
		for k, v := range s {
			if keys[k] {
				out[k] = placeholder
				continue
			}
			out[k] = v
		}
		return out
	}
	return in
}

// Uses returns a copy of a node's enriched uses-edge map with every withheld
// datum the edges carry replaced by the placeholder, preserving alias order, each
// edge's own field order and every entry that is not withheld.
//
// It is the one applier whose input is governed by declarations entities OTHER
// than the displayed node made, and an edge carries two such kinds of data —
// and a third, its own configuration, governed by the displayed node's socket.
//
// Its target's resolved provides, governed by the target Component's schema. A
// value the target declared sensitive would otherwise print in the clear on a
// surface belonging to a node that declared nothing. Withholding is keyed by
// alias, so two edges publishing the same provides key resolve independently —
// the edge whose target declared it is withheld and the other is not.
//
// The attachments written on the connection, each governed by its own Feature's
// schema — the declarations that govern the same Feature attached to a node
// directly. A declared values or infra leaf is withheld the way a node's own
// pillar is, keeping its key, and so is a declared key of the provides the
// attachment publishes. The rest of an attachment — its type, version and labels,
// and every leaf and provides key its Feature left undeclared — is shown as it
// is. Withholding is keyed by alias and slot, so the same Feature written on two
// connections resolves per connection.
//
// The connection's own values and infra, authored on the edge rather than
// published by the target or declared by a Feature, so neither half above
// governs them: the per-edge contract the consuming component declares on the
// socket does, and the leaves it covers arrive as the edge's own marking. A
// covered leaf is withheld the way a node's own pillar is, keeping its key, and
// withholding is keyed by alias.
//
// It is a method rather than a free function so the three cannot be applied
// apart: every surface displaying the uses map reaches all of them through this
// one call, and none can withhold an edge's provides while showing its
// attachments or its configuration.
//
// The input is never mutated. When none of the three names anything the input
// is returned as-is.
func (k Keys) Uses(in types.OrderedMap[types.EnrichedEdge]) types.OrderedMap[types.EnrichedEdge] {
	if (len(k.UsesProvides) == 0 && len(k.UsesAttachments) == 0 && len(k.UsesConnections) == 0) || in.Len() == 0 {
		return in
	}
	out := types.OrderedMap[types.EnrichedEdge]{}
	for alias, edge := range in.All() {
		if keys := k.UsesProvides[alias]; len(keys) > 0 && edge.Provides.Len() > 0 {
			edge.Provides = replaceFlat(edge.Provides, keys)
		}
		if keys, ok := k.UsesConnections[alias]; ok {
			edge.Values = Pillar(edge.Values, keys.Values)
			edge.Infra = Pillar(edge.Infra, keys.Infra)
		}
		if slots := k.UsesAttachments[alias]; len(slots) > 0 && edge.Features.Len() > 0 {
			edge.Features = connectionAttachments(edge.Features, slots)
		}
		out.Set(alias, edge)
	}
	return out
}

// connectionAttachments returns a copy of one connection's attachments with every
// declared datum replaced, reaching each pillar through the applier that pillar
// already has: a values or infra pillar through Pillar, the provides bag through
// the flat substitution an edge's provides takes. An attachment its slot names
// nothing for is kept as it is.
func connectionAttachments(in types.OrderedMap[types.TemplateAttachment], slots map[string]AttachmentKeys) types.OrderedMap[types.TemplateAttachment] {
	out := types.OrderedMap[types.TemplateAttachment]{}
	for slot, attachment := range in.All() {
		if keys, ok := slots[slot]; ok {
			attachment.Values = Pillar(attachment.Values, keys.Values)
			attachment.Infra = Pillar(attachment.Infra, keys.Infra)
			attachment.Provides = replaceFlat(attachment.Provides, keys.Provides)
		}
		out.Set(slot, attachment)
	}
	return out
}

// NodeProvides returns a node's own resolved provides with every key the set's
// Provides names written as the placeholder, in the order the author wrote the
// keys. It withholds by the declared key only: a value a key not named carries
// stays as it is. A set naming no provides key returns the bag unchanged.
func (k Keys) NodeProvides(p types.OrderedMap[string]) types.OrderedMap[string] {
	return replaceFlat(p, k.Provides)
}

// replaceFlat is the ONE substitution over a flat authored-key map, shared by
// every surface displayed in that shape — a delivery pipe's per-mechanism
// entries and a resolved locals block. A second copy would let one surface gain
// a formatting nuance the other did not.
func replaceFlat(in types.OrderedMap[string], keys map[string]bool) types.OrderedMap[string] {
	if len(keys) == 0 || in.Len() == 0 {
		return in
	}
	out := types.OrderedMap[string]{}
	for k, v := range in.All() {
		if keys[k] {
			out.Set(k, placeholder)
			continue
		}
		out.Set(k, v)
	}
	return out
}

func unionMarked(marked DeliveryKeys) map[string]bool {
	union := map[string]bool{}
	for _, deliveries := range marked {
		for key := range deliveries {
			union[key] = true
		}
	}
	return union
}

// Derived names the display data a surface must withhold because it was COMPUTED
// from a declared-sensitive datum rather than declared sensitive itself. A
// template that interpolates a withheld leaf produces a string under a key no
// author marked, so withholding it takes a reading of what the template
// references; the reading happens in one place upstream and arrives here as two
// key sets.
//
// Locals is keyed by the local's own name. Source is keyed by the source field's
// name, with WholeSourceKey standing for a source declared as a single string.
// Both are grouped in one argument rather than added as two more bare maps to
// NodeKeys, so a caller cannot pair the wrong set with the wrong pillar.
type Derived struct {
	Locals map[string]bool
	Source map[string]bool
}

// CrossNode names the display data governed by ANOTHER entity's declarations.
// A uses edge carries its target's resolved provides into the consuming node's
// display twice over — published under the edge, and delivered onto the
// consumer's own delivery keys where the edge's `inject` mapping routes it — and
// both are governed by the target Component's schema rather than the consumer's.
//
// Provides is keyed by the edge's alias, the consumer's own local name for the
// connection, and then by the target's provides key. Inject is keyed by delivery
// mechanism and then by delivery key, which is the shape the delivery pipe is
// displayed in and therefore not alias-keyed; a delivery key identifies exactly
// one entry within its mechanism on a node. Two inject blocks claiming one key
// halt the build, and so does an attachment's injectMapping writing a key another
// attachment delivered; the rewrites that do not halt are those writing a key the
// component's own block or a connection delivered, and they replace the entry
// rather than add a second.
//
// The two are grouped rather than passed as two bare maps for the same reason
// Derived is: they are read from the same edges by the same declaration lookup,
// and a caller pairing one of them with the wrong pillar would withhold by alias
// what is displayed by mechanism.
//
// Attachments is the third thing an edge carries into the display: the
// attachments written on the connection, each governed by its own Feature's
// declarations rather than by the target's. It is keyed by alias and then by the
// slot the attachment fills on the connection's socket, which is how the edge
// displays it. It travels here because it is read off the same edges, and a
// delivery key one of those attachments marks needs nothing from it: that
// marking is already on the attachment's graph entry, which the attachments
// argument of NodeKeys folds in with every other attachment the node holds.
//
// Connections is the fourth thing an edge carries into the display: the
// connection's own values and infra, keyed by alias, naming the leaves the edge's
// marking names. Those are governed by the consuming node's socket rather than
// by another entity, and they travel here because they are read off the same
// edges and displayed under the same alias.
type CrossNode struct {
	Provides    map[string]map[string]bool
	Inject      DeliveryKeys
	Attachments map[string]map[string]AttachmentKeys
	Connections map[string]ConnectionKeys
}

// NodeKeys assembles one node's redaction set from the upstream facts, each read
// from its own home and none of them recomputed here. It is the ONE assembler:
// the set's delivery marking is unreachable from any other package, so a surface
// cannot apply a marking it assembled itself, and every route this assembly knows
// about arrives as an argument of its own.
//
// What the compiler enforces is that no argument may be silently dropped, not that
// every route in the pipeline is wired to one: a route added upstream and never
// plumbed here compiles cleanly, which is how the routes now named below were each
// found by probing rather than by a gate. So every route reports the delivery keys
// it withholds at its own site, where its provenance is visible, and a route added
// later owes this assembly an argument of its own, a reading at its own site and a
// test proving that reading.
//
// declaredValues and declaredInfra are the leaf paths the host Component's
// schema declares sensitive, read through the single authored-declaration
// reader. derived supplies the template outputs computed from a
// declared-sensitive datum, read from the authored template text by the one walk
// that performs that reading.
//
// FOUR arguments carry delivery routes, one per route, and that is why they are
// separate parameters rather than fields of one struct: a route left out of this
// signature is a compile error at the call site, where a field left unset on a
// struct would be an empty map nobody notices — which is the exact shape of every
// withholding gap this assembly has had.
//
//   - attachments supplies the per-delivery-key marking the graph already carries
//     on each attachment, from the attachment's own `inject` mapping, folded
//     across the node's attachments.
//   - crossNode supplies what the TARGET of each uses edge declares — read
//     through the same authored-declaration reader, against the target's type
//     rather than the node's — both as published provides and as the consumer
//     delivery keys the edge's `inject` mapping routes them onto; what the
//     Feature of each attachment written on a connection declares, read through
//     the reader every attachment's declarations come from; and the leaves of each
//     connection's own configuration the edge's marking names.
//   - injectMapping supplies the delivery keys a FeatureRecipe's own
//     `injectMapping` put on the pipe on behalf of a slot that declares no
//     delivery of its own. Such a slot has no `inject` mapping to read, so the
//     attachment route structurally does not reach it and this one is what covers it.
//   - selfInject supplies the delivery keys a node's own component-level
//     self-inject put on its own pipe. It is the one route where the material and
//     the declaration that governs it belong to the SAME node, which is why a
//     reading that only looked outward across edges and attachments left it in the
//     clear.
//
// A node's set therefore spans several owners: its own declarations, the
// declarations of every node it consumes across an edge, and those of every
// Feature attached on one of its connections. That is not a widening of who may
// declare — it follows from the display carrying data those entities govern, so
// the set that governs them has to be theirs.
//
// Every delivery-key source folds into ONE marking, because the pipe is one flat
// merged map per mechanism and a reader of it cannot tell which source filled a
// key. An attachment's mapping, a uses edge's mapping and a FeatureRecipe's
// injectMapping are the same policy read from three wirings — a delivery key
// carrying material a declaration governs — so a display that covered one and not
// the others would print in the clear exactly what it withheld one projection
// above.
//
// The per-attachment sensitivity roll-up is deliberately NOT consulted. It says
// an attachment handles secret material; it does not say which of its leaves
// do, and treating it as if it did would print the placeholder over a
// referenceable credential's name and key — public locators an author left
// unmarked on purpose. Where a route's reading cannot attribute per key, the
// conservatism belongs in that route's own reading, which over-withholds its own
// keys rather than another route's.
func NodeKeys(
	declaredValues, declaredInfra map[string]bool,
	attachments types.OrderedMap[types.IRFeatureEntry],
	crossNode CrossNode,
	injectMapping DeliveryKeys,
	selfInject DeliveryKeys,
	derived Derived,
) Keys {
	keys := Keys{}
	if len(declaredValues) > 0 {
		keys.Values = declaredValues
	}
	if len(declaredInfra) > 0 {
		keys.Infra = declaredInfra
	}
	if len(crossNode.Provides) > 0 {
		keys.UsesProvides = crossNode.Provides
	}
	// Only a connection whose marking names something is kept, for the reason the
	// attachment loop below gives: an empty entry would make the set read as
	// withholding something while it withholds nothing.
	for alias, marked := range crossNode.Connections {
		if !marked.Any() {
			continue
		}
		if keys.UsesConnections == nil {
			keys.UsesConnections = map[string]ConnectionKeys{}
		}
		keys.UsesConnections[alias] = marked
	}
	// Only a slot whose Feature declares something is kept, so a connection
	// carrying nothing declared leaves the set exactly as empty as a build without
	// any connection attachment — the guard a substituted context and a re-rendered
	// workload are built behind reads its emptiness.
	for alias, slots := range crossNode.Attachments {
		for slot, declared := range slots {
			if !declared.Any() {
				continue
			}
			if keys.UsesAttachments == nil {
				keys.UsesAttachments = map[string]map[string]AttachmentKeys{}
			}
			if keys.UsesAttachments[alias] == nil {
				keys.UsesAttachments[alias] = map[string]AttachmentKeys{}
			}
			keys.UsesAttachments[alias][slot] = declared
		}
	}
	if len(derived.Locals) > 0 {
		keys.Locals = derived.Locals
	}
	if len(derived.Source) > 0 {
		keys.Source = derived.Source
	}
	for _, entry := range attachments.All() {
		for mechanism, deliveries := range entry.SensitiveInject.All() {
			for deliveryKey := range deliveries.All() {
				keys.markDelivery(mechanism, deliveryKey)
			}
		}
	}
	for _, route := range []DeliveryKeys{crossNode.Inject, injectMapping, selfInject} {
		for mechanism, deliveries := range route {
			for deliveryKey := range deliveries {
				keys.markDelivery(mechanism, deliveryKey)
			}
		}
	}
	return keys
}

// markDelivery records one delivery key of one mechanism, allocating as it goes.
// The set is built rather than aliased so a caller's own map is never captured,
// and every delivery-key source reaches it through this one method so none can
// grow a nesting rule the others do not have.
//
// The receiver is a pointer because the maps it allocates have to survive the
// call; the walks that fill it iterate ordered inputs but the result is only ever
// read as a lookup, so no iteration order here can reach a displayed byte.
func (k *Keys) markDelivery(mechanism, deliveryKey string) {
	if k.inject == nil {
		k.inject = DeliveryKeys{}
	}
	if k.inject[mechanism] == nil {
		k.inject[mechanism] = map[string]bool{}
	}
	k.inject[mechanism][deliveryKey] = true
}
