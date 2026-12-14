// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package topology_test

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/pipeline/pipelinetest"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/topology"
)

// identityConsumer is the shared consumer with an infra schema on its
// `databases` socket, so a Release entry's infra has a contract to merge under.
var identityConsumer = strings.Replace(aliasConsumer,
	"    databases:\n      selector: \"component.aggrega.ai/type=stateful-server\"\n",
	"    databases:\n      selector: \"component.aggrega.ai/type=stateful-server\"\n"+
		"      infraSchema:\n        pool_size: { type: integer }\n", 1)

// identityRelease is a Release configuring the consumer `user` inside the
// module `o`, on the connection under the alias `main`, naming its target as
// named and giving it a pool size.
func identityRelease(named string) string {
	return `apiVersion: aggrega.ai/v1beta1
kind: Release
metadata:
  name: export-release
  environment: local
  version: "1.0.0"
spec:
  aggregate: ./aggregate.yaml
  manifest: alias-manifest
  boundaries:
    cluster:
      directory: ./dist/cluster
      aggregates:
        o:
          components:
            user:
              uses:
                databases:
                  main:
                    target: ` + named + `
                    infra:
                      pool_size: 50
      components:
        app: {}
`
}

// TestReleaseEntryNamingTheCompositionIdentityConfiguresTheConnection drives a
// Release entry for a module component's connection through the real build.
// Each row names the entry's target a different way; the module's own document
// writes userTarget. A target the document wrote, and the identity the
// connection's component carries in the composition, configure the connection;
// any other name is a redirection and is refused.
func TestReleaseEntryNamingTheCompositionIdentityConfiguresTheConnection(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		userTarget string
		named      string
		configures bool
	}{
		{name: "the local spelling", userTarget: "peer", named: "peer", configures: true},
		{name: "the identity in the composition", userTarget: "peer", named: "o.peer", configures: true},
		{name: "another component", userTarget: "peer", named: "app"},
		{name: "an exported alias as the module wrote it", userTarget: "inner.primary", named: "inner.primary", configures: true},
		{name: "the identity an exported alias resolves to", userTarget: "inner.primary", named: "o.inner.store", configures: true},
		{name: "the exported alias spelled as a path in the composition", userTarget: "inner.primary", named: "o.inner.primary"},
		{name: "a third component beside an exported alias", userTarget: "inner.primary", named: "o.peer"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			in := writeExportWorkspace(t, exportCase{outer: true, userTarget: tc.userTarget})
			for path, body := range map[string]string{
				in.ReleasePath: identityRelease(tc.named),
				strings.TrimSuffix(in.ReleasePath, "release.yaml") + "catalog/components/consumer.yaml": identityConsumer,
			} {
				if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
					t.Fatalf("write %s: %v", path, err)
				}
			}

			res, err := pipelinetest.BuildE(t, in)
			if !tc.configures {
				if !errors.Is(err, topology.ErrReleaseEdgeRetarget()) {
					t.Fatalf("a Release naming %q redirects the connection and must halt with ErrReleaseEdgeRetarget; got %v", tc.named, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("a Release naming %q configures the connection and must build; got %v", tc.named, err)
			}
			for _, e := range res.IRGraph.Spec.Edges {
				if e.Source != "o.user" || e.Alias != "main" {
					continue
				}
				got, held := e.Infra.Get("pool_size")
				if !held || got != 50 && got != int64(50) && got != float64(50) {
					t.Fatalf("the entry's infra is not on the connection; pool_size = %v (held %v)", got, held)
				}
				return
			}
			t.Fatal("the graph holds no connection from o.user under the alias main")
		})
	}
}
