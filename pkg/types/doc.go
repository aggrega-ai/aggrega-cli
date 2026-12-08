// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// Package types defines the typed in-memory boundaries between compiler
// stages and is the leaf package consumed by every other package in the
// compilation pipeline. Every struct maps 1:1 to a canonical JSON schema
// in the aggrega-schemas repo; field names match schema property names
// exactly and every struct carries paired JSON and YAML tags. Opaque
// developer payloads land in map[string]any.
//
// The authoring entities modelled here: Aggregate, Component, Feature,
// Recipe, FeatureRecipe, Plugin, SchemaLibrary, MappingLibrary,
// WorkloadLibrary, ArtifactLibrary, Manifest, Release. The declaring
// source for the set is the document-envelope kind enumeration, which
// also carries the non-authoring kinds (configuration, lockfile,
// workload, IR); read it there rather than counting this list.
// The IR graph (IRGraph plus per-graph types in ir.go) and the
// TemplateContext consumed by template rendering are also declared here.
//
// OrderedMap[V] is the foundational generic for any author-declared
// collection — every YAML-driven map field uses it so that author order
// survives parse and emission round-trip, a load-bearing property for
// the deterministic-output invariant.
//
// The entity types are defined against go.yaml.in/yaml/v3; a decode through
// gopkg.in/yaml.v3 returns empty ordered maps, so no Go file of the module
// imports it and a test enforces that.
//
// WalkInstanceTree is the shared descent over a tree of containers holding
// named component instances. Both such trees live here — Subsystem over
// ComponentInstance in the Aggregate, Boundary over BoundaryComponent in
// the Release — and consumers across the pipeline fold their own state
// over it rather than open-coding the recursion, so every one of them
// visits in the same author order.
package types
