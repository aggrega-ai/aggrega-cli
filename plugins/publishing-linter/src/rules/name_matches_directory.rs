// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//! Report a Recipe, FeatureRecipe or Plugin whose `metadata.name` or
//! `metadata.version` contradicts the directories it is filed under.
//!
//! The standard catalog files each of these kinds as
//! `<kind directory>/<group>/<name>/<version>/<file>.yaml`, where the
//! kind directory is `recipe`, `feature-recipe` or `plugin`, and `<group>`
//! is the provider (Recipes, FeatureRecipes) or the plugin type
//! (Plugins). The `<name>` directory mirrors `metadata.name` and the
//! `<version>` directory mirrors `metadata.version`.
//!
//! A source path that does not end in that shape (a file kept outside a
//! catalog tree, or an empty path) passes silently, the way
//! `category-matches-directory` passes a path outside `core/`. Findings
//! carry warn severity: the layout is a convention of the catalog, not a
//! property the compiler needs.
//!
//! The licence-header convention is prose rather than a machine-readable
//! contract, so no rule here reads it.

use aggrega_pdk_rust::{Diagnostic, LinterInput};

use crate::raw;

/// Segments that follow the kind directory: group, name, version, file.
const SEGMENTS_AFTER_KIND_DIR: usize = 4;

pub fn classify(input: &LinterInput) -> Vec<Diagnostic> {
    let kind_dir = match input.entity_kind.as_str() {
        "Recipe" => "recipe",
        "FeatureRecipe" => "feature-recipe",
        "Plugin" => "plugin",
        _ => return vec![],
    };
    // An empty source_path is the absent sentinel; the rule needs a
    // filesystem path to compare against, so it passes silently without one.
    if input.source_path.is_empty() {
        return vec![];
    }
    let source_path = input.source_path.as_str();
    let (dir_name, dir_version) = match derive_directories(source_path, kind_dir) {
        Some(d) => d,
        None => return vec![],
    };

    let proposed = raw::parse(&input.proposed);
    let metadata = proposed.get("metadata");
    let name = metadata.and_then(|m| m.get("name")).and_then(|v| v.as_str());
    let version = metadata
        .and_then(|m| m.get("version"))
        .and_then(|v| v.as_str());

    let kind = input.entity_kind.as_str();
    let mut findings = Vec::new();
    if let Some(name) = name {
        if name != dir_name {
            findings.push(finding(format!(
                "{kind} at {source_path:?} declares metadata.name={name:?} \
                 but is filed under the name directory {dir_name:?}; \
                 standard-catalog convention requires the two to match"
            )));
        }
    }
    if let Some(version) = version {
        if version != dir_version {
            findings.push(finding(format!(
                "{kind} at {source_path:?} declares metadata.version={version:?} \
                 but is filed under the version directory {dir_version:?}; \
                 standard-catalog convention requires the two to match"
            )));
        }
    }
    findings
}

/// Returns the name and version directory names when the path ends in
/// `<kind_dir>/<group>/<name>/<version>/<file>`.
fn derive_directories<'a>(path: &'a str, kind_dir: &str) -> Option<(&'a str, &'a str)> {
    let segments: Vec<&str> = path.split('/').collect();
    let n = segments.len();
    if n < SEGMENTS_AFTER_KIND_DIR + 1 {
        return None;
    }
    if segments[n - SEGMENTS_AFTER_KIND_DIR - 1] != kind_dir {
        return None;
    }
    Some((segments[n - 3], segments[n - 2]))
}

fn finding(message: String) -> Diagnostic {
    Diagnostic {
        rule_id: "name-matches-directory".to_string(),
        severity: "warn".to_string(),
        message,
        ..Default::default()
    }
}
