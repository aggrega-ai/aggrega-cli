// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package serve

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/topology"
	"github.com/aggrega-ai/aggrega-cli/internal/pullops"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
)

// placementGroupFailure is what a pull's topology construction fails with when
// components are placed in no boundary: a group whose own text is a header and a
// count, over findings that each carry what to change.
func placementGroupFailure() (error, []*resolver.ResolverError) {
	finding := func(entity string) *resolver.ResolverError {
		return &resolver.ResolverError{
			Entity: entity, Field: ".spec.components", Message: "named in no boundary",
			Advice: "Name it under a boundary's `components`.", Err: topology.ErrUnplacedComponent(),
		}
	}
	findings := []*resolver.ResolverError{finding("Aggregate a"), finding("Aggregate b")}
	group := &resolver.MultiResolverError{
		Entity: "component placement", Summary: "2 placement violation(s)",
		Sentinel: topology.ErrUnplacedComponent(), Violations: findings,
	}
	return fmt.Errorf("topology construction: %w", group), findings
}

func assertEachFindingWithRemedy(t *testing.T, surface, message string, findings []*resolver.ResolverError) {
	t.Helper()
	for _, f := range findings {
		if !strings.Contains(message, f.Error()) || !strings.Contains(message, f.Advice) {
			t.Errorf("%s answers %q, which lacks the finding %q with its remedy", surface, message, f.Error())
		}
	}
}

// TestDependencyFailuresAnswerWithEachFindingAndItsRemedy drives a group failure
// through the answers of the resolution and the build that fills first, over a
// resolver that fails with it, and holds each answer to stating every finding
// with its remedy. Reverting either answer's message to the failure's own text
// leaves a header and a count, and fails here.
func TestDependencyFailuresAnswerWithEachFindingAndItsRemedy(t *testing.T) {
	failure, findings := placementGroupFailure()
	seam := func(context.Context, pullops.Config) (pullops.Result, error) { return pullops.Result{}, failure }

	t.Run("resolveDependencies", func(t *testing.T) {
		ws, releaseRel := autoPullWorkspace(t)
		t.Chdir(ws)
		srv := newFillCapableServer(t, ws)
		srv.resolveDependencies = seam
		_, envelope := srv.handleResolveDependencies(context.Background(),
			resolveDependenciesParams{Release: releaseRel}, srv.progressFor(context.Background()))
		if envelope == nil {
			t.Fatal("the resolution did not fail")
		}
		assertEachFindingWithRemedy(t, "aggrega/resolveDependencies", envelope.Message, findings)
	})

	t.Run("build with autoPull", func(t *testing.T) {
		ws, releaseRel := autoPullWorkspace(t)
		srv := newFillCapableServer(t, ws)
		srv.resolveDependencies = seam
		resp, _ := driveBuildWithRawParams(t, srv, `{"release":"`+releaseRel+`","autoPull":true}`)
		if resp.Error == nil {
			t.Fatal("the build did not refuse")
		}
		assertEachFindingWithRemedy(t, "aggrega/build", resp.Error.Message, findings)
	})
}
