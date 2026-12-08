// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package externalinputs

import (
	"context"
	stderrors "errors"
	"sort"
	"strings"
	"sync"
)

// Fetcher is the render-time external-input seam a surface hands to the
// preview: the single method a provider guest's external-input request arrives
// on. It is declared here rather than taken from the render host so that
// wrapping a service in a recorder does not couple this package to the host's
// own interface; a value satisfying one satisfies the other structurally.
type Fetcher interface {
	Fetch(ctx context.Context, url string, requiredBy string) ([]byte, error)
}

// DeclineRecorder wraps a Fetcher and remembers which references were declined
// for want of a pin. It is what lets a surface rendering a frozen closure
// report where its output diverges from a build's without comparing anything to
// anything: the host knows a reference was declined because it is the code that
// declined it, and it keeps the list.
//
// Recording here rather than reading it back off the render's failure is not a
// preference. A guest asks for the input, so the refusal travels back out
// through the guest, which decides what the render does next: it may fail with
// a failure of its own, which names the refusal only where a caller relaying it
// heads it with the refusal again (see HeadedByDeclines), or it may carry on
// and render without the input, which leaves no failure to read at all. The
// recorder sees every decline whichever the guest chose, because the decline is
// the host's own act.
//
// Every method is safe for concurrent use: nodes render in parallel, so the
// callbacks arrive from several goroutines.
type DeclineRecorder struct {
	inner Fetcher

	mu       sync.Mutex
	declined map[string]bool
}

// NewDeclineRecorder wraps inner so that every reference declined for want of a
// pin is remembered. The recorder delegates every fetch; it changes no bytes and
// serves nothing itself.
func NewDeclineRecorder(inner Fetcher) *DeclineRecorder {
	return &DeclineRecorder{inner: inner}
}

// Fetch delegates, recording the URL when the refusal is the frozen-closure one.
// Other failures — an unreachable host, a corrupt store blob, a rejected scheme
// — are passed through unrecorded: they are not a divergence between a frozen
// render and an acquiring one, because an acquiring render fails on them
// identically.
func (f *DeclineRecorder) Fetch(ctx context.Context, url string, requiredBy string) ([]byte, error) {
	b, err := f.inner.Fetch(ctx, url, requiredBy)
	if isDecline(err) {
		f.mu.Lock()
		if f.declined == nil {
			f.declined = map[string]bool{}
		}
		f.declined[url] = true
		f.mu.Unlock()
	}
	return b, err
}

// Declined returns the declined references, sorted, so the report a surface
// prints is the same for the same run rather than ordered by whichever node
// happened to render first.
func (f *DeclineRecorder) Declined() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, 0, len(f.declined))
	for url := range f.declined {
		out = append(out, url)
	}
	sort.Strings(out)
	return out
}

// isDecline reports whether err is the refusal of a reference for want of a
// pin, as opposed to any other failure a fetch can return.
func isDecline(err error) bool {
	return err != nil && stderrors.Is(err, ErrAcquisitionDisabled())
}

// HeadedByDeclines returns failure headed by the references refusals declined
// for want of a pin, and failure unchanged where refusals holds no such decline.
// A nil failure returns nil.
//
// It is for a caller relaying the failure of a call whose plugin asked the host
// for external inputs, with refusals being what the host's fetches returned
// during that call. The plugin meets a decline as message text and fails with a
// failure of its own, which names the plugin's condition and carries the decline
// only as text, wherever the plugin's own wording put it. A decline among
// refusals is the error the host raised, naming the reference and the pull step
// that pins it, so heading the failure with it puts both where a reader meets
// the failure first.
//
// The returned error reports this condition: errors.Is matches
// ErrAcquisitionDisabled, the condition's identifiers and registered sentence
// are read off it, and its text opens with each distinct decline, in the order
// the plugin met them, followed by the plugin's failure. errors.Is goes on
// matching every condition the plugin's failure names. A refusal of any other
// kind stays inside the failure the plugin reported.
func HeadedByDeclines(failure error, refusals []error) error {
	if failure == nil {
		return nil
	}
	var declines []error
	seen := map[string]bool{}
	for _, refusal := range refusals {
		if !isDecline(refusal) || seen[refusal.Error()] {
			continue
		}
		seen[refusal.Error()] = true
		declines = append(declines, refusal)
	}
	if len(declines) == 0 {
		return failure
	}
	return &declineHeadedFailure{declines: declines, failure: failure}
}

// declineHeadedFailure is a plugin's failure headed by the declines the plugin
// met before it failed.
//
// Unwrap reaches the first decline, so the condition a reader is told about is
// the decline's, with the decline's own identifiers and sentence, and the
// failure's plugin qualifies nothing: the host raised the decline. Is answers
// for the failure, so a caller classifying the plugin's report goes on matching
// it. The two are split across an unwrap and a match rather than unwrapped
// together because a diagnostic's rendering walks past a frame that unwraps to
// several errors, and would drop this frame's own text, which is the only place
// the plugin's failure is said.
type declineHeadedFailure struct {
	declines []error
	failure  error
}

func (e *declineHeadedFailure) Error() string {
	texts := make([]string, 0, len(e.declines))
	for _, decline := range e.declines {
		texts = append(texts, decline.Error())
	}
	return strings.Join(texts, "; ") + ": " + e.failure.Error()
}

func (e *declineHeadedFailure) Unwrap() error { return e.declines[0] }

func (e *declineHeadedFailure) Is(target error) bool { return stderrors.Is(e.failure, target) }
