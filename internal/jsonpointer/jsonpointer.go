// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// Package jsonpointer states the one escape applied to a single JSON Pointer
// reference token (RFC 6901 section 3) and the one unescape that reads it back
// (section 4).
//
// It handles a token, not a whole pointer: how an empty pointer reads, how a
// pointer is split and what an array index means belong to each caller. Both
// functions are order-sensitive, which is why there is one statement of each:
// escape handles "~" before "/" so a "/" rewritten to "~1" is not escaped again,
// and unescape handles "~1" before "~0" so a literal "~01" reads back as "~1"
// rather than "/".
//
// Its only dependency is the standard library: the host's packages and the Go
// guests built from this module both import it, so nothing heavier may sit here.
// The importer kit of aggrega-pdk carries its own escape because it is a
// separate module the CLI depends on, not the other way round.
package jsonpointer

import "strings"

// Escape returns token as a JSON Pointer reference token: "~" becomes "~0" and
// "/" becomes "~1", in that order.
func Escape(token string) string {
	return strings.ReplaceAll(strings.ReplaceAll(token, "~", "~0"), "/", "~1")
}

// Unescape returns the token an escaped reference token stands for: "~1" becomes
// "/" and "~0" becomes "~", in that order.
func Unescape(escaped string) string {
	return strings.ReplaceAll(strings.ReplaceAll(escaped, "~1", "/"), "~0", "~")
}
