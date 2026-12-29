// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package helmcore

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/rendercore"
	"github.com/aggrega-ai/aggrega-cli/internal/redact"
	"github.com/aggrega-ai/aggrega-cli/pkg/selector"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// sortedWorkload is one resource of a render that carries a pod template, with the
// components whose selectors matched the template's labels, by their place among
// the components handed over.
type sortedWorkload struct {
	root      *yaml.Node
	namespace string
	labels    types.OrderedMap[string]
	in        []int
}

// sortByComponent sorts what one render emitted into the components it was
// handed: it returns the render facts of each component, labelled with its name
// and in the order the components arrived, and what each selector matched and
// what no one selector accounts for.
//
// A workload is every resource carrying a pod template: one of the kinds
// [workloadShapeOf] reads, a bare Pod being its own template, and any other
// resource whose spec.template.spec.containers is a list. An item of a
// `kind: List` is sorted as if it stood alone. A selector is matched against the
// template's labels. A workload several components match is reported as shared
// and its facts are labelled for none; one none matches is reported as
// unassigned. Sorting adds no fact: only a resource the whole node's facts
// describe is described by a component's.
//
// A Service goes to the component whose workloads its own selector picks, among
// those landing in the Service's namespace: the one a resource writes, else
// fallbackNamespace. A Service picking the workloads of several components, or of
// none, and one with no selector, is described by the whole node's facts alone.
//
// A controller in a component's facts names the workloads of other components,
// those sorted here that add no fact included, whose pods its matchLabels selects
// in the namespace it lands in — see [selectedOutside].
//
// Not seen: the documents [resourceMappings] cannot parse, and, for a Service,
// the workloads another render of the same component emits.
//
// No selector is quoted. Where withholdValues is set (see [carriesSensitive]),
// every label value in a sentence of the report is the placeholder; a label key
// that only a sensitive selector names is the placeholder too. The kind, the
// name, the namespace and the other keys are written as the document has them.
func sortByComponent(resources []*yaml.Node, fallbackNamespace string, components []rendercore.ComponentSelection, withholdValues bool) ([]rendercore.RenderFact, rendercore.ComponentReport, error) {
	report := rendercore.ComponentReport{
		Matched:    make([]int, len(components)),
		Unassigned: []string{},
		Shared:     []string{},
	}
	keys, err := sensitiveOnlyKeys(components)
	if err != nil {
		return nil, report, err
	}

	var workloads []sortedWorkload
	for _, root := range unlisted(resources) {
		template := anyPodTemplateOf(root)
		if template == nil {
			continue
		}
		w := sortedWorkload{root: root, namespace: writtenNamespace(childOf(root, "metadata"))}
		if labels := stringMapping(pathOf(template, "metadata", "labels")); labels != nil {
			w.labels = *labels
		}
		for i, c := range components {
			matched, err := selector.MatchString(c.Selector, w.labels)
			if err != nil {
				return nil, report, unreadableSelectorErr(c.Name)
			}
			if matched {
				report.Matched[i]++
				w.in = append(w.in, i)
			}
		}
		switch len(w.in) {
		case 0:
			report.Unassigned = append(report.Unassigned, describeWorkload(w, "", withholdValues, keys))
		case 1:
		default:
			names := make([]string, len(w.in))
			for n, i := range w.in {
				names[n] = strconv.Quote(components[i].Name)
			}
			report.Shared = append(report.Shared,
				describeWorkload(w, ", matched by components "+strings.Join(names, ", ")+",", withholdValues, keys))
		}
		workloads = append(workloads, w)
	}

	// Each component's facts are read from its own resources among those the
	// whole node's facts are read from, so an item of a List, which those do not
	// describe, is in no component's either.
	owned := make([][]*yaml.Node, len(components))
	for _, root := range resources {
		if i, ok := componentOf(root, fallbackNamespace, workloads); ok {
			owned[i] = append(owned[i], root)
		}
	}

	var facts []rendercore.RenderFact
	for i, c := range components {
		own, err := renderFactsOf(owned[i], selectedOutside(i, fallbackNamespace, components, workloads))
		if err != nil {
			return nil, report, err
		}
		for _, f := range own {
			f.Component = c.Name
			facts = append(facts, f)
		}
	}
	return facts, report, nil
}

// unlisted is the resources with every `kind: List` replaced by its items.
func unlisted(resources []*yaml.Node) []*yaml.Node {
	var out []*yaml.Node
	for _, root := range resources {
		items := childOf(root, "items")
		if scalarChildValue(root, "kind") != "List" || items == nil || items.Kind != yaml.SequenceNode {
			out = append(out, root)
			continue
		}
		for _, item := range items.Content {
			out = append(out, unlisted([]*yaml.Node{rendercore.UnwrapAlias(item)})...)
		}
	}
	return out
}

// anyPodTemplateOf is the pod template a resource carries, nil where it carries
// none: where its kind keeps it, and for a kind [workloadShapeOf] does not list,
// at spec.template where that holds a list of containers.
func anyPodTemplateOf(root *yaml.Node) *yaml.Node {
	if shape, ok := workloadShapeOf(scalarChildValue(root, "apiVersion"), scalarChildValue(root, "kind")); ok {
		return podTemplateOf(root, shape)
	}
	if containers := pathOf(root, "spec", "template", "spec", "containers"); containers == nil || containers.Kind != yaml.SequenceNode {
		return nil
	}
	return pathOf(root, "spec", "template")
}

// componentOf is the one component a resource the facts describe belongs to,
// false for one in several or in none.
func componentOf(root *yaml.Node, fallbackNamespace string, workloads []sortedWorkload) (int, bool) {
	if isService(scalarChildValue(root, "apiVersion"), scalarChildValue(root, "kind")) {
		return componentOfService(root, fallbackNamespace, workloads)
	}
	for _, w := range workloads {
		if w.root == root && len(w.in) == 1 {
			return w.in[0], true
		}
	}
	return 0, false
}

// componentOfService is the one component whose workloads a Service's selector
// picks, false where it picks those of several or of none.
func componentOfService(service *yaml.Node, fallbackNamespace string, workloads []sortedWorkload) (int, bool) {
	picks := stringMapping(pathOf(service, "spec", "selector"))
	if picks == nil || picks.Len() == 0 {
		return 0, false
	}
	landsIn := func(written string) string { return cmp.Or(written, fallbackNamespace) }
	namespace := landsIn(writtenNamespace(childOf(service, "metadata")))
	var in []int
	for _, w := range workloads {
		if landsIn(w.namespace) == namespace && selector.MatchLabels(*picks, w.labels) {
			in = append(in, w.in...)
		}
	}
	slices.Sort(in)
	if in = slices.Compact(in); len(in) != 1 {
		return 0, false
	}
	return in[0], true
}

// selectedOutside answers, for a controller of the component at own, which
// workloads of the other components its matchLabels selects among those landing in
// the controller's namespace, in the order the render emitted them. As a
// Kubernetes label selector does, an empty matchLabels selects every pod and any
// other none that carries no labels. A workload in no one component is not listed:
// the build refuses it.
func selectedOutside(own int, fallbackNamespace string, components []rendercore.ComponentSelection, workloads []sortedWorkload) func(string, types.OrderedMap[string]) []selectedWorkload {
	return func(namespace string, matchLabels types.OrderedMap[string]) []selectedWorkload {
		var out []selectedWorkload
		for _, w := range workloads {
			if len(w.in) != 1 || w.in[0] == own ||
				cmp.Or(w.namespace, fallbackNamespace) != cmp.Or(namespace, fallbackNamespace) ||
				!selector.MatchLabels(matchLabels, w.labels) {
				continue
			}
			metadata := childOf(w.root, "metadata")
			out = append(out, selectedWorkload{
				Component: components[w.in[0]].Name,
				Kind:      scalarChildValue(w.root, "kind"),
				Name:      scalarChildValue(metadata, "name"),
				Namespace: w.namespace,
			})
		}
		return out
	}
}

// carriesSensitive reports whether anything on a render's input is marked
// sensitive: the values as a whole, a rendered key, the workload, an artifact
// entry or a component's selector. A label can hold any of them, under any key
// and by any route a template takes, so the report on such a render writes no
// label value.
func carriesSensitive(in rendercore.RenderNodeInput) bool {
	if in.Node.SensitiveValues || len(in.Node.SensitiveRenderedKeys) > 0 {
		return true
	}
	if in.WorkloadProjection != nil && in.WorkloadProjection.SensitiveWorkload {
		return true
	}
	if in.ArtifactsProjection != nil && slices.ContainsFunc(in.ArtifactsProjection.Entries,
		func(e rendercore.ArtifactProjectionEntry) bool { return e.SensitiveContent }) {
		return true
	}
	return slices.ContainsFunc(in.Components, func(c rendercore.ComponentSelection) bool { return c.Sensitive })
}

// sensitiveOnlyKeys is the label keys that sensitive selectors name and no other
// selector does, after every selector has been read.
func sensitiveOnlyKeys(components []rendercore.ComponentSelection) (map[string]bool, error) {
	sensitive, plain := map[string]bool{}, map[string]bool{}
	for _, c := range components {
		requirements, err := selector.Parse(c.Selector)
		if err != nil {
			return nil, unreadableSelectorErr(c.Name)
		}
		for _, r := range requirements {
			if c.Sensitive {
				sensitive[r.Key] = true
			} else {
				plain[r.Key] = true
			}
		}
	}
	maps.DeleteFunc(sensitive, func(key string, _ bool) bool { return plain[key] })
	return sensitive, nil
}

// unreadableSelectorErr names the component whose selector does not parse, and
// neither the selector nor the parser's words, which quote it.
func unreadableSelectorErr(component string) error {
	return fmt.Errorf("helm: the selector of component %q is not a label selector", component)
}

// describeWorkload names one workload and its pod labels, in the order the
// document writes them, for a sentence of the component report; matchedBy, where
// not empty, stands between the two.
func describeWorkload(w sortedWorkload, matchedBy string, withholdValues bool, withheldKeys map[string]bool) string {
	metadata := childOf(w.root, "metadata")
	var b strings.Builder
	b.WriteString(scalarChildValue(w.root, "kind"))
	if name := scalarChildValue(metadata, "name"); name != "" {
		b.WriteString(" " + strconv.Quote(name))
	} else if generated := scalarChildValue(metadata, "generateName"); generated != "" {
		b.WriteString(" generated from " + strconv.Quote(generated))
	}
	if w.namespace != "" {
		b.WriteString(" in namespace " + strconv.Quote(w.namespace))
	}
	b.WriteString(matchedBy)
	var labels []string
	for key, value := range w.labels.All() {
		if withholdValues {
			value = redact.Placeholder()
		}
		if withheldKeys[key] {
			key = redact.Placeholder()
		}
		labels = append(labels, key+"="+value)
	}
	if len(labels) == 0 {
		b.WriteString(" with no pod labels")
	} else {
		b.WriteString(" with pod labels " + strings.Join(labels, ", "))
	}
	return b.String()
}
