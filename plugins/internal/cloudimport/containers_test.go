// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package cloudimport

import "testing"

// TestMainContainerTakesTheBalancedThenTheEssentialThenTheFirst chooses the
// first container a load balancer names, else the first essential one, else
// the first, and none of no containers.
func TestMainContainerTakesTheBalancedThenTheEssentialThenTheFirst(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name       string
		containers []Container
		want       int
	}{
		{"balanced over essential", []Container{{Essential: true}, {Balanced: true}, {Balanced: true}}, 1},
		{"the first essential", []Container{{}, {Essential: true}, {Essential: true}}, 1},
		{"the first", []Container{{}, {}}, 0},
		{"none", nil, -1},
	} {
		if got := MainContainer(c.containers); got != c.want {
			t.Errorf("%s: MainContainer = %d, want %d", c.name, got, c.want)
		}
	}
}
