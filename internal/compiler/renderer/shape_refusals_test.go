// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"errors"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/libraryimport"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// TestShapeRefusalsAreOneSharedDecision proves the three library-import
// resolvers answer a host-bearing reference under the host condition and a
// stale `@` separator under their own shape condition with the same steer.
func TestShapeRefusalsAreOneSharedDecision(t *testing.T) {
	t.Parallel()
	type resolver struct {
		name    string
		shape   error
		resolve func(ref string) error
	}
	resolvers := []resolver{
		{"mapping", libraryimport.ErrMappingImportShape(), func(ref string) error {
			_, err := libraryimport.Mapping(ref, nil, nil)
			return err
		}},
		{"artifact", libraryimport.ErrArtifactImportShape(), func(ref string) error {
			_, err := libraryimport.Artifact(ref, nil)
			return err
		}},
		{"workload", ErrWorkloadImportShape(), func(ref string) error {
			_, err := resolveWorkloadLibraryImport(ref, map[string]types.WorkloadLibrary(nil), nil)
			return err
		}},
	}
	for _, r := range resolvers {
		if err := r.resolve("oci://reg/Lib#/" + r.name + "/x"); !errors.Is(err, ErrHostInLibraryImport()) {
			t.Errorf("%s: a host-bearing reference must raise the host condition; got %v", r.name, err)
		}
		if err := r.resolve("Lib@1#/" + r.name + "s/x"); !errors.Is(err, r.shape) {
			t.Errorf("%s: a stale separator must raise the kind's shape condition; got %v", r.name, err)
		}
	}
}

// TestShapeRefusalsSteerTextIsShared proves the three resolvers print one steer
// for a stale `@` separator, differing only in the sentinel sentence before it.
func TestShapeRefusalsSteerTextIsShared(t *testing.T) {
	t.Parallel()
	steer := func(kind string) string {
		return ": version separator is ':', not '@' — use \"Lib:1#/" + kind + "s/x\""
	}
	_, mapping := libraryimport.Mapping("Lib@1#/mappings/x", nil, nil)
	_, artifact := libraryimport.Artifact("Lib@1#/artifacts/x", nil)
	_, workload := resolveWorkloadLibraryImport("Lib@1#/workloads/x", map[string]types.WorkloadLibrary(nil), nil)
	for _, c := range []struct {
		kind string
		err  error
	}{{"mapping", mapping}, {"artifact", artifact}, {"workload", workload}} {
		if c.err == nil || !strings.HasSuffix(c.err.Error(), steer(c.kind)) {
			t.Errorf("%s: want a refusal ending %q; got %v", c.kind, steer(c.kind), c.err)
		}
	}
}
