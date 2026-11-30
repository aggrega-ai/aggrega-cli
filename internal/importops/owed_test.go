// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package importops

import (
	"testing"

	"go.yaml.in/yaml/v3"
)

// TestTheLeftHeadingIsReadOffTheKitsWriter reads the heading the importer kit
// writes above a value it leaves for the Release off the kit's own writer: it is
// the heading the kit's documentation of DraftRelease states, written here as
// that documentation writes it so a change to the kit's comment shows up here,
// and a key beneath a comment opening with it is one the draft left, while a
// key beneath a comment of the importer's own, or beneath none, is not.
//
// 🔴 PLANTED DEFECT: have leftHeading look for the comment below the left
// parameter rather than above it: the heading reads empty and every row fails.
func TestTheLeftHeadingIsReadOffTheKitsWriter(t *testing.T) {
	t.Parallel()
	const want = "Left for the Release, since the source cannot supply it:"
	if got := leftHeading(); got != want {
		t.Fatalf("the heading read off the kit's writer is %q; want %q", got, want)
	}
	for _, tc := range []struct {
		comment string
		left    bool
	}{
		{"# " + want + " infra.overrides.subnet_id, the pointer to the resource subnet", true},
		{"# From the template parameter registryServer, its literal default.", false},
		{"# " + want, false},
		{"", false},
	} {
		key := &yaml.Node{Kind: yaml.ScalarNode, Value: "subnet_id", HeadComment: tc.comment}
		if got := leftForTheRelease(key); got != tc.left {
			t.Errorf("a key beneath %q reads as left for the Release %v; want %v", tc.comment, got, tc.left)
		}
	}
}
