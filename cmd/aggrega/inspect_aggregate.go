// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/ir"
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/topology"
	"github.com/aggrega-ai/aggrega-cli/internal/redact"
	"github.com/aggrega-ai/aggrega-cli/pkg/catalog"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// renderAggregateFile renders an Aggregate authored as a standalone file. An
// Aggregate is a resolved instance kind: its default render runs the same
// topology pass the build path uses (topology.Build over a minimal ResolveResult
// carrying just the loaded Aggregate), then lays out the flattened nodes, their
// developer values, their uses-edges, and their catalog-declared required
// Features. The resolved uses-graph is also presented target-first as a
// Dependency Graph (which component is used by whom), read straight off the
// topology edge slice.
//
// The compiler deliberately does not topologically sort the uses-graph — cycles
// are legitimate (multi-agent loops) — so this renderer reports the real edges
// and the real node order topology.Build emits; it never synthesizes a linear
// deployment order the system itself rejects.
//
// The flag matrix:
//
//   - --raw: the file as authored (no topology), via the YAML round-trip.
//   - --output yaml: the Aggregate re-emitted as YAML (as-authored; topology is
//     a derived graph, not a serializable Aggregate shape).
//   - default / --resolved: the topology-resolved text layout.
//   - --flat: the subsystem tree is flattened to one line per node, each
//     prefixed with its full dotted InstanceID.
func renderAggregateFile(ctx context.Context, rw *workspaceconfig.ResolvedWorkspace, path string, data []byte, catalogDirs []string, opts inspectOptions) error {
	if opts.mode == modeForcedRaw || opts.output == outputYAML {
		return emitYAMLRoundTrip(opts, path, data)
	}

	// The bytes handed in are the document, whichever branch reached here: the
	// file branch read them from path, the catalog branch carries the authored
	// bytes it retained, and the registry branch unpacked them from what a
	// coordinate publishes. Decoding them rather than re-reading path is what lets
	// the last of those work at all — there, path names a coordinate and no file.
	//
	// The catalog's accessor reports retained bytes without saying whether it
	// found any, so an empty value is read from path instead. That is the same
	// document for the two branches that have a file behind them, and the registry
	// branch always arrives with bytes.
	var agg *types.Aggregate
	var err error
	if len(data) > 0 {
		agg, err = resolver.LoadAggregateFromBytes(data, path)
	} else {
		agg, err = resolver.LoadAggregate(path)
	}
	if err != nil {
		return fmt.Errorf("load aggregate: %w", err)
	}

	lookup, subLoader, wsRoot, err := aggregateTopologyInputs(ctx, rw, catalogDirs)
	if err != nil {
		return err
	}

	// Compose the existing build-path topology funnel by handing it a minimal
	// ResolveResult carrying just the loaded Aggregate. topology.Build reads only
	// ResolveResult.Aggregate (+ optional BoundaryInfra, absent here) so no
	// Release or Manifest is required; this is composition of the shared funnel,
	// not a reimplementation of flattening or edge normalisation.
	topoResult, err := topology.Build(topology.BuildConfig{
		ResolveResult:     &resolver.ResolveResult{Aggregate: agg},
		CatalogLookup:     lookup,
		LoadSubAggregate:  subLoader,
		RootAggregateFile: catalog.RelativeToWorkspace(wsRoot, path),
	})
	if err != nil {
		return fmt.Errorf("topology: %w", err)
	}

	identifier := identifierVersion(agg.Metadata.Name, agg.Metadata.Version)
	renderIdentityBlock(opts, "Aggregate", identifier, agg.Metadata.Description)

	renderAggregateParameters(opts, agg.Spec.Parameters)

	if opts.level == levelList {
		renderAggregateNodeList(opts, topoResult)
		return nil
	}

	renderAggregateNodes(opts, topoResult, lookup, readAuthoredValueExpressions(data))
	renderAggregateDependencyGraph(opts, topoResult)
	return nil
}

// aggregateTopologyInputs loads the catalog over the first-win search stack and
// returns the CatalogLookup, the sub-aggregate loader callback, and the resolved
// workspace root the topology pass needs. The catalog is loaded strictly
// (inspect fails on a broken catalog) so the resolved node labels and
// required-features lookups are accurate; an unavailable catalog aborts the
// inspection (A5).
func aggregateTopologyInputs(ctx context.Context, rw *workspaceconfig.ResolvedWorkspace, catalogDirs []string) (resolver.CatalogLookup, topology.SubAggregateLoader, string, error) {
	rw, err := workspaceconfig.RequireResolved(rw)
	if err != nil {
		return resolver.CatalogLookup{}, nil, "", err
	}
	wsRoot := rw.Root()
	wsCfg := rw.Config()
	cacheDir := wsCfg.ResolvedArtifactCacheDir()
	// An Aggregate is not a Release — several Releases may deploy one — so it is
	// inspected over the workspace's own stack; --catalog selects another for one
	// invocation.
	dirs, err := rw.ResolveCatalogDirs("", catalogDirs)
	if err != nil {
		return resolver.CatalogLookup{}, nil, "", err
	}
	named, err := rw.NamedCatalogDirs("", catalogDirs)
	if err != nil {
		return resolver.CatalogLookup{}, nil, "", err
	}
	cat, err := catalog.LoadAllWithNamedDirs(wsRoot, cacheDir, named, dirs...)
	if err != nil {
		return resolver.CatalogLookup{}, nil, "", fmt.Errorf("catalog load: %w", err)
	}
	extErrs, err := resolveWorkspaceExtends(ctx, rw, cat, "", dirs, named)
	if err != nil {
		return resolver.CatalogLookup{}, nil, "", err
	}
	if len(extErrs) > 0 {
		return resolver.CatalogLookup{}, nil, "", fmt.Errorf("resolve extends: %w", extErrs[0])
	}
	return cat.CatalogLookup(), cat.SubAggregateLoader(), wsRoot, nil
}

// renderAggregateParameters prints the typed parameter-contract declarations the
// Aggregate exposes for environment variation. Each entry is a typed-contract
// object (type, default, description, …); the renderer surfaces the declared
// shape so an operator sees which variables a Release may fulfill. The
// Aggregate's parameters site carries declarations, not fulfillment — the
// $import fulfillment form lives on the Release, not here.
func renderAggregateParameters(opts inspectOptions, params types.OrderedMap[any]) {
	if params.Len() == 0 {
		return
	}
	fmt.Fprintf(opts.out, "\n%s\n", opts.colorize.header("Parameters:"))
	for name, decl := range params.All() {
		fmt.Fprintf(opts.out, "  %s%s\n", name, parameterDeclSummary(decl))
	}
}

// parameterDeclSummary formats the one-line summary of a typed parameter
// declaration: its type and, when declared, its default. A non-object
// declaration (a bare scalar at the parameter site) is summarized as-is.
func parameterDeclSummary(decl any) string {
	m, ok := decl.(*types.OrderedMap[any])
	if !ok {
		return ""
	}
	var parts []string
	if t, ok := m.Get("type"); ok {
		parts = append(parts, fmt.Sprintf("type=%v", t))
	}
	if d, ok := m.Get("default"); ok {
		parts = append(parts, fmt.Sprintf("default=%v", d))
	}
	if len(parts) == 0 {
		return ""
	}
	return "  (" + strings.Join(parts, ", ") + ")"
}

// renderAggregateNodeList prints the --list view: one full dotted InstanceID per
// node, in topology (author) order.
func renderAggregateNodeList(opts inspectOptions, topo *topology.TopologyResult) {
	fmt.Fprintf(opts.out, "\n%s\n", opts.colorize.header("Components:"))
	for id, node := range topo.Nodes.All() {
		fmt.Fprintf(opts.out, "  %s  (%s)\n", id, opts.colorize.uri(node.ComponentType))
	}
}

// renderAggregateNodes prints the per-node block at default / detail level. The
// subsystem tree is rendered as an indented tree by default; --flat collapses it
// to one block per node keyed by the full dotted InstanceID. Each block carries
// the component type, the developer-authored values, the uses-edges grouped by
// socket, and the catalog-declared required Features.
//
// authored supplies the text of values the document wrote as unquoted template
// expressions, whose own text the structural read of the document does not
// preserve. It is consulted per node, and only for the fields it holds.
func renderAggregateNodes(opts inspectOptions, topo *topology.TopologyResult, lookup resolver.CatalogLookup, authored authoredValueExpressions) {
	fmt.Fprintf(opts.out, "\n%s\n", opts.colorize.header("Components:"))
	for id, node := range topo.Nodes.All() {
		label := id
		indent := "  "
		if !opts.flat {
			// Tree shape: indent by subsystem depth (dot count in the dotted ID),
			// printing the trailing segment as the local name.
			label, indent = aggregateTreeLabel(id)
		}
		fmt.Fprintf(opts.out, "%s%s  (type: %s)\n", indent, label, opts.colorize.uri(node.ComponentType))
		body := indent + "  "
		values := authored.applyTo(id, node.Values)
		renderAggregateNodeValues(opts, body, values, declaredComponentLeaves(opts, lookup, node.ComponentType))
		renderAggregateNodeUses(opts, body, node, topo.FeatureAttachments[id], lookup)
		renderAggregateNodeRequiredAttachments(opts, body, node.ComponentType, lookup)
	}
}

// aggregateTreeLabel derives the tree-view local label and indent for a dotted
// InstanceID. The indent grows two spaces per dotted segment so a node nested
// under a subsystem prints beneath it; the label is the trailing segment.
func aggregateTreeLabel(id string) (label, indent string) {
	depth := 0
	last := 0
	for i := 0; i < len(id); i++ {
		if id[i] == '.' {
			depth++
			last = i + 1
		}
	}
	indent = "  "
	for i := 0; i < depth; i++ {
		indent += "  "
	}
	return id[last:], indent
}

// renderAggregateNodeValues prints the developer-authored values block for a
// node, or a `(none)` placeholder. Values are rendered as flat dotted leaves in
// author order.
//
// declared carries what the node's Component schema declares sensitive; a leaf
// it covers prints its key and the redaction placeholder instead of its value,
// so the reader still sees that the leaf is authored and that something was
// withheld. The question is asked of the declarations through their one home,
// so this display and every other one that shows the same leaf give the same
// answer — including for a leaf authored inside an object the schema declares
// sensitive, which the declaration covers just as it covers a leaf named
// directly.
//
// The path spellings join by construction: the flat-dotted chain
// types.FlattenLeaves produces is what a declared path is keyed by, and the
// pillar root is read from its own home rather than spelled here.
func renderAggregateNodeValues(opts inspectOptions, indent string, values types.OrderedMap[any], declared resolver.SensitiveLeaves) {
	if values.Len() == 0 {
		fmt.Fprintf(opts.out, "%sValues: (none)\n", indent)
		return
	}
	fmt.Fprintf(opts.out, "%sValues:\n", indent)
	for _, leaf := range types.FlattenLeaves(values) {
		if declared.Covers(types.PillarRootValues + leaf.Path) {
			fmt.Fprintf(opts.out, "%s  %s: %s\n", indent, leaf.Path, redact.Placeholder())
			continue
		}
		fmt.Fprintf(opts.out, "%s  %s: %v\n", indent, leaf.Path, leaf.Value)
	}
}

// declaredComponentLeaves reads which leaves a Component type's schema declares
// sensitive, through the shared compile-and-read pair the build path uses, so
// what inspect hides and what the trace hides come from one declaration. A
// component absent from the catalog, or one declaring no schema, reports
// nothing sensitive rather than guessing.
//
// Asking for the unredacted view answers with the empty set, on the same terms
// as the attachment-side reader: the affordance is applied where the set is
// produced, so every layout handed that set reveals at once and none of them
// carries a second decision about it.
func declaredComponentLeaves(opts inspectOptions, lookup resolver.CatalogLookup, componentType string) resolver.SensitiveLeaves {
	if opts.unredacted {
		return resolver.SensitiveLeaves{}
	}
	if lookup.Component == nil || componentType == "" {
		return resolver.SensitiveLeaves{}
	}
	compiled, ok := resolver.CompileComponentSchema(lookup, componentType)
	if !ok {
		return resolver.SensitiveLeaves{}
	}
	return resolver.DeclaredSensitiveLeaves(compiled)
}

// renderAggregateNodeUses prints the node's uses-edges grouped by socket. Both
// authoring forms (string-array, verbose alias-map) are surfaced as alias →
// target lines under each socket; a node with no uses prints `Uses: (none)`.
//
// Each connection is followed by the attachments it carries, read from the
// composition's record of the node's attachments: an attachment written on a
// connection is lowered onto the consuming component carrying the connection it
// was written on — socket, alias and slot — and that record is what places it
// here, never the composed name it is keyed by. Only the long form can carry an
// attachment, so the short form's targets carry none.
func renderAggregateNodeUses(opts inspectOptions, indent string, node *topology.TopologyNode, attachments []topology.FeatureAttachment, lookup resolver.CatalogLookup) {
	uses := node.Uses
	if uses.Len() == 0 {
		fmt.Fprintf(opts.out, "%sUses: (none)\n", indent)
		return
	}
	fmt.Fprintf(opts.out, "%sUses:\n", indent)
	for socket, sv := range uses.All() {
		fmt.Fprintf(opts.out, "%s  %s:\n", indent, socket)
		for _, target := range sv.Compact {
			fmt.Fprintf(opts.out, "%s    - %s\n", indent, opts.colorize.uri(target))
		}
		for alias, entry := range sv.Verbose.All() {
			target := entry.Target
			if target == "" {
				target = alias
			}
			fmt.Fprintf(opts.out, "%s    - %s → %s\n", indent, alias, opts.colorize.uri(target))
			renderAggregateConnectionAttachments(opts, indent+"        ", node.ComponentType, socket, alias, attachments, lookup)
		}
	}
}

// renderAggregateConnectionAttachments prints the attachments one connection
// carries, beneath that connection's line: each under the name it is keyed by on
// the consuming component, with the Feature type it names and the facts clause's
// slot and sensitivity halves.
//
// The two facts are the ones a graph's entry for the attachment records, and
// they come from the derivation the graph build applies, called with the
// connection this record carries. The Aggregate builds no graph and binds no
// Manifest, so the realization a Release's Manifest would choose is not known
// here and is not printed.
func renderAggregateConnectionAttachments(opts inspectOptions, indent, componentType, socket, alias string, attachments []topology.FeatureAttachment, lookup resolver.CatalogLookup) {
	for _, a := range attachments {
		c := a.Connection
		if c == nil || c.Socket != socket || c.Alias != alias {
			continue
		}
		binding, sensitive := ir.ConnectionAttachmentFacts(lookup, componentType, *c, a.Feature.Type)
		facts := factsClause(slotAndSensitivityHalves(binding, sensitive))
		if facts != "" {
			facts = "    " + facts
		}
		fmt.Fprintf(opts.out, "%s- %s (%s)%s\n", indent, a.InstanceName, opts.colorize.uri(a.Feature.Type), facts)
	}
}

// renderAggregateNodeRequiredAttachments prints the presence mandates the
// node's Component catalog entity declares — each requiredType annotation, as
// "<label>: <type>". The mandates come from the shared catalog lookup (the same
// index the build path resolves against), so they cannot drift from the
// compiler's view. A Component absent from the catalog, or one declaring none,
// prints nothing.
func renderAggregateNodeRequiredAttachments(opts inspectOptions, indent, componentType string, lookup resolver.CatalogLookup) {
	if lookup.Component == nil {
		return
	}
	comp, found := lookup.Component(componentType)
	if !found {
		return
	}
	mandates := types.RequiredAttachmentTypes(comp.Metadata.Annotations)
	if len(mandates) == 0 {
		return
	}
	fmt.Fprintf(opts.out, "%sRequired attachment types:\n", indent)
	for _, m := range mandates {
		fmt.Fprintf(opts.out, "%s  %s: %s\n", indent, m.Label, m.Type)
	}
}

// renderAggregateDependencyGraph prints the reverse view of the uses-graph:
// each target — a node, or one of the components a node exports — followed by
// the nodes that use it. It reads the topology
// edge slice directly (no parallel graph walk). The edge slice carries
// compositional author order (Build's contract); targets appear in first-seen
// edge order and per-target consumers in first-seen edge order, both
// de-duplicated — author order is preserved rather than alphabetized, so the
// rendered graph stays byte-identical across runs without faking determinism.
// A graph with no edges prints `(no dependencies)`.
func renderAggregateDependencyGraph(opts inspectOptions, topo *topology.TopologyResult) {
	fmt.Fprintf(opts.out, "\n%s\n", opts.colorize.header("Dependency Graph:"))
	if len(topo.Edges) == 0 {
		fmt.Fprintln(opts.out, "  (no dependencies)")
		return
	}
	order := []string{}
	consumers := map[string][]string{}
	seen := map[string]map[string]bool{}
	for _, e := range topo.Edges {
		target := types.JoinExportedComponent(e.Target, e.ExportedComponent)
		if _, ok := seen[target]; !ok {
			seen[target] = map[string]bool{}
			order = append(order, target)
		}
		if !seen[target][e.Source] {
			seen[target][e.Source] = true
			consumers[target] = append(consumers[target], e.Source)
		}
	}
	for _, target := range order {
		fmt.Fprintf(opts.out, "  %s\n", target)
		for _, src := range consumers[target] {
			fmt.Fprintf(opts.out, "    ↑ %s\n", src)
		}
	}
}
