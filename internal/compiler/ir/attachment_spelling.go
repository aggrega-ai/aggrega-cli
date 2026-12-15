// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package ir

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// writtenSpelling is the first spelling an attachment's pillar was written a
// leaf under, with the block it was written in.
type writtenSpelling struct {
	segments []string
	block    constraint.AttachmentSite
}

// spellingKey addresses a leaf of one attachment's pillar by its segments joined
// on ".", which is how the provenance maps and every reader that splits a leaf
// path name it, so two spellings of one leaf share a key here exactly as they
// would share one there.
func spellingKey(instance, pillar string, segments []string) scopeKey {
	return scopeKey{instance: instance, pillar: pillar, path: strings.Join(segments, ".")}
}

// admitSpellings records every leaf a contribution writes to an attachment's
// pillars, and halts under [ErrAttachmentLeafSpelledTwoWays] when one is spelled
// differently from a leaf the attachment was already written, in this
// contribution or an earlier one. Every leaf written counts, including one a
// later contribution replaces, because what the check refuses is two spellings
// of one provenance key and not two values held at once. It is a lookup by key,
// never an iteration, so it has no bearing on output order.
func (r *featureResult) admitSpellings(
	nodeID, instance string,
	block constraint.AttachmentSite,
	values, infra types.OrderedMap[any],
) error {
	if r.spellings == nil {
		r.spellings = map[scopeKey]writtenSpelling{}
	}
	for _, p := range []struct {
		pillar string
		tree   types.OrderedMap[any]
	}{{types.PillarValues, values}, {types.PillarInfra, infra}} {
		for _, leaf := range types.FlattenLeafSegments(p.tree) {
			key := spellingKey(instance, p.pillar, leaf.Segments)
			prior, seen := r.spellings[key]
			if !seen {
				r.spellings[key] = writtenSpelling{segments: leaf.Segments, block: block}
				continue
			}
			if slices.Equal(prior.segments, leaf.Segments) {
				continue
			}
			return leafSpelledTwoWays(nodeID, instance, p.pillar,
				describeSpelling(prior.segments)+" written in "+describeBlock(prior.block),
				describeSpelling(leaf.Segments)+" written in "+describeBlock(block))
		}
	}
	return nil
}

// admitDefaultSpellings halts under [ErrAttachmentLeafSpelledTwoWays] when a
// default the attachment's Feature declares in a pillar sits at a path spelled
// differently from a leaf written to the attachment there. The declared default
// and the written leaf would otherwise both be carried under the one key.
func (r *featureResult) admitDefaultSpellings(nodeID, instance, pillar string, defaults types.OrderedMap[any]) error {
	for _, leaf := range types.FlattenLeafSegments(defaults) {
		prior, seen := r.spellings[spellingKey(instance, pillar, leaf.Segments)]
		if !seen || slices.Equal(prior.segments, leaf.Segments) {
			continue
		}
		return leafSpelledTwoWays(nodeID, instance, pillar,
			describeSpelling(prior.segments)+" written in "+describeBlock(prior.block),
			describeSpelling(leaf.Segments)+" declared by the defaults of the attachment's Feature")
	}
	return nil
}

func leafSpelledTwoWays(nodeID, instance, pillar, first, second string) error {
	category := cerrors.DeveloperError
	if pillar == types.PillarInfra {
		category = cerrors.OpsError
	}
	return cerrors.Raise(errAttachmentLeafSpelledTwoWays, category, cerrors.SourceLocation{Instance: nodeID},
		cerrors.ComposeMessage(errAttachmentLeafSpelledTwoWays, []string{
			fmt.Sprintf("node %q", nodeID),
			fmt.Sprintf("attachment %q", instance),
			"pillar " + pillar,
			first,
			second,
		}, "write the key the same way in every block that configures this attachment"))
}

// describeSpelling names a leaf path by how its keys were written: one key, which
// may hold a dot, or a nested path of keys.
func describeSpelling(segments []string) string {
	quoted := make([]string, len(segments))
	for i, s := range segments {
		quoted[i] = strconv.Quote(s)
	}
	if len(segments) == 1 {
		return "the key " + quoted[0]
	}
	return "the nested path " + strings.Join(quoted, " > ")
}

// describeBlock names the block by the locator the rules over the attachment are
// positioned by, which is the block the author edits.
func describeBlock(site constraint.AttachmentSite) string {
	if locator := site.Locator(); locator != "" {
		return "the block at " + locator
	}
	return "a block the build read the attachment from"
}
