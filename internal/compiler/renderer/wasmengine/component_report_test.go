// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package wasmengine

import (
	"slices"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer"
)

// TestSurfaceComponentReport_ForwardsEveryAnswerThereIsToJudge covers what one
// crossing delivers to the node's component-report sink. The receiver judges the
// crossings together, so it has to be told of a report nobody asked for and of one
// that was asked for and never came. A crossing with neither delivers nothing, so a
// Recipe declaring no components is judged on nothing.
func TestSurfaceComponentReport_ForwardsEveryAnswerThereIsToJudge(t *testing.T) {
	t.Parallel()
	handed := []renderer.ResolvedComponent{{Name: "web", Selector: "tier=web"}}
	report := &renderer.ComponentReport{Matched: []int{1}, Unassigned: []string{}, Shared: []string{}}
	for _, tc := range []struct {
		name     string
		handed   []renderer.ResolvedComponent
		reported *renderer.ComponentReport
		want     []*renderer.ComponentReport
	}{
		{"a report on the components handed over", handed, report, []*renderer.ComponentReport{report}},
		{"no report on the components handed over", handed, nil, []*renderer.ComponentReport{nil}},
		{"a report where none were handed over", nil, report, []*renderer.ComponentReport{report}},
		{"nothing handed over and nothing reported", nil, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var got []*renderer.ComponentReport
			nodeCtx := renderer.NodeRenderContext{
				NodeID:              "shop",
				Components:          tc.handed,
				ComponentReportSink: func(r *renderer.ComponentReport) { got = append(got, r) },
			}
			surfaceComponentReport(nodeCtx, tc.reported)
			if !slices.Equal(got, tc.want) {
				t.Errorf("the sink received %v, want %v", got, tc.want)
			}

			// A render with no sink attached drops the report rather than panicking.
			nodeCtx.ComponentReportSink = nil
			surfaceComponentReport(nodeCtx, tc.reported)
		})
	}
}
