// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package workspaceconfig_test

import (
	"reflect"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/plugintype"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// socketTierRefURIs returns the URIs of refs in order, so a test compares the
// attachments by their authored identity.
func socketTierRefURIs(refs []workspaceconfig.PluginRef) []string {
	var out []string
	for _, ref := range refs {
		out = append(out, ref.URI)
	}
	return out
}

// governanceMixedRefs binds a transform role and a verdict role interleaved in
// authored order, so a tier filter has to select by role rather than by position.
func governanceMixedRefs() []workspaceconfig.PluginRef {
	return []workspaceconfig.PluginRef{
		{URI: "m1", Role: plugintype.RoleLabelTransform},
		{URI: "v1", Role: plugintype.RoleIRVerdict},
		{URI: "m2", Role: plugintype.RoleAnnotationTransform},
		{URI: "v2", Role: plugintype.RoleRenderVerdict},
		{URI: "m3", Role: plugintype.RoleLabelTransform},
	}
}

// TestSocketTierPerSocketAndRole asserts the tier of each socket and of each
// governance role directly, one row per socket and one per role, so a swapped
// row in the classification fails here rather than only through an accessor.
func TestSocketTierPerSocketAndRole(t *testing.T) {
	socketRows := []struct {
		name   string
		socket workspaceconfig.Socket
		want   workspaceconfig.SocketTier
	}{
		{"provider", workspaceconfig.SocketProvider, workspaceconfig.SocketTierMutating},
		{"linter", workspaceconfig.SocketLinter, workspaceconfig.SocketTierVerdict},
		{"importer", workspaceconfig.SocketImporter, workspaceconfig.SocketTierOrthogonal},
		{"governance", workspaceconfig.SocketGovernance, workspaceconfig.SocketTierMutating},
		{"unregistered", workspaceconfig.Socket("no-such-socket"), workspaceconfig.SocketTierOrthogonal},
	}
	for _, row := range socketRows {
		t.Run("socket/"+row.name, func(t *testing.T) {
			if got := row.socket.Tier(); got != row.want {
				t.Fatalf("Socket(%q).Tier() = %v, want %v", row.socket, got, row.want)
			}
		})
	}

	roleRows := []struct {
		name string
		role plugintype.Role
		want workspaceconfig.SocketTier
	}{
		{"annotation-transform", plugintype.RoleAnnotationTransform, workspaceconfig.SocketTierMutating},
		{"label-transform", plugintype.RoleLabelTransform, workspaceconfig.SocketTierMutating},
		{"ir-verdict", plugintype.RoleIRVerdict, workspaceconfig.SocketTierVerdict},
		{"render-verdict", plugintype.RoleRenderVerdict, workspaceconfig.SocketTierVerdict},
		{"unresolved-role-falls-back-to-socket", plugintype.Role("not-a-role"), workspaceconfig.SocketTierMutating},
	}
	for _, row := range roleRows {
		t.Run("role/"+row.name, func(t *testing.T) {
			ref := workspaceconfig.PluginRef{URI: "plugin/governance/x:1.0.0", Role: row.role}
			if got := workspaceconfig.SocketGovernance.RefTier(ref); got != row.want {
				t.Fatalf("governance RefTier(role %q) = %v, want %v", row.role, got, row.want)
			}
		})
	}

	// A single-tier socket ignores the role: a linter attachment naming a
	// transform role is still a verdict attachment.
	t.Run("linter-ignores-role", func(t *testing.T) {
		ref := workspaceconfig.PluginRef{URI: "plugin/linter/x:1.0.0", Role: plugintype.RoleLabelTransform}
		if got := workspaceconfig.SocketLinter.RefTier(ref); got != workspaceconfig.SocketTierVerdict {
			t.Fatalf("linter RefTier = %v, want %v", got, workspaceconfig.SocketTierVerdict)
		}
	})
}

// TestRefsByTierPartitionsTheRefs asserts that the mutating and verdict tiers
// together hold every governance attachment exactly once, each list in authored
// order.
func TestRefsByTierPartitionsTheRefs(t *testing.T) {
	refs := governanceMixedRefs()
	ps := workspaceconfig.PluginSocket{Socket: workspaceconfig.SocketGovernance, Refs: refs}

	mutating := socketTierRefURIs(ps.RefsByTier(workspaceconfig.SocketTierMutating))
	verdict := socketTierRefURIs(ps.RefsByTier(workspaceconfig.SocketTierVerdict))

	if want := []string{"m1", "m2", "m3"}; !reflect.DeepEqual(mutating, want) {
		t.Fatalf("RefsByTier(Mutating) = %v, want %v", mutating, want)
	}
	if want := []string{"v1", "v2"}; !reflect.DeepEqual(verdict, want) {
		t.Fatalf("RefsByTier(Verdict) = %v, want %v", verdict, want)
	}

	seen := make(map[string]int)
	for _, uri := range append(append([]string{}, mutating...), verdict...) {
		seen[uri]++
	}
	if len(seen) != len(refs) {
		t.Fatalf("tiers hold %d distinct refs, want %d", len(seen), len(refs))
	}
	for _, ref := range refs {
		if seen[ref.URI] != 1 {
			t.Fatalf("ref %q appears %d times across the tiers, want once", ref.URI, seen[ref.URI])
		}
	}
}

// TestMutatingRefsEqualsRefsByTierMutating asserts that the mutating accessor
// returns exactly the mutating-tier filter for every socket shape the build
// reads, including the empty socket and a governance socket whose role does not
// resolve.
func TestMutatingRefsEqualsRefsByTierMutating(t *testing.T) {
	fixtures := []struct {
		name   string
		socket workspaceconfig.PluginSocket
	}{
		{"governance-mixed", workspaceconfig.PluginSocket{Socket: workspaceconfig.SocketGovernance, Refs: governanceMixedRefs()}},
		{"governance-verdict-only", workspaceconfig.PluginSocket{Socket: workspaceconfig.SocketGovernance, Refs: []workspaceconfig.PluginRef{
			{URI: "v1", Role: plugintype.RoleIRVerdict},
		}}},
		{"governance-unresolved-role", workspaceconfig.PluginSocket{Socket: workspaceconfig.SocketGovernance, Refs: []workspaceconfig.PluginRef{
			{URI: "u1", Role: plugintype.Role("not-a-role")},
		}}},
		{"provider", workspaceconfig.PluginSocket{Socket: workspaceconfig.SocketProvider, Refs: []workspaceconfig.PluginRef{
			{URI: "p1", Capability: "helm"}, {URI: "p2", Capability: "compose"},
		}}},
		{"linter", workspaceconfig.PluginSocket{Socket: workspaceconfig.SocketLinter, Refs: []workspaceconfig.PluginRef{
			{URI: "l1"},
		}}},
		{"importer", workspaceconfig.PluginSocket{Socket: workspaceconfig.SocketImporter, Refs: []workspaceconfig.PluginRef{
			{URI: "i1"},
		}}},
		{"empty", workspaceconfig.PluginSocket{Socket: workspaceconfig.SocketProvider}},
	}
	for _, fx := range fixtures {
		t.Run(fx.name, func(t *testing.T) {
			got := fx.socket.MutatingRefs()
			want := fx.socket.RefsByTier(workspaceconfig.SocketTierMutating)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("MutatingRefs() = %v, want RefsByTier(Mutating) = %v", socketTierRefURIs(got), socketTierRefURIs(want))
			}
		})
	}
}
