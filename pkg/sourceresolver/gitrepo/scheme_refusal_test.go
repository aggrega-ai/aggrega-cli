// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package gitrepo

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/sourceresolver"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/transport"
	transportclient "github.com/go-git/go-git/v5/plumbing/transport/client"
)

// refusingClone fails the test when the adapter reaches a clone.
func refusingClone(t *testing.T) cloneFunc {
	t.Helper()
	return func(context.Context, string, string, *http.Client, transport.AuthMethod) (*git.Repository, error) {
		t.Error("the adapter reached a clone for a URL no transport reads")
		return nil, errors.New("clone reached")
	}
}

// TestResolveRefusesAnUnreadableSchemeBeforeCloning asserts that a URL whose
// scheme no go-git transport reads is refused with the schemes the adapter
// reads, and that no clone starts.
func TestResolveRefusesAnUnreadableSchemeBeforeCloning(t *testing.T) {
	for _, url := range []string{
		"git+ssh://example.invalid/org/repo",
		"git+https://example.invalid/org/repo.git",
	} {
		_, err := (&adapter{clone: refusingClone(t)}).Resolve(context.Background(), sourceresolver.SourceSpec{
			Kind:          Kind,
			URL:           url,
			WorkspaceRoot: t.TempDir(),
			CacheDir:      ".aggrega/cache",
			Client:        &http.Client{},
		})
		var refusal *UnreadableSchemeError
		if !errors.As(err, &refusal) {
			t.Fatalf("%s: err = %v; want an *UnreadableSchemeError", url, err)
		}
		if want := url[:strings.Index(url, "://")]; refusal.Scheme != want {
			t.Errorf("%s: refused scheme = %q; want %q", url, refusal.Scheme, want)
		}
		for _, want := range []string{"https", "http", "ssh", "git"} {
			found := false
			for _, got := range refusal.Readable {
				found = found || got == want
			}
			if !found {
				t.Errorf("%s: refusal lists %v; want %s among them", url, refusal.Readable, want)
			}
		}
	}
}

// TestResolveReachesTheCloneForEveryReadableScheme asserts the pre-clone check
// leaves each scheme the adapter reads, and the scheme-less spellings, alone.
func TestResolveReachesTheCloneForEveryReadableScheme(t *testing.T) {
	for _, url := range []string{
		"https://example.invalid/o/r.git", "http://example.invalid/o/r.git",
		"ssh://git@example.invalid/o/r.git", "git://example.invalid/o/r.git",
		"file:///srv/r", "git@example.invalid:o/r.git", "/srv/r",
	} {
		reached := false
		clone := func(context.Context, string, string, *http.Client, transport.AuthMethod) (*git.Repository, error) {
			reached = true
			return nil, errors.New("stop")
		}
		_, _ = (&adapter{clone: clone}).Resolve(context.Background(), sourceresolver.SourceSpec{
			Kind: Kind, URL: url, WorkspaceRoot: t.TempDir(), CacheDir: ".aggrega/cache", Client: &http.Client{},
		})
		if !reached {
			t.Errorf("%s: the clone was not reached", url)
		}
	}
}

// TestReadableSchemesAreRegisteredTransports cross-checks the adapter's own
// list of readable schemes against the transports go-git registers.
func TestReadableSchemesAreRegisteredTransports(t *testing.T) {
	for _, s := range readableSchemes {
		if _, ok := transportclient.Protocols[s]; !ok {
			t.Errorf("scheme %q is listed as readable but go-git registers no transport for it", s)
		}
	}
}

// TestMapGitErrorFallbackClaimsNoFetchCondition asserts an unrecognised clone
// failure is not reported as the network being unreachable.
func TestMapGitErrorFallbackClaimsNoFetchCondition(t *testing.T) {
	cause := errors.New("some failure no rule names")
	err := mapGitError(sourceresolver.SourceSpec{Kind: Kind, URL: "https://example.invalid/o/r"}, cause)
	if errors.Is(err, sourceresolver.ErrFetchNetworkUnreachable()) {
		t.Errorf("fallback claims network unreachable: %v", err)
	}
	if !errors.Is(err, cause) {
		t.Errorf("fallback lost its cause: %v", err)
	}
	netErr := mapGitError(sourceresolver.SourceSpec{Kind: Kind, URL: "https://example.invalid/o/r"}, errors.New("dial: no such host"))
	if !errors.Is(netErr, sourceresolver.ErrFetchNetworkUnreachable()) {
		t.Errorf("a no-such-host failure lost its network identity: %v", netErr)
	}
}
