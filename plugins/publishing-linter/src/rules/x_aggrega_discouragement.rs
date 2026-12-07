// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//! Reject direct authoring of `x-aggrega-selector` or
//! `x-aggrega-inject` keywords in Component / Feature schema
//! content.
//!
//! The platform's recommended authoring paths are the declarative
//! `usesSchema` (dependency sockets) and `featuresSchema` (credential
//! bindings) tables on `spec`. The schema-composition layer
//! synthesizes the inline `x-aggrega-*` extension form from those
//! declarative tables; authors writing the extension form directly
//! bypass the declarative surface and lose the validation /
//! tool-assist benefits the layer provides.
//!
//! Build-time peer: `aggrega-cli/pkg/validator/discourage_direct_x_aggrega.go`
//! flags the same construct at warn severity during
//! `aggrega build`. This Wasm rule mirrors the semantics at halt
//! severity for `aggrega lint --pre-publish`. One logical rule, two
//! implementations; equivalence pinned by the Go-side test at
//! `aggrega-cli/pkg/validator/x_aggrega_equivalence_test.go`. Both
//! implementations emit one finding per occurrence with the
//! offending key's RFC 6901 JSON Pointer location within the
//! entity's `spec.schema` tree. The Wasm finding also carries that
//! pointer as `location.key_path`; the value is a JSON Pointer, not a
//! dotted path, and the location carries no span.
//!
//! Default: ON. Per-workspace opt-out:
//! `allow_direct_x_aggrega_extensions: true` under
//! `lint.publishing_discipline` in `.aggrega-config.yaml`.

use aggrega_pdk_rust::{Diagnostic, LinterInput, Location};
use serde_json::Value;

use crate::raw;
use crate::rules::schema_library_walker::escape_pointer_segment;

pub fn classify(input: &LinterInput) -> Vec<Diagnostic> {
    let policies = &input.policies;
    if policies.allow_direct_x_aggrega_extensions {
        return vec![];
    }

    let proposed = raw::parse(&input.proposed);
    let schema = match proposed.get("spec").and_then(|s| s.get("schema")) {
        Some(s) => s,
        None => return vec![],
    };
    let entity_name = proposed
        .get("metadata")
        .and_then(|m| m.get("name"))
        .and_then(|n| n.as_str())
        .unwrap_or("");

    let mut findings = Vec::new();
    collect_x_aggrega_occurrences(schema, "", entity_name, &mut findings);
    findings
}

fn collect_x_aggrega_occurrences(
    value: &Value,
    pointer: &str,
    entity_name: &str,
    findings: &mut Vec<Diagnostic>,
) {
    match value {
        Value::Object(map) => {
            for (key, child) in map {
                let child_pointer = format!("{pointer}/{}", escape_pointer_segment(key));
                if key.starts_with("x-aggrega-") {
                    let recommended = recommended_authoring_path(key);
                    // Literal `"<name>"` quoting — matches Go's
                    // %q for ASCII entity names deterministically.
                    // Pointer wrapped in <...> so the parse regex
                    // in the equivalence test can capture YAML keys
                    // containing spaces.
                    findings.push(Diagnostic {
                        location: Some(Box::new(Location {
                            key_path: child_pointer.clone(),
                            ..Default::default()
                        })),
                        rule_id: "x-aggrega-discouragement".to_string(),
                        severity: "halt".to_string(),
                        message: format!(
                            "entity \"{entity_name}\" authors {key} at <{child_pointer}> in schema content; \
                             recommended path is {recommended}"
                        ),
                        ..Default::default()
                    });
                }
                collect_x_aggrega_occurrences(child, &child_pointer, entity_name, findings);
            }
        }
        Value::Array(items) => {
            for (idx, item) in items.iter().enumerate() {
                let child_pointer = format!("{pointer}/{idx}");
                collect_x_aggrega_occurrences(item, &child_pointer, entity_name, findings);
            }
        }
        _ => {}
    }
}

fn recommended_authoring_path(key: &str) -> &'static str {
    match key {
        "x-aggrega-selector" => "the usesSchema field's declarative socket table",
        "x-aggrega-inject" => "the usesSchema or featuresSchema declarative tables",
        _ => "the appropriate declarative table on spec",
    }
}
