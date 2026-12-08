// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"bytes"
	"context"
	"fmt"

	"go.yaml.in/yaml/v3"

	"github.com/aggrega-ai/aggrega-cli/internal/authoredshape"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/aggrega-ai/aggrega-cli/pkg/validator/merger"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// renderFeatureFile renders a Feature authored as a standalone file. The schema
// pillar renders through the same helper as Component (the merged-schema shape
// is unified). A Feature's injection surface is its per-socket usesSchema inject
// paradigms and its featuresSchema slots; the free-form self-inject block is a
// Component concept and does not exist on a Feature. Targeting renders from
// appliesTo / appliesToAnyOf. A credential Feature (labeled
// feature.aggrega.ai/kind: secret) is marked prominently.
//
//   - levelList: identifier plus usesSchema socket names.
//   - levelDefault: schema, uses sockets, secret slots, targeting, labels.
//   - levelDetail: adds interoperability and assertions.
func renderFeatureFile(ctx context.Context, rw *workspaceconfig.ResolvedWorkspace, path string, data []byte, catalogDirs []string, opts inspectOptions) error {
	if opts.output == outputYAML {
		return emitYAMLRoundTrip(opts, path, data)
	}
	var feat types.Feature
	if err := yaml.Unmarshal(data, &feat); err != nil {
		return fmt.Errorf("parse Feature at %q: %w", path, authoredshape.DescribeYAMLDecodeErrorIn(err, data))
	}
	identifier := identifierVersion(feat.Metadata.Name, feat.Metadata.Version)

	if opts.level == levelList {
		fmt.Fprintln(opts.out, opts.colorize.uri(identifier))
		for socket := range feat.Spec.UsesSchema.All() {
			fmt.Fprintln(opts.out, socket)
		}
		return nil
	}

	renderIdentityBlock(opts, "Feature", identifier, feat.Metadata.Description)

	if kind, ok := feat.Metadata.Labels.Get(types.FeatureKindLabel); ok && kind == types.FeatureKindSecret {
		fmt.Fprintln(opts.out, "Credential Feature — fills a featuresSchema slot")
	}

	if feat.Spec.Extends != "" {
		if err := renderComposedFeatureSchema(ctx, rw, identifier, feat, catalogDirs, opts); err != nil {
			return err
		}
	} else if err := renderSchemaBody(opts, "Schema:", feat.Spec.Schema); err != nil {
		return err
	}

	if feat.Spec.UsesSchema.Len() > 0 {
		fmt.Fprintln(opts.out, "Uses sockets:")
		for socket, entry := range feat.Spec.UsesSchema.All() {
			req := ""
			if entry.Required {
				req = " (required)"
			}
			fmt.Fprintf(opts.out, "  %s: selector=%q%s\n", socket, entry.Selector, req)
			if len(entry.Inject) > 0 {
				fmt.Fprintf(opts.out, "    inject: %v\n", entry.Inject)
			}
		}
	}

	if feat.Spec.FeaturesSchema.Len() > 0 {
		fmt.Fprintln(opts.out, "Attachment slots:")
		for slot, entry := range feat.Spec.FeaturesSchema.All() {
			req := ""
			if entry.Required {
				req = " (required)"
			}
			fmt.Fprintf(opts.out, "  %s%s\n", slot, req)
		}
	}

	renderTargeting(opts, feat.Spec)

	if feat.Metadata.Labels.Len() > 0 {
		fmt.Fprintln(opts.out, "Labels:")
		for k, v := range feat.Metadata.Labels.All() {
			fmt.Fprintf(opts.out, "  %s: %s\n", k, v)
		}
	}

	if opts.level == levelDetail {
		if feat.Spec.Interoperability != nil {
			io := feat.Spec.Interoperability
			fmt.Fprintln(opts.out, "Interoperability:")
			if len(io.ConflictsWith) > 0 {
				fmt.Fprintf(opts.out, "  conflictsWith: %v\n", io.ConflictsWith)
			}
		}
		if feat.Spec.Assertions.Len() > 0 {
			fmt.Fprintln(opts.out, "Assertions:")
			for name := range feat.Spec.Assertions.All() {
				fmt.Fprintf(opts.out, "  - %s\n", name)
			}
		}
	}
	return nil
}

// renderComposedFeatureSchema prints the schema an extending Feature has after
// its base composes into it, read from the catalog's effective-schema view that
// the conformance reading uses. The catalog is loaded with extends resolved, so
// a base the catalog dirs do not hold halts the inspection with the error that
// names it rather than printing a partial schema.
//
// The composed view belongs to the catalog's copy of the Feature. A file the
// catalog does not hold under its own identifier, or one whose extends or schema
// differs from the catalog's copy, has no composed view of its own: the output
// names the base it could not fold in and prints the schema the file authors, so
// one file never shows another file's schema.
func renderComposedFeatureSchema(ctx context.Context, rw *workspaceconfig.ResolvedWorkspace, identifier string, feat types.Feature, catalogDirs []string, opts inspectOptions) error {
	lookup, _, _, err := aggregateTopologyInputs(ctx, rw, catalogDirs)
	if err != nil {
		return err
	}
	if composed, ok := resolver.CompileFeatureSchema(lookup, identifier); ok && sameAuthoredFeatureSchema(lookup, identifier, feat) {
		out, err := yaml.Marshal(merger.WithoutProvenance(composed))
		if err != nil {
			return fmt.Errorf("render composed schema: %w", err)
		}
		fmt.Fprintf(opts.out, "Schema (composed with %s):\n", feat.Spec.Extends)
		for _, line := range splitTrimmedLines(string(out)) {
			fmt.Fprintf(opts.out, "  %s\n", line)
		}
		return nil
	}
	fmt.Fprintf(opts.out, "Not composed: this file is not the catalog's %s, so what it inherits from %s is not shown.\n", identifier, feat.Spec.Extends)
	return renderSchemaBody(opts, "Schema (as authored):", feat.Spec.Schema)
}

// sameAuthoredFeatureSchema reports whether the catalog's Feature of this
// identifier authors the same extends and schema as feat.
func sameAuthoredFeatureSchema(lookup resolver.CatalogLookup, identifier string, feat types.Feature) bool {
	held, ok := lookup.Feature(identifier)
	if !ok || held.Spec.Extends != feat.Spec.Extends {
		return false
	}
	heldSchema, err1 := yaml.Marshal(&held.Spec.Schema)
	fileSchema, err2 := yaml.Marshal(&feat.Spec.Schema)
	return err1 == nil && err2 == nil && bytes.Equal(heldSchema, fileSchema)
}

// renderTargeting prints the Feature's component-targeting surface: appliesTo
// (a single AND-selector) and appliesToAnyOf (OR of selector terms, each a
// string selector or a flat label map).
func renderTargeting(opts inspectOptions, spec types.FeatureSpec) {
	if spec.AppliesTo == "" && len(spec.AppliesToAnyOf) == 0 {
		return
	}
	fmt.Fprintln(opts.out, "Targeting:")
	if spec.AppliesTo != "" {
		fmt.Fprintf(opts.out, "  appliesTo: %s\n", spec.AppliesTo)
	}
	if len(spec.AppliesToAnyOf) > 0 {
		fmt.Fprintln(opts.out, "  appliesToAnyOf:")
		for _, term := range spec.AppliesToAnyOf {
			if term.IsMap() {
				for k, v := range term.Labels.All() {
					fmt.Fprintf(opts.out, "    - %s=%s\n", k, v)
				}
			} else {
				fmt.Fprintf(opts.out, "    - %s\n", term.Selector)
			}
		}
	}
}
