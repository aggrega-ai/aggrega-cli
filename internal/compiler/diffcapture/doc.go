// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// Package diffcapture records what one build computed, section by section, so
// a model of the compiler's core can be compared with it: the attachments each
// component held before annotation-driven expansion ran; the Aggregate
// documents flattening read and the composition it built from them; the
// components and connections the composition read, and the edges it drew; the
// graph's nodes, with each node's identity, and its edges; the boundary path
// each node is placed under; the Release's
// boundary tree, the annotation side table and each Feature type's declared
// defaults, as every node's attachment cascade reads them, and each node's
// cascade itself: the contributions it merged, in its order, and the
// attachments it built; every node's provides; the inject pipe after each
// source delivered into it; the connection view; the cross-boundary
// placeholder stamp; and where every output file came from.
//
// The recording compiles to nothing without the verification build tag. Without
// it [Enabled] is a false constant and every hook has an empty body, so each
// call site, written as if diffcapture.Enabled { … }, is removed by the
// compiler together with the conversion it guards, and the shipped binary
// carries no recording path.
//
// A record holds every value unredacted, declared-sensitive ones included, and
// it is never written by any command: it lives in memory, in the sink a caller
// places on the build's context, until that caller reads it.
//
// A record encodes as one JSON object. Every ordered map is written as an array
// of [key, value] pairs in its own order, because a JSON object does not carry
// the order of its members to every reader. A section the build did not reach is
// absent, and an empty one is written as an empty array, so the two stay apart.
package diffcapture
