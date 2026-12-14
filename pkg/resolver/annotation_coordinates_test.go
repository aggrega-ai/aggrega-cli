// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	"slices"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// coordinatesManifestYAML binds one annotation routing into infra, which the
// Release's annotations expand through, and one routing into values, which the
// Aggregate's annotations expand through.
const coordinatesManifestYAML = `
apiVersion: aggrega.ai/v1beta1
kind: Manifest
metadata:
  name: test
  version: "1.0.0"
spec:
  mappings:
    features:
      type:
        core/rewrite-host: rewrite-host-helm:1.0.0
        core/db-pool: db-pool-helm:1.0.0
      annotations:
        feature.myco/rewrite-host:
          feature: core/rewrite-host:1.0.0
          maps:
            infra:
              - upstream
        feature.myco/db-pool:
          feature: core/db-pool:1.0.0
          maps:
            values:
              - pool
`

// coordinatesReleaseYAML cascades a boundary annotation to a component it names,
// to one in a nested boundary, past one that opts out, and to one that already
// holds an attachment of its own.
const coordinatesReleaseYAML = `
apiVersion: aggrega.ai/v1beta1
kind: Release
metadata:
  name: test
  version: "1.0.0"
  environment: testing
spec:
  aggregate: test
  manifest: test
  boundaries:
    prod:
      annotations:
        feature.myco/rewrite-host: "boundary.example.com"
      components:
        api:
          features:
            sizing: { type: core/sizing, infra: { replicas: 2 } }
        opted-out:
          annotations:
            feature.myco/rewrite-host: null
      boundaries:
        edge:
          components:
            gw: {}
`

// coordinatesAggregateYAML cascades a subsystem annotation to a component it
// holds, to one in a nested subsystem, and past one that opts out.
const coordinatesAggregateYAML = `
apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata:
  name: test
  version: "1.0.0"
spec:
  subsystems:
    data:
      annotations:
        feature.myco/db-pool: "shared-pool"
      components:
        api:
          type: core/server:1.0.0
          features:
            tracing: { type: core/tracing }
        worker:
          type: core/server:1.0.0
          annotations:
            feature.myco/db-pool: null
      subsystems:
        inner:
          components:
            cron:
              type: core/server:1.0.0
`

// TestAnnotationCoordinatesReachEveryEntryTheExpansionWrites expands a Release
// and an Aggregate that each cascade an annotation past an opt-out, and holds the
// enumeration to the side table: every entry the expansion wrote is filed under a
// coordinate the enumeration visits and an attachment name it holds there once
// the expansion ran, and at each coordinate the names after the expansion are
// the names before it followed by exactly the names the expansion wrote an entry
// for.
func TestAnnotationCoordinatesReachEveryEntryTheExpansionWrites(t *testing.T) {
	t.Parallel()
	var manifest types.Manifest
	if err := yaml.Unmarshal([]byte(coordinatesManifestYAML), &manifest); err != nil {
		t.Fatalf("manifest unmarshal: %v", err)
	}
	rr := &ResolveResult{
		Manifest:             &manifest,
		Release:              loadTestRelease(t, coordinatesReleaseYAML),
		ReleasePath:          "release.yaml",
		Aggregate:            loadTestAggregate(t, coordinatesAggregateYAML),
		AggregatePath:        "aggregate.yaml",
		AnnotationProvenance: map[string]AnnotationProvenance{},
	}
	type coordinate struct{ path, component string }
	collect := func() ([]coordinate, map[coordinate][]string) {
		var order []coordinate
		names := map[coordinate][]string{}
		AnnotationCoordinates(rr, func(path, component string, attachments []string) {
			at := coordinate{path, component}
			order = append(order, at)
			names[at] = attachments
		})
		return order, names
	}
	beforeOrder, before := collect()
	if err := ExpandAnnotations(rr, CatalogLookup{}); err != nil {
		t.Fatalf("ExpandAnnotations: %v", err)
	}
	afterOrder, after := collect()

	want := []coordinate{
		{"prod", "api"}, {"prod", "opted-out"}, {"prod/edge", "gw"},
		{"subsystems.data.components.api", ""}, {"subsystems.data.components.worker", ""},
		{"subsystems.data.subsystems.inner.components.cron", ""},
	}
	if !slices.Equal(beforeOrder, want) || !slices.Equal(afterOrder, want) {
		t.Fatalf("the enumeration visits %v before the expansion and %v after it; want the expansion's walk, %v", beforeOrder, afterOrder, want)
	}

	reached := map[string]bool{}
	for at, names := range after {
		for _, name := range names {
			reached[AnnotationProvenanceKey(at.path, at.component, name)] = true
		}
	}
	expanded := 0
	for key, entry := range rr.AnnotationProvenance {
		if !entry.Expanded() {
			continue
		}
		expanded++
		if !reached[key] {
			t.Errorf("the expansion wrote a side-table entry under %q, which no coordinate the enumeration visits and no attachment name it holds there spells", key)
		}
	}
	if expanded != 4 {
		t.Errorf("the expansion wrote %d entries; want one for each of api, gw, the data subsystem's api and cron", expanded)
	}

	for _, at := range want {
		pre, post := before[at], after[at]
		if len(post) < len(pre) || !slices.Equal(post[:len(pre)], pre) {
			t.Errorf("%v holds %q after the expansion; want the names it held before, %q, first", at, post, pre)
			continue
		}
		for _, name := range pre {
			if entry, ok := rr.AnnotationProvenance[AnnotationProvenanceKey(at.path, at.component, name)]; ok && entry.Expanded() {
				t.Errorf("%v: the expansion wrote an entry for %q, a name the document already held", at, name)
			}
		}
		for _, name := range post[len(pre):] {
			if entry, ok := rr.AnnotationProvenance[AnnotationProvenanceKey(at.path, at.component, name)]; !ok || !entry.Expanded() {
				t.Errorf("%v: the expansion added %q and wrote no entry for it", at, name)
			}
		}
	}
}
