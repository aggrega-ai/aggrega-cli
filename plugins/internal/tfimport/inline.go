// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package tfimport

import (
	"slices"
	"strconv"
	"strings"

	"github.com/aggrega-ai/aggrega-cli/plugins/internal/cloudimport"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/draftyaml"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/schemadraft"
)

// relate reads, in g once its repetitions are expanded, what the rules of
// this package say of resources that are part of another:
//
//   - each child a parent link names is read as part of the one resource its
//     link names, its Node.Parent ([link]); a link is read before any
//     read-in rule writes a resource in place of the reference it reads;
//   - each child a read-in rule names is read in place of the reference each
//     parent referencing it writes at the rule's path ([inline]);
//   - each Amazon ECS task definition with several containers is read with
//     its main container alone, as [mainContainer] chooses it, each other
//     container named not carried where a Recipe runs it; a task definition
//     is narrowed before a service reads it in place of its reference;
//   - an Amazon ECS service registering its tasks with no load balancer,
//     whose task definition maps ports, says so where a row maps it, as a
//     worker serves no traffic on them;
//   - an EventBridge Scheduler schedule says its schedule expression is not
//     carried, as the Recipe deploying the task reads its schedule in fields
//     of its own;
//   - an RDS instance, an Aurora cluster and a Redshift Serverless namespace
//     say what the Recipe a row maps them to makes of the master password
//     they write ([masterPasswords]), and a Cloud SQL user that its password
//     is not carried ([sqlUserPasswords]).
//
// Expanding repetition before relating makes the IDs a reference names those
// of the nodes the graph holds, each instance of a repeated resource relating
// as a resource of its own.
func relate(g *cloudimport.Graph) {
	if g == nil {
		return
	}
	byID := map[string]*cloudimport.Node{}
	for _, n := range g.Nodes {
		if n != nil {
			byID[n.ID] = n
		}
	}
	for _, n := range g.Nodes {
		if n != nil && strings.EqualFold(n.Type, taskDefinitionType) {
			mainContainer(g, n)
		}
	}
	links := ParentLinks()
	for _, n := range g.Nodes {
		if n == nil {
			continue
		}
		for _, l := range links {
			if strings.EqualFold(n.Type, l.Child) {
				link(n, l, byID)
				break
			}
		}
	}
	inline(g, byID)
	for _, n := range g.Nodes {
		if n != nil && strings.EqualFold(n.Type, serviceType) {
			workerPorts(n)
		}
	}
	for _, n := range g.Nodes {
		if n != nil && strings.EqualFold(n.Type, "aws_scheduler_schedule") &&
			propAt(n.Body, propPath("schedule_expression")) != nil {
			n.Says = append(n.Says, "its schedule_expression is not carried: the Recipe deploying the task reads "+
				"the schedule from the Component's values.schedule, as cron fields of its own, so write it there "+
				"in the Aggregate")
		}
	}
	masterPasswords(g)
	sqlUserPasswords(g)
}

// link reads the child n as part of the one node its parent link l names, n's
// Parent; where the link names several nodes, or none the graph holds, n
// stays a node of its own, and the decision on it says why.
func link(n *cloudimport.Node, l ParentLink, byID map[string]*cloudimport.Node) {
	path := dotted(l.Path)
	if !holdsAt(n.Body, path) {
		return
	}
	ids := namedAt(n.Body, path, byID)
	switch {
	case len(ids) == 1 && ids[0] != n.ID:
		n.Parent = ids[0]
	case len(ids) > 1:
		n.Says = append(n.Says, "its "+l.Path+" names "+andList(ids)+", so it is read as part of none of them")
	default:
		n.Says = append(n.Says, "its "+l.Path+" names no resource the configuration declares, so it is read as "+
			"part of none")
	}
}

// inline reads each child a read-in rule names in place of the reference to
// it: where a parent of the rule's type references a node of the child's
// type, its whole value at the rule's path, the child's attributes are written
// there in its place, each parent taking a copy of its own and the child's
// dependencies, and keeping its body as written — the source's own, where the
// reader wrote a provider's settings into it already — which it is drafted
// from where no row maps it. A child no other node references is read in each
// such parent (Node.ReadIn): folded into the first a row maps, drafting
// nothing, and a node of its own where a row maps none of them. A child
// another node references too stays a node of its own, read in place in each
// parent all the same. The decision on a parent a row maps says what it read
// in place of the reference.
func inline(g *cloudimport.Graph, byID map[string]*cloudimport.Node) {
	type reading struct {
		parent, child *cloudimport.Node
		rule          ReadIn
		path          []string
	}
	var reads []reading
	for _, rule := range ReadIns() {
		path := dotted(rule.Path)
		for _, n := range g.Nodes {
			if n == nil || !strings.EqualFold(n.Type, rule.Parent) {
				continue
			}
			ref, ok := propAt(n.Body, path).valueOf().(cloudimport.Ref)
			child := byID[ref.Node]
			if !ok || child == nil || child == n || !strings.EqualFold(child.Type, rule.Child) {
				continue
			}
			reads = append(reads, reading{parent: n, child: child, rule: rule, path: path})
		}
	}
	referenced := map[string]bool{}
	for _, e := range cloudimport.Edges(g) {
		inlined := slices.ContainsFunc(reads, func(rd reading) bool {
			return rd.parent.ID == e.From && rd.child.ID == e.To && slices.Equal(rd.path, e.Path)
		})
		if !inlined && e.Kind != cloudimport.EdgeDepends {
			referenced[e.To] = true
		}
	}
	for _, rd := range reads {
		n, child := rd.parent, rd.child
		if n.AsWritten == nil {
			n.AsWritten = cloneProps(n.Body)
		}
		at := propAt(n.Body, rd.path)
		at.Value, at.Props, at.Items, at.Encoded = nil, cloneProps(child.Body), nil, false
		depend(n, child.DependsOn)
		says := "it references " + draftyaml.Comment(child.ID) + " (" + child.Type + ") at " + rd.rule.Path +
			", whose attributes are read there in place of the reference"
		if referenced[child.ID] {
			says += ", " + draftyaml.Comment(child.ID) + " staying a resource of its own, as another resource " +
				"reads it too"
		}
		n.SaysIfMapped = append(append(n.SaysIfMapped, says), child.SaysIfMapped...)
		if !referenced[child.ID] {
			if len(child.ReadIn) == 0 {
				n.ReportsIfMapped = append(n.ReportsIfMapped, child.ReportsIfMapped...)
			}
			child.ReadIn = append(child.ReadIn, n.ID)
		}
	}
}

// The Amazon ECS types the rules above read.
const (
	serviceType        = "aws_ecs_service"
	taskDefinitionType = "aws_ecs_task_definition"
)

// mainContainer reads, of the containers the task definition n defines at
// container_definitions, where it defines several, the main one alone, which
// the Amazon ECS Recipes run, as [cloudimport.MainContainer] chooses it: the
// one the load balancer of a service running n names, the first such service
// the graph holds, else the first essential one, else the first. n keeps its
// body as written, which it is drafted from where no row maps it; where a row
// maps it, or the service reading it in place of its reference, the decision
// names the main container, and each other is reported not carried.
func mainContainer(g *cloudimport.Graph, n *cloudimport.Node) {
	defs := propAt(n.Body, propPath("container_definitions"))
	if defs == nil || len(defs.Items) < 2 {
		return
	}
	wanted, balanced := balancedContainer(g, n.ID)
	containers := make([]cloudimport.Container, len(defs.Items))
	for i, c := range defs.Items {
		name, _ := literalText(propAt(c.Props, propPath("name")).valueOf())
		ref := propAt(c.Props, propPath("essential"))
		essential, _ := ref.valueOf().(cloudimport.Literal)
		// Amazon ECS treats an omitted essential as true; a reference cannot
		// be known at import time, so it is not taken as essential.
		containers[i] = cloudimport.Container{Balanced: balanced && name == wanted,
			Essential: ref == nil || strings.TrimSpace(string(essential.JSON)) == "true"}
	}
	main := cloudimport.MainContainer(containers)
	mainName := containerName(defs.Items[main], main)
	var others []string
	for i, c := range defs.Items {
		if i == main {
			continue
		}
		name := containerName(c, i)
		others = append(others, name)
		d := cloudimport.ContainerNotCarried(n.ID, name, mainName)
		d.SourceRef = n.Source
		n.ReportsIfMapped = append(n.ReportsIfMapped, d)
	}
	if n.AsWritten == nil {
		n.AsWritten = cloneProps(n.Body)
	}
	defs = propAt(n.Body, propPath("container_definitions"))
	defs.Items = []cloudimport.Prop{defs.Items[main]}
	n.SaysIfMapped = append(n.SaysIfMapped, cloudimport.MainContainerSays(mainName, others))
}

// balancedContainer and containerName read Terraform's attributes where the
// CloudFormation importer's read its template's properties; the rule choosing
// between the containers, and what is said of the others, are the core's.

// balancedContainer returns the container name the load balancer of the
// first service the graph holds running the task definition id names, its
// one load_balancer block or the first of several naming one, false where
// none names one.
func balancedContainer(g *cloudimport.Graph, id string) (string, bool) {
	for _, s := range g.Nodes {
		if s == nil || !strings.EqualFold(s.Type, serviceType) {
			continue
		}
		if ref, ok := propAt(s.Body, propPath("task_definition")).valueOf().(cloudimport.Ref); !ok || ref.Node != id {
			continue
		}
		for _, path := range [][]string{propPath("load_balancer", "container_name"),
			propPath("load_balancer", "*", "container_name")} {
			for _, v := range valuesAt(s.Body, path) {
				if name, ok := literalText(v); ok {
					return name, true
				}
			}
		}
	}
	return "", false
}

// containerName names the container c, the ith a task definition defines: its
// name, else its position.
func containerName(c cloudimport.Prop, i int) string {
	if name, ok := literalText(propAt(c.Props, propPath("name")).valueOf()); ok {
		return draftyaml.Comment(name)
	}
	return "at index " + strconv.Itoa(i)
}

// literalText returns the text v writes as a literal, false where it writes
// none.
func literalText(v cloudimport.Value) (string, bool) {
	lit, ok := v.(cloudimport.Literal)
	if !ok {
		return "", false
	}
	return schemadraft.JSONText(lit.JSON)
}

// workerPorts says, of the Amazon ECS service n where it registers its tasks
// with no load balancer and the main container of the task definition it
// reads in place of its reference maps ports, that a worker serves no
// traffic on them: the row mapping such a service maps it as a worker.
func workerPorts(n *cloudimport.Node) {
	if propAt(n.Body, propPath("load_balancer")) != nil {
		return
	}
	at := container(propPath("task_definition"), "portMappings")
	if propAt(n.Body, at) == nil {
		return
	}
	n.SaysIfMapped = append(n.SaysIfMapped, "it registers its tasks with no load balancer, so it is read as a "+
		"worker, and the ports its task definition's main container maps at "+strings.Join(at, ".")+" serve no "+
		"traffic: where it is a server, register its tasks with a load balancer in the source, or change the "+
		"drafted instance's Component to a server's in the Aggregate")
}

// depend adds each of ids that is not n's own and n does not depend on to
// n's dependencies.
func depend(n *cloudimport.Node, ids []string) {
	for _, id := range ids {
		if id != n.ID && !slices.Contains(n.DependsOn, id) {
			n.DependsOn = append(slices.Clone(n.DependsOn), id)
		}
	}
}

// The walks of a node's body below are a deliberate near-duplicate of the
// CloudFormation importer's: each importer's reader relates its own nodes,
// and the core exports no walk of a body that edits it in place.

// namedAt returns the IDs of the nodes of byID the values of body at path read,
// a segment * standing for each item of a list, in the order read, each once.
func namedAt(body []cloudimport.Prop, path []string, byID map[string]*cloudimport.Node) []string {
	var out []string
	for _, v := range valuesAt(body, path) {
		for _, ref := range refsIn(v) {
			if byID[ref.Node] != nil && !slices.Contains(out, ref.Node) {
				out = append(out, ref.Node)
			}
		}
	}
	return out
}

// refsIn returns the references v reads, a part of composed text included.
func refsIn(v cloudimport.Value) []cloudimport.Ref {
	switch v := v.(type) {
	case cloudimport.Ref:
		return []cloudimport.Ref{v}
	case cloudimport.Compose:
		var out []cloudimport.Ref
		for _, p := range v.Parts {
			out = append(out, refsIn(p)...)
		}
		return out
	}
	return nil
}

// holdsAt reports whether body writes a value at path, a segment * standing
// for any item of a list.
func holdsAt(body []cloudimport.Prop, path []string) bool {
	found := false
	walkAt(body, path, func(cloudimport.Prop) { found = true })
	return found
}

// valuesAt returns the leaf values body writes at path, a segment * standing
// for each item of a list, in order.
func valuesAt(body []cloudimport.Prop, path []string) []cloudimport.Value {
	var out []cloudimport.Value
	walkAt(body, path, func(p cloudimport.Prop) {
		if p.Value != nil {
			out = append(out, p.Value)
		}
	})
	return out
}

// walkAt calls visit with each property of props at path, a segment * standing
// for each item of a list and a digit run for the item of that index.
func walkAt(props []cloudimport.Prop, path []string, visit func(cloudimport.Prop)) {
	if len(path) == 0 {
		return
	}
	seg, rest := path[0], path[1:]
	for i, p := range props {
		if p.Name != seg && (p.Name != "" || seg != "*" && seg != strconv.Itoa(i)) {
			continue
		}
		if len(rest) == 0 {
			visit(p)
			continue
		}
		walkAt(append(slices.Clone(p.Props), p.Items...), rest, visit)
	}
}

// propAt returns the property of body at path, its members named exactly and
// a list's items by index, nil where body writes none there; the property is
// body's own, so a change to it is a change to body.
func propAt(body []cloudimport.Prop, path []string) *propRef {
	props := body
	var at *cloudimport.Prop
	for _, seg := range path {
		at = nil
		if i, err := strconv.Atoi(seg); err == nil && len(props) > 0 && props[0].Name == "" {
			if i >= 0 && i < len(props) {
				at = &props[i]
			}
		} else {
			for i := range props {
				if props[i].Name == seg {
					at = &props[i]
					break
				}
			}
		}
		if at == nil {
			return nil
		}
		props = at.Props
		if at.Items != nil {
			props = at.Items
		}
	}
	return (*propRef)(at)
}

// propRef is a property of a node's body, read and written in place.
type propRef cloudimport.Prop

// valueOf returns the value p holds, nil where p is nil or holds a subtree.
func (p *propRef) valueOf() cloudimport.Value {
	if p == nil {
		return nil
	}
	return p.Value
}

// cloneProps returns a copy of props sharing no list with them.
func cloneProps(props []cloudimport.Prop) []cloudimport.Prop {
	if props == nil {
		return nil
	}
	out := make([]cloudimport.Prop, len(props))
	for i, p := range props {
		p.Props, p.Items = cloneProps(p.Props), cloneProps(p.Items)
		out[i] = p
	}
	return out
}

// andList joins items with commas and a final "and".
func andList(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}
