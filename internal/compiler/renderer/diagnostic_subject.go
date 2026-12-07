// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"fmt"

	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// diagnosticSubject is what one render's diagnostics tell the author they are
// about. A render is one of three things: a component's own Recipe (named by the
// component's instance id), a Feature attached to a component (that component,
// plus the attachment's instance name the author wrote under it), or a Feature
// attached to a boundary (no component; the attachment's instance name and the
// boundary path the author wrote it under).
//
// Every diagnostic that names its render reads it through this value, so the
// three spellings are chosen in one place. The dispatch identity a boundary-scope
// render travels under inside the compiler ([boundaryFRNodeID]) is never one of
// them: it is a marker the compiler's own routing keys on, not a name the author
// typed.
type diagnosticSubject struct {
	nodeID   string
	instance string
	boundary *boundaryFRKey
}

// nodeSubject is the subject of a component's own render.
func nodeSubject(nodeID string) diagnosticSubject {
	return diagnosticSubject{nodeID: nodeID}
}

// componentAttachmentSubject is the subject of a Feature attached to a component:
// the component's id, and the instance name the attachment was written under.
func componentAttachmentSubject(nodeID, instance string) diagnosticSubject {
	return diagnosticSubject{nodeID: nodeID, instance: instance}
}

// boundaryAttachmentSubject is the subject of a Feature attached to a boundary.
func boundaryAttachmentSubject(key boundaryFRKey) diagnosticSubject {
	return diagnosticSubject{boundary: &key}
}

// boundaryAttachmentDisplay is the one home for how a boundary-scope attachment is
// named to a reader: the two coordinates the author wrote, the instance name and
// the boundary path. Together they are unique per attachment, which is why the
// dispatch marker carries both parts too. A path-less (top-level) boundary is
// named without one rather than by an empty string.
func boundaryAttachmentDisplay(key boundaryFRKey) string {
	if key.BoundaryPath == "" {
		return fmt.Sprintf("attachment %q at the top-level boundary", key.FRInstance)
	}
	return fmt.Sprintf("attachment %q at boundary %q", key.FRInstance, key.BoundaryPath)
}

// phrase names the render as the subject of a sentence: `node "<id>"` for a
// component, the attachment's own coordinates for a boundary-scope attachment.
func (s diagnosticSubject) phrase() string {
	if s.boundary != nil {
		return boundaryAttachmentDisplay(*s.boundary)
	}
	return fmt.Sprintf("node %q", s.nodeID)
}

// attachment names the attachment this render is, or "" when it is a component's
// own render and no attachment is involved.
func (s diagnosticSubject) attachment() string {
	switch {
	case s.boundary != nil:
		return boundaryAttachmentDisplay(*s.boundary)
	case s.instance != "":
		return fmt.Sprintf("attachment %q", s.instance)
	}
	return ""
}

// sourceLocation places an error: the component's instance, or the boundary the
// attachment is written under.
func (s diagnosticSubject) sourceLocation() cerrors.SourceLocation {
	if s.boundary != nil {
		return cerrors.SourceLocation{File: s.boundary.BoundaryPath}
	}
	return cerrors.SourceLocation{Instance: s.nodeID}
}

// advisoryLocation places an advisory. A boundary-scope attachment has no node, so
// its advisory carries the provider alone and the attachment is named in the text
// (see [diagnosticSubject.attribute]).
func (s diagnosticSubject) advisoryLocation(providerName string) *DiagnosticLocation {
	if s.boundary != nil {
		return &DiagnosticLocation{Kind: providerName}
	}
	return &DiagnosticLocation{Instance: s.nodeID, Kind: providerName}
}

// attribute leads a boundary-scope advisory's text with the attachment it is about,
// because its location names no node for a display to lead with. A component's
// advisory is returned unchanged: its location already names the node.
func (s diagnosticSubject) attribute(d Diagnostic) Diagnostic {
	if s.boundary != nil {
		d.Message = boundaryAttachmentDisplay(*s.boundary) + ": " + d.Message
	}
	return d
}
