// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"os"
	"strings"
	"testing"
)

// TestVerifyKeylessLiveIsReachedFromTheLiveEndToEnd holds the exported
// signing.VerifyKeylessLive to its one caller. The function has no production
// caller (pull-time verification runs VerifyKeylessBundle through
// pkg/pullverify), so the live end-to-end test is what keeps it reachable;
// deleting that call must turn the export dead visibly. The live file is
// behind the live_e2e build tag, so it is read as source text.
func TestVerifyKeylessLiveIsReachedFromTheLiveEndToEnd(t *testing.T) {
	src, err := os.ReadFile("live_e2e_test.go")
	if err != nil {
		t.Fatalf("read live_e2e_test.go: %v", err)
	}
	if !strings.Contains(string(src), "signing.VerifyKeylessLive(") {
		t.Errorf("live_e2e_test.go no longer calls signing.VerifyKeylessLive; the exported entry would have no caller")
	}
}
