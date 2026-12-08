// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"context"

	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// dispatchWorkloadSynthesis is the synthesis dispatch's nil-safe entry point: a
// nil Workload is not a fault and yields no files, so a node that declares no
// workload: passes straight through. A non-nil Workload is handed to the engine's
// own [Provider.SynthesizeWorkload]; whether this provider may be handed one at
// all was settled before any crossing, by the input-kind gate reading the
// provider's declared contract. Exposed for the orchestrator and for unit tests.
func dispatchWorkloadSynthesis(
	ctx context.Context,
	engine Provider,
	tmplCtx *types.TemplateContext,
	w *types.Workload,
	nodeCtx NodeRenderContext,
) ([]EmittedFile, error) {
	if w == nil {
		return nil, nil
	}
	files, err := engine.SynthesizeWorkload(ctx, tmplCtx, w, nodeCtx)
	if err != nil {
		return nil, cerrors.Wrap(err, cerrors.TranslationError, cerrors.SourceLocation{Instance: nodeCtx.NodeID}, "workload synthesis")
	}
	// Tag every emitted file with the workload origin; synthesizers don't
	// set Origin themselves so this stays a single load-bearing call site.
	for i := range files {
		files[i].Origin = EmitOriginWorkload
	}
	return files, nil
}

// AttachmentProvidesFromContext projects each attachment's resolved provides
// into an instance-name→provides lookup a provider's workload synthesis reads to
// resolve a workload attachment reference to the emitted resource's identity. A
// workload attachments entry's `from` names the slot; the resource's identity
// (name, key) comes from the provides of whatever fills that slot — resolved by
// the orchestrator before Phase B and exposed on the template context. A nil
// context yields an empty lookup.
//
// Every attachment the node holds is in the lookup: the node's own under the
// names they fill on `.features`, and each one a connection carries under the
// name the compiler composes for it — the name a workload entry that named the
// connection carries once it is folded. Both come from the one projection that
// placed them on the context, so a connection's attachment is found here by the
// same evaluation its connection view shows, and it is never added to the
// node's own `.features` to be found.
//
// This is a render-context projection, not provider logic: it lives in the
// renderer so every host-side surface that reads it — the workload-reference
// validation and the wasmengine adapter that projects a workload onto the
// provider render wire — builds the lookup from one source of truth rather than
// re-deriving it.
//
// Sensitivity is deliberately absent from this projection. Whether an attachment
// handles declared-sensitive material is already on the node projection's feature
// entry for the same attachment, under the same instance name, so a second copy
// keyed the same way would be one derived fact carried twice on one payload.
func AttachmentProvidesFromContext(tmplCtx *types.TemplateContext) map[string]types.OrderedMap[string] {
	provides := map[string]types.OrderedMap[string]{}
	if tmplCtx == nil {
		return provides
	}
	for name, attachment := range tmplCtx.Features.All() {
		provides[name] = attachment.Provides
	}
	for name, attachment := range tmplCtx.ConnectionAttachments.All() {
		provides[name] = attachment.Provides
	}
	return provides
}
