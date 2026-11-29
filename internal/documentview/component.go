// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package documentview

import (
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// Component presents one authored Component as it arrives, before anything
// resolves the chain it extends: the keys its own document writes into its maps
// of names. It is the presentation the document envelope's gate reads.
//
// The Component's other facts — the assertions declared across its chain, the
// shape of that chain, its schema block's keys and its selectors — are read off
// what a resolve produced, by the presentation built beside that resolve, and
// this one refuses each at the point a check reads it rather than answering it
// empty.
type Component struct {
	// ComponentDocumentBase supplies the document-stage facts a Component does
	// not carry.
	constraint.ComponentDocumentBase

	// path is the workspace-relative file the document was read from.
	path string

	// assertionNames and slotNames are the keys the document's own assertions
	// and featuresSchema maps write, each in author order.
	assertionNames []string
	slotNames      []string
}

// componentCarries names what Component presents, for the refusal of what it
// does not.
const componentCarries = "the keys a Component's own document writes into its assertions and featuresSchema maps"

// NewComponent presents the Component a reader is holding: the file it was read
// from, and the keys read out of that document.
func NewComponent(path string, c *types.Component) Component {
	return Component{
		path:           path,
		assertionNames: authoredKeys(&c.Spec.Assertions),
		slotNames:      authoredKeys(&c.Spec.FeaturesSchema),
	}
}

// ComponentAssertionNames returns the assertion names the presented Component's
// own document declares, in author order.
func (v Component) ComponentAssertionNames(document string) []string {
	refuseOtherPath("Component", "ComponentAssertionNames", document, v.path)
	return v.assertionNames
}

// ComponentAttachmentSlotNames returns the attachment slots the presented
// Component's own featuresSchema map declares, in author order.
func (v Component) ComponentAttachmentSlotNames(document string) []string {
	refuseOtherPath("Component", "ComponentAttachmentSlotNames", document, v.path)
	return v.slotNames
}

// EntityAssertionNameSet is not presented here; see [Component].
func (v Component) EntityAssertionNameSet(string) []string {
	refuseUnpresented("Component", "EntityAssertionNameSet", componentCarries)
	return nil
}

// EntityAssertionDeclaringEntity is not presented here; see [Component].
func (v Component) EntityAssertionDeclaringEntity(string, string) (string, bool) {
	refuseUnpresented("Component", "EntityAssertionDeclaringEntity", componentCarries)
	return "", false
}

// ComponentSchemaPillarKeys is not presented here; see [Component].
func (v Component) ComponentSchemaPillarKeys(string) []string {
	refuseUnpresented("Component", "ComponentSchemaPillarKeys", componentCarries)
	return nil
}

// ComponentSocketSelectors is not presented here; see [Component].
func (v Component) ComponentSocketSelectors(string) []constraint.DeclaredSelector {
	refuseUnpresented("Component", "ComponentSocketSelectors", componentCarries)
	return nil
}

// ComponentSlotSelectors is not presented here; see [Component].
func (v Component) ComponentSlotSelectors(string) []constraint.DeclaredSelector {
	refuseUnpresented("Component", "ComponentSlotSelectors", componentCarries)
	return nil
}

// ComponentExtendsChainCycleEdge is not presented here; see [Component].
func (v Component) ComponentExtendsChainCycleEdge(string) (constraint.ExtendsChainCycleEdge, bool) {
	refuseUnpresented("Component", "ComponentExtendsChainCycleEdge", componentCarries)
	return constraint.ExtendsChainCycleEdge{}, false
}

// ComponentExtendsChainLength is not presented here; see [Component].
func (v Component) ComponentExtendsChainLength(string) (int, bool) {
	refuseUnpresented("Component", "ComponentExtendsChainLength", componentCarries)
	return 0, false
}

// The compiler holds the type to the contract: a Component fact added to the
// registry stops this type compiling until it either presents the fact or
// refuses it.
var (
	_ constraint.DocumentView           = Component{}
	_ constraint.ComponentDocumentFacts = Component{}
)
