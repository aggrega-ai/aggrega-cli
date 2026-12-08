// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package closure

import (
	"errors"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/sourcekind"
)

// TestClassifyKindFromSchemeGitSchemes asserts every git transport spelling a
// scalar source may carry classifies as a git repository.
func TestClassifyKindFromSchemeGitSchemes(t *testing.T) {
	for _, url := range []string{
		"git+ssh://example.test/org/repo",
		"git+https://example.test/org/repo",
		"git://example.test/org/repo",
		"ssh://example.test/org/repo",
		"https://example.test/org/repo.git",
	} {
		kind, err := classifyKindFromScheme(url, "recipe/x:1.0.0")
		if err != nil || kind != sourcekind.GitRepository {
			t.Errorf("classifyKindFromScheme(%q) = (%q, %v); want git-repository", url, kind, err)
		}
	}
	if _, err := classifyKindFromScheme("https://example.test/org/repo", "recipe/x:1.0.0"); !errors.Is(err, ErrSourceTemplateAtLockTime()) {
		t.Errorf("a bare https URL = %v; want the ambiguous-source refusal", err)
	}
}
