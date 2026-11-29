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
}

// NewAggregate presents the Aggregate a reader is holding: the file it was read
// from, and the keys read out of that document.
func NewAggregate(path string, a *types.Aggregate) Aggregate {
	return Aggregate{
		path:          path,
		parameterKeys: authoredKeys(&a.Spec.Parameters),
		exportedNames: authoredKeys(&a.Spec.ExportedComponents),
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

// RawAggregateText is not presented here; see [Aggregate].
func (v Aggregate) RawAggregateText(string) []byte {
	refuseUnpresented("Aggregate", "RawAggregateText",
		"the keys an Aggregate's document writes into its parameters and exportedComponents maps")
	return nil
}

// The compiler holds the type to the contract: an Aggregate fact added to the
// registry stops this type compiling until it either presents the fact or
// refuses it.
var (
	_ constraint.DocumentView           = Aggregate{}
	_ constraint.AggregateDocumentFacts = Aggregate{}
)
