// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package tfimport

import (
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/aggrega-ai/aggrega-cli/plugins/internal/cloudimport"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/schemadraft"
	"github.com/aggrega-ai/aggrega-cli/plugins/internal/schemadraft/terraform"
	"github.com/aggrega-ai/aggrega-pdk/go/pkg/aggrega"
	"github.com/aggrega-ai/aggrega-pdk/go/pkg/importer"
	"github.com/hashicorp/hcl/v2"
)

// takenSettings are the settings of a provider configuration a Recipe takes
// as an infra.overrides key, by the source of the provider whose
// configuration writes them: Google Cloud's project and region, which each
// resource of its providers deploys into where it writes none of its own.
var takenSettings = []struct{ source, setting, key string }{
	{"hashicorp/google", "project", "project_id"},
	{"hashicorp/google", "region", "region"},
	{"hashicorp/google-beta", "project", "project_id"},
	{"hashicorp/google-beta", "region", "region"},
}

// providers is what the reader reads of the root module's providers: the
// sources its required_providers declare, its provider blocks, and the
// versions its dependency lock file records.
type providers struct {
	// sources are the source each local name is required from, by local
	// name, each by its first declaration; empty where the declaration
	// writes none.
	sources map[string]string
	// configs are the root module's provider blocks, in the order written.
	configs []providerConfig
	// locked are the providers the lock file records, each with the version
	// it locks, in the order the host's parser gives them.
	locked []schemadraft.ProviderAddress
	// lock names the lock file read, empty where none is.
	lock string
}

// providerConfig is one provider block.
type providerConfig struct {
	// name is the provider's local name, and alias the configuration's alias,
	// empty for its default configuration.
	name, alias string
	blk         block
	// settings are the settings it writes, in the order written, its alias
	// left out: each argument and each nested block, such as features.
	settings []member
	// carried are the settings a Recipe takes ([takenSettings]), in that
	// list's order.
	carried []override
}

// override is a setting of a provider configuration a Recipe takes as an
// infra.overrides key.
type override struct {
	// Key is the infra.overrides key, and Value the setting's value, lowered
	// in the root module.
	Key   string
	Value cloudimport.Prop
	// setting names the configuration and the setting ([settingKey]).
	setting string
}

// settingKey names the setting name of the provider block written at the
// index i of the configurations read.
func settingKey(i int, name string) string {
	return fmt.Sprintf("%d\x00%s", i, name)
}

// lockOf returns the dependency lock file, .terraform.lock.hcl, directly in
// the directory dir among files; the zero file where there is none.
func lockOf(dir string, files []file) file {
	dir = path.Clean(dir)
	for _, f := range files {
		if classify(f.Name) == kindLock && path.Dir(f.Name) == dir {
			return f
		}
	}
	return file{}
}

// readProviders reads the providers of the root module read into root: the
// source each local name its terraform blocks' required_providers declare,
// its provider blocks, and the version the dependency lock file lock records
// for each provider, read through the host's hcl parser; the zero file reads
// none. A lock file that does not parse halts with the importer kit's
// parse-failed naming it, as Terraform refuses to initialise from it.
func readProviders(root *config, lock file, parse cloudimport.ParseFunc) (providers, []aggrega.Diagnostic) {
	p := providers{sources: map[string]string{}}
	for _, blk := range root.Blocks {
		switch {
		case blk.Kind == "terraform":
			p.readRequired(blk)
		case blk.Kind == "provider" && len(blk.Labels) == 1:
			alias, settings := settingsOf(blk)
			p.configs = append(p.configs, providerConfig{name: blk.Labels[0], alias: alias, blk: blk,
				settings: settings})
		}
	}
	s := rootScope(root)
	for i := range p.configs {
		c := &p.configs[i]
		source := terraform.ProviderSource(p.address("", c.name))
		for _, t := range takenSettings {
			if !strings.EqualFold(source, t.source) {
				continue
			}
			for _, m := range c.settings {
				if m.Name == t.setting && m.Shape == leafShape {
					v, _ := s.prop(m.Expr)
					c.carried = append(c.carried, override{Key: t.key, Value: v, setting: settingKey(i, m.Name)})
					break
				}
			}
		}
	}
	if lock.Name == "" {
		return p, nil
	}
	tree, err := parse("hcl", lock.Bytes)
	if err != nil {
		return providers{}, []aggrega.Diagnostic{importer.ParseFailed(aggrega.ImportSource{Name: lock.Name},
			formatName, err)}
	}
	for _, e := range importer.ObjectEntries(tree) {
		if e.Key != "provider" {
			continue
		}
		for _, entry := range importer.ObjectEntries(e.Value) {
			a := terraform.ParseAddress(entry.Key)
			a.Version = lockedVersion(entry.Value)
			p.locked = append(p.locked, a)
		}
	}
	p.lock = lock.Name
	return p, nil
}

// readRequired reads the source of each local name the required_providers
// of the terraform block blk declare, in either syntax, keeping a name's
// first declaration: one written as a version constraint alone writes no
// source.
func (p *providers) readRequired(blk block) {
	ms, _ := members(blk.Body)
	for _, m := range ms {
		if m.Name != "required_providers" {
			continue
		}
		for _, required := range objectsOf(m) {
			for _, entry := range required.Members {
				if _, seen := p.sources[entry.Name]; seen {
					continue
				}
				source := ""
				for _, field := range entry.Members {
					if field.Name == "source" && field.Shape == leafShape {
						source, _ = literalString(field.Expr)
					}
				}
				p.sources[entry.Name] = source
			}
		}
	}
}

// objectsOf returns the objects m holds: itself where it is one, each of its
// items that is one where it is a list.
func objectsOf(m member) []member {
	switch m.Shape {
	case objectShape:
		return []member{m}
	case listShape:
		var out []member
		for _, item := range m.Items {
			if item.Shape == objectShape {
				out = append(out, item)
			}
		}
		return out
	}
	return nil
}

// aliasSchema reads a provider block's alias.
var aliasSchema = &hcl.BodySchema{Attributes: []hcl.AttributeSchema{{Name: "alias"}}}

// settingsOf returns the alias the provider block blk writes, empty for none,
// and the settings it writes beside it, in the order written.
func settingsOf(blk block) (string, []member) {
	alias := ""
	if content, _, _ := blk.Body.PartialContent(aliasSchema); content != nil && content.Attributes["alias"] != nil {
		alias, _ = literalString(content.Attributes["alias"].Expr)
	}
	ms, _ := members(blk.Body)
	var settings []member
	for _, m := range ms {
		if m.Name != "alias" {
			settings = append(settings, m)
		}
	}
	return alias, settings
}

// lockPattern matches a version a lock file records, reading its major and
// minor version.
var lockPattern = regexp.MustCompile(`^v?([0-9]+)\.([0-9]+)(?:\.[0-9]+)?(?:[-+].*)?$`)

// lockedVersion returns the constraint of the version a lock file's entry
// raw records, ~> <major>.<minor>, which admits every version of that major
// version from that minor version on; empty where raw records none. The
// host's parser writes a block's body as the one item of a list, which raw
// may be.
func lockedVersion(raw json.RawMessage) string {
	entry := raw
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) == nil && len(items) > 0 {
		entry = items[0]
	}
	for _, e := range importer.ObjectEntries(entry) {
		if e.Key != "version" {
			continue
		}
		text, ok := schemadraft.JSONText(e.Value)
		if m := lockPattern.FindStringSubmatch(strings.TrimSpace(text)); ok && m != nil {
			return "~> " + m[1] + "." + m[2]
		}
	}
	return ""
}

// address returns the provider a resource of the type resourceType deploys
// through, selecting the provider configuration ref — its provider argument,
// <name> or <name>.<alias>, empty where it writes none —: the source the
// root module's required_providers declare for its local name, the name ref
// opens with, else the type's prefix ([terraform.TypePrefix]); for a local
// name declaring none, hashicorp/<name>, as Terraform reads it. Its Version
// is ~> <major>.<minor> of the version the lock file records for that
// provider, a source of the Terraform or of the OpenTofu registry matching
// an entry of either, as both name one provider by it
// ([terraform.ProviderSource]); empty where the lock file records none.
func (p providers) address(resourceType, ref string) schemadraft.ProviderAddress {
	local, _ := selected(resourceType, ref)
	source := p.sources[local]
	if source == "" {
		source = "hashicorp/" + local
	}
	a := terraform.ParseAddress(source)
	for _, l := range p.locked {
		if strings.EqualFold(terraform.ProviderSource(l), terraform.ProviderSource(a)) {
			a.Version = l.Version
			break
		}
	}
	return a
}

// overrides returns the settings a Recipe takes as infra.overrides keys of
// the provider configuration a resource of the type resourceType, selecting
// the configuration ref as [providers.address] reads it, deploys through:
// the provider block of its local name and alias; none where the root module
// writes no such block.
func (p providers) overrides(resourceType, ref string) []override {
	local, alias := selected(resourceType, ref)
	for _, c := range p.configs {
		if c.name == local && c.alias == alias {
			return c.carried
		}
	}
	return nil
}

// selected returns the local name and the alias of the provider
// configuration a resource of the type resourceType deploys through, ref
// being its provider argument as [providers.address] reads it.
func selected(resourceType, ref string) (local, alias string) {
	if ref == "" {
		return terraform.TypePrefix(resourceType), ""
	}
	local, alias, _ = strings.Cut(ref, ".")
	return local, alias
}

// providerSchema reads the provider argument of a resource.
var providerSchema = &hcl.BodySchema{Attributes: []hcl.AttributeSchema{{Name: "provider"}}}

// providerRef returns the provider configuration the block blk selects by its
// provider argument, <name> or <name>.<alias>, read as a reference in either
// syntax; empty where it writes none, or none Terraform reads.
func providerRef(blk block) string {
	content, _, _ := blk.Body.PartialContent(providerSchema)
	if content == nil || content.Attributes["provider"] == nil {
		return ""
	}
	tr, diags := hcl.AbsTraversalForExpr(content.Attributes["provider"].Expr)
	if diags.HasErrors() || len(tr) > 2 {
		return ""
	}
	if len(tr) == 1 {
		return tr.RootName()
	}
	alias, ok := attrName(tr[1])
	if !ok {
		return ""
	}
	return tr.RootName() + "." + alias
}

// configName names a provider block blk as Terraform addresses its
// configuration: its name, then a dot and its alias where it writes one.
func configName(blk block, alias string) string {
	if alias == "" {
		return blk.Labels[0]
	}
	return blk.Labels[0] + "." + alias
}

// settingNotCarried warns provider-configuration-not-carried of the setting
// name of the provider block blk, of the alias given.
func settingNotCarried(blk block, alias, name string) aggrega.Diagnostic {
	d := cloudimport.Report(cloudimport.CodeProviderConfigurationNotCarried, fmt.Sprintf("the provider block %s at %s "+
		"sets %s, which the draft does not carry: a provider's settings belong where Terraform runs, so set %s in "+
		"the environment the built configuration is applied from", configName(blk, alias), writtenAt(blk), name, name))
	d.SourceRef = blk.File
	return d
}

// aliasNotCarried warns provider-configuration-not-carried of the resource
// blk, of the address id, selecting the aliased provider configuration ref:
// of the settings it writes, the resource's draft carries carried as
// Terraform applies them to the resource, and not others; with none carried,
// the warning names no setting.
func aliasNotCarried(blk block, id, ref string, carried, others []string) aggrega.Diagnostic {
	message := fmt.Sprintf("the resource %s at %s selects the provider configuration %s, an alias the draft does not "+
		"carry, so it is drafted to deploy through the provider's default configuration: a provider's "+
		"configurations belong where Terraform runs, so configure what %s sets in the environment the built "+
		"configuration is applied from", id, writtenAt(blk), ref, ref)
	if len(carried) > 0 {
		message = fmt.Sprintf("the resource %s at %s selects the provider configuration %s, an alias the draft does "+
			"not carry: of what %s sets, the resource's draft carries %s as Terraform applies it to the "+
			"resource, and it is drafted to deploy through the provider's default configuration for %s; a "+
			"provider's configurations belong where Terraform runs, so configure %s in the environment the built "+
			"configuration is applied from", id, writtenAt(blk), ref, ref, andList(carried), andList(others),
			andList(others))
	}
	d := cloudimport.Report(cloudimport.CodeProviderConfigurationNotCarried, message)
	d.SourceRef = blk.File
	return d
}
