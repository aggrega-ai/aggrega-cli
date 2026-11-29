// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package documentview

import (
	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// Plugin presents one authored Plugin entity as it arrives: the keys its
// document writes into its maps of names. It is the presentation the document
// envelope's gate reads.
type Plugin struct {
	// PluginDocumentBase supplies the document-stage facts a Plugin does not
	// carry.
	constraint.PluginDocumentBase

	// path is the workspace-relative file the document was read from.
	path string

	// configKeys are the keys the document's runtime.configKV map writes, in
	// author order.
	configKeys []string
}

// NewPlugin presents the Plugin entity a reader is holding: the file it was read
// from, and the keys read out of that document.
func NewPlugin(path string, p *types.Plugin) Plugin {
	var configKeys []string
	if p.Spec.Runtime != nil {
		configKeys = authoredKeys(&p.Spec.Runtime.ConfigKV)
	}
	return Plugin{path: path, configKeys: configKeys}
}

// PluginRuntimeConfigKeys returns the keys the presented Plugin's
// runtime.configKV map declares, in author order.
func (v Plugin) PluginRuntimeConfigKeys(document string) []string {
	refuseOtherPath("Plugin", "PluginRuntimeConfigKeys", document, v.path)
	return v.configKeys
}

// The compiler holds the type to the contract: a Plugin fact added to the
// registry stops this type compiling until it presents the fact.
var (
	_ constraint.DocumentView        = Plugin{}
	_ constraint.PluginDocumentFacts = Plugin{}
)
