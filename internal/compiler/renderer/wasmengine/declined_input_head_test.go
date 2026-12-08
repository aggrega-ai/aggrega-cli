// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package wasmengine

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/plugincondition"
	"github.com/aggrega-ai/aggrega-cli/internal/wasm"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/externalinputs"
)

// declinedReference is the reference the crossings below were refused.
const declinedReference = "https://fixtures.invalid/values.schema.json"

// relayingPlugin is the plugin identity the crossings below relay a failure from.
const relayingPlugin = "provider/relaying:1.0.0"

// declineOf returns the refusal a frozen external-input service gives a fetch of
// url: the error the host hands a guest that asked for a reference no lockfile
// pins.
func declineOf(t *testing.T, url string) error {
	t.Helper()
	_, err := externalinputs.NewService(t.TempDir(), false, nil, nil).Fetch(context.Background(), url, relayingPlugin)
	if !errors.Is(err, externalinputs.ErrAcquisitionDisabled()) {
		t.Fatalf("the frozen service did not decline %s: %v", url, err)
	}
	return err
}

// unclassifiedFailure is a guest's report of a failure under the generic
// condition, its message carrying the refusal's text the way a guest relays it.
func unclassifiedFailure(t *testing.T, relayed string) wasm.GuestFailure {
	t.Helper()
	code, _ := cerrors.CodeOf(plugincondition.ErrPluginFailureUnclassified())
	short, _ := cerrors.ShortCodeOf(plugincondition.ErrPluginFailureUnclassified())
	return wasm.GuestFailure{
		Message:   "the chart's values were refused: failing loading the schema: " + relayed,
		Code:      code,
		ShortCode: short,
	}
}

// TestAGuestFailureAfterADeclineReportsTheDecline relays a guest's failure from a
// crossing during which the host declined one unpinned reference, and requires
// the relayed failure to report the decline's condition while still matching the
// condition the guest reported.
func TestAGuestFailureAfterADeclineReportsTheDecline(t *testing.T) {
	decline := declineOf(t, declinedReference)
	err := guestFailure(relayingPlugin, "render_node", unclassifiedFailure(t, decline.Error()), []error{decline})
	if err == nil {
		t.Fatal("a guest that reported a failure relayed none")
	}
	if !errors.Is(err, externalinputs.ErrAcquisitionDisabled()) {
		t.Errorf("the relayed failure does not match the decline's condition: %v", err)
	}
	if !errors.Is(err, plugincondition.ErrPluginFailureUnclassified()) {
		t.Errorf("the relayed failure no longer matches the condition the guest reported: %v", err)
	}
	if !errors.Is(err, wasm.ErrWasmGuestError()) {
		t.Errorf("the relayed failure no longer classifies as a guest-reported failure: %v", err)
	}
	// The head carries the decline's code, unqualified: the host raised it, so
	// the relaying plugin qualifies nothing.
	want, _ := cerrors.ShortCodeOf(externalinputs.ErrAcquisitionDisabled())
	if got := cerrors.QualifiedShortCodeOf(err); got != want {
		t.Errorf("the relayed failure heads with %q, want the decline's own code %q", got, want)
	}
}

// TestAGuestFailureAfterADeclineOpensWithTheDeclinedReference requires the
// one-line form of that relayed failure to open with the decline as the host
// raised it — the declined reference and the step that pins it — ahead of the
// guest's own message.
func TestAGuestFailureAfterADeclineOpensWithTheDeclinedReference(t *testing.T) {
	decline := declineOf(t, declinedReference)
	failure := unclassifiedFailure(t, decline.Error())
	line := cerrors.HeadedCauseChain(guestFailure(relayingPlugin, "render_node", failure, []error{decline}))

	short, _ := cerrors.ShortCodeOf(externalinputs.ErrAcquisitionDisabled())
	if want := cerrors.Head("", short) + " " + decline.Error(); !strings.HasPrefix(line, want) {
		t.Errorf("the relayed failure does not open with the decline:\n got: %s\nwant prefix: %s", line, want)
	}
	head, _, found := strings.Cut(line, failure.Message)
	if !found {
		t.Fatalf("the relayed failure dropped the guest's own message %q:\n%s", failure.Message, line)
	}
	if !strings.Contains(head, declinedReference) {
		t.Errorf("the text ahead of the guest's message does not name the declined reference %s:\n%s", declinedReference, line)
	}
}

// TestAGuestFailureWithNoDeclineIsRelayedAsReported relays the same guest
// failure from a crossing during which the host declined nothing, and from one
// during which it refused a fetch for another reason, and requires both to report
// the guest's own condition, qualified by the plugin, exactly as before.
func TestAGuestFailureWithNoDeclineIsRelayedAsReported(t *testing.T) {
	_, schemeRefusal := externalinputs.NewService(t.TempDir(), false, nil, nil).
		Fetch(context.Background(), "ftp://fixtures.invalid/values.schema.json", relayingPlugin)
	if !errors.Is(schemeRefusal, externalinputs.ErrSchemeNotAllowed()) {
		t.Fatalf("the service did not refuse the scheme: %v", schemeRefusal)
	}
	short, _ := cerrors.ShortCodeOf(plugincondition.ErrPluginFailureUnclassified())
	want := relayingPlugin + "/" + short
	for _, tc := range []struct {
		name     string
		refusals []error
	}{
		{"no refusal", nil},
		{"a refusal that is not a decline", []error{schemeRefusal}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := guestFailure(relayingPlugin, "render_node", unclassifiedFailure(t, "no reference was declined"), tc.refusals)
			if errors.Is(err, externalinputs.ErrAcquisitionDisabled()) {
				t.Errorf("a crossing that declined nothing relayed the decline's condition: %v", err)
			}
			if got := cerrors.QualifiedShortCodeOf(err); got != want {
				t.Errorf("the relayed failure heads with %q, want the guest's own %q", got, want)
			}
		})
	}
}

// TestAGuestThatReportedNoFailureRelaysNone requires a crossing whose guest
// reported no failure to relay none, whatever the host declined during it: a
// guest may carry on without a declined input.
func TestAGuestThatReportedNoFailureRelaysNone(t *testing.T) {
	decline := declineOf(t, declinedReference)
	if err := guestFailure(relayingPlugin, "render_node", wasm.GuestFailure{}, []error{decline}); err != nil {
		t.Errorf("a guest that reported no failure relayed %v", err)
	}
}
