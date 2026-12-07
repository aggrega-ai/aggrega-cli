// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	"errors"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// A condition's registered sentence states the fault; the remedy is supplied
// where the condition is raised, because a remedy that fits one raise is wrong
// at the next. These tests read the advice at the raise, through the finding's
// accessors, for the resolver's conditions whose raise paths used to rely on the
// sentence for it.

// findingsIn returns the findings an error carries, whether it is one finding or
// a group of them.
func findingsIn(t *testing.T, err error) []*ResolverError {
	t.Helper()
	var multi *MultiResolverError
	if errors.As(err, &multi) {
		return multi.Violations
	}
	var one *ResolverError
	if errors.As(err, &one) {
		return []*ResolverError{one}
	}
	t.Fatalf("the error carries no finding: %v", err)
	return nil
}

// requireAdvice fails unless the finding carries advice containing want, both on
// its Advice field and in the line it renders.
func requireAdvice(t *testing.T, finding *ResolverError, want string) {
	t.Helper()
	if !strings.Contains(finding.Advice, want) {
		t.Errorf("finding advice = %q; want it to carry %q", finding.Advice, want)
	}
	if !strings.Contains(finding.Error(), want) {
		t.Errorf("finding renders %q; want it to carry %q", finding.Error(), want)
	}
}

func TestADuplicatedBoundaryComponentCarriesItsRemedyAtTheRaise(t *testing.T) {
	t.Parallel()
	_, err := LoadReleaseFromBytes([]byte(dupBoundaryRelease), "release.yaml")
	if !errors.Is(err, ErrDuplicateBoundaryComponent()) {
		t.Fatalf("want ErrDuplicateBoundaryComponent; got %v", err)
	}
	for _, finding := range findingsIn(t, err) {
		requireAdvice(t, finding, "Declare the component in exactly one boundary")
	}
}

func TestAReleaseChainComposingBothRoutingKeysCarriesItsRemedyAtTheRaise(t *testing.T) {
	t.Parallel()
	const base = `apiVersion: aggrega.ai/v1beta1
kind: Release
metadata:
  name: base-release
  environment: prod
  version: "1.0.0"
spec:
  aggregate: fold-app
  manifest: prod-manifest
  boundaries:
    edge:
      components:
        web:
          infra:
            replicas: 3
`
	const child = `apiVersion: aggrega.ai/v1beta1
kind: Release
metadata:
  name: child-release
  environment: local
  version: "1.0.0"
spec:
  extends: ./base.yaml
  components:
    web:
      infra:
        replicas: 1
`
	dir := t.TempDir()
	head := writeFoldChain(t, dir, foldFixture{"child.yaml", child}, foldFixture{"base.yaml", base})
	_, _, err := ResolveReleaseExtends("", dir, head)
	if !errors.Is(err, ErrReleaseChainComposesBothRoutingKeys()) {
		t.Fatalf("want ErrReleaseChainComposesBothRoutingKeys; got %v", err)
	}
	for _, finding := range findingsIn(t, err) {
		requireAdvice(t, finding, "Declare one routing shape across the chain")
	}
}

func TestAnInvalidParameterReferenceCarriesTheRemedyOfTheWayItFailed(t *testing.T) {
	t.Parallel()
	const unparsed = "spec:\n  components:\n    api:\n      values:\n        region: '{{ .parameters.region '\n"
	const unexecutable = "spec:\n  components:\n    api:\n      values:\n        first: '{{ index .parameters.list 9 }}'\n"

	t.Run("a template that does not parse, through the rule", func(t *testing.T) {
		t.Parallel()
		objections := refusalsOverAuthoredText(t, []byte(unparsed))
		if len(objections) != 1 {
			t.Fatalf("the rule raised %d objection(s), want one", len(objections))
		}
		if got := objections[0].Advice(); !strings.Contains(got, "Correct the template syntax") {
			t.Errorf("objection advice = %q; want the syntax remedy", got)
		}
	})
	t.Run("a template that does not parse, through the render", func(t *testing.T) {
		t.Parallel()
		_, err := InterpolateParameters([]byte(unparsed), map[string]any{})
		var finding *ResolverError
		if !errors.As(err, &finding) || !errors.Is(finding, ErrInvalidParameterRef()) {
			t.Fatalf("want a finding under ErrInvalidParameterRef; got %v", err)
		}
		requireAdvice(t, finding, "Correct the template syntax")
	})
	t.Run("a template that parses and fails to run", func(t *testing.T) {
		t.Parallel()
		_, err := InterpolateParameters([]byte(unexecutable), map[string]any{"list": []any{1}})
		var finding *ResolverError
		if !errors.As(err, &finding) || !errors.Is(finding, ErrInvalidParameterRef()) {
			t.Fatalf("want a finding under ErrInvalidParameterRef; got %v", err)
		}
		if !strings.Contains(finding.Message, "template execution error") {
			t.Fatalf("finding message = %q; want the execution failure", finding.Message)
		}
		requireAdvice(t, finding, "declare the parameter")
		if strings.Contains(finding.Advice, "syntax") {
			t.Errorf("an execution failure carries the syntax remedy: %q", finding.Advice)
		}
	})
}

func TestAContractThatBuildsNoValidatorCarriesItsRemedyAtTheRaise(t *testing.T) {
	t.Parallel()
	const brokenPillar = "pool_size: { type: integer }\ntimeout: { type: integer, minimun: 1 }\n"
	catalog := singleTypeCatalog(socketContractComponent(t, brokenPillar, ""))
	got, halted := findingOn(guardFindings(t, catalog), ".spec.usesSchema."+contractFixtureSocket+".valueSchema")
	if !halted {
		t.Fatal("the broken contract raised no compile-failure finding")
	}
	requireAdvice(t, got, "Correct the contract where it is declared")
}

func TestADisagreeingAttachmentTypeCarriesItsRemedyAtTheRaise(t *testing.T) {
	t.Parallel()
	features := types.OrderedMap[types.FeatureInstance]{}
	features.Set("store", types.FeatureInstance{Type: "core/a:1.0.0"})
	na := normalized(t, mergeAggregate(features))
	release := mergeRelease([]boundaryDecl{{name: "edge", attachments: []namedType{{"store", "core/a:2.0.0"}}}})
	view := newNormalizedView(na, release, CatalogLookup{}, nil)
	coordinates := newCoordinateSet(view)
	objections, err := constraint.RunOnNodeAttachments[constraint.NormalizedView](
		nil, coordinates, coordinates, view, attachmentTypeAgreesAcrossDocuments)
	if err != nil {
		t.Fatalf("the attachment walk returned an error: %v", err)
	}
	if len(objections) != 1 {
		t.Fatalf("raised %d objection(s), want one", len(objections))
	}
	if got := objections[0].Advice(); !strings.Contains(got, "name the same Feature in both documents") {
		t.Errorf("objection advice = %q; want the merge remedy", got)
	}
}
