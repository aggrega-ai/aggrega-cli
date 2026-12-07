// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//! A corpus of YAML documents read through the artifact reader, with the JSON
//! each one reads to recorded beside it. The recorded values are what the reader
//! produced when they were written, so a change of YAML library that moves any
//! of them shows here, one case at a time.

use aggrega_abi::{RenderPolicyInput, RenderedArtifact};
use serde_json::{json, Value};

/// Reads `content` as an artifact without a host-supplied tree and returns the
/// artifact's projection: its `documents`, and its `parse_error` when it has one.
fn read(content: &str) -> Value {
    let payload = RenderPolicyInput {
        artifacts: vec![RenderedArtifact {
            path: "corpus.yaml".to_string(),
            content: content.to_string(),
            ..Default::default()
        }],
        ..Default::default()
    };
    let input = governancecore::artifacts::render_input(&payload);
    input["artifacts"][0].clone()
}

fn documents(content: &str) -> Value {
    let artifact = read(content);
    assert!(
        artifact.get("parse_error").is_none(),
        "the corpus document reads: {artifact}"
    );
    artifact["documents"].clone()
}

#[test]
fn yaml_corpus_parses_to_the_recorded_values() {
    // A document stream keeps document order and skips an empty document.
    assert_eq!(
        documents("kind: Service\n---\nkind: Deployment\n---\n"),
        json!([{"kind": "Service"}, {"kind": "Deployment"}])
    );

    // Mapping keys in authored order, nested. The JSON value model the reader
    // produces sorts keys, so the recorded form is compared as written text.
    let ordered = documents("zeta: 1\nalpha:\n  mid: 2\n  beta: 3\n");
    assert_eq!(
        serde_json::to_string(&ordered).unwrap(),
        r#"[{"alpha":{"beta":3,"mid":2},"zeta":1}]"#
    );

    // An anchor and its alias read as the same value; a merge key is an
    // ordinary key.
    assert_eq!(
        documents("base: &b\n  port: 80\nservice: *b\n"),
        json!([{"base": {"port": 80}, "service": {"port": 80}}])
    );
    assert_eq!(
        documents("base: &b\n  port: 80\nservice:\n  <<: *b\n  name: web\n"),
        json!([{"base": {"port": 80}, "service": {"<<": {"port": 80}, "name": "web"}}])
    );

    // The YAML 1.1 words are plain strings; only true and false are booleans.
    assert_eq!(
        documents("a: yes\nb: no\nc: on\nd: off\ne: y\nf: n\ng: true\nh: false\ni: True\n"),
        json!([{
            "a": "yes", "b": "no", "c": "on", "d": "off", "e": "y", "f": "n",
            "g": true, "h": false, "i": true
        }])
    );

    // Numeric-looking text: plain scalars that read as numbers, and the ones
    // that stay strings, and quoted scalars that stay strings.
    assert_eq!(
        documents(
            "int: 12\nneg: -3\nfloat: 1.5\nexp: 1e3\nlead: 0123\nhex: 0x1F\noct: 0o17\n\
             under: 1_000\nver: 1.2.3\nquoted: \"123\"\nsingle: '1.0'\nnull_word: null\ntilde: ~\n"
        ),
        json!([{
            "int": 12, "neg": -3, "float": 1.5, "exp": 1000.0, "lead": "0123", "hex": 31,
            "oct": 15, "under": "1_000", "ver": "1.2.3", "quoted": "123", "single": "1.0",
            "null_word": null, "tilde": null
        }])
    );

    // A flow mapping and sequence, a block scalar, and JSON.
    assert_eq!(
        documents("a: {x: 1, y: [1, 2]}\ntext: |\n  one\n  two\n"),
        json!([{"a": {"x": 1, "y": [1, 2]}, "text": "one\ntwo\n"}])
    );
    assert_eq!(
        documents(r#"{"replicas":3,"tags":["a","b"]}"#),
        json!([{"replicas": 3, "tags": ["a", "b"]}])
    );
}

#[test]
fn yaml_corpus_duplicate_keys_read_as_recorded() {
    let artifact = read("name: first\nname: second\n");
    assert_eq!(artifact["documents"], json!([{"name": "second"}]), "{artifact}");
    assert!(artifact.get("parse_error").is_none(), "{artifact}");
}

#[test]
fn yaml_corpus_unreadable_and_tagged_documents_read_as_recorded() {
    let unterminated = read("{ replicas: [1, 2\n");
    assert_eq!(unterminated["documents"], json!([]));
    assert!(unterminated["parse_error"].is_string(), "{unterminated}");

    // A custom tag does not read into the JSON value model: the document is
    // reported unreadable and contributes nothing.
    let tagged = read("value: !custom x\n");
    assert_eq!(tagged["documents"], json!([]), "{tagged}");
    assert!(tagged["parse_error"].is_string(), "{tagged}");
}
