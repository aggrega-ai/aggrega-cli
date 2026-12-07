// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package workspaceconfig

import (
	"fmt"
	"slices"

	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// attachmentEntry is where one entry of a composed plugin-attachment list was
// written: the configuration file, the key the file lists it under — for
// example plugins.importer or plugins.importer_append — its position under that
// key, and its uri as the file wrote it, before a relative path in it is
// anchored to the file's directory.
type attachmentEntry struct {
	file  string
	key   string
	index int
	uri   string
}

// String names the entry the way a reader finds it: the key and position a
// schema refusal would name, the file, and the uri as written there.
func (e attachmentEntry) String() string {
	return fmt.Sprintf("%s[%d] in %s (uri %q)", e.key, e.index, e.file, e.uri)
}

// attachmentEntries records, as the cascade composes one plugin-attachment list,
// where each entry of the composed list was written, so a refusal naming an
// entry can name the file to edit. The composed list itself carries no such
// record — an entry is a PluginRef whichever layer wrote it — and resolution is
// the one moment the entry and the file it came from are both in hand.
//
// It follows the composition rather than performing it, which stays with the
// overlay and applyAppends: a file writing the list replaces the base list in
// force, a file not writing it leaves the base to the file that did, and every
// appended entry joins after the final base, layer by layer in the order the
// cascade reads them. Each method is called where resolve hands the same layer to
// the composition, which is what keeps the record and the list entry for entry.
type attachmentEntries struct {
	// name is the list's key under plugins: importer, providers, governance or
	// linter. Its `_append` companion is name + "_append".
	name     string
	base     []attachmentEntry
	appended []attachmentEntry
}

// lists returns the layer's base list for the attachment list and its `_append`
// companion.
func (r *attachmentEntries) lists(layer Config) (base, appended []PluginRef) {
	p := layer.Plugins
	switch r.name {
	case "importer":
		return p.Importer, p.ImporterAppend
	case "providers":
		return p.Providers, p.ProvidersAppend
	case "governance":
		return p.Governance, p.GovernanceAppend
	default:
		return p.Linter, p.LinterAppend
	}
}

// fromConfigFile records the contribution of a configuration file read as a
// layer of its own — the global file, or a directory's base file — as resolve
// loads it, before any relative path in it is anchored.
//
// A file decodes onto the documented defaults, which carry no attachment list, so
// a non-nil base list is one the file writes. The schema admits only a list
// there, so a file writing the key is a file whose overlay replaced the base.
func (r *attachmentEntries) fromConfigFile(path string, layer Config) {
	base, appended := r.lists(layer)
	if base != nil {
		r.base = entriesWritten(path, "plugins."+r.name, base)
	}
	r.appended = append(r.appended, entriesWritten(path, "plugins."+r.name+"_append", appended)...)
}

// fromCIOverlay records the contribution of a CI-owned overlay. It replaces
// nothing: both of its lists are appended, its base-list entries ahead of its
// `_append` ones, as foldCIAdditive folds them.
func (r *attachmentEntries) fromCIOverlay(path string, layer Config) {
	base, appended := r.lists(layer)
	r.appended = append(r.appended, entriesWritten(path, "plugins."+r.name, base)...)
	r.appended = append(r.appended, entriesWritten(path, "plugins."+r.name+"_append", appended)...)
}

// keepAt narrows the record to the entries at the given ascending positions of
// the composed list, as composeRepeats narrows the list itself.
func (r *attachmentEntries) keepAt(positions []int) {
	r.base, r.appended = selectAt(r.composed(), positions), nil
}

// composed returns where each entry of the composed list was written, in list
// order: the base list in force, then every appended entry.
func (r *attachmentEntries) composed() []attachmentEntry {
	return append(slices.Clip(r.base), r.appended...)
}

// attachmentOrigins holds the record of each of the four plugin-attachment
// lists a configuration composes.
type attachmentOrigins struct {
	importer, providers, governance, linter attachmentEntries
}

// newAttachmentOrigins returns the record, each list named.
func newAttachmentOrigins() attachmentOrigins {
	return attachmentOrigins{
		importer:   attachmentEntries{name: "importer"},
		providers:  attachmentEntries{name: "providers"},
		governance: attachmentEntries{name: "governance"},
		linter:     attachmentEntries{name: "linter"},
	}
}

// fromConfigFile records a configuration file's contribution to every list.
func (o *attachmentOrigins) fromConfigFile(path string, layer Config) {
	o.importer.fromConfigFile(path, layer)
	o.providers.fromConfigFile(path, layer)
	o.governance.fromConfigFile(path, layer)
	o.linter.fromConfigFile(path, layer)
}

// fromCIOverlay records a CI-owned overlay's contribution to every list.
func (o *attachmentOrigins) fromCIOverlay(path string, layer Config) {
	o.importer.fromCIOverlay(path, layer)
	o.providers.fromCIOverlay(path, layer)
	o.governance.fromCIOverlay(path, layer)
	o.linter.fromCIOverlay(path, layer)
}

// entriesWritten records each of refs as written under key in the file at path.
func entriesWritten(path, key string, refs []PluginRef) []attachmentEntry {
	out := make([]attachmentEntry, len(refs))
	for i, ref := range refs {
		out[i] = attachmentEntry{file: path, key: key, index: i, uri: ref.URI}
	}
	return out
}

// locateEntry annotates err with the configuration file that wrote entry i of a
// composed list of n entries, so a surface that positions a refusal can point at
// the file to edit; the text of err is unchanged. The file is the one the record
// holds for that very entry, never a guess. Were the record not to line up with
// the list, entry for entry, the refusal names no file rather than one it cannot
// vouch for.
func locateEntry(err error, written []attachmentEntry, n, i int) error {
	if len(written) != n || i < 0 || i >= n {
		return err
	}
	return cerrors.Locate(err, cerrors.SourceLocation{File: written[i].file})
}
