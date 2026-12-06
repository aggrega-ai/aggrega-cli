// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package workspaceconfig

import "reflect"

// firstOccurrences returns the positions of list that stay once an entry written
// again with exactly the same content is counted once: the first occurrence of
// each distinct entry, in list order. Entries are compared structurally, so the
// same plugin listed with a different `with` or `role` is a different entry.
func firstOccurrences[T any](list []T) []int {
	keep := make([]int, 0, len(list))
	for i := range list {
		repeat := false
		for _, k := range keep {
			if reflect.DeepEqual(list[k], list[i]) {
				repeat = true
				break
			}
		}
		if !repeat {
			keep = append(keep, i)
		}
	}
	return keep
}

// selectAt returns the entries of list at the given ascending positions, as a
// fresh slice. A nil list stays nil, so a list nobody wrote is not read as one
// written empty.
func selectAt[T any](list []T, positions []int) []T {
	if list == nil {
		return nil
	}
	out := make([]T, len(positions))
	for i, p := range positions {
		out[i] = list[p]
	}
	return out
}

// composeRepeats counts each entry of the five composed lists — catalog
// directories, governance, linter, importer and provider attachments — once, at
// its first position, when the cascade wrote it again with exactly the same
// content: a file captured from the effective configuration beside the global
// file it was captured over, or two layers that each add the same attachment. Author
// order is otherwise unchanged. The provenance each importer and catalog
// directory entry carries follows the list, so a refusal still names the file an
// entry was written in. Entries naming the same plugin with different content
// are kept and are judged by the checks that run on the composed lists.
func composeRepeats(merged *Config, importers *importerEntries, catalogDirs *catalogDirEntries) {
	keep := firstOccurrences(merged.Workspace.CatalogDirs)
	merged.Workspace.CatalogDirs = selectAt(merged.Workspace.CatalogDirs, keep)
	catalogDirs.keepAt(keep)

	keep = firstOccurrences(merged.Plugins.Importer)
	merged.Plugins.Importer = selectAt(merged.Plugins.Importer, keep)
	importers.keepAt(keep)

	merged.Plugins.Governance = selectAt(merged.Plugins.Governance, firstOccurrences(merged.Plugins.Governance))
	merged.Plugins.Linter = selectAt(merged.Plugins.Linter, firstOccurrences(merged.Plugins.Linter))
	merged.Plugins.Providers = selectAt(merged.Plugins.Providers, firstOccurrences(merged.Plugins.Providers))
}
