// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/topology"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// ConnectedComponentIsSwitchedOn reports a connection to a component its target
// exports, where the when the target's Recipe gives that component is false: this build
// renders none of its workloads, and the keys the target publishes for it name an
// address nothing serves.
//
// The condition is the one [topology.ConnectionTargetIsActive] raises for a whole
// component a false active toggle removed, because an author meets one fault: the
// connection names something switched off. The detail and the advice say which of the
// two switched it off.
//
// A connection to the whole component is not asked about. Neither is a component beside
// the one switched off whose uses names it, which is no connection.
//
// What the when evaluated to is never quoted, because its template may have read a value
// declared sensitive.
var ConnectedComponentIsSwitchedOn = constraint.Check[
	constraint.HydratedView,
	constraint.EdgeSubject,
]{
	Sentinel: topology.ErrUsesPrunedComponent(),
	Severity: constraint.SeverityFatal,
	Run: func(
		v constraint.HydratedView,
		s constraint.EdgeSubject,
	) []constraint.Objection {
		node, socket, alias := s.NodeID(), s.SocketName(), s.AliasName()
		exported := v.PerEdgeExportedComponent(node, socket, alias)
		if exported == "" {
			return nil
		}
		target := v.PerEdgeResolvedTarget(node, socket, alias)
		if !slices.Contains(v.SwitchedOffComponents(target), exported) {
			return nil
		}
		recipe, _ := v.NodeMappedRecipeReference(target)
		return []constraint.Objection{s.RaiseWithAdvice(
			topology.ErrUsesPrunedComponent(),
			fmt.Sprintf("That Recipe's `when` for it read false: switch %q on in the configuration of %q, or drop the connection.", exported, target),
			constraint.Uncaptioned(v.PerEdgeAuthoredTarget(node, socket, alias)),
			constraint.Captioned("connection", alias),
			constraint.Captioned("wired into socket", socket),
			constraint.Captioned("exported component", exported),
			constraint.Captioned("exported by", target),
			constraint.Captioned("switched off by Recipe", recipe),
		)}
	},
}

// runConnectedComponentRule records which components of one node's Recipe are switched
// off, asks the rule declared over the connections to them, and returns what it raised
// as the render's halt. Every connection to one of them is reported, each filed under
// the author of the document that drew it.
//
// It is called in the turn of the node the components belong to, between the values pass,
// which evaluates each when, and the first call into the node's provider. The connections
// of the whole build are walked, and the ones to a node whose turn has not come are not
// judged yet, so each is judged once. Where every component is switched on nothing is
// asked. A render whose caller supplied no presentation is not asked, as with every rule
// over this stage; a presentation without its retention or without the connections halts.
func runConnectedComponentRule(
	cancelled constraint.Cancellation,
	state *PhaseBState,
	connections constraint.EdgeEnumerator,
) error {
	if state == nil || state.hydratedFacts == nil {
		return nil
	}
	off := state.switchedOffComponents()
	if len(off) == 0 {
		return nil
	}
	if state.hydrated == nil || connections == nil {
		return incompleteInputsHalt(cerrors.SourceLocation{Instance: state.NodeID},
			"the connections to components this Recipe switches off could not be checked")
	}
	state.hydrated.recordSwitchedOffComponents(state.NodeID, off)

	var found stageFindings
	objections, err := constraint.RunOnEdges(cancelled, connections, state.hydratedFacts, ConnectedComponentIsSwitchedOn)
	if err != nil {
		return err
	}
	if unrouted := found.record(ConnectedComponentIsSwitchedOn.Severity, objections); unrouted != nil {
		return cmp.Or(selfReportRefusalOf(state.hydratedFacts), unrouted)
	}
	return cmp.Or(selfReportRefusalOf(state.hydratedFacts), objectionsAsAuthoredHalt(
		found.halting, "connections to an exported component that is switched off"))
}
