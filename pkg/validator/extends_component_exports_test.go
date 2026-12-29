// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package validator

import (
	"slices"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

func TestMergeExportedComponentsKeepsTheParentsOrderAndLetsTheChildWin(t *testing.T) {
	var parent, child types.Component
	parent.Metadata.Name = "base"
	parent.Spec.ExportedComponents.Set("api", types.ExportedComponent{Description: "base api", Provides: []string{"host"}})
	parent.Spec.ExportedComponents.Set("web", types.ExportedComponent{Description: "base web", Provides: []string{"host"}})
	parent.Spec.ExportedComponents.Set("worker", types.ExportedComponent{Provides: []string{}})
	child.Metadata.Name = "derived"
	child.Spec.Extends = "base"
	child.Spec.ExportedComponents.Set("jobs", types.ExportedComponent{Description: "jobs"})
	child.Spec.ExportedComponents.Set("web", types.ExportedComponent{Description: "derived web"})

	merged, errs := ResolveComponentExtends(child, func(string) (types.Component, bool) { return parent, true })
	if len(errs) > 0 {
		t.Fatalf("resolve: %v", errs)
	}
	if got, want := merged.Spec.ExportedComponents.Keys(), []string{"api", "web", "worker", "jobs"}; !slices.Equal(got, want) {
		t.Errorf("names = %v, want %v", got, want)
	}
	web, _ := merged.Spec.ExportedComponents.Get("web")
	if web.Description != "derived web" || web.Provides != nil {
		t.Errorf("web = %+v, want the child's entry whole", web)
	}
	if worker, _ := merged.Spec.ExportedComponents.Get("worker"); worker.Provides == nil || len(worker.Provides) > 0 {
		t.Errorf("worker lists %#v, want the parent's empty list, which is not an absent one", worker.Provides)
	}
}
