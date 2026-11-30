// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package envelope

import (
	"strings"
	"testing"
)

// lineContaining returns the one-based line of doc that holds text, failing the
// test unless exactly one does, so a document that stopped writing the line cannot
// be asserted against a position it no longer has.
func lineContaining(t *testing.T, doc, text string) int {
	t.Helper()
	at := 0
	for i, line := range strings.Split(doc, "\n") {
		if strings.Contains(line, text) {
			if at != 0 {
				t.Fatalf("more than one line holds %q in:\n%s", text, doc)
			}
			at = i + 1
		}
	}
	if at == 0 {
		t.Fatalf("no line holds %q in:\n%s", text, doc)
	}
	return at
}

// TestImportKeyAtTheRootOfAPerInstanceBlockIsRefused pins the refusal of `$import`
// written as a key at the root of a per-instance block, for each block an
// Aggregate or a Release writes and for a Feature's appliesToAnyOf entries. Each
// document carries that one fault and is otherwise accepted by its schema, so the
// refusal can only be this rule's: it reports the condition of the maps directly
// under `spec`, names the block's path beneath `spec`, and positions the finding at
// the `$import` key.
func TestImportKeyAtTheRootOfAPerInstanceBlockIsRefused(t *testing.T) {
	t.Parallel()

	const aggregateHead = "apiVersion: aggrega.ai/v1beta1\nkind: Aggregate\nmetadata:\n  name: probe\n  version: \"1.0.0\"\nspec:\n"
	const releaseHead = "apiVersion: aggrega.ai/v1beta1\nkind: Release\nmetadata:\n  name: probe\n  environment: development\n  version: \"1.0.0\"\n" +
		"spec:\n  aggregate: probe\n  manifest: probe\n"
	const featureHead = "apiVersion: aggrega.ai/v1beta1\nkind: Feature\nmetadata:\n  name: core/probe-guard\n  version: 1.0.0\nspec:\n"

	cases := []struct {
		name  string
		kind  Kind
		doc   string
		field string
	}{
		{
			name: "an Aggregate component's values", kind: KindAggregate, field: "components.web.values",
			doc: aggregateHead + "  components:\n    web:\n      type: core/compute/server\n      values:\n        $import: ./values.yaml\n",
		},
		{
			name: "an Aggregate component's annotations", kind: KindAggregate, field: "components.web.annotations",
			doc: aggregateHead + "  components:\n    web:\n      type: core/compute/server\n      annotations:\n        $import: ./annotations.yaml\n",
		},
		{
			name: "an Aggregate subsystem's annotations", kind: KindAggregate, field: "subsystems.edge.annotations",
			doc: aggregateHead + "  subsystems:\n    edge:\n      annotations:\n        $import: ./annotations.yaml\n",
		},
		{
			name: "the values of a component inside a nested subsystem", kind: KindAggregate,
			field: "subsystems.edge.subsystems.inner.components.web.values",
			doc: aggregateHead + "  subsystems:\n    edge:\n      subsystems:\n        inner:\n          components:\n            web:\n" +
				"              type: core/compute/server\n              values:\n                $import: ./values.yaml\n",
		},
		{
			name: "the values of a component's attachment", kind: KindAggregate, field: "components.web.features.secret.values",
			doc: aggregateHead + "  components:\n    web:\n      type: core/compute/server\n      features:\n        secret:\n" +
				"          type: core/secret\n          values:\n            $import: ./values.yaml\n",
		},
		{
			name: "the values of a subsystem's attachment", kind: KindAggregate, field: "subsystems.edge.features.secret.values",
			doc: aggregateHead + "  subsystems:\n    edge:\n      features:\n        secret:\n" +
				"          type: core/secret\n          values:\n            $import: ./values.yaml\n",
		},
		{
			name: "the values of a connection a component draws", kind: KindAggregate,
			field: "components.web.uses.databases.main.values",
			doc: aggregateHead + "  components:\n    web:\n      type: core/compute/server\n      uses:\n        databases:\n" +
				"          main:\n            target: db\n            values:\n              $import: ./edge.yaml\n",
		},
		{
			name: "the values of an attachment on a connection", kind: KindAggregate,
			field: "components.web.uses.databases.main.features.credential.values",
			doc: aggregateHead + "  components:\n    web:\n      type: core/compute/server\n      uses:\n        databases:\n" +
				"          main:\n            target: db\n            features:\n              credential:\n" +
				"                type: core/secret\n                values:\n                  $import: ./values.yaml\n",
		},
		{
			name: "the values of a connection an attachment draws", kind: KindAggregate,
			field: "components.web.features.guard.uses.databases.main.values",
			doc: aggregateHead + "  components:\n    web:\n      type: core/compute/server\n      features:\n        guard:\n" +
				"          type: core/probe-guard\n          uses:\n            databases:\n              main:\n" +
				"                target: db\n                values:\n                  $import: ./edge.yaml\n",
		},
		{
			name: "a Release component's infra", kind: KindRelease, field: "components.web.infra",
			doc: releaseHead + "  components:\n    web:\n      infra:\n        $import: ./infra.yaml\n",
		},
		{
			name: "the infra of a component routed into a boundary", kind: KindRelease, field: "boundaries.cluster.components.web.infra",
			doc: releaseHead + "  boundaries:\n    cluster:\n      components:\n        web:\n          infra:\n            $import: ./infra.yaml\n",
		},
		{
			name: "a routed component's annotations", kind: KindRelease, field: "boundaries.cluster.components.web.annotations",
			doc: releaseHead + "  boundaries:\n    cluster:\n      components:\n        web:\n          annotations:\n            $import: ./annotations.yaml\n",
		},
		{
			name: "a boundary's annotations", kind: KindRelease, field: "boundaries.cluster.annotations",
			doc: releaseHead + "  boundaries:\n    cluster:\n      annotations:\n        $import: ./annotations.yaml\n      components:\n        web: {}\n",
		},
		{
			name: "the infra of a boundary's attachment", kind: KindRelease, field: "boundaries.cluster.features.secret.infra",
			doc: releaseHead + "  boundaries:\n    cluster:\n      features:\n        secret:\n          type: core/secret\n" +
				"          infra:\n            $import: ./infra.yaml\n      components:\n        web: {}\n",
		},
		{
			name: "the infra of a component's attachment", kind: KindRelease, field: "boundaries.cluster.components.web.features.secret.infra",
			doc: releaseHead + "  boundaries:\n    cluster:\n      components:\n        web:\n          features:\n            secret:\n" +
				"              type: core/secret\n              infra:\n                $import: ./infra.yaml\n",
		},
		{
			name: "the infra of a connection a routed component draws", kind: KindRelease,
			field: "boundaries.cluster.components.web.uses.databases.main.infra",
			doc: releaseHead + "  boundaries:\n    cluster:\n      components:\n        web:\n          uses:\n            databases:\n" +
				"              main:\n                infra:\n                  $import: ./edge.yaml\n",
		},
		{
			name: "the infra of an attachment on a connection", kind: KindRelease,
			field: "boundaries.cluster.components.web.uses.databases.main.features.credential.infra",
			doc: releaseHead + "  boundaries:\n    cluster:\n      components:\n        web:\n          uses:\n            databases:\n" +
				"              main:\n                features:\n                  credential:\n                    infra:\n" +
				"                      $import: ./infra.yaml\n",
		},
		{
			name: "the infra of a component routed through a sub-module", kind: KindRelease,
			field: "boundaries.cluster.aggregates.module.components.web.infra",
			doc: releaseHead + "  boundaries:\n    cluster:\n      aggregates:\n        module:\n          components:\n            web:\n" +
				"              infra:\n                $import: ./infra.yaml\n",
		},
		{
			name: "a Feature's appliesToAnyOf map", kind: KindFeature, field: "appliesToAnyOf[1]",
			doc: featureHead + "  appliesToAnyOf:\n    - \"component.aggrega.ai/type=server\"\n    - $import: ./selectors.yaml\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := ValidateBytes(tc.kind, []byte(tc.doc), "probe.yaml")
			assertImportKeyRefusal(t, err, tc.kind, "probe.yaml", []string{tc.field}, []int{lineContaining(t, tc.doc, "$import:")})
		})
	}
}

// TestImportKeyInPerInstanceBlocksNamesEveryBlock pins that a document writing the
// key at the root of more than one block is refused once, with one finding per
// block, a subsystem's own blocks before those of its components.
func TestImportKeyInPerInstanceBlocksNamesEveryBlock(t *testing.T) {
	t.Parallel()

	doc := "apiVersion: aggrega.ai/v1beta1\nkind: Aggregate\nmetadata:\n  name: probe\n  version: \"1.0.0\"\nspec:\n" +
		"  subsystems:\n    edge:\n      components:\n        web:\n          type: core/compute/server\n" +
		"          values:\n            $import: ./a.yaml\n" +
		"          annotations:\n            $import: ./b.yaml\n" +
		"      annotations:\n        $import: ./c.yaml\n"

	_, err := ValidateBytes(KindAggregate, []byte(doc), "probe.yaml")
	assertImportKeyRefusal(t, err, KindAggregate, "probe.yaml",
		[]string{"subsystems.edge.annotations", "subsystems.edge.components.web.values", "subsystems.edge.components.web.annotations"},
		[]int{lineContaining(t, doc, "./c.yaml"), lineContaining(t, doc, "./a.yaml"), lineContaining(t, doc, "./b.yaml")})
}

// TestImportKeyInPerInstanceBlocksLeavesOrdinaryKeys pins what the rule leaves
// alone: a block holding keys of its own, a `$import` key written deeper inside a
// block's own content, and the Release's parameters, which accept `$import:`. A
// document the schema accepted before the rule still passes.
func TestImportKeyInPerInstanceBlocksLeavesOrdinaryKeys(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		kind Kind
		doc  string
	}{
		{
			name: "an Aggregate component's ordinary values and annotations", kind: KindAggregate,
			doc: "apiVersion: aggrega.ai/v1beta1\nkind: Aggregate\nmetadata:\n  name: probe\n  version: \"1.0.0\"\nspec:\n" +
				"  components:\n    web:\n      type: core/compute/server\n      values:\n        replicas: 2\n      annotations:\n        tier: critical\n",
		},
		{
			name: "a key spelled `$import` inside a block's own content", kind: KindAggregate,
			doc: "apiVersion: aggrega.ai/v1beta1\nkind: Aggregate\nmetadata:\n  name: probe\n  version: \"1.0.0\"\nspec:\n" +
				"  components:\n    web:\n      type: core/compute/server\n      values:\n        nested:\n          $import: ./author-content.yaml\n",
		},
		{
			name: "a Release component's ordinary infra", kind: KindRelease,
			doc: "apiVersion: aggrega.ai/v1beta1\nkind: Release\nmetadata:\n  name: probe\n  environment: development\n  version: \"1.0.0\"\n" +
				"spec:\n  aggregate: probe\n  manifest: probe\n  components:\n    web:\n      infra:\n        replicas: 2\n",
		},
		{
			name: "a Release's parameters written as an import", kind: KindRelease,
			doc: "apiVersion: aggrega.ai/v1beta1\nkind: Release\nmetadata:\n  name: probe\n  environment: development\n  version: \"1.0.0\"\n" +
				"spec:\n  aggregate: probe\n  manifest: probe\n  parameters:\n    $import: ./production.yaml\n  components:\n    web: {}\n",
		},
		{
			name: "a Feature's appliesToAnyOf entries with ordinary labels", kind: KindFeature,
			doc: "apiVersion: aggrega.ai/v1beta1\nkind: Feature\nmetadata:\n  name: core/probe-guard\n  version: 1.0.0\nspec:\n" +
				"  appliesToAnyOf:\n    - \"component.aggrega.ai/type=server\"\n    - component.aggrega.ai/type: worker\n      tier: critical\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := ValidateBytes(tc.kind, []byte(tc.doc), "probe.yaml"); err != nil {
				t.Fatalf("the gate refused a document the rule leaves alone: %v", err)
			}
		})
	}
}
