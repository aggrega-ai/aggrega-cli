// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package lockfile_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/lockfile"
)

// roleLessVerdictLockfile returns a lockfile whose one verdict attachment carries
// an empty role. The Go field accepts the empty string and the schema enum does
// not, so the writer's own output is schema-invalid while every other field is
// well-formed: the fault under test is exactly that one field.
func roleLessVerdictLockfile() *lockfile.Lockfile {
	return &lockfile.Lockfile{
		Version:     1,
		Release:     "release.yaml",
		GeneratedAt: "2026-07-23T00:00:00Z",
		VerdictInputs: []lockfile.VerdictInput{
			{Plugin: "governance/tag-injector", Role: ""},
		},
	}
}

// TestWriteLockfileRefusesAnInvalidLockfileAndWritesNothing proves that a write
// whose canonical bytes fail the lockfile schema halts with ErrLockfileInvalid,
// names the offending field, and leaves the file system as it was: no file where
// none existed, and a prior file byte-unchanged. The halt is the writer's own
// check, so the failure surfaces in the command that produced the bad file
// rather than in whichever command reads it next.
func TestWriteLockfileRefusesAnInvalidLockfileAndWritesNothing(t *testing.T) {
	t.Parallel()

	writers := map[string]func(path string) error{
		"WriteLockfile": func(path string) error {
			return lockfile.WriteLockfile(path, roleLessVerdictLockfile())
		},
		"WriteLockfilePreservingTimestamp": func(path string) error {
			return lockfile.WriteLockfilePreservingTimestamp(path, roleLessVerdictLockfile())
		},
	}

	for name, write := range writers {
		t.Run(name+" writes nothing when no file exists", func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "release.lock")
			err := write(path)
			if err == nil {
				t.Fatalf("%s: expected refusal of a lockfile with an empty verdict role, got nil", name)
			}
			if !errors.Is(err, lockfile.ErrLockfileInvalid()) {
				t.Fatalf("%s: error should wrap ErrLockfileInvalid; got %v", name, err)
			}
			if !strings.Contains(err.Error(), "verdict_inputs[0].role") {
				t.Errorf("%s: error should name the violated leaf; got %v", name, err)
			}
			if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
				t.Errorf("%s: a refused write must create no file; stat error = %v", name, statErr)
			}
		})

		t.Run(name+" leaves a prior file byte-unchanged", func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "release.lock")
			prior := []byte("version: 1\nrelease: release.yaml\ngenerated_at: \"2026-07-01T00:00:00Z\"\n")
			if err := os.WriteFile(path, prior, 0o644); err != nil {
				t.Fatalf("seed prior lockfile: %v", err)
			}
			err := write(path)
			if !errors.Is(err, lockfile.ErrLockfileInvalid()) {
				t.Fatalf("%s: error should wrap ErrLockfileInvalid; got %v", name, err)
			}
			got, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Fatalf("%s: read prior lockfile: %v", name, readErr)
			}
			if !bytes.Equal(got, prior) {
				t.Errorf("%s: a refused write must leave the prior file unchanged; got %q", name, got)
			}
		})
	}
}
