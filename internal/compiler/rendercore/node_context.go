// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package rendercore

// NodeContextFromInput rebuilds the node render context a provider guest reads
// from the render input the host handed it. It is the inverse of
// [NodeProjection]: every field the projection carries from the context comes
// back into the field it was read from, and the omits, the workload's
// sensitivity marking, the platform annotations and the indentation width come
// from the parts of the input that carry them.
//
// The projection fields it does not rebuild are derived or travel elsewhere:
// SensitiveRenderedKeys is derived from the declared sensitivity and the values,
// so it is read from the projection and never rebuilt into a context, and Values
// travels on the render input itself. A guest that reads fewer fields than this
// returns ignores the rest.
func NodeContextFromInput(in RenderNodeInput) NodeRenderContext {
	return NodeRenderContext{
		NodeID:            in.Node.ID,
		Attachments:       in.Node.Features,
		Omits:             ResolvedOmitsOf(in.Omits),
		SensitiveValues:   in.Node.SensitiveValues,
		ValuesMapped:      in.Node.ValuesMapped,
		SensitiveWorkload: in.WorkloadProjection != nil && in.WorkloadProjection.SensitiveWorkload,
		Annotations:       WellKnownAnnotationSet(in.Context.Annotations),
		BoundaryPath:      in.Node.BoundaryPath,
		SyncWave:          in.Node.SyncWave,
		RecipeName:        in.Node.RecipeName,
		RecipeVersion:     in.Node.RecipeVersion,
		LabelComponentID:  in.Node.LabelComponentID,
		DerivedNameBasis:  in.Node.DerivedNameBasis,
		OutputLabels:      in.Node.OutputLabels,
		ProviderName:      in.Node.Provenance.ProviderName,
		ProviderVersion:   in.Node.Provenance.ProviderVersion,
		Provenance: ProvenanceContext{
			CompilerVersion: in.Node.Provenance.CompilerVersion,
			AggregateName:   in.Node.Provenance.AggregateName,
			Environment:     in.Node.Provenance.Environment,
		},
		YAMLIndent: in.Context.YAMLIndent,
	}
}
