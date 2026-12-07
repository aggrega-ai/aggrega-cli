// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package listdifftest_test

import (
	"slices"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/listdifftest"
)

// TestDifferenceSeesMultiplicity proves Difference reports a member that
// occurs more or fewer times than wanted, not only members absent altogether.
func TestDifferenceSeesMultiplicity(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                string
		want, got           []string
		missing, unexpected []string
	}{
		{"two wanted, one present", []string{"a", "a"}, []string{"a"}, []string{"a"}, nil},
		{"one wanted, two present", []string{"a"}, []string{"a", "a"}, nil, []string{"a"}},
		{"equal", []string{"a", "b"}, []string{"a", "b"}, nil, nil},
		{"equal in another order", []string{"a", "b"}, []string{"b", "a"}, nil, nil},
		{"disjoint", []string{"a", "b"}, []string{"c"}, []string{"a", "b"}, []string{"c"}},
		{"first occurrence order kept", []string{"z", "y", "x"}, []string{"y"}, []string{"z", "x"}, nil},
		{"both empty", nil, nil, nil, nil},
		{"nothing present", []string{"a"}, nil, []string{"a"}, nil},
		{"nothing wanted", nil, []string{"a"}, nil, []string{"a"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			missing, unexpected := listdifftest.Difference(tc.want, tc.got)
			if !slices.Equal(missing, tc.missing) {
				t.Errorf("Difference(%v, %v) missing = %v; want %v", tc.want, tc.got, missing, tc.missing)
			}
			if !slices.Equal(unexpected, tc.unexpected) {
				t.Errorf("Difference(%v, %v) unexpected = %v; want %v", tc.want, tc.got, unexpected, tc.unexpected)
			}
		})
	}
}
