// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

// A component type may declare a presence mandate: the Feature type every
// component of that type must attach, under any name. The release-scoped validate
// verb prints each finding through the one formatter, so a finding for an
// unsatisfied mandate must open with its category and short code the way the
// same finding does when a pull or a build reports it.

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compilerops"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

const presenceMandateType = "core/proof-injector"

// presenceMandateManifest is the clean manifest plus the mapping the demanded
// Feature type needs, so the twin that attaches it passes whole.
const presenceMandateManifest = cliCleanManifest + `    features:
      type:
        ` + presenceMandateType + `: proof-injector-patcher:1.0.0
`

const presenceMandateAggregate = cliBackendAggregate

// presenceMandateAggregateAttaching is the Aggregate with a Feature of the
// demanded type attached under a name no slot declares.
const presenceMandateAggregateAttaching = cliBackendAggregate + `      features:
        observability:
          type: ` + presenceMandateType + `
`

// presenceMandateCatalog copies the fullstack catalog into a temporary tree and
// gives the api-server Component the mandate annotation.
func presenceMandateCatalog(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "catalog")
	if err := os.CopyFS(root, os.DirFS(cliFullstackCatalogDir(t))); err != nil {
		t.Fatalf("copy catalog: %v", err)
	}
	path := filepath.Join(root, "base", "components", "api-server.yaml")
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read component: %v", err)
	}
	const anchor = "  version: \"1.0.0\"\n"
	if !bytes.Contains(source, []byte(anchor)) {
		t.Fatalf("the component no longer carries %q; the splice would be silently inert", anchor)
	}
	block := anchor + "  annotations:\n    features.aggrega.ai/requiredType.monitoring: " + presenceMandateType + "\n"
	if err := os.WriteFile(path, bytes.Replace(source, []byte(anchor), []byte(block), 1), 0o600); err != nil {
		t.Fatalf("write component: %v", err)
	}
	return root
}

// runPresenceMandateValidate validates a Release over the spliced catalog and
// returns the printed findings and the returned error.
func runPresenceMandateValidate(t *testing.T, aggregate, verbosity string) (printed string, err error) {
	t.Helper()
	root := t.TempDir()
	writeFixture(t, filepath.Join(root, "aggregate.yaml"), aggregate)
	writeFixture(t, filepath.Join(root, "manifest.yaml"), presenceMandateManifest)
	releasePath := filepath.Join(root, "release.yaml")
	writeFixture(t, releasePath, cliDefaultRelease)
	rw, rerr := workspaceconfig.Resolve(root, root)
	if rerr != nil {
		t.Fatalf("resolve workspace: %v", rerr)
	}
	var diag, out bytes.Buffer
	err = validateRelease(context.Background(), rw, releasePath, []string{presenceMandateCatalog(t)}, verbosity, false, false, &diag, &out)
	return diag.String() + out.String(), err
}

// presenceMandateHead is the head the finding opens with, read from the
// condition's own short code and the category the rendered finding carries.
func presenceMandateHead(t *testing.T) string {
	t.Helper()
	code, ok := cerrors.ShortCodeOf(resolver.ErrMissingRequiredFeature())
	if !ok {
		t.Fatalf("the presence-mandate condition carries no short code")
	}
	return cerrors.Head(cerrors.DeveloperError, code)
}

func TestValidateReleasePresenceMandateFindingOpensWithItsCode(t *testing.T) {
	want := presenceMandateHead(t)

	t.Run("detailed", func(t *testing.T) {
		printed, err := runPresenceMandateValidate(t, presenceMandateAggregate, compilerops.VerbosityDetailed)
		if err == nil {
			t.Fatalf("an unsatisfied presence mandate must fail the Release; printed:\n%s", printed)
		}
		if !strings.Contains(printed, resolver.ErrMissingRequiredFeature().Error()) {
			t.Fatalf("the findings must name the presence-mandate condition; printed:\n%s", printed)
		}
		var opens bool
		for _, line := range strings.Split(printed, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), want) {
				opens = true
				break
			}
		}
		if !opens {
			t.Errorf("a finding must open with %q; printed:\n%s", want, printed)
		}
	})

	t.Run("concise", func(t *testing.T) {
		printed, err := runPresenceMandateValidate(t, presenceMandateAggregate, compilerops.VerbosityConcise)
		if err == nil {
			t.Fatalf("an unsatisfied presence mandate must fail the Release; printed:\n%s", printed)
		}
		const marker = "first: "
		_, after, found := strings.Cut(printed+"\n"+err.Error(), marker)
		if !found {
			t.Fatalf("the concise form must carry a %q line; printed:\n%s\nerr: %v", marker, printed, err)
		}
		if !strings.HasPrefix(firstLine(after), want) {
			t.Errorf("the concise first finding must open with %q; got %q", want, firstLine(after))
		}
	})

	t.Run("the clean twin attaches the demanded type and raises no such finding", func(t *testing.T) {
		printed, err := runPresenceMandateValidate(t, presenceMandateAggregateAttaching, compilerops.VerbosityDetailed)
		if err != nil && errors.Is(err, resolver.ErrMissingRequiredFeature()) {
			t.Errorf("an attached Feature of the demanded type must satisfy the mandate; err: %v", err)
		}
		if strings.Contains(printed, resolver.ErrMissingRequiredFeature().Error()) {
			t.Errorf("an attached Feature of the demanded type must satisfy the mandate; printed:\n%s", printed)
		}
		if err != nil {
			t.Errorf("the twin must validate clean; err: %v\nprinted:\n%s", err, printed)
		}
	})
}
