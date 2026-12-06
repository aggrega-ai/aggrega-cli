// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// Package composeports reads the short syntax of a Compose service's `ports`
// entry, [ip:][published:]target[/protocol]. It is the one reading the Compose
// importer and the Compose assembler share, so the two never disagree on what
// an entry publishes. It reads the text as written: a port, a range or an
// interpolation such as ${PORT:-8080} is carried through as the author wrote it.
package composeports

import "strings"

// DefaultProtocol is the protocol an entry that names none publishes.
const DefaultProtocol = "tcp"

// Short is one short-syntax entry split into its parts. IP keeps the brackets of
// an IPv6 address. Published is empty when the entry names no host port.
type Short struct {
	IP, Published, Target, Protocol string
}

// ParseShort splits one short-syntax entry. It never splits inside a bracketed
// IPv6 address or inside a ${...} interpolation, and the protocol is the text
// after the last '/' outside an interpolation (DefaultProtocol when absent or
// empty).
func ParseShort(entry string) Short {
	rest := strings.TrimSpace(entry)
	protocol := ""
	if i := lastOutside(rest, '/'); i >= 0 {
		rest, protocol = rest[:i], rest[i+1:]
	}
	if protocol == "" {
		protocol = DefaultProtocol
	}
	parts := splitOutside(rest, ':')
	s := Short{Protocol: protocol, Target: parts[len(parts)-1]}
	if len(parts) >= 2 {
		s.Published = parts[len(parts)-2]
	}
	if len(parts) >= 3 {
		// An unbracketed IPv6 address spreads over several parts.
		s.IP = strings.Join(parts[:len(parts)-2], ":")
	}
	return s
}

// outside walks text and calls visit with the index of every byte that lies
// outside a [...] pair and outside a ${...} interpolation; visit returns false
// to stop.
func outside(text string, visit func(i int) bool) {
	brackets, braces := 0, 0
	for i := 0; i < len(text); i++ {
		switch {
		case text[i] == '$' && i+1 < len(text) && text[i+1] == '{':
			braces++
			i++
			continue
		case text[i] == '}' && braces > 0:
			braces--
			continue
		case braces > 0:
			continue
		case text[i] == '[':
			brackets++
			continue
		case text[i] == ']' && brackets > 0:
			brackets--
			continue
		case brackets > 0:
			continue
		}
		if !visit(i) {
			return
		}
	}
}

// splitOutside splits text at every sep outside brackets and interpolations.
func splitOutside(text string, sep byte) []string {
	var parts []string
	start := 0
	outside(text, func(i int) bool {
		if text[i] == sep {
			parts = append(parts, text[start:i])
			start = i + 1
		}
		return true
	})
	return append(parts, text[start:])
}

// lastOutside returns the index of the last sep outside brackets and
// interpolations, or -1.
func lastOutside(text string, sep byte) int {
	last := -1
	outside(text, func(i int) bool {
		if text[i] == sep {
			last = i
		}
		return true
	})
	return last
}
