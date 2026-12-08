// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	"errors"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// ValidateAuthoredAnnotations asks the rules over every annotation entry either
// authoring document declares, and refuses the build when any of them names a
// subkey its binding does not route, writes a bare value its binding does not
// route to exactly one path, routes through a pillar its own document may not use,
// or carries a value the Feature its binding targets does not admit.
//
// It presents the documents and names each rule rather than walking the
// annotations itself: the rules are declared in this package as constraints, so
// where they run follows from the facts they read, and the provenance their
// findings carry is supplied by the framework rather than assembled here.
//
// It is asked after the rule over the Manifest's bindings and before the stages
// that read what expansion wrote. Expansion consumes the entry: a value the
// target Feature refuses would be written into the synthetic attachment's pillar
// and reported downstream against a block no author wrote, and a value routed to
// the other side's pillar would simply be dropped, leaving an author who wrote
// something with no sign that nothing was done with it. Asking this rule is what
// keeps each finding on the line the author typed; whether it runs just before or
// just after expansion itself does not change what is reported.
//
// It runs the rules once per authoring document rather than once over both, and
// the split is attribution rather than scope. A finding is reported against the
// document its entry was written in, so an operator is sent to the Release
// they wrote and a developer to the Aggregate — and the passes together reach
// every entry exactly once, because each entry belongs to one document.
//
// The Release is split once more, by who put the entry there. An annotation a
// governance plugin injected sits on the Release component exactly as an
// authored one does, so the rules judge it the same way; but its finding would
// otherwise point the operator at a Release key nobody wrote. So the entries each
// plugin injected are asked about in a pass of their own, and every finding that
// pass raises names the plugin and the role it is attached at, in the words an
// expansion refusal over the same annotation uses. One split serves every rule
// asked here, so no rule carries the attribution itself.
//
// It reports EVERY offending entry rather than the first, which is the
// framework's accumulation and not a property of how this is written: each rule
// is invoked once per entry and what each invocation raised is collected, so an
// author fixing several sees them all in one build.
//
// Unlike the binding-target rule beside it, it does NOT return early on a build
// resolving against no catalog. Two of its rules read no contract at all — the
// routing comes from the binding and the side from the document — so returning
// early would lose findings that are fully decidable without a catalog. The rule
// that does read a contract ends on its own where the contract cannot be read.
//
// The findings are joined, so a caller matching the refusal by identity keeps
// matching however many entries offended.
//
// cancelled is the signal both walks read once per entry: a caller that has given
// up on this build stops paying for the rest of it, and a walk that stops hands
// back nothing rather than a partial set that would read as documents satisfying
// rules nobody asked.
func ValidateAuthoredAnnotations(
	cancelled constraint.Cancellation,
	result *ResolveResult,
	catalogLookup CatalogLookup,
) error {
	if result == nil || result.Manifest == nil {
		return nil
	}
	inner := newNormalizedView(
		normalizedAggregateOf(result), result.Release, catalogLookup, result.Parameters)
	presented := newManifestNormalizedView(
		manifestDocumentOf(result), result.Manifest, inner, catalogLookup)

	var findings []*ResolverError
	collect := func(entity, injectedBy string, objections []constraint.Objection, err error) error {
		if err != nil {
			return err
		}
		found := FindingsFromObjections(objections, entity)
		if injectedBy != "" {
			for _, f := range found {
				f.Message += ", " + injectionAttribution(injectedBy)
			}
		}
		findings = append(findings, found...)
		return nil
	}
	facts := constraint.NormalizedView(presented)
	injectedBy := func(entry constraint.AuthoredAnnotationInstance) string {
		return annotationInjectedBy(result, entry)
	}
	for _, side := range authoredAnnotationGroups(result, inner.annotations, injectedBy) {
		entries := annotationsWrittenIn{
			document:   side.document,
			entries:    inner.annotations,
			injectedBy: side.injectedBy,
			injector:   injectedBy,
		}
		// The entity is bound ahead of the calls rather than passed beside each,
		// because a traversal returns two values and Go spreads a two-valued call
		// only into a call taking exactly those two. Binding it is what lets each
		// call below name its rule as a literal argument — a constraint of the
		// framework rather than a style, since a call written any other way makes
		// the rule it invokes underivable and leaves it indistinguishable from a
		// rule nothing invokes at all.
		rule := func(objections []constraint.Objection, err error) error {
			return collect(side.entity, side.injectedBy, objections, err)
		}
		// The routing rule and the side rule declare the narrower view, because their
		// predicates read only what a presented document carries. A later
		// presentation contains an earlier one, so the same value serves every call
		// and the narrowing is a statement about where a rule COULD run rather than a
		// second presentation.
		if err := rule(constraint.RunOnAuthoredAnnotations(
			cancelled, entries, constraint.DocumentView(presented),
			annotationSubkeyIsRoutedByItsBinding)); err != nil {
			return err
		}
		// The bare-value routing rule reads the value as written, which the
		// normalized presentation carries, so it is asked against that view.
		if err := rule(constraint.RunOnAuthoredAnnotations(
			cancelled, entries, facts,
			annotationBareValueRoutesThroughOnePath)); err != nil {
			return err
		}
		if err := rule(constraint.RunOnAuthoredAnnotations(
			cancelled, entries, constraint.DocumentView(presented),
			annotationRoutesThroughItsAuthoringSidesPillar)); err != nil {
			return err
		}
		if err := rule(constraint.RunOnAuthoredAnnotations(
			cancelled, entries, facts,
			annotationSubkeyConformsToTheTargetFeature)); err != nil {
			return err
		}
	}

	if len(findings) == 0 {
		return nil
	}
	joined := make([]error, 0, len(findings))
	for _, f := range findings {
		joined = append(joined, f)
	}
	return errors.Join(joined...)
}

// annotationsWrittenIn narrows the presentation's annotation axis to the entries
// one authoring document declares — and, within the Release, to the entries one
// governance plugin injected or to those nobody injected — preserving the order
// they were recorded in.
//
// It is a narrowing of one recorded set rather than a second reading of the
// documents, which is what keeps the coordinate a rule is invoked for and the
// value it then reads coming from one walk. The narrowing exists so a finding can
// be attributed to whoever put its entry there: the conversion at this boundary
// names one document, and at most one injecting plugin, for a whole set of
// objections, and a rule spanning both would otherwise send half its readers to a
// file they did not write in or name a plugin that injected nothing.
type annotationsWrittenIn struct {
	document string
	entries  []constraint.AuthoredAnnotationInstance

	// injectedBy is the plugin whose injected entries this narrowing keeps, or
	// the empty string for the entries no plugin injected.
	injectedBy string

	// injector answers which plugin injected an entry, the empty string for one
	// an author wrote.
	injector func(constraint.AuthoredAnnotationInstance) string
}

// AuthoredAnnotations returns the entries the narrowing keeps, in the order the
// presentation recorded them.
func (a annotationsWrittenIn) AuthoredAnnotations() []constraint.AuthoredAnnotationInstance {
	var out []constraint.AuthoredAnnotationInstance
	for _, entry := range a.entries {
		if entry.Document != a.document {
			continue
		}
		if a.injector != nil && a.injector(entry) != a.injectedBy {
			continue
		}
		out = append(out, entry)
	}
	return out
}

// authoredAnnotationGroup is one set of entries the rules are asked over and
// whose findings are reported together: the document they sit in, the entity a
// finding names, and the plugin that injected them, empty for authored entries.
type authoredAnnotationGroup struct {
	document   string
	entity     string
	injectedBy string
}

// authoredAnnotationGroups returns the groups the rules are asked over, in the
// order their findings are reported: the Release's authored entries, then the
// Release entries each governance plugin injected — one group per plugin, in the
// order the presentation first meets one of its entries — then the Aggregate's.
//
// An injection lands only on a Release component, so the Aggregate is never
// split. Every group is listed whether or not it holds entries, except a plugin
// group, which exists only because an entry named it.
func authoredAnnotationGroups(
	result *ResolveResult,
	entries []constraint.AuthoredAnnotationInstance,
	injectedBy func(constraint.AuthoredAnnotationInstance) string,
) []authoredAnnotationGroup {
	release := releaseDocumentName(result.Release)
	groups := []authoredAnnotationGroup{{document: constraint.AuthoringDocumentRelease, entity: release}}
	seen := map[string]bool{}
	for _, entry := range entries {
		plugin := injectedBy(entry)
		if plugin == "" || seen[plugin] {
			continue
		}
		seen[plugin] = true
		groups = append(groups, authoredAnnotationGroup{
			document:   constraint.AuthoringDocumentRelease,
			entity:     release,
			injectedBy: plugin,
		})
	}
	return append(groups, authoredAnnotationGroup{
		document: constraint.AuthoringDocumentAggregate,
		entity:   aggregateDocumentName(result.Aggregate),
	})
}

// annotationInjectedBy returns the governance plugin that injected the value of
// one presented annotation entry, read from the provenance the injecting role
// recorded, or the empty string for an entry an author wrote.
//
// Only a Release entry written on a component the boundary names directly can
// have been injected: an injection names a boundary and a component the boundary
// itself declares, and lands on that component's own annotations. The provenance
// is keyed by the path the injection named, which spells every boundary by its
// name; the presentation spells the boundary the compiler synthesizes to hold the
// Release's top-level components by no name at all, since the author wrote none,
// so for an entry there the synthesized boundary's own name is what the key
// carries. That boundary holds components and no boundaries, so the translation
// is needed at the top level only.
func annotationInjectedBy(result *ResolveResult, entry constraint.AuthoredAnnotationInstance) string {
	if len(result.AnnotationProvenance) == 0 ||
		entry.Document != constraint.AuthoringDocumentRelease || entry.Site.Component == "" {
		return ""
	}
	path := entry.Site.ScopePath
	if path == "" && result.Release != nil {
		for name, boundary := range result.Release.Spec.Boundaries.All() {
			if boundary.Synthesized {
				path = name
				break
			}
		}
	}
	return result.AnnotationProvenance[AnnotationProvenanceKey(path, entry.Site.Component, entry.Key)].InjectedByPlugin
}

// aggregateDocumentName renders the Aggregate document a finding names. A
// resolve holding none names the kind alone, on the same terms its Release
// counterpart does: nothing it could be asked about exists, so no rule attributed
// to it raises.
func aggregateDocumentName(aggregate *types.Aggregate) string {
	if aggregate == nil {
		return cerrors.EntityLabel("Aggregate", "")
	}
	return cerrors.EntityLabel("Aggregate", aggregate.Metadata.Name)
}
