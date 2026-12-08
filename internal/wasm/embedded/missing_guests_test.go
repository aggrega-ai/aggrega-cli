// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//go:build !wasip1 && !light

package embedded

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

// gzipped returns b gzip-compressed, the form the generated guests take.
func gzipped(t *testing.T, b []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	if _, err := w.Write(b); err != nil {
		t.Fatalf("compress the fixture guest: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close the fixture guest: %v", err)
	}
	return buf.Bytes()
}

// registerOrPanic runs register over fsys and manifest, returning what it
// returned, or the value it panicked with.
func registerOrPanic(fsys fstest.MapFS, manifest string) (reg map[string][]byte, missing []string, panicked any) {
	defer func() { panicked = recover() }()
	reg, missing = register(fsys, []byte(manifest))
	return reg, missing, nil
}

// TestRegisterReportsAnAbsentGuestWithoutPanicking holds the registry build to
// reporting a guest the embedded files lack, rather than stopping the process:
// a binary compiled before its guests were generated has to reach the command
// line's refusal, which names them, instead of panicking at start-up. Each case
// lacks guests the list embeds; register must return exactly those paths,
// sorted, register every guest that is there under its identity, and register
// nothing for an absent one. The list's row that is not embedded has no guest
// either, and must not be reported.
func TestRegisterReportsAnAbsentGuestWithoutPanicking(t *testing.T) {
	const manifest = "provider\thelm\t./p\tgo\n" +
		"parser\tjson\t./q\tgo\n" +
		"provider\tarm\t./r\tgo\n" +
		"importer\tlangflow\t./s\tgo\t\tno\n"
	cases := []struct {
		name        string
		present     []string
		wantMissing []string
	}{
		{name: "one guest is absent", present: []string{"helm", "arm"},
			wantMissing: []string{"plugins/json.wasm.gz"}},
		{name: "two guests are absent, out of list order", present: []string{"helm"},
			wantMissing: []string{"plugins/arm.wasm.gz", "plugins/json.wasm.gz"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fsys := fstest.MapFS{}
			for _, name := range tc.present {
				fsys["plugins/"+name+".wasm.gz"] = &fstest.MapFile{Data: gzipped(t, []byte("module "+name))}
			}
			reg, missing, panicked := registerOrPanic(fsys, manifest)
			if panicked != nil {
				t.Fatalf("register panicked on an absent guest: %v", panicked)
			}
			if !slices.Equal(missing, tc.wantMissing) {
				t.Errorf("register reported the absent guests %q; want %q", missing, tc.wantMissing)
			}
			uris := map[string]string{"helm": "provider/helm", "json": "parser/json", "arm": "provider/arm"}
			for _, name := range tc.present {
				if got := string(reg[uris[name]]); got != "module "+name {
					t.Errorf("register bound %s to %q; want the decompressed guest %q", uris[name], got, "module "+name)
				}
			}
			if len(reg) != len(tc.present) {
				t.Errorf("register bound %d identities; want only the %d whose guests are present", len(reg), len(tc.present))
			}
		})
	}
}

// TestRegisterPanicsOnAGuestThatIsNotGzip holds a damaged guest to the panic it
// has always met: a guest that is present and is not valid gzip is a defect of
// the build that wrote it, which no command can work around, and is not reported
// as absent.
func TestRegisterPanicsOnAGuestThatIsNotGzip(t *testing.T) {
	fsys := fstest.MapFS{"plugins/json.wasm.gz": &fstest.MapFile{Data: []byte("not gzip")}}
	_, missing, panicked := registerOrPanic(fsys, "parser\tjson\t./q\tgo\n")
	if panicked == nil {
		t.Fatalf("register accepted a guest that is not gzip, reporting the absent guests %q", missing)
	}
	if msg := fmt.Sprint(panicked); !strings.Contains(msg, "open gzip for embedded plugin plugins/json.wasm.gz") {
		t.Errorf("register panicked with %q; want the gzip failure of plugins/json.wasm.gz", msg)
	}
}

// TestPackageDirIsThisPackagesDirectory holds PackageDir, which the command
// line's refusal names the absent guests under and points go generate at, to
// where this package sits below the module root.
func TestPackageDirIsThisPackagesDirectory(t *testing.T) {
	here, err := os.Getwd()
	if err != nil {
		t.Fatalf("read the test's working directory: %v", err)
	}
	root := here
	for {
		if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil {
			break
		}
		parent := filepath.Dir(root)
		if parent == root {
			t.Fatalf("found no go.mod above %s", here)
		}
		root = parent
	}
	rel, err := filepath.Rel(root, here)
	if err != nil {
		t.Fatalf("relate this package to the module root: %v", err)
	}
	if got := filepath.ToSlash(rel); got != PackageDir {
		t.Errorf("this package sits at %q below the module root; PackageDir says %q", got, PackageDir)
	}
}
