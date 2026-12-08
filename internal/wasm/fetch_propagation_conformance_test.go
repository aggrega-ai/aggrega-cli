// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//go:build !light

package wasm

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/rendercore"
	"github.com/aggrega-ai/aggrega-cli/internal/sourcewalk"
	"github.com/aggrega-ai/aggrega-cli/internal/wasm/embedded"
	"github.com/aggrega-ai/aggrega-cli/internal/wasmfixture"
	"github.com/aggrega-ai/aggrega-cli/pkg/externalinputs"
)

// A guest that fetches an external input receives a refused fetch as an in-band
// error envelope rather than an abort, so what a refusal does to the render is the
// guest's own decision. The plugin kits state the obligation: a refused fetch is a
// render failure to report, never a condition to mask. This file holds every guest
// the CLI embeds that imports the fetch host function to it.

const fetchHostFunction = "aggrega_fetch_external_input"

// declinedReference is the schema reference every driver below makes the guest
// request; no store pins it, so a frozen service refuses it.
const declinedReference = "https://fixtures.invalid/declined-values.schema.json"

// propagationDriver renders once through a loaded guest and returns the failure the
// render reported, or nil when the render succeeded.
type propagationDriver func(t *testing.T, plugin *Plugin) error

// fetchingGuestDrivers is the input each embedded fetching guest needs to make a
// render request the declined reference, keyed by the guest's URI leaf, with the
// reason the guest imports the fetch host function. A guest the CLI embeds that
// imports it and has no entry here fails the enumeration test, and an entry naming
// a guest that does not import it fails the same test.
var fetchingGuestDrivers = map[string]struct {
	reason string
	drive  propagationDriver
}{
	"helm": {
		reason: "resolves a chart's remote values-schema references through the pinned external-input channel",
		drive:  driveHelmRemoteSchemaRender,
	},
}

// driveHelmRemoteSchemaRender renders a chart whose values schema references a
// document outside the chart, so validating the values asks the host for it.
func driveHelmRemoteSchemaRender(t *testing.T, plugin *Plugin) error {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"Chart.yaml":         "apiVersion: v2\nname: declined\nversion: 1.0.0\n",
		"templates/cm.yaml":  "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: declined\n",
		"values.schema.json": `{"$ref":"` + declinedReference + `"}`,
	}
	listing := &rendercore.SourceListing{Root: root, RootIsDir: true}
	listing.Entries = append(listing.Entries, rendercore.SourceEntry{Path: "templates", IsDir: true})
	for _, rel := range []string{"Chart.yaml", "templates/cm.yaml", "values.schema.json"} {
		abs := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatalf("stage chart: %v", err)
		}
		if err := os.WriteFile(abs, []byte(files[rel]), 0o644); err != nil {
			t.Fatalf("stage chart: %v", err)
		}
		listing.Entries = append(listing.Entries, rendercore.SourceEntry{Path: rel})
	}
	slices.SortFunc(listing.Entries, func(a, b rendercore.SourceEntry) int { return strings.Compare(a.Path, b.Path) })
	plugin.SetSource(root, sourcewalk.NewScope(root, nil))
	return renderNodeFailure(t, plugin, rendercore.RenderNodeInput{
		Node:          rendercore.IRNodeProjection{ID: "declined"},
		SourceListing: listing,
	})
}

// renderNodeFailure calls render_node with input and returns the failure the guest
// reported in its output, or nil when it rendered.
func renderNodeFailure(t *testing.T, plugin *Plugin, input rendercore.RenderNodeInput) error {
	t.Helper()
	payload, err := input.EncodeCBOR()
	if err != nil {
		t.Fatalf("encode render_node input: %v", err)
	}
	raw, err := plugin.Call(context.Background(), "render_node", payload)
	if err != nil {
		return err
	}
	var out rendercore.RenderNodeOutput
	if err := DecodeGuestOutputCBOR("render_node", raw, &out); err != nil {
		t.Fatalf("decode render_node output: %v", err)
	}
	return GuestReturnedError(plugin.Name(), "render_node", GuestFailure{
		Message:   out.Error,
		Code:      out.ConditionCode,
		ShortCode: out.ConditionShortCode,
	})
}

// declinedFetchPropagates loads guest under a frozen external-input service that
// pins nothing, drives one render that requests an unpinned input, and returns the
// reason the guest does not hold to the contract, or nil when it fails the render
// with the refusal in the failure's text.
func declinedFetchPropagates(t *testing.T, name string, wasmBytes []byte, drive propagationDriver) error {
	t.Helper()
	svc := externalinputs.NewService(t.TempDir(), false, nil, nil)
	loader := &Loader{ExternalInputs: svc}
	plugin, err := loader.Load(context.Background(), PluginSpec{Name: name, Bytes: wasmBytes, MaxMemoryPages: 4096})
	if err != nil {
		t.Fatalf("load %s: %v", name, err)
	}
	t.Cleanup(func() { _ = plugin.Close(context.Background()) })

	failure := drive(t, plugin)
	if failure == nil {
		return fmt.Errorf("%s rendered successfully although its fetch was refused", name)
	}
	if want := externalinputs.ErrAcquisitionDisabled().Error(); !strings.Contains(failure.Error(), want) {
		return fmt.Errorf("%s failed the render without the refusal %q in its text: %v", name, want, failure)
	}
	return nil
}

// TestEveryShippedFetchingGuestPropagatesADeclinedFetch enumerates the guests the
// CLI embeds, selects those whose compiled module imports the fetch host function,
// and requires each to fail a render whose fetch was refused.
func TestEveryShippedFetchingGuestPropagatesADeclinedFetch(t *testing.T) {
	var importers []string
	for _, uri := range embedded.URIs() {
		b, ok := embedded.Lookup(uri)
		if !ok {
			t.Fatalf("embedded guest %q has no bytes", uri)
		}
		imported, err := DeriveHostFunctions(uri, b)
		if err != nil {
			t.Fatalf("derive host functions of %q: %v", uri, err)
		}
		if !slices.Contains(imported, fetchHostFunction) {
			continue
		}
		leaf := uri[strings.LastIndex(uri, "/")+1:]
		importers = append(importers, leaf)
		entry, ok := fetchingGuestDrivers[leaf]
		if !ok {
			t.Errorf("embedded guest %q imports %s and has no entry in fetchingGuestDrivers; add the input that makes it request an unpinned reference",
				uri, fetchHostFunction)
			continue
		}
		t.Run(leaf, func(t *testing.T) {
			if err := declinedFetchPropagates(t, uri, b, entry.drive); err != nil {
				t.Error(err)
			}
		})
	}
	if len(importers) == 0 {
		t.Fatal("no embedded guest imports the fetch host function; the enumeration selected nothing")
	}
	for leaf := range fetchingGuestDrivers {
		if !slices.Contains(importers, leaf) {
			t.Errorf("fetchingGuestDrivers names %q, which no embedded guest of that name imports %s from", leaf, fetchHostFunction)
		}
	}
}

// TestFetchPropagationConformanceFailsAMaskingGuest drives the conformance check
// against the fixture guest that writes a refused fetch's message into its output
// and renders on, and requires the check to report it. It is the demonstration
// that the check can fail.
func TestFetchPropagationConformanceFailsAMaskingGuest(t *testing.T) {
	src, err := filepath.Abs(filepath.Join("testdata", "fetching-provider"))
	if err != nil {
		t.Fatalf("resolve guest source: %v", err)
	}
	path := wasmfixture.EnsureLocalGuestBuilt(t, src, "fetching-provider.wasm")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read masking guest: %v", err)
	}
	drive := func(t *testing.T, plugin *Plugin) error {
		return renderNodeFailure(t, plugin, rendercore.RenderNodeInput{Node: rendercore.IRNodeProjection{ID: "masked"}})
	}
	err = declinedFetchPropagates(t, "fetching-provider", b, drive)
	if err == nil {
		t.Fatal("a guest that masks a refused fetch passed the propagation check")
	}
	if !strings.Contains(err.Error(), "rendered successfully although its fetch was refused") {
		t.Errorf("the masking guest failed the check for another reason: %v", err)
	}
}

// TestFetchRefusalsDescribeOneCall loads the guest that renders on whatever its
// fetch returns, under a frozen service that pins nothing, and requires the
// refusal its render met to be kept as the declining error, and a later call on
// the same instance whose fetch is served to keep none of it.
func TestFetchRefusalsDescribeOneCall(t *testing.T) {
	src, err := filepath.Abs(filepath.Join("testdata", "fetching-provider"))
	if err != nil {
		t.Fatalf("resolve guest source: %v", err)
	}
	b, err := os.ReadFile(wasmfixture.EnsureLocalGuestBuilt(t, src, "fetching-provider.wasm"))
	if err != nil {
		t.Fatalf("read fetching guest: %v", err)
	}
	loader := &Loader{ExternalInputs: externalinputs.NewService(t.TempDir(), false, nil, nil)}
	plugin, err := loader.Load(context.Background(), PluginSpec{Name: "fetching-provider", Bytes: b, MaxMemoryPages: 4096})
	if err != nil {
		t.Fatalf("load fetching guest: %v", err)
	}
	t.Cleanup(func() { _ = plugin.Close(context.Background()) })
	render := func() {
		t.Helper()
		if err := renderNodeFailure(t, plugin, rendercore.RenderNodeInput{Node: rendercore.IRNodeProjection{ID: "refusals"}}); err != nil {
			t.Fatalf("the fetching guest failed its render: %v", err)
		}
	}

	render()
	refusals := plugin.FetchRefusals()
	if len(refusals) != 1 || !errors.Is(refusals[0], externalinputs.ErrAcquisitionDisabled()) {
		t.Fatalf("a call whose fetch the frozen service declined kept %v, want the one decline", refusals)
	}

	plugin.externalInputs = &fakeFetchService{payload: []byte("served")}
	render()
	if got := plugin.FetchRefusals(); got != nil {
		t.Errorf("a call whose fetch was served kept the previous call's refusals: %v", got)
	}
}
