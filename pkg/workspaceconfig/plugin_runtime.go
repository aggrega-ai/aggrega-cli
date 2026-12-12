// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package workspaceconfig

import (
	"fmt"
	"strings"

	"github.com/aggrega-ai/aggrega-cli/pkg/plugintype"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// pluginRuntimeKey is the plugins.runtime list as a refusal names it, and
// pluginRuntimeAppendKey its `_append` companion.
const (
	pluginRuntimeKey       = "plugins.runtime"
	pluginRuntimeAppendKey = "plugins.runtime_append"
)

// checkPluginRuntimeEntries refuses, across a file's plugins.runtime and
// plugins.runtime_append lists, an entry no plugin could ever answer, one that
// sets no limit, and a second entry naming a plugin an earlier one names,
// naming the file, the entry's key and position and the uri as written.
//
// An entry applies to the plugin whose identity its uri names, compared with the
// plugin's identity coordinate and nothing else (PluginRuntimeSettings.For). So
// a uri that is no `<pluginType>/<name>` coordinate — a registry location, a
// file path, a bare name, or a first segment that is no plugin type — and one
// whose version pin is none of the forms a pin takes, would be read by nothing,
// and the limits it sets would be dropped without a word. Two entries naming one
// identity in one file, at one version or at two, would leave which of them
// governs a plugin to their order, so the second is refused instead. An entry
// setting neither limit changes nothing; the schema refuses it too, by its
// property count, and this check names the fix where the schema can only count.
//
// The rule holds file by file. Between files, the composition settles which
// entry governs a plugin: an entry in a file read later replaces one in a file
// read earlier (composeRuntime). Like the other checks ahead of the schema, it
// leaves an entry of another shape, and a uri that is not a string, to the
// schema to report.
func checkPluginRuntimeEntries(probe any, path string) error {
	root, ok := probe.(map[string]any)
	if !ok {
		return nil
	}
	plugins, ok := root["plugins"].(map[string]any)
	if !ok {
		return nil
	}
	type position struct {
		key   string
		index int
	}
	first := make(map[string]position)
	for _, key := range []string{pluginRuntimeKey, pluginRuntimeAppendKey} {
		entries, _ := plugins[strings.TrimPrefix(key, "plugins.")].([]any)
		for i, item := range entries {
			entry, ok := item.(map[string]any)
			if !ok {
				continue
			}
			uri, ok := entry["uri"].(string)
			if !ok {
				continue
			}
			pin := types.ParseVersionPin(uri)
			if why := pluginIdentityFault(pin.Base()); why != "" {
				return fmt.Errorf("%s: %s[%d] names %q, %s; an entry names its plugin by its identity, `<pluginType>/<name>` — the Plugin entity's metadata.pluginType and metadata.name joined by a slash, such as `provider/helm` — with an optional `:<version>`: %w",
					path, key, i, uri, why, ErrConfigInvalid())
			}
			if fault, malformed := pin.Malformed(); malformed {
				return fmt.Errorf("%s: %s[%d]: %v: %w", path, key, i, fault, ErrConfigInvalid())
			}
			_, timeout := entry["timeoutMs"]
			_, memory := entry["maxMemoryPages"]
			if !timeout && !memory {
				return fmt.Errorf("%s: %s[%d] names %q and sets no limit; set `timeoutMs`, `maxMemoryPages` or both: %w",
					path, key, i, uri, ErrConfigInvalid())
			}
			earlier, named := first[pin.Base()]
			if !named {
				first[pin.Base()] = position{key, i}
				continue
			}
			return fmt.Errorf("%s: %s[%d] and %s[%d] both name plugin %q; keep one entry per plugin, whose uri may pin the versions it applies to: %w",
				path, earlier.key, earlier.index, key, i, pin.Base(), ErrConfigInvalid())
		}
	}
	return nil
}

// pluginIdentityFault says why base, a uri with any version pin split off, is no
// plugin identity coordinate, or returns the empty string when it is one: two
// non-empty segments joined by one slash, the first a plugin type.
func pluginIdentityFault(base string) string {
	pluginType, name, found := strings.Cut(base, "/")
	if !found || pluginType == "" || name == "" || strings.Contains(name, "/") ||
		strings.HasPrefix(base, ".") || strings.Contains(base, "\\") {
		return "which is no plugin identity — a registry location or a file path says where a plugin's bytes are, not which plugin they are"
	}
	if _, known := plugintype.Lookup(plugintype.Type(pluginType)); !known {
		var names []string
		for _, e := range plugintype.Entries() {
			names = append(names, string(e.Type))
		}
		return fmt.Sprintf("whose first segment %q is no plugin type (the plugin types are %s)", pluginType, strings.Join(names, ", "))
	}
	return ""
}
