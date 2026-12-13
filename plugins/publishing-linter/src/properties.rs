// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//! Property tests for the linter's evaluation entry point, [`crate::lint`]:
//! over generated entity documents, linting is repeatable, never panics, and
//! returns only findings in the declared result shape.
//!
//! Documents start from the shapes the catalog fixtures hold (a Component with
//! a name, labels and a values schema; a Recipe with provides; a Feature with
//! a slot schema; a SchemaLibrary; an Aggregate and a Release) and mutate their
//! names, annotations, provides keys and sensitivity markings over a stress
//! alphabet of the empty string, `/`, `~`, `.` and non-ASCII text. Every rule
//! the dispatch table names is drawn, as is an id it does not name.

use aggrega_pdk_rust::{LinterInput, LinterOutput, Policies};
use proptest::prelude::*;
use serde_json::value::to_raw_value;
use serde_json::{json, Map, Value};
use std::panic::{catch_unwind, AssertUnwindSafe};

use crate::lint;

/// Every rule id the dispatch table recognises, plus one it does not.
const RULE_IDS: &[&str] = &[
    "schema-evolution",
    "annotation-prefix",
    "name-shape",
    "dynamic-refs",
    "id-overrides",
    "category-matches-directory",
    "name-matches-directory",
    "x-aggrega-discouragement",
    "plugin-default-limits",
    "sensitive-slot-pins-secret-kind",
    "secret-slot-declares-sensitive",
    "provides-declared-by-component",
    "metrics-credential-annotation-matches-provides",
    "connection-credential-matches-target-key",
    "no-such-rule",
];

const KINDS: &[&str] = &[
    "Component",
    "Recipe",
    "Feature",
    "FeatureRecipe",
    "SchemaLibrary",
    "Aggregate",
    "Release",
    "Manifest",
    "Plugin",
];

/// The closed severity set every emitter shares.
const SEVERITIES: &[&str] = &["halt", "warn", "info"];

/// 64 cases per property, with no failure-persistence file written beside the
/// sources: a failure prints its minimal input and seed instead.
fn cases() -> ProptestConfig {
    ProptestConfig {
        failure_persistence: None,
        ..ProptestConfig::with_cases(64)
    }
}

/// A string over the stress alphabet: pieces that sit on the boundaries of
/// path, pointer and prefix handling.
fn stress() -> BoxedStrategy<String> {
    let piece = prop_oneof![
        Just(String::new()),
        Just("/".to_string()),
        Just("~".to_string()),
        Just(".".to_string()),
        Just("~0".to_string()),
        Just("~1".to_string()),
        Just("core".to_string()),
        Just("compute".to_string()),
        Just("aggrega.ai/".to_string()),
        Just("feature.aggrega.ai/kind".to_string()),
        Just("component.aggrega.ai/category".to_string()),
        Just("x-aggrega-selector".to_string()),
        Just("$id".to_string()),
        Just("\u{e9}".to_string()),
        Just("\u{540d}\u{524d}".to_string()),
        Just("\u{1f600}".to_string()),
        "[a-z0-9-]{0,6}",
    ];
    prop::collection::vec(piece, 0..5).prop_map(|p| p.concat()).boxed()
}

/// A scalar or small nested JSON value, for places the rules read a value they
/// may not expect.
fn json_value() -> BoxedStrategy<Value> {
    let leaf = prop_oneof![
        Just(Value::Null),
        any::<bool>().prop_map(Value::Bool),
        any::<i64>().prop_map(|n| json!(n)),
        stress().prop_map(Value::String),
    ];
    leaf.prop_recursive(3, 24, 4, |inner| {
        prop_oneof![
            prop::collection::vec(inner.clone(), 0..4).prop_map(Value::Array),
            prop::collection::vec((stress(), inner), 0..4)
                .prop_map(|kv| Value::Object(kv.into_iter().collect::<Map<_, _>>())),
        ]
    })
    .boxed()
}

/// A string map, mutated: annotations, labels and provides bags.
fn string_map() -> BoxedStrategy<Value> {
    prop::collection::vec((stress(), prop_oneof![stress().prop_map(Value::String), json_value()]), 0..5)
        .prop_map(|kv| Value::Object(kv.into_iter().collect::<Map<_, _>>()))
        .boxed()
}

/// A schema pillar: a property bag in which a property may be marked
/// sensitive, carries a stress-named `$id` or a selector extension, or is an
/// arbitrary value.
fn schema_pillar() -> BoxedStrategy<Value> {
    let prop_schema = prop_oneof![
        Just(json!({"type": "string"})),
        Just(json!({"type": "string", "sensitive": true})),
        Just(json!({"type": "string", "sensitive": "true"})),
        Just(json!({"$id": "https://example.test/x", "type": "object"})),
        Just(json!({"$dynamicRef": "#meta"})),
        Just(json!({"x-aggrega-selector": "feature.aggrega.ai/kind=secret"})),
        json_value(),
    ];
    prop::collection::vec((stress(), prop_schema), 0..4).prop_map(|kv| {
        json!({
            "type": "object",
            "properties": Value::Object(kv.into_iter().collect::<Map<_, _>>()),
        })
    })
    .boxed()
}

/// A Feature attachment slot, with a selector and a sensitivity marking.
fn slot() -> BoxedStrategy<Value> {
    (
        prop_oneof![
            Just("feature.aggrega.ai/kind=secret".to_string()),
            Just("feature.aggrega.ai/kind in (secret)".to_string()),
            Just("feature.aggrega.ai/kind!=secret".to_string()),
            stress(),
        ],
        prop::option::of(any::<bool>()),
        prop::collection::vec(stress(), 0..3),
    )
        .prop_map(|(selector, sensitive, inject)| {
            let mut slot = json!({"credentials": {"selector": selector, "inject": inject}});
            if let Some(s) = sensitive {
                slot["credentials"]["sensitive"] = json!(s);
            }
            slot
        })
        .boxed()
}

/// One entity document of the given kind, built from the fixtures' shape.
fn entity(kind: &'static str) -> BoxedStrategy<Value> {
    (
        stress(),
        string_map(),
        string_map(),
        string_map(),
        schema_pillar(),
        schema_pillar(),
        slot(),
        prop::option::of(stress()),
    )
        .prop_map(
            move |(name, annotations, labels, provides, values, provided, slot, implements)| {
                let mut spec = json!({
                    "schema": {"values": values, "provides": provided},
                    "provides": provides,
                    "featuresSchema": {"credentials": slot},
                    "components": {"api": {"type": "core/compute/api-server"}},
                    "schemas": {"main": {"$id": "x", "$dynamicRef": "#a"}},
                });
                if let Some(i) = implements {
                    spec["implements"] = json!(i);
                }
                json!({
                    "apiVersion": "aggrega.ai/v1beta1",
                    "kind": kind,
                    "metadata": {
                        "name": name,
                        "labels": labels,
                        "annotations": annotations,
                        "version": "1.0.0",
                    },
                    "spec": spec,
                })
            },
        )
        .boxed()
}

fn any_entity() -> BoxedStrategy<(&'static str, Value)> {
    prop::sample::select(KINDS)
        .prop_flat_map(|k| entity(k).prop_map(move |e| (k, e)))
        .boxed()
}

fn policies() -> BoxedStrategy<Policies> {
    prop::collection::vec(any::<bool>(), 8).prop_map(|b| Policies {
        allow_dynamic_refs: b[0],
        allow_id_overrides: b[1],
        allow_direct_x_aggrega_extensions: b[2],
        allow_aggrega_ai_prefix: b[3],
        allow_nonstandard_names: b[4],
        allow_category_mismatches: b[5],
        allow_undeclared_recipe_provides: b[6],
        allow_connection_credential_mismatches: b[7],
    })
    .boxed()
}

/// A whole linter input: a rule, an entity kind and document, optionally a
/// previous version, an implemented Component, a Release with its Components,
/// a source path and the workspace policies.
fn linter_input() -> BoxedStrategy<LinterInput> {
    (
        prop::sample::select(RULE_IDS),
        any_entity(),
        prop::option::of(any_entity()),
        prop::option::of(any_entity()),
        prop::option::of(entity("Release")),
        prop::collection::vec((stress(), entity("Component")), 0..3),
        stress(),
        policies(),
    )
        .prop_map(
            |(rule, (kind, proposed), previous, implemented, release, components, path, policies)| {
                let raw = |v: &Value| to_raw_value(v).expect("a generated value encodes");
                let mut input = LinterInput {
                    rule_id: rule.to_string(),
                    entity_kind: kind.to_string(),
                    proposed: raw(&proposed),
                    previous: previous.map(|(_, v)| raw(&v)),
                    implemented_component: implemented.map(|(_, v)| raw(&v)),
                    release: release.as_ref().map(raw),
                    source_path: path,
                    policies,
                    components: Default::default(),
                };
                for (name, component) in components {
                    input.components.insert(name, raw(&component));
                }
                input
            },
        )
        .boxed()
}

/// The wire bytes of a generated input.
fn wire() -> BoxedStrategy<Vec<u8>> {
    linter_input()
        .prop_map(|i| i.encode_cbor().expect("a generated input encodes"))
        .boxed()
}

/// Wire bytes cut or flipped at a drawn point, and arbitrary bytes: the
/// malformed inputs a host can never send but a guest must still survive.
fn damaged_wire() -> BoxedStrategy<Vec<u8>> {
    prop_oneof![
        prop::collection::vec(any::<u8>(), 0..64),
        (wire(), any::<prop::sample::Index>()).prop_map(|(mut b, at)| {
            if !b.is_empty() {
                let at = at.index(b.len());
                b.truncate(at);
            }
            b
        }),
        (wire(), any::<prop::sample::Index>(), any::<u8>()).prop_map(|(mut b, at, x)| {
            if !b.is_empty() {
                let at = at.index(b.len());
                b[at] ^= x | 1;
            }
            b
        }),
    ]
    .boxed()
}

proptest! {
    #![proptest_config(cases())]

    /// The evaluation returns an error, or bytes that decode as a
    /// `LinterOutput` and re-encode to the same bytes, carry no failure
    /// message, and hold only findings with a severity from the shared set and
    /// a rule id.
    #[test]
    fn lint_output_is_findings_only(bytes in prop_oneof![wire(), damaged_wire()]) {
        if let Ok(out) = lint(&bytes) {
            let decoded = LinterOutput::decode_cbor(&out)
                .map_err(|e| TestCaseError::fail(format!("output does not decode: {e}")))?;
            prop_assert_eq!(decoded.encode_cbor().expect("re-encodes"), out);
            prop_assert!(decoded.error.is_empty(), "error set: {}", decoded.error);
            for f in &decoded.findings {
                prop_assert!(SEVERITIES.contains(&f.severity.as_str()), "severity {:?}", f.severity);
                prop_assert!(!f.rule_id.is_empty(), "finding without a rule id: {:?}", f.message);
                prop_assert!(!f.message.is_empty(), "finding without a message from {}", f.rule_id);
            }
        }
    }

    /// The same bytes give the same result twice, and again after the
    /// evaluation has run on a different input: the same bytes, or the same
    /// error text.
    #[test]
    fn identical_input_identical_output(
        bytes in prop_oneof![wire(), damaged_wire()],
        unrelated in prop_oneof![wire(), damaged_wire()],
    ) {
        let first = lint(&bytes).map_err(|e| e.to_string());
        let second = lint(&bytes).map_err(|e| e.to_string());
        prop_assert_eq!(&first, &second);
        let _ = lint(&unrelated);
        let third = lint(&bytes).map_err(|e| e.to_string());
        prop_assert_eq!(first, third);
    }

    /// No generated or damaged input panics the evaluation.
    #[test]
    fn no_panic_on_generated_input(bytes in prop_oneof![wire(), damaged_wire()]) {
        let ran = catch_unwind(AssertUnwindSafe(|| {
            let _ = lint(&bytes);
        }));
        prop_assert!(ran.is_ok(), "lint panicked");
    }
}
