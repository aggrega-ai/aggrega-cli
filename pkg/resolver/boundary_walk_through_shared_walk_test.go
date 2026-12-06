// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	"fmt"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// nestedBoundaryWalkRelease nests boundaries three deep, lists siblings in an
// order that differs from lexical order, routes a sub-module in, and names a
// component in a boundary's own block by a dotted qualified id.
const nestedBoundaryWalkRelease = `apiVersion: aggrega.ai/v1beta1
kind: Release
metadata:
  name: prod
  environment: production
  version: "1.0.0"
spec:
  aggregate: test-app
  manifest: test-manifest
  boundaries:
    zeta:
      components:
        api: {}
        data.cache: {}
      aggregates:
        data:
          components:
            store: {}
        bare: {}
      boundaries:
        mid:
          components:
            worker: {}
          boundaries:
            leaf:
              components:
                job: {}
            alpha-leaf:
              components:
                cron: {}
        beta:
          components:
            gate: {}
    alpha:
      components:
        web: {}
`

// topLevelBoundaryWalkRelease writes components at the top level only, so
// normalization gives it a synthesized boundary named default.
const topLevelBoundaryWalkRelease = `apiVersion: aggrega.ai/v1beta1
kind: Release
metadata:
  name: prod
  environment: production
  version: "1.0.0"
spec:
  aggregate: test-app
  manifest: test-manifest
  components:
    web: {}
    api: {}
`

func renderedBoundaryWalk(release *types.Release) string {
	var lines []string
	WalkReleaseBoundaries(release, func(path string, _ types.Boundary) {
		lines = append(lines, fmt.Sprintf("boundary %q", path))
	})
	return strings.Join(lines, "\n")
}

func renderedPlacements(release *types.Release) string {
	var lines []string
	for _, p := range boundaryPlacements("release.yaml", release) {
		lines = append(lines, fmt.Sprintf("scope=%q id=%q axis=%v", p.Placement.BoundaryPath, p.Placement.Reference, p.Placement.Axis))
	}
	return strings.Join(lines, "\n")
}

func renderedComponentEntries(release *types.Release) string {
	var lines []string
	for _, e := range ReleaseComponentEntries(release) {
		lines = append(lines, fmt.Sprintf("node=%q scope=%q keys=%q", e.NodeID, e.BoundaryScopePath, e.ComponentKeys))
	}
	return strings.Join(lines, "\n")
}

// TestReleaseBoundaryWalks pins, for one nested Release and for the Release a
// synthesized root holds, what each walk over the boundary tree visits, in what
// order and under what path. The three walks descend through the shared
// instance-tree walk, so a change to the order that walk visits children in
// moves every one of these rows.
func TestReleaseBoundaryWalks(t *testing.T) {
	t.Parallel()
	nested := parseReleaseForPlacements(t, nestedBoundaryWalkRelease)
	topLevel := parseReleaseForPlacements(t, topLevelBoundaryWalkRelease)

	cases := []struct {
		name string
		got  string
		want string
	}{
		{"WalkReleaseBoundaries nested", renderedBoundaryWalk(nested), `boundary "zeta"
boundary "zeta/mid"
boundary "zeta/mid/leaf"
boundary "zeta/mid/alpha-leaf"
boundary "zeta/beta"
boundary "alpha"`},
		{"boundaryPlacements nested", renderedPlacements(nested), `scope="zeta" id="api" axis=named-component
scope="zeta" id="data.cache" axis=named-component
scope="zeta" id="data.store" axis=routed-component
scope="zeta" id="data" axis=routed-module
scope="zeta" id="bare" axis=routed-module
scope="zeta/mid" id="worker" axis=named-component
scope="zeta/mid/leaf" id="job" axis=named-component
scope="zeta/mid/alpha-leaf" id="cron" axis=named-component
scope="zeta/beta" id="gate" axis=named-component
scope="alpha" id="web" axis=named-component`},
		{"ReleaseComponentEntries nested", renderedComponentEntries(nested), `node="api" scope="zeta" keys=["components" "api"]
node="data.cache" scope="zeta" keys=["components" "data.cache"]
node="data.store" scope="zeta" keys=["aggregates" "data" "components" "store"]
node="worker" scope="zeta/mid" keys=["components" "worker"]
node="job" scope="zeta/mid/leaf" keys=["components" "job"]
node="cron" scope="zeta/mid/alpha-leaf" keys=["components" "cron"]
node="gate" scope="zeta/beta" keys=["components" "gate"]
node="web" scope="alpha" keys=["components" "web"]`},
		{"WalkReleaseBoundaries synthesized root", renderedBoundaryWalk(topLevel), ``},
		{"boundaryPlacements synthesized root", renderedPlacements(topLevel), `scope="" id="web" axis=named-component
scope="" id="api" axis=named-component`},
		{"ReleaseComponentEntries synthesized root", renderedComponentEntries(types.NormalizeRelease(topLevel).Release()), `node="web" scope="" keys=["components" "web"]
node="api" scope="" keys=["components" "api"]`},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s:\n got:\n%s\nwant:\n%s", c.name, c.got, c.want)
		}
	}
}
