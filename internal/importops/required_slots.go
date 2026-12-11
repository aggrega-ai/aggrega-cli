// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package importops

import (
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/aggrega-ai/aggrega-abi/go/pkg/abi"

	"github.com/aggrega-ai/aggrega-cli/pkg/entitykind"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// leaveRequiredSlots names, for each instance of the drafted Aggregate's
// components whose Component declares a required attachment slot that no
// attachment of the drafts fills, the slot in a warning, and leaves the
// feature type to attach there for the Release's answers file: the drafted
// Release's entry for the instance gets the slot with an empty type, beneath
// the comment the importer kit writes above every value it leaves, which
// [readOwed] then reads as owed. Left alone, the build halts on the unfilled
// slot without the import having said which slot is owed.
//
// A Component the import itself drafted is not read ([componentOf]).
//
// A slot is filled where the instance declares an attachment under its name in
// the Aggregate, the Release's entry for it does, or the Release attaches one
// of that name at its own top level, from where it cascades onto the instance.
// Only a Release declaring its components directly under spec is edited; where
// the Release is absent or declares boundaries, the warning is all there is.
// The drafts are returned unchanged where nothing is owed, so one source
// drafts one byte sequence on every run.
func leaveRequiredSlots(files []abi.ScaffoldFile, recipes RecipeIndex) ([]abi.ScaffoldFile, []abi.Diagnostic) {
	cat, ok := recipes.(owedCatalog)
	if !ok || cat.CatalogLookup().Component == nil {
		return files, nil
	}
	aggregateAt, releaseAt := -1, -1
	for i, f := range files {
		switch draftKind(f.Content) {
		case entitykind.Aggregate:
			if aggregateAt < 0 {
				aggregateAt = i
			}
		case entitykind.Release:
			if releaseAt < 0 {
				releaseAt = i
			}
		}
	}
	if aggregateAt < 0 {
		return files, nil
	}
	aggregate, err := readDraft(files[aggregateAt].Content)
	if err != nil {
		return files, nil
	}
	var release, releaseSpec *yaml.Node
	if releaseAt >= 0 {
		if release, err = readDraft(files[releaseAt].Content); err != nil {
			release = nil
		} else {
			_, releaseSpec = mappingEntry(release, "spec")
		}
	}
	releaseComponents := mappingValue(releaseSpec, "components")
	lookup := cat.CatalogLookup()
	var diags []abi.Diagnostic
	var owedSlots []instanceSlot
	_, spec := mappingEntry(aggregate, "spec")
	eachEntry(mappingValue(spec, "components"), func(key string, inst *yaml.Node) {
		comp, drafted, found := componentOf(recipes, lookup, scalarValue(mappingValue(inst, "type")))
		if !found || drafted {
			return
		}
		for slot, def := range comp.Spec.FeaturesSchema.All() {
			if !def.Required || mappingValue(mappingValue(inst, "features"), slot) != nil ||
				mappingValue(mappingValue(mappingValue(releaseComponents, key), "features"), slot) != nil ||
				mappingValue(mappingValue(releaseSpec, "features"), slot) != nil {
				continue
			}
			text := fmt.Sprintf("the instance %s of %s requires an attachment at the slot %s, and the drafts attach "+
				"none there, so the build halts on the unfilled slot", key, scalarValue(mappingValue(inst, "type")), slot)
			if mappingValue(releaseComponents, key) != nil {
				text += ": the Release leaves features." + slot + ".type for its answers file, to be answered with the " +
					"feature type attached there and mapped in the Manifest"
				owedSlots = append(owedSlots, instanceSlot{key: key, slot: slot})
			} else {
				text += ": attach a Feature at that slot in the Aggregate or the Release"
			}
			diags = append(diags, warnDiagnostic(text))
		}
	})
	if len(owedSlots) == 0 {
		return files, diags
	}
	out := slices.Clone(files)
	out[releaseAt].Content = leaveSlots(files[releaseAt].Content, releaseComponents, owedSlots)
	return out, diags
}

// componentOf resolves the Component typ names through recipes' view, and
// reports whether the import itself drafted it: the slots a drafted Component
// declares are its importer's own, which draws the credentials it carries in
// its own forms, so only a catalog Component's required slots are read.
func componentOf(recipes RecipeIndex, lookup resolver.CatalogLookup, typ string) (types.Component, bool, bool) {
	if view, ok := recipes.(interface {
		resolve(string) (types.Component, bool, bool)
	}); ok {
		return view.resolve(typ)
	}
	c, found := lookup.Component(typ)
	return c, false, found
}

// instanceSlot is an attachment slot of the instance keyed key.
type instanceSlot struct{ key, slot string }

// leaveSlots writes into content, the drafted Release whose components node is
// components, each of slots under its instance's entry as features.<slot>.type
// holding an empty string, beneath the comment saying it is left for the
// Release: in the entry's features block where it has one, and in a block it
// adds at the end of the entry otherwise. Every other byte is kept. An entry
// written as an empty flow mapping is rewritten as a block first.
func leaveSlots(content string, components *yaml.Node, slots []instanceSlot) string {
	lines := strings.Split(content, "\n")
	type insertion struct {
		after int
		text  []string
	}
	var inserts []insertion
	for i := 0; i+1 < len(components.Content); i += 2 {
		key, entry := components.Content[i], components.Content[i+1]
		var mine []string
		for _, s := range slots {
			if s.key == key.Value {
				mine = append(mine, s.slot)
			}
		}
		if len(mine) == 0 {
			continue
		}
		indent := strings.Repeat(" ", key.Column-1+2)
		if entry.Kind == yaml.MappingNode && len(entry.Content) == 0 {
			lines[key.Line-1] = strings.TrimRight(strings.TrimSuffix(strings.TrimRight(lines[key.Line-1], " "), "{}"), " ")
			entry.Content = nil
			inserts = append(inserts, insertion{after: key.Line, text: slotLines(indent, true, mine)})
			continue
		}
		featuresKey, features := mappingEntry(entry, "features")
		if features != nil && features.Kind == yaml.MappingNode && features.Style&yaml.FlowStyle == 0 {
			inserts = append(inserts, insertion{after: lastLine(features),
				text: slotLines(strings.Repeat(" ", featuresKey.Column-1+2), false, mine)})
			continue
		}
		inserts = append(inserts, insertion{after: lastLine(entry), text: slotLines(indent, true, mine)})
	}
	slices.SortStableFunc(inserts, func(a, b insertion) int { return b.after - a.after })
	for _, in := range inserts {
		lines = slices.Insert(lines, in.after, in.text...)
	}
	return strings.Join(lines, "\n")
}

// slotLines are the lines leaving each of slots for the Release at indent: the
// features key first where block says to open one, then each slot's comment,
// key and empty type.
func slotLines(indent string, block bool, slots []string) []string {
	var out []string
	inner := indent
	if block {
		out = append(out, indent+"features:")
		inner += "  "
	}
	for _, slot := range slots {
		out = append(out, inner+"# "+leftHeading()+" features."+slot+".type, the feature type the instance "+
			"attaches at the required slot "+slot+".", inner+slot+":", inner+"  type: \"\"")
	}
	return out
}

// lastLine is the last line of n's content, one-based.
func lastLine(n *yaml.Node) int {
	last := n.Line
	if n.Kind == yaml.ScalarNode && (n.Style&yaml.LiteralStyle != 0 || n.Style&yaml.FoldedStyle != 0) {
		last += strings.Count(strings.TrimRight(n.Value, "\n"), "\n") + 1
	}
	for _, c := range n.Content {
		last = max(last, lastLine(c))
	}
	return last
}
