// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package compiler_test

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/analyzer"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/pipeline/pipelinetest"
	aerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// A connection a Release entry's dependency block draws is the Release's to
// correct, whether the entry names its attachment's type or inherits it from the
// attachment of the same name the Aggregate declares: a finding about the
// connection names the Release and the connection's entry under the Release's
// entry for the component. Each fixture's one fault is a connection whose target
// the attached Feature's socket selector refuses.

// queueSelectorOverrides is the catalog in which core/api declares no backend
// socket of its own and core/shared-backend's backend socket admits only a
// queue, which db is not.
var queueSelectorOverrides = map[string]string{
	"components/api.yaml":          apiComponent(""),
	"features/shared-backend.yaml": sharedBackendFeature("component.aggrega.ai/type=queue"),
}

// selectorFinding builds in and returns the one selector finding its refusal
// carries, as the file it names and the locator it is positioned at.
func selectorFinding(t *testing.T, in pipelinetest.Input) (file, locator string) {
	t.Helper()
	_, err := pipelinetest.BuildE(t, in)
	if !errors.Is(err, analyzer.ErrSelectorViolation()) {
		t.Fatalf("want the selector violation the Feature's socket declares; got: %s", aerrors.CauseChain(err))
	}
	findings := pipelinetest.Findings(err, analyzer.ErrSelectorViolation())
	if len(findings) != 1 {
		t.Fatalf("the refusal carries %d selector finding(s); want exactly one: %s", len(findings), aerrors.CauseChain(err))
	}
	source := findings[0].Source()
	return filepath.Base(source.File), source.Locator
}

// TestAConnectionAReleaseEntryDrawsIsReportedInTheRelease proves a finding
// about a connection a Release entry's dependency block drew names the Release
// and the connection's entry under the Release's entry for the component,
// whether the entry names the attachment's type or inherits it, and that a
// connection the Aggregate's own attachment block draws is still reported in
// the Aggregate.
//
// 🔴 PLANTED DEFECT: position every connection an attachment drew at the first
// block declaring the attachment's name — both Release rows name aggregate.yaml,
// because the Aggregate declares the attachment the entry configures.
func TestAConnectionAReleaseEntryDrawsIsReportedInTheRelease(t *testing.T) {
	t.Parallel()

	for _, entry := range inheritedEntries {
		t.Run(entry.name, func(t *testing.T) {
			t.Parallel()
			file, locator := selectorFinding(t, inheritedWorkspace(t, "", entry.typed, queueSelectorOverrides))
			if want := releaseEntryUses + ".backend.primary"; file != "release.yaml" || locator != want {
				t.Errorf("the finding is positioned at %s %s; want release.yaml %s", file, locator, want)
			}
		})
	}
	t.Run("control: the Aggregate's own attachment block draws the connection", func(t *testing.T) {
		t.Parallel()
		in := writeNoTypeWorkspace(t, componentOwnRoute("core/shared-backend"))
		in.CatalogPaths = []string{inheritedCatalog(t, queueSelectorOverrides)}
		file, locator := selectorFinding(t, in)
		if want := ".spec.components.api.features.shared_backend.uses.backend.primary"; file != "aggregate.yaml" || locator != want {
			t.Errorf("the finding is positioned at %s %s; want aggregate.yaml %s", file, locator, want)
		}
	})
}

// bothBlocksAggregate declares api's shared_backend attachment with a
// dependency block of its own, drawing the connection own to target, beside db
// and a second core/api component, cache, which is not a stateful server.
func bothBlocksAggregate(target string) string {
	return noTypeAggregate("      features:\n        shared_backend:\n"+typeLine("core/shared-backend", 10)+
		indent("uses:\n  backend:\n    own:\n      target: "+target+"\n", 10)) +
		"    cache:\n      type: core/api\n"
}

// bothBlocksRelease is the Release entry for api configuring that attachment
// without naming its type and drawing the connection primary to target, with
// db and cache placed beside it.
func bothBlocksRelease(target string) string {
	return `apiVersion: aggrega.ai/v1beta1
kind: Release
metadata:
  name: no-type-release
  environment: local
  version: "1.0.0"
spec:
  aggregate: ./aggregate.yaml
  manifest: ./manifest.yaml
  boundaries:
    cluster:
      directory: ./dist/cluster
      components:
        api:
          features:
            shared_backend:
              uses:
                backend:
                  primary:
                    target: ` + target + `
        db: {}
        cache: {}
`
}

// TestEachConnectionOneAttachmentDrawsIsReportedAtItsOwnBlock proves that when
// both the Aggregate's block and the Release's entry write a dependency block
// for one attachment, a finding about a connection names the block that drew
// it. Each row draws one connection the Feature's socket refuses and one it
// admits; the refused one is the row's single fault.
//
// 🔴 PLANTED DEFECT: look a connection's origin up by the attachment's name
// alone — one of the two rows names the other document, because the two blocks
// share the name.
func TestEachConnectionOneAttachmentDrawsIsReportedAtItsOwnBlock(t *testing.T) {
	t.Parallel()

	for _, row := range []struct {
		name                         string
		aggregateTarget, entryTarget string
		file, locator                string
	}{
		{
			name:            "the Aggregate's connection is refused",
			aggregateTarget: "cache", entryTarget: "db",
			file: "aggregate.yaml", locator: ".spec.components.api.features.shared_backend.uses.backend.own",
		},
		{
			name:            "the Release entry's connection is refused",
			aggregateTarget: "db", entryTarget: "cache",
			file: "release.yaml", locator: releaseEntryUses + ".backend.primary",
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			in := writeNoTypeWorkspace(t, noTypeWorkspace{
				bothBlocksAggregate(row.aggregateTarget), bothBlocksRelease(row.entryTarget),
				noTypeTypeMappedManifest, noTypeCatalog,
			})
			in.CatalogPaths = []string{inheritedCatalog(t, map[string]string{"components/api.yaml": apiComponent("")})}
			file, locator := selectorFinding(t, in)
			if file != row.file || locator != row.locator {
				t.Errorf("the finding is positioned at %s %s; want %s %s", file, locator, row.file, row.locator)
			}
		})
	}
}
