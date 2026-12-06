// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/pipeline"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/topology"
)

// policyConditions is the set of halting conditions that refuse the output an
// attached transform plugin returned, and therefore the set whose diagnostics
// carry the policy category.
//
// Whoever maintains the attached plugin or its policy is who must act: nothing an
// author wrote in an Aggregate or a Release decides these, so neither authoring
// category would route the reader to the right place. Like the trust set, the
// membership is a judgement written at the one boundary that builds the
// envelope, because a category is a property of the occurrence rather than of the
// condition. Each entry is the declaring package's exported accessor, never a
// registered code string.
func policyConditions() []error {
	return []error{
		// An annotation-transform injection naming a coordinate the host never
		// supplied, or carrying a value no annotation takes.
		pipeline.ErrAnnotationInjectionRejected(),
		// An annotation-transform output setting one annotation twice on one
		// component.
		pipeline.ErrAnnotationInjectionDuplicateTarget(),
		// A mutator patch the host refused to apply to the labels-only graph.
		topology.ErrMutatorPatchRejected(),
	}
}
