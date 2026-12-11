// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package importops

import (
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/aggrega-ai/aggrega-abi/go/pkg/abi"

	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// slotCatalog is a RecipeIndex answering the catalog lookup the required-slot
// reading consults, over one Component, example/datastore/vault, whose
// featuresSchema requires the slot root_password and leaves password optional.
type slotCatalog struct{ RecipeIndex }

// AggregateLookup answers no catalog Aggregate.
func (slotCatalog) AggregateLookup() resolver.AggregateLookup { return nil }

// CatalogLookup answers the one Component.
func (slotCatalog) CatalogLookup() resolver.CatalogLookup {
	const component = `
apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: example/datastore/vault
  version: 1.0.0
spec:
  featuresSchema:
    root_password:
      required: true
    password: {}
`
	var c types.Component
	if err := yaml.Unmarshal([]byte(component), &c); err != nil {
		panic(err)
	}
	return resolver.CatalogLookup{Component: func(typ string) (types.Component, bool) {
		return c, typ == "example/datastore/vault"
	}}
}

const slotAggregate = `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata:
  name: imported/stack
  version: 0.1.0
spec:
  components:
    vault:
      type: example/datastore/vault
`

func slotFiles(release string) []abi.ScaffoldFile {
	files := []abi.ScaffoldFile{{Path: "aggregate.yaml", Content: slotAggregate}}
	if release != "" {
		files = append(files, abi.ScaffoldFile{Path: "release.yaml", Content: release})
	}
	return files
}

const slotWarning = "the instance vault of example/datastore/vault requires an attachment at the slot root_password, " +
	"and the drafts attach none there, so the build halts on the unfilled slot"

// TestARequiredSlotNoDraftFillsIsNamedAndLeftForTheRelease pins that a required
// slot no attachment of the drafts fills draws one warning naming the instance
// and the slot, and, where the Release routes the instance under spec, an empty
// features.<slot>.type beneath the comment the kit writes above a value it
// leaves, written into an empty entry, after the entry's own members, and into
// an existing features block, each leaving every other byte as it was; and that
// the owed-value reading then lists exactly that key.
func TestARequiredSlotNoDraftFillsIsNamedAndLeftForTheRelease(t *testing.T) {
	t.Parallel()
	left := "# " + leftHeading() + " features.root_password.type, the feature type the instance attaches at the " +
		"required slot root_password."
	const head = "apiVersion: aggrega.ai/v1beta1\nkind: Release\nmetadata:\n  name: imported/stack\n  version: 0.1.0\nspec:\n  aggregate: imported/stack\n  components:\n"
	for _, tc := range []struct {
		name, entry, want string
	}{
		{"an empty entry", "    vault: {}\n",
			"    vault:\n      features:\n        " + left + "\n        root_password:\n          type: \"\"\n"},
		{"after the entry's members", "    vault:\n      infra:\n        size: \"1Gi\"\n",
			"    vault:\n      infra:\n        size: \"1Gi\"\n      features:\n        " + left +
				"\n        root_password:\n          type: \"\"\n"},
		{"in an existing features block", "    vault:\n      features:\n        password:\n          type: core/referenced-secret\n      infra:\n        size: \"1Gi\"\n",
			"    vault:\n      features:\n        password:\n          type: core/referenced-secret\n        " + left +
				"\n        root_password:\n          type: \"\"\n      infra:\n        size: \"1Gi\"\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files, diags := leaveRequiredSlots(slotFiles(head+tc.entry), slotCatalog{})
			if len(diags) != 1 || diags[0].Severity != abi.SeverityWarn || !strings.HasPrefix(diags[0].Message, slotWarning+
				": the Release leaves features.root_password.type for its answers file") {
				t.Fatalf("the diagnostics are %+v, want the one warning naming the slot", diags)
			}
			if got := files[1].Content; got != head+tc.want {
				t.Errorf("the Release is\n%s\nwant\n%s", got, head+tc.want)
			}
			owed := readOwed(files, slotCatalog{})
			if len(owed) != 1 || owed[0].File != "release.yaml" ||
				owed[0].Key() != "spec.components.vault.features.root_password.type" {
				t.Errorf("the drafts owe %+v, want exactly spec.components.vault.features.root_password.type", owed)
			}
		})
	}
}

// TestARequiredSlotAnAttachmentFillsIsNotNamed pins that a slot the Aggregate's
// instance, the Release's entry or the Release's own top level attaches is
// filled, and that a slot the Component leaves optional is never named: the
// drafts come back unchanged and no warning is raised.
func TestARequiredSlotAnAttachmentFillsIsNotNamed(t *testing.T) {
	t.Parallel()
	const head = "apiVersion: aggrega.ai/v1beta1\nkind: Release\nmetadata:\n  name: imported/stack\n  version: 0.1.0\nspec:\n  aggregate: imported/stack\n"
	for name, release := range map[string]string{
		"the entry":   head + "  components:\n    vault:\n      features:\n        root_password:\n          type: core/generated-secret\n",
		"the Release": head + "  features:\n    root_password:\n      type: core/generated-secret\n  components:\n    vault: {}\n",
	} {
		files := slotFiles(release)
		got, diags := leaveRequiredSlots(files, slotCatalog{})
		if len(diags) != 0 || got[1].Content != release {
			t.Errorf("%s fills the slot, yet the drafts are %+v with %+v", name, got[1].Content, diags)
		}
	}
	filled := strings.Replace(slotAggregate, "      type: example/datastore/vault\n",
		"      type: example/datastore/vault\n      features:\n        root_password:\n          type: core/generated-secret\n", 1)
	files := []abi.ScaffoldFile{{Path: "aggregate.yaml", Content: filled}}
	if got, diags := leaveRequiredSlots(files, slotCatalog{}); len(diags) != 0 || got[0].Content != filled {
		t.Errorf("the Aggregate fills the slot, yet %+v warns %+v", got, diags)
	}
}

// TestARequiredSlotWithNoReleaseToLeaveItInIsNamedAlone pins that drafts
// holding no Release, or a Release routing its components through boundaries,
// get the warning naming the slot and the instruction to attach it, and no
// edit.
func TestARequiredSlotWithNoReleaseToLeaveItInIsNamedAlone(t *testing.T) {
	t.Parallel()
	bounded := "apiVersion: aggrega.ai/v1beta1\nkind: Release\nmetadata:\n  name: imported/stack\n  version: 0.1.0\nspec:\n  aggregate: imported/stack\n  boundaries:\n    default:\n      components:\n        vault: {}\n"
	for name, release := range map[string]string{"no Release": "", "boundaries": bounded} {
		files := slotFiles(release)
		got, diags := leaveRequiredSlots(files, slotCatalog{})
		if len(diags) != 1 || diags[0].Message != slotWarning+": attach a Feature at that slot in the Aggregate or the Release" {
			t.Errorf("%s: the diagnostics are %+v, want the one warning", name, diags)
		}
		if len(got) != len(files) || (release != "" && got[1].Content != release) {
			t.Errorf("%s: the drafts changed: %+v", name, got)
		}
	}
}
