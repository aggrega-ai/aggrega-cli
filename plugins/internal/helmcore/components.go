// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package helmcore

import (
	"fmt"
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
// A workload is a resource carrying a pod template, as [workloadShapeOf] reads
// one, a bare Pod being its own; a selector is matched against that template's
// labels. Every fact read from a workload goes to the component that matched it.
// A workload several components match is reported as shared and its facts are
// labelled for none; one none matches is reported as unassigned.
//
// A Service goes to the component whose workloads its own selector picks, among
// those writing the Service's namespace. A Service picking the workloads of
// several components, or of none, and one with no selector, is described by the
// whole node's facts alone.
//
// A label value whose key a sensitive selector names is replaced by the
// placeholder in every sentence of the report, and no selector is quoted.
func sortByComponent(resources []*yaml.Node, components []rendercore.ComponentSelection) ([]rendercore.RenderFact, rendercore.ComponentReport, error) {
	report := rendercore.ComponentReport{
		Matched:    make([]int, len(components)),
		Unassigned: []string{},
		Shared:     []string{},
	}
	withheld, err := sensitiveLabelKeys(components)
	if err != nil {
		return nil, report, err
	}

	// owned holds each component's resources, in the order the render emitted them.
	owned := make([][]*yaml.Node, len(components))
	var workloads []sortedWorkload
	for _, root := range resources {
		apiVersion, kind := scalarChildValue(root, "apiVersion"), scalarChildValue(root, "kind")
		shape, ok := workloadShapeOf(apiVersion, kind)
		if !ok {
			continue
		}
		template := pathOf(root, shape.template...)
		if template == nil || template.Kind != yaml.MappingNode {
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
			report.Unassigned = append(report.Unassigned, describeWorkload(w, withheld))
		case 1:
		default:
			names := make([]string, len(w.in))
			for n, i := range w.in {
				names[n] = strconv.Quote(components[i].Name)
			}
			report.Shared = append(report.Shared,
				describeWorkload(w, withheld)+", matched by components "+strings.Join(names, ", "))
		}
		workloads = append(workloads, w)
	}

	// Walked again over every resource, so a Service is placed by the workloads
	// emitted after it as well as before, and each component keeps render order.
	next := 0
	for _, root := range resources {
		if next < len(workloads) && workloads[next].root == root {
			if in := workloads[next].in; len(in) == 1 {
				owned[in[0]] = append(owned[in[0]], root)
			}
			next++
			continue
		}
		if !isService(scalarChildValue(root, "apiVersion"), scalarChildValue(root, "kind")) {
			continue
		}
		if i, ok := componentOfService(root, workloads); ok {
			owned[i] = append(owned[i], root)
		}
	}

	var facts []rendercore.RenderFact
	for i, c := range components {
		own, err := renderFactsOf(owned[i])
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

// componentOfService is the one component whose workloads a Service's selector
// picks, false where it picks those of several or of none.
func componentOfService(service *yaml.Node, workloads []sortedWorkload) (int, bool) {
	picks := stringMapping(pathOf(service, "spec", "selector"))
	if picks == nil || picks.Len() == 0 {
		return 0, false
	}
	namespace := writtenNamespace(childOf(service, "metadata"))
	var in []int
	for _, w := range workloads {
		if w.namespace == namespace && selector.MatchLabels(*picks, w.labels) {
			in = append(in, w.in...)
		}
	}
	slices.Sort(in)
	if in = slices.Compact(in); len(in) != 1 {
		return 0, false
	}
	return in[0], true
}

// sensitiveLabelKeys is the label keys the sensitive selectors name, after every
// selector has been read.
func sensitiveLabelKeys(components []rendercore.ComponentSelection) (map[string]bool, error) {
	keys := map[string]bool{}
	for _, c := range components {
		requirements, err := selector.Parse(c.Selector)
		if err != nil {
			return nil, unreadableSelectorErr(c.Name)
		}
		if !c.Sensitive {
			continue
		}
		for _, r := range requirements {
			keys[r.Key] = true
		}
	}
	return keys, nil
}

// unreadableSelectorErr names the component whose selector does not parse, and
// neither the selector nor the parser's words, which quote it.
func unreadableSelectorErr(component string) error {
	return fmt.Errorf("helm: the selector of component %q is not a label selector", component)
}

// describeWorkload names one workload and its pod labels, in the order the
// document writes them, for a sentence of the component report.
func describeWorkload(w sortedWorkload, withheld map[string]bool) string {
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
	var labels []string
	for key, value := range w.labels.All() {
		if withheld[key] {
			value = redact.Placeholder()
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
