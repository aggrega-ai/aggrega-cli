// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//! Saying in an operator's words why a collected value is not the decision a key
//! expects.
//!
//! A decision is read into a Rust shape, and the reader's own error names that
//! shape's type and its expectations in the language of the implementation. A
//! policy author wrote a rule, not a type, so the refusal is built from what the
//! author wrote instead: the kind of value that arrived and the field names the
//! decision does or does not carry.

use serde_json::Value;

/// The fields a decision key's shape is made of, for describing a mismatch.
pub struct Fields<'a> {
    /// Every field the decision must name.
    pub required: &'a [&'a str],
    /// Fields the decision may name and may leave out.
    pub optional: &'a [&'a str],
    /// The fields, among the two lists, whose value must be a string.
    pub strings: &'a [&'a str],
    /// Whether a field outside the two lists is refused rather than ignored.
    pub refuses_unknown: bool,
}

/// The kind of a JSON value, as a policy author would name it.
fn kind(value: &Value) -> &'static str {
    match value {
        Value::Null => "null",
        Value::Bool(_) => "a boolean",
        Value::Number(_) => "a number",
        Value::String(_) => "a string",
        Value::Array(_) => "a list",
        Value::Object(_) => "a mapping",
    }
}

/// Describes why `value` is not a decision of the given shape, naming each field
/// at fault by the spelling the author writes.
pub fn describe(value: &Value, fields: &Fields<'_>) -> String {
    let Value::Object(map) = value else {
        return format!("the value is {}, and a decision is a mapping", kind(value));
    };
    let mut faults = Vec::new();
    if fields.refuses_unknown {
        for name in map.keys() {
            let known = fields.required.contains(&name.as_str())
                || fields.optional.contains(&name.as_str());
            if !known {
                faults.push(format!("it names {name:?}, which a decision does not"));
            }
        }
    }
    for name in fields.required {
        if !map.contains_key(*name) {
            faults.push(format!("it does not name {name:?}"));
        }
    }
    for name in fields.strings {
        if let Some(present) = map.get(*name) {
            if !present.is_string() {
                faults.push(format!(
                    "{name:?} is {}, and it must be a string",
                    kind(present)
                ));
            }
        }
    }
    if faults.is_empty() {
        "the mapping does not fit a decision".to_string()
    } else {
        faults.join("; ")
    }
}
