// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import "github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"

// renderStageSite names the render's stage runners in a refusal of a severity
// they carry no stream for.
const renderStageSite = "render-stage rules"

// stageFindings accumulates what one of the render's stage runners raised, on
// the stream each rule's declared severity names: the findings the runner
// returns as the render's halt, and the advisories it hands back to its caller.
//
// Which stream a finding reaches is read from the rule's own declaration through
// [constraint.RouteBySeverity] rather than chosen by the runner, so a rule cannot
// declare one consequence and receive another.
//
// A runner reports a refusal the way it reports what a rule raised: behind the
// plugin self-report record, as cmp.Or(selfReportRefusalOf(view), refusal). A
// refusal follows only from a rule raising something, and a rule may have raised
// from the zero value a presentation handed it for a read it could not answer.
type stageFindings struct {
	// halting is what the runner renders as the render's halt.
	halting []constraint.Objection

	// advisories is what the runner hands back as warnings. Only a runner that
	// records through [stageFindings.recordAdvising] ever fills it.
	advisories []constraint.Objection
}

// record routes what one rule raised at a runner whose only channel is the
// render's halt. A rule declaring any severity but the fatal one is refused
// there: the runner has no stream to carry an advisory on, and none for a
// finding that refuses only an emitting run, since a render has no describing
// posture to carry one through.
func (f *stageFindings) record(severity constraint.Severity, raised []constraint.Objection) error {
	return constraint.RouteBySeverity(renderStageSite, severity, raised, constraint.Streams{
		Fatal: f.appendHalting,
	})
}

// recordAdvising routes what one rule raised at a runner that also hands
// advisories back to its caller: a fatal finding to the halt, an advisory to the
// warnings.
func (f *stageFindings) recordAdvising(severity constraint.Severity, raised []constraint.Objection) error {
	return constraint.RouteBySeverity(renderStageSite, severity, raised, constraint.Streams{
		Fatal:   f.appendHalting,
		Warning: f.appendAdvisories,
	})
}

func (f *stageFindings) appendHalting(raised []constraint.Objection) {
	f.halting = append(f.halting, raised...)
}

func (f *stageFindings) appendAdvisories(raised []constraint.Objection) {
	f.advisories = append(f.advisories, raised...)
}
