// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package externalinputs_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/externalinputs"
)

// errPluginFailure stands for the failure a plugin reported after meeting the
// declines; its text is all the heading reads of it.
var errPluginFailure = errors.New("the plugin could not load a schema it asked for")

// declined returns the refusal a frozen service gives a fetch of url.
func declined(t *testing.T, svc *externalinputs.Service, url string) error {
	t.Helper()
	_, err := svc.Fetch(context.Background(), url, "provider/relaying")
	if !errors.Is(err, externalinputs.ErrAcquisitionDisabled()) {
		t.Fatalf("the frozen service did not decline %s: %v", url, err)
	}
	return err
}

// TestHeadedByDeclinesOpensWithEachDistinctDeclineInOrder heads a failure with
// two declined references, the first of them met twice, and requires the text to
// open with each decline once, in the order they were met, before the failure.
func TestHeadedByDeclinesOpensWithEachDistinctDeclineInOrder(t *testing.T) {
	svc := externalinputs.NewService(t.TempDir(), false, nil, nil)
	first := declined(t, svc, "https://fixtures.invalid/first.json")
	again := declined(t, svc, "https://fixtures.invalid/first.json")
	second := declined(t, svc, "https://fixtures.invalid/second.json")

	line := cerrors.CauseChain(externalinputs.HeadedByDeclines(errPluginFailure, []error{first, again, second}))

	want := first.Error() + "; " + second.Error() + ": " + errPluginFailure.Error()
	if !strings.HasPrefix(line, want) {
		t.Errorf("the headed failure does not open with each decline once, in order, then the failure:\n got: %s\nwant: %s", line, want)
	}
}

// TestHeadedByDeclinesLeavesAFailureWithNoDecline requires a failure headed by
// no decline to come back as it was handed in, and no failure to stay none.
func TestHeadedByDeclinesLeavesAFailureWithNoDecline(t *testing.T) {
	svc := externalinputs.NewService(t.TempDir(), false, nil, nil)
	_, schemeRefusal := svc.Fetch(context.Background(), "ftp://fixtures.invalid/x.json", "provider/relaying")
	if !errors.Is(schemeRefusal, externalinputs.ErrSchemeNotAllowed()) {
		t.Fatalf("the service did not refuse the scheme: %v", schemeRefusal)
	}
	for _, tc := range []struct {
		name     string
		refusals []error
	}{
		{"no refusal", nil},
		{"a refusal that is not a decline", []error{schemeRefusal}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := externalinputs.HeadedByDeclines(errPluginFailure, tc.refusals); got != errPluginFailure {
				t.Errorf("a failure no decline preceded came back as %v, want the failure itself", got)
			}
		})
	}
	if got := externalinputs.HeadedByDeclines(nil, []error{declined(t, svc, "https://fixtures.invalid/x.json")}); got != nil {
		t.Errorf("no failure came back as %v, want none", got)
	}
}
