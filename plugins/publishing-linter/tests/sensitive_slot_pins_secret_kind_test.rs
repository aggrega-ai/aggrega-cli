// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//! Unit tests for the sensitive-slot-pins-secret-kind rule.
//!
//! The rule is the mirror of secret-slot-declares-sensitive: that one reads
//! a slot whose selector pins the secret kind and declares no marker, this
//! one reads a slot that declares the marker and whose selector does not pin
//! the secret kind. Every firing case is paired with the silent case that
//! makes it meaningful.
//!
//! Coverage:
//!  - A marked slot with no selector, and with a selector pinning another
//!    kind or pinning nothing, fires.
//!  - A marked slot whose selector pins the secret kind, in every form the
//!    sibling rule recognises, is silent.
//!  - An unmarked slot is silent whatever its selector says.
//!  - Both places a slot is declared, a socket's slot naming its socket.
//!  - The finding is advisory.

mod common;

use publishing_linter::rules::secret_slot_declares_sensitive as sibling;
use publishing_linter::rules::sensitive_slot_pins_secret_kind as rule;
use serde_json::{json, Value};

fn run(kind: &str, spec: Value) -> Vec<String> {
    let entity = json!({
        "apiVersion": "aggrega.ai/v1beta1",
        "kind": kind,
        "metadata": {"name": "core/datastore/example", "version": "1.0.0"},
        "spec": spec,
    });
    let input = common::fixture(kind, entity, None, None, None);
    rule::classify(&input)
        .into_iter()
        .map(|f| {
            assert_eq!(f.rule_id, "sensitive-slot-pins-secret-kind");
            assert_eq!(
                f.severity, "warn",
                "the rule is advisory; a non-warn severity would halt a pre-publish run"
            );
            f.message
        })
        .collect()
}

fn own(slots: Value) -> Vec<String> {
    run("Component", json!({ "featuresSchema": slots }))
}

fn socket(slots: Value) -> Vec<String> {
    run(
        "Component",
        json!({"usesSchema": {"models": {
            "selector": "component.aggrega.ai/category=ai-model",
            "featuresSchema": slots,
        }}}),
    )
}

#[test]
fn a_marked_slot_without_a_selector_fires() {
    let findings = own(json!({"credentials": {"sensitive": true, "inject": ["env"]}}));
    assert_eq!(findings.len(), 1, "got {findings:?}");
    assert!(findings[0].contains("\"credentials\""), "got {findings:?}");
    assert!(
        findings[0].contains("declares sensitive: true"),
        "got {findings:?}"
    );
}

#[test]
fn a_marked_slot_whose_selector_does_not_pin_the_secret_kind_fires() {
    for selector in [
        "feature.aggrega.ai/kind=tls",
        "feature.aggrega.ai/kind!=secret",
        "feature.aggrega.ai/kind in (secret,tls)",
        "feature.aggrega.ai/kind",
        "feature.aggrega.ai/scope=team",
        "",
    ] {
        let findings = own(json!({"credentials": {"selector": selector, "sensitive": true}}));
        assert_eq!(
            findings.len(),
            1,
            "selector {selector:?} does not pin the secret kind; got {findings:?}"
        );
    }
}

#[test]
fn a_marked_slot_pinned_to_the_secret_kind_is_silent() {
    for selector in [
        "feature.aggrega.ai/kind=secret",
        "feature.aggrega.ai/kind in (secret)",
        "feature.aggrega.ai/kind=secret,feature.aggrega.ai/scope=team",
    ] {
        let findings = own(json!({"credentials": {"selector": selector, "sensitive": true}}));
        assert!(
            findings.is_empty(),
            "selector {selector:?}: got {findings:?}"
        );
    }
}

#[test]
fn an_unmarked_slot_is_silent_whatever_its_selector() {
    for marker in [json!(false), json!("true"), json!(1), Value::Null] {
        let findings = own(
            json!({"credentials": {"selector": "feature.aggrega.ai/kind=tls", "sensitive": marker}}),
        );
        assert!(findings.is_empty(), "marker {marker:?}: got {findings:?}");
    }
    assert!(own(json!({"credentials": {"inject": ["env"]}})).is_empty());
    assert!(own(json!({"credentials": {"selector": "feature.aggrega.ai/kind=tls"}})).is_empty());
}

#[test]
fn a_non_string_selector_on_a_marked_slot_fires() {
    let findings = own(
        json!({"credentials": {"selector": ["feature.aggrega.ai/kind=secret"], "sensitive": true}}),
    );
    assert_eq!(findings.len(), 1, "got {findings:?}");
}

#[test]
fn a_socket_slot_is_judged_the_same_and_names_its_socket() {
    let findings = socket(json!({"credential": {"sensitive": true}}));
    assert_eq!(findings.len(), 1, "got {findings:?}");
    assert!(
        findings[0].contains("\"credential\"") && findings[0].contains("socket \"models\""),
        "got {findings:?}"
    );
    assert!(socket(
        json!({"credential": {"selector": "feature.aggrega.ai/kind=secret", "sensitive": true}})
    )
    .is_empty());
    assert!(socket(json!({"credential": {"selector": "feature.aggrega.ai/kind=tls"}})).is_empty());
}

#[test]
fn the_entitys_own_slots_come_before_each_sockets_in_socket_order() {
    let findings = run(
        "Component",
        json!({
            "featuresSchema": {"own": {"sensitive": true}},
            "usesSchema": {
                "zeta": {"featuresSchema": {"credential": {"sensitive": true}}},
                "alpha": {"featuresSchema": {
                    "credential": {"sensitive": true},
                    "pinned": {"selector": "feature.aggrega.ai/kind=secret", "sensitive": true},
                }},
            }
        }),
    );
    assert_eq!(findings.len(), 3, "got {findings:?}");
    assert!(findings[0].contains("\"own\"") && !findings[0].contains("socket"));
    assert!(findings[1].contains("socket \"alpha\""));
    assert!(findings[2].contains("socket \"zeta\""));
}

#[test]
fn a_feature_is_read_for_its_own_block_and_not_its_socket() {
    let findings = run(
        "Feature",
        json!({
            "featuresSchema": {"own": {"sensitive": true}},
            "usesSchema": {"models": {"featuresSchema": {"credential": {"sensitive": true}}}},
        }),
    );
    assert_eq!(findings.len(), 1, "got {findings:?}");
    assert!(findings[0].contains("\"own\"") && !findings[0].contains("socket"));
}

#[test]
fn other_entity_kinds_and_absent_blocks_are_silent() {
    for kind in [
        "Recipe",
        "FeatureRecipe",
        "Aggregate",
        "Plugin",
        "SchemaLibrary",
    ] {
        assert!(
            run(kind, json!({"featuresSchema": {"a": {"sensitive": true}}})).is_empty(),
            "{kind}"
        );
    }
    assert!(run("Component", json!({"schema": {"values": {}}})).is_empty());
    assert!(run("Component", json!({"featuresSchema": []})).is_empty());
    assert!(run(
        "Component",
        json!({"usesSchema": {"m": {"featuresSchema": "x"}}})
    )
    .is_empty());
}

#[test]
fn the_pin_reading_is_the_sibling_rules_own() {
    // The two rules share one reading of a selector: a slot the sibling rule
    // would flag for lacking the marker is exactly a slot this rule does not
    // flag once it carries it.
    for selector in [
        "feature.aggrega.ai/kind=secret",
        "feature.aggrega.ai/kind=tls",
    ] {
        let marked = own(json!({"c": {"selector": selector, "sensitive": true}}));
        let sibling_flags_unmarked = sibling::selector_pins_secret_kind(selector);
        assert_eq!(
            marked.is_empty(),
            sibling_flags_unmarked,
            "selector {selector:?}"
        );
    }
}
