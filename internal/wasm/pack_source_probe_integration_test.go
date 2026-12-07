// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package wasm

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	abi "github.com/aggrega-ai/aggrega-abi/go/pkg/abi"
	"github.com/aggrega-ai/aggrega-cli/internal/wasmtest"
)

// loadPackSourceProbe builds (or reuses) the pack-source-probe fixture and loads
// it through the production Loader with sourceRoot set to root. The fixture's
// probe export takes "op\npath", asks the host to pack that selection, and
// returns the SourceProjection as JSON or an in-band "code=… message=…" failure.
func loadPackSourceProbe(t *testing.T, ctx context.Context, root string) *Plugin {
	t.Helper()
	pluginPath := wasmtest.EnsureFixtureBuilt(t, "pack-source-probe-go.wasm")

	loader := &Loader{}
	plugin, err := loader.Load(ctx, PluginSpec{Name: "pack-source-probe-go", Path: pluginPath})
	if err != nil {
		t.Fatalf("Load pack-source-probe fixture: %v", err)
	}
	t.Cleanup(func() { _ = plugin.Close(ctx) })
	plugin.SetSourceRoot(root)
	return plugin
}

// TestPackSourceProbe_ReturnsTheProjectionOfAnAcquiredSource proves the guest →
// aggrega_pack_source host function → acquired-source path: the guest asks for a
// directory selection and the decoded projection lists exactly the directory's files.
func TestPackSourceProbe_ReturnsTheProjectionOfAnAcquiredSource(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("alpha"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "b.txt"), []byte("beta"), 0o644); err != nil {
		t.Fatal(err)
	}

	plugin := loadPackSourceProbe(t, ctx, root)
	out, err := plugin.Call(ctx, "probe", []byte("dir\n"))
	if err != nil {
		t.Fatalf("probe call: %v", err)
	}
	var got abi.SourceProjection
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("probe output is not a SourceProjection: %v (output %q)", err, out)
	}
	want := map[string]string{"a.txt": "alpha", "b.txt": "beta"}
	if len(got.Files) != len(want) {
		t.Fatalf("projection lists %d files; want exactly %d: %+v", len(got.Files), len(want), got.Files)
	}
	for _, f := range got.Files {
		content, ok := want[f.Path]
		if !ok {
			t.Errorf("projection lists unexpected file %q", f.Path)
			continue
		}
		if string(f.Content) != content {
			t.Errorf("file %q content = %q; want %q", f.Path, f.Content, content)
		}
		delete(want, f.Path)
	}
	if len(want) != 0 {
		t.Errorf("projection is missing files: %v", want)
	}
}

// TestPackSourceProbe_SandboxRejectsEscape proves the pack callback's sandbox: a
// path escaping the source root comes back in-band with the source-escape code,
// never a trap and never a read outside the acquired source.
func TestPackSourceProbe_SandboxRejectsEscape(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()

	plugin := loadPackSourceProbe(t, ctx, root)
	out, err := plugin.Call(ctx, "probe", []byte("file\n../escape.txt"))
	if err != nil {
		t.Fatalf("probe call: %v", err)
	}
	if !strings.HasPrefix(string(out), "code="+abi.CodeSourceEscape+" ") {
		t.Errorf("guest output = %q; want the in-band escape code %q", out, abi.CodeSourceEscape)
	}
}
