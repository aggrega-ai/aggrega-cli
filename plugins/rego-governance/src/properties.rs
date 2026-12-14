// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//! Properties of the four evaluating functions behind the plugin's exports,
//! checked over generated payloads, Rego documents, bundles and settings.
//!
//! Three things hold for every input the generators reach:
//!
//! - a verdict export reports a verdict and nothing else: the output encodes to
//!   exactly the declared verdict shape, with no field that shape does not
//!   declare;
//! - the same input gives the same bytes, again after an unrelated input has
//!   run in between, so nothing carries over from one evaluation to the next;
//! - arbitrary bytes, and a valid payload with one byte damaged, end in a result
//!   or an error and never in a panic.

use super::*;
use crate::bundle::encoded_archive;
use crate::tests::{artifact, raw_settings, source};
use aggrega_abi::{
    AnnotationTarget, CompilationContext, IREdge, IRNode, MutatorGraph, MutatorNode, OrderedMap,
};
use proptest::prelude::*;

/// The fields `Diagnostic` declares. A verdict carries these and no others.
const DIAGNOSTIC_FIELDS: &[&str] = &[
    "severity",
    "message",
    "code",
    "rule_id",
    "classification",
    "source_ref",
    "location",
    "suggest",
];

/// The fields `PolicyOutput` declares.
const VERDICT_FIELDS: &[&str] = &["results", "error"];

/// A short name drawn from a small alphabet that includes the two characters a
/// label path escapes (`/` and `~`) and non-ASCII letters, so the escaping and
/// the string handling are both reached.
fn name() -> impl Strategy<Value = String> {
    "[abc/~éλ日]{1,4}"
}

/// A Rego string literal for `text`. JSON string syntax is valid Rego, so the
/// literal is produced by the JSON writer rather than by hand.
fn literal(text: &str) -> String {
    serde_json::to_string(text).expect("a string always serialises")
}

/// One condition in a rule body, over whichever input document the facet reads.
#[derive(Debug, Clone)]
enum Cond {
    /// `<root>[node].labels[key] == value`
    LabelEq(String, String, String),
    /// `<root>[node].labels[key]` holds some value
    Has(String, String),
    /// `value in {a, b}` for a drawn element
    Member(String, Vec<String>),
    /// `some node in <root>` and a label comparison on it
    SomeNode(String, String),
    /// `count(<root>) > n`
    Count(u8),
    /// `not <root>[node]`
    Absent(String),
}

fn cond() -> impl Strategy<Value = Cond> {
    prop_oneof![
        (name(), name(), name()).prop_map(|(n, k, v)| Cond::LabelEq(n, k, v)),
        (name(), name()).prop_map(|(n, k)| Cond::Has(n, k)),
        (name(), prop::collection::vec(name(), 0..4)).prop_map(|(v, s)| Cond::Member(v, s)),
        (name(), name()).prop_map(|(k, v)| Cond::SomeNode(k, v)),
        (0u8..4).prop_map(Cond::Count),
        name().prop_map(Cond::Absent),
    ]
}

/// Renders a condition against the graph facet's nodes.
fn graph_cond(c: &Cond) -> String {
    let nodes = "input.graph.spec.nodes";
    match c {
        Cond::LabelEq(n, k, v) => {
            format!(
                "{nodes}[{}].labels[{}] == {}",
                literal(n),
                literal(k),
                literal(v)
            )
        }
        Cond::Has(n, k) => format!("{nodes}[{}].labels[{}]", literal(n), literal(k)),
        Cond::Member(v, set) => {
            let items: Vec<String> = set.iter().map(|s| literal(s)).collect();
            format!("{} in {{{}}}", literal(v), items.join(", "))
        }
        Cond::SomeNode(k, v) => {
            format!(
                "some n in {nodes}; n.labels[{}] == {}",
                literal(k),
                literal(v)
            )
        }
        Cond::Count(n) => format!("count({nodes}) > {n}"),
        Cond::Absent(n) => format!("not {nodes}[{}]", literal(n)),
    }
}

/// Renders a condition against the rendered-output facet's artifacts.
fn render_cond(c: &Cond) -> String {
    let artifacts = "input.artifacts";
    match c {
        Cond::LabelEq(n, k, v) => format!(
            "some a in {artifacts}; a.path == {}; a.documents[_][{}] == {}",
            literal(n),
            literal(k),
            literal(v)
        ),
        Cond::Has(n, k) => {
            format!(
                "some a in {artifacts}; a.path == {}; a.documents[_][{}]",
                literal(n),
                literal(k)
            )
        }
        Cond::Member(v, set) => {
            let items: Vec<String> = set.iter().map(|s| literal(s)).collect();
            format!("{} in {{{}}}", literal(v), items.join(", "))
        }
        Cond::SomeNode(k, v) => {
            format!(
                "some a in {artifacts}; a.documents[_][{}] == {}",
                literal(k),
                literal(v)
            )
        }
        Cond::Count(n) => format!("count({artifacts}) > {n}"),
        Cond::Absent(n) => format!("not {artifacts}[{}]", literal(n)),
    }
}

/// The decision keys a verdict policy collects under. `other` is a key the
/// default translation does not read.
fn verdict_key() -> impl Strategy<Value = &'static str> {
    prop_oneof![Just("deny"), Just("warn"), Just("audit"), Just("other")]
}

/// One rule over a condition renderer, in the current or the older syntax.
fn rule(
    key: &str,
    conds: &[Cond],
    message: &str,
    legacy: bool,
    render: fn(&Cond) -> String,
) -> String {
    let body: Vec<String> = conds.iter().map(|c| format!("    {}", render(c))).collect();
    let body = body.join("\n");
    if legacy {
        format!(
            "{key}[msg] {{\n{body}\n    msg := {}\n}}\n",
            literal(message)
        )
    } else {
        format!(
            "{key} contains msg if {{\n{body}\n    msg := {}\n}}\n",
            literal(message)
        )
    }
}

/// One Rego file: a package, optionally the current-syntax import, and some
/// rules. A file is entirely one syntax, so a mix does not reach the refusal of
/// an unimported current-syntax file on every draw.
fn rego_file(render: fn(&Cond) -> String) -> impl Strategy<Value = String> {
    (
        any::<bool>(),
        prop::collection::vec(
            (verdict_key(), prop::collection::vec(cond(), 1..3), name()),
            0..4,
        ),
    )
        .prop_map(move |(legacy, rules)| {
            let mut text = String::from("package gen\n\n");
            if !legacy {
                text.push_str("import rego.v1\n\n");
            }
            for (key, conds, message) in &rules {
                text.push_str(&rule(key, conds, message, legacy, render));
            }
            text
        })
}

/// Attached files: loose policy files, or one base64 archive as the bundle reader
/// takes it carrying a policy and a data document.
fn sources(render: fn(&Cond) -> String) -> impl Strategy<Value = Vec<aggrega_abi::PolicySource>> {
    prop_oneof![
        prop::collection::vec(rego_file(render), 0..3).prop_map(|files| {
            files
                .iter()
                .enumerate()
                .map(|(i, text)| source(&format!("p{i}.rego"), text))
                .collect()
        }),
        (rego_file(render), name(), name()).prop_map(|(policy, k, v)| {
            let data = serde_json::json!({ k: v }).to_string();
            let archive = encoded_archive(&[("p.rego", &policy), ("data.json", &data)]);
            vec![source("bundle.tar.gz.base64", &archive)]
        }),
    ]
}

/// Settings as an attachment carries them: none, a translation over the keys the
/// generated rules use, an unrelated object, or a malformed translation.
fn settings() -> impl Strategy<Value = Option<serde_json::Value>> {
    let severity = prop_oneof![Just("halt"), Just("warn"), Just("info")];
    prop_oneof![
        Just(None),
        prop::collection::vec((verdict_key(), severity), 0..3).prop_map(|rows| {
            let translation: Vec<serde_json::Value> = rows
                .into_iter()
                .map(|(key, severity)| serde_json::json!({ "key": key, "severity": severity }))
                .collect();
            Some(serde_json::json!({ "translation": translation }))
        }),
        (name(), any::<i32>()).prop_map(|(k, n)| Some(serde_json::json!({ k: n }))),
        Just(Some(serde_json::json!({ "translation": 5 }))),
    ]
}

/// A graph with generated nodes (names, components, labels) and edges.
fn graph() -> impl Strategy<Value = aggrega_abi::IRGraph> {
    let node = (
        name(),
        name(),
        prop::collection::vec((name(), name()), 0..3),
    );
    (
        prop::collection::vec(node, 0..4),
        prop::collection::vec((name(), name()), 0..3),
    )
        .prop_map(|(nodes, edges)| {
            let mut graph = aggrega_abi::IRGraph {
                api_version: "aggrega.ai/v1beta1".to_string(),
                kind: "IR".to_string(),
                ..Default::default()
            };
            for (id, component, labels) in nodes {
                let mut ir = IRNode {
                    component,
                    ..Default::default()
                };
                ir.resolved_version = "1.0.0".to_string();
                for (k, v) in labels {
                    ir.labels.insert(k, v);
                }
                graph.spec.nodes.insert(id, ir);
            }
            for (source, target) in edges {
                let mut edge = IREdge {
                    source,
                    ..Default::default()
                };
                edge.target = target;
                graph.spec.edges.push(edge);
            }
            graph
        })
}

/// A graph-facet payload, encoded as the host encodes it.
fn graph_payloads() -> impl Strategy<Value = Vec<u8>> {
    (graph(), sources(graph_cond), settings()).prop_map(|(graph, sources, settings)| {
        PolicyInput {
            graph,
            precalculated_paths: Vec::new(),
            sources,
            settings: settings.map(raw_settings),
        }
        .encode_cbor()
        .expect("the payload encodes")
    })
}

/// A rendered-output payload, encoded as the host encodes it.
fn rendered_payloads() -> impl Strategy<Value = Vec<u8>> {
    let drawn = (
        name(),
        "[a-z: \n/~éλ日-]{0,24}",
        prop_oneof![Just(""), Just("yaml"), Just("json")],
    );
    (
        prop::collection::vec(drawn, 0..3),
        sources(render_cond),
        settings(),
    )
        .prop_map(|(artifacts, sources, settings)| {
            RenderPolicyInput {
                artifacts: artifacts
                    .into_iter()
                    .map(|(path, content, format)| artifact(&path, &content, None, format))
                    .collect(),
                sources,
                settings: settings.map(raw_settings),
            }
            .encode_cbor()
            .expect("the payload encodes")
        })
}

/// A decision-collecting rule for the label role, sometimes of the wrong shape.
fn label_file() -> impl Strategy<Value = String> {
    (
        prop::collection::vec((name(), name(), prop::option::of(name()), any::<bool>()), 0..3),
        any::<bool>(),
    )
        .prop_map(|(rules, wrong_shape)| {
            let mut text = String::from("package tagging\n\nimport rego.v1\n\n");
            for (key, value, op, remove) in rules {
                let mut decision = format!("\"node\": id, \"key\": {}", literal(&key));
                if remove {
                    decision.push_str(", \"op\": \"remove\"");
                } else {
                    decision.push_str(&format!(", \"value\": {}", literal(&value)));
                }
                if wrong_shape {
                    decision.push_str(&format!(", \"surprise\": {}", literal(&op.unwrap_or_default())));
                }
                text.push_str(&format!(
                    "labels contains {{{decision}}} if {{\n    some id, node in input.graph.nodes\n    node.labels[{}]\n}}\n",
                    literal(&key)
                ));
            }
            text
        })
}

/// A label-role payload, encoded as the host encodes it.
fn label_payloads() -> impl Strategy<Value = Vec<u8>> {
    let node = (
        name(),
        name(),
        prop::collection::vec((name(), name()), 0..3),
    );
    (
        prop::collection::vec(node, 0..4),
        label_file(),
        settings(),
        name(),
    )
        .prop_map(|(nodes, policy, settings, release)| {
            let mut graph = MutatorGraph::default();
            for (id, component, labels) in nodes {
                let mut mutator_node = MutatorNode {
                    component,
                    ..Default::default()
                };
                mutator_node.resolved_version = "1.0.0".to_string();
                for (k, v) in labels {
                    mutator_node.labels.insert(k, v);
                }
                graph.nodes.insert(id, mutator_node);
            }
            MutatorInput {
                compilation_context: CompilationContext {
                    release_name: release,
                    environment: "dev".to_string(),
                },
                graph,
                sources: vec![aggrega_abi::MutatorSource {
                    path: "tagging.rego".to_string(),
                    content: policy,
                }],
                settings: settings.map(raw_settings),
            }
            .encode_cbor()
            .expect("the payload encodes")
        })
}

/// A rule for the annotation role: a string or an object value, sometimes of a
/// shape the build refuses.
fn annotation_file() -> impl Strategy<Value = String> {
    let value = prop_oneof![
        name().prop_map(|v| literal(&v)),
        name().prop_map(|v| format!("{{{}: {}}}", literal(&v), literal(&v))),
        Just("null".to_string()),
        Just("[1]".to_string()),
    ];
    prop::collection::vec((name(), value), 0..3).prop_map(|rules| {
        let mut text = String::from("package tagging\n\nimport rego.v1\n\n");
        for (key, value) in rules {
            text.push_str(&format!(
                "annotations contains {{\"boundary_path\": target.boundary_path, \"component_name\": target.component_name, \"annotation_key\": {}, \"annotation_value\": {value}}} if {{\n    some target in input.targets\n    not target.annotations[{}]\n}}\n",
                literal(&key),
                literal(&key)
            ));
        }
        text
    })
}

/// An annotation-role payload, encoded as the host encodes it.
fn annotation_payloads() -> impl Strategy<Value = Vec<u8>> {
    let target = (name(), name(), prop::collection::vec(name(), 0..3));
    (
        prop::collection::vec(target, 0..3),
        prop::collection::vec(name(), 0..3),
        annotation_file(),
        settings(),
    )
        .prop_map(|(targets, binding_keys, policy, settings)| {
            AnnotationTransformInput {
                targets: targets
                    .into_iter()
                    .map(|(boundary_path, component_name, keys)| {
                        let mut annotations: OrderedMap<Box<serde_json::value::RawValue>> =
                            OrderedMap::new();
                        for key in keys {
                            annotations.insert(key, raw_settings(serde_json::json!("x")));
                        }
                        AnnotationTarget {
                            boundary_path,
                            component_name,
                            annotations,
                        }
                    })
                    .collect(),
                binding_keys,
                sources: vec![aggrega_abi::AnnotationSource {
                    path: "tagging.rego".to_string(),
                    content: policy,
                }],
                settings: settings.map(raw_settings),
            }
            .encode_cbor()
            .expect("the payload encodes")
        })
}

/// Which evaluating function a property drives.
#[derive(Debug, Clone, Copy)]
enum Facet {
    Graph,
    Render,
    Label,
    Annotation,
}

impl Facet {
    const ALL: [Facet; 4] = [Facet::Graph, Facet::Render, Facet::Label, Facet::Annotation];

    /// The function behind the export, reduced to the bytes the export would
    /// return, or the error text when it fails.
    fn run(self, payload: &[u8]) -> Result<Vec<u8>, String> {
        let bytes = |encoded: Result<Vec<u8>, _>| {
            encoded.map_err(|e: aggrega_abi::cbor_gen::CborError| e.to_string())
        };
        match self {
            Facet::Graph => graph_verdict(payload)
                .map_err(|e| e.to_string())
                .and_then(|o| bytes(o.encode_cbor())),
            Facet::Render => rendered_verdict(payload)
                .map_err(|e| e.to_string())
                .and_then(|o| bytes(o.encode_cbor())),
            Facet::Label => label_changes(payload)
                .map_err(|e| e.to_string())
                .and_then(|o| bytes(o.encode_cbor())),
            Facet::Annotation => annotation_injections(payload)
                .map_err(|e| e.to_string())
                .and_then(|o| bytes(o.encode_cbor())),
        }
    }

    /// A payload generator for this facet.
    fn payloads(self) -> BoxedStrategy<Vec<u8>> {
        match self {
            Facet::Graph => graph_payloads().boxed(),
            Facet::Render => rendered_payloads().boxed(),
            Facet::Label => label_payloads().boxed(),
            Facet::Annotation => annotation_payloads().boxed(),
        }
    }
}

/// Asserts `output` is the verdict shape and nothing more.
fn assert_only_a_verdict(output: &PolicyOutput) {
    let encoded = output.encode_cbor().expect("a verdict encodes");
    let decoded = PolicyOutput::decode_cbor(&encoded).expect("a verdict decodes");
    // The decoder skips a field it does not know, so a field outside the shape
    // would vanish here and the two encodings would differ.
    assert_eq!(
        decoded.encode_cbor().expect("a verdict re-encodes"),
        encoded,
        "the encoding carries a field the verdict shape does not declare"
    );
    let value = serde_json::to_value(output).expect("a verdict serialises");
    for key in value.as_object().expect("a verdict is an object").keys() {
        assert!(
            VERDICT_FIELDS.contains(&key.as_str()),
            "undeclared field {key:?}"
        );
    }
    for result in value["results"].as_array().expect("results is a list") {
        for key in result.as_object().expect("a result is an object").keys() {
            assert!(
                DIAGNOSTIC_FIELDS.contains(&key.as_str()),
                "undeclared diagnostic field {key:?}"
            );
        }
        let severity = result["severity"].as_str().expect("a severity is text");
        assert!(
            [
                aggrega_pdk_rust::SEVERITY_HALT,
                aggrega_pdk_rust::SEVERITY_INFO,
                aggrega_pdk_rust::SEVERITY_WARN
            ]
            .contains(&severity),
            "unknown severity {severity:?}"
        );
    }
    assert!(output.error.is_empty(), "{}", output.error);
}

/// A valid payload and the facet that reads it.
fn valid_payload() -> impl Strategy<Value = (Facet, Vec<u8>)> {
    let each: Vec<BoxedStrategy<(Facet, Vec<u8>)>> = Facet::ALL
        .into_iter()
        .map(|facet| facet.payloads().prop_map(move |p| (facet, p)).boxed())
        .collect();
    proptest::strategy::Union::new(each)
}

/// Replaces, drops or extends one byte of a valid payload.
fn damage(payload: &[u8], at: usize, how: u8, byte: u8) -> Vec<u8> {
    let mut damaged = payload.to_vec();
    if damaged.is_empty() {
        return vec![byte];
    }
    let at = at % damaged.len();
    match how % 3 {
        0 => damaged[at] = byte,
        1 => damaged.truncate(at),
        _ => damaged.insert(at, byte),
    }
    damaged
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(64))]

    #[test]
    fn verdict_exports_yield_only_verdicts(
        graph in graph_payloads(),
        rendered in rendered_payloads(),
    ) {
        if let Ok(output) = graph_verdict(&graph) {
            assert_only_a_verdict(&output);
        }
        if let Ok(output) = rendered_verdict(&rendered) {
            assert_only_a_verdict(&output);
        }
    }

    #[test]
    fn identical_input_identical_output(
        graph in graph_payloads(),
        rendered in rendered_payloads(),
        label in label_payloads(),
        annotation in annotation_payloads(),
    ) {
        let payloads = [graph, rendered, label, annotation];
        for (index, facet) in Facet::ALL.into_iter().enumerate() {
            let first = facet.run(&payloads[index]);
            // An unrelated input between the two runs of the same one.
            let unrelated = &payloads[(index + 1) % payloads.len()];
            let _ = facet.run(unrelated);
            let _ = Facet::ALL[(index + 1) % 4].run(unrelated);
            prop_assert_eq!(&first, &facet.run(&payloads[index]), "{:?}", facet);
        }
    }

    #[test]
    fn no_panic_on_generated_input(
        bytes in prop::collection::vec(any::<u8>(), 0..256),
        at in any::<usize>(),
        how in any::<u8>(),
        byte in any::<u8>(),
        (facet, valid) in valid_payload(),
    ) {
        for every in Facet::ALL {
            let _ = every.run(&bytes);
        }
        let _ = facet.run(&damage(&valid, at, how, byte));
    }
}
