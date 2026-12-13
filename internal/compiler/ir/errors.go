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
