// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package constraint

import (
	"errors"
	"testing"
)

// The proofs in this file cover the one reading of a declared severity: that
// what a rule raised reaches the stream its severity names and no other, that a
// severity the site carries no stream for is refused rather than defaulted, and
// that a rule raising nothing reaches no stream at all.

// routedStreams records which member of a Streams was handed what, so one run can
// assert both where the findings went and where they did not.
type routedStreams struct {
	fatal, warning, emissionFatal []Objection
	calls                         int
}

// all returns a Streams carrying every member, each recording into r.
func (r *routedStreams) all() Streams {
	return Streams{
		Fatal:         func(raised []Objection) { r.calls++; r.fatal = append(r.fatal, raised...) },
		Warning:       func(raised []Objection) { r.calls++; r.warning = append(r.warning, raised...) },
		EmissionFatal: func(raised []Objection) { r.calls++; r.emissionFatal = append(r.emissionFatal, raised...) },
	}
}

// raisedTwice is two findings of one rule, so a stream receiving the slice
// truncated or duplicated is a different count from one receiving it whole.
func raisedTwice() []Objection {
	return []Objection{{sentinel: errRuleBroken, locator: ".a"}, {sentinel: errRuleBroken, locator: ".b"}}
}

// TestRouteBySeverityHandsRaisedToTheStreamItsSeverityNames drives every declared
// severity through a site carrying all three streams and asserts the findings
// reach exactly the stream the severity names, whole, and that the other two
// receive nothing.
func TestRouteBySeverityHandsRaisedToTheStreamItsSeverityNames(t *testing.T) {
	t.Parallel()

	for _, severity := range []Severity{SeverityFatal, SeverityWarning, SeverityEmissionFatal} {
		t.Run(string(severity), func(t *testing.T) {
			t.Parallel()

			var got routedStreams
			if err := RouteBySeverity("site", severity, raisedTwice(), got.all()); err != nil {
				t.Fatalf("RouteBySeverity refused %q at a site carrying every stream: %v", severity, err)
			}
			want := map[Severity]int{severity: 2}
			received := map[Severity]int{
				SeverityFatal:         len(got.fatal),
				SeverityWarning:       len(got.warning),
				SeverityEmissionFatal: len(got.emissionFatal),
			}
			for _, stream := range []Severity{SeverityFatal, SeverityWarning, SeverityEmissionFatal} {
				if received[stream] != want[stream] {
					t.Errorf("the %q stream received %d finding(s) from a rule declaring %q; want %d",
						stream, received[stream], severity, want[stream])
				}
			}
			if got.calls != 1 {
				t.Errorf("the streams were called %d time(s) for one rule's findings; want 1", got.calls)
			}
		})
	}
}

// TestRouteBySeverityRefusesASeverityTheSiteCarriesNoStreamFor declares each
// severity at a site carrying only the fatal stream: the fatal one is routed, and
// the other two are refused naming the site, the severity and the count, with
// nothing reaching the fatal stream in their place.
func TestRouteBySeverityRefusesASeverityTheSiteCarriesNoStreamFor(t *testing.T) {
	t.Parallel()

	for _, severity := range []Severity{SeverityWarning, SeverityEmissionFatal} {
		t.Run(string(severity), func(t *testing.T) {
			t.Parallel()

			var got routedStreams
			haltOnly := Streams{Fatal: got.all().Fatal}
			err := RouteBySeverity("halt-only site", severity, raisedTwice(), haltOnly)
			assertUnrouted(t, err, "halt-only site", severity, 2)
			if got.calls != 0 {
				t.Errorf("a refused %q reached the fatal stream with %d finding(s); a refusal routes nothing",
					severity, len(got.fatal))
			}
		})
	}

	// CONTROL — the same site routes the severity it does carry, so the refusals
	// above are about the missing members rather than a site that routes nothing.
	var got routedStreams
	if err := RouteBySeverity("halt-only site", SeverityFatal, raisedTwice(), Streams{Fatal: got.all().Fatal}); err != nil {
		t.Fatalf("RouteBySeverity refused the fatal severity at a site carrying its stream: %v", err)
	}
	if len(got.fatal) != 2 {
		t.Errorf("the fatal stream received %d finding(s); want 2", len(got.fatal))
	}
}

// TestRouteBySeverityRefusesAnUnknownSeverity hands a severity no constant names,
// and the zero value, to a site carrying every stream: both are refused, and no
// stream is picked for them by default.
func TestRouteBySeverityRefusesAnUnknownSeverity(t *testing.T) {
	t.Parallel()

	for _, severity := range []Severity{Severity("advisory"), Severity("")} {
		t.Run("severity "+string(severity), func(t *testing.T) {
			t.Parallel()

			var got routedStreams
			err := RouteBySeverity("site", severity, raisedTwice(), got.all())
			assertUnrouted(t, err, "site", severity, 2)
			if got.calls != 0 {
				t.Errorf("severity %q reached a stream (fatal %d, warning %d, emission-fatal %d); want none",
					severity, len(got.fatal), len(got.warning), len(got.emissionFatal))
			}
		})
	}
}

// TestRouteBySeverityCallsNoStreamWhenNothingWasRaised asserts a rule that raised
// nothing reaches no stream and is refused at no site, whatever it declared: there
// is nothing to route.
func TestRouteBySeverityCallsNoStreamWhenNothingWasRaised(t *testing.T) {
	t.Parallel()

	for _, severity := range []Severity{SeverityFatal, SeverityWarning, SeverityEmissionFatal, Severity("")} {
		for _, raised := range [][]Objection{nil, {}} {
			var got routedStreams
			if err := RouteBySeverity("site", severity, raised, got.all()); err != nil {
				t.Errorf("RouteBySeverity returned %v for a rule declaring %q that raised nothing; want nil",
					err, severity)
			}
			if err := RouteBySeverity("site", severity, raised, Streams{}); err != nil {
				t.Errorf("RouteBySeverity returned %v at a site with no stream for a rule that raised nothing; want nil",
					err)
			}
			if got.calls != 0 {
				t.Errorf("a rule declaring %q that raised nothing reached a stream %d time(s); want 0",
					severity, got.calls)
			}
		}
	}
}

// assertUnrouted asserts err is the refusal of findings declared at severity,
// naming site and the count raised.
func assertUnrouted(t *testing.T, err error, site string, severity Severity, raised int) {
	t.Helper()

	var unrouted *UnroutedSeverityError
	if !errors.As(err, &unrouted) {
		t.Fatalf("RouteBySeverity returned %v for severity %q; want an *UnroutedSeverityError", err, severity)
	}
	if unrouted.Site != site || unrouted.Severity != severity || unrouted.Raised != raised {
		t.Errorf("the refusal named site %q, severity %q, %d finding(s); want %q, %q, %d",
			unrouted.Site, unrouted.Severity, unrouted.Raised, site, severity, raised)
	}
}
