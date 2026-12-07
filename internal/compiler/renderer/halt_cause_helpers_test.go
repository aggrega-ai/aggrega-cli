// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"errors"
	"strings"
	"testing"
)

// requireHaltCause is the one assertion shape for "this build must halt": it fails
// on a nil error and on a halt whose cause chain never says want. A halt prints
// only the frame naming the surface and the stage; the reason the evaluation failed
// sits in the frames beneath it, so every frame is read, outermost first.
func requireHaltCause(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatalf("want a halt whose cause says %q, got none", want)
	}
	var frames []string
	for e := err; e != nil; e = errors.Unwrap(e) {
		if strings.Contains(e.Error(), want) {
			return
		}
		frames = append(frames, e.Error())
	}
	t.Errorf("the halt does not name the cause %q; its frames, outermost first:\n  %s",
		want, strings.Join(frames, "\n  "))
}
