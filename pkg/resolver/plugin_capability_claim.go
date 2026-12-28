// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package resolver

import (
	"github.com/aggrega-ai/aggrega-cli/pkg/pluginpath"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// PluginContractClaim maps a catalog Plugin entity's authored
// capability declaration into the neutral claim the plugin entity-front attaches
// to a resolved plugin, so the load gate can cross-check it against the plugin's
// self-report. It is the single home of the entity → neutral-claim mapping; both
// plugin sockets that front the cascade with the entity translation (the render
// pipeline's per-step load and the publishing-linter's workspace-config path)
// call it rather than each re-spelling the field copy.
//
// Three recorded surfaces cross the boundary: the per-export operates/scope (the
// export name keys the cross-check; the selector is free-form documentation and
// is not carried), the plugin-level capabilities block, and an importer's
// recognition signatures. The host-function surface is machine-derived and
// stamped, not authored, so it never participates in a load-time claim. An
// entity that carries none of the three yields nil — no claim, so the
// cross-check is skipped for that plugin.
func PluginContractClaim(entity types.Plugin) *pluginpath.PluginContractClaim {
	contract := entity.Spec.Provider.Contract
	detect := importerDetectClaim(entity)
	defaultTarget := importerDefaultTargetClaim(entity)
	if len(entity.Spec.Exports) == 0 && contract.IsZero() && detect == nil && defaultTarget == "" {
		return nil
	}
	exports := make([]pluginpath.PluginExportClaim, 0, len(entity.Spec.Exports))
	for _, e := range entity.Spec.Exports {
		exports = append(exports, pluginpath.PluginExportClaim{
			Name:     e.Name,
			Operates: e.Operates,
			Scope:    e.Scope,
		})
	}
	return &pluginpath.PluginContractClaim{
		Exports:  exports,
		Contract: pluginContractClaim(contract),
		Detect:   detect,

		DefaultTarget: defaultTarget,
	}
}

// importerDefaultTargetClaim returns the default target an importer entity
// records, or empty where it records none, in which case it makes no claim.
func importerDefaultTargetClaim(entity types.Plugin) string {
	if entity.Spec.Importer == nil {
		return ""
	}
	return entity.Spec.Importer.DefaultTarget
}

// importerDetectClaim returns the recognition signatures an importer entity
// records, or nil where it records none. "Records none" is a nil list, the shape
// an entity generated before the record existed decodes to, so such an entity
// makes no claim and keeps loading.
func importerDetectClaim(entity types.Plugin) *[]types.PluginDetectSignature {
	if entity.Spec.Importer == nil || entity.Spec.Importer.Detect == nil {
		return nil
	}
	detect := entity.Spec.Importer.Detect
	return &detect
}

// pluginContractClaim maps a Plugin entity's authored plugin-level
// capabilities block into the neutral claim shape, or nil when the entity
// authors none. "Authors none" is asked of the contract itself rather than of a
// pointer, so the entity's own definition of an absent contract is the one that
// decides.
func pluginContractClaim(c types.ProviderContract) *pluginpath.ProviderContractClaim {
	if c.IsZero() {
		return nil
	}
	claim := &pluginpath.ProviderContractClaim{
		// Assigned whole, not copied field-by-field: the neutral claim's input-kind
		// type is an alias of the entity's, so this carries every kind the home type
		// declares and a new one needs no edit here. A field-by-field copy would
		// re-introduce a site that silently drops a kind.
		InputKinds:           c.InputKinds,
		BoundaryAssembly:     c.BoundaryAssembly,
		ReusableInstance:     c.ReusableInstance,
		CrossBoundaryLinking: c.CrossBoundaryLinking,
		Omits:                c.Omits,
		Components:           c.Components,
		BoundaryArtifacts:    c.BoundaryArtifacts,
		NestSegment:          c.NestSegment,
		SourceIgnore:         c.SourceIgnore,
	}
	if c.ArtifactDelimiters != nil {
		claim.ArtifactDelimiters = &pluginpath.PluginArtifactDelimitersClaim{
			Left:  c.ArtifactDelimiters.Left,
			Right: c.ArtifactDelimiters.Right,
		}
	}
	if c.AssemblyNameAnnotation != nil {
		claim.AssemblyNameAnnotation = &pluginpath.PluginAssemblyNameAnnotationClaim{
			Annotation:    c.AssemblyNameAnnotation.Annotation,
			RequireUnique: c.AssemblyNameAnnotation.RequireUnique,
		}
	}
	return claim
}

// PluginCommandsMirror maps a catalog Plugin entity's machine-owned CLI-command
// record into the neutral command mirror the plugin entity-front attaches to a
// resolved plugin, so the load gate verifies it against the plugin's describe()
// commands. It is the single home of the entity → neutral-mirror mapping; the
// plugin sockets that front the cascade with the entity translation call it
// rather than each re-spelling the field copy.
//
// An entity that carries no commands field authors no mirror and yields nil — the
// load gate then skips the command check. An entity that records the field, even
// an explicit empty list, yields a non-nil pointer so the load gate runs the
// full-equality check (an empty recorded mirror matches a plugin that describes
// no commands and diverges from one that describes some).
func PluginCommandsMirror(entity types.Plugin) *[]pluginpath.PluginCommandMirror {
	if entity.Spec.Commands == nil {
		return nil
	}
	mirror := make([]pluginpath.PluginCommandMirror, 0, len(entity.Spec.Commands))
	for _, c := range entity.Spec.Commands {
		mirror = append(mirror, pluginpath.PluginCommandMirror{
			Name:        c.Name,
			Description: c.Description,
			Flags:       pluginCommandFlagsMirror(c.Flags),
		})
	}
	return &mirror
}

// pluginCommandFlagsMirror maps a catalog command's machine-owned flags into the
// neutral flag-mirror shape, preserving declared order. A command with no flags
// yields a nil slice.
func pluginCommandFlagsMirror(flags []types.PluginCommandFlag) []pluginpath.PluginCommandFlagMirror {
	if len(flags) == 0 {
		return nil
	}
	out := make([]pluginpath.PluginCommandFlagMirror, len(flags))
	for i, f := range flags {
		out[i] = pluginpath.PluginCommandFlagMirror{
			Name:        f.Name,
			Shorthand:   f.Shorthand,
			Description: f.Description,
			Type:        f.Type,
			Default:     f.Default,
		}
	}
	return out
}

// PluginRuntimeLimits returns the runtime resource limits a plugin loaded
// through its Plugin entity runs under, in the neutral shape the plugin
// entity-front attaches to a resolved plugin, so the loader caps the plugin's
// memory and per-call execution. Each limit is the one the workspace's
// plugins.runtime entry for the plugin sets, where an entry applies to it
// (workspaceconfig.PluginRuntimeSettings.For) and sets that limit, and otherwise
// the one the entity authors in its spec.runtime block. A setting replaces the
// entity's value in either direction: the workspace states the limit it runs the
// plugin under, and a limit is no input the plugin renders from — a call that
// passes one halts the build — so neither direction can change what a build
// renders.
//
// It is the single home of the effective-limits composition; every surface that
// loads a plugin through its entity calls it rather than re-spelling the field
// copy or the override.
//
// A plugin whose entity authors no runtime block and that no entry applies to
// yields nil; the loader then applies the platform default cap, so a load is
// never unbounded. A limit neither side sets is zero, which the loader reads the
// same way. Limits are a sibling of the capability claim, not part of it: a
// plugin does not self-report limits, so there is no describe()-vs-entity
// cross-check to feed.
func PluginRuntimeLimits(entity types.Plugin, settings workspaceconfig.PluginRuntimeSettings) *pluginpath.PluginRuntimeLimits {
	return runtimeLimits(entity.Spec.Runtime, entity.Coordinate(), entity.Metadata.Version, settings)
}

// UnauthoredRuntimeLimits returns the runtime resource limits for a plugin the
// compiler loads by its identity coordinate without reading a Plugin entity:
// the limits the plugins.runtime entry for coordinate sets, or nil where none
// applies, in which case the loader applies the platform default cap. Such a
// plugin carries no version, so only an entry written without one applies to it.
func UnauthoredRuntimeLimits(coordinate string, settings workspaceconfig.PluginRuntimeSettings) *pluginpath.PluginRuntimeLimits {
	return runtimeLimits(nil, coordinate, "", settings)
}

// runtimeLimits composes authored, the runtime block a Plugin entity declares
// (nil where it declares none or there is no entity), with the plugins.runtime
// entry that applies to the plugin at coordinate and version.
func runtimeLimits(authored *types.PluginRuntime, coordinate, version string, settings workspaceconfig.PluginRuntimeSettings) *pluginpath.PluginRuntimeLimits {
	setting, set := settings.For(coordinate, version)
	if authored == nil && !set {
		return nil
	}
	var limits pluginpath.PluginRuntimeLimits
	if authored != nil {
		limits.MaxMemoryPages = authored.MaxMemoryPages
		limits.TimeoutMs = authored.TimeoutMs
	}
	if setting.MaxMemoryPages != 0 {
		limits.MaxMemoryPages = setting.MaxMemoryPages
	}
	if setting.TimeoutMs != 0 {
		limits.TimeoutMs = setting.TimeoutMs
	}
	return &limits
}
