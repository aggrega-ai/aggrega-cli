// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package documentview

import (
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// Aggregate presents one authored Aggregate as it arrives, before parameter
// interpolation: the keys its document writes into its maps of names. It is the
// presentation the document envelope's gate reads.
//
// The Aggregate's text as authored is the resolver's to present, beside the
// interpolation that consumes it, and this presentation refuses it at the point
// a check reads it.
type Aggregate struct {
	// AggregateDocumentBase supplies the document-stage facts an Aggregate does
	// not carry.
	constraint.AggregateDocumentBase

	// path is the workspace-relative file the document was read from.
	path string

	// parameterKeys and exportedNames are the keys the document's parameters
	// and exportedComponents maps write, each in author order.
	parameterKeys []string
	exportedNames []string

	// importKeyBlocks are the per-instance blocks the document writes `$import`
	// into, in the order [aggregateInstanceImportKeyBlocks] reads them.
	importKeyBlocks []string
}

// NewAggregate presents the Aggregate a reader is holding: the file it was read
// from, and the keys read out of that document.
func NewAggregate(path string, a *types.Aggregate) Aggregate {
	return Aggregate{
		path:          path,
		parameterKeys: authoredKeys(&a.Spec.Parameters),
		exportedNames: authoredKeys(&a.Spec.ExportedComponents),

		importKeyBlocks: aggregateInstanceImportKeyBlocks(&a.Spec),
	}
}

// DeclaredParameterKeys returns the parameter names the presented Aggregate's
// contract declares, in author order.
func (v Aggregate) DeclaredParameterKeys(document string) []string {
	refuseOtherPath("Aggregate", "DeclaredParameterKeys", document, v.path)
	return v.parameterKeys
}

// AggregateExportedComponentNames returns the public names the presented
// Aggregate's exportedComponents map declares, in author order.
func (v Aggregate) AggregateExportedComponentNames(document string) []string {
	refuseOtherPath("Aggregate", "AggregateExportedComponentNames", document, v.path)
	return v.exportedNames
}

// AggregateInstanceImportKeyBlocks returns the per-instance blocks the presented
// Aggregate writes `$import` into at their root, each named by its path beneath
// `spec`.
func (v Aggregate) AggregateInstanceImportKeyBlocks(document string) []string {
	refuseOtherPath("Aggregate", "AggregateInstanceImportKeyBlocks", document, v.path)
	return v.importKeyBlocks
}

// RawAggregateText is not presented here; see [Aggregate].
func (v Aggregate) RawAggregateText(string) []byte {
	refuseUnpresented("Aggregate", "RawAggregateText",
		"the keys an Aggregate's document writes into its parameters and exportedComponents maps, "+
			"and the per-instance blocks it writes `$import` into")
	return nil
}

// The compiler holds the type to the contract: an Aggregate fact added to the
// registry stops this type compiling until it either presents the fact or
// refuses it.
var (
	_ constraint.DocumentView           = Aggregate{}
	_ constraint.AggregateDocumentFacts = Aggregate{}
)
