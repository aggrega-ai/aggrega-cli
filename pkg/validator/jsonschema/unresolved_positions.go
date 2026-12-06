// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package jsonschema

import (
	"sort"
	"strings"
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
// against the whole document instead, where the reference does resolve. The
// pointer is what makes that check attributable: a failure reported against
// the whole document says where in the schema it happened, and a location
// at or beneath this pointer is a failure at this position.
type unresolvedPosition struct {
	// instancePath is the dot-delimited position in the instance, the same
	// path space every finding uses.
	instancePath string

	// pointer is the position's own location in the schema document,
	// recorded as authored rather than as substituted: a reference is
	// followed during the check, so the location chain passes through the
	// position before it reaches whatever the reference named, and only the
	// authored location is common to both.
	pointer string
}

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
// not stand up on its own, so the per-call check knows to reach it through
// the whole document.
//
// The instance root is never recorded: its own resolution failure is
// propagated to the caller as a malformed schema rather than tolerated, so
// a root entry could only ever be unreachable.
func (a *googleAdapter) recordUnresolvedPosition(instancePath, pointer string) {
	if instancePath == "" {
		return
	}
	a.unresolved = append(a.unresolved, unresolvedPosition{
		instancePath: instancePath,
		pointer:      pointer,
	})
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
// on their own, by checking the whole document and keeping only what the
// check says happened at one of them.
//
// Checking the whole document is the only way to reach these positions at
// all: their references resolve against the document and against nothing
// smaller. Keeping only the failures beneath a recorded position is what
// stops that check from reporting a second time on everything the walk
// already covered, and it cannot report a first time on anything the walk
// covered under a recorded position either — a position that could not be
// stood up was not descended into, so its whole subtree is the walk's blind
// spot and none of it is checked twice.
//
// A schema library stops at the first failure it finds, so one check names
// one position. The check is therefore repeated: each failure is attributed
// to the first recorded position whose location the chain reaches, and the
// next check runs on a copy of the document with that position's value
// removed, until the document passes, a failure lies at no recorded position,
// or every position has been named. The findings are appended in position
// order, so which position the library happened to reach first does not
// show in the report. A failure that removing a value brings about at the
// value's parent, such as a required property now absent, lies at no
// recorded position and ends the repetition, so a position violated only
// behind such a failure is not named.
//
// The failure is reported at the position the location chain reached, which
// is as deep as the chain goes before the reference moved it — the position
// itself where the reference sits at the position, deeper where it sits
// below one.
func (a *googleAdapter) checkUnresolvedPositions(instance any, rpt *Report) {
	if len(a.unresolved) == 0 {
		return
	}
	document, ok := a.subResolved[""]
	if !ok {
		return
	}

	found := make([]*Finding, len(a.unresolved))
	remaining := instance
repeat:
	for range a.unresolved {
		err := document.Validate(remaining)
		if err == nil {
			break
		}
		locations := schemaLocations(err)
		for i, position := range a.unresolved {
			if found[i] != nil {
				continue
			}
			deepest := locationBeforeMove(locations, position.pointer)
			if deepest == "" {
				continue
			}
			// Nothing inside such a position was built, so a declaration of
			// sensitivity there is read off the failure's own location chain.
			finding := a.libraryFinding(err, document, remaining,
				instancePathFromPointer(deepest), a.subDefinition[position.instancePath])
			found[i] = &finding
			without, removed := withoutValueAt(remaining, position.instancePath)
			if !removed {
				break repeat
			}
			remaining = without
			continue repeat
		}
		break
	}
	for _, finding := range found {
		if finding != nil {
			rpt.append(*finding)
		}
	}
}

// withoutValueAt returns a copy of instance with the value at the
// dot-delimited path removed, sharing everything off that path with the
// original, which is left unaltered. It reports false, returning instance
// itself, where the path does not name a present value of an object.
func withoutValueAt(instance any, path string) (any, bool) {
	object, ok := instance.(map[string]any)
	if !ok {
		return instance, false
	}
	head, rest, nested := strings.Cut(path, ".")
	value, present := object[head]
	if !present {
		return instance, false
	}
	copied := make(map[string]any, len(object))
	for key, v := range object {
		copied[key] = v
	}
	if !nested {
		delete(copied, head)
		return copied, true
	}
	inner, removed := withoutValueAt(value, rest)
	if !removed {
		return instance, false
	}
	copied[head] = inner
	return copied, true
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
// in the schema document, so that whichever of them a failure is attributed
// to does not depend on the order the construction sweep happened to visit
// them in.
func (a *googleAdapter) sortUnresolvedPositions() {
	sort.Slice(a.unresolved, func(i, j int) bool {
		return a.unresolved[i].pointer < a.unresolved[j].pointer
	})
}
