// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package envelope

import (
	"go.yaml.in/yaml/v3"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	"github.com/aggrega-ai/aggrega-cli/internal/documentview"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// presentDocument presents a document the schema accepted to the document-stage
// checks this gate invokes, and reports whether it did.
//
// The document is decoded into its kind's type, exactly as a catalog load decodes
// it, so the facts a rule reads are produced by the same producers every other
// reading of that document uses. A kind no check this gate invokes is declared
// for is not presented, and neither is a document that does not decode: the gate
// has already accepted its shape, so what refuses it is whichever reading next
// decodes it, and no rule here adds a refusal of its own in front of that one.
//
// The view is returned as the one the checks declare rather than as the concrete
// presentation, because the framework's entry infers one type from the check and
// the view together.
func presentDocument(kind Kind, path string, data []byte) (constraint.DocumentView, bool) {
	switch kind {
	case KindRecipe:
		var r types.Recipe
		if yaml.Unmarshal(data, &r) != nil {
			return nil, false
		}
		return documentview.NewRecipe(path, &r), true
	case KindFeatureRecipe:
		var fr types.FeatureRecipe
		if yaml.Unmarshal(data, &fr) != nil {
			return nil, false
		}
		return documentview.NewFeatureRecipe(path, &fr), true
	case KindComponent:
		var c types.Component
		if yaml.Unmarshal(data, &c) != nil {
			return nil, false
		}
		return documentview.NewComponent(path, &c), true
	case KindFeature:
		var f types.Feature
		if yaml.Unmarshal(data, &f) != nil {
			return nil, false
		}
		return documentview.NewFeature(path, &f), true
	case KindAggregate:
		var a types.Aggregate
		if yaml.Unmarshal(data, &a) != nil {
			return nil, false
		}
		return documentview.NewAggregate(path, &a), true
	case KindRelease:
		var r types.Release
		if yaml.Unmarshal(data, &r) != nil {
			return nil, false
		}
		return documentview.NewRelease(path, &r), true
	case KindPlugin:
		var p types.Plugin
		if yaml.Unmarshal(data, &p) != nil {
			return nil, false
		}
		return documentview.NewPlugin(path, &p), true
	}
	return nil, false
}
