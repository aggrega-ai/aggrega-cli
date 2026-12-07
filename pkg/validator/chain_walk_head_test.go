// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package validator

import (
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/validator/envelope"
)

// TestChainFaultHeadNamesTheDocument pins what the source-location slot of an
// extends-chain refusal carries: the file of the document whose extends line is
// at fault in the file slot, and the dotted key in the locator slot. A kind whose
// links carry no file of their own reports the key in the locator slot alone,
// never as a file name.
func TestChainFaultHeadNamesTheDocument(t *testing.T) {
	t.Parallel()
	const key = ".spec.extends"
	for _, tc := range []struct {
		name     string
		kind     envelope.Kind
		link     string
		file     string
		wantFile string
	}{
		{"a Release whose parent file is absent", envelope.KindRelease, "./nope.yaml", "/w/release.yaml", "/w/release.yaml"},
		{"a Manifest whose parent file is absent", envelope.KindManifest, "./nope.yaml", "/w/manifest.yaml", "/w/manifest.yaml"},
		{"a Component whose parent is absent", envelope.KindComponent, "core/absent:1.0.0", "", ""},
		{"a Feature whose parent is absent", envelope.KindFeature, "core/absent:1.0.0", "", ""},
		{"a Component whose parent pin is malformed", envelope.KindComponent, "core/absent:^garbage", "", ""},
		{"a Component in a file whose parent pin is malformed", envelope.KindComponent, "core/absent:^garbage", "/c/child.yaml", "/c/child.yaml"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			spec := ExtendsChainSpec[string]{
				Key:        func(s string) string { return s },
				ParentLink: func(string) string { return tc.link },
				Lookup:     func(string) (string, bool) { return "", false },
			}
			if tc.file != "" {
				spec.File = func(string) string { return tc.file }
			}
			_, verr := ResolveExtendsChain(tc.kind, "child", spec)
			if verr == nil {
				t.Fatal("an unresolvable extends parent must halt the chain")
			}
			source := verr.ToCompilerError().Source()
			if source.File != tc.wantFile {
				t.Errorf("file slot = %q, want %q", source.File, tc.wantFile)
			}
			if source.Locator != key {
				t.Errorf("locator slot = %q, want %q", source.Locator, key)
			}
		})
	}
}
