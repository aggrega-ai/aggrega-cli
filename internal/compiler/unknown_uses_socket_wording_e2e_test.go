// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package compiler_test

import (
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/pipeline/pipelinetest"
	aerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
)

// A socket an entity does not declare is one condition, and an author reads one
// wording for it whichever position wrote the socket: the entity that owns the
// surface and the socket come first, as quoted values, then the sockets the
// entity declares, and the advice names the edit. The rows cover a typed
// attachment at each scope, an entry inheriting its type, an attachment inside a
// sub-aggregate module, and a Release edge into a module node's component.

// socketFinding asserts every unknown-socket finding the build refused with
// carries the shared detail and advice, and that one names socket.
func socketFinding(t *testing.T, err error, socket string) {
	t.Helper()
	if !errors.Is(err, resolver.ErrUnknownUsesSocket()) {
		t.Fatalf("want the unknown-socket condition; got: %s", aerrors.CauseChain(err))
	}
	detail := regexp.MustCompile(`^"[^"]+", "` + regexp.QuoteMeta(socket) + `"(, |$)`)
	named := 0
	for _, finding := range collectResolverErrors(err) {
		if !errors.Is(finding, resolver.ErrUnknownUsesSocket()) {
			continue
		}
		if !detail.MatchString(finding.Message) {
			continue
		}
		named++
		if !strings.Contains(finding.Advice, "Name a socket the entity's usesSchema declares") {
			t.Errorf("finding advice = %q; want the shared remedy", finding.Advice)
		}
		if strings.Contains(finding.Message, "not defined in") || strings.Contains(finding.Message, "has no usesSchema") {
			t.Errorf("finding detail %q is the retired second wording", finding.Message)
		}
	}
	if named == 0 {
		t.Fatalf("no unknown-socket finding opens with the owner and the socket %q: %v",
			socket, collectResolverErrors(err))
	}
}

func TestEveryPositionReportsAnUndeclaredUsesSocketInOneWording(t *testing.T) {
	t.Parallel()

	for _, entry := range inheritedEntries {
		t.Run(entry.name, func(t *testing.T) {
			t.Parallel()
			_, err := pipelinetest.BuildE(t, inheritedWorkspace(t, "", entry.typed, map[string]string{
				"features/shared-backend.yaml": storeOnlyFeature,
			}))
			socketFinding(t, err, "backend")
		})
	}
	for _, row := range []struct{ name, release, socket string }{
		{"a subsystem-wide attachment", "release-contrib-subsystem.yaml", "bogus-subsystem-socket"},
		{"a boundary-wide attachment", "release-contrib-boundary.yaml", "bogus-boundary-socket"},
		{"a Release boundary-component attachment", "release-contrib-component.yaml", "bogus-component-socket"},
		{"an attachment inside a sub-aggregate module", "release-contrib-module.yaml", "bogus-module-socket"},
		{"a Release edge into a module node's component", "release-relsocket.yaml", "nonexistent-socket"},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			_, err := pipelinetest.BuildE(t, subaggCoverageInput(row.release))
			socketFinding(t, err, row.socket)
		})
	}
}
