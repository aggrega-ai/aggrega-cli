// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package libraryimport

import (
	"errors"
	"testing"
)

// TestShapeRefusalHelpersTakeTheCallersSentinel proves the refusals wrap the
// shape condition the caller passes, and that a host-bearing reference is the
// one case that answers under the host condition instead.
func TestShapeRefusalHelpersTakeTheCallersSentinel(t *testing.T) {
	t.Parallel()
	fake := errors.New("fake shape")

	if err := ShapeRefusal("Lib#/x", fake); !errors.Is(err, fake) {
		t.Errorf("a malformed host-less reference must wrap the caller's shape condition; got %v", err)
	}
	host := ShapeRefusal("oci://reg/Lib#/x", fake)
	if errors.Is(host, fake) {
		t.Errorf("a host-bearing reference must not wrap the caller's shape condition; got %v", host)
	}
	if !errors.Is(host, ErrHostInLibraryImport()) {
		t.Errorf("a host-bearing reference must wrap the host condition; got %v", host)
	}
	if err := StaleVersionSeparatorRefusal("Lib@1#/x", fake); !errors.Is(err, fake) {
		t.Errorf("a stale separator must wrap the caller's shape condition; got %v", err)
	}
	if got := ColonVersionSeparator("Lib@1#/x@y"); got != "Lib:1#/x@y" {
		t.Errorf("ColonVersionSeparator rewrote %q; want only the first @", got)
	}
}
