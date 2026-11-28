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
	"strconv"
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

// moduleCallArguments are the arguments of a module call Terraform reads
// itself: where its module comes from, how the call repeats, what it depends
// on and the providers it hands its module. No variable of the module takes
// them, and a module node's body leaves them out.
var moduleCallArguments = []string{"source", "version", "count", "for_each", "providers", "depends_on"}

// progress is how far a value read once is.
type progress int

// The steps of a value read once.
const (
	pending progress = iota
	inProgress
	settled
)

// moduleDir is what the reader reads of a module directory once, however
// many instances read it.
type moduleDir struct {
	cfg *config
	// variables are the variables it declares, each by its first
	// declaration, in the order written; variable holds them by name, and
	// defaults the default each declaring one gives, lowered as [scope.defaultOf]
	// lowers it.
	variables []block
	variable  map[string]block
	defaults  map[string]cloudimport.Value
	// locals are its local values, as [config.locals] reads them.
	locals map[string]hcl.Expression
	// outputs are its outputs' blocks, each by its first declaration, by name.
	outputs map[string]block
	// callNames are the names of the module calls it writes, local or not.
	callNames map[string]bool
	// configures holds the local names of the providers its provider blocks
	// configure.
	configures map[string]bool
	// required are the providers its required_providers declare
	// ([providers.readRequired]): the sources its local names are read by.
	required providers
	// cost is what one instance of it counts toward
	// [cloudimport.MaxNestedResources]: its resources, data sources, module
	// calls and variables, and its local values, each it writes.
	cost int
}

// callRead is what the reader reads of a local module call's block once,
// however many instances of the module writing it read it: the arguments it
// sets that its module declares a variable of, by name.
type callRead struct {
	written map[string]*hcl.Attribute
}

// instance is one module instance the graph reads: the root module, or a
// local module flattened under the call reading it.
type instance struct {
	// m is the module directory it reads, and s the scope its expressions
	// are lowered in: its prefix is the call's address and a dot, empty at
	// the root.
	m *moduleDir
	s *scope
	// up is the instance whose configuration writes the call reading this
	// one, nil for the root; at is that call's block.
	up *instance
	at block
	// key is the call's key in the record of the installed modules: the names
	// of the calls from the root joined by dots, empty for the root.
	key string
	// addr opens the Terraform address of each node the instance declares, as
	// prefix opens its ID: module.<call>. for a call read once, and
	// module.<call>[<key>]. for an instance of an expanded call, whose ID
	// opens with module.<call>-<key>. instead; empty at the root.
	addr string
	// repeat is what the call reads of the instance its count or for_each
	// deploys where the call is expanded, nil elsewhere.
	repeat *repeatKey
	// calls are the local module calls its configuration writes, by name:
	// each flattened, or not read with why.
	calls map[string]*localCall
	// named holds the names its expanded calls' instances take, so no two
	// take one.
	named map[string]bool
	// children are the instances its local module calls read, in the order
	// written, an expanded call's in the order of its keys.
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
	// child is the instance the call reads, nil where it is not read or is
	// expanded.
	child *instance
	// by is the meta-argument an expanded call repeats by, keys the keys of
	// its instances and keyed the instance each reads, aligned with keys.
	by    string
	keys  []string
	keyed []*instance
	// why says, where the call is not read, why, as what each output of it
	// the configuration reads owes.
	why string
}

// instances returns the instances the call reads: its one child, or each
// instance of an expanded call; none where it is not read.
func (c *localCall) instances() []*instance {
	if c.child != nil {
		return []*instance{c.child}
	}
	return c.keyed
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
	// modules are the module directories read, and calls the local module
	// calls' blocks read, each by where it is written.
	modules map[string]*moduleDir
	calls   map[string]*callRead
	// instances are the module instances read, the root first, each before
	// the instances its calls read, in the order the calls are written.
	instances []*instance
	// nested counts what the instances of local modules flattened so far
	// cost ([moduleDir.cost]), which [cloudimport.MaxNestedResources] bounds.
	nested int
	// repeats counts the instances the literal repetitions read so far
	// deploy: the read's budget of expansions, which every repetition of it
	// spends ([builder.repeatOf]).
	repeats cloudimport.Budget
	// params are the root module's parameters, which a count deploying its
	// one instance under a variable reads the type of.
	params []cloudimport.Parameter
	// provs are the root module's providers, and table the mapping table,
	// its rows merged, whose rows' Overrides take the settings of a provider
	// configuration ([builder.carry]); carried records each setting carried
	// into a node ([settingKey]).
	provs   providers
	table   cloudimport.Table
	carried map[string]bool
	// checked records, by directory, whether the addresses its configuration
	// declares were found distinct.
	checked map[string]bool
	// addresses are the Terraform address of each node read and how it
	// repeats, by its ID.
	addresses map[string]nodeAddress
	pending   []dependent
	// diags are what reading reports, in order, each once; seen holds them;
	// halts are the halts among them; notes the graph's notes beside those
	// naming what is not read.
	diags, halts []aggrega.Diagnostic
	seen         map[string]bool
	notes        []string
}

// buildGraph reads the root module root, and every local module it reaches,
// into the core's graph, its parameters and the variable files read and not
// read those vars holds:
//
//   - each resource is a node of its address, its type, its body lowered
//     ([scope.body]), the file and line it is written at and the provider it
//     belongs to, with the version the lock file records ([builder.resource]);
//     each data source is one too, under data.<type>.<name>, marked Existing;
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
//     body the call's arguments but those Terraform reads itself
//     ([moduleCallArguments]);
//   - a node's depends_on names the nodes it depends on, a flattened call
//     naming each node its module contributes, and every node a flattened
//     call contributes depends on what that call depends on.
//
// The root module's outputs are the graph's outputs. The graph reads the
// configuration files of each directory read, then the variable files read,
// the record of the installed modules and the dependency lock file provs
// reads; it does not read the files each directory read skips, the
// directories of dirs no call reaches, each named by its path ending in a
// slash, and the variable files not read. Its notes name what of the
// variables the draft does not carry, then each block a directory read holds
// that is not read, then each record of the installed modules not used and
// each block repeating over no key, in the order read.
//
// A resource, a data source and a published module call repeated by a count
// or a for_each is one node whose Repeat deploys an instance for each key the
// source states literally, each lowered reading that key as count.index,
// each.key and each.value ([builder.repeatOf], [builder.repeated]); a count
// of one instance or none under a boolean variable deploys its one instance
// under that variable's parameter, and a count or a for_each stating no
// literal keys leaves the node one instance. A local module call stating
// literal keys is flattened once for each, under the name <call>-<key>, or
// where a module call of the same configuration or an instance named before
// takes that name, <call>-<key>-<n>, the least n from 2 none takes: its
// arguments are lowered reading that key, and module.<call>[<key>].<output>
// reads that instance's output. Its count or for_each is lowered before any
// variable of the module writing it is bound or any output of a module call
// is read, which decide nothing of which instances there are: one reading
// either, below the root, states no literal keys. A local module call
// repeating over no key is not read, nothing of its module drafted, with a
// resource-not-carried warning naming it, as the core warns of a resource
// repeating over no key; one stating no literal keys, one whose count deploys
// one instance or none under a variable — the draft writing no active on each
// resource it flattens —, and one whose instances would take the local modules
// read past [cloudimport.MaxNestedResources] are read once, with a
// repetition-not-expanded warning naming each, and an output of any instance
// of it reads that one.
//
// Each resource takes the settings of the provider configuration it deploys
// through that a Recipe takes as infra.overrides keys ([builder.carry]),
// followed through the providers argument of each local module call on the
// way to the root module ([builder.configurationOf]); a provider block's
// setting no resource takes, each setting of a local module's provider block,
// each resource deploying through an aliased provider configuration, and a
// published module call handing its module an aliased configuration are
// reported provider-configuration-not-carried.
//
// A local module call whose directory lies
// outside the imported directory, or holds no configuration of dirs, and a
// call writing no literal source, are not read, with a
// linked-source-not-read warning naming each; a call whose module would take
// the local modules read past [cloudimport.MaxNestedResources] as
// [moduleDir.cost] counts them is not read, with a resource-not-carried
// warning naming it. Each output of a call not read that the configuration
// reads is text the draft does not write, owing why. A call setting no value
// of a variable its module declares with no default, and one setting an
// argument its module declares no variable of, are reported
// value-not-carried, and so are an argument and an output larger than
// [cloudimport.MaxValueSize], neither of which is carried. Each warning on a
// call's or an output's block is reported once, however many instances read
// it. Local module calls reading one another's directories in a cycle, and a
// directory declaring one address twice, halt with source-refused, as
// Terraform refuses them, and no graph is returned.
func buildGraph(root *config, dirs map[string]*config, installed installedModules, vars variables, provs providers) (*cloudimport.Graph, []aggrega.Diagnostic) {
	g, _, diags := build(root, dirs, installed, vars, provs)
	return g, diags
}

// nodeAddress is the Terraform address of a node, and the meta-argument it
// repeats by, count or for_each, empty where it repeats by neither: an
// instance its repetition deploys is addressed by it and the instance's key
// in brackets.
type nodeAddress struct{ at, by string }

// build reads the graph [buildGraph] reads, and returns beside it the
// Terraform address of each of its nodes, by ID, as its repetitions leave it
// unexpanded.
func build(root *config, dirs map[string]*config, installed installedModules, vars variables,
	provs providers) (*cloudimport.Graph, map[string]nodeAddress, []aggrega.Diagnostic) {
	b := &builder{dirs: dirs, installed: installed, modules: map[string]*moduleDir{}, calls: map[string]*callRead{},
		checked: map[string]bool{}, seen: map[string]bool{}, params: vars.Params, provs: provs,
		carried: map[string]bool{}, addresses: map[string]nodeAddress{}}
	// A table whose rows Rows refuses maps no node, so no setting is carried.
	t := Table()
	rows, _ := t.Rows()
	b.table = cloudimport.Table{Generated: rows, Images: t.Images}
	b.reach(b.instance(nil, block{}, b.module(root), "", ""))
	if len(b.halts) > 0 {
		return nil, nil, b.diags
	}
	for _, inst := range b.instances[1:] {
		b.bind(inst)
	}
	for _, inst := range b.instances {
		b.read(inst)
	}
	b.depend()
	b.settingsNotCarried()
	g := b.graph(vars)
	return g, b.addresses, b.diags
}

// module returns what the reader reads once of the module directory read
// into cfg.
func (b *builder) module(cfg *config) *moduleDir {
	if m := b.modules[cfg.Dir]; m != nil {
		return m
	}
	m := &moduleDir{cfg: cfg, variable: map[string]block{}, defaults: map[string]cloudimport.Value{},
		locals: cfg.locals(), outputs: map[string]block{}, callNames: map[string]bool{}, configures: map[string]bool{},
		required: providers{sources: map[string]string{}}}
	s := &scope{cfg: cfg}
	for _, blk := range cfg.Blocks {
		switch {
		case blk.Kind == "variable" && len(blk.Labels) == 1:
			m.cost++
			name := blk.Labels[0]
			if _, seen := m.variable[name]; seen {
				continue
			}
			m.variables = append(m.variables, blk)
			m.variable[name] = blk
			if content, _, _ := blk.Body.PartialContent(variableSchema); content != nil &&
				content.Attributes["default"] != nil {
				m.defaults[name] = s.defaultOf(content.Attributes["default"].Expr)
			}
		case blk.Kind == "locals":
			attrs, _ := blk.Body.JustAttributes()
			m.cost += len(attrs)
		case blk.Kind == "output" && len(blk.Labels) == 1:
			if _, seen := m.outputs[blk.Labels[0]]; !seen {
				m.outputs[blk.Labels[0]] = blk
			}
		case blk.Kind == "provider" && len(blk.Labels) == 1:
			m.configures[blk.Labels[0]] = true
		case blk.Kind == "terraform":
			m.required.readRequired(blk)
		default:
			if _, declares := declaredAddress(blk); declares {
				m.cost++
			}
			if blk.Kind == "module" && len(blk.Labels) == 1 {
				m.callNames[blk.Labels[0]] = true
			}
		}
	}
	b.modules[cfg.Dir] = m
	return m
}

// instance returns a new instance of the module m, flattened under the call
// at of the instance up, its IDs opened by prefix and its key in the record
// of the installed modules key, and records it among the instances read.
func (b *builder) instance(up *instance, at block, m *moduleDir, prefix, key string) *instance {
	inst := &instance{m: m, up: up, at: at, key: key, calls: map[string]*localCall{}, named: map[string]bool{},
		outputs: map[string]*outputRead{}}
	inst.s = &scope{cfg: m.cfg, prefix: prefix, locals: m.locals}
	if up != nil {
		inst.s.args = map[string]cloudimport.Prop{}
	}
	inst.s.outputs = func(call, key string, indexed bool, name string) (cloudimport.Prop, bool) {
		return b.output(inst, call, key, indexed, name)
	}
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
// turn, so that the instances are known before any value is lowered. It
// reads no further once reading halts.
func (b *builder) reach(inst *instance) {
	if !b.distinct(inst.m.cfg) {
		return
	}
	for _, blk := range inst.m.cfg.Blocks {
		if len(b.halts) > 0 {
			return
		}
		if blk.Kind != "module" || len(blk.Labels) != 1 {
			continue
		}
		source, ok := moduleSource(blk.Body)
		switch {
		case !ok:
			b.notRead(inst, blk, cloudimport.CodeLinkedSourceNotRead, fmt.Sprintf("the module call %s at %s writes no "+
				"literal source, which Terraform requires of a module call, so it is not read: write its source as a "+
				"literal string", "module."+blk.Labels[0], writtenAt(blk)), "which writes no literal source")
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
		b.report(d)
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

// report records each of diags that is not recorded already: one condition
// of one block, read in every instance of its module, is reported once.
func (b *builder) report(diags ...aggrega.Diagnostic) {
	for _, d := range diags {
		key := d.Severity + "\x00" + d.Code + "\x00" + d.SourceRef + "\x00" + d.Message
		if b.seen[key] {
			continue
		}
		b.seen[key] = true
		b.diags = append(b.diags, d)
		if d.Severity == aggrega.SeverityHalt {
			b.halts = append(b.halts, d)
		}
	}
}

// warn reports a diagnostic of code written in the file named file.
func (b *builder) warn(code cloudimport.Code, file, message string) {
	d := cloudimport.Report(code, message)
	d.SourceRef = file
	b.report(d)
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
// instance flattened under the call, or as one instance for each key a call
// stating literal keys deploys ([builder.expand]), unless the call deploys no
// instance, or the directory lies outside the imported directory, holds no
// configuration of the import, is the directory of inst or of a call reading
// inst, or would take the local modules read past
// [cloudimport.MaxNestedResources]. Any other call repeated by a count or a
// for_each is read once.
func (b *builder) flatten(inst *instance, blk block, source string) {
	name := blk.Labels[0]
	call, at := "module."+name, writtenAt(blk)
	r := b.repeatOf(blk, inst.keyScope())
	if r.none() {
		b.notRead(inst, blk, cloudimport.CodeResourceNotCarried, fmt.Sprintf("the module call %s at %s repeats over no "+
			"key, its %s deploying no instance, so its module %s is not read and nothing of it is drafted: where its "+
			"resources are wanted, write their instances in the Aggregate", call, at, r.by, source),
			"which deploys no instance, its "+r.by+" repeating over no key")
		b.notes = append(b.notes, "The module call "+draftyaml.Comment(inst.s.prefix+call)+" at "+draftyaml.Comment(at)+
			" repeats over no key, its "+r.by+" deploying no instance, so nothing of its module is drafted.")
		return
	}
	target := path.Join(inst.m.cfg.Dir, source)
	if target == ".." || strings.HasPrefix(target, "../") {
		b.notRead(inst, blk, cloudimport.CodeLinkedSourceNotRead, fmt.Sprintf("the module call %s at %s reads the "+
			"local module %s, which lies outside the imported directory, so it is not read: no resource of it is "+
			"drafted, and each of its outputs the configuration reads is left for the author; import the directory "+
			"holding both the root module and %s", call, at, source, source),
			"whose module "+source+" lies outside the imported directory")
		return
	}
	cfg := b.dirs[target]
	if cfg == nil {
		b.notRead(inst, blk, cloudimport.CodeLinkedSourceNotRead, fmt.Sprintf("the module call %s at %s reads the "+
			"local module %s, the directory %s, which holds no configuration file the import was handed, so it is "+
			"not read: no resource of it is drafted, and each of its outputs the configuration reads is left for the "+
			"author; import the directory holding its .tf or .tf.json files", call, at, source, unitPath(target)),
			"whose module "+source+" holds no configuration file the import was handed")
		return
	}
	for x := inst; x != nil; x = x.up {
		if x.m.cfg.Dir == target {
			b.cycle(x, inst, blk, target)
			return
		}
	}
	m := b.module(cfg)
	address := inst.s.prefix + call
	if b.nested+m.cost > cloudimport.MaxNestedResources {
		why := fmt.Sprintf("as the local modules of the import declare more than the %d resources, variables and "+
			"local values it reads of them", cloudimport.MaxNestedResources)
		b.notRead(inst, blk, cloudimport.CodeResourceNotCarried, fmt.Sprintf("the module call %s at %s is not read, "+
			"%s: no resource of %s is drafted for it, and each of its outputs the configuration reads is left for "+
			"the author", address, at, why, unitPath(target)), "which is not read, "+why)
		return
	}
	switch {
	case r.by == "":
	case r.keys != nil && r.condition == nil && b.nested+len(r.keys)*m.cost <= cloudimport.MaxNestedResources:
		b.expand(inst, blk, m, r)
		return
	case r.keys != nil && r.condition == nil:
		b.readOnce(blk, r.by, source, fmt.Sprintf("over %d keys, whose instances would take the local modules read "+
			"past the %d resources, variables and local values the import reads of them, so the import does not "+
			"expand it", len(r.keys), cloudimport.MaxNestedResources))
	case r.condition != nil:
		b.readOnce(blk, r.by, source, "of one instance or none under a variable, which the import does not expand, "+
			"as the draft writes no active on each resource it flattens")
	default:
		b.readOnce(blk, r.by, source, "which the import does not expand")
	}
	b.nested += m.cost
	child := b.instance(inst, blk, m, address+".", joinKey(inst.key, name))
	child.addr = inst.addr + call + "."
	inst.calls[name] = &localCall{child: child}
	inst.children = append(inst.children, child)
	b.reach(child)
}

// readOnce warns repetition-not-expanded of the local module call blk, of
// the source given, repeated by its meta-argument by, which why says the
// import does not expand: its module is read once.
func (b *builder) readOnce(blk block, by, source, why string) {
	b.warn(cloudimport.CodeRepetitionNotExpanded, blk.File, fmt.Sprintf("the module call %s at %s is repeated by its %s "+
		"%s: its module %s is read once, each of its resources drafted once, and an output of any instance of the "+
		"call reads that one; write in the Aggregate an instance for each further copy the source deploys",
		"module."+blk.Labels[0], writtenAt(blk), by, why, source))
}

// expand reaches the local module call blk of inst's configuration, of the
// module m, once for each key r states: each instance is flattened under the
// name <call>-<key> ([instance.instanceName]), its arguments lowered reading
// that key's values, and every instance costs what one of m does toward
// [cloudimport.MaxNestedResources].
func (b *builder) expand(inst *instance, blk block, m *moduleDir, r repetition) {
	name := blk.Labels[0]
	c := &localCall{by: r.by, keys: r.keys}
	b.nested += len(r.keys) * m.cost
	for i := range r.keys {
		prefix := inst.s.prefix + "module." + inst.instanceName(name, r.keys[i]) + "."
		child := b.instance(inst, blk, m, prefix, joinKey(inst.key, name))
		child.addr = inst.addr + "module." + name + "[" + keyWritten(r.by, r.keys[i]) + "]."
		child.repeat = &r.each[i]
		c.keyed = append(c.keyed, child)
		inst.children = append(inst.children, child)
	}
	inst.calls[name] = c
	for _, child := range c.keyed {
		b.reach(child)
	}
}

// instanceName returns the name the instance of the key given of the module
// call call of inst's configuration is flattened under: <call>-<key>, or
// where a module call of the configuration or an instance named before takes
// that name, <call>-<key>-<n>, the least n from 2 none takes, as the core
// names the instances of a repeated resource ([cloudimport.Expand]).
func (inst *instance) instanceName(call, key string) string {
	base := call + "-" + key
	name := base
	for i := 2; inst.m.callNames[name] || inst.named[name]; i++ {
		name = base + "-" + strconv.Itoa(i)
	}
	inst.named[name] = true
	return name
}

// keyScope returns the scope the count or the for_each of a local module
// call of inst's configuration is lowered in while the instances are
// reached: inst's own, reading no output of a module call, which is read only
// once every instance is known; below the root, inst's variables are not yet
// bound then, and reading one states no literal keys.
func (inst *instance) keyScope() *scope {
	s := *inst.s
	s.outputs = nil
	return &s
}

// callScope returns the scope the arguments of the call reading inst are
// lowered in: its caller's, reading the values of inst's key where the call
// is expanded.
func (inst *instance) callScope() *scope {
	return inst.up.s.with(inst.repeat)
}

// cycle halts with source-refused on the call blk of inst's configuration,
// which reads target, the directory of x, inst itself or a call reading it:
// the calls from x to blk read one another in a cycle.
func (b *builder) cycle(x, inst *instance, blk block, target string) {
	var links []string
	for y := inst; ; y = y.up {
		links = append(links, y.address()+" ("+unitPath(y.m.cfg.Dir)+")")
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
	b.report(d)
}

// callOf returns what the reader reads once of the call blk to the module m:
// the arguments it sets that m declares a variable of. An argument naming no
// variable, and a variable it sets no value of that declares no default,
// are reported value-not-carried, once.
func (b *builder) callOf(blk block, m *moduleDir) *callRead {
	key := fmt.Sprintf("%s#%d", blk.File, blk.Range.Start.Byte)
	if c := b.calls[key]; c != nil {
		return c
	}
	c := &callRead{written: map[string]*hcl.Attribute{}}
	call, at, module := "module."+blk.Labels[0], writtenAt(blk), unitPath(m.cfg.Dir)
	attrs, _ := blk.Body.JustAttributes()
	for _, a := range byOffset(attrs) {
		if slices.Contains(moduleCallArguments, a.Name) {
			continue
		}
		if _, declared := m.variable[a.Name]; !declared {
			b.warn(cloudimport.CodeValueNotCarried, blk.File, fmt.Sprintf("the module call %s at %s sets the argument "+
				"%s, which its module %s declares no variable of, so it is not read: remove it from the call, or "+
				"declare the variable in %s", call, at, a.Name, module, module))
			continue
		}
		c.written[a.Name] = a
	}
	for _, v := range m.variables {
		name := v.Labels[0]
		if _, set := c.written[name]; set {
			continue
		}
		if _, defaulted := m.defaults[name]; !defaulted {
			b.warn(cloudimport.CodeValueNotCarried, blk.File, fmt.Sprintf("the module call %s at %s sets no value of "+
				"the variable %s, which its module %s declares with no default, as Terraform requires one, so what "+
				"reads it is not carried: set %s in the call, or declare a default for it in %s", call, at, name,
				module, name, module))
		}
	}
	b.calls[key] = c
	return c
}

// bind binds, once, the variables of the module child reads to the arguments
// of the call reading it, false where that binding is under way: each
// variable to its argument, lowered in the caller's scope reading child's key
// where the call is expanded ([instance.callScope]), else to its default; one
// with neither is bound to nothing, as [builder.callOf] reports. An argument
// larger than [cloudimport.MaxValueSize] is not carried, and is reported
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
	c := b.callOf(child.at, child.m)
	address := child.address()
	for _, v := range child.m.variables {
		name := v.Labels[0]
		a := c.written[name]
		if a == nil {
			if def, ok := child.m.defaults[name]; ok {
				child.s.args[name] = cloudimport.Prop{Value: def}
			}
			continue
		}
		p, _ := child.callScope().prop(a.Expr)
		if cloudimport.PropSize(p) > cloudimport.MaxValueSize {
			b.warn(cloudimport.CodeValueNotCarried, child.at.File, fmt.Sprintf("the argument %s of the module call %s "+
				"at %s is %s", name, "module."+child.at.Labels[0], writtenAt(child.at), cloudimport.TooLarge()))
			p = owedProp("var."+name, "it reads the variable "+name+" of "+address+", whose argument is "+
				cloudimport.TooLarge())
		}
		child.s.args[name] = p
	}
	return true
}

// output returns the value the output name of the module call call of inst's
// configuration holds where the call is local, read with the key given where
// indexed says an index right after the call reads one: the value it lowers
// to in the instance the call reads — for an expanded call, the instance of
// that key —, and where the call is not read, text the draft does not write,
// owing why. A call read once reads its one instance whatever the key; an
// expanded call read by no key, or by one it deploys no instance of, is text
// the draft does not write. False where the call is no local module call, and
// a reference reads the output of its module node.
func (b *builder) output(inst *instance, call, key string, indexed bool, name string) (cloudimport.Prop, bool) {
	c := inst.calls[call]
	if c == nil {
		return cloudimport.Prop{}, false
	}
	address := inst.s.prefix + "module." + call
	text := "module." + call + "." + name
	if indexed {
		text = "module." + call + "[" + keyWritten(c.by, key) + "]." + name
	}
	switch {
	case c.keyed != nil && !indexed:
		return owedProp(text, "it reads the output "+name+" of the module call "+address+" by no key, and the call "+
			"deploys an instance for each key of its "+c.by+", which the draft carries as no one value"), true
	case c.keyed != nil:
		i := slices.Index(c.keys, key)
		if i < 0 {
			return owedProp(text, "it reads the output "+name+" of the instance "+keyWritten(c.by, key)+" of the "+
				"module call "+address+", whose "+c.by+" deploys no such instance"), true
		}
		return b.outputOf(c.keyed[i], name, text), true
	case c.child == nil:
		return owedProp(text, "it reads the output "+name+" of the module call "+address+", "+c.why), true
	}
	return b.outputOf(c.child, name, text), true
}

// keyWritten writes the key of an instance as an index reads it: a count's
// index as a number, a for_each's key as a quoted string.
func keyWritten(by, key string) string {
	if by == "count" {
		return key
	}
	return strconv.Quote(key)
}

// outputOf returns, read once, the value the output name of child lowers to,
// as the text given reads it. It is text the draft does not write where
// child's module declares no such output, or one of no value; where the
// output reads itself through the arguments of the module calls; and where
// it is larger than [cloudimport.MaxValueSize], which is reported
// value-not-carried. An output its module marks sensitive, reading an
// attribute of a resource whole, is a credential read from that resource,
// named by the attribute, which a consumer reading it is warned of as a
// credential read from another resource is.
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
	sensitive := false
	blk, declared := child.m.outputs[name]
	if declared {
		if content, _, _ := blk.Body.PartialContent(valueSchema); content != nil && content.Attributes["value"] != nil {
			expr = content.Attributes["value"].Expr
			if a := content.Attributes["sensitive"]; a != nil {
				sensitive, _ = boolOf(a.Expr)
			}
		}
	}
	switch {
	case expr == nil:
		o.value = owedProp(text, "it reads the output "+name+" of "+address+", which its module "+
			unitPath(child.m.cfg.Dir)+" does not declare")
	default:
		p, _ := child.s.prop(expr)
		if cloudimport.PropSize(p) > cloudimport.MaxValueSize {
			b.warn(cloudimport.CodeValueNotCarried, blk.File, fmt.Sprintf("the output %s of the module %s, at %s, is %s",
				name, unitPath(child.m.cfg.Dir), writtenAt(blk), cloudimport.TooLarge()))
			p = owedProp(text, "it reads the output "+name+" of "+address+", which is "+cloudimport.TooLarge())
		}
		if ref, isRef := p.Value.(cloudimport.Ref); isRef && sensitive && !p.Encoded {
			p.Value = cloudimport.Credential{Node: ref.Node, What: strings.Join(ref.Attr, ".")}
		}
		o.value = p
	}
	o.state = settled
	return o.value
}

// valueSchema reads an output's value and whether its module marks it
// sensitive.
var valueSchema = &hcl.BodySchema{Attributes: []hcl.AttributeSchema{{Name: "value"}, {Name: "sensitive"}}}

// owedProp is text the draft does not write, owing why.
func owedProp(text, why string) cloudimport.Prop {
	return cloudimport.Prop{Value: cloudimport.Opaque{Text: text, Target: formatName, Owed: why}}
}

// read reads the nodes of inst's configuration, in the order written: each
// resource and data source, and each module call it does not flatten.
func (b *builder) read(inst *instance) {
	for _, blk := range inst.m.cfg.Blocks {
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
			n = b.moduleNode(inst, blk, source)
		default:
			continue
		}
		inst.own = append(inst.own, n)
		b.pending = append(b.pending, dependent{n: n, inst: inst, blk: blk})
	}
}

// resource returns the node of the resource or data source blk of inst's
// configuration, repeated as its count or for_each repeats it
// ([builder.repeated]): each instance's body lowered reading its key, and a
// resource's the settings of its provider configuration a Recipe takes
// ([builder.carry]). A resource's node names the provider it belongs to, as
// the provider argument it writes, <name> or <name>.<alias>, selects it
// ([providers.address]) by the sources the required_providers of its own
// module declare, at the version the root module's lock file records, which
// Terraform installs for every module. A resource deploying through an aliased
// provider configuration ([builder.configurationOf]) — one it selects, or one a
// module call's providers argument hands its module — is reported
// provider-configuration-not-carried, once, as [builder.aliasWarning] says.
func (b *builder) resource(inst *instance, blk block) *cloudimport.Node {
	typ, name := blk.Labels[0], blk.Labels[1]
	address := typ + "." + name
	base := cloudimport.Node{ID: inst.s.prefix + address, Type: typ, Form: cloudimport.FormRaw,
		Source: writtenAt(blk)}
	if blk.Kind == "data" {
		address = "data." + address
		base.ID, base.Existing = inst.s.prefix+address, true
	}
	ref := providerRef(blk)
	var c configuration
	if !base.Existing {
		provs := b.provs
		if inst.up != nil {
			provs.sources = inst.m.required.sources
		}
		provider := provs.address(typ, ref)
		base.Provider = &provider
		c = b.configurationOf(inst, typ, ref)
	}
	r := b.repeatOf(blk, inst.s)
	b.addresses[base.ID] = nodeAddress{at: inst.addr + address, by: r.by}
	covered := map[string]bool{}
	built := false
	n := b.repeated(blk, base, r, func(each *repeatKey) *cloudimport.Node {
		n := base
		body, diags := inst.s.with(each).body(blk.Body)
		b.report(diags...)
		n.Body = body
		if !n.Existing {
			for _, setting := range b.carry(&n, c) {
				covered[setting] = true
			}
		}
		built = true
		return &n
	})
	if built && !base.Existing && c.alias != "" {
		if d, warns := b.aliasWarning(blk, inst.addr+address, c, covered); warns {
			b.report(d)
		}
	}
	return n
}

// configurationOf returns the provider configuration a resource of the type
// typ of inst's configuration, selecting the configuration ref
// ([providerRef]), deploys through, as Terraform hands configurations down
// module calls: from inst's module up to the root module, a local module
// whose provider block configures the provider keeps the configuration, and
// a call whose providers argument names the configuration its module selects
// hands it on as the caller's configuration it names. A configuration the
// argument does not name is handed on under its own name, as a module
// inherits its caller's configurations.
func (b *builder) configurationOf(inst *instance, typ, ref string) configuration {
	var c configuration
	c.local, c.alias = selected(typ, ref)
	for at := inst; at.up != nil; at = at.up {
		if at.m.configures[c.local] {
			return c
		}
		module := c.name()
		for _, h := range handings(at.at) {
			if h.module != module {
				continue
			}
			c.local, c.alias, _ = strings.Cut(h.caller, ".")
			if c.via == "" {
				c.via = strings.TrimSuffix(at.addr, ".")
			}
			break
		}
	}
	c.root = true
	return c
}

// aliasWarning returns the provider-configuration-not-carried warning on the
// resource blk, of the Terraform address id, deploying through the aliased
// provider configuration c ([builder.configurationOf]), covered holding the
// settings of the root module's provider blocks carried into its instances
// or that it writes itself ([builder.carry]): false where c is a root module
// configuration whose provider block writes settings and every one of them
// is covered, as the resource then deploys as that configuration has it;
// else the warning names the settings covered and those that are not.
func (b *builder) aliasWarning(blk block, id string, c configuration, covered map[string]bool) (aggrega.Diagnostic,
	bool) {
	i := -1
	if c.root {
		i = b.provs.configIndex(c.local, c.alias)
	}
	if i < 0 {
		return aliasNotCarried(blk, id, c, nil, nil), true
	}
	var carried, others []string
	for _, m := range b.provs.configs[i].settings {
		if covered[settingKey(i, m.Name)] {
			carried = append(carried, m.Name)
		} else {
			others = append(others, m.Name)
		}
	}
	if len(carried) > 0 && len(others) == 0 {
		return aggrega.Diagnostic{}, false
	}
	return aliasNotCarried(blk, id, c, carried, others), true
}

// moduleNode returns the node of the module call blk of inst's
// configuration, whose module is no local one, of the source given, repeated
// as its count or for_each repeats it ([builder.repeated]). The call of an
// Azure Verified Module ([verifiedModule]) setting enable_telemetry is
// reported value-not-carried, once, and its body leaves the input out: a
// Recipe realizing the module keeps its telemetry off. A call whose providers
// argument hands its module a configuration other than a default one of the
// root module ([builder.configurationOf]), or hands one as an aliased
// configuration of the module's, is reported provider-configuration-not-carried,
// once, naming the argument's entries ([builder.handingsNotCarried]): a Recipe
// sourcing the module deploys it through the provider's default configuration.
func (b *builder) moduleNode(inst *instance, blk block, source string) *cloudimport.Node {
	ref := cloudimport.ModuleRef{Path: source, Version: b.version(inst, blk, source)}
	addr := tfaddr.Parse(source)
	base := cloudimport.Node{ID: inst.s.prefix + "module." + blk.Labels[0], Type: addr.Key(),
		Form: cloudimport.FormModule, Module: &ref, Source: writtenAt(blk)}
	b.handingsNotCarried(inst, blk)
	leave := moduleCallArguments
	if verifiedModule(addr) {
		leave = append(slices.Clone(moduleCallArguments), telemetryInput)
		if content, _, _ := blk.Body.PartialContent(telemetrySchema); content != nil &&
			content.Attributes[telemetryInput] != nil {
			b.warn(cloudimport.CodeValueNotCarried, blk.File, fmt.Sprintf("the module call %s at %s sets %s, the "+
				"telemetry input of the Azure Verified Module %s, which is not carried: a Recipe realizing the "+
				"module keeps its telemetry off", inst.addr+"module."+blk.Labels[0], writtenAt(blk), telemetryInput,
				addr.Key()))
		}
	}
	r := b.repeatOf(blk, inst.s)
	b.addresses[base.ID] = nodeAddress{at: inst.addr + "module." + blk.Labels[0], by: r.by}
	return b.repeated(blk, base, r, func(each *repeatKey) *cloudimport.Node {
		n := base
		own := ref
		body, diags := inst.s.with(each).bodyLeaving(blk.Body, leave)
		b.report(diags...)
		n.Module, n.Body = &own, body
		return &n
	})
}

// handingsNotCarried reports provider-configuration-not-carried of the
// providers argument of the module call blk of inst's configuration, whose
// module is no local one, where an entry hands the module a configuration
// that, followed to the module configuring it ([builder.configurationOf]), is
// aliased or configured by a local module, or hands it as an aliased
// configuration the module selects, which a Recipe sourcing the module hands
// it none of; every entry is named as written.
func (b *builder) handingsNotCarried(inst *instance, blk block) {
	hs := handings(blk)
	entries := make([]string, 0, len(hs))
	aside := false
	for _, h := range hs {
		entries = append(entries, h.module+" = "+h.caller)
		if _, alias := selected("", h.module); alias != "" {
			aside = true
		}
		if c := b.configurationOf(inst, "", h.caller); c.alias != "" || !c.root {
			aside = true
		}
	}
	if !aside {
		return
	}
	b.warn(cloudimport.CodeProviderConfigurationNotCarried, blk.File, fmt.Sprintf("the module call %s at %s hands "+
		"its module the provider configurations %s through its providers argument, which the draft does not carry, "+
		"so the Recipe sourcing the module deploys it through the provider's default configuration: a provider's "+
		"configurations belong where Terraform runs, so configure them in the environment the built configuration "+
		"is applied from", inst.addr+"module."+blk.Labels[0], writtenAt(blk), andList(entries)))
}

// telemetrySchema reads the telemetry input of an Azure Verified Module's
// call.
var telemetrySchema = &hcl.BodySchema{Attributes: []hcl.AttributeSchema{{Name: telemetryInput}}}

// carry writes into the body of n, a resource deploying through the
// provider configuration c ([builder.configurationOf]), each setting of that
// configuration's root module provider block a Recipe takes as an
// infra.overrides key ([providerConfig.carried]): at the path the row mapping
// n places that key from ([builder.rowsOf]), where n writes no value there of
// its own, as each resource of the provider deploys by its configuration's
// setting where it writes none. n's AsWritten keeps the body as the source
// writes it, which a node no row maps is drafted from. A resource deploying
// through a configuration a local module's provider block writes takes none,
// that block reported as not carried. It returns the settings it covers
// ([settingKey]): each it writes, and each whose path n writes a value at of
// its own.
func (b *builder) carry(n *cloudimport.Node, c configuration) []string {
	i := -1
	if c.root {
		i = b.provs.configIndex(c.local, c.alias)
	}
	if i < 0 || len(b.provs.configs[i].carried) == 0 {
		return nil
	}
	overrides := b.provs.configs[i].carried
	written, placed := n.Body, false
	var covered []string
	rows := b.rowsOf(n)
	for _, o := range overrides {
		for _, r := range rows {
			for _, p := range r.Overrides {
				if p.Key != o.Key || len(p.From) == 0 {
					continue
				}
				covered = append(covered, o.setting)
				if writesAt(n.Body, p.From) {
					continue
				}
				n.Body, placed = placeAt(n.Body, p.From, o.Value), true
				b.carried[o.setting] = true
			}
		}
	}
	if placed {
		n.AsWritten = written
		if n.AsWritten == nil {
			n.AsWritten = []cloudimport.Prop{}
		}
	}
	return covered
}

// rowsOf returns the row of the table mapping n, read off n's body as the
// source writes it and the root module's parameters; where no row holds and
// rows reading what is not known yet may, those rows.
func (b *builder) rowsOf(n *cloudimport.Node) []cloudimport.Row {
	row, could, ok := b.table.Resolve(n, &cloudimport.Graph{Params: b.params})
	if ok {
		return []cloudimport.Row{row}
	}
	return could
}

// writesAt reports whether body writes a value at path, or a value at a
// prefix of it no object member of which the path names: one that is no
// object, which a value at path cannot be placed in.
func writesAt(body []cloudimport.Prop, path []string) bool {
	for _, m := range body {
		if m.Name != path[0] {
			continue
		}
		if len(path) == 1 || m.Value != nil || len(m.Items) > 0 || m.Encoded {
			return true
		}
		return writesAt(m.Props, path[1:])
	}
	return false
}

// placeAt returns body with value written at path, which [writesAt] says
// body writes nothing at: the members it opens written as objects. body is
// left as it is.
func placeAt(body []cloudimport.Prop, path []string, value cloudimport.Prop) []cloudimport.Prop {
	out := slices.Clone(body)
	for i, m := range out {
		if m.Name == path[0] {
			out[i].Props = placeAt(m.Props, path[1:], value)
			return out
		}
	}
	if len(path) == 1 {
		value.Name = path[0]
		return append(out, value)
	}
	return append(out, cloudimport.Prop{Name: path[0], Props: placeAt(nil, path[1:], value)})
}

// settingsNotCarried reports provider-configuration-not-carried of each
// setting of the root module's provider blocks no resource takes
// ([builder.carry]), and of each setting of the provider blocks of the local
// modules read, which no resource takes, each in the order written.
func (b *builder) settingsNotCarried() {
	for i, c := range b.provs.configs {
		for _, m := range c.settings {
			if !b.carried[settingKey(i, m.Name)] {
				b.report(settingNotCarried(c.blk, c.alias, m.Name))
			}
		}
	}
	read := map[string]bool{b.instances[0].m.cfg.Dir: true}
	for _, inst := range b.instances[1:] {
		cfg := inst.m.cfg
		if read[cfg.Dir] {
			continue
		}
		read[cfg.Dir] = true
		for _, blk := range cfg.Blocks {
			if blk.Kind != "provider" || len(blk.Labels) != 1 {
				continue
			}
			alias, settings := settingsOf(blk)
			for _, m := range settings {
				b.report(settingNotCarried(blk, alias, m.Name))
			}
		}
	}
}

// versionSchema reads a module call's version.
var versionSchema = &hcl.BodySchema{Attributes: []hcl.AttributeSchema{{Name: "version"}}}

// version returns the version of the module the call blk of inst's
// configuration, of the source given, calls: the exact version its version
// argument states ([exactVersion]); else the version the record of the
// installed modules gives the call's key, where that record installed it
// from the source the call names; else empty. A record and a call are
// compared only where both are registry addresses, public or private, as
// [tfaddr.Address.Key] reads them — the record writes a registry address
// qualified by its host, which the call need not —; the record writes a
// source of no registry in a form of its own, such as a git shorthand
// expanded, and gives it no version. A record of the call's key installed
// from another registry address, or from a source of no registry where the
// call names a registry address or the reverse, is not used, and a note
// names it.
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
		call, recorded := tfaddr.Parse(source), tfaddr.Parse(rec.Source)
		if registryAddress(call) != registryAddress(recorded) ||
			registryAddress(call) && call.Key() != recorded.Key() {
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

// registryAddress reports whether a is an address in a module registry,
// public or private.
func registryAddress(a tfaddr.Address) bool {
	return a.Kind == tfaddr.Registry || a.Kind == tfaddr.Private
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
// contributes, of every instance of an expanded call, or of the one an index
// after it names. A call not read names none.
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
			children := c.instances()
			if c.keyed != nil && len(rest) > 0 {
				if idx, isIndex := rest[0].(hcl.TraverseIndex); isIndex {
					key, _ := keyText(idx.Key)
					children = nil
					if i := slices.Index(c.keys, key); i >= 0 {
						children = c.keyed[i : i+1]
					}
				}
			}
			var out []string
			for _, child := range children {
				out = append(out, child.contribution()...)
			}
			return out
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
	for _, blk := range top.m.cfg.Blocks {
		if blk.Kind != "output" || len(blk.Labels) != 1 {
			continue
		}
		content, _, _ := blk.Body.PartialContent(valueSchema)
		if content == nil || content.Attributes["value"] == nil {
			continue
		}
		v, diags := top.s.lower(content.Attributes["value"].Expr)
		b.report(diags...)
		g.Outputs = append(g.Outputs, cloudimport.Output{Name: blk.Labels[0], Value: v})
	}
	read := map[string]bool{}
	var blocks []string
	for _, inst := range b.instances {
		cfg := inst.m.cfg
		if read[cfg.Dir] {
			continue
		}
		read[cfg.Dir] = true
		g.Read = append(g.Read, slices.Sorted(maps.Keys(cfg.Src))...)
		g.NotRead = append(g.NotRead, cfg.Skipped...)
		for _, entry := range cfg.NotRead {
			blocks = append(blocks, "The block "+draftyaml.Comment(entry)+" is not read: the draft carries nothing "+
				"it declares.")
		}
	}
	for _, dir := range slices.Sorted(maps.Keys(b.dirs)) {
		if !read[dir] {
			g.NotRead = append(g.NotRead, unitPath(dir))
		}
	}
	g.Read = append(g.Read, vars.Read...)
	if b.installed.File != "" {
		g.Read = append(g.Read, b.installed.File)
	}
	if b.provs.lock != "" {
		g.Read = append(g.Read, b.provs.lock)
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
