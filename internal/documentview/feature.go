// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package documentview

import (
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// Feature presents one authored Feature as it arrives, before anything resolves
// the chain it extends: the keys its own document writes into its maps of names.
// It is the Feature's counterpart of [Component], for the reason given there,
// and it refuses the Feature's other facts the same way.
type Feature struct {
	// FeatureDocumentBase supplies the document-stage facts a Feature does not
	// carry.
	constraint.FeatureDocumentBase

	// path is the workspace-relative file the document was read from.
	path string

	// assertionNames and slotNames are the keys the document's own assertions
	// and featuresSchema maps write, each in author order.
	assertionNames []string
	slotNames      []string

	// importKeyTerms are the appliesToAnyOf entries the document writes `$import`
	// into as a key.
	importKeyTerms []string
}

// featureCarries names what Feature presents, for the refusal of what it does
// not.
const featureCarries = "the keys a Feature's own document writes into its assertions and featuresSchema maps, " +
	"and the appliesToAnyOf entries it writes `$import` into"

// NewFeature presents the Feature a reader is holding: the file it was read
// from, and the keys read out of that document.
func NewFeature(path string, f *types.Feature) Feature {
	return Feature{
		path:           path,
		assertionNames: authoredKeys(&f.Spec.Assertions),
		slotNames:      authoredKeys(&f.Spec.FeaturesSchema),
		importKeyTerms: featureSelectorImportKeyTerms(&f.Spec),
	}
}

// FeatureAssertionNames returns the assertion names the presented Feature's own
// document declares, in author order.
func (v Feature) FeatureAssertionNames(document string) []string {
	refuseOtherPath("Feature", "FeatureAssertionNames", document, v.path)
	return v.assertionNames
}

// FeatureAttachmentSlotNames returns the attachment slots the presented
// Feature's own featuresSchema map declares, in author order.
func (v Feature) FeatureAttachmentSlotNames(document string) []string {
	refuseOtherPath("Feature", "FeatureAttachmentSlotNames", document, v.path)
	return v.slotNames
}

// FeatureSelectorImportKeyTerms returns the appliesToAnyOf entries of the
// presented Feature that write `$import` as a key, each named by its path beneath
// `spec`.
func (v Feature) FeatureSelectorImportKeyTerms(document string) []string {
	refuseOtherPath("Feature", "FeatureSelectorImportKeyTerms", document, v.path)
	return v.importKeyTerms
}

// FeatureSchemaPillarKeys is not presented here; see [Feature].
func (v Feature) FeatureSchemaPillarKeys(string) []string {
	refuseUnpresented("Feature", "FeatureSchemaPillarKeys", featureCarries)
	return nil
}

// FeatureSocketSelectors is not presented here; see [Feature].
func (v Feature) FeatureSocketSelectors(string) []constraint.DeclaredSelector {
	refuseUnpresented("Feature", "FeatureSocketSelectors", featureCarries)
	return nil
}

// FeatureSlotSelectors is not presented here; see [Feature].
func (v Feature) FeatureSlotSelectors(string) []constraint.DeclaredSelector {
	refuseUnpresented("Feature", "FeatureSlotSelectors", featureCarries)
	return nil
}

// FeatureExtendsChainCycleEdge is not presented here; see [Feature].
func (v Feature) FeatureExtendsChainCycleEdge(string) (constraint.ExtendsChainCycleEdge, bool) {
	refuseUnpresented("Feature", "FeatureExtendsChainCycleEdge", featureCarries)
	return constraint.ExtendsChainCycleEdge{}, false
}

// FeatureExtendsChainLength is not presented here; see [Feature].
func (v Feature) FeatureExtendsChainLength(string) (int, bool) {
	refuseUnpresented("Feature", "FeatureExtendsChainLength", featureCarries)
	return 0, false
}

// The compiler holds the type to the contract: a Feature fact added to the
// registry stops this type compiling until it either presents the fact or
// refuses it.
var (
	_ constraint.DocumentView         = Feature{}
	_ constraint.FeatureDocumentFacts = Feature{}
)
