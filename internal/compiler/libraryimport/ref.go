// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package libraryimport

import (
	"fmt"
	"strings"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// SplitRef parses a host-less `<Library>[:<version>]#<fragmentPrefix><Entry>`
// into its library name and entry, stripping any `:version` floor. A host-bearing
// reference (`oci://…`), a fragment shape other than the requested one, or an empty
// entry or library returns ok=false.
//
// The host-less identity grammar itself is shared from [types.IdentityRefParts]; the
// `:version` strip and the non-empty-entry requirement are layered here. Every
// import axis consumes the same grammar and differs only in the fragment prefix it
// admits, so the split is written once and the axis supplies the prefix.
//
// The fragment prefix (`/mappings/`, `/artifacts/` or `/workloads/`) is stated by
// each caller; nothing here knows how a reference was pinned.
func SplitRef(ref, fragmentPrefix string) (library, entry string, ok bool) {
	doc, ent, matched := types.IdentityRefParts(ref, fragmentPrefix)
	if !matched || ent == "" {
		return "", "", false
	}
	library = doc
	if at := strings.IndexByte(doc, ':'); at >= 0 {
		library = doc[:at]
	}
	if library == "" {
		return "", "", false
	}
	return library, ent, true
}

// ShapeRefusal is the refusal for a library-import reference that did not split.
// A host-bearing reference (`oci://…`) is refused under [ErrHostInLibraryImport]
// with its remedy; any other malformed reference is refused under shape, the
// caller's own shape condition. Every import axis answers a failed split through
// this one function, so the host test and its wording exist once.
func ShapeRefusal(ref string, shape error) error {
	if types.HasOCIPrefix(ref) {
		return fmt.Errorf("%w: %q; %s", ErrHostInLibraryImport(), ref, HostInLibraryImportRemedy)
	}
	return fmt.Errorf("%w: %q", shape, ref)
}

// StaleVersionSeparatorRefusal is the refusal for a well-formed reference whose
// library part pins the version with `@`. It names the corrected `:` spelling
// under shape, the caller's own shape condition, rather than letting the
// reference fall through to an opaque library-not-found.
func StaleVersionSeparatorRefusal(ref string, shape error) error {
	return fmt.Errorf("%w: version separator is ':', not '@' — use %q", shape, ColonVersionSeparator(ref))
}

// ColonVersionSeparator returns ref with its first `@` version separator
// spelled `:`, the form every import axis accepts.
func ColonVersionSeparator(ref string) string {
	return strings.Replace(ref, "@", ":", 1)
}

// FieldRootTarget reports whether body's first non-whitespace token is a
// field-root `$import: <ref>` directive (whole-content replacement) and returns
// <ref>. A plain template body (no field-root `$import:`) returns ok=false. The
// field-root-only rule matches the `$import:` authoring vocabulary: an `$import:`
// embedded deeper in a template body is not a whole-content replacement.
func FieldRootTarget(body string) (ref string, ok bool) {
	trimmed := strings.TrimSpace(body)
	if !strings.HasPrefix(trimmed, "$import:") {
		return "", false
	}
	rest := strings.TrimPrefix(trimmed, "$import:")
	if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
		rest = rest[:nl]
	}
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return "", false
	}
	return rest, true
}
