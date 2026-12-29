// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package topology

import (
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
)

// The two rules in this file are about the component at the far end of a
// dependency connection, and they are a pair: one reports a target no component
// answers to, the other a target a false `active` toggle removed. They are
// declared here because the conditions they report are registered here, and they
// read the finalised graph because that is the earliest presentation carrying
// every fact their predicates need — the target a connection resolved to after
// export aliases are rewritten and after every authoring surface has drawn.
//
// Splitting one question across two declarations is what the conditions
// themselves require: an author whose target vanished because they switched a
// component off needs a different sentence from one whose target is a typo, and
// a rule can name one condition. The two predicates are complementary by
// construction — each ends without objecting on the case the other reports — so
// one absent target produces exactly one finding.
//
// A target may name one of the components another exports, and reach none. The
// component it names one of is then what is absent or not: a removed one is the
// second rule's, exactly as a target naming it whole is, and one the composition
// holds is [ConnectionTargetIsExported]'s, so the first rule reports neither.
//
// Each reads the SAME facts and composes them; none is re-derived. The resolved
// target and the component a target names one of are keyed by the connection, and
// membership of the flattened set and removal by a toggle are both keyed by the
// node. The
// membership fact deliberately does not separate "never contributed" from
// "contributed and then removed", so the removal fact beside it is what draws
// that line — which is why both rules ask both.

// ConnectionTargetIsAComponent reports each dependency connection whose resolved
// target is not a component the composition holds and was not removed by an
// activation toggle.
//
// It is invoked once per connection whichever surface drew it, so a connection a
// component's own dependency block wrote, one an attachment projected and one the
// Release wired are all asked. That breadth is the rule's point: a target that
// answers to nothing leaves the consumer's delivery silently empty, and which
// document drew the connection changes nothing about that.
//
// The finding names the target as the composition looked it up. Where an export
// alias led elsewhere, it names what the author wrote and what that stands for,
// since the second alone can read as a name the author's own document could use.
//
// A target the composition removed ends this rule without an objection. The
// removal is reported by [ConnectionTargetIsActive], whose finding names the
// toggle, and reporting both would tell an author two things about one target.
var ConnectionTargetIsAComponent = constraint.Check[
	constraint.GraphView,
	constraint.EdgeSubject,
]{
	Sentinel: ErrDanglingUsesTarget(),
	Severity: constraint.SeverityFatal,
	Run: func(v constraint.GraphView, s constraint.EdgeSubject) []constraint.Objection {
		target := v.PerEdgeResolvedTarget(s.NodeID(), s.SocketName(), s.AliasName())
		if _, held := v.FlattenedNodeComponentType(target); held {
			return nil
		}
		if v.ComponentDeactivated(target) {
			return nil
		}
		if v.PerEdgeUnreachedOwner(s.NodeID(), s.SocketName(), s.AliasName()) != "" {
			return nil
		}
		detail := []constraint.DetailValue{constraint.Uncaptioned(target)}
		if v.PerEdgeAddressedTarget(s.NodeID(), s.SocketName(), s.AliasName()) != target {
			detail = []constraint.DetailValue{
				constraint.Uncaptioned(v.PerEdgeAuthoredTarget(s.NodeID(), s.SocketName(), s.AliasName())),
				constraint.Captioned("an alias of", target),
			}
		}
		return []constraint.Objection{s.RaiseWithAdvice(
			ErrDanglingUsesTarget(),
			"Point the target at a component the Aggregate declares, or declare a component under that name.",
			append(detail, constraint.Captioned("wired into socket", s.SocketName()))...,
		)}
	},
}

// ConnectionTargetIsActive reports each dependency connection whose resolved
// target the composition removed because its `active` toggle read false.
//
// It is the sibling of [ConnectionTargetIsAComponent] over the other half of one
// absence, and it exists separately so the author is told the target was switched
// off rather than that it does not exist — the remedy is a different edit. A
// target the composition never held ends this rule without an objection, for the
// reason its sibling's documentation gives. A target naming one of the components
// a removed one exports is reported as a target naming the removed component is,
// by that component's id.
//
// It is invoked once per connection whichever surface drew it, so switching a
// component off while some other document still depends on it halts the build
// however that dependency was written.
var ConnectionTargetIsActive = constraint.Check[
	constraint.GraphView,
	constraint.EdgeSubject,
]{
	Sentinel: ErrUsesPrunedComponent(),
	Severity: constraint.SeverityFatal,
	Run: func(v constraint.GraphView, s constraint.EdgeSubject) []constraint.Objection {
		target := v.PerEdgeResolvedTarget(s.NodeID(), s.SocketName(), s.AliasName())
		if owner := v.PerEdgeUnreachedOwner(s.NodeID(), s.SocketName(), s.AliasName()); owner != "" {
			target = owner
		}
		if _, held := v.FlattenedNodeComponentType(target); held {
			return nil
		}
		if !v.ComponentDeactivated(target) {
			return nil
		}
		return []constraint.Objection{s.RaiseWithAdvice(
			ErrUsesPrunedComponent(),
			"The target's `active` toggle read false: switch the target on, or drop the dependency on it.",
			constraint.Uncaptioned(target),
			constraint.Captioned("removed by a false", "active"),
			constraint.Captioned("wired into socket", s.SocketName()),
		)}
	},
}
