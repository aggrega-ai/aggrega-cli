// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package workspaceconfig

import (
	"fmt"

	"github.com/aggrega-ai/aggrega-cli/pkg/ociref"
)

// importerNamed returns the importer a plugins.importer entry's uri names, and
// whether it names one: the uri with any ":<version>" split off, so
// "importer/agent-flows:1.0.0" and "importer/agent-flows:2.0.0" name one importer.
//
// A uri that is a filesystem path names no importer: such a uri is anchored to
// its file's directory at load and is never an importer's identity, and splitting
// a "version" off one would read a drive letter's colon as a version separator.
// Which uris are paths is the loader's own reading, LooksLikeOCIURI.
//
// It is the one reading of which importer an entry names, shared by the load-time
// refusal of two entries naming one importer and by the writer that moves an
// importer's one entry to a new version, so the entry the writer updates is
// exactly the entry the refusal would have compared it with.
func importerNamed(uri string) (string, bool) {
	if !LooksLikeOCIURI(uri) {
		return "", false
	}
	return ociref.VersionlessBase(uri), true
}

// checkUniqueImporterAttachments returns a wrapped ErrDuplicateImporterAttachment
// when two entries of the composed importer list name one importer, as
// importerNamed reads the importer each entry's uri names. An entry whose uri is
// a filesystem path names no importer and is not compared.
//
// The list is walked in order and the first entry naming an importer an earlier
// entry named is the one reported, beside that earlier entry, so the refusal is
// the same on every run. written is where each entry was written, entry for
// entry; were it ever not to line up with refs, the refusal names the entries by
// their place in the composed list rather than naming a file it cannot vouch for.
// The check keys only on the uri's text — it never resolves, loads, or describes
// the importer named.
func checkUniqueImporterAttachments(refs []PluginRef, written []attachmentEntry) error {
	if len(written) != len(refs) {
		written = nil
	}
	describe := func(i int) string {
		if written == nil {
			return fmt.Sprintf("entry %d of the composed plugins.importer list (uri %q)", i, refs[i].URI)
		}
		return written[i].String()
	}
	first := make(map[string]int, len(refs))
	for i, ref := range refs {
		importer, names := importerNamed(ref.URI)
		if !names {
			continue
		}
		earlier, named := first[importer]
		if !named {
			first[importer] = i
			continue
		}
		return fmt.Errorf("importer %q is attached by %s and again by %s; keep exactly one plugins.importer entry per importer, its uri naming the version you want: %w",
			importer, describe(earlier), describe(i), ErrDuplicateImporterAttachment())
	}
	return nil
}
