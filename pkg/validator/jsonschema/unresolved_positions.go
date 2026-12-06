// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package jsonschema

import (
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

// propertiesSegment is the pointer step from a schema node to one of its
// declared properties. It is written once and read by the pointer builder
// and the pointer reader alike, so a pointer this package composes and a
// pointer it takes apart cannot disagree about their shape.
const propertiesSegment = "properties"

// unresolvedPosition records a position whose schema cannot be checked on
// its own, together with where that position sits in the schema document.
//
// A position is checked on its own so that a value failing there is named
// at its own place rather than at whichever of its siblings a map iteration
// reached first. Standing a position up on its own means resolving it as
// though it were a whole document, and a reference resolves then only if it
// names something the position still carries — which, after the definitions
// in scope are carried onto it, means a name in those definitions and
// nothing else. A reference pointing at a declared property, or into
// another document, or through a definition into somewhere outside the
// definitions, names something the standalone position does not have.
//
// Such a position cannot be stood up, so it is recorded here and checked
// through the whole document instead, where the reference does resolve. The
// pointer is what reaches it there, and what makes the check attributable: a
// failure the check reports says where in the schema it happened, and a
// location at or beneath this pointer is a failure at this position.
type unresolvedPosition struct {
	// instancePath is the dot-delimited position in the instance, the same
	// path space every finding uses.
	instancePath string

	// pointer is the position's own location in the schema document, as
	// authored: inside a reusable definition where the walk descended into
	// the definition in place of a reference naming it (see
	// addressInDocument). The check reaches the position by this location, so
	// a failure's location chain passes through it before any reference
	// inside the position moves the chain to whatever the reference named.
	pointer string

	// checked is the position's own schema reached through the whole
	// document, so every reference inside it resolves where it was written.
	// Nil where no schema in the document could be found for the position.
	checked *jsonschema.Resolved
}

// wholeDocumentURI is the address a position's check loads the whole document
// from. The document is served from memory by the loader the check is resolved
// with, so the address names nothing outside this package: it exists because a
// reference has to be written against some address. It never reaches a
// finding, because the library names a schema by its own identifier or by its
// location in the document, never by the address the document was loaded from.
const wholeDocumentURI = "urn:validator:whole-document"

// childPointer appends one declared-property step to a schema-document
// pointer.
func childPointer(pointer, property string) string {
	return memberPointer(pointer, propertiesSegment, property)
}

// keywordPointer appends one keyword step to a schema-document pointer, for a
// keyword whose value is a single sub-schema.
func keywordPointer(pointer, keyword string) string {
	return pointer + "/" + keyword
}

// memberPointer appends a keyword step and one member of the keyword's value
// beneath it — an entry's index in a list, or its name in a map — to a
// schema-document pointer.
//
// The member is escaped, because a name may carry either of the two characters
// that mean something inside a pointer segment; see escapePointerSegment.
func memberPointer(pointer, keyword, member string) string {
	return keywordPointer(pointer, keyword) + "/" + escapePointerSegment(member)
}

// recordUnresolvedPosition notes a position the construction sweep could
// not stand up on its own, together with its schema reached through the
// whole document, so the per-call check can decide it from its own value.
//
// The instance root is never recorded: its own resolution failure is
// propagated to the caller as a malformed schema rather than tolerated, so
// a root entry could only ever be unreachable. The root is resolved before
// any position beneath it is visited, so the whole document is always there
// to reach a recorded position through.
func (a *googleAdapter) recordUnresolvedPosition(instancePath, pointer string) {
	if instancePath == "" {
		return
	}
	position := unresolvedPosition{instancePath: instancePath, pointer: pointer}
	if whole, ok := a.subResolved[""]; ok {
		if address, found := addressInDocument(whole.Schema(), pointer); found {
			position.pointer = address
			position.checked = positionThroughDocument(whole.Schema(), address)
		}
	}
	a.unresolved = append(a.unresolved, position)
}

// addressInDocument returns where in document the schema lies at the position
// the walk composed pointer for, and false where no schema lies there.
//
// The walk composes a position's pointer from the property names it descends
// by. Where a position carries nothing but a reference naming a whole reusable
// definition, the walk descends into the definition in the reference's place
// (see substituteRefOnly), so the properties it goes on to name are declared in
// the definition, not at the location holding the reference. The steps are
// therefore read off the document one at a time, and a step the location does
// not declare, at a location holding such a reference, is taken from the
// definition the reference names instead: the location the library reaches
// when it follows the reference, and the one a failure inside the definition
// is reported at.
func addressInDocument(document *jsonschema.Schema, pointer string) (string, bool) {
	if !strings.HasPrefix(pointer, "/") {
		return "", false
	}
	segments := strings.Split(pointer[1:], "/")
	if len(segments)%2 != 0 {
		return "", false
	}
	address := ""
	for i := 0; i < len(segments); i += 2 {
		step := "/" + segments[i] + "/" + segments[i+1]
		if schemaAtPointer(document, address+step) == nil {
			holder := schemaAtPointer(document, address)
			if holder == nil || !refOnly(holder) {
				return "", false
			}
			if _, _, ok := localDefsTarget(holder.Ref, document.Defs); !ok {
				return "", false
			}
			address = strings.TrimPrefix(holder.Ref, "#")
			if schemaAtPointer(document, address+step) == nil {
				return "", false
			}
		}
		address += step
	}
	return address, true
}

// positionThroughDocument stands up the schema at pointer by reaching it in
// the whole document rather than by copying it out. The check it returns is a
// schema whose one keyword is a reference to pointer in the document, resolved
// with a loader that serves the document from memory, so every reference
// inside the position resolves exactly where it does in the document, while a
// value given to the check is judged by the position's schema and by nothing
// outside it.
//
// The document is the schema the instance root was resolved from, copied, so
// that resolving it again leaves the one the walk reads untouched. The check
// carries the document's dialect, so the position is judged under the same
// draft. It returns nil where pointer addresses no schema in the document.
func positionThroughDocument(whole *jsonschema.Schema, pointer string) *jsonschema.Resolved {
	document := whole.CloneSchemas()
	position := &jsonschema.Schema{
		Schema: document.Schema,
		Ref:    wholeDocumentURI + "#" + (&url.URL{Fragment: pointer}).EscapedFragment(),
	}
	resolved, err := position.Resolve(&jsonschema.ResolveOptions{
		Loader: func(uri *url.URL) (*jsonschema.Schema, error) {
			if uri.String() != wholeDocumentURI {
				return nil, fmt.Errorf("no schema is served at %s", uri)
			}
			return document, nil
		},
	})
	if err != nil {
		return nil
	}
	return resolved
}

// isUnresolvedPosition reports whether the instance path names a position
// the construction sweep recorded rather than indexed.
//
// The walk asks this to tell a declared position it cannot check from a key
// the schema never declared, which look identical from the index alone —
// both are simply absent from it — and which a closed parent must treat as
// opposites.
//
// The scan is linear over a list that is empty for every schema whose
// references name definitions, and short otherwise, so it costs nothing
// where nothing is recorded and stays proportional to what is.
func (a *googleAdapter) isUnresolvedPosition(instancePath string) bool {
	for _, position := range a.unresolved {
		if position.instancePath == instancePath {
			return true
		}
	}
	return false
}

// schemaLocations returns the locations a schema library's failure names,
// outermost first, as the pointers they are written as.
//
// The chain is the library's account of how it reached the failing
// constraint. Reading the whole chain rather than its last segment is what
// makes it usable here: a reference moves the chain to the referenced
// location, so the last segment names where the constraint is *declared*
// while the segment before the move names where the value being checked
// actually sits. Only the whole chain carries both.
//
// A segment is recognised on the same terms the message shaper recognises
// one — an opening word followed by a location carrying no space — so the
// two read the same chain, and text that merely contains the opening word
// stops the walk in both.
func schemaLocations(err error) []string {
	if err == nil {
		return nil
	}
	message := err.Error()
	var locations []string
	for strings.HasPrefix(message, validatingPrefix) {
		rest := message[len(validatingPrefix):]
		separator := strings.Index(rest, ": ")
		if separator < 0 {
			break
		}
		location := rest[:separator]
		if strings.ContainsRune(location, ' ') {
			break
		}
		locations = append(locations, location)
		message = rest[separator+2:]
	}
	return locations
}

// instancePathFromPointer maps a location in the schema document to the
// position in the instance whose value the constraint there applies to.
//
// Only a declared-property step moves the instance position. Every other
// step — a combinator branch, an element position, a definition, a
// conditional arm — narrows which schema applies without changing which
// value is being checked, so those steps are passed over.
func instancePathFromPointer(pointer string) string {
	segments := strings.Split(pointer, "/")
	out := make([]string, 0, len(segments)/2)
	for i := 0; i < len(segments); i++ {
		if segments[i] == propertiesSegment && i+1 < len(segments) {
			out = append(out, segments[i+1])
			i++
		}
	}
	return strings.Join(out, ".")
}

// isPointerUnder reports whether location is pointer itself or a step
// beneath it. The separator is required so that a sibling sharing a textual
// prefix does not match.
//
// Both arguments are RFC 6901 JSON pointers, and every one begins with "/". The
// shared containment check in pkg/pathscope judges names against a filesystem
// root and would refuse every one of them, so this function must not be converted
// to it. It is a deliberate non-filesystem carve-out.
func isPointerUnder(location, pointer string) bool {
	return location == pointer || strings.HasPrefix(location, pointer+"/")
}

// checkUnresolvedPositions checks the positions that could not be stood up
// on their own, each by its own value against its own schema reached through
// the whole document.
//
// The whole document is the only scope their references resolve in. A check
// of the whole document, though, stops at the first failure the library finds,
// and which failure that is depends on the order it visits a node's properties
// in, which changes between calls: such a check can stop at a failure outside
// every recorded position, or at one of them before it reaches the next, so
// what it names would differ from call to call. Each position is instead
// decided from its own value, as the caller's instance holds it, against its
// own schema: a function of the instance and that position alone, so which
// positions are named is the same on every call. Nothing at an enclosing value
// takes part — a combinator, a conditional, a requirement, an enumeration, a
// type — because the schema of a declared property applies to the property's
// value whenever the value is present, whatever its siblings hold; its verdict
// is therefore the one the whole document reaches wherever it reaches the
// position, and the constraint at the enclosing value is the walk's to report
// there.
//
// Judging only the position's own value is what stops the check from
// reporting a second time on anything the walk covers, and it leaves nothing
// the walk does not cover unchecked: a position that could not be stood up was
// not descended into, so its whole subtree is a gap in the walk's coverage,
// and that subtree is exactly what its own schema judges. A position whose
// value is absent has nothing to check. A position beneath a when-gated value
// is checked like any other, and its finding is withdrawn with the walk's when
// the predicate is false. The findings are appended in position order, and the
// caller's instance is read, never altered.
//
// A position is found in the instance by its dot-delimited path, so one whose
// path runs through a property name containing a dot is not found there and
// not checked, on any call.
//
// Each check is one library call over one value, with that call's two bounds.
// It reports the first failure the library meets inside the position, so where
// the value fails in more than one place inside it, one is named, and which one
// can differ between calls where those places are reached through a map — two
// declared properties, two keys matched by a pattern or left to additional
// properties, two dependent schemas. And the failure is reported at the
// position the location chain reached, which is as deep as the chain goes
// before the reference moved it — the position itself where the reference sits
// at the position, deeper where it sits below one.
func (a *googleAdapter) checkUnresolvedPositions(instance any, rpt *Report) {
	document := a.subResolved[""]
	for _, position := range a.unresolved {
		if position.checked == nil {
			continue
		}
		value, present := navigate(instance, strings.Split(position.instancePath, "."))
		if !present {
			continue
		}
		err := position.checked.Validate(value)
		if err == nil {
			continue
		}
		path := position.instancePath
		if deepest := locationBeforeMove(schemaLocations(err), position.pointer); deepest != "" {
			if below := instancePathFromPointer(strings.TrimPrefix(deepest, position.pointer)); below != "" {
				path = childPath(path, below)
			}
		}
		// Nothing inside such a position was built, so a declaration of
		// sensitivity there is read off the failure's own location chain,
		// whose locations are pointers into the whole document.
		rpt.append(a.libraryFinding(err, document, value, path, a.subDefinition[position.instancePath]))
	}
}

// locationBeforeMove returns the deepest location the chain reaches at or
// beneath pointer before a reference moves it elsewhere, or "" where the chain
// never reaches pointer.
//
// Each step of a chain is beneath the one before it until a reference is
// followed, and then the next location is wherever the reference points. So
// the walk starts at the first location at or beneath pointer and stops at the
// first step that is not beneath its predecessor. Taking the longest location
// beneath pointer instead would be wrong exactly where it matters: a reference
// pointing at a sibling inside the same recorded position moves the chain to a
// location that is still beneath pointer, and naming it reports the referenced
// field — which may hold a valid value — rather than the field carrying the
// reference.
func locationBeforeMove(locations []string, pointer string) string {
	deepest := ""
	for _, location := range locations {
		if deepest == "" {
			if isPointerUnder(location, pointer) {
				deepest = location
			}
			continue
		}
		if !isPointerUnder(location, deepest) {
			break
		}
		deepest = location
	}
	return deepest
}

// sortUnresolvedPositions orders the recorded positions by their location
// in the schema document, so the order their findings are appended in does
// not depend on the order the construction sweep happened to visit them in.
func (a *googleAdapter) sortUnresolvedPositions() {
	sort.Slice(a.unresolved, func(i, j int) bool {
		return a.unresolved[i].pointer < a.unresolved[j].pointer
	})
}
