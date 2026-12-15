// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package ir

import (
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// ErrFeatureTypeMismatch is the fatal-halt sentinel for the
// same-instance-name / divergent-type check during Step 3 Feature
// normalization. It fires when the same Feature instance name is
// declared on multiple authoring surfaces (Aggregate component-level,
// Aggregate subsystem, Release boundary-wide, Release
// component-specific — the five cascade tiers) with conflicting
// catalog `type` URIs.
//
// The match rule is the precondition that makes the pillar-split
// merge coherent (values from the Aggregate, infra from the
// Release): same instance name across tiers must describe the same
// Feature.
//
// The check fires inside mergeFeature when an existing feature entry
// for instanceName carries a non-empty Type that disagrees with the
// incoming Type. Callers receive a wrapped error naming nodeID,
// instanceName, and both conflicting type URIs.
func ErrFeatureTypeMismatch() error { return errFeatureTypeMismatch }

var errFeatureTypeMismatch = cerrors.Register("feature-type-mismatch", cerrors.Meta{
	ShortCode: "E0013",
	Message:   "feature type mismatch between Aggregate and Release",
	RulePlace: cerrors.RuleOverAuthoredInput(),
})

// ErrPillarValueHasNoEncoding is the fatal-halt sentinel for a node whose values
// or infra payload holds a value the build cannot carry: a number JSON has no
// form for (.nan, .inf, -.inf), or a map with a key that is not text. The graph
// stores each node's pillars as JSON, so such a node would otherwise be built
// with that whole pillar empty and every template reading it would see nothing.
//
// The condition is the encoder's own refusal, raised where each node's merged
// payload (authored values or infra plus the defaults its Component's schema
// declares) is first marshalled. The detail names the node, the pillar and the
// key path of the first value with no JSON form.
func ErrPillarValueHasNoEncoding() error { return errPillarValueHasNoEncoding }

var errPillarValueHasNoEncoding = cerrors.Register("pillar-value-has-no-encoding", cerrors.Meta{
	ShortCode: "E0394",
	Message: "a component's values or infra hold a value the build cannot carry: a non-finite number " +
		"(.nan, .inf, -.inf) or a map with a key that is not text",
	RulePlace: cerrors.RuleNoStageReaches("the encoding of each node's merged payload (authored values or " +
		"infra plus the defaults its Component's schema declares) while the graph is built, before any " +
		"stage holds the payload"),
})

// ErrPillarValueNestsTooDeep is the fatal-halt sentinel for a node whose values
// or infra payload, with the defaults its Component's schema declares, nests
// deeper than the build reads back. Authored documents are held to the same bound
// when they are read, so the reachable source is a schema default. A payload past
// the bound would otherwise reach every template cut off at the deep key, with
// every key after it missing.
//
// It is raised where each node's merged payload is first marshalled, by reading
// the payload back through the reader every consumer uses, so the bound has one
// home. The detail names the node, the pillar and the key path of the first value
// past the bound.
func ErrPillarValueNestsTooDeep() error { return errPillarValueNestsTooDeep }

var errPillarValueNestsTooDeep = cerrors.Register("pillar-value-nests-too-deep", cerrors.Meta{
	ShortCode: "E0395",
	Message: "a component's values or infra, with the defaults its Component's schema declares, nest " +
		"deeper than the build reads (100 levels)",
	RulePlace: cerrors.RuleNoStageReaches("the read-back of each node's merged payload (authored values or " +
		"infra plus the defaults its Component's schema declares) while the graph is built, before any " +
		"stage holds the payload"),
})

// ErrAttachmentLeafSpelledTwoWays is the fatal-halt sentinel for an attachment
// whose configuration writes one leaf both as a key holding a dot and as a
// nested path: `"a.b"` in one block and `a: {b: ...}` in another, or in the same
// block, for the same attachment and pillar. The build keys each leaf's
// provenance, its sensitivity marking and every reader that splits a leaf path
// by the dotted spelling, which is the same for both, so the two leaves would
// share one entry and one of the two blocks would be misreported. A key holding
// a dot alone stays legal and is carried as written; only the double spelling
// halts.
//
// It is raised while the attachment's contributions fold, once for the first leaf
// whose spelling disagrees with one already written, and again after the fold
// for a default its Feature declares that disagrees with a leaf written to the
// attachment. The detail names the node, the attachment, the pillar, and the two
// spellings with the block each was written in, or the Feature's declared
// defaults for the second.
func ErrAttachmentLeafSpelledTwoWays() cerrors.Identity { return errAttachmentLeafSpelledTwoWays }

var errAttachmentLeafSpelledTwoWays = cerrors.Register("attachment-leaf-spelled-two-ways", cerrors.Meta{
	ShortCode: "E0397",
	Message: "an attachment's configuration writes one leaf both as a key holding a dot and as a " +
		"nested path",
	RulePlace: cerrors.RuleNoStageReaches("the fold of each attachment's contributions, and the fill of " +
		"its Feature's declared defaults, while the graph is built, before any stage holds the " +
		"attachment"),
})
