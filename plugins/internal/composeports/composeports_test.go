// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package composeports

import "testing"

// TestParseShortReadsEveryShapeOfTheShortSyntax holds the one reading of a short
// `ports` entry both Compose guests share: the same table feeds the importer's
// reading and the assembler's collision check.
func TestParseShortReadsEveryShapeOfTheShortSyntax(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		entry string
		want  Short
	}{
		{"80", Short{Target: "80", Protocol: "tcp"}},
		{"8080:80", Short{Published: "8080", Target: "80", Protocol: "tcp"}},
		{"8080:80/udp", Short{Published: "8080", Target: "80", Protocol: "udp"}},
		{"8080:80/", Short{Published: "8080", Target: "80", Protocol: "tcp"}},
		{" 8080:80 ", Short{Published: "8080", Target: "80", Protocol: "tcp"}},
		{"127.0.0.1:8080:80", Short{IP: "127.0.0.1", Published: "8080", Target: "80", Protocol: "tcp"}},
		{"8000-8002:80", Short{Published: "8000-8002", Target: "80", Protocol: "tcp"}},
		{"127.0.0.1:8000-8002:80-82/udp", Short{IP: "127.0.0.1", Published: "8000-8002", Target: "80-82", Protocol: "udp"}},
		{"[::1]:8080:80", Short{IP: "[::1]", Published: "8080", Target: "80", Protocol: "tcp"}},
		{"[::1]::80", Short{IP: "[::1]", Target: "80", Protocol: "tcp"}},
		{"${P:-8080}:80", Short{Published: "${P:-8080}", Target: "80", Protocol: "tcp"}},
		{"127.0.0.1:${P:-8080}:${T:-80}/udp", Short{IP: "127.0.0.1", Published: "${P:-8080}", Target: "${T:-80}", Protocol: "udp"}},
		{"${P:-a/b}:80", Short{Published: "${P:-a/b}", Target: "80", Protocol: "tcp"}},
	} {
		if got := ParseShort(row.entry); got != row.want {
			t.Errorf("ParseShort(%q) = %+v, want %+v", row.entry, got, row.want)
		}
	}
}
