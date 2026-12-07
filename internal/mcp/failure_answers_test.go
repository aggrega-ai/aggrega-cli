// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package mcp

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/topology"
	"github.com/aggrega-ai/aggrega-cli/internal/pullops"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
)

// TestDependencyFailuresAnswerWithEachFindingAndItsRemedy drives a placement
// group through the answers of the pull tool and of the build tool that fills
// first, and holds each to stating every finding with its remedy. Reverting
// either answer to the failure's own text leaves a header and a count.
func TestDependencyFailuresAnswerWithEachFindingAndItsRemedy(t *testing.T) {
	finding := func(entity string) *resolver.ResolverError {
		return &resolver.ResolverError{
			Entity: entity, Field: ".spec.components", Message: "named in no boundary",
			Advice: "Name it under a boundary's `components`.", Err: topology.ErrUnplacedComponent(),
		}
	}
	findings := []*resolver.ResolverError{finding("Aggregate a"), finding("Aggregate b")}
	failure := fmt.Errorf("topology construction: %w", &resolver.MultiResolverError{
		Entity: "component placement", Summary: "2 placement violation(s)",
		Sentinel: topology.ErrUnplacedComponent(), Violations: findings,
	})
	check := func(t *testing.T, surface string, res *callToolResult) {
		t.Helper()
		if !res.IsError {
			t.Fatalf("%s did not fail", surface)
		}
		text := res.Content[0].Text
		for _, f := range findings {
			if !strings.Contains(text, f.Error()) || !strings.Contains(text, f.Advice) {
				t.Errorf("%s answers %q, which lacks the finding %q with its remedy", surface, text, f.Error())
			}
		}
	}

	s, root, dirs, releasePath := pullWorkspace(t)
	s.resolveDependencies = func(context.Context, pullops.Config) (pullops.Result, error) {
		return pullops.Result{}, failure
	}
	check(t, "the pull tool", callPull(t, s, pullArgs{Release: releasePath, WorkspaceRoot: root, CatalogDirs: dirs}))
	check(t, "the build tool", callTool(t, s, "build", buildArgs{
		Release: releasePath, WorkspaceRoot: root, CatalogDirs: dirs, AutoPull: true}))
}
