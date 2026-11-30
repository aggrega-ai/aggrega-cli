// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package cloudimport

import (
	"strings"
	"testing"
)

// TestPointerOfAMappedInstanceIsLeftForTheOperator leaves a mapped instance's
// key reading a substrate or existing resource for the answers file, on its own
// target and on any other alike: its catalog Recipe takes the resource's
// literal identifier, so the comment names the resource, its type and the text
// the format's pointer gives for it, which is never written as the value;
// deploy-time text is written only where its target is the import's.
func TestPointerOfAMappedInstanceIsLeftForTheOperator(t *testing.T) {
	s := mappedServer(leaf(Ref{Node: "subnet"}, pathSubnetRef...),
		leaf(Opaque{Text: "[resourceGroup().location]", Target: "arm"}, pathSkuName...),
		leaf(Ref{Node: "vault", Attr: []string{"id"}}, pathStorage...))
	vault := &Node{ID: "vault", Type: vaultType, Form: FormRaw, Existing: true, Name: text("kv-shared")}
	g := func() *Graph { return &Graph{Nodes: []*Node{s, subnetNode(), vault}} }
	subnet := `          # Left for the Release, since the source cannot supply it: infra.overrides.delegated_subnet_id, the pointer to the resource subnet (Microsoft.Network/virtualNetworks/subnets), which the draft leaves to the operator and the source names as "` + subnetPointer + `"; the catalog Recipe takes the resource's literal identifier: write it
          delegated_subnet_id: ""
`
	storage := `          # Left for the Release, since the source cannot supply it: infra.overrides.storage_size_gb, the pointer to the resource vault (Microsoft.KeyVault/vaults), which the draft leaves to the operator; the catalog Recipe takes the resource's literal identifier: write it
          storage_size_gb: ""
`

	in := edgeView()
	in.Target = "arm"
	_, _, release, _, _ := released(t, in, releaseFormat(), g())
	wantBlock(t, release, "server", `    server:
      infra:
        location: "westeurope"
        sku: "[resourceGroup().location]"
        overrides:
`+storage+subnet)

	in.Target = "terraform"
	_, _, release, _, _ = released(t, in, releaseFormat(), g())
	wantBlock(t, release, "server", `    server:
      infra:
        location: "westeurope"
        # Left for the Release, since the source cannot supply it: infra.sku, it is text the arm target evaluates when the source deploys, and the import drafts for the terraform target
        sku: ""
        overrides:
`+storage+subnet)
}

// TestPointerEnvEntryOfAMappedInstanceIsNamed warns reference-not-wired where an
// environment entry of a mapped instance reads a resource the Release points
// at: the Recipe takes its environment only through inject, so no Release key
// holds the pointer, and no connection is drawn.
func TestPointerEnvEntryOfAMappedInstanceIsNamed(t *testing.T) {
	in := edgeView()
	in.Target = "arm"
	vault := &Node{ID: "vault", Type: vaultType, Form: FormRaw, Existing: true, Name: text("kv-shared")}
	a := app(envOf(envEntry("VAULT_URI", Ref{Node: "vault", Attr: []string{"properties", "vaultUri"}})))
	_, aggregate, _, _, diags := released(t, in, releaseFormat(), &Graph{Nodes: []*Node{a, vault}})
	if strings.Contains(aggregate, "uses:") {
		t.Errorf("the Aggregate draws a connection:\n%s", aggregate)
	}
	warnsAbout(t, diags, CodeReferenceNotWired, "app", "VAULT_URI", "vault", "only through inject",
		"no Release key holds the pointer")
	onlyCode(t, diags, CodeReferenceNotWired, 1)
}

// TestPointerNoteNamesHowTheSourceFindsTheResource writes what the format's
// PointerNote says of a resource the Release points at after its ID and type,
// in the comment above the key left for the answers file; a resource it says
// nothing of is named by its ID and type alone.
func TestPointerNoteNamesHowTheSourceFindsTheResource(t *testing.T) {
	s := mappedServer(leaf(Ref{Node: "vault", Attr: []string{"id"}}, pathStorage...))
	vault := &Node{ID: "vault", Type: vaultType, Form: FormRaw, Existing: true, Name: text("kv-shared")}
	f := releaseFormat()
	f.PointerNote = func(n *Node) string {
		if n.ID != "vault" {
			return ""
		}
		return "which the source looks up by its name kv-shared"
	}
	in := edgeView()
	in.Target = "arm"
	_, _, release, _, _ := released(t, in, f, &Graph{Nodes: []*Node{s, vault}})
	mentions(t, "the Release", release, "# Left for the Release, since the source cannot supply it: "+
		"infra.overrides.storage_size_gb, the pointer to the resource vault (Microsoft.KeyVault/vaults), which the "+
		"source looks up by its name kv-shared, which the draft leaves to the operator;")

	f.PointerNote = func(*Node) string { return "" }
	_, _, release, _, _ = released(t, in, f, &Graph{Nodes: []*Node{s, vault}})
	mentions(t, "the Release", release, "the pointer to the resource vault (Microsoft.KeyVault/vaults), which the "+
		"draft leaves to the operator;")
}

// TestAPointerTheRecipeTakesAsNoStringIsNamedAboveTheEntry leaves a mapped
// instance's pointer at an override its Recipe takes as another type than a
// string — a list of subnets — and the same pointer at one it takes as a
// string: the first is named in the comment above the entry and written as no
// key, since an empty string there would be neither a value still owed nor a
// valid one, and the second is written as a key holding an empty string beneath
// the comment naming it.
//
// 🔴 PLANTED DEFECT: drop NonString from the left item entryBuilder.left builds:
// the list's pointer is written as subnet_ids: "" in the entry's body.
func TestAPointerTheRecipeTakesAsNoStringIsNamedAboveTheEntry(t *testing.T) {
	f := releaseFormat()
	pg := f.Table.Generated[0]
	pg.Overrides = append(pg.Overrides, Placement{From: pathSubnetRef, Key: "subnet_ids", NonString: true})
	f.Table.Generated[0] = pg
	in := edgeView()
	in.Target = "arm"
	_, _, release, _, _ := released(t, in, f, &Graph{Nodes: []*Node{
		mappedServer(leaf(Ref{Node: "subnet"}, pathSubnetRef...)), subnetNode()}})

	named := "    # Left for the Release, since the source cannot supply it:\n" +
		"    #   - infra.overrides.subnet_ids, the pointer to the resource subnet " +
		"(Microsoft.Network/virtualNetworks/subnets), which the draft leaves to the operator and the source names as \"" +
		subnetPointer + "\"; the catalog Recipe takes the resource's literal identifier: write it\n"
	mentions(t, "the Release", release, named)
	mentions(t, "the Release", release, "          delegated_subnet_id: \"\"\n")
	if strings.Contains(release, "subnet_ids:") {
		t.Errorf("the Release writes the list's pointer as a key:\n%s", release)
	}
}
