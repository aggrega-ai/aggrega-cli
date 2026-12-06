// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//! The shared JSON Pointer token escape vector, read by the tests that hold this
//! crate's escape and unescape to it. The vector file is this repository's copy of
//! aggrega-abi's `testdata/pointer_escape.json`, a deliberate copy because this
//! repository's CI checks out no aggrega-abi; the parity test in
//! `internal/pointerescapetest` is the cross-check that it still equals the
//! canonical file.

const VECTOR: &str = include_str!("../../../internal/pointerescapetest/pointer_escape.json");

/// Every vector case as `(name, token, escaped)`. Each case holds in both
/// directions. An empty vector fails, because a check over nothing proves nothing.
pub fn cases() -> Vec<(String, String, String)> {
    let doc: serde_json::Value = serde_json::from_str(VECTOR).expect("the vector parses");
    let cases = doc["cases"].as_array().expect("the vector holds cases");
    assert!(!cases.is_empty(), "the vector holds no case");
    cases
        .iter()
        .map(|c| {
            let field = |k: &str| c[k].as_str().expect("a vector field is a string").to_string();
            (field("name"), field("token"), field("escaped"))
        })
        .collect()
}
