// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package wasmengine_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer/wasmengine"
	"github.com/aggrega-ai/aggrega-cli/internal/wasm"
	"github.com/aggrega-ai/aggrega-cli/internal/wasmfixture"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/pluginpath"
)

// The findings the halt-reporting guest returns from every crossing. The guest
// is a separate module and cannot share these, so they are written out in both
// places: a change to the guest's findings is a change here.
const (
	guestFirstHalt  = "the chart this node renders declares no name"
	guestSecondHalt = "replicas must be at least 1"
	guestWarning    = "the image tag is not pinned"
)

// haltReportingGuest builds the halt-reporting guest kept beside these tests and
// returns a lookup serving its bytes, with the URI it answers for. The build has
// no skip path, for the reason EnsureLocalGuestBuilt records.
func haltReportingGuest(t *testing.T) (pluginpath.Lookup, string) {
	t.Helper()
	src, err := filepath.Abs(filepath.Join("testdata", "halt-reporting-provider"))
	if err != nil {
		t.Fatalf("resolve guest source: %v", err)
	}
	path := wasmfixture.EnsureLocalGuestBuilt(t, src, "halt-reporting-provider.wasm")
	guestBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read guest %s: %v", path, err)
	}
	uri := "file://" + path
	return func(u string) (pluginpath.ResolvedPlugin, error) {
		return pluginpath.ResolvedPlugin{
			Bytes:  guestBytes,
			URI:    u,
			Tier:   pluginpath.TierLocal,
			Limits: &pluginpath.PluginRuntimeLimits{MaxMemoryPages: 4096},
		}, nil
	}, uri
}

// TestGuestReportedRenderErrorHaltsWithItsCondition drives a provider guest that
// reports two findings at halt severity and one at warning severity, once while
// it renders a node and once while it assembles a boundary's output. Each halt
// names the registered condition and carries its short code, so a reader has a
// code to look up; it names where the guest was rendering; and it still carries
// both of the guest's halt messages, in the guest's order. The warning reaches
// the warning sink and stays out of the halt.
func TestGuestReportedRenderErrorHaltsWithItsCondition(t *testing.T) {
	lookup, uri := haltReportingGuest(t)
	source := t.TempDir()
	if err := os.WriteFile(filepath.Join(source, "values.yaml"), []byte("replicas: 0\n"), 0o644); err != nil {
		t.Fatalf("write fixture source: %v", err)
	}

	for _, c := range []struct {
		name  string
		where string
		halt  func(sink func(renderer.Diagnostic)) error
	}{
		{
			name:  "rendering a node",
			where: `(node "web", provider "halt-reporting")`,
			halt: func(sink func(renderer.Diagnostic)) error {
				e := wasmengine.New(lookup, uri, wasm.NewCachingLoader(nil))
				_, err := e.Render(context.Background(), map[string]any{}, renderer.NodeRenderContext{
					NodeID:       "web",
					ProviderName: "halt-reporting",
					Source:       source,
					WarningSink:  sink,
				})
				return err
			},
		},
		{
			name:  "assembling a boundary",
			where: `(boundary "platform")`,
			halt: func(sink func(renderer.Diagnostic)) error {
				e := wasmengine.NewAssembler(lookup, uri, wasm.NewCachingLoader(nil))
				_, err := e.AssembleBoundary(context.Background(), renderer.BoundaryInfo{
					BoundaryPath: "platform",
					WarningSink:  sink,
				})
				return err
			},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			var warnings []renderer.Diagnostic
			err := c.halt(func(d renderer.Diagnostic) { warnings = append(warnings, d) })
			if err == nil {
				t.Fatal("a guest that reported findings at halt severity did not halt the build")
			}
			if !errors.Is(err, wasmengine.ErrGuestReportedRenderError()) {
				t.Fatalf("the halt does not name the guest-reported render error condition, so it carries no code a reader can look up; got: %v", err)
			}
			want, _ := cerrors.ShortCodeOf(wasmengine.ErrGuestReportedRenderError())
			if got, ok := cerrors.ShortCodeOf(err); !ok || got != want {
				t.Errorf("short code = %q (present: %v), want %q", got, ok, want)
			}

			msg := err.Error()
			sentence, _ := cerrors.MessageOf(wasmengine.ErrGuestReportedRenderError())
			if !strings.Contains(msg, sentence+" "+c.where+": ") {
				t.Errorf("the halt does not lead with the condition's sentence and where the guest was rendering\n got: %s\nwant: %s %s: <the guest's messages>", msg, sentence, c.where)
			}
			first, second := strings.Index(msg, guestFirstHalt), strings.Index(msg, guestSecondHalt)
			if first < 0 || second < 0 || second < first {
				t.Errorf("the halt does not carry both of the guest's halt messages in the guest's order; got: %s", msg)
			}
			if strings.Contains(msg, guestWarning) {
				t.Errorf("the guest's warning was folded into the halt; got: %s", msg)
			}
			if len(warnings) != 1 || !strings.Contains(warnings[0].Message, guestWarning) {
				t.Errorf("the guest's warning did not reach the warning sink once: %+v", warnings)
			}
		})
	}
}
