// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package pipelinetest

import (
	"fmt"
	"strings"
	"testing"
)

// recordingTB records the failures a helper reports instead of failing the
// enclosing test.
type recordingTB struct {
	testing.TB
	errs []string
}

func (r *recordingTB) Helper() {}

func (r *recordingTB) Errorf(format string, args ...any) {
	r.errs = append(r.errs, strings.TrimSpace(fmt.Sprintf(format, args...)))
}

func TestGuestVersionPlaceholderRoundTripsAndRefusesLiterals(t *testing.T) {
	t.Parallel()
	version, err := guestReportedVersion("provider/helm")
	if err != nil {
		t.Fatalf("the helm provider must be embedded: %v", err)
	}
	rendered := "  labels:\n    aggrega.ai/provider: helm\n    aggrega.ai/provider-version: " + version + "\n    app: x\n"
	rec := &recordingTB{TB: t}
	stored := string(PlaceholderGuestVersion(rec, "g.yaml", []byte(rendered)))
	if len(rec.errs) != 0 {
		t.Fatalf("placeholder: %v", rec.errs)
	}
	want := "  labels:\n    aggrega.ai/provider: helm\n    aggrega.ai/provider-version: {{guest-version:provider/helm}}\n    app: x\n"
	if stored != want {
		t.Fatalf("stored golden = %q, want %q", stored, want)
	}
	if got := string(ExpandGuestVersion(rec, "g.yaml", []byte(stored))); got != rendered || len(rec.errs) != 0 {
		t.Fatalf("expand = %q (errors %v), want %q", got, rec.errs, rendered)
	}

	literal := &recordingTB{TB: t}
	ExpandGuestVersion(literal, "g.yaml", []byte(rendered))
	if len(literal.errs) != 1 || !strings.Contains(literal.errs[0], "g.yaml line 3") || !strings.Contains(literal.errs[0], "literal") {
		t.Fatalf("a golden holding a literal version must fail naming itself and the line, got %v", literal.errs)
	}

	missing := &recordingTB{TB: t}
	ExpandGuestVersion(missing, "g.yaml", []byte("aggrega.ai/provider-version: {{guest-version:provider/nonesuch}}\n"))
	if len(missing.errs) != 1 || !strings.Contains(missing.errs[0], "provider/nonesuch") {
		t.Fatalf("a missing descriptor must fail naming the coordinate, got %v", missing.errs)
	}
}
