// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//! Properties of the four exports' bodies over generated payloads.
//!
//! A verdict export yields a verdict and nothing else, the same input yields the
//! same bytes however many times and after whatever other input it is evaluated,
//! and no byte sequence a host could hand over makes a body panic. Payloads are
//! built from the generated wire types and encoded by the generated codec, the
//! codec the host's own encoder agrees with byte for byte, so each body reads what
//! a dispatch hands it.

use super::*;
use aggrega_pdk_rust::{SEVERITY_HALT, SEVERITY_INFO, SEVERITY_WARN};
use proptest::prelude::*;
use serde_json::{json, Value};

/// Every property draws this many cases.
const CASES: u32 = 64;

fn config() -> ProptestConfig {
    ProptestConfig {
        failure_persistence: None,
        ..ProptestConfig::with_cases(CASES)
    }
}

/// A short word from a small alphabet that includes the path separator, the
/// escape character of a JSON pointer, and non-ASCII letters. It holds no quote or
/// backslash, so it sits inside a quoted expression literal as it is.
fn word() -> BoxedStrategy<String> {
    prop::string::string_regex("[a-d/~éß日._-]{1,5}")
        .expect("the pattern is valid")
        .boxed()
}

/// A plain identifier, for a field read through `.`.
fn ident() -> BoxedStrategy<String> {
    prop::string::string_regex("[a-d]{1,3}")
        .expect("the pattern is valid")
        .boxed()
}

fn raw(value: &Value) -> Box<serde_json::value::RawValue> {
    serde_json::value::to_raw_value(value).expect("a value is raw JSON")
}

/// Joins boolean atoms with `&&`, `||` and `!` to a small depth.
fn combine(atom: BoxedStrategy<String>) -> BoxedStrategy<String> {
    atom.prop_recursive(2, 8, 2, |inner| {
        prop_oneof![
            (inner.clone(), inner.clone()).prop_map(|(a, b)| format!("({a}) && ({b})")),
            (inner.clone(), inner.clone()).prop_map(|(a, b)| format!("({a}) || ({b})")),
            inner.prop_map(|a| format!("!({a})")),
        ]
    })
    .boxed()
}

/// Boolean atoms over the build graph a verdict export reads.
fn graph_condition() -> BoxedStrategy<String> {
    combine(
        prop_oneof![
            (word(), word(), word()).prop_map(|(n, k, v)| format!(
                r#"input.graph.spec.nodes["{n}"].labels["{k}"] == "{v}""#
            )),
            (word(), word()).prop_map(|(n, k)| format!(
                r#""{k}" in input.graph.spec.nodes["{n}"].labels"#
            )),
            ident().prop_map(|f| format!("has(input.settings.{f})")),
            (0u8..4).prop_map(|n| format!("size(input.graph.spec.nodes) > {n}")),
            word().prop_map(|k| format!(
                r#"input.graph.spec.nodes.exists(n, input.graph.spec.nodes[n].labels.exists(l, l == "{k}"))"#
            )),
        ]
        .boxed(),
    )
}

/// Boolean atoms over the rendered files a render verdict export reads.
fn render_condition() -> BoxedStrategy<String> {
    combine(
        prop_oneof![
            word().prop_map(|p| format!(r#"input.artifacts.exists(a, a.path == "{p}")"#)),
            word().prop_map(|c| format!(r#"input.artifacts.exists(a, a.content.contains("{c}"))"#)),
            ident().prop_map(|f| format!("has(input.settings.{f})")),
            word().prop_map(|k| format!(r#""{k}" in input.settings"#)),
            (0u8..4).prop_map(|n| format!("size(input.artifacts) > {n}")),
        ]
        .boxed(),
    )
}

/// Boolean atoms over the node payload the label role reads.
fn label_condition() -> BoxedStrategy<String> {
    combine(
        prop_oneof![
            (word(), word(), word()).prop_map(|(n, k, v)| format!(
                r#"input.graph.nodes["{n}"].labels["{k}"] == "{v}""#
            )),
            (word(), word()).prop_map(|(n, k)| format!(
                r#""{k}" in input.graph.nodes["{n}"].labels"#
            )),
            ident().prop_map(|f| format!("has(input.settings.{f})")),
            (0u8..4).prop_map(|n| format!("size(input.graph.nodes) > {n}")),
        ]
        .boxed(),
    )
}

/// Boolean atoms over the targets the annotation role reads.
fn annotation_condition() -> BoxedStrategy<String> {
    combine(
        prop_oneof![
            word().prop_map(|n| format!(r#"input.targets.exists(t, t.component_name == "{n}")"#)),
            word().prop_map(|k| format!(r#""{k}" in input.binding_keys"#)),
            ident().prop_map(|f| format!("has(input.settings.{f})")),
            (0u8..4).prop_map(|n| format!("size(input.targets) > {n}")),
        ]
        .boxed(),
    )
}

/// One policy file, as a path and its text: an expression in a `.cel` file or a
/// rules document in a `.yaml` file. `decision` renders what a reached rule reports
/// for the key it names, as text (verdict roles) or a mapping (transform roles).
fn policy_file(
    condition: BoxedStrategy<String>,
    keys: &'static [&'static str],
    decision: BoxedStrategy<Value>,
) -> BoxedStrategy<(String, String)> {
    let rule = (condition, prop::sample::select(keys), decision);
    prop::collection::vec(rule, 1..3)
        .prop_flat_map(|rules| {
            any::<bool>().prop_map(move |as_expression| {
                if as_expression {
                    let mut fields = Vec::new();
                    for (condition, key, report) in &rules {
                        fields.push(format!("{:?}: ({condition}) ? [{report}] : []", key));
                    }
                    // The rules may repeat a key; an expression names each once, so the
                    // last one written is the one that stands.
                    let mut seen: Vec<&str> = Vec::new();
                    let mut kept = Vec::new();
                    for (index, (_, key, _)) in rules.iter().enumerate().rev() {
                        if !seen.contains(key) {
                            seen.push(key);
                            kept.push(fields[index].clone());
                        }
                    }
                    ("policy.cel".to_string(), format!("{{{}}}", kept.join(", ")))
                } else {
                    let document: Vec<Value> = rules
                        .iter()
                        .map(|(condition, key, report)| {
                            json!({"key": key, "expression": condition, "message": report})
                        })
                        .collect();
                    (
                        "policy.yaml".to_string(),
                        serde_json::to_string(&document).expect("a rules document encodes"),
                    )
                }
            })
        })
        .boxed()
}

/// A verdict policy: its decisions are messages.
fn verdict_policy(condition: BoxedStrategy<String>) -> BoxedStrategy<(String, String)> {
    // The CEL form writes the report as an expression, so a text report is a quoted
    // literal there and a bare string in the rules document; `Value::String`'s
    // `Display` is that quoted literal in both.
    policy_file(condition, &["deny", "warn", "audit", "blocked"], word().prop_map(Value::String).boxed())
}

/// A label policy: its decisions are label changes.
fn label_policy() -> BoxedStrategy<(String, String)> {
    policy_file(
        label_condition(),
        &["labels"],
        (word(), word(), word())
            .prop_map(|(n, k, v)| json!({"node": n, "key": k, "value": v}))
            .boxed(),
    )
}

/// An annotation policy: its decisions are annotation injections.
fn annotation_policy() -> BoxedStrategy<(String, String)> {
    policy_file(
        annotation_condition(),
        &["annotations"],
        (word(), word(), word())
            .prop_map(|(c, k, v)| {
                json!({
                    "boundary_path": "main",
                    "component_name": c,
                    "annotation_key": k,
                    "annotation_value": v,
                })
            })
            .boxed(),
    )
}

/// The settings an attachment may carry: none, a translation of the decision keys,
/// a malformed translation, or thresholds read as `input.settings.<name>`.
fn settings() -> BoxedStrategy<Option<Value>> {
    prop_oneof![
        Just(None),
        prop::sample::select(&["halt", "warn", "info"][..]).prop_map(|severity| Some(json!({
            "translation": [{"key": "blocked", "severity": severity}],
        }))),
        word().prop_map(|severity| Some(json!({"translation": [{"key": "deny", "severity": severity}]}))),
        (ident(), 0u8..5, word()).prop_map(|(name, n, w)| Some(json!({name: n, "label": w}))),
    ]
    .boxed()
}

/// A node name with its labels.
type LabeledNode = (String, Vec<(String, String)>);

/// Node names with a few labels each.
fn nodes() -> BoxedStrategy<Vec<LabeledNode>> {
    prop::collection::vec((word(), prop::collection::vec((word(), word()), 0..3)), 0..4).boxed()
}

/// A graph-facet payload as the host encodes it.
fn graph_payload() -> BoxedStrategy<Vec<u8>> {
    (
        nodes(),
        prop::collection::vec((word(), word()), 0..3),
        verdict_policy(graph_condition()),
        settings(),
    )
        .prop_map(|(nodes, edges, (path, content), settings)| {
            let mut graph = aggrega_abi::IRGraph::default();
            for (name, labels) in nodes {
                let mut node = aggrega_abi::IRNode::default();
                for (key, value) in labels {
                    node.labels.insert(key, value);
                }
                graph.spec.nodes.insert(name, node);
            }
            for (source, target) in edges {
                graph.spec.edges.push(aggrega_abi::IREdge {
                    source,
                    target,
                    ..Default::default()
                });
            }
            PolicyInput {
                graph,
                precalculated_paths: Vec::new(),
                sources: vec![aggrega_abi::PolicySource { path, content }],
                settings: settings.as_ref().map(raw),
            }
            .encode_cbor()
            .expect("the payload encodes")
        })
        .boxed()
}

/// A render-facet payload as the host encodes it.
fn rendered_payload() -> BoxedStrategy<Vec<u8>> {
    let artifact = (
        word(),
        word(),
        prop::option::of(word()),
        prop::sample::select(&["", "yaml", "json"][..]),
    )
        .prop_map(|(path, content, tree, format)| aggrega_abi::RenderedArtifact {
            path,
            content,
            tree: tree.map(|t| raw(&json!({"kind": t}))),
            format: format.to_string(),
        });
    (
        prop::collection::vec(artifact, 0..4),
        verdict_policy(render_condition()),
        settings(),
    )
        .prop_map(|(artifacts, (path, content), settings)| {
            RenderPolicyInput {
                artifacts,
                sources: vec![aggrega_abi::PolicySource { path, content }],
                settings: settings.as_ref().map(raw),
            }
            .encode_cbor()
            .expect("the payload encodes")
        })
        .boxed()
}

/// A label-role payload as the host encodes it.
fn label_payload() -> BoxedStrategy<Vec<u8>> {
    (nodes(), label_policy(), settings())
        .prop_map(|(nodes, (path, content), settings)| {
            let mut input = MutatorInput::default();
            for (name, labels) in nodes {
                let mut node = aggrega_abi::MutatorNode::default();
                for (key, value) in labels {
                    node.labels.insert(key, value);
                }
                input.graph.nodes.insert(name, node);
            }
            input.sources.push(aggrega_abi::MutatorSource { path, content });
            input.settings = settings.as_ref().map(raw);
            input.encode_cbor().expect("the payload encodes")
        })
        .boxed()
}

/// An annotation-role payload as the host encodes it.
fn annotation_payload() -> BoxedStrategy<Vec<u8>> {
    (
        prop::collection::vec(word(), 0..3),
        prop::collection::vec(word(), 0..3),
        annotation_policy(),
        settings(),
    )
        .prop_map(|(components, binding_keys, (path, content), settings)| {
            let mut input = AnnotationTransformInput {
                binding_keys,
                ..Default::default()
            };
            for component_name in components {
                input.targets.push(aggrega_abi::AnnotationTarget {
                    boundary_path: "main".to_string(),
                    component_name,
                    ..Default::default()
                });
            }
            input.sources.push(aggrega_abi::AnnotationSource { path, content });
            input.settings = settings.as_ref().map(raw);
            input.encode_cbor().expect("the payload encodes")
        })
        .boxed()
}

/// What a body returns once encoded the way its export encodes it: the bytes, or
/// the failure's text. Two evaluations of one input agree on both.
type Encoded = Result<Vec<u8>, String>;

fn encode<T>(
    result: anyhow::Result<T>,
    encode: impl FnOnce(&T) -> Result<Vec<u8>, aggrega_abi::cbor_gen::CborError>,
) -> Encoded {
    let value = result.map_err(|err| format!("{err:#}"))?;
    encode(&value).map_err(|err| err.to_string())
}

fn run_graph_verdict(raw: &[u8]) -> Encoded {
    encode(graph_verdict(raw), PolicyOutput::encode_cbor)
}

fn run_rendered_verdict(raw: &[u8]) -> Encoded {
    encode(rendered_verdict(raw), PolicyOutput::encode_cbor)
}

fn run_label_changes(raw: &[u8]) -> Encoded {
    encode(label_changes(raw), MutatorOutput::encode_cbor)
}

fn run_annotation_injections(raw: &[u8]) -> Encoded {
    encode(annotation_injections(raw), AnnotationTransformOutput::encode_cbor)
}

/// Asserts that a verdict's bytes are a verdict and nothing else: decoding skips a
/// field the shape does not declare, so a verdict that carried one would not
/// re-encode to the same bytes, and every severity is one of the shared three.
fn assert_only_a_verdict(bytes: &[u8]) {
    let decoded = PolicyOutput::decode_cbor(bytes).expect("a verdict decodes");
    assert_eq!(
        decoded.encode_cbor().expect("a verdict encodes"),
        bytes,
        "the output carries a field the verdict shape does not declare"
    );
    for diagnostic in &decoded.results {
        assert!(
            [SEVERITY_HALT, SEVERITY_WARN, SEVERITY_INFO].contains(&diagnostic.severity.as_str()),
            "severity {:?} is outside the shared set",
            diagnostic.severity
        );
    }
}

/// Asserts equal bytes twice and again after an unrelated input.
fn assert_repeatable(run: fn(&[u8]) -> Encoded, payload: &[u8], unrelated: &[u8]) {
    let first = run(payload);
    assert_eq!(first, run(payload), "a second evaluation differs");
    let _ = run(unrelated);
    assert_eq!(first, run(payload), "an evaluation after unrelated input differs");
}

/// Mutates a payload: overwrites bytes, then optionally truncates.
fn damage(mut bytes: Vec<u8>, edits: &[(usize, u8)], cut: Option<usize>) -> Vec<u8> {
    if !bytes.is_empty() {
        for (at, value) in edits {
            let at = at % bytes.len();
            bytes[at] = *value;
        }
        if let Some(cut) = cut {
            bytes.truncate(cut % (bytes.len() + 1));
        }
    }
    bytes
}

fn valid_payload_for(which: u8) -> BoxedStrategy<Vec<u8>> {
    match which % 4 {
        0 => graph_payload(),
        1 => rendered_payload(),
        2 => label_payload(),
        _ => annotation_payload(),
    }
}

proptest! {
    #![proptest_config(config())]

    #[test]
    fn verdict_exports_yield_only_verdicts(graph in graph_payload(), rendered in rendered_payload()) {
        if let Ok(bytes) = run_graph_verdict(&graph) {
            assert_only_a_verdict(&bytes);
        }
        if let Ok(bytes) = run_rendered_verdict(&rendered) {
            assert_only_a_verdict(&bytes);
        }
    }

    #[test]
    fn identical_input_identical_output(
        graph in graph_payload(),
        rendered in rendered_payload(),
        labels in label_payload(),
        annotations in annotation_payload(),
    ) {
        assert_repeatable(run_graph_verdict, &graph, &rendered);
        assert_repeatable(run_rendered_verdict, &rendered, &graph);
        assert_repeatable(run_label_changes, &labels, &annotations);
        assert_repeatable(run_annotation_injections, &annotations, &labels);
    }

    #[test]
    fn no_panic_on_generated_input(
        arbitrary in prop::collection::vec(any::<u8>(), 0..256),
        edits in prop::collection::vec((any::<usize>(), any::<u8>()), 0..4),
        cut in prop::option::of(any::<usize>()),
        valid in (0u8..4).prop_flat_map(valid_payload_for),
    ) {
        let damaged = damage(valid, &edits, cut);
        for payload in [&arbitrary, &damaged] {
            let _ = run_graph_verdict(payload);
            let _ = run_rendered_verdict(payload);
            let _ = run_label_changes(payload);
            let _ = run_annotation_injections(payload);
        }
    }
}
