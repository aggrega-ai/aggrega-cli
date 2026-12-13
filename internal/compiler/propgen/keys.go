// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package propgen

import "pgregory.net/rapid"

// keyAlphabet is every rune Key draws from.
var keyAlphabet = []rune{
	'/',                                                        // a path separator: ids and boundary paths join segments with it
	'~',                                                        // a pointer-escape character: it must survive where a key becomes a path
	'.',                                                        // a dotted-path separator, and the dot a name may begin or end with
	'-',                                                        // the hyphen a name carries and a flag-like prefix would misread
	'a', 'b', 'c', 'x', 'y', 'z', 'A', 'B', 'C', 'X', 'Y', 'Z', // ASCII letters of both cases
	'0', '1', '2', '8', '9', // digits, including a leading one
	'é', 'ж', '日', '𝄞', // non-ASCII letters, two, three and four bytes of UTF-8 each
}

// Key draws an identifier, a map key, an alias or any other author-chosen
// string. Its length runs from zero, so the empty string appears, which is the
// value a field takes when the author wrote nothing. The alphabet holds the
// path separator "/" and the escape character "~" because a key becomes a path
// segment, the dot and the hyphen because names begin and end with them, ASCII
// letters of both cases and digits as the ordinary case, and non-ASCII letters
// of two, three and four bytes because a byte-wise comparison and a rune-wise
// one disagree on them.
func Key() *rapid.Generator[string] {
	return rapid.StringOf(rapid.SampledFrom(keyAlphabet))
}
