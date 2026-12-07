// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package topology

import (
	"fmt"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// nestedReferenceWalkRelease nests boundaries three deep and lists siblings out
// of lexical order at every level.
const nestedReferenceWalkRelease = `apiVersion: aggrega.ai/v1beta1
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

// topLevelReferenceWalkRelease writes components at the top level only, so
// normalization gives it a synthesized boundary.
const topLevelReferenceWalkRelease = `apiVersion: aggrega.ai/v1beta1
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

func renderedReferenceWalk(t *testing.T, document string) string {
	t.Helper()
	var rel types.Release
	if err := yaml.Unmarshal([]byte(document), &rel); err != nil {
		t.Fatalf("the fixture must unmarshal; got %v", err)
	}
	var lines []string
	for _, ref := range boundaryComponentReferences(types.NormalizeRelease(&rel)) {
		lines = append(lines, fmt.Sprintf("id=%q scope=%q component=%q keys=%q",
			ref.ID, ref.Site.ScopePath, ref.Site.Component, ref.RoutedKeys))
	}
	return strings.Join(lines, "\n")
}

// TestBoundaryComponentReferencesWalkOrderAndPaths pins which boundaries the
// reference enumeration visits, in what order and under what path, for a nested
// Release and for the one a synthesized boundary holds. The walk descends through
// the shared instance-tree walk, so a change to the order that walk visits
// children in moves every row.
func TestBoundaryComponentReferencesWalkOrderAndPaths(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		document string
		want     string
	}{
		{"nested", nestedReferenceWalkRelease, `id="api" scope="zeta" component="" keys=["components" "api"]
id="worker" scope="zeta/mid" component="" keys=["components" "worker"]
id="job" scope="zeta/mid/leaf" component="" keys=["components" "job"]
id="cron" scope="zeta/mid/alpha-leaf" component="" keys=["components" "cron"]
id="gate" scope="zeta/beta" component="" keys=["components" "gate"]
id="web" scope="alpha" component="" keys=["components" "web"]`},
		{"synthesized top-level boundary", topLevelReferenceWalkRelease, `id="web" scope="" component="web" keys=[]
id="api" scope="" component="api" keys=[]`},
	}
	for _, c := range cases {
		if got := renderedReferenceWalk(t, c.document); got != c.want {
			t.Errorf("%s:\n got:\n%s\nwant:\n%s", c.name, got, c.want)
		}
	}
}
