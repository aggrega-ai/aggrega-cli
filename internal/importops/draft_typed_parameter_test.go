// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package importops

// Proofs that the Manifest an import drafts is read from the drafted Aggregate
// the way a build reads it: its text rendered against the parameters a build
// would fill, so a component value written as a bare parameter reference — the
// form a number or boolean parameter is drafted in — draws no decode error.

import (
	"errors"
	"slices"
	"testing"

	"github.com/aggrega-ai/aggrega-abi/go/pkg/abi"

	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
)

// typedParameterDrafts is a drafted Aggregate declaring parameters and reading
// each as the bare reference a number or boolean parameter is drafted as, with
// the Release that fills the first.
func typedParameterDrafts(parameters, values, releaseParameters string) []abi.ScaffoldFile {
	return []abi.ScaffoldFile{
		{Path: "aggregate.yaml", Content: mappingAggregateHead + "  parameters:\n" + parameters +
			"  components:\n    api-record:\n      type: example/x\n      values:\n" + values +
			"    cache:\n      type: example/y\n"},
		{Path: "release.yaml", Content: mappingReleaseHead + "  manifest: \"\"\n" + releaseParameters +
			"  components:\n    api-record: {}\n    cache: {}\n"},
	}
}

// TestTheManifestIsDraftedForAnAggregateReadingATypedParameter drives
// composeDraftSet over drafted Aggregates whose component values are bare
// parameter references, for a number and a boolean parameter, with the value
// from the declared default, from the Release and from neither, and holds the
// drafted Manifest to the component types and names the drafts need.
//
// 🔴 PLANTED DEFECT: in readDraftNeeds (internal/importops/draft_needs.go) decode
// the Aggregate's raw text in place of the rendered one: every row halts on the
// decode of the bare reference.
func TestTheManifestIsDraftedForAnAggregateReadingATypedParameter(t *testing.T) {
	t.Parallel()
	stub := mappingStub(t)
	want := mappingManifestHead + "    components:\n      type:\n        example/x: compose/x-server\n" +
		"        example/y: compose/y\n"
	for _, tc := range []struct {
		name, parameters, values, releaseParameters string
	}{
		{"a number parameter with a default", "    ttl:\n      type: number\n      default: 300\n",
			"        ttl: {{ .parameters.ttl }}\n", ""},
		{"a boolean parameter with a default", "    public:\n      type: boolean\n      default: true\n",
			"        public: {{ .parameters.public }}\n", ""},
		{"a number parameter the Release fills", "    ttl:\n      type: integer\n",
			"        ttl: {{ .parameters.ttl }}\n", "  parameters:\n    ttl: 60\n"},
		{"a parameter nothing fills, which renders empty", "    ttl:\n      type: number\n",
			"        ttl: {{ .parameters.ttl }}\n", ""},
		{"a reference in a quoted toggle", "    on:\n      type: boolean\n",
			"        on: \"{{ .parameters.on }}\"\n", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			files := typedParameterDrafts(tc.parameters, tc.values, tc.releaseParameters)
			got, diags, err := composeDraftSet("compose", stub, files)
			if err != nil {
				t.Fatalf("compose: %v", err)
			}
			if len(diags) != 0 {
				t.Errorf("reported %v, want nothing", diags)
			}
			if i := slices.IndexFunc(got, func(f abi.ScaffoldFile) bool { return f.Path == ManifestFileName }); i < 0 {
				t.Fatalf("no Manifest drafted among %v", got)
			} else if got[i].Content != want {
				t.Errorf("Manifest\n%s\nwant\n%s", got[i].Content, want)
			}
			if got[0].Content != files[0].Content {
				t.Errorf("the drafted Aggregate was rewritten:\n%s", got[0].Content)
			}
		})
	}
}

// TestADraftedAggregateThatDoesNotRenderHaltsWithTheResolversFinding holds that
// a drafted Aggregate whose text is not a template halts the Manifest step with
// the finding a build gives, not a decode error.
func TestADraftedAggregateThatDoesNotRenderHaltsWithTheResolversFinding(t *testing.T) {
	t.Parallel()
	files := typedParameterDrafts("    ttl:\n      type: number\n", "        ttl: {{ .parameters.ttl | nosuchfunction }}\n", "")
	_, _, err := composeDraftSet("compose", mappingStub(t), files)
	if err == nil {
		t.Fatal("compose succeeded over an Aggregate that does not render")
	}
	if !errors.Is(err, resolver.ErrInvalidParameterRef()) {
		t.Errorf("halted with %v, want the resolver's invalid parameter reference finding", err)
	}
}

// TestTheParameterSchemaIsReadFromAnAggregateReadingABareParameter holds that
// the declarations of a drafted Aggregate are read although a component value
// is written as a bare parameter reference.
func TestTheParameterSchemaIsReadFromAnAggregateReadingABareParameter(t *testing.T) {
	t.Parallel()
	files := typedParameterDrafts("    ttl:\n      type: number\n      description: Seconds a record is cached.\n",
		"        ttl: {{ .parameters.ttl }}\n", "")
	got := parameterSchema(files[0].Content)
	props, _ := got["properties"].(map[string]any)
	ttl, _ := props["ttl"].(map[string]any)
	if ttl["type"] != "number" || ttl["description"] != "Seconds a record is cached." {
		t.Errorf("the schema holds %v, want the declared type and description of ttl", got)
	}
}
