// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package compiler_test

import (
	"errors"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/pipeline/pipelinetest"
	aerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
)

// A Release entry that configures an attachment the Aggregate declares and
// leaves the type out wires sockets on the Feature the attachment carries once
// merged, so what it wires is measured against that Feature exactly as when the
// entry names it. The fixtures are the inherited-type pair beside this file,
// written with the entry naming the type and with the entry inheriting it.

// storeOnlyFeature is core/shared-backend declaring a store socket and no
// backend socket, so the entry's backend dependency block wires a socket the
// Feature does not declare.
const storeOnlyFeature = `apiVersion: aggrega.ai/v1beta1
kind: Feature
metadata:
  name: core/shared-backend
  version: "1.0.0"
spec:
  interoperability:
    conflictsWith: []
  usesSchema:
    store:
      selector: "component.aggrega.ai/type=stateful-server"
      inject: [env]
`

// releaseEntryUses is where the Release entry's dependency block sits for api.
const releaseEntryUses = ".spec.boundaries.cluster.components.api.features.shared_backend.uses"

// TestAReleaseEntryInheritingItsTypeWiresOnlyItsFeaturesSockets proves the
// sockets a Release entry's dependency block wires are measured against the
// Feature the attachment carries, whether the entry names that Feature or
// inherits it from the Aggregate: wiring a socket the Feature does not declare
// halts with the unknown-socket condition at the entry's socket, and wiring one
// it declares builds.
//
// 🔴 PLANTED DEFECT: judge the entry by the type it writes alone — the
// inherited row builds, because an entry writing no type names no Feature to
// read a socket set from.
func TestAReleaseEntryInheritingItsTypeWiresOnlyItsFeaturesSockets(t *testing.T) {
	t.Parallel()

	for _, entry := range inheritedEntries {
		t.Run(entry.name+"/a socket the Feature does not declare", func(t *testing.T) {
			t.Parallel()
			_, err := pipelinetest.BuildE(t, inheritedWorkspace(t, "", entry.typed, map[string]string{
				"features/shared-backend.yaml": storeOnlyFeature,
			}))
			if !errors.Is(err, resolver.ErrUnknownUsesSocket()) {
				t.Fatalf("want the unknown-socket condition for the backend socket core/shared-backend does not declare; got: %s",
					aerrors.CauseChain(err))
			}
			var findings []*resolver.ResolverError
			for _, violation := range collectResolverErrors(err) {
				if errors.Is(violation, resolver.ErrUnknownUsesSocket()) {
					findings = append(findings, violation)
				}
			}
			if len(findings) != 1 {
				t.Fatalf("the refusal carries %d unknown-socket finding(s); want exactly one: %s",
					len(findings), aerrors.CauseChain(err))
			}
			if got, want := findings[0].Field, releaseEntryUses+".backend"; got != want {
				t.Errorf("the finding is positioned at %q; want the entry's socket %q", got, want)
			}
		})
	}
	t.Run("the Release entry inherits the type/a socket the Feature declares", func(t *testing.T) {
		t.Parallel()
		pipelinetest.Build(t, inheritedWorkspace(t, "", false, nil))
	})
}
