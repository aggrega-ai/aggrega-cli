// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//! Schema-evolution PATCH / MINOR / MAJOR classification.
//!
//! The classifier consumes the previous-version + proposed-version
//! entity structures (parsed by the host from YAML to JSON before
//! invocation) plus the entity kind, walks the per-kind diff scope,
//! and emits exactly one finding carrying the classification verdict
//! plus a diagnostic naming the offending field(s).
//!
//! Rubric (mechanical; does not consult workspace policies):
//!
//! - **PATCH**: the only delta is in non-behaviour fields
//!   (descriptions, documentation, comments). Field-by-field
//!   comparison against an enumerated documentation-only allowlist.
//! - **MINOR**: strictly additive — new optional schema fields, new
//!   schema entries in a SchemaLibrary, new mappings in a
//!   MappingLibrary, new components / subsystems / parameters in an
//!   Aggregate. Detected by walking the proposed-vs-previous
//!   structure and asserting every previous field is present in
//!   proposed AND proposed introduces ≥1 new path.
//! - **MAJOR**: any subtractive or narrowing change — field removed,
//!   type narrowed, required-field added without default, library
//!   entry removed, Recipe `capability` changed (different rendering
//!   engine), pipeline reordering.
//!
//! Per-kind dispatch:
//!
//! - Component / Feature: JSON-Schema-aware diff via
//!   shared walker over the documented field allowlists per kind.
//! - SchemaLibrary: per-entry diff under spec.schemas + spec.templates.
//! - MappingLibrary: entry-level diff (opaque template strings): a
//!   removed or changed entry is MAJOR, an added entry MINOR.
//! - ArtifactLibrary: the same entry-level diff over `spec.artifacts`;
//!   a bundle whose file set or any file body changes is a changed entry.
//! - Recipe / FeatureRecipe: load-bearing-field diff.
//! - Aggregate: catalog-aggregate diff.
//! - Plugin: describe()-surface diff (exports, served capabilities,
//!   provider self-report, ABI version, command surface).

use std::collections::BTreeMap;

use aggrega_pdk_rust::{Diagnostic, LinterInput};
use serde_json::Value;

use crate::raw;

/// `classify` is the entry point invoked by the plugin dispatcher when
/// `LinterInput.rule_id == "schema-evolution"`. Returns a vector
/// carrying exactly one finding: the classification verdict for the
/// supplied entity pair. The verdict string is one of "PATCH" / "MINOR"
/// / "MAJOR".
pub fn classify(input: &LinterInput) -> Vec<Diagnostic> {
    let (verdict, message) = classify_one(input);
    vec![Diagnostic {
        rule_id: "schema-evolution".to_string(),
        severity: "halt".to_string(),
        classification: verdict,
        message,
        ..Default::default()
    }]
}

fn classify_one(input: &LinterInput) -> (String, String) {
    let proposed = raw::parse(&input.proposed);
    let previous = match raw::parse_opt(&input.previous) {
        Some(v) => v,
        None => {
            // First publication; no previous version exists. Treat as
            // PATCH so a tag bump to 1.0.0 isn't artificially forced;
            // the catalog-level convention is that v1.0.0 IS the
            // first version.
            return (
                "PATCH".to_string(),
                "no previous version supplied; treating as first publication".to_string(),
            );
        }
    };
    let previous = &previous;
    let proposed = &proposed;

    match input.entity_kind.as_str() {
        "Component" => classify_with_allowlists(previous, proposed, COMPONENT_DOCS_PATHS, COMPONENT_FIELD_PATHS, "Component"),
        "Feature" => classify_with_allowlists(previous, proposed, FEATURE_DOCS_PATHS, FEATURE_FIELD_PATHS, "Feature"),
        "SchemaLibrary" => classify_schema_library(previous, proposed),
        "MappingLibrary" => classify_mapping_library(previous, proposed),
        "ArtifactLibrary" => classify_entry_library(previous, proposed, "artifacts", "ArtifactLibrary"),
        "Recipe" => classify_recipe_like(previous, proposed, "Recipe"),
        "FeatureRecipe" => classify_recipe_like(previous, proposed, "FeatureRecipe"),
        "Aggregate" => classify_aggregate(previous, proposed),
        "Plugin" => classify_plugin(previous, proposed),
        other => (
            "MAJOR".to_string(),
            format!("entity_kind {other:?} unrecognised; conservative MAJOR default"),
        ),
    }
}

// ----- Documentation-only paths per kind -----
//
// Any change confined to these paths classifies PATCH.

const COMPONENT_DOCS_PATHS: &[&str] = &[
    "metadata.description",
    "spec.description",
    "spec.schema.description",
];
const FEATURE_DOCS_PATHS: &[&str] = &[
    "metadata.description",
    "spec.description",
    "spec.schema.description",
];

// ----- Field paths the rubric considers for additive/subtractive
// detection (the "diff scope" per consolidation §2). -----

const COMPONENT_FIELD_PATHS: &[&str] = &[
    "spec.schema",
    "spec.usesSchema",
    "spec.featuresSchema",
    "spec.extends",
];
const FEATURE_FIELD_PATHS: &[&str] = &[
    "spec.schema",
    "spec.usesSchema",
    "spec.featuresSchema",
    "spec.appliesTo",
    "spec.appliesToInfra",
    "spec.appliesToValues",
    "spec.interoperability",
    "spec.extends",
];

fn classify_with_allowlists(
    previous: &Value,
    proposed: &Value,
    docs_paths: &[&str],
    field_paths: &[&str],
    kind: &str,
) -> (String, String) {
    let mut field_changes: Vec<String> = vec![];
    let mut docs_changes: Vec<String> = vec![];

    for path in field_paths {
        if get_path(previous, path) != get_path(proposed, path) {
            field_changes.push((*path).to_string());
        }
    }
    for path in docs_paths {
        if get_path(previous, path) != get_path(proposed, path) {
            docs_changes.push((*path).to_string());
        }
    }

    if field_changes.is_empty() && docs_changes.is_empty() {
        return (
            "PATCH".to_string(),
            format!("{kind}: no diff detected across tracked fields"),
        );
    }
    if field_changes.is_empty() {
        return (
            "PATCH".to_string(),
            format!("{kind}: only documentation paths changed: {}", docs_changes.join(", ")),
        );
    }

    for path in &field_changes {
        let prev = get_path(previous, path);
        let prop = get_path(proposed, path);
        if is_subtractive(prev, prop) {
            return (
                "MAJOR".to_string(),
                format!("{kind}: {path} carries subtractive or narrowing change"),
            );
        }
    }

    (
        "MINOR".to_string(),
        format!("{kind}: additive changes at: {}", field_changes.join(", ")),
    )
}

fn classify_schema_library(previous: &Value, proposed: &Value) -> (String, String) {
    let prev_schemas = get_path(previous, "spec.schemas");
    let prop_schemas = get_path(proposed, "spec.schemas");
    let prev_templates = get_path(previous, "spec.templates");
    let prop_templates = get_path(proposed, "spec.templates");

    let (verdict_s, msg_s) = diff_named_entries(prev_schemas, prop_schemas, "spec.schemas");
    if verdict_s == "MAJOR" {
        return (verdict_s, format!("SchemaLibrary: {msg_s}"));
    }
    let (verdict_t, msg_t) = diff_named_entries(prev_templates, prop_templates, "spec.templates");
    if verdict_t == "MAJOR" {
        return (verdict_t, format!("SchemaLibrary: {msg_t}"));
    }

    if verdict_s == "MINOR" || verdict_t == "MINOR" {
        return (
            "MINOR".to_string(),
            format!("SchemaLibrary: additive — {msg_s}; {msg_t}"),
        );
    }

    (
        "PATCH".to_string(),
        "SchemaLibrary: no entry-set changes detected".to_string(),
    )
}

fn classify_mapping_library(previous: &Value, proposed: &Value) -> (String, String) {
    classify_entry_library(previous, proposed, "mappings", "MappingLibrary")
}

/// `classify_entry_library` compares a library kind whose `spec.<field>`
/// is a map of named entries with opaque bodies. A removed entry is MAJOR;
/// so is a changed body in any entry present in both versions (entry
/// bodies are opaque, so any change is treated conservatively); an added
/// entry is MINOR only when no present entry changed; otherwise PATCH.
fn classify_entry_library(
    previous: &Value,
    proposed: &Value,
    field: &str,
    kind: &str,
) -> (String, String) {
    let path = format!("spec.{field}");
    let prev_entries = get_path(previous, &path);
    let prop_entries = get_path(proposed, &path);

    let (verdict, msg) = diff_named_entries(prev_entries, prop_entries, &path);
    if verdict == "MAJOR" {
        return (verdict, format!("{kind}: {msg}"));
    }
    if let (Some(Value::Object(prev_map)), Some(Value::Object(prop_map))) =
        (prev_entries, prop_entries)
    {
        for (key, prev_value) in prev_map {
            if let Some(prop_value) = prop_map.get(key) {
                if prev_value != prop_value {
                    return (
                        "MAJOR".to_string(),
                        format!("{kind}: entry {key:?} body changed (structural pathway)"),
                    );
                }
            }
        }
    }
    if verdict == "MINOR" {
        return (
            "MINOR".to_string(),
            format!("{kind}: additive entries in {msg}"),
        );
    }
    ("PATCH".to_string(), format!("{kind}: no diff detected"))
}

fn classify_recipe_like(previous: &Value, proposed: &Value, kind: &str) -> (String, String) {
    let load_bearing = &[
        "spec.capability",
        "spec.implements",
        "spec.outputs",
        "spec.provides",
        "spec.valuesMapping",
        "spec.pipeline",
        "spec.source",
        "spec.workload",
        "spec.artifacts",
    ];
    let mut changed: Vec<String> = vec![];
    for path in load_bearing {
        if get_path(previous, path) != get_path(proposed, path) {
            changed.push((*path).to_string());
        }
    }
    if changed.is_empty() {
        return (
            "PATCH".to_string(),
            format!("{kind}: no diff across load-bearing fields"),
        );
    }
    // capability or pipeline changes are always MAJOR.
    if changed.iter().any(|p| p == "spec.capability") {
        return (
            "MAJOR".to_string(),
            format!("{kind}: spec.capability changed (different rendering engine)"),
        );
    }
    if changed.iter().any(|p| p == "spec.pipeline") {
        return (
            "MAJOR".to_string(),
            format!("{kind}: spec.pipeline changed (pipeline reordering or step removal/addition)"),
        );
    }
    // Any subtractive change in the remaining fields is MAJOR.
    for path in &changed {
        if is_subtractive(get_path(previous, path), get_path(proposed, path)) {
            return (
                "MAJOR".to_string(),
                format!("{kind}: {path} carries subtractive change"),
            );
        }
    }
    (
        "MINOR".to_string(),
        format!("{kind}: additive changes at: {}", changed.join(", ")),
    )
}

fn classify_aggregate(previous: &Value, proposed: &Value) -> (String, String) {
    let scope = &["spec.parameters", "spec.components", "spec.subsystems", "spec.exports"];
    let mut changed: Vec<String> = vec![];
    for path in scope {
        if get_path(previous, path) != get_path(proposed, path) {
            changed.push((*path).to_string());
        }
    }
    if changed.is_empty() {
        return ("PATCH".to_string(), "Aggregate: no diff".to_string());
    }
    for path in &changed {
        if is_subtractive(get_path(previous, path), get_path(proposed, path)) {
            return (
                "MAJOR".to_string(),
                format!("Aggregate: {path} carries subtractive change"),
            );
        }
    }
    (
        "MINOR".to_string(),
        format!("Aggregate: additive changes at: {}", changed.join(", ")),
    )
}

/// `classify_plugin` scores a re-published Plugin entity from the change
/// to its describe()-surface, read from the Plugin entity YAML (which the
/// host cross-checks against the guest's live describe() report). The
/// surface spans the declared exports, the served capabilities, the
/// provider self-report, the ABI
/// version, and the declared command surface. Each surface yields an
/// independent verdict; the highest
/// magnitude wins (MAJOR > MINOR > PATCH). A change confined to
/// documentation — `metadata.description`, `spec.description`, an
/// export's free-form `selector`, or a command's or flag's
/// `description` — carries no magnitude and leaves the
/// result at PATCH.
fn classify_plugin(previous: &Value, proposed: &Value) -> (String, String) {
    let checks = [
        classify_plugin_exports(previous, proposed),
        classify_plugin_capabilities(previous, proposed),
        classify_self_report(previous, proposed, PROVIDER_BLOCK),
        classify_plugin_abi_version(previous, proposed),
        classify_plugin_commands(previous, proposed),
    ];

    let mut minor: Option<String> = None;
    for (verdict, msg) in checks {
        match verdict.as_str() {
            "MAJOR" => return ("MAJOR".to_string(), format!("Plugin: {msg}")),
            "MINOR" => {
                if minor.is_none() {
                    minor = Some(msg);
                }
            }
            _ => {}
        }
    }
    if let Some(msg) = minor {
        return ("MINOR".to_string(), format!("Plugin: {msg}"));
    }
    (
        "PATCH".to_string(),
        "Plugin: only documentation or no describe()-surface changes detected".to_string(),
    )
}

/// `classify_plugin_exports` diffs `spec.exports` — an array of export
/// objects keyed by their `name` field (not a keyed map, so entries are
/// matched by name rather than by object key). A removed export, or a
/// changed `operates`/`scope` on an export present in both versions, is a
/// breaking change (MAJOR). A newly-named export with no removals is
/// additive (MINOR). The per-export `selector` is free-form
/// documentation and does not count as a surface change.
fn classify_plugin_exports(previous: &Value, proposed: &Value) -> (String, String) {
    let prev = array_by_name(get_path(previous, "spec.exports"));
    let prop = array_by_name(get_path(proposed, "spec.exports"));

    for name in prev.keys() {
        if !prop.contains_key(name) {
            return (
                "MAJOR".to_string(),
                format!("spec.exports removed export {name:?}"),
            );
        }
    }
    for (name, prev_export) in &prev {
        if let Some(prop_export) = prop.get(name) {
            for field in ["operates", "scope"] {
                if prev_export.get(field) != prop_export.get(field) {
                    return (
                        "MAJOR".to_string(),
                        format!("spec.exports export {name:?} changed {field} (breaking)"),
                    );
                }
            }
        }
    }
    for name in prop.keys() {
        if !prev.contains_key(name) {
            return (
                "MINOR".to_string(),
                format!("spec.exports added export {name:?}"),
            );
        }
    }
    ("PATCH".to_string(), "spec.exports unchanged".to_string())
}

/// `array_by_name` indexes a JSON array by each entry's `name` field —
/// the shared indexer for the name-keyed describe()-surface arrays
/// (exports, commands, per-command flags). Entries without a string
/// `name` are skipped. The `BTreeMap` keeps the diagnostic deterministic
/// when several entries change at once.
fn array_by_name(value: Option<&Value>) -> BTreeMap<&str, &Value> {
    let mut map = BTreeMap::new();
    if let Some(Value::Array(entries)) = value {
        for entry in entries {
            if let Some(name) = entry.get("name").and_then(Value::as_str) {
                map.insert(name, entry);
            }
        }
    }
    map
}

/// `classify_plugin_commands` diffs `spec.commands` — an array of command
/// objects keyed by their `name` field, each carrying an array of `flags`
/// keyed by flag `name`. The command surface is invocation contract:
/// removing a command, removing a flag, or narrowing a flag's `type`,
/// `default`, or an existing non-empty `shorthand` is breaking (MAJOR).
/// Adding a command, adding a flag, or giving an existing flag a
/// previously-absent `shorthand` widens the surface (MINOR). A command's
/// or flag's `description`, and reordering alone, are free-form
/// documentation and carry no magnitude (PATCH).
fn classify_plugin_commands(previous: &Value, proposed: &Value) -> (String, String) {
    let prev = array_by_name(get_path(previous, "spec.commands"));
    let prop = array_by_name(get_path(proposed, "spec.commands"));

    // MAJOR pass: removed command, removed flag, or a narrowed flag field.
    for name in prev.keys() {
        if !prop.contains_key(name) {
            return (
                "MAJOR".to_string(),
                format!("spec.commands removed command {name:?}"),
            );
        }
    }
    for (name, prev_cmd) in &prev {
        let Some(prop_cmd) = prop.get(name) else {
            continue;
        };
        let prev_flags = array_by_name(prev_cmd.get("flags"));
        let prop_flags = array_by_name(prop_cmd.get("flags"));
        for flag_name in prev_flags.keys() {
            if !prop_flags.contains_key(flag_name) {
                return (
                    "MAJOR".to_string(),
                    format!("spec.commands command {name:?} removed flag {flag_name:?}"),
                );
            }
        }
        for (flag_name, prev_flag) in &prev_flags {
            let Some(prop_flag) = prop_flags.get(flag_name) else {
                continue;
            };
            for field in ["type", "default"] {
                if prev_flag.get(field) != prop_flag.get(field) {
                    return (
                        "MAJOR".to_string(),
                        format!(
                            "spec.commands command {name:?} flag {flag_name:?} changed {field} (breaking)"
                        ),
                    );
                }
            }
            // A non-empty shorthand that is removed or changed breaks
            // existing invocations; a newly-non-empty shorthand is a pure
            // add handled in the MINOR pass below.
            let prev_short = flag_shorthand(prev_flag);
            let prop_short = flag_shorthand(prop_flag);
            if !prev_short.is_empty() && prev_short != prop_short {
                return (
                    "MAJOR".to_string(),
                    format!(
                        "spec.commands command {name:?} flag {flag_name:?} changed shorthand (breaking)"
                    ),
                );
            }
        }
    }

    // MINOR pass: new command, new flag, or a newly-non-empty shorthand.
    for name in prop.keys() {
        if !prev.contains_key(name) {
            return (
                "MINOR".to_string(),
                format!("spec.commands added command {name:?}"),
            );
        }
    }
    for (name, prev_cmd) in &prev {
        let Some(prop_cmd) = prop.get(name) else {
            continue;
        };
        let prev_flags = array_by_name(prev_cmd.get("flags"));
        let prop_flags = array_by_name(prop_cmd.get("flags"));
        for flag_name in prop_flags.keys() {
            if !prev_flags.contains_key(flag_name) {
                return (
                    "MINOR".to_string(),
                    format!("spec.commands command {name:?} added flag {flag_name:?}"),
                );
            }
        }
        for (flag_name, prev_flag) in &prev_flags {
            let Some(prop_flag) = prop_flags.get(flag_name) else {
                continue;
            };
            if flag_shorthand(prev_flag).is_empty() && !flag_shorthand(prop_flag).is_empty() {
                return (
                    "MINOR".to_string(),
                    format!("spec.commands command {name:?} flag {flag_name:?} added shorthand"),
                );
            }
        }
    }

    ("PATCH".to_string(), "spec.commands unchanged".to_string())
}

/// `flag_shorthand` reads a flag's `shorthand` as a string, treating a
/// missing or non-string value as empty.
fn flag_shorthand(flag: &Value) -> &str {
    flag.get("shorthand").and_then(Value::as_str).unwrap_or("")
}

/// `CAPABILITY_BLOCKS` names every per-plugin-type block under `spec` that
/// carries a capability list, and `CAPABILITY_LEAF` names the list's key
/// inside each. They exist so the block set has **one** home in this file:
/// a capability list means something different in each block (a provider
/// declares the render engine it implements; a pipeline step declares the
/// provider capabilities it is compatible with; a parser and an importer
/// each declare the formats they handle), and the rubric needs all of them.
/// Every reader below derives its paths from these two constants rather
/// than spelling a path out, so a plugin type gaining a block is one edit
/// here and cannot leave a capability change silently unscored.
///
/// `PROVIDER_BLOCK` is named separately because the provider block is
/// reached twice for two different reasons — it holds a capability list like
/// the others, and it is also the one block carrying render-behavior claims
/// that `classify_self_report` scores. Naming it once keeps those two
/// readers on the same path.
const PROVIDER_BLOCK: &str = "spec.provider";
const CAPABILITY_BLOCKS: &[&str] = &[
    PROVIDER_BLOCK,
    "spec.pipelineStep",
    "spec.parser",
    "spec.importer",
];
const CAPABILITY_LEAF: &str = "capabilities";

/// `classify_plugin_capabilities` diffs the capability list each
/// per-plugin-type block carries — arrays of strings, mirrored by
/// describe()'s served-capability report. Set semantics, applied per block
/// because the blocks carry independent claims: a removed entry narrows
/// that block's surface (MAJOR); a new entry with no removals widens it
/// (MINOR); reordering alone carries no magnitude (PATCH). A capability
/// that moves from one block to another therefore reads as a removal from
/// the block that no longer claims it, which is what it is.
fn classify_plugin_capabilities(previous: &Value, proposed: &Value) -> (String, String) {
    let mut widened: Option<String> = None;

    for block in CAPABILITY_BLOCKS {
        let path = format!("{block}.{CAPABILITY_LEAF}");
        let prev = string_entries(get_path(previous, &path));
        let prop = string_entries(get_path(proposed, &path));

        let removed: Vec<&str> = prev.iter().copied().filter(|t| !prop.contains(t)).collect();
        if !removed.is_empty() {
            return (
                "MAJOR".to_string(),
                format!("{path} removed capability(ies): {}", removed.join(", ")),
            );
        }
        let added: Vec<&str> = prop.iter().copied().filter(|t| !prev.contains(t)).collect();
        if !added.is_empty() && widened.is_none() {
            widened = Some(format!(
                "{path} added capability(ies): {}",
                added.join(", ")
            ));
        }
    }

    // A removal anywhere outranks an addition anywhere, so the widening
    // verdict is held back until every block has been checked for removals.
    if let Some(message) = widened {
        return ("MINOR".to_string(), message);
    }
    (
        "PATCH".to_string(),
        "capabilities unchanged in every per-plugin-type block".to_string(),
    )
}

/// `string_entries` collects the string elements of a JSON array,
/// skipping non-string entries. A missing or non-array value yields an
/// empty list.
fn string_entries(value: Option<&Value>) -> Vec<&str> {
    match value {
        Some(Value::Array(entries)) => entries.iter().filter_map(Value::as_str).collect(),
        _ => vec![],
    }
}

/// `classify_plugin_abi_version` diffs `spec.abiVersion`. The ABI version
/// is a hard compatibility boundary: any change is breaking (MAJOR).
fn classify_plugin_abi_version(previous: &Value, proposed: &Value) -> (String, String) {
    let prev = get_path(previous, "spec.abiVersion");
    let prop = get_path(proposed, "spec.abiVersion");
    if prev != prop {
        return (
            "MAJOR".to_string(),
            "spec.abiVersion changed (ABI compatibility boundary)".to_string(),
        );
    }
    ("PATCH".to_string(), "spec.abiVersion unchanged".to_string())
}

/// `classify_self_report` diffs a per-socket self-report object — the
/// provider block's render-behavior claims (`spec.provider`, whose
/// `contract`, `workloadSchema` and `wellKnownAnnotations` describe how the
/// plugin renders). Every leaf a version carries is a claim: dropping a
/// claim, or altering an existing claim's value — including flipping a
/// boolean contract claim from `true` to `false` — narrows the surface
/// (MAJOR). A brand-new claim a previous version did not carry is purely
/// additive (MINOR).
///
/// A block's `capabilities` list is deliberately excluded here, and the
/// exclusion is what keeps one change to one verdict:
/// `classify_plugin_capabilities` scores it under set semantics, where an
/// added entry widens the surface and carries MINOR. The walk below cannot
/// express that — it reads any edited array as a narrowing — so scoring the
/// list in both places would let a widened capability list report MAJOR.
///
/// The narrowing walk (`narrow_report`) is deliberately more complete
/// than the generic `structural_shrink` helper: `structural_shrink`
/// treats a same-typed scalar change (a boolean `true` -> `false`, a
/// delimiter string edit) as unchanged, which would misread a withdrawn
/// contract claim as non-narrowing. Do not fold the two together — the
/// self-report rubric requires the leaf-alteration sensitivity that
/// `structural_shrink` intentionally omits.
fn classify_self_report(previous: &Value, proposed: &Value, path: &str) -> (String, String) {
    let prev = self_report_claims(get_path(previous, path), path);
    let prop = self_report_claims(get_path(proposed, path), path);
    if prev == prop {
        return ("PATCH".to_string(), format!("{path} unchanged"));
    }
    let (narrowed, added) = narrow_report(prev.as_ref(), prop.as_ref());
    if narrowed {
        return (
            "MAJOR".to_string(),
            format!("{path} narrows or alters an existing claim"),
        );
    }
    if added {
        return (
            "MINOR".to_string(),
            format!("{path} adds a new claim"),
        );
    }
    // A non-equal pair always registers as narrowed or added above, so
    // this branch is unreachable; classify conservatively regardless.
    (
        "MAJOR".to_string(),
        format!("{path} carries a non-additive change"),
    )
}

/// `self_report_claims` returns the claims of a self-report object with the
/// capability list dropped when the object is one of the per-plugin-type
/// blocks, so that list is scored once — by
/// `classify_plugin_capabilities` — rather than twice under two different
/// sets of rules. Membership is read from the one block set declared above,
/// so a block added there is excluded here without a second edit.
///
/// A block left with no claims once the capability list is dropped reports
/// as absent rather than as an empty object. A block carrying only a
/// capability list makes no self-report claim, so whether the author writes
/// it or omits it is not a claim change — reporting it as an empty object
/// would score removing such a block as a narrowing of claims it never made.
fn self_report_claims(report: Option<&Value>, path: &str) -> Option<Value> {
    let report = report?;
    match report {
        Value::Object(map) if CAPABILITY_BLOCKS.contains(&path) => {
            let mut claims = map.clone();
            claims.remove(CAPABILITY_LEAF);
            if claims.is_empty() {
                return None;
            }
            Some(Value::Object(claims))
        }
        other => Some(other.clone()),
    }
}

/// `narrow_report` walks a self-report subtree and reports whether the
/// change set narrows an existing claim and/or introduces a new one.
/// Returns `(narrowed, added)`. A key present in `previous` and absent in
/// `proposed`, or an existing leaf whose value changed, counts as
/// narrowing; a key present only in `proposed` counts as an addition.
fn narrow_report(previous: Option<&Value>, proposed: Option<&Value>) -> (bool, bool) {
    match (previous, proposed) {
        (None, None) => (false, false),
        (None, Some(_)) => (false, true),
        (Some(_), None) => (true, false),
        (Some(Value::Object(prev_map)), Some(Value::Object(prop_map))) => {
            let mut narrowed = false;
            let mut added = false;
            for (key, prev_val) in prev_map {
                let (n, a) = narrow_report(Some(prev_val), prop_map.get(key));
                narrowed |= n;
                added |= a;
            }
            for key in prop_map.keys() {
                if !prev_map.contains_key(key) {
                    added = true;
                }
            }
            (narrowed, added)
        }
        (Some(prev_val), Some(prop_val)) => {
            if prev_val == prop_val {
                (false, false)
            } else {
                (true, false)
            }
        }
    }
}

// ----- Helpers -----

/// `get_path` follows a dotted field path into a JSON value. Returns
/// `None` for missing or non-object intermediates.
fn get_path<'a>(root: &'a Value, path: &str) -> Option<&'a Value> {
    let mut cur = root;
    for segment in path.split('.') {
        let map = cur.as_object()?;
        cur = map.get(segment)?;
    }
    Some(cur)
}

/// `diff_named_entries` compares two named-entry objects (e.g.,
/// `spec.schemas`, `spec.mappings`). Removed entries → MAJOR; added
/// entries → MINOR; same key set → PATCH. Per-entry body diff is
/// the caller's responsibility (e.g., MappingLibrary's structural
/// pathway).
fn diff_named_entries(
    previous: Option<&Value>,
    proposed: Option<&Value>,
    field_label: &str,
) -> (String, String) {
    let prev_map = previous.and_then(|v| v.as_object());
    let prop_map = proposed.and_then(|v| v.as_object());

    let prev_keys: Vec<&str> = prev_map.map(|m| m.keys().map(String::as_str).collect()).unwrap_or_default();
    let prop_keys: Vec<&str> = prop_map.map(|m| m.keys().map(String::as_str).collect()).unwrap_or_default();

    let removed: Vec<&str> = prev_keys.iter().copied().filter(|k| !prop_keys.contains(k)).collect();
    let added: Vec<&str> = prop_keys.iter().copied().filter(|k| !prev_keys.contains(k)).collect();

    if !removed.is_empty() {
        return (
            "MAJOR".to_string(),
            format!("{field_label}: removed entries: {}", removed.join(", ")),
        );
    }
    if !added.is_empty() {
        return (
            "MINOR".to_string(),
            format!("{field_label}: added entries: {}", added.join(", ")),
        );
    }
    ("PATCH".to_string(), format!("{field_label}: same key set"))
}

/// `is_subtractive` returns true when `proposed` represents a
/// subtractive or narrowing change relative to `previous`. The
/// detection is conservative: any structural shrink (object key
/// removed, array shortened, scalar changed to a different type)
/// counts as subtractive. A future iteration can refine this with
/// kind-specific equivalence rules.
fn is_subtractive(previous: Option<&Value>, proposed: Option<&Value>) -> bool {
    match (previous, proposed) {
        (Some(_), None) => true,
        (None, _) => false,
        (Some(prev), Some(prop)) => structural_shrink(prev, prop),
    }
}

fn structural_shrink(previous: &Value, proposed: &Value) -> bool {
    match (previous, proposed) {
        (Value::Object(prev_map), Value::Object(prop_map)) => {
            for (key, prev_val) in prev_map {
                match prop_map.get(key) {
                    None => return true,
                    Some(prop_val) => {
                        if structural_shrink(prev_val, prop_val) {
                            return true;
                        }
                    }
                }
            }
            false
        }
        (Value::Array(prev_arr), Value::Array(prop_arr)) => {
            if prop_arr.len() < prev_arr.len() {
                return true;
            }
            for (i, prev_item) in prev_arr.iter().enumerate() {
                if let Some(prop_item) = prop_arr.get(i) {
                    if structural_shrink(prev_item, prop_item) {
                        return true;
                    }
                }
            }
            false
        }
        (prev, prop) => {
            std::mem::discriminant(prev) != std::mem::discriminant(prop) && previous != proposed
        }
    }
}
