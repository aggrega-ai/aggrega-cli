// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package workspaceconfig

import (
	"fmt"

	"go.yaml.in/yaml/v3"
)

// repeatKey returns the encoding two entries are compared by. A plugin
// attachment is encoded the way a configuration capture writes it, after the
// differences that encoding erases are removed: a `with` that carries no sources
// and no settings is the same as no `with`, and an empty list or map is the same
// as an absent one. The YAML encoder also writes a whole-number float as the
// integer, so `1.0` and `1` encode alike, and map keys are written in sorted
// order. Content a reader takes as the same therefore compares equal, whether it
// was authored or read back from a captured file. A catalog directory is
// compared by its string.
func repeatKey(v any) string {
	if ref, ok := v.(PluginRef); ok {
		if ref.With != nil && len(ref.With.Sources) == 0 && len(ref.With.Settings) == 0 {
			ref.With = nil
		} else if ref.With != nil {
			with := *ref.With
			with.PinnedSources = nil
			ref.With = &with
		}
		v = ref
	}
	out, err := yaml.Marshal(v)
	if err != nil {
		// Not reachable for the entry types composed here; fall back to a
		// rendering that still separates different values.
		return fmt.Sprintf("%#v", v)
	}
	return string(out)
}

// firstOccurrences returns the positions of list that stay once an entry written
// again with the same content is counted once: the first occurrence of each
// distinct entry, in list order. Entries are compared by repeatKey, so the same
// plugin listed with a different `with` or `role` is a different entry.
func firstOccurrences[T any](list []T) []int {
	keep := make([]int, 0, len(list))
	seen := make(map[string]struct{}, len(list))
	for i := range list {
		key := repeatKey(list[i])
		if _, repeat := seen[key]; repeat {
			continue
		}
		seen[key] = struct{}{}
		keep = append(keep, i)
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
// its first position, when the cascade wrote it again with the same content, as
// repeatKey compares it: a file captured from the effective configuration beside
// the global file it was captured over, or two layers that each add the same
// attachment. Author order is otherwise unchanged. The provenance each
// attachment and catalog directory entry carries follows its list, so a refusal
// still names the file an entry was written in. Entries naming the same plugin
// with different content are kept and are judged by the checks that run on the
// composed lists.
func composeRepeats(merged *Config, attachments *attachmentOrigins, catalogDirs *catalogDirEntries) {
	keep := firstOccurrences(merged.Workspace.CatalogDirs)
	merged.Workspace.CatalogDirs = selectAt(merged.Workspace.CatalogDirs, keep)
	catalogDirs.keepAt(keep)

	keep = firstOccurrences(merged.Plugins.Importer)
	merged.Plugins.Importer = selectAt(merged.Plugins.Importer, keep)
	attachments.importer.keepAt(keep)

	keep = firstOccurrences(merged.Plugins.Governance)
	merged.Plugins.Governance = selectAt(merged.Plugins.Governance, keep)
	attachments.governance.keepAt(keep)

	keep = firstOccurrences(merged.Plugins.Linter)
	merged.Plugins.Linter = selectAt(merged.Plugins.Linter, keep)
	attachments.linter.keepAt(keep)

	keep = firstOccurrences(merged.Plugins.Providers)
	merged.Plugins.Providers = selectAt(merged.Plugins.Providers, keep)
	attachments.providers.keepAt(keep)
}
