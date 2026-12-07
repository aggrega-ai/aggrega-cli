// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package serve

import (
	"context"
	"slices"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/pipeline"
)

// buildPreviewParams is the request shape for `aggrega/buildPreview`. The
// release field is a workspace-relative path to the Release YAML, under the
// same contract every Release-naming parameter here carries.
type buildPreviewParams struct {
	Release string `json:"release"`

	// OutputParent is the directory the output directory is created inside,
	// relative to the workspace root, with the meaning and the refusals it has on
	// the build beside this one: it is resolved by the same function, so the
	// directory this request names is the one a build sending the same value
	// writes into. Absent, or empty, names the directory beneath the workspace
	// root. The directory is named and never created.
	OutputParent string `json:"outputParent,omitempty"`

	// AutoPull is accepted here in order to be REFUSED, and the difference
	// between refusing it and ignoring it is the whole reason the field exists.
	// The field the build beside this one carries resolves dependencies and
	// writes the lockfile; this request writes nothing, so the two cannot both
	// be honoured. A request sending it is answered with what to send instead.
	//
	// Declining to decode it would leave the refusal to the caller, and a caller
	// is not where a contract is kept: a client that sent the field would be
	// told nothing and get a preview whose dependencies were never filled,
	// which reads exactly like a preview whose dependencies were.
	AutoPull bool `json:"autoPull,omitempty"`

	// PolicyInput is the directory, relative to the workspace root, the payload
	// each governance role hands a plugin attached there is written into, as on
	// the writing build beside this one. It is the one write this request makes
	// when it is sent: the command line's dry run takes --policy-input on the same
	// terms, writing those files and leaving the output directory and the lockfile
	// untouched. Absent, this request writes nothing. As on the writing build, a
	// request that fails writes the files and its reply carries the refusal alone.
	PolicyInput string `json:"policyInput,omitempty"`
}

// buildPreviewResult is the response shape for `aggrega/buildPreview`.
//
// OutputDirectory is the directory a build of this Release would write the
// artifacts into, under the key and in the spelling the build's own answer
// carries it, because both are composed by buildOutputRoot. It follows the
// request's outputParent when one is named, exactly as a build's does, and is the
// directory beneath the workspace root when none is. Composing it creates
// nothing: the directory is named, not made, and need not exist yet.
//
// Files are the output-relative names of the artifacts a build of this Release
// would emit, sorted, so a caller reporting them reports the same sequence on
// every run of the same input rather than a set reshuffled by map iteration.
// Each is relative to OutputDirectory, as on the build's answer, so a caller
// comparing a preview with a build joins the two and reads one path for one
// file rather than a name on one side and a path on the other.
//
// Notices carry the advisories that reach no document position. The findings
// that DO carry one travel on aggrega/publishDiagnostics instead, under the
// build layer's source, so a client puts them on its problems surface beside the
// findings the same layer raises while a graph is inspected.
type buildPreviewResult struct {
	OutputDirectory string        `json:"outputDirectory"`
	Files           []string      `json:"files"`
	Notices         []buildNotice `json:"notices,omitempty"`
}

// dispatchBuildPreview unmarshals params and answers the request.
func (s *Server) dispatchBuildPreview(ctx context.Context, req *jsonRPCRequest) error {
	var params buildPreviewParams
	if err := decodeParams(req, &params); err != nil {
		return s.writeRefusal(ctx, req.ID, jsonRPCInvalidParams, "invalid params: ", err)
	}
	result, errEnvelope := s.handleBuildPreview(ctx, params)
	if ctx.Err() != nil {
		// Cancelled mid-pipeline (shutdown). Drop the response; the dispatcher
		// exits via the drain timer.
		return nil
	}
	s.noteOperationAnswer(ctx, params.Release, errEnvelope)
	if errEnvelope != nil {
		return s.writeErrorEnvelope(ctx, req.ID, errEnvelope)
	}
	return s.writeResult(ctx, req.ID, result)
}

// handleBuildPreview reports what a build of params.Release would write, and
// where, without writing any of it. The one write it makes is the governance
// payloads, and only when the request names a directory for them.
//
// The render is the shared artifact-posture one — see
// [Server.artifactPostureRender] for the gates it runs, the seam it renders
// through and where its positioned findings go. What this method adds is the
// deliberate omission: the artifact set it was handed is reported by name,
// beside the directory a build would write it into, and then dropped. That is
// the whole difference between this request and the build beside it, which is
// what makes a reader's choice between them meaningful.
//
// # Why the dependency fill is refused rather than ignored
//
// The omission is what makes it incompatible: a fill writes the lockfile, and a
// request that reports without writing cannot perform one and still be what it
// says it is. The command line refuses the same pairing between the flag that
// previews and the flag that fills, so the refusal is the shared behaviour
// rather than a rule this surface invented.
//
// It is enforced here, on the answering side, because a caller is not a trust
// boundary: a client that sent the field and was quietly given an unfilled
// preview could not tell that from a filled one, and the contract would hold
// only for clients that already knew.
//
// A workspace whose auto_pull setting is on does not fill here either, and that
// is the same behaviour rather than a second rule: the setting asks every build
// to fill, and this request does not write, so it stands the setting down for
// the one call instead of refusing to run at all. The command line resolves the
// identical pairing the identical way — it refuses an explicit flag and
// suppresses the workspace setting — because a surface that writes nothing
// would otherwise have no way to report a render in a workspace configured to
// fill. So this method never consults the composition the writing build reads;
// there is no outcome it could return.
//
// # A catalog directory nothing can walk is refused first
//
// As the build beside it refuses one, and for the same reason: `aggrega build`
// loads the Release's whole catalog stack before anything else and refuses a
// directory in it that cannot be walked, so a report of what that build would
// write over such a stack would name files no build writes. The stack is asked
// (catalogDirsRefusal) right after the field this request refuses, which is the
// order the command line's dry run reaches the two in. A directory the workspace
// configuration lists that is not a directory is refused at the same moment, in
// the words the command line refuses it in.
func (s *Server) handleBuildPreview(ctx context.Context, params buildPreviewParams) (buildPreviewResult, *jsonRPCError) {
	if params.AutoPull {
		return buildPreviewResult{}, &jsonRPCError{
			Code: jsonRPCInvalidParams,
			Message: "invalid params: autoPull is not accepted on aggrega/buildPreview, which reports what a " +
				"build would write and writes none of it, while resolving dependencies writes the lockfile. " +
				"Send aggrega/resolveDependencies for this Release, then aggrega/buildPreview",
		}
	}

	policyDir, policyErr := s.policyInputDir("buildPreview", params.PolicyInput)
	if policyErr != nil {
		return buildPreviewResult{}, policyErr
	}

	// The directory is composed first so a refused outputParent is answered before
	// any render runs; composing it creates nothing.
	outRoot, destErr := s.buildOutputRoot(params.OutputParent)
	if destErr != nil {
		return buildPreviewResult{}, destErr
	}

	if errEnvelope := s.catalogDirsRefusal(params.Release); errEnvelope != nil {
		return buildPreviewResult{}, errEnvelope
	}

	// The fill is refused above, so nothing on this path can have filled a
	// lockfile: one the render finds was on disk before the request. For the same
	// reason there is no conserved render to present — a render is conserved by a
	// fill, and no fill runs here — so this method always renders.
	collector := newPolicyInputCollector(policyDir)
	preview, errEnvelope := s.artifactPostureRender(ctx, params.Release, nil, false, pipeline.Options{PolicyInputs: collector})
	// The governance payloads, where they were asked for, are written whatever the
	// render's verdict: a render that stopped part way wrote the roles it reached.
	policyNotices, writeErr := s.writePolicyInputs(policyDir, collector)
	if errEnvelope != nil {
		return buildPreviewResult{}, errEnvelope
	}
	if writeErr != nil {
		return buildPreviewResult{}, writeErr
	}
	// The envelope above answered every refusal, so the finished payload is what
	// names the artifact set this method reports and then drops.
	return buildPreviewResult{
		OutputDirectory: outRoot,
		Files:           renderedArtifactNames(preview.PipelineOutcome().Completed()),
		Notices:         slices.Concat(buildNotices(preview), policyNotices),
	}, nil
}
