// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package renderer

import (
	"errors"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// twoAttachmentInjectDeliveries delivers, in author order, two attachments of one
// node that each ask the pipe for the delivery key "K". The first reads firstProvides
// and the second reads secondProvides, each a key its own FeatureRecipe may or may
// not publish.
func twoAttachmentInjectDeliveries(
	t *testing.T, firstProvides, secondProvides string,
) []constraint.InjectDelivery {
	t.Helper()
	entry := func(featureType, providesKey string) types.IRFeatureEntry {
		return types.IRFeatureEntry{
			Type:   featureType,
			Values: attachValues("generated", "s3cr3t"),
			Inject: injectEnvBlock("K", providesKey),
		}
	}
	inner := types.OrderedMap[types.IRFeatureEntry]{}
	inner.Set("first", entry("core/first", firstProvides))
	inner.Set("second", entry("core/second", secondProvides))
	mapping := types.OrderedMap[types.OrderedMap[types.IRFeatureEntry]]{}
	mapping.Set("api", inner)
	graph := &types.IRGraph{Spec: types.IRSpec{FeatureValuesMapping: mapping}}
	lookup := RecipeLookup{FeatureRecipe: func(_, featureType string) (*types.FeatureRecipe, bool) {
		return providesFR(featureType+":1.0.0", "root_password", "{{ .values.generated }}"), true
	}}

	inject, _ := BuildInjectPipe(nil)
	deliveries, err := ResolveAttachmentInject(&inject, graph, "api", "", lookup, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("delivery itself must not fail: %v", err)
	}
	return deliveries
}

// TestAttachmentInjectKeyHeldOnlyByAClaimThatDelivered pins the two sides of what
// holds a delivery key, on one fixture through the rule the build runs.
//
// The first attachment's claim under a key its FeatureRecipe does not publish
// delivers nothing, so it leaves the key free and the second attachment's claim
// is the first to hold it: no duplicate is reported. Where the first attachment's claim
// resolves, it delivers and holds the key, and the second attachment's claim is
// refused naming the key. Setting the delivered mark on every claim turns the
// first row red; never setting it turns the second red.
func TestAttachmentInjectKeyHeldOnlyByAClaimThatDelivered(t *testing.T) {
	t.Parallel()
	attachments := []string{"first", "second"}

	t.Run("an earlier claim that delivered nothing leaves the key free", func(t *testing.T) {
		t.Parallel()
		deliveries := twoAttachmentInjectDeliveries(t, "unpublished_key", "root_password")
		// The first attachment's own unpublished key is a separate finding against
		// the first attachment; what this row asks is that the second attachment is
		// not refused as a duplicate of a claim that delivered nothing.
		halt := injectDeliveryHalt(t, "api", attachments, deliveries)
		if errors.Is(halt, ErrAttachmentInjectKeyCollision()) {
			t.Fatalf("the earlier claim delivered nothing, so the later one is the first to hold the key; got %v", halt)
		}
	})

	t.Run("an earlier claim that delivered holds the key", func(t *testing.T) {
		t.Parallel()
		deliveries := twoAttachmentInjectDeliveries(t, "root_password", "root_password")
		halt := injectDeliveryHalt(t, "api", attachments, deliveries)
		if !errors.Is(halt, ErrAttachmentInjectKeyCollision()) {
			t.Fatalf("the later claim must be refused as a duplicate; got %v", halt)
		}
		if got := injectDeliveryFindings(t, halt); len(got) != 1 || !strings.Contains(got[0], `"K"`) {
			t.Errorf("the finding must name the key; got %q", got)
		}
	})
}
