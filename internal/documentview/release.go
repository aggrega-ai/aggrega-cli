// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package documentview

import (
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// Release presents one authored Release as it arrives, before anything folds the
// chain it extends: the per-instance blocks its document writes `$import` into.
// It is the presentation the document envelope's gate reads.
//
// The Release's other document facts — the shape of its extends chain and the
// placements its boundaries make — are read off what a resolve produced, by the
// presentations built beside that resolve, and this one refuses each at the point
// a check reads it rather than answering it empty.
type Release struct {
	// ReleaseDocumentBase supplies the document-stage facts a Release does not
	// carry.
	constraint.ReleaseDocumentBase

	// path is the workspace-relative file the document was read from.
	path string

	// importKeyBlocks are the per-instance blocks the document writes `$import`
	// into, in the order [releaseInstanceImportKeyBlocks] reads them.
	importKeyBlocks []string
}

// releaseCarries names what Release presents, for the refusal of what it does not.
const releaseCarries = "the per-instance blocks a Release's document writes `$import` into"

// NewRelease presents the Release a reader is holding: the file it was read from,
// and the blocks read out of that document.
func NewRelease(path string, r *types.Release) Release {
	return Release{
		path:            path,
		importKeyBlocks: releaseInstanceImportKeyBlocks(&r.Spec),
	}
}

// ReleaseInstanceImportKeyBlocks returns the per-instance blocks the presented
// Release writes `$import` into at their root, each named by its path beneath
// `spec`.
func (v Release) ReleaseInstanceImportKeyBlocks(document string) []string {
	refuseOtherPath("Release", "ReleaseInstanceImportKeyBlocks", document, v.path)
	return v.importKeyBlocks
}

// ReleaseExtendsChainCycleEdge is not presented here; see [Release].
func (v Release) ReleaseExtendsChainCycleEdge(string) (constraint.ExtendsChainCycleEdge, bool) {
	refuseUnpresented("Release", "ReleaseExtendsChainCycleEdge", releaseCarries)
	return constraint.ExtendsChainCycleEdge{}, false
}

// ReleaseExtendsChainLength is not presented here; see [Release].
func (v Release) ReleaseExtendsChainLength(string) (int, bool) {
	refuseUnpresented("Release", "ReleaseExtendsChainLength", releaseCarries)
	return 0, false
}

// ReleaseExtendsChainBoundariesDeclaredBy is not presented here; see [Release].
func (v Release) ReleaseExtendsChainBoundariesDeclaredBy(string) (string, bool) {
	refuseUnpresented("Release", "ReleaseExtendsChainBoundariesDeclaredBy", releaseCarries)
	return "", false
}

// ReleaseExtendsChainComponentsDeclaredBy is not presented here; see [Release].
func (v Release) ReleaseExtendsChainComponentsDeclaredBy(string) (string, bool) {
	refuseUnpresented("Release", "ReleaseExtendsChainComponentsDeclaredBy", releaseCarries)
	return "", false
}

// ReleaseExtendsChainInheritedLiteralDirectories is not presented here; see
// [Release].
func (v Release) ReleaseExtendsChainInheritedLiteralDirectories(string) []string {
	refuseUnpresented("Release", "ReleaseExtendsChainInheritedLiteralDirectories", releaseCarries)
	return nil
}

// ReleaseBoundaryPlacements is not presented here; see [Release].
func (v Release) ReleaseBoundaryPlacements() []constraint.BoundaryPlacement {
	refuseUnpresented("Release", "ReleaseBoundaryPlacements", releaseCarries)
	return nil
}

// The compiler holds the type to the contract: a Release fact added to the
// registry stops this type compiling until it either presents the fact or
// refuses it.
var (
	_ constraint.DocumentView         = Release{}
	_ constraint.ReleaseDocumentFacts = Release{}
)
