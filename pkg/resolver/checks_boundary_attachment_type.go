// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	"fmt"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
)

// UntypedAttachmentCause is the clause every refusal of an attachment that names
// no type shares, so the refusal reads the same whichever stage raises it. It
// follows the attachment's quoted name: a Feature is what a feature recipe is
// chosen for, so an attachment naming none has nothing to resolve, and a Manifest
// mapping of its name cannot stand in for the Feature.
const UntypedAttachmentCause = "is attached with no type, so no feature recipe can be chosen for it, whatever the Manifest maps"

// UntypedAttachmentRemedy is the remedy every refusal of an untyped attachment
// opens with; a stage that can say more appends to it.
const UntypedAttachmentRemedy = "name the Feature under the attachment's type"

// MappedRecipeAbsentAdvice is the remedy for a Manifest mapping that names a
// recipe the catalog does not hold, read by the rule that finds it before the
// catalog is consulted and by the lookup that finds it while resolving.
const MappedRecipeAbsentAdvice = "correct the mapping value in the Manifest, or publish the recipe it names"

// boundaryAttachmentNamesItsType reports each attachment a Release boundary
// writes on itself that names no Feature type, whether it leaves the type out or
// writes it empty.
//
// A boundary's own attachment is the only place its Feature can come from: unlike
// a Release entry for one component, which may leave the type out to configure an
// attachment of the same name the Aggregate declares and then carries that type,
// a boundary has no Aggregate attachment to inherit from. One naming none attaches
// nothing a feature recipe can be chosen for.
//
// The finding sits at the attachment, which is the deepest position that exists:
// the type is the key that is missing, so there is no key of its own to name. The
// enclosing boundary is repeated for each level of a nested one, which is the site
// the operator wrote.
//
// A boundary attachment that is absent ends the rule, and so does one that names
// a type; resolution of what the type names is a separate reading.
var boundaryAttachmentNamesItsType = constraint.Check[
	constraint.NormalizedView,
	constraint.BoundaryAttachmentSubject,
]{
	Sentinel: ErrNoRecipeResolved(),
	Severity: constraint.SeverityFatal,
	Run: func(
		v constraint.NormalizedView,
		s constraint.BoundaryAttachmentSubject,
	) []constraint.Objection {
		declaration, written := v.BoundaryAttachmentDeclaration(s.BoundaryPath(), s.AttachmentName())
		if !written || declaration.FeatureType != "" {
			return nil
		}
		return []constraint.Objection{s.RaiseWithAdvice(
			ErrNoRecipeResolved(),
			fmt.Sprintf("feature %q %s: %s.", s.AttachmentName(), UntypedAttachmentCause, UntypedAttachmentRemedy),
			constraint.Uncaptioned(s.AttachmentName()),
		)}
	},
}
