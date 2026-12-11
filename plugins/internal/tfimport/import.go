// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package tfimport

import (
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/aggrega-ai/aggrega-cli/plugins/internal/cloudimport"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/draftyaml"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/schemadraft"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/schemadraft/terraform"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/tfimport/tfaddr"
	"github.com/aggrega-ai/aggrega-pdk/go/pkg/aggrega"
	"github.com/aggrega-ai/aggrega-pdk/go/pkg/importer"
)

// syntax is the syntactic format the terraform format names for its sources:
// the host's hcl parser reads a variable file and the dependency lock file,
// and the reader parses each configuration file itself.
const syntax = "hcl"

// target is the target the terraform format's Recipes deploy on.
const target = "terraform"

// gitRepository is the source kind of a Recipe sourcing a published module
// whole from a git repository; [terraform.OCIKind] is the one of a module in
// an OCI registry. The compiler's sourcekind package names it; it is written
// here as well, since the importer, running as a Wasm guest, links no
// compiler package.
const gitRepository = "git-repository"

// telemetryInput is the input by which an Azure Verified Module turns on its
// telemetry, which a Recipe sourcing one binds false.
const telemetryInput = "enable_telemetry"

// verifiedModule reports whether a is the address of an Azure Verified Module
// for Terraform: a public registry module of the namespace Azure whose name
// opens avm-. Its telemetry is never carried: a call's enable_telemetry is
// read nowhere ([builder.moduleNode]), and a Recipe drafted to source one
// binds it false ([module]).
func verifiedModule(a tfaddr.Address) bool {
	return a.Kind == tfaddr.Registry && strings.EqualFold(a.Namespace, "Azure") && strings.HasPrefix(a.Name, "avm-")
}

// Format is the terraform import format: a Terraform or OpenTofu
// configuration's root module, the local modules it calls flattened into it,
// read with the variable files Terraform reads beside it, the record of the
// modules terraform init installed and the dependency lock file, and drafted
// for the terraform target. It reads a request's files with [Read], maps
// their resources and module calls through [Table], leaves the substrate and
// the types no Recipe carries to its type rules, and attaches a random secret
// or a secret store's secret a mapped instance reads at a credential slot as
// the Feature its attach rules name. A secret a mapped instance takes at a
// credential slot whose Recipe admits only another feature type there
// ([AdmittedFeature]) is replaced by an attachment of that type. It keys an
// instance by its node's ID; [Import] keys it by the label its name gives it.
//
// It writes no pointer: a reference to a resource the draft leaves to the
// operator names a resource the root module the build writes does not
// declare, so it would not resolve there, and the key reading it is left for
// the Release's answers file, the comment above it naming the resource's
// address and, for a data source, the arguments it looks the resource up by
// ([pointerNote]). A literal string is written as its text, the Recipe
// receiving it escaping its ${ and the provider its %{, and text Terraform
// evaluates when it applies the configuration is never written, so no
// resource is declared for deploy-time text to read.
//
// A resource no row maps is drafted from the source as the terraform-schema
// format drafts one, requiring the provider it belongs to at the version the
// lock file records, and publishing its identifier alone, under id, which
// every resource exports; a published module no row maps is drafted as a
// Recipe sourcing it whole ([terraform.WriteWrapped]), from where [module]
// locates it.
var Format = cloudimport.Format{
	Name:          formatName,
	Target:        target,
	Syntax:        syntax,
	Read:          Read,
	Table:         Table(),
	Types:         typeRules,
	Admitted:      AdmittedFeature,
	Generated:     GeneratedSlots,
	Attach:        attachRules,
	PointerNote:   func(n *cloudimport.Node) string { return pointerNote(nil, n) },
	Draft:         terraform.Format,
	DraftProvides: []schemadraft.Provide{{Key: "id", Attribute: []string{"id"}, Identifier: true}},
	Wrap:          terraform.WriteWrapped,
	Module:        module,
}

// Import turns one import request into the Aggregate, the Release and the
// catalog entities its Terraform configuration drafts, as
// [cloudimport.Import] does for any format, through a copy of [Format] that
// keeps what its reader reads of the graph: each instance is keyed by the
// label its name gives it ([keyLabels]), or by its ID where an instance a
// repetition deploys is numbered past its key, and the comment above an
// instance whose ID is not its Terraform address names that address.
func Import(in aggrega.ImportInput, parse cloudimport.ParseFunc) aggrega.ImportOutput {
	return cloudimport.Import(in, requestFormat(), parse)
}

// requestFormat returns a copy of [Format] for one request, whose Key and
// InstanceComment read what its Read keeps of the graph it reads.
func requestFormat() cloudimport.Format {
	f := Format
	var kept graphRead
	f.Read = func(in aggrega.ImportInput, s cloudimport.Settings, parse cloudimport.ParseFunc) (*cloudimport.Graph,
		[]aggrega.Diagnostic) {
		r, diags := read(in, s, parse)
		kept = r
		return r.graph, diags
	}
	f.Key = func(id string) string {
		if label, ok := kept.labels[id]; ok {
			return label
		}
		return id
	}
	f.InstanceComment = func(cl cloudimport.Classified) string {
		return instanceComment(kept.addresses, cl)
	}
	f.PointerNote = func(n *cloudimport.Node) string {
		return pointerNote(kept.addresses, n)
	}
	return f
}

// graphRead is what [read] reads of a request: the graph, the label each
// node and each instance a repetition of one deploys is keyed by, by ID, and
// the Terraform address of each node once its repetitions are expanded, by
// ID.
type graphRead struct {
	graph     *cloudimport.Graph
	labels    map[string]string
	addresses map[string]string
}

// Read reads the request's files into the core's graph, as [read] does, with
// what it reports of them.
func Read(in aggrega.ImportInput, s cloudimport.Settings, parse cloudimport.ParseFunc) (*cloudimport.Graph,
	[]aggrega.Diagnostic) {
	r, diags := read(in, s, parse)
	return r.graph, diags
}

// read reads the files the request hands — a directory's, each named by its
// slash-separated path inside it, or one file imported on its own — into the
// core's graph:
//
//   - the root module is the directory the core's rule selects among those
//     holding configuration, through the root setting where several are
//     candidates ([selectRoot]);
//   - the configuration of the root module's directory and of each directory
//     its literal local module sources reach, directly or through one
//     another, is read ([readDir]); a directory none reaches is not read, and
//     the graph names it so;
//   - the root module's variables are its parameters, supplied by the
//     variable files Terraform reads beside it ([readParams]); the record of
//     the modules terraform init installed beside it ([readInstalled]) gives
//     the version of a module call stating none exactly; and its provider
//     blocks and dependency lock file ([readProviders]) give each resource's
//     provider and the settings a Recipe takes;
//   - the graph is built from these ([buildGraph]), each node and each
//     instance a repetition of one deploys keyed by the label its name gives
//     it ([keyLabels]);
//   - each repetition is expanded into the instances it deploys
//     ([cloudimport.Expand]), so that every instance relates as a resource of
//     its own: a child is read as part of its parent and a resource in place
//     of a reference to it as the package's rules say ([relate]), and a
//     random secret read only at master passwords the service generates is
//     left out ([generatedPasswords]).
//
// A halt anywhere returns no graph, the diagnostics alone.
func read(in aggrega.ImportInput, s cloudimport.Settings, parse cloudimport.ParseFunc) (graphRead,
	[]aggrega.Diagnostic) {
	files := handedFiles(in)
	root, _, halts := selectRoot(files, s)
	if len(halts) > 0 {
		return graphRead{}, halts
	}
	rootDir := path.Clean(root.Path)
	dirs, diags := readDirs(files, rootDir)
	if halted(diags) {
		return graphRead{}, diags
	}
	top := dirs[rootDir]
	vars, more := readParams(top, files, parse)
	diags = append(diags, more...)
	installed, more := readInstalled(rootDir, files, parse)
	diags = append(diags, more...)
	provs, more := readProviders(top, lockOf(rootDir, files), parse)
	diags = append(diags, more...)
	if halted(diags) {
		return graphRead{}, diags
	}
	g, addresses, more := build(top, dirs, installed, vars, provs)
	diags = append(diags, more...)
	if g == nil || halted(diags) {
		return graphRead{}, diags
	}
	r := graphRead{graph: g, labels: keyLabels(g)}
	var ids []string
	keys := map[string][]string{}
	for _, n := range g.Nodes {
		if n == nil {
			continue
		}
		ids = append(ids, n.ID)
		if n.Repeat != nil {
			keys[n.ID] = n.Repeat.Keys
		}
	}
	diags = append(diags, cloudimport.Expand(g)...)
	r.addresses = instanceAddresses(g, ids, keys, addresses)
	relate(g)
	diags = append(diags, generatedPasswords(in, g, Table())...)
	return r, diags
}

// handedFiles returns the files the request in hands, each named as a
// diagnostic names it ([importer.Named]): a file imported on its own under
// the request's name.
func handedFiles(in aggrega.ImportInput) []file {
	sources := importer.Sources(in)
	out := make([]file, 0, len(sources))
	for _, src := range sources {
		out = append(out, file{Name: importer.Named(in, src).Name, Bytes: src.Bytes})
	}
	return out
}

// readDirs returns the configuration of each directory holding some among
// files, keyed by its path: the directory root, and each directory the
// literal local module sources of a directory read reach inside the import,
// read ([readDir]); every other directory holding configuration keyed to a
// configuration of nothing, which [buildGraph] names not read, its files
// never parsed. A directory read that does not parse halts with the importer
// kit's parse-failed.
func readDirs(files []file, root string) (map[string]*config, []aggrega.Diagnostic) {
	us := units(files)
	links := make(map[string][]string, len(us))
	var all []string
	for _, u := range us {
		dir := path.Clean(u.Path)
		all = append(all, dir)
		links[dir] = u.Links
	}
	reached := []string{root}
	for i := 0; i < len(reached); i++ {
		for _, l := range links[reached[i]] {
			if target := path.Join(reached[i], l); slices.Contains(all, target) && !slices.Contains(reached, target) {
				reached = append(reached, target)
			}
		}
	}
	dirs := make(map[string]*config, len(all))
	var diags []aggrega.Diagnostic
	for _, dir := range all {
		if !slices.Contains(reached, dir) {
			dirs[dir] = &config{Dir: dir}
			continue
		}
		cfg, more := readDir(dir, files)
		diags = append(diags, more...)
		dirs[dir] = cfg
	}
	return dirs, diags
}

// halted reports whether diags hold a halt.
func halted(diags []aggrega.Diagnostic) bool {
	return slices.ContainsFunc(diags, func(d aggrega.Diagnostic) bool { return d.Severity == aggrega.SeverityHalt })
}

// instanceAddresses returns the Terraform address of each node of g, its
// repetitions expanded, by ID: ids are the IDs of its nodes before they were,
// keys the keys of each repeated node among them, and addresses the address
// of each and the meta-argument it repeats by. An instance of a repeated node
// is addressed by that node's address and its key in brackets, a count's
// index as a number and a for_each's key as a quoted string, as
// [cloudimport.Expand] records it, aligned with the keys; a node that stays
// one is addressed by its own.
func instanceAddresses(g *cloudimport.Graph, ids []string, keys map[string][]string,
	addresses map[string]nodeAddress) map[string]string {
	out := map[string]string{}
	for _, id := range ids {
		a, known := addresses[id]
		if !known {
			continue
		}
		instances, expanded := g.Expanded[id]
		if !expanded {
			out[id] = a.at
			continue
		}
		for i, inst := range instances {
			if i < len(keys[id]) {
				out[inst] = a.at + "[" + keyWritten(a.by, keys[id][i]) + "]"
			}
		}
	}
	return out
}

// instanceComment is the line written in the comment above the instance of
// cl where its node's ID is not its Terraform address, addresses holding each
// node's by ID: an instance a repetition deploys, and every node a local
// module call's instance flattens, naming that address; none otherwise.
func instanceComment(addresses map[string]string, cl cloudimport.Classified) string {
	if cl.Node == nil {
		return ""
	}
	at := addresses[cl.Node.ID]
	if at == "" || at == cl.Node.ID {
		return ""
	}
	return "Terraform addresses it as " + draftyaml.Comment(at) + "."
}

// pointerNote says of the node n, a resource the Release points at, what
// Terraform addresses it as where that is not its ID, addresses holding each
// node's address by ID, and, for a data source, a resource the configuration
// reads and does not create, the arguments it is looked up by, each at its
// path ([arguments]), or that it writes none. It says nothing of any other
// node.
func pointerNote(addresses map[string]string, n *cloudimport.Node) string {
	if n == nil {
		return ""
	}
	var clauses []string
	if at := addresses[n.ID]; at != "" && at != n.ID {
		clauses = append(clauses, "which Terraform addresses as "+draftyaml.Comment(at))
	}
	if n.Existing && n.Type != "" {
		args := arguments(nil, n.Body)
		if len(args) == 0 {
			clauses = append(clauses, "which the configuration looks up as a data source of no argument")
		} else {
			clauses = append(clauses, "which the configuration looks up as a data source by "+andList(args))
		}
	}
	return strings.Join(clauses, ", ")
}

// arguments writes each argument body holds at its path below at, as
// path = value: a list every item of which is a literal written whole, and
// any other object or list member by member. An argument at a path naming a
// credential ([namesCredential]) is named with its value left out, whatever
// it holds.
func arguments(at []string, body []cloudimport.Prop) []string {
	var out []string
	for i, p := range body {
		name := p.Name
		if name == "" {
			name = strconv.Itoa(i)
		}
		here := append(slices.Clone(at), name)
		switch {
		case namesCredential(name):
			out = append(out, draftyaml.Comment(strings.Join(here, "."))+" (its value left out)")
		case p.Value != nil:
			out = append(out, draftyaml.Comment(strings.Join(here, "."))+" = "+argumentValue(p.Value))
		case len(p.Items) > 0 && literalItems(p.Items):
			parts := make([]string, len(p.Items))
			for j, item := range p.Items {
				parts[j] = argumentValue(item.Value)
			}
			out = append(out, draftyaml.Comment(strings.Join(here, "."))+" = ["+strings.Join(parts, ", ")+"]")
		case len(p.Items) > 0:
			out = append(out, arguments(here, p.Items)...)
		default:
			out = append(out, arguments(here, p.Props)...)
		}
	}
	return out
}

// credentialWords are the words a segment of an argument's path names a
// credential by, wherever it holds one, in any case.
var credentialWords = []string{"token", "password", "secret", "key", "authorization", "header"}

// namesCredential reports whether the path segment segment names a
// credential: it holds one of credentialWords, in any case.
func namesCredential(segment string) bool {
	lower := strings.ToLower(segment)
	return slices.ContainsFunc(credentialWords, func(w string) bool { return strings.Contains(lower, w) })
}

// literalItems reports whether every one of items is a literal leaf.
func literalItems(items []cloudimport.Prop) bool {
	return !slices.ContainsFunc(items, func(p cloudimport.Prop) bool {
		_, literal := p.Value.(cloudimport.Literal)
		return !literal
	})
}

// argumentValue writes the value of an argument in a comment: literal text
// as its text, any other literal as its JSON, a variable as var.<name>, a
// reference as the address and attribute it reads, and text Terraform
// evaluates when it applies the configuration as written.
func argumentValue(v cloudimport.Value) string {
	switch v := v.(type) {
	case cloudimport.Literal:
		if text, ok := schemadraft.JSONText(v.JSON); ok {
			return draftyaml.Comment(text)
		}
		return draftyaml.Comment(string(v.JSON))
	case cloudimport.Param:
		return "var." + v.Name
	case cloudimport.Ref:
		return draftyaml.Comment(strings.Join(append([]string{v.Node}, v.Attr...), "."))
	case cloudimport.Opaque:
		return draftyaml.Comment(v.Text)
	}
	return "a value the configuration composes"
}

// module locates a published module no row maps, from the address its call
// writes and the version it states, as the Recipe sourcing it whole takes it:
//
//   - a public registry address is sourced from the git repository the
//     registry publishes it from, https://github.com/<namespace>/terraform-
//     <provider>-<name>.git, the directory after // its subdirectory, its ref
//     left for the author, since the registry accepts a repository's tag with
//     or without the v and the tag a module carries cannot be read offline;
//     its Component is named after the module, and categorised
//     as a resource of the type <provider>_<name> would be;
//   - an Azure Verified Module (namespace Azure, a name opening avm-) has its
//     Recipe bind enable_telemetry false, the call's own value of it never
//     carried;
//   - a git address is sourced from its repository at the ref it names, its
//     Component named after the module where the repository is named as the
//     registry names one;
//   - an OCI address is sourced from its registry at the tag or digest it
//     names;
//   - a private registry's address, and any other — an archive, an
//     object-storage bucket, a Mercurial repository —, is sourced from a git
//     repository whose url is left for the author, the address named, a
//     private registry's module with its ref left for the author likewise.
//
// A module of no stated version is sourced at none, and one whose ref is left
// is sourced at none, naming the registry version; the draft leaves each ref
// for the author.
func module(ref cloudimport.ModuleRef) cloudimport.ModuleSource {
	a := tfaddr.Parse(ref.Path)
	switch a.Kind {
	case tfaddr.Registry:
		url, _ := tfaddr.GitURL(a)
		s := moduleNamed(cloudimport.ModuleSource{Kind: gitRepository, URL: url, Subdir: a.Subdir,
			RegistryVersion: ref.Version}, a)
		if verifiedModule(a) {
			s.Fixed = []importer.Entry{{Key: telemetryInput, Value: "false"}}
		}
		return s
	case tfaddr.Git:
		s := cloudimport.ModuleSource{Kind: gitRepository, URL: a.URL, Subdir: a.Subdir, Version: a.Ref}
		if key, ok := tfaddr.FromGitURL(a.URL, ""); ok {
			s = moduleNamed(s, tfaddr.Parse(key))
		}
		return s
	case tfaddr.OCI:
		return cloudimport.ModuleSource{Kind: terraform.OCIKind, URL: a.URL, Subdir: a.Subdir, Version: a.Ref}
	case tfaddr.Private:
		return moduleNamed(cloudimport.ModuleSource{Kind: gitRepository, AddressOnly: ref.Path, Subdir: a.Subdir,
			RegistryVersion: ref.Version}, a)
	}
	return cloudimport.ModuleSource{Kind: gitRepository, AddressOnly: ref.Path}
}

// moduleNamed returns s naming its Component after the module of the registry
// address a, and categorising it as a resource of the type
// <provider>_<name>, its hyphens written as underscores.
func moduleNamed(s cloudimport.ModuleSource, a tfaddr.Address) cloudimport.ModuleSource {
	if a.Name == "" || a.Provider == "" {
		return s
	}
	s.Name, s.TypeName = a.Name, a.Provider+"_"+strings.ReplaceAll(a.Name, "-", "_")
	return s
}
