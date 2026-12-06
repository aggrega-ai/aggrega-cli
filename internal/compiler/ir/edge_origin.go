// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package ir

import (
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/topology"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// edgeOriginFeature returns the Feature type the graph records as an edge's
// origin: for an edge an attachment drew, the type that attachment carries on
// the edge's source once every entry written for it has merged; for a
// component's own edge, none.
//
// The composition records the type the drawing entry itself names, and that
// entry may name none: a Release entry for one component may leave the type out
// to configure the attachment of the same name the Aggregate declares, and the
// dependency block it adds draws its edge all the same. The merged attachment is
// the one record of the type such an entry inherits, so it is read here rather
// than inferred again from the documents. Every reader of the graph's edge then
// meets the Feature its socket is declared on — the socket declaration recorded
// below, the selector and slot rules over the finished graph, the render
// context, a boundary-scope realization's lookup — whether or not the drawing
// entry named it. Every non-empty type written for one attachment is the same
// type, because the merge refuses two, so an entry naming its type records it
// unchanged.
//
// An attachment no entry gives a type has none to carry, and the edge keeps the
// empty type its entry wrote: the attachment's name still marks the edge as one
// an attachment drew, and the attachment is refused by name when recipes
// resolve.
func edgeOriginFeature(merged types.OrderedMap[types.OrderedMap[types.IRFeatureEntry]], e topology.NormalizedEdge) string {
	if e.OriginFeatureInstance == "" {
		return e.OriginFeature
	}
	attachments, ok := merged.Get(e.Source)
	if !ok {
		return e.OriginFeature
	}
	attachment, ok := attachments.Get(e.OriginFeatureInstance)
	if !ok || attachment.Type == "" {
		return e.OriginFeature
	}
	return attachment.Type
}
