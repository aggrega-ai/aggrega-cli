// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package tfimport

import (
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/aggrega-ai/aggrega-cli/plugins/internal/cloudimport"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/draftyaml"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/tfimport/tfaddr"
	"github.com/aggrega-ai/aggrega-pdk/go/pkg/aggrega"
	"github.com/aggrega-ai/aggrega-pdk/go/pkg/importer"
	"github.com/hashicorp/hcl/v2"
)

// installedModule is one record of the modules terraform init installed, as
// .terraform/modules/modules.json writes it: the call's Key, the names of the
// calls from the root module joined by dots ("db", "db.label"; empty for the
// root module's own record); the Source it installed the module from, a
// registry address qualified by the host of the registry it was resolved at,
// never the call's own text; the Version it installed, for an exact version
// and a range alike, empty for a source of no registry; and the Dir it
// installed the module in.
type installedModule struct{ Key, Source, Version, Dir string }

// installedModules is the record of the modules terraform init installed
// beside the root module.
type installedModules struct {
	// File is the record's name, as the import was handed it; empty where it
	// was handed none.
	File string
	// Modules are its records, in the order written.
	Modules []installedModule
}

// readInstalled reads the record of the modules terraform init installed
// beside the module in the directory dir, its .terraform/modules/modules.json,
// through the host's parser of JSON: its records, in the order written. A
// request holding none reads none. A record that does not parse, or whose
// Modules is no list of records, halts with the importer kit's parse-failed
// naming it, as Terraform refuses to read the configuration's modules from it.
func readInstalled(dir string, files []file, parse cloudimport.ParseFunc) (installedModules, []aggrega.Diagnostic) {
	dir = path.Clean(dir)
	for _, f := range files {
		if classify(f.Name) != kindInstalled {
			continue
		}
		if holder, _, _ := underDotTerraform(f.Name); holder != dir {
			continue
		}
		tree, err := parse("json", f.Bytes)
		var record struct{ Modules []installedModule }
		if err == nil {
			err = json.Unmarshal(tree, &record)
		}
		if err != nil {
			return installedModules{}, []aggrega.Diagnostic{importer.ParseFailed(aggrega.ImportSource{Name: f.Name},
				formatName, err)}
		}
		return installedModules{File: f.Name, Modules: record.Modules}, nil
	}
	return installedModules{}, nil
}

// callArguments are the arguments of a module call Terraform reads itself,
// beside the meta-arguments: where its module comes from and the providers it
// hands it. No variable of the module takes them, and a module node's body
// leaves them out.
var callArguments = []string{"source", "version", "providers"}

// progress is how far a value read once is.
type progress int

// The steps of a value read once.
const (
	pending progress = iota
	inProgress
	settled
)

// instance is one module instance the graph reads: the root module, or a
// local module flattened under the call reading it.
type instance struct {
	// s is the scope its expressions are lowered in: its prefix is the
	// call's address and a dot, empty at the root.
	s *scope
	// up is the instance whose configuration writes the call reading this
	// one, nil for the root; at is that call's block.
	up *instance
	at block
	// key is the call's key in the record of the installed modules: the names
	// of the calls from the root joined by dots, empty for the root.
	key string
	// calls are the local module calls its configuration writes, by name:
	// each flattened, or not read with why.
	calls map[string]*localCall
	// children are the instances its local module calls read, in the order
	// written.
	children []*instance
	// own are the nodes of its resources, data sources and published module
	// calls, in the order written.
	own []*cloudimport.Node
	// deps are the IDs of the nodes each of its own nodes depends on beside
	// its own dependencies: those the call reading it depends on, then its
	// caller's.
	deps []string
	// bound is how far its variables are bound to the call's arguments.
	bound progress
	// outputs are its outputs, each read once, by name.
	outputs map[string]*outputRead
	// contributed are the IDs of the nodes it contributes, its own and those
	// of the instances its calls read, in ID order; nil until known.
	contributed []string
}

// localCall is one local module call of an instance's configuration.
type localCall struct {
	// child is the instance the call reads, nil where it is not read.
	child *instance
	// why says, where child is nil, why the call is not read, as what each
	// output of it the configuration reads owes.
	why string
}

// outputRead is one output of a flattened local module, read once.
type outputRead struct {
	value cloudimport.Prop
	state progress
}

// dependent is a node whose depends_on is read once every node is known.
type dependent struct {
	n    *cloudimport.Node
	inst *instance
	blk  block
}

// builder reads a root module and the local modules it reaches into one
// graph.
type builder struct {
	dirs      map[string]*config
	installed installedModules
	// instances are the module instances read, the root first, each before
	// the instances its calls read, in the order the calls are written.
	instances []*instance
	// nested counts the resources, data sources and module calls of the
	// local modules flattened so far, which [cloudimport.MaxNestedResources]
	// bounds.
	nested int
	// checked records, by directory, whether the addresses its configuration
	// declares were found distinct.
	checked map[string]bool
	pending []dependent
	// diags are what reading reports, in order; halts the halts among them;
	// notes the graph's notes beside those naming what is not read.
	diags, halts []aggrega.Diagnostic
	notes        []string
}

// buildGraph reads the root module root, and every local module it reaches,
// into the core's graph, its parameters and the variable files read and not
// read those vars holds:
//
//   - each resource is a node of its address, its type, its body lowered
//     ([scope.body]) and the file and line it is written at; each data source
//     is one too, under data.<type>.<name>, marked Existing;
//   - each local module call — a source written ./ or ../ — naming a
//     directory of dirs, keyed by its path inside the imported directory ("."
//     for that directory), is flattened: its module's resources, data
//     sources and calls are read under module.<call>. before their addresses,
//     its variables bound to the call's arguments, lowered in the caller's
//     scope, else to their defaults, and module.<call>.<output> read as the
//     value that output lowers to; module calls nested in it are flattened
//     alike;
//   - each other module call — a registry, private registry, git, OCI or
//     other source — is one node of the module form, module.<call>, typed by
//     its address's registry key ([tfaddr.Address.Key]), its module's path
//     the source as written and its version the exact one the call states,
//     else the one the record of the installed modules gives for the call's
//     key where that record installed it from the source the call names, its
//     body the call's arguments but its source, version, providers and
//     meta-arguments;
//   - a node's depends_on names the nodes it depends on, a flattened call
//     naming each node its module contributes, and every node a flattened
//     call contributes depends on what that call depends on.
//
// The root module's outputs are the graph's outputs. The graph reads the
// configuration files of each directory read, then the variable files read
// and the record of the installed modules; it does not read the files each
// directory read skips, the directories of dirs no call reaches, each named by
// its path ending in a slash, and the variable files not read. Its notes name
// what of the variables the draft does not carry, then each block a directory
// read holds that is not read, then each record of the installed modules not
// used.
//
// A local module call whose directory lies outside the imported directory,
// or holds no configuration of dirs, and a call writing no literal source,
// are not read, with a linked-source-not-read warning naming each; a call
// whose module would take the local modules read past
// [cloudimport.MaxNestedResources] resources, data sources and calls is not
// read, with a resource-not-carried warning naming it. Each output of a call
// not read that the configuration reads is text the draft does not write,
// owing why. A call setting no value of a variable its module declares with
// no default, and one setting an argument its module declares no variable
// of, are reported value-not-carried, and so are an argument and an output
// larger than [cloudimport.MaxValueSize], neither of which is carried. Local
// module calls reading one another's directories in a cycle, and a directory
// declaring one address twice, halt with source-refused, as Terraform refuses
// them, and no graph is returned.
func buildGraph(root *config, dirs map[string]*config, installed installedModules, vars variables) (*cloudimport.Graph, []aggrega.Diagnostic) {
	b := &builder{dirs: dirs, installed: installed, checked: map[string]bool{}}
	b.reach(b.instance(nil, block{}, root, "", ""))
	if len(b.halts) > 0 {
		return nil, b.diags
	}
	for _, inst := range b.instances[1:] {
		b.bind(inst)
	}
	for _, inst := range b.instances {
		b.read(inst)
	}
	b.depend()
	g := b.graph(vars)
	return g, b.diags
}

// instance returns a new instance of the module read into cfg, flattened
// under the call at of the instance up, its IDs opened by prefix and its key
// in the record of the installed modules key, and records it among the
// instances read.
func (b *builder) instance(up *instance, at block, cfg *config, prefix, key string) *instance {
	inst := &instance{up: up, at: at, key: key, calls: map[string]*localCall{}, outputs: map[string]*outputRead{}}
	inst.s = &scope{cfg: cfg, prefix: prefix, locals: cfg.locals()}
	if up != nil {
		inst.s.args = map[string]cloudimport.Prop{}
	}
	inst.s.outputs = func(call, name string) (cloudimport.Prop, bool) { return b.output(inst, call, name) }
	b.instances = append(b.instances, inst)
	return inst
}

// address returns the address of the call an instance is read under, its
// scope's prefix without the closing dot; "the root module" for the root.
func (inst *instance) address() string {
	if inst.up == nil {
		return "the root module"
	}
	return strings.TrimSuffix(inst.s.prefix, ".")
}

// reach reads which local module calls of inst's configuration are
// flattened, in the order written, and reaches each instance they read in
// turn, so that the instances are known before any value is lowered.
func (b *builder) reach(inst *instance) {
	if !b.distinct(inst.s.cfg) {
		return
	}
	for _, blk := range inst.s.cfg.Blocks {
		if blk.Kind != "module" || len(blk.Labels) != 1 {
			continue
		}
		source, ok := moduleSource(blk.Body)
		switch {
		case !ok:
			b.notRead(inst, blk, cloudimport.CodeLinkedSourceNotRead, fmt.Sprintf("the module call %s at %s writes no "+
				"literal source, which Terraform requires of a module call, so it is not read: write its source as a "+
				"literal string", inst.s.prefix+"module."+blk.Labels[0], writtenAt(blk)),
				"which writes no literal source")
		case tfaddr.Parse(source).Kind == tfaddr.Local:
			b.flatten(inst, blk, source)
		}
	}
}

// distinct reports whether the configuration cfg declares each address once:
// each resource, data source and module call. A directory declaring one twice
// halts with source-refused naming both, once, as Terraform refuses it.
func (b *builder) distinct(cfg *config) bool {
	if ok, seen := b.checked[cfg.Dir]; seen {
		return ok
	}
	at := map[string]string{}
	ok := true
	for _, blk := range cfg.Blocks {
		addr, declares := declaredAddress(blk)
		if !declares {
			continue
		}
		first, twice := at[addr]
		if !twice {
			at[addr] = writtenAt(blk)
			continue
		}
		ok = false
		d := cloudimport.Report(cloudimport.CodeSourceRefused, fmt.Sprintf("the module %s declares %s twice, at %s and "+
			"at %s, which Terraform refuses, so the configuration is not read: remove one of them, or rename it",
			unitPath(cfg.Dir), addr, first, writtenAt(blk)))
		d.SourceRef = blk.File
		b.halt(d)
	}
	b.checked[cfg.Dir] = ok
	return ok
}

// declaredAddress returns the address a resource, data source or module call
// block declares in its module, false for a block of any other kind.
func declaredAddress(blk block) (string, bool) {
	switch {
	case blk.Kind == "resource" && len(blk.Labels) == 2:
		return blk.Labels[0] + "." + blk.Labels[1], true
	case blk.Kind == "data" && len(blk.Labels) == 2:
		return "data." + blk.Labels[0] + "." + blk.Labels[1], true
	case blk.Kind == "module" && len(blk.Labels) == 1:
		return "module." + blk.Labels[0], true
	}
	return "", false
}

// halt records the halt d.
func (b *builder) halt(d aggrega.Diagnostic) {
	b.diags = append(b.diags, d)
	b.halts = append(b.halts, d)
}

// warn records d, written in the file named file.
func (b *builder) warn(code cloudimport.Code, file, message string) {
	d := cloudimport.Report(code, message)
	d.SourceRef = file
	b.diags = append(b.diags, d)
}

// notRead records the local module call blk of inst's configuration as not
// read, reporting message under code; each output of it the configuration
// reads owes why.
func (b *builder) notRead(inst *instance, blk block, code cloudimport.Code, message, why string) {
	b.warn(code, blk.File, message)
	inst.calls[blk.Labels[0]] = &localCall{why: why}
}

// flatten reaches the local module call blk of inst's configuration, of the
// source given: the directory it names, joined to inst's, is read as an
// instance flattened under the call, unless it lies outside the imported
// directory, holds no configuration of the import, is the directory of inst
// or of a call reading inst, or would take the local modules read past
// [cloudimport.MaxNestedResources].
func (b *builder) flatten(inst *instance, blk block, source string) {
	name := blk.Labels[0]
	address := inst.s.prefix + "module." + name
	at := writtenAt(blk)
	target := path.Join(inst.s.cfg.Dir, source)
	if target == ".." || strings.HasPrefix(target, "../") {
		b.notRead(inst, blk, cloudimport.CodeLinkedSourceNotRead, fmt.Sprintf("the module call %s at %s reads the "+
			"local module %s, which lies outside the imported directory, so it is not read: no resource of it is "+
			"drafted, and each of its outputs the configuration reads is left for the author; import the directory "+
			"holding both the root module and %s", address, at, source, source),
			"whose module "+source+" lies outside the imported directory")
		return
	}
	cfg := b.dirs[target]
	if cfg == nil {
		b.notRead(inst, blk, cloudimport.CodeLinkedSourceNotRead, fmt.Sprintf("the module call %s at %s reads the "+
			"local module %s, the directory %s, which holds no configuration file the import was handed, so it is "+
			"not read: no resource of it is drafted, and each of its outputs the configuration reads is left for the "+
			"author; import the directory holding its .tf or .tf.json files", address, at, source, unitPath(target)),
			"whose module "+source+" holds no configuration file the import was handed")
		return
	}
	for x := inst; x != nil; x = x.up {
		if x.s.cfg.Dir == target {
			b.cycle(x, inst, blk, target)
			return
		}
	}
	count := 0
	for _, c := range cfg.Blocks {
		if _, declares := declaredAddress(c); declares {
			count++
		}
	}
	if b.nested+count > cloudimport.MaxNestedResources {
		why := fmt.Sprintf("as the local modules of the import declare more than the %d resources it reads of them",
			cloudimport.MaxNestedResources)
		b.notRead(inst, blk, cloudimport.CodeResourceNotCarried, fmt.Sprintf("the module call %s at %s is not read, "+
			"%s: no resource of %s is drafted for it, and each of its outputs the configuration reads is left for "+
			"the author", address, at, why, unitPath(target)), "which is not read, "+why)
		return
	}
	b.nested += count
	child := b.instance(inst, blk, cfg, address+".", joinKey(inst.key, name))
	inst.calls[name] = &localCall{child: child}
	inst.children = append(inst.children, child)
	b.reach(child)
}

// cycle halts with source-refused on the call blk of inst's configuration,
// which reads target, the directory of x, inst itself or a call reading it:
// the calls from x to blk read one another in a cycle.
func (b *builder) cycle(x, inst *instance, blk block, target string) {
	var links []string
	for y := inst; ; y = y.up {
		links = append(links, y.address()+" ("+unitPath(y.s.cfg.Dir)+")")
		if y == x {
			break
		}
	}
	slices.Reverse(links)
	address := inst.s.prefix + "module." + blk.Labels[0]
	links = append(links, address+" ("+unitPath(target)+")")
	d := cloudimport.Report(cloudimport.CodeSourceRefused, fmt.Sprintf("the local module calls read one another in a "+
		"cycle, which Terraform refuses: %s, so the configuration is not read; remove the module call %s at %s",
		strings.Join(links, ", which calls "), address, writtenAt(blk)))
	d.SourceRef = blk.File
	b.halt(d)
}

// bind binds, once, the variables of the module child reads to the arguments
// of the call reading it, false where that binding is under way: each
// variable to its argument, lowered in the caller's scope, else to its
// default. A variable the call sets no value of and that declares no
// default, an argument naming no variable, and an argument larger than
// [cloudimport.MaxValueSize], which is not carried, are reported
// value-not-carried.
func (b *builder) bind(child *instance) bool {
	switch child.bound {
	case settled:
		return true
	case inProgress:
		return false
	}
	child.bound = inProgress
	defer func() { child.bound = settled }()
	caller, blk, cfg := child.up.s, child.at, child.s.cfg
	address, at, module := child.address(), writtenAt(child.at), unitPath(cfg.Dir)
	var declared []block
	for _, v := range cfg.Blocks {
		if v.Kind == "variable" && len(v.Labels) == 1 && !slices.ContainsFunc(declared, func(d block) bool {
			return d.Labels[0] == v.Labels[0]
		}) {
			declared = append(declared, v)
		}
	}
	attrs, _ := blk.Body.JustAttributes()
	written := map[string]*hcl.Attribute{}
	for _, a := range byOffset(attrs) {
		switch {
		case slices.Contains(metaArguments, a.Name), slices.Contains(callArguments, a.Name):
			continue
		case !slices.ContainsFunc(declared, func(v block) bool { return v.Labels[0] == a.Name }):
			b.warn(cloudimport.CodeValueNotCarried, blk.File, fmt.Sprintf("the module call %s at %s sets the argument "+
				"%s, which its module %s declares no variable of, so it is not read: remove it from the call, or "+
				"declare the variable in %s", address, at, a.Name, module, module))
			continue
		}
		written[a.Name] = a
	}
	for _, v := range declared {
		name := v.Labels[0]
		if a := written[name]; a != nil {
			p, _ := caller.prop(a.Expr)
			if cloudimport.PropSize(p) > cloudimport.MaxValueSize {
				b.warn(cloudimport.CodeValueNotCarried, blk.File, fmt.Sprintf("the argument %s of the module call %s "+
					"at %s is %s", name, address, at, cloudimport.TooLarge()))
				p = owedProp("var."+name, "it reads the variable "+name+" of "+address+", whose argument is "+
					cloudimport.TooLarge())
			}
			child.s.args[name] = p
			continue
		}
		if content, _, _ := v.Body.PartialContent(variableSchema); content != nil && content.Attributes["default"] != nil {
			child.s.args[name] = cloudimport.Prop{Value: child.s.defaultOf(content.Attributes["default"].Expr)}
			continue
		}
		b.warn(cloudimport.CodeValueNotCarried, blk.File, fmt.Sprintf("the module call %s at %s sets no value of the "+
			"variable %s, which its module %s declares with no default, as Terraform requires one, so what reads it "+
			"is not carried: set %s in the call, or declare a default for it in %s", address, at, name, module, name,
			module))
	}
	return true
}

// output returns the value the output name of the module call call of inst's
// configuration holds where the call is local: the value it lowers to in the
// instance the call reads, and where the call is not read, text the draft
// does not write, owing why. False where the call is no local module call,
// and a reference reads the output of its module node.
func (b *builder) output(inst *instance, call, name string) (cloudimport.Prop, bool) {
	c := inst.calls[call]
	if c == nil {
		return cloudimport.Prop{}, false
	}
	text := "module." + call + "." + name
	if c.child == nil {
		return owedProp(text, "it reads the output "+name+" of the module call "+inst.s.prefix+"module."+call+", "+
			c.why), true
	}
	return b.outputOf(c.child, name, text), true
}

// outputOf returns, read once, the value the output name of child lowers to,
// as the text given reads it: text the draft does not write where child's
// module declares no such output, or one of no value, where the output reads
// itself through the
// arguments of the module calls, and where it is larger than
// [cloudimport.MaxValueSize], which is reported value-not-carried.
func (b *builder) outputOf(child *instance, name, text string) cloudimport.Prop {
	address := child.address()
	circular := owedProp(text, "it reads the output "+name+" of "+address+", which the arguments of the module calls "+
		"read in turn, a cycle the import does not follow")
	o := child.outputs[name]
	if o == nil {
		o = &outputRead{}
		child.outputs[name] = o
	}
	switch o.state {
	case settled:
		return o.value
	case inProgress:
		return circular
	}
	if !b.bind(child) {
		return circular
	}
	o.state = inProgress
	var expr hcl.Expression
	var blk block
	for _, c := range child.s.cfg.Blocks {
		if c.Kind == "output" && len(c.Labels) == 1 && c.Labels[0] == name {
			if content, _, _ := c.Body.PartialContent(valueSchema); content != nil && content.Attributes["value"] != nil {
				expr, blk = content.Attributes["value"].Expr, c
			}
			break
		}
	}
	switch {
	case expr == nil:
		o.value = owedProp(text, "it reads the output "+name+" of "+address+", which its module "+
			unitPath(child.s.cfg.Dir)+" does not declare")
	default:
		p, _ := child.s.prop(expr)
		if cloudimport.PropSize(p) > cloudimport.MaxValueSize {
			b.warn(cloudimport.CodeValueNotCarried, blk.File, fmt.Sprintf("the output %s of %s, at %s, is %s", name,
				address, writtenAt(blk), cloudimport.TooLarge()))
			p = owedProp(text, "it reads the output "+name+" of "+address+", which is "+cloudimport.TooLarge())
		}
		o.value = p
	}
	o.state = settled
	return o.value
}

// valueSchema reads an output's value.
var valueSchema = &hcl.BodySchema{Attributes: []hcl.AttributeSchema{{Name: "value"}}}

// owedProp is text the draft does not write, owing why.
func owedProp(text, why string) cloudimport.Prop {
	return cloudimport.Prop{Value: cloudimport.Opaque{Text: text, Target: formatName, Owed: why}}
}

// read reads the nodes of inst's configuration, in the order written: each
// resource and data source, and each module call it does not flatten.
func (b *builder) read(inst *instance) {
	for _, blk := range inst.s.cfg.Blocks {
		var n *cloudimport.Node
		switch blk.Kind {
		case "resource", "data":
			if len(blk.Labels) != 2 {
				continue
			}
			n = b.resource(inst, blk)
		case "module":
			if len(blk.Labels) != 1 || inst.calls[blk.Labels[0]] != nil {
				continue
			}
			source, _ := moduleSource(blk.Body)
			n = b.module(inst, blk, source)
		default:
			continue
		}
		inst.own = append(inst.own, n)
		b.pending = append(b.pending, dependent{n: n, inst: inst, blk: blk})
	}
}

// resource returns the node of the resource or data source blk of inst's
// configuration.
func (b *builder) resource(inst *instance, blk block) *cloudimport.Node {
	typ, name := blk.Labels[0], blk.Labels[1]
	n := &cloudimport.Node{ID: inst.s.prefix + typ + "." + name, Type: typ, Form: cloudimport.FormRaw,
		Source: writtenAt(blk)}
	if blk.Kind == "data" {
		n.ID, n.Existing = inst.s.prefix+"data."+typ+"."+name, true
	}
	body, diags := inst.s.body(blk.Body)
	b.diags = append(b.diags, diags...)
	n.Body = body
	return n
}

// module returns the node of the module call blk of inst's configuration,
// whose module is no local one, of the source given.
func (b *builder) module(inst *instance, blk block, source string) *cloudimport.Node {
	body, diags := inst.s.body(blk.Body)
	b.diags = append(b.diags, diags...)
	body = slices.DeleteFunc(body, func(p cloudimport.Prop) bool { return slices.Contains(callArguments, p.Name) })
	if len(body) == 0 {
		body = nil
	}
	return &cloudimport.Node{ID: inst.s.prefix + "module." + blk.Labels[0], Type: tfaddr.Parse(source).Key(),
		Form: cloudimport.FormModule, Module: &cloudimport.ModuleRef{Path: source, Version: b.version(inst, blk, source)},
		Body: body, Source: writtenAt(blk)}
}

// versionSchema reads a module call's version.
var versionSchema = &hcl.BodySchema{Attributes: []hcl.AttributeSchema{{Name: "version"}}}

// version returns the version of the module the call blk of inst's
// configuration, of the source given, calls: the exact version its version
// argument states ([exactVersion]); else the version the record of the
// installed modules gives the call's key, where that record installed it
// from the source the call names, as [tfaddr.Address.Key] reads both — the
// record writes a registry address qualified by its host, which the call
// need not; else empty. A record of the call's key installed from another
// source is not used, and a note names it.
func (b *builder) version(inst *instance, blk block, source string) string {
	if content, _, _ := blk.Body.PartialContent(versionSchema); content != nil && content.Attributes["version"] != nil {
		if text, ok := literalString(content.Attributes["version"].Expr); ok {
			if v, exact := exactVersion(text); exact {
				return v
			}
		}
	}
	key := joinKey(inst.key, blk.Labels[0])
	for _, rec := range b.installed.Modules {
		if rec.Key != key {
			continue
		}
		if tfaddr.Parse(rec.Source).Key() != tfaddr.Parse(source).Key() {
			b.notes = append(b.notes, "The module call "+draftyaml.Comment(inst.s.prefix+"module."+blk.Labels[0])+
				" names "+draftyaml.Comment(source)+", and "+draftyaml.Comment(b.installed.File)+" records it "+
				"installed from "+draftyaml.Comment(rec.Source)+", another module, so the version that record holds "+
				"is not read: terraform init has not run since the call changed.")
			return ""
		}
		return rec.Version
	}
	return ""
}

// exactPattern matches a version constraint stating one exact version, as
// Terraform reads one: the version alone or after =, a leading v allowed.
var exactPattern = regexp.MustCompile(`^=?\s*v?([0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?)$`)

// exactVersion returns the version a version constraint states exactly —
// "6.1.0" and "= 6.1.0" state 6.1.0 —, false for a range such as "~> 6.0" and
// for any other constraint.
func exactVersion(constraint string) (string, bool) {
	m := exactPattern.FindStringSubmatch(strings.TrimSpace(constraint))
	if m == nil {
		return "", false
	}
	return m[1], true
}

// joinKey returns the key of the call name in the record of the installed
// modules, made by the instance whose key is up.
func joinKey(up, name string) string {
	if up == "" {
		return name
	}
	return up + "." + name
}

// writtenAt names where blk is written, as <file>:<line>.
func writtenAt(blk block) string {
	return fmt.Sprintf("%s:%d", blk.File, blk.Range.Start.Line)
}

// dependsOnSchema reads a block's depends_on.
var dependsOnSchema = &hcl.BodySchema{Attributes: []hcl.AttributeSchema{{Name: "depends_on"}}}

// depend gives each node the IDs of the nodes it depends on: those its
// depends_on names, then those the call flattening its instance, and each
// call flattening that call's, depend on.
func (b *builder) depend() {
	for _, inst := range b.instances[1:] {
		inst.deps = addNew(b.dependencies(inst.up, inst.at), inst.up.deps...)
	}
	for _, p := range b.pending {
		deps := addNew(b.dependencies(p.inst, p.blk), p.inst.deps...)
		deps = slices.DeleteFunc(deps, func(id string) bool { return id == p.n.ID })
		if len(deps) > 0 {
			p.n.DependsOn = deps
		}
	}
}

// dependencies returns the IDs of the nodes the depends_on of blk, of inst's
// configuration, names, each once, in the order written: a resource's, a data
// source's and a published module call's, an index after it selecting the
// instance its key names, and for a flattened local module call each node it
// contributes. A call not read names none.
func (b *builder) dependencies(inst *instance, blk block) []string {
	content, _, _ := blk.Body.PartialContent(dependsOnSchema)
	if content == nil || content.Attributes["depends_on"] == nil {
		return nil
	}
	items, diags := hcl.ExprList(content.Attributes["depends_on"].Expr)
	if diags.HasErrors() {
		return nil
	}
	var out []string
	for _, item := range items {
		tr, diags := hcl.AbsTraversalForExpr(item)
		if !diags.HasErrors() {
			out = addNew(out, inst.dependency(tr)...)
		}
	}
	return out
}

// dependency returns the IDs of the nodes tr, one item of a depends_on of
// inst's configuration, names.
func (inst *instance) dependency(tr hcl.Traversal) []string {
	root := tr.RootName()
	name, ok := attrNameAt(tr, 1)
	if !ok {
		return nil
	}
	rest := tr[2:]
	var id string
	switch root {
	case "module":
		if c := inst.calls[name]; c != nil {
			if c.child == nil {
				return nil
			}
			return c.child.contribution()
		}
		id = inst.s.prefix + "module." + name
	case "data":
		dataName, ok := attrNameAt(rest, 0)
		if !ok {
			return nil
		}
		id, rest = inst.s.prefix+"data."+name+"."+dataName, rest[1:]
	case "var", "local", "count", "each", "path", "terraform", "self":
		return nil
	default:
		id = inst.s.prefix + root + "." + name
	}
	if len(rest) > 0 {
		if idx, isIndex := rest[0].(hcl.TraverseIndex); isIndex {
			if key, ok := keyText(idx.Key); ok {
				id += "-" + key
			}
		}
	}
	return []string{id}
}

// contribution returns the IDs of the nodes inst contributes, its own and
// those of the instances its calls read, in ID order.
func (inst *instance) contribution() []string {
	if inst.contributed != nil {
		return inst.contributed
	}
	out := []string{}
	for _, n := range inst.own {
		out = append(out, n.ID)
	}
	for _, c := range inst.children {
		out = append(out, c.contribution()...)
	}
	slices.Sort(out)
	inst.contributed = out
	return out
}

// addNew returns out with each of ids it does not hold appended, in order.
func addNew(out []string, ids ...string) []string {
	for _, id := range ids {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// graph returns the graph the instances read, as [buildGraph] says.
func (b *builder) graph(vars variables) *cloudimport.Graph {
	g := &cloudimport.Graph{Format: formatName, Params: vars.Params}
	for _, inst := range b.instances {
		g.Nodes = append(g.Nodes, inst.own...)
	}
	slices.SortStableFunc(g.Nodes, func(x, y *cloudimport.Node) int { return strings.Compare(x.ID, y.ID) })
	top := b.instances[0]
	for _, blk := range top.s.cfg.Blocks {
		if blk.Kind != "output" || len(blk.Labels) != 1 {
			continue
		}
		content, _, _ := blk.Body.PartialContent(valueSchema)
		if content == nil || content.Attributes["value"] == nil {
			continue
		}
		v, diags := top.s.lower(content.Attributes["value"].Expr)
		b.diags = append(b.diags, diags...)
		g.Outputs = append(g.Outputs, cloudimport.Output{Name: blk.Labels[0], Value: v})
	}
	var read []string
	var blocks []string
	for _, inst := range b.instances {
		cfg := inst.s.cfg
		if slices.Contains(read, cfg.Dir) {
			continue
		}
		read = append(read, cfg.Dir)
		g.Read = append(g.Read, slices.Sorted(maps.Keys(cfg.Src))...)
		g.NotRead = append(g.NotRead, cfg.Skipped...)
		for _, entry := range cfg.NotRead {
			blocks = append(blocks, "The block "+draftyaml.Comment(entry)+" is not read: the draft carries nothing "+
				"it declares.")
		}
	}
	for _, dir := range slices.Sorted(maps.Keys(b.dirs)) {
		if !slices.Contains(read, dir) {
			g.NotRead = append(g.NotRead, unitPath(dir))
		}
	}
	g.Read = append(g.Read, vars.Read...)
	if b.installed.File != "" {
		g.Read = append(g.Read, b.installed.File)
	}
	g.NotRead = append(g.NotRead, vars.NotRead...)
	g.Notes = slices.Concat(vars.Notes, blocks, b.notes)
	return g
}

// keyLabels returns the label each node of g is keyed by, and each instance a
// literal repetition of one deploys, by ID: the text the format's Key gives
// that ID, which [cloudimport.Format.Keys] numbers where two still share one.
//
// A node's label is its name — a resource's or a data source's name label, a
// module call's name — after the names of the local module calls it is
// flattened under, joined by hyphens: aws_db_instance.orders is orders, and
// module.db.aws_db_instance.this db-this. An instance takes its node's label
// and its key, under the ID [cloudimport.Expand] gives it, <id>-<key>:
// aws_sqs_queue.q over the keys a and b deploys q-a and q-b. Where two nodes
// would take one label, or an instance one the other or its instance takes,
// each of them takes its type's before it — the resource's type without its
// provider's prefix, module for a module call: aws_db_instance.main and
// aws_ecs_service.main are db-instance-main and ecs-service-main. Each label
// is written as a key is ([importer.Slug]).
func keyLabels(g *cloudimport.Graph) map[string]string {
	if g == nil {
		return nil
	}
	type labelled struct {
		n     *cloudimport.Node
		label string
		keys  []string
	}
	var ls []labelled
	for _, n := range g.Nodes {
		if n == nil {
			continue
		}
		l := labelled{n: n, label: nameLabel(n)}
		if n.Repeat != nil {
			l.keys = n.Repeat.Keys
		}
		ls = append(ls, l)
	}
	takers := map[string][]int{}
	take := func(label string, i int) {
		s := importer.Slug(label)
		if !slices.Contains(takers[s], i) {
			takers[s] = append(takers[s], i)
		}
	}
	for i, l := range ls {
		take(l.label, i)
		for _, k := range l.keys {
			take(l.label+"-"+k, i)
		}
	}
	shared := func(l labelled) bool {
		if len(takers[importer.Slug(l.label)]) > 1 {
			return true
		}
		return slices.ContainsFunc(l.keys, func(k string) bool { return len(takers[importer.Slug(l.label+"-"+k)]) > 1 })
	}
	out := map[string]string{}
	for i, l := range ls {
		if shared(l) {
			ls[i].label = typeLabel(l.n) + "-" + l.label
		}
		for _, k := range l.keys {
			out[l.n.ID+"-"+k] = importer.Slug(ls[i].label + "-" + k)
		}
	}
	for _, l := range ls {
		out[l.n.ID] = importer.Slug(l.label)
	}
	return out
}

// nameLabel returns the name n is labelled by: its name after the names of
// the local module calls it is flattened under, joined by hyphens. A
// resource's, a data source's and a module call's name is the last segment
// of its ID, as Terraform names hold no dot; the calls are the segments
// module.<call> open the ID with.
func nameLabel(n *cloudimport.Node) string {
	id := n.ID
	dot := strings.LastIndex(id, ".")
	if dot < 0 {
		return id
	}
	head, name := id[:dot], id[dot+1:]
	if n.Form == cloudimport.FormModule {
		head = strings.TrimSuffix(head, "module")
	} else {
		head = strings.TrimSuffix(strings.TrimSuffix(head, n.Type), "data.")
	}
	calls := strings.TrimPrefix(strings.TrimSuffix(head, "."), "module.")
	if calls == "" {
		return name
	}
	return strings.Join(append(strings.Split(calls, ".module."), name), "-")
}

// typeLabel returns the type a node's label opens with where two nodes share
// one: module for a module call, and a resource's or a data source's type
// without its provider's prefix, the text to its first underscore.
func typeLabel(n *cloudimport.Node) string {
	if n.Form == cloudimport.FormModule {
		return "module"
	}
	if _, rest, ok := strings.Cut(n.Type, "_"); ok && rest != "" {
		return rest
	}
	return n.Type
}
