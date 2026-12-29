// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package serve

import (
	"context"
	"maps"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/aggrega-ai/aggrega-cli/internal/serve/completion"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/aggrega-ai/aggrega-cli/pkg/yamlpos"
)

// What the cursor on a connection's target answers for a component another one
// exports, written `<component>.<name>`: the component is the one the Aggregate
// declares, and the name one its type exports.

// ExportedProvidesSummary describes the keys a connection to the component comp
// exports under the name exported reads: the listed keys, "none" for a list
// written empty, or, where no list is written, every key the Component declares.
// allKeysKnown says that comp is the whole contract, so those keys can be named;
// it is false for a Component read as written whose base is not merged in.
func ExportedProvidesSummary(comp types.Component, exported string, libraries map[string]types.SchemaLibrary,
	allKeysKnown bool) string {
	entry, _ := comp.Spec.ExportedComponents.Get(exported)
	if entry.Provides != nil {
		if len(entry.Provides) == 0 {
			return "none"
		}
		return strings.Join(entry.Provides, ", ")
	}
	const every = "every key the Component declares"
	keys := slices.Sorted(maps.Keys(resolver.ConnectionProvidesKeys(comp, exported, libraries)))
	if !allKeysKnown || len(keys) == 0 {
		return every
	}
	return every + " (" + strings.Join(keys, ", ") + ")"
}

// instanceTypeOf returns the type the document's component instance key is
// written with, or "" where there is no such instance or it names no type.
func instanceTypeOf(doc *yaml.Node, key string) string {
	_, instance := findComponentKeyAndValue(mappingChild(documentRoot(doc), "spec"), key)
	return scalarValueAtPath(instance, []string{"type"})
}

// requestCatalog returns the catalog lookup terms read, built once for a request:
// taking it reads the catalog directories. Its Component field is nil where the
// terms name no catalog or the request has ended.
func requestCatalog(ctx context.Context, terms releaseTerms) resolver.CatalogLookup {
	if terms.lookup == nil || ctx.Err() != nil {
		return resolver.CatalogLookup{}
	}
	return terms.lookup.ForRequest(nil).AsCatalogLookupContext(ctx)
}

// instanceComponent returns the Component the instance key's type resolves to in
// lookup, with what it extends merged in.
func instanceComponent(doc *yaml.Node, key string, lookup resolver.CatalogLookup) (types.Component, bool) {
	typeRef := instanceTypeOf(doc, key)
	if typeRef == "" || lookup.Component == nil {
		return types.Component{}, false
	}
	return lookup.Component(typeRef)
}

// usesTargetCandidates lists what a connection's target may name in doc: each
// component instance, followed by the components its type exports, in the order
// the type declares them.
func usesTargetCandidates(ctx context.Context, doc *yaml.Node, terms releaseTerms) []completion.UsesTargetCandidate {
	lookup := requestCatalog(ctx, terms)
	var out []completion.UsesTargetCandidate
	for _, key := range completion.EnumerateLocalComponentKeys(doc) {
		candidate := completion.UsesTargetCandidate{Name: key}
		if comp, found := instanceComponent(doc, key, lookup); found {
			for name, entry := range comp.Spec.ExportedComponents.All() {
				candidate.Exported = append(candidate.Exported, completion.ExportedCandidate{
					Name:          name,
					Description:   entry.Description,
					Documentation: "Provides: " + ExportedProvidesSummary(comp, name, lookup.SchemaLibraries, true),
				})
			}
		}
		out = append(out, candidate)
	}
	return out
}

// hoverExportedTarget renders what a target naming an exported component reaches:
// its description and the keys a connection to it reads. It returns nil where
// the name is not `<component>.<name>` of a component in doc whose type exports
// that name.
func hoverExportedTarget(ctx context.Context, doc *yaml.Node, target string, terms releaseTerms) *MarkupContent {
	key, exported, cut := types.CutExportedComponent(target)
	if !cut {
		return nil
	}
	lookup := requestCatalog(ctx, terms)
	comp, found := instanceComponent(doc, key, lookup)
	if !found {
		return nil
	}
	entry, declared := comp.Spec.ExportedComponents.Get(exported)
	if !declared {
		return nil
	}
	parts := []string{"**Exported component** `" + target + "`"}
	if entry.Description != "" {
		parts = append(parts, entry.Description)
	}
	parts = append(parts, "Provides: "+ExportedProvidesSummary(comp, exported, lookup.SchemaLibraries, true))
	return &MarkupContent{Kind: "markdown", Value: strings.Join(parts, "\n\n")}
}

// resolveExportedTarget returns where the exported component a target names is
// declared: its entry under exportedComponents in the instance's type, or in the
// nearest base that type extends which declares it. Each is read at the version
// its reference names, from the catalog, and from the workspace documents where
// the catalog holds none.
func (s *Server) resolveExportedTarget(ctx context.Context, doc *yaml.Node, target string,
	terms releaseTerms) *yamlpos.Location {
	key, exported, cut := types.CutExportedComponent(target)
	if !cut {
		return nil
	}
	seen := map[string]bool{}
	for ref := instanceTypeOf(doc, key); ref != "" && !seen[ref]; {
		seen[ref] = true
		if ctx.Err() != nil {
			return nil
		}
		path, declaring, content, ok := s.catalogDocumentFor(terms, ref)
		if !ok {
			path, declaring, content = s.findEntityDocument(ctx, ref, terms)
		}
		if declaring == nil {
			return nil
		}
		entries := nodeAtPathOnDoc(declaring, []string{"spec", "exportedComponents"})
		if entries != nil && entries.Kind == yaml.MappingNode {
			for i := 0; i+1 < len(entries.Content); i += 2 {
				if entries.Content[i].Value == exported {
					loc := nodeToLocation(path, yamlpos.BuildLineIndexWithEncoding(content, s.positionEncoding()),
						entries.Content[i])
					return &loc
				}
			}
		}
		ref = scalarValueAtPath(declaring, []string{"spec", "extends"})
	}
	return nil
}
