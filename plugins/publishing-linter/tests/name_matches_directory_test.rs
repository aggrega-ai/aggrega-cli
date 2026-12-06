// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//! Unit tests for the name-matches-directory rule.

mod common;

use publishing_linter::rules::category_vs_directory;
use publishing_linter::rules::name_matches_directory;
use serde_json::json;

fn entity(kind: &str, name: &str, version: &str) -> serde_json::Value {
    json!({"kind": kind, "metadata": {"name": name, "version": version}})
}

fn run(kind: &str, name: &str, version: &str, path: &str) -> Vec<aggrega_pdk_rust::Diagnostic> {
    let input = common::fixture(
        kind,
        entity(kind, name, version),
        None,
        None,
        path.to_string(),
    );
    name_matches_directory::classify(&input)
}

const FEATURE_RECIPE_PATH: &str =
    "aggrega-catalog/feature-recipe/terraform/traffic-shadowing-nginx/1.0.0/recipe.yaml";
const RECIPE_PATH: &str = "aggrega-catalog/recipe/compose/etcd/1.0.0/recipe.yaml";
const PLUGIN_PATH: &str = "aggrega-catalog/plugin/parser/yaml/0.9.0/plugin.yaml";

#[test]
fn matching_entities_yield_no_finding() {
    assert!(run("FeatureRecipe", "traffic-shadowing-nginx", "1.0.0", FEATURE_RECIPE_PATH).is_empty());
    assert!(run("Recipe", "etcd", "1.0.0", RECIPE_PATH).is_empty());
    assert!(run("Plugin", "yaml", "0.9.0", PLUGIN_PATH).is_empty());
}

#[test]
fn name_differing_from_directory_yields_one_finding_per_kind() {
    for (kind, name, version, path) in [
        ("FeatureRecipe", "traffic-shadowing", "1.0.0", FEATURE_RECIPE_PATH),
        ("Recipe", "etcd-single", "1.0.0", RECIPE_PATH),
        ("Plugin", "yml", "0.9.0", PLUGIN_PATH),
    ] {
        let findings = run(kind, name, version, path);
        assert_eq!(findings.len(), 1, "{kind}: got {findings:?}");
        assert_eq!(findings[0].rule_id, "name-matches-directory");
        assert_eq!(findings[0].severity, "warn");
        assert!(findings[0].message.contains("metadata.name"), "{kind}: {}", findings[0].message);
    }
}

#[test]
fn version_differing_from_directory_yields_one_finding() {
    let findings = run(
        "FeatureRecipe",
        "traffic-shadowing-nginx",
        "1.0.1",
        FEATURE_RECIPE_PATH,
    );
    assert_eq!(findings.len(), 1, "got {findings:?}");
    assert!(findings[0].message.contains("metadata.version"));
    assert!(findings[0].message.contains("\"1.0.0\""));
}

#[test]
fn empty_source_path_passes_silently() {
    assert!(run("FeatureRecipe", "anything", "9.9.9", "").is_empty());
}

#[test]
fn path_outside_a_catalog_layout_passes_silently() {
    assert!(run("Recipe", "etcd", "1.0.0", "work/my-recipe.yaml").is_empty());
    assert!(run("Recipe", "x", "1.0.0", "other/compose/etcd/1.0.0/recipe.yaml").is_empty());
}

#[test]
fn kinds_outside_the_rule_pass_silently() {
    assert!(run("Component", "wrong", "1.0.0", RECIPE_PATH).is_empty());
}

#[test]
fn component_still_fires_category_matches_directory() {
    // Control: the sibling rule's scope is unchanged by this rule's existence.
    let input = common::fixture(
        "Component",
        json!({
            "kind": "Component",
            "metadata": {"name": "core/compute/x", "labels": {"component.aggrega.ai/category": "gateway"}}
        }),
        None,
        None,
        "aggrega-hub/aggrega-catalog/component/core/datastore/x/x.yaml".to_string(),
    );
    assert_eq!(category_vs_directory::classify(&input).len(), 1);
}
