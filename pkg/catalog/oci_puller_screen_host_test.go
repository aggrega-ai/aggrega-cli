// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package catalog

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// hostRecordingScreen is a RetractionScreen that keeps every reference it is asked
// to screen, so a test reads which registry host the discovery step screened.
type hostRecordingScreen struct {
	mu         sync.Mutex
	references []string
}

func (s *hostRecordingScreen) ScreenVersions(reference string, tags []string) ([]string, []VersionExclusion) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.references = append(s.references, reference)
	return tags, nil
}

func (*hostRecordingScreen) ReportSelection(string, string, []VersionExclusion) {}
func (*hostRecordingScreen) ReportPinned(string, string)                        {}

// tagListingRegistry is a loopback registry that answers every tag listing with one
// version and records the paths it was asked for.
type tagListingRegistry struct {
	host string
	mu   sync.Mutex
	hits []string
}

func newTagListingRegistry(t *testing.T) *tagListingRegistry {
	t.Helper()
	r := &tagListingRegistry{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		r.hits = append(r.hits, req.URL.Path)
		r.mu.Unlock()
		if strings.HasSuffix(req.URL.Path, "/tags/list") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"name":"x","tags":["1.0.0"]}`))
			return
		}
		http.NotFound(w, req)
	}))
	t.Cleanup(srv.Close)
	r.host = strings.TrimPrefix(srv.URL, "http://")
	return r
}

func (r *tagListingRegistry) asked() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.hits...)
}

// TestScreenedPullEntrypointsBindOnlyTheDefaultRegistry pins the host a withdrawal
// screen covers. A bare identity resolves from the workspace's default registry
// alone, because none of the three pull entrypoints takes a registry argument, so
// the screen is consulted for that one host and a second registry is never reached.
// A pull entrypoint that began taking a registry would route a reference to a host
// the screen does not follow, and this test would see the reference leave the
// default host.
func TestScreenedPullEntrypointsBindOnlyTheDefaultRegistry(t *testing.T) {
	hostA := newTagListingRegistry(t)
	hostB := newTagListingRegistry(t)
	screen := &hostRecordingScreen{}
	puller := NewOCIPullerWithRetractionScreen(workspaceconfig.Config{DefaultRegistry: hostA.host}, screen)
	if puller == nil {
		t.Fatal("no puller for an online workspace")
	}
	ctx := context.Background()

	// Each pull proceeds past discovery to a manifest the registry does not hold;
	// the refusal is not under test, the reference discovery screened is.
	entrypoints := []struct {
		name string
		pull func()
	}{
		{"PullEntity", func() { _, _, _ = puller.(EntityPuller).PullEntity(ctx, "svc", "Component", "") }},
		{"PullLibrary", func() { _, _, _ = puller.(LibraryPuller).PullLibrary(ctx, "lib", "SchemaLibrary", "") }},
		{"PullAggregate", func() { _, _, _ = puller.(AggregatePuller).PullAggregate(ctx, "app", "") }},
	}
	for _, ep := range entrypoints {
		before := len(screen.references)
		ep.pull()
		if len(screen.references) != before+1 {
			t.Fatalf("%s: the screen was asked %d times; want once", ep.name, len(screen.references)-before)
		}
	}
	for _, ref := range screen.references {
		if !strings.HasPrefix(ref, hostA.host+"/") {
			t.Errorf("the screen was asked about %q; want a reference under the default registry %s", ref, hostA.host)
		}
	}
	if got := hostB.asked(); len(got) != 0 {
		t.Errorf("a registry other than the default was reached: %v", got)
	}
	if got := hostA.asked(); len(got) == 0 {
		t.Error("the default registry was never reached: the test observed nothing")
	}
}
