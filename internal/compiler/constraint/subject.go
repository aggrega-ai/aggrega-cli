// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package constraint

import (
	"slices"
	"strings"

	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// Subject is what a check is invoked once per, and the only source of an
// [Objection]. It answers where the thing it stands for was authored, and it
// raises objections about it.
//
// The unexported method is the seal: an unexported interface method is
// qualified by the package declaring it, so a type declared elsewhere cannot
// satisfy Subject however its own methods are named. This package is therefore
// the only place a subject is declared, and it supplies one only for the
// duration of a check invocation — the framework passes one in and never
// returns one.
//
// The seal's exact bound, including the one route it does not close and why
// that route is harmless, is in the package documentation. Read it before
// relying on the seal for anything beyond objection construction.
//
// A subject kind embeds Subject and adds its own unexported marker, which is
// what makes the kinds distinct at compile time: a check declaring one kind
// cannot be handed another.
type Subject interface {
	// SourceFile returns the workspace-relative file the subject was
	// authored in, empty when it has no single-file origin.
	SourceFile() string

	// Locator returns the dotted locator naming the authored element,
	// empty when none is derivable.
	Locator() string

	// Raise produces an Objection attributed to this subject, carrying
	// sentinel and the check's detail. sentinel is a registered identity, for
	// the reason [Check.Sentinel] is.
	Raise(sentinel cerrors.Identity, detail ...string) Objection

	// RaiseWith is Raise for a rule supplying a value its registered text
	// does not name, so at least one of its detail values carries a
	// caption saying what it is. See [DetailValue].
	RaiseWith(sentinel cerrors.Identity, detail ...DetailValue) Objection

	// RaiseWithAdvice is RaiseWith for a rule whose remedy is a property of
	// the occurrence rather than of the rule, so no registered sentence
	// could carry it. See [Objection.Advice].
	RaiseWithAdvice(sentinel cerrors.Identity, advice string, detail ...DetailValue) Objection

	// RaiseAt produces an Objection attributed to the element leaf names
	// inside this subject, carrying sentinel, leaf as the first detail
	// value, and the check's remaining detail after it.
	RaiseAt(sentinel cerrors.Identity, leaf string, detail ...string) Objection

	// RaiseAtWith is RaiseAt for a rule supplying a value its registered
	// text does not name, so at least one of its detail values carries a
	// caption. See [DetailValue].
	RaiseAtWith(sentinel cerrors.Identity, leaf string, detail ...DetailValue) Objection

	// RaiseAtWithAdvice is RaiseAtWith for a rule whose remedy is a property
	// of the occurrence. See [Objection.Advice].
	RaiseAtWithAdvice(sentinel cerrors.Identity, advice, leaf string, detail ...DetailValue) Objection

	sealed()
}

// provenance is the one implementation of [Subject]'s behaviour. Every subject
// kind embeds it, so attribution and objection construction have a single home
// and a kind contributes only its traversal and its marker.
//
// The segments are kept alongside the locator they assemble because a raise
// positioned inside the subject has to assemble a longer locator, and it does
// that by handing a longer segment list to the same assembly the shorter one
// came from. Keeping the string alone would leave that raise to re-express the
// dialect's separator, which is the second assembly site authoredLocator exists
// to prevent.
type provenance struct {
	file     string
	segments []string
	locator  string

	// document is which authoring document the subject was written in, one of
	// [AuthoringDocumentAggregate] or [AuthoringDocumentRelease], and empty where
	// the traversal that built the subject records none. It is set only from a
	// site that already carries the document — never derived from the file, which
	// names a path and not what kind of document lives at it.
	document string

	// givenUp are the coordinates the subject's kind spells on its locator path
	// whose keys the locator could not hold, each captioned by the kind, in the
	// order the kind declares them. It is empty for a locator that holds every
	// key it was built from, and for a kind that declares none. See
	// [provenance.naming].
	givenUp []DetailValue
}

func (provenance) sealed() {}

func (p provenance) SourceFile() string { return p.file }

func (p provenance) Locator() string { return p.locator }

// newProvenance is the one place a subject's attribution is assembled: a source
// file, and the segments the author typed joined into the locator dialect. Every
// subject kind's constructor goes through it, so a traversal supplies segments
// and never a format.
func newProvenance(sourceFile string, segments ...string) provenance {
	return provenance{
		file: sourceFile,
		// Copied because a subject outlives the call that built its segments,
		// and a producer reusing its slice would otherwise change a locator
		// already handed out.
		segments: slices.Clone(segments),
		locator:  authoredLocator(segments...),
	}
}

// writtenIn is p for a subject whose site says which authoring document it was
// written in. It adds the document to an attribution [newProvenance] assembled
// rather than assembling one again, so the file and the locator still have one
// home and the document is the only thing added.
func (p provenance) writtenIn(document string) provenance {
	p.document = document
	return p
}

// spelledCoordinate is one coordinate a subject kind carries whose value the
// author wrote as keys on the subject's locator path: the value, the caption the
// kind names it by, and the keys it is spelled as among the segments.
//
// The keys are one authored key for almost every coordinate. A configuration leaf
// is the exception, spelled one key per level of its path — the split
// [pillarLeafSegments] makes at the traversal holding it — so its keys are that
// split and not the value whole.
type spelledCoordinate struct {
	caption string
	value   string
	keys    []string
}

// spelledKey is the coordinate a kind spells as one authored key.
func spelledKey(caption, value string) spelledCoordinate {
	return spelledCoordinate{caption: caption, value: value, keys: []string{value}}
}

// spelledLeaf is a configuration leaf, spelled as one key per level of its path.
func spelledLeaf(caption, leafPath string) spelledCoordinate {
	return spelledCoordinate{caption: caption, value: leafPath, keys: pillarLeafSegments(leafPath)}
}

// naming is p for a subject kind that declares the coordinates it spells on its
// locator path. It records which of them the locator could not hold, so every
// objection raised about the subject names them — see [provenance.RaiseWithAdvice].
//
// A locator stops at the first key the dialect cannot address and gives up that
// key and every key after it, for the reason [authoredLocator] states. A
// coordinate spelled among the keys given up is one the position no longer says,
// so the reader learns it only if the finding names it; and which coordinates
// those are is decided here, from the segments the locator was assembled from,
// rather than by each rule — a rule cannot see whether its own subject's locator
// stopped short, and a rule that forgot to name what it lost would lose it
// silently.
//
// A coordinate whose keys the locator holds is not recorded, so a whole position
// costs a finding nothing. Neither is one whose value is empty, nor one whose keys
// the segments do not spell at all — a value the site writes under another key,
// or under no key on this path, was never part of the position and so was not
// given up by it.
func (p provenance) naming(coordinates ...spelledCoordinate) provenance {
	given := p.segments[addressableLength(p.segments):]
	p.givenUp = nil
	for _, c := range coordinates {
		if c.value == "" || !spelledWithin(given, c.keys) {
			continue
		}
		p.givenUp = append(p.givenUp, Captioned(c.caption, c.value))
	}
	return p
}

// spelledWithin reports whether keys occur, one after the next, among segments.
func spelledWithin(segments, keys []string) bool {
	for start := 0; start+len(keys) <= len(segments); start++ {
		if slices.Equal(segments[start:start+len(keys)], keys) {
			return true
		}
	}
	return false
}

// Raise, RaiseWith and RaiseWithAdvice are three signatures over one
// construction, and both parts of that are deliberate.
//
// The construction is single: each narrower form widens its arguments and hands
// them to the widest, so there is one place an objection's fields are populated
// and the forms cannot come to disagree about what raising means.
//
// The signatures stay several, which is the part a later reading is likely to want
// to "unify" — folding the narrow forms away so every rule wrapped its values and
// passed an empty remedy. The rendered message is identical either way, so no
// reported behaviour turns on the choice, and the great majority of rules raise
// exactly the one value their registered text names and have no remedy of their
// own: ceremony on those says nothing, at every call site, forever. So the narrow
// form is kept for the ordinary case, the captioning form is reached for when a
// rule has something to caption, and the advising form when a rule's remedy is a
// property of the occurrence rather than of the rule. Collapsing them is a change
// with a cost and no reader-visible benefit.
func (p provenance) Raise(sentinel cerrors.Identity, detail ...string) Objection {
	values := make([]DetailValue, 0, len(detail))
	for _, d := range detail {
		values = append(values, Uncaptioned(d))
	}
	return p.RaiseWith(sentinel, values...)
}

func (p provenance) RaiseWith(sentinel cerrors.Identity, detail ...DetailValue) Objection {
	return p.RaiseWithAdvice(sentinel, "", detail...)
}

// RaiseWithAdvice is the widest of the three, and it is the one construction the
// other two widen into — so an objection's fields are populated in exactly one
// place and no two forms can come to disagree about what raising means.
//
// Advice is a separate parameter rather than a further detail value because the
// two land in different parts of a composed message: a detail names a value the
// finding is about and is quoted as one, while advice is a sentence telling the
// author what to change. A rule that put its remedy in the detail would have it
// rendered as a quoted value among the values, which reads as one more thing the
// finding is about.
//
// It is reached for only by a rule whose remedy is a property of the occurrence.
// A rule whose registered sentence already says what to do supplies none, and the
// message it composes is unchanged by the parameter existing.
//
// It is also where a coordinate the locator gave up joins the finding, which is
// why every raise reaches it: whichever form a rule called, the coordinates the
// subject's kind recorded as given up travel with the objection. A rule that
// names one of them itself — under its own caption or bare, because its registered
// wording names it — is not handed a second copy: the comparison is between the
// value a coordinate carries and the values the rule supplied, read from the
// detail as the rule built it rather than from any rendering of it.
func (p provenance) RaiseWithAdvice(sentinel cerrors.Identity, advice string, detail ...DetailValue) Objection {
	o := Objection{sentinel: sentinel, file: p.file, document: p.document, locator: p.locator, advice: advice}
	if len(detail) > 0 {
		o.detail = make([]DetailValue, len(detail))
		copy(o.detail, detail)
	}
	o.givenUp = unnamedIn(detail, p.givenUp)
	return o
}

// unnamedIn returns the coordinates whose value none of detail carries, in their
// own order. It is nil where every coordinate is named, or none was given up.
func unnamedIn(detail, coordinates []DetailValue) []DetailValue {
	var out []DetailValue
	for _, c := range coordinates {
		named := slices.ContainsFunc(detail, func(d DetailValue) bool { return d.value == c.value })
		if !named {
			out = append(out, c)
		}
	}
	return out
}

// RaiseAt is the raise for a rule whose objection is about a named element
// inside the subject rather than about the subject as a whole.
//
// A rule measuring a payload against a contract objects about one key inside
// that payload, and a finding positioned at the payload's owner leaves the
// author to find which key it meant. leaf names that element relative to the
// subject, and may be several authored keys deep.
//
// Which rules use it is the rule author's statement and not a property the
// framework derives: calling it declares that leaf names an authored element.
// A rule whose leading value names something else — a declared type, a
// mechanism, a key some other declaration publishes — or names one this
// subject's own locator already ends with, calls [Subject.Raise] instead and
// keeps its finding at the subject. The framework cannot tell those apart,
// because every detail value is a string, which is why the declaration is the
// call rather than something derived from the value.
//
// leaf becomes the objection's first detail value as well as the last part of
// its locator, so a reader of the detail and a reader of the locator cannot be
// told two different things about which element the objection is about. The
// detail carries it whole, because that is the value the rule names; the locator
// carries it as one segment per key, because that is what a position is.
//
// leaf arrives already spelled in the locator's own dialect, so a rule reporting
// a key several levels down inside a payload hands over one dotted value rather
// than separate segments. It is split back into those segments here, which is
// what keeps the locator a path the authored document can be walked by. The cost
// is stated rather than hidden: a leaf that is itself ONE key containing the
// separator cannot be expressed through this call, because the joining already
// happened in the caller and nothing in the joined string records where the key
// boundaries were. A rule holding such a key names the element in its detail and
// positions at the owner, with [Subject.Raise].
//
// A subject with no authored locator gets none from this either. An element
// inside a site the source file does not name has nothing to be named relative
// to, and rooting leaf on nothing would name a path no file contains — the
// same reason the traversals drop a tail whose base is empty.
func (p provenance) RaiseAt(sentinel cerrors.Identity, leaf string, detail ...string) Objection {
	values := make([]DetailValue, 0, len(detail))
	for _, d := range detail {
		values = append(values, Uncaptioned(d))
	}
	return p.RaiseAtWith(sentinel, leaf, values...)
}

// RaiseAtWith is [Subject.RaiseAt] with detail values that may carry captions:
// leaf is the first detail value, uncaptioned, and the values follow it. It is
// the form RaiseAt widens into, so the two position an objection identically.
func (p provenance) RaiseAtWith(sentinel cerrors.Identity, leaf string, detail ...DetailValue) Objection {
	return p.RaiseAtWithAdvice(sentinel, "", leaf, detail...)
}

// RaiseAtWithAdvice is [Subject.RaiseAtWith] carrying the occurrence's advice,
// and the one place an objection is positioned inside its subject.
func (p provenance) RaiseAtWithAdvice(
	sentinel cerrors.Identity, advice, leaf string, detail ...DetailValue,
) Objection {
	o := p.RaiseWithAdvice(sentinel, advice, append([]DetailValue{Uncaptioned(leaf)}, detail...)...)
	if p.locator == "" {
		return o
	}
	keys := strings.Split(leaf, locatorSeparator)
	// Assembled from a copy: appending onto the subject's own segments could
	// write into the array a sibling subject reads.
	within := make([]string, 0, len(p.segments)+len(keys))
	within = append(within, p.segments...)
	o.locator = authoredLocator(append(within, keys...)...)
	return o
}

// locatorSeparator is what the locator dialect separates its segments with.
//
// It is declared rather than spelled at each use because the join below and the
// addressability rule below it are two readings of one fact: the segment a join
// would render indistinguishable from two segments is exactly the segment that
// contains this.
//
// It is deliberately not shared with the separators [scopeNesting] carries. Those
// say how the compiler composed one axis's path, this says how a locator is
// spelled, and the two agreeing on a character today does not make them one fact
// — a change to either must be free to leave the other alone.
const locatorSeparator = "."

// authoredLocator joins segments the author actually typed into the dotted
// locator dialect, and is the only place a locator is assembled — so a
// traversal contributes segments and never a format.
//
// The dialect is a leading "." followed by dot-separated segments, matching
// what a consumer recovering a position splits on when it walks the authored
// document.
//
// # The guarantee: one locator has exactly one reading
//
// Splitting a locator on the separator yields exactly the segments it was built
// from, so the path it names is the path the authored document spells. Nothing
// else in the dialect distinguishes a segment boundary from a separator inside a
// segment, which is why the guarantee is enforced here rather than described: an
// authored key may itself contain the separator — an artifact's output name is a
// filename, a file mechanism delivers into a mount path, and a Release
// addresses a composed component by the qualified identifier the composition
// gave it — and joining such a key in would produce a string that reads equally
// as one key or as two.
//
// So a segment carrying the separator, and every segment after it, contributes
// nothing: the locator names the deepest site that is addressable and stops
// there. That trades depth for truth, and it is the cheaper side of the trade
// for two reasons. A consumer walking the authored document already stops at
// exactly that key, because the segment it would descend by is not a key the
// document holds — so the position a reader is taken to does not move. And a
// reader who is given the container is a reader who can find the entry inside
// it, while a reader given a path that resolves nowhere has to work out which of
// its segments was never a key.
//
// A locator is a position and not an identifier, which is why the dropped value
// is not spelled here in some escaped form. The element's own name reaches the
// reader as a coordinate the subject carries and in the finding's detail — named
// by the framework, captioned by the subject's kind, wherever the kind spells that
// coordinate on its path and the rule did not name it ([provenance.naming]) — the
// same division [RunOnAssemblyPathProviders] draws for a value that is legitimate
// as a coordinate and refused as a segment.
//
// It returns the empty string when no authored segment remains, which is the
// mechanical form of not inventing a locator: a container the compiler
// synthesized contributes no segment, so a subject reached only through
// synthesized containers has nothing to name and its locator stays empty
// rather than naming a path the source file does not contain. An empty segment
// is dropped for the same reason — dropped and not stopped at, because an
// unauthored container has a nameable site beneath it while an unaddressable
// key does not.
//
// Hand-assembled locator builders exist elsewhere in the compiler today, each
// raising for one violation class. They are the shape this replaces, and they
// are left in place deliberately until the checks that use them are written
// against this framework: unifying them ahead of that would leave the framework
// unexercised and the call sites still hand-assembling. Their number is not
// stated, because it falls by one with each such check and a stated count would
// go stale while still reading as current.
func authoredLocator(segments ...string) string {
	addressable := segments[:addressableLength(segments)]
	authored := make([]string, 0, len(addressable))
	for _, s := range addressable {
		if s == "" {
			continue
		}
		authored = append(authored, s)
	}
	if len(authored) == 0 {
		return ""
	}
	return locatorSeparator + strings.Join(authored, locatorSeparator)
}

// addressableLength is how many of segments, counted from the first, a locator
// can hold: up to the first segment carrying the separator, or all of them where
// none does. An empty segment carries nothing and does not stop the count.
//
// It is the one statement of where a locator stops, read both by
// [authoredLocator], which assembles the segments before that point, and by
// [provenance.naming], which reads the ones after it — so the keys a position
// gives up and the keys a finding then names cannot come to disagree.
func addressableLength(segments []string) int {
	for i, s := range segments {
		if strings.Contains(s, locatorSeparator) {
			return i
		}
	}
	return len(segments)
}
