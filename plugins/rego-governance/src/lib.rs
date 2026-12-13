// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//! Governance plugin that evaluates operator-authored Rego.
//!
//! The plugin evaluates policies written in Rego against a build, entirely
//! in-guest: the policy engine is compiled into the plugin, so nothing outside it
//! runs a policy engine or carries any policy-language logic. The attachment's
//! own files and settings are read and handed here; this plugin loads them,
//! evaluates the policy, and reports the decisions it reached.
//!
//! # What it decides over
//!
//! The plugin serves all four governance roles, and the role an operator
//! attaches it at fixes both which payload arrives and what the plugin may
//! report. Attached to render a verdict it reports decisions that stop or
//! annotate a build; attached to shape a build it reports the change to make.
//!
//! The two verdict roles have one export each: `verdict_ir` reads the build graph
//! and `verdict_render` reads the rendered output files. The export the host
//! dispatches is what says which payload arrives, so each one reads exactly the
//! shape its own role sends.
//!
//! Attached over the build graph, a policy reads the graph as `input.graph` and
//! the pre-enumerated routing paths as `input.precalculated_paths`.
//!
//! Attached over the rendered output, a policy reads each output file as
//! `input.artifacts[_]`, with its output path at `.path`, its raw rendered text
//! at `.content`, the format it was rendered in at `.format`, and its structured
//! documents at `.documents`. A file that could not be read structurally carries
//! `.parse_error` and no documents, so a policy can reject on the failure itself
//! rather than having an unreadable file pass unexamined.
//!
//! Attached to shape labels, the `mutate` export reports which labels the
//! build's nodes should carry; attached to inject annotations, the
//! `transform_annotations` export reports which annotations the build's
//! components should carry. Each has its own decision key and its own input
//! shape, both documented on the module that reads them.
//!
//! In every case the attachment's own files are visible as `input.sources` and
//! its settings as `input.settings`, and the settings are also the policy's
//! `data` document, so a policy reads an operator-supplied threshold as
//! `data.<key>`.
//!
//! # Which rule syntax a policy is written in
//!
//! Rego is written in two rule syntaxes, and both are accepted, so a policy set
//! assembled before the current syntax existed evaluates alongside one written
//! today. Each file chooses for itself, and mixing them within one attachment is
//! supported.
//!
//! A policy written in the current syntax says so with `import rego.v1`, on its
//! own line below the package declaration:
//!
//! ```rego
//! package example
//!
//! import rego.v1
//!
//! deny contains msg if {
//!     input.graph.spec.nodes["web"].resolved_version == "latest"
//!     msg := "pin a version rather than tracking the latest one"
//! }
//! ```
//!
//! A policy written in the older syntax declares nothing, because it is
//! recognised by not parsing as the current one:
//!
//! ```rego
//! package example
//!
//! deny[msg] {
//!     input.graph.spec.nodes["web"].resolved_version == "latest"
//!     msg := "pin a version rather than tracking the latest one"
//! }
//! ```
//!
//! A file that parses as the current syntax while omitting the import is
//! refused, by name, with the line to add. It is refused rather than evaluated
//! because its rules parse under either syntax and the two can reach opposite
//! decisions from the same text: a rule body that never holds contributes no
//! decision under the current syntax and contributes one under the older syntax,
//! so a gate that should pass could deny and one that should deny could pass.
//! Nothing about the file's text is guessed at — the engine decides which syntax
//! can read it, and the import is what the file itself declares — so the one
//! file this costs is one with no rule bodies at all, which means the same
//! either way and needs the same one-line addition.
//!
//! # Attaching a whole policy set as one archive
//!
//! A policy set can be attached file by file, or as a single archive carrying its
//! policy files and its data documents together. Because an attached file's
//! content travels as text, an archive is attached base64-encoded and named so
//! that its name ends in `.base64`; the plugin decodes it, decompresses it and
//! reads its members. An archive that cannot be opened is reported as such,
//! naming the file and the step that failed — never as a policy set that reached
//! no decision.
//!
//! # Authoring convention, and how to change it
//!
//! A policy collects its messages under decision keys. By default those keys are
//! the conventional Rego collection names — `deny` for a
//! message that stops the build, `warn` for one that surfaces alongside a build
//! that still completes, and `audit` for one that is recorded without changing
//! the outcome — so a policy written to that convention runs with no
//! configuration at all.
//!
//! Those key names belong to the policy, not to this plugin. An operator whose
//! policies name their decisions differently declares the mapping in the
//! attachment's settings:
//!
//! ```yaml
//! with:
//!   settings:
//!     translation:
//!       - key: blocked
//!         severity: halt
//!       - key: advisory
//!         severity: warn
//! ```
//!
//! A declared translation replaces the default rather than extending it, so the
//! keys it names are exactly the keys read. The order it declares is the order
//! decisions are reported in. A malformed translation is refused before the
//! policy runs, against the schema this plugin declares for its settings.
//!
//! A translation maps a decision key onto a severity, and only a verdict carries
//! a severity — so a translation applies where the plugin reports verdicts and
//! has nothing to configure where it reports a change. The two change-reporting
//! roles read one fixed decision key each.
//!
//! # Failure is never a silent allow
//!
//! When a policy cannot be evaluated — most often because it calls a builtin this
//! engine does not implement — the plugin fails instead of returning a verdict,
//! and that failure is reported as a build fault naming the plugin. It is
//! deliberately distinct from a decision that stops the build: "this policy could
//! not be evaluated" must never read as "this policy allows the build".

mod annotations;
mod bundle;
mod decision_fault;
mod engine;
mod labels;

use aggrega_abi::{
    AnnotationTransformInput, AnnotationTransformOutput, MutatorInput, MutatorOutput,
    RenderPolicyInput,
};
use aggrega_pdk_rust::{
    describe, PluginDescriptor, PluginDescriptorMeta, PluginExport, PolicyInput, PolicyOutput,
    API_VERSION,
};
use extism_pdk::{plugin_fn, FnResult};

use governancecore::artifacts::render_input;
use governancecore::sources::{project as project_sources, Source};
use governancecore::translation::{settings_schema, Translation};

/// The static `describe()` self-report the host reads once when it loads the
/// plugin.
///
/// It declares one export per governance role, and the schema that types the
/// attachment's settings. It declares no capabilities: a governance plugin is not
/// selected by capability, and what it may emit is fixed by the role it is
/// attached at.
///
/// It declares exactly the exports this plugin implements. The host refuses to
/// call an export a plugin did not declare, so an attachment expecting an export
/// that is absent is refused by name rather than silently doing nothing — which
/// is why an export is declared here in the same change that implements it.
fn descriptor() -> PluginDescriptor {
    PluginDescriptor {
        abi_version: API_VERSION.to_string(),
        plugin_type: "governance".to_string(),
        description:
            "Evaluate operator-authored Rego against a build with an embedded Rego engine."
                .to_string(),
        exports: vec![
            PluginExport {
                name: "verdict_ir".to_string(),
                ..Default::default()
            },
            PluginExport {
                name: "verdict_render".to_string(),
                ..Default::default()
            },
            PluginExport {
                name: "mutate".to_string(),
                ..Default::default()
            },
            PluginExport {
                name: "transform_annotations".to_string(),
                ..Default::default()
            },
        ],
        settings_schema: Some(
            serde_json::value::RawValue::from_string(settings_schema())
                .expect("the declared settings schema is valid JSON"),
        ),
        metadata: Some(Box::new(PluginDescriptorMeta {
            author: "aggrega".to_string(),
            license: "Apache-2.0".to_string(),
            ..Default::default()
        })),
        ..Default::default()
    }
}

/// Reports the plugin's static self-report, read once at load before any other
/// export is called.
#[plugin_fn]
pub fn describe() -> FnResult<String> {
    Ok(describe!(descriptor()))
}

/// Evaluates the attached policies against the build graph and reports the
/// decisions they reached. A failure to evaluate propagates, and is surfaced as a
/// build fault rather than as a decision.
///
/// Every governance role's payload and result travel as canonical CBOR, so each
/// export takes and returns bytes rather than text.
#[plugin_fn]
pub fn verdict_ir(input: Vec<u8>) -> FnResult<Vec<u8>> {
    let output = graph_verdict(&input)?;
    Ok(output.encode_cbor()?)
}

/// Evaluates the attached policies against the rendered output files and reports
/// the decisions they reached. A failure to evaluate propagates, and is surfaced
/// as a build fault rather than as a decision.
#[plugin_fn]
pub fn verdict_render(input: Vec<u8>) -> FnResult<Vec<u8>> {
    let output = rendered_verdict(&input)?;
    Ok(output.encode_cbor()?)
}

/// Reads the build-graph payload and evaluates the policies against it.
///
/// The whole payload is the policy's input document, so a policy reads the graph
/// and the routing paths under the names the wire gives them. The engine reads a
/// JSON document, so the decoded payload is written back out as one: the names a
/// policy addresses are the names the payload declares.
fn graph_verdict(raw: &[u8]) -> anyhow::Result<PolicyOutput> {
    let graph = PolicyInput::decode_cbor(raw)
        .map_err(|err| anyhow::anyhow!("reading the ir-verdict payload: {err}"))?;
    let payload = serde_json::to_value(&graph)?;
    let settings = graph.settings.as_deref();
    let translation = Translation::from_settings(settings)?;
    let sources = project_sources(&graph.sources);
    verdict(&sources, settings, &payload, &translation)
}

/// Reads the rendered-output payload and evaluates the policies against it.
fn rendered_verdict(raw: &[u8]) -> anyhow::Result<PolicyOutput> {
    let rendered = RenderPolicyInput::decode_cbor(raw)
        .map_err(|err| anyhow::anyhow!("reading the render-verdict payload: {err}"))?;
    let settings = rendered.settings.as_deref();
    let translation = Translation::from_settings(settings)?;
    let sources = project_sources(&rendered.sources);
    let input = render_input(&rendered);
    verdict(&sources, settings, &input, &translation)
}

/// Evaluates the policies against one input document and collects the decisions.
/// This is the body both verdict exports share: the payload each one reads
/// differs, and everything after the read is the same work.
fn verdict(
    sources: &[Source<'_>],
    settings: Option<&serde_json::value::RawValue>,
    input: &serde_json::Value,
    translation: &Translation,
) -> anyhow::Result<PolicyOutput> {
    Ok(PolicyOutput {
        results: engine::evaluate(sources, settings, input, translation)?,
        ..Default::default()
    })
}

/// Reports which labels the build's nodes should carry, as the label changes the
/// build applies. A failure to evaluate propagates, and is surfaced as a build
/// fault rather than as a change.
#[plugin_fn]
pub fn mutate(input: Vec<u8>) -> FnResult<Vec<u8>> {
    let output = label_changes(&input)?;
    Ok(output.encode_cbor()?)
}

/// Evaluates the attached policies against the node payload and reads their label
/// decisions.
///
/// The whole payload is the policy's input document, so a policy reads the nodes
/// and the compilation context under the names the wire gives them. The engine
/// reads a JSON document, so the decoded payload is written back out as one: the
/// names a policy addresses are the names the payload declares, whichever encoding
/// carried it.
fn label_changes(raw: &[u8]) -> anyhow::Result<MutatorOutput> {
    let input = MutatorInput::decode_cbor(raw)
        .map_err(|err| anyhow::anyhow!("reading the label-transform payload: {err}"))?;
    let payload = serde_json::to_value(&input)?;
    let decisions = engine::decisions(
        &project_sources(&input.sources),
        input.settings.as_deref(),
        &payload,
        labels::DECISION_KEY,
    )?;
    Ok(MutatorOutput {
        patches: labels::changes(&decisions)?,
        ..Default::default()
    })
}

/// Reports which annotations the build's components should carry. A failure
/// to evaluate propagates, and is surfaced as a build fault rather than as a
/// change.
#[plugin_fn]
pub fn transform_annotations(input: Vec<u8>) -> FnResult<Vec<u8>> {
    let output = annotation_injections(&input)?;
    Ok(output.encode_cbor()?)
}

/// Evaluates the attached policies against the injection-target payload and reads
/// their annotation decisions.
///
/// The whole payload is the policy's input document, so a policy reads the
/// targets and the registered annotation keys under the names the wire gives
/// them, written back out as a JSON document as the other roles' payloads are.
fn annotation_injections(raw: &[u8]) -> anyhow::Result<AnnotationTransformOutput> {
    let input = AnnotationTransformInput::decode_cbor(raw)
        .map_err(|err| anyhow::anyhow!("reading the annotation-transform payload: {err}"))?;
    let payload = serde_json::to_value(&input)?;
    let decisions = engine::decisions(
        &project_sources(&input.sources),
        input.settings.as_deref(),
        &payload,
        annotations::DECISION_KEY,
    )?;
    Ok(AnnotationTransformOutput {
        injections: annotations::injections(&decisions)?,
        ..Default::default()
    })
}

#[cfg(test)]
mod properties;

#[cfg(test)]
mod tests {
    use super::*;
    use crate::bundle::encoded_archive;
    use aggrega_pdk_rust::{SEVERITY_HALT, SEVERITY_INFO};

    const GRAPH_POLICY: &str = r#"
package proof

import rego.v1

deny contains msg if {
    count(input.graph.spec.nodes) > 1
    msg := "more than one node"
}
"#;

    const ARTIFACT_POLICY: &str = r#"
package proof

import rego.v1

deny contains msg if {
    some artifact in input.artifacts
    artifact.documents[_].kind == "Service"
    msg := "a service was rendered"
}
"#;

    /// Builds a graph carrying the named nodes.
    ///
    /// The graph is built from the generated type's own defaults rather than
    /// hand-written, so a field added to the wire shape does not silently leave
    /// this fixture describing a graph the guest would reject.
    fn graph_with_nodes(names: &[&str]) -> aggrega_abi::IRGraph {
        let mut graph = aggrega_abi::IRGraph::default();
        for name in names {
            graph
                .spec
                .nodes
                .insert((*name).to_string(), aggrega_abi::IRNode::default());
        }
        graph
    }

    /// One attached file, as the payload carries it.
    pub(super) fn source(path: &str, content: &str) -> aggrega_abi::PolicySource {
        aggrega_abi::PolicySource {
            path: path.to_string(),
            content: content.to_string(),
        }
    }

    /// Settings as the payload carries them: the attachment's JSON, verbatim.
    pub(super) fn raw_settings(settings: serde_json::Value) -> Box<serde_json::value::RawValue> {
        serde_json::value::RawValue::from_string(settings.to_string())
            .expect("test settings are valid JSON")
    }

    /// Builds a graph-facet payload carrying the given attached files and
    /// settings, encoded by the generated codec the host's own encoder agrees
    /// with byte for byte — so the export reads exactly what a dispatch hands it.
    fn graph_payload_from(
        nodes: &[&str],
        sources: Vec<aggrega_abi::PolicySource>,
        settings: Option<serde_json::Value>,
    ) -> Vec<u8> {
        PolicyInput {
            graph: graph_with_nodes(nodes),
            precalculated_paths: Vec::new(),
            sources,
            settings: settings.map(raw_settings),
        }
        .encode_cbor()
        .expect("the payload encodes")
    }

    /// Builds a graph-facet payload: a graph with the named nodes, one policy
    /// source, and the given settings.
    fn graph_payload(nodes: &[&str], policy: &str, settings: Option<serde_json::Value>) -> Vec<u8> {
        graph_payload_from(nodes, vec![source("policy.rego", policy)], settings)
    }

    /// Builds a rendered-output payload: the given artifacts, one policy source,
    /// and the given settings.
    fn rendered_payload(
        artifacts: Vec<aggrega_abi::RenderedArtifact>,
        policy: &str,
        settings: Option<serde_json::Value>,
    ) -> Vec<u8> {
        RenderPolicyInput {
            artifacts,
            sources: vec![source("policy.rego", policy)],
            settings: settings.map(raw_settings),
        }
        .encode_cbor()
        .expect("the payload encodes")
    }

    /// One rendered file, optionally carrying the tree the host parsed it into.
    pub(super) fn artifact(
        path: &str,
        content: &str,
        tree: Option<&str>,
        format: &str,
    ) -> aggrega_abi::RenderedArtifact {
        aggrega_abi::RenderedArtifact {
            path: path.to_string(),
            content: content.to_string(),
            tree: tree.map(|t| {
                serde_json::value::RawValue::from_string(t.to_string())
                    .expect("test tree is valid JSON")
            }),
            format: format.to_string(),
        }
    }

    #[test]
    fn the_descriptor_declares_every_implemented_export() {
        let descriptor = descriptor();
        let declared: Vec<&str> = descriptor.exports.iter().map(|e| e.name.as_str()).collect();
        assert_eq!(
            declared,
            vec![
                "verdict_ir",
                "verdict_render",
                "mutate",
                "transform_annotations"
            ]
        );
    }

    #[test]
    fn the_descriptor_declares_no_capabilities() {
        assert!(descriptor().capabilities.is_empty());
    }

    #[test]
    fn the_descriptor_declares_a_settings_schema() {
        let descriptor = descriptor();
        let schema = descriptor
            .settings_schema
            .as_deref()
            .expect("a settings schema is declared");
        let parsed: serde_json::Value =
            serde_json::from_str(schema.get()).expect("the schema is valid JSON");
        assert!(parsed["properties"]["translation"].is_object(), "{parsed}");
    }

    #[test]
    fn the_graph_facet_reads_the_graph() {
        let output = graph_verdict(&graph_payload(&["a", "b"], GRAPH_POLICY, None))
            .expect("evaluation succeeds");
        assert_eq!(output.results.len(), 1, "{:?}", output.results);
        assert_eq!(output.results[0].severity, SEVERITY_HALT);
        assert_eq!(output.results[0].message, "more than one node");
        assert!(output.error.is_empty());
    }

    #[test]
    fn the_graph_facet_allows_when_no_decision_is_reached() {
        let output =
            graph_verdict(&graph_payload(&["a"], GRAPH_POLICY, None)).expect("evaluation succeeds");
        assert!(output.results.is_empty(), "{:?}", output.results);
    }

    #[test]
    fn a_graph_payload_that_cannot_be_read_fails_loudly() {
        let err = graph_verdict(&[0xff, 0xff, 0xff]).expect_err("unreadable bytes are refused");
        assert!(err.to_string().contains("ir-verdict payload"), "{err}");
    }

    #[test]
    fn the_rendered_facet_reads_the_artifacts() {
        let payload = rendered_payload(
            vec![artifact("svc.yaml", "kind: Service\n", None, "")],
            ARTIFACT_POLICY,
            None,
        );
        let output = rendered_verdict(&payload).expect("evaluation succeeds");
        assert_eq!(output.results.len(), 1, "{:?}", output.results);
        assert_eq!(output.results[0].message, "a service was rendered");
    }

    #[test]
    fn the_rendered_facet_reads_a_host_supplied_tree() {
        let payload = rendered_payload(
            vec![artifact(
                "main.tf",
                "resource \"x\" \"y\" {\n a = 1\n}\n",
                Some(r#"{ "kind": "Service" }"#),
                "hcl",
            )],
            ARTIFACT_POLICY,
            None,
        );
        let output = rendered_verdict(&payload).expect("evaluation succeeds");
        assert_eq!(
            output.results.len(),
            1,
            "the host-supplied tree is what the policy reads: {:?}",
            output.results
        );
    }

    #[test]
    fn an_operator_translation_applies_at_both_facets() {
        let policy =
            "package proof\n\nimport rego.v1\n\nadvisory contains msg if { msg := \"noted\" }\n";
        let settings = serde_json::json!({
            "translation": [{ "key": "advisory", "severity": "info" }]
        });

        let graph = graph_verdict(&graph_payload(&["a"], policy, Some(settings.clone())))
            .expect("the graph facet evaluates");
        assert_eq!(graph.results.len(), 1, "{:?}", graph.results);
        assert_eq!(graph.results[0].severity, SEVERITY_INFO);

        let rendered = rendered_verdict(&rendered_payload(Vec::new(), policy, Some(settings)))
            .expect("the rendered facet evaluates");
        assert_eq!(rendered.results.len(), 1, "{:?}", rendered.results);
        assert_eq!(rendered.results[0].severity, SEVERITY_INFO);
    }

    #[test]
    fn a_malformed_translation_is_refused_rather_than_evaluated() {
        let settings = serde_json::json!({
            "translation": [{ "key": "blocked", "severity": "reject" }]
        });
        let err = graph_verdict(&graph_payload(&["a"], GRAPH_POLICY, Some(settings)))
            .expect_err("a severity outside the closed set is refused");
        assert!(err.to_string().contains("reject"), "{err}");
    }

    /// Builds a graph-facet payload carrying the given attached files verbatim,
    /// so a test can attach an archive where another attaches policy text.
    fn graph_payload_with_sources(
        nodes: &[&str],
        sources: Vec<aggrega_abi::PolicySource>,
    ) -> Vec<u8> {
        graph_payload_from(nodes, sources, None)
    }

    /// Builds a node payload for the label-shaping role: the named nodes, each
    /// carrying the given component type label, plus one attached policy file.
    ///
    /// Built from the generated type and encoded by the generated codec rather
    /// than hand-written, so a field added to the wire shape does not leave this
    /// fixture describing a payload the plugin would reject, and the bytes are
    /// the ones the host actually sends.
    fn label_payload(nodes: &[(&str, &str)], policy: &str) -> Vec<u8> {
        let mut input = MutatorInput {
            compilation_context: aggrega_abi::CompilationContext {
                release_name: "rel".to_string(),
                environment: "testing".to_string(),
            },
            ..Default::default()
        };
        for (id, kind) in nodes {
            let mut node = aggrega_abi::MutatorNode {
                component: "test/svc".to_string(),
                resolved_version: "1.0.0".to_string(),
                ..Default::default()
            };
            node.labels
                .insert("component.aggrega.ai/type".to_string(), (*kind).to_string());
            input.graph.nodes.insert((*id).to_string(), node);
        }
        input.sources = vec![aggrega_abi::MutatorSource {
            path: "policy.rego".to_string(),
            content: policy.to_string(),
        }];
        input.encode_cbor().expect("the payload encodes")
    }

    /// Builds an injection-target payload for the annotation-injecting role,
    /// encoded by the generated codec as the host encodes it.
    fn annotation_payload(
        targets: &[(&str, &str)],
        binding_keys: &[&str],
        policy: &str,
    ) -> Vec<u8> {
        let input = AnnotationTransformInput {
            targets: targets
                .iter()
                .map(|(boundary, component)| aggrega_abi::AnnotationTarget {
                    boundary_path: (*boundary).to_string(),
                    component_name: (*component).to_string(),
                    ..Default::default()
                })
                .collect(),
            binding_keys: binding_keys.iter().map(|k| (*k).to_string()).collect(),
            sources: vec![aggrega_abi::AnnotationSource {
                path: "policy.rego".to_string(),
                content: policy.to_string(),
            }],
            settings: None,
        };
        input.encode_cbor().expect("the payload encodes")
    }

    #[test]
    fn the_label_role_reports_the_labels_a_policy_decided() {
        const POLICY: &str = r#"
package tagging

import rego.v1

labels contains {"node": id, "key": "compliance.example.com/tier", "value": "gold"} if {
    some id, node in input.graph.nodes
    node.labels["component.aggrega.ai/type"] == "server"
}
"#;
        let output = label_changes(&label_payload(&[("app", "server")], POLICY))
            .expect("the policy evaluates");
        assert_eq!(output.patches.len(), 1, "{:?}", output.patches);
        let change: serde_json::Value = serde_json::from_str(output.patches[0].get())
            .expect("the emitted change is valid JSON");
        assert_eq!(
            change,
            serde_json::json!([{
                "op": "add",
                "path": "/nodes/app/labels/compliance.example.com~1tier",
                "value": "gold",
            }])
        );
        assert!(output.error.is_empty());
    }

    #[test]
    fn the_label_role_reports_nothing_when_a_policy_decides_nothing() {
        const POLICY: &str = r#"
package tagging

import rego.v1

labels contains {"node": id, "key": "k", "value": "v"} if {
    some id, node in input.graph.nodes
    node.labels["component.aggrega.ai/type"] == "resource"
}
"#;
        let output = label_changes(&label_payload(&[("app", "server")], POLICY))
            .expect("the policy evaluates");
        assert!(output.patches.is_empty(), "{:?}", output.patches);
    }

    #[test]
    fn the_label_role_reads_the_deployment_environment() {
        const POLICY: &str = r#"
package tagging

import rego.v1

labels contains {"node": id, "key": "env", "value": input.compilation_context.environment} if {
    some id, _ in input.graph.nodes
}
"#;
        let output = label_changes(&label_payload(&[("app", "server")], POLICY))
            .expect("the policy evaluates");
        let change: serde_json::Value = serde_json::from_str(output.patches[0].get())
            .expect("the emitted change is valid JSON");
        assert_eq!(change[0]["value"], serde_json::json!("testing"));
    }

    #[test]
    fn the_label_role_fails_rather_than_reporting_no_change() {
        // A policy that cannot be evaluated must not read as a policy that asked
        // for nothing, which would let a build proceed unshaped and unremarked.
        const POLICY: &str = r#"
package tagging

import rego.v1

labels contains {"node": id, "key": "k", "value": "v"} if {
    some id, _ in input.graph.nodes
    net.lookup_ip_addr("example.com")
}
"#;
        let outcome = label_changes(&label_payload(&[("app", "server")], POLICY));
        match outcome {
            Err(_) => {}
            Ok(output) => assert!(
                !output.patches.is_empty(),
                "an unimplemented builtin must not produce a silent no-change"
            ),
        }
    }

    #[test]
    fn the_label_role_fails_naming_http_send_rather_than_reporting_no_change() {
        // The roles that compute a change evaluate through the same engine as
        // the verdict roles, so `http.send` fails here too, naming the function.
        const POLICY: &str = r#"
package tagging

import rego.v1

labels contains {"node": id, "key": "k", "value": "v"} if {
    some id, _ in input.graph.nodes
    http.send({"method": "get", "url": "http://127.0.0.1:9/unreachable"})
}
"#;
        let err = label_changes(&label_payload(&[("app", "server")], POLICY))
            .expect_err("a policy calling http.send fails evaluation");
        assert!(
            err.to_string().contains("http.send"),
            "the failure names the function: {err}"
        );
    }

    #[test]
    fn the_annotation_role_reports_the_annotations_a_policy_decided() {
        const POLICY: &str = r#"
package tagging

import rego.v1

annotations contains {
    "boundary_path": target.boundary_path,
    "component_name": target.component_name,
    "annotation_key": "backup.example.com/schedule",
    "annotation_value": "nightly",
} if {
    some target in input.targets
    "backup.example.com/schedule" in input.binding_keys
}
"#;
        let output = annotation_injections(&annotation_payload(
            &[("main", "app")],
            &["backup.example.com/schedule"],
            POLICY,
        ))
        .expect("the policy evaluates");
        assert_eq!(output.injections.len(), 1, "{:?}", output.injections);
        assert_eq!(output.injections[0].boundary_path, "main");
        assert_eq!(output.injections[0].component_name, "app");
        assert_eq!(
            output.injections[0].annotation_key,
            "backup.example.com/schedule"
        );
        assert_eq!(output.injections[0].annotation_value.get(), "\"nightly\"");
        assert!(output.error.is_empty());
    }

    #[test]
    fn the_annotation_role_reports_an_object_value_and_reads_a_structured_target() {
        // A policy decides an object of subkeys, and reads a target's existing
        // structured annotation to leave a component that already carries one alone.
        const POLICY: &str = r#"
package tagging

import rego.v1

annotations contains {
    "boundary_path": target.boundary_path,
    "component_name": target.component_name,
    "annotation_key": "feature.aggrega.ai/monitoring",
    "annotation_value": {"port": "metrics", "interval": "30s", "path": "/metrics"},
} if {
    some target in input.targets
    not target.annotations["feature.aggrega.ai/monitoring"]
}
"#;
        let mut targets: Vec<aggrega_abi::AnnotationTarget> = ["app", "db"]
            .iter()
            .map(|component| aggrega_abi::AnnotationTarget {
                boundary_path: "main".to_string(),
                component_name: (*component).to_string(),
                ..Default::default()
            })
            .collect();
        targets[1].annotations.insert(
            "feature.aggrega.ai/monitoring".to_string(),
            serde_json::value::to_raw_value(&serde_json::json!({"interval": "5s"}))
                .expect("a raw value"),
        );
        let input = AnnotationTransformInput {
            targets,
            binding_keys: vec!["feature.aggrega.ai/monitoring".to_string()],
            sources: vec![aggrega_abi::AnnotationSource {
                path: "policy.rego".to_string(),
                content: POLICY.to_string(),
            }],
            settings: None,
        };
        let output = annotation_injections(&input.encode_cbor().expect("the payload encodes"))
            .expect("the policy evaluates");
        assert_eq!(output.injections.len(), 1, "{:?}", output.injections);
        assert_eq!(output.injections[0].component_name, "app");
        assert_eq!(
            output.injections[0].annotation_value.get(),
            r#"{"interval":"30s","path":"/metrics","port":"metrics"}"#
        );
    }

    #[test]
    fn the_annotation_role_reads_the_registered_keys_and_can_decline() {
        // The same policy, with the key absent from the registered list, reaches
        // no decision — proving the registered list is really read.
        const POLICY: &str = r#"
package tagging

import rego.v1

annotations contains {
    "boundary_path": target.boundary_path,
    "component_name": target.component_name,
    "annotation_key": "backup.example.com/schedule",
    "annotation_value": "nightly",
} if {
    some target in input.targets
    "backup.example.com/schedule" in input.binding_keys
}
"#;
        let output = annotation_injections(&annotation_payload(&[("main", "app")], &[], POLICY))
            .expect("the policy evaluates");
        assert!(output.injections.is_empty(), "{:?}", output.injections);
    }

    #[test]
    fn the_annotation_role_reports_nothing_when_no_target_matches() {
        const POLICY: &str = r#"
package tagging

import rego.v1

annotations contains {
    "boundary_path": target.boundary_path,
    "component_name": target.component_name,
    "annotation_key": "k",
    "annotation_value": "v",
} if {
    some target in input.targets
    target.component_name == "absent"
}
"#;
        let output = annotation_injections(&annotation_payload(&[("main", "app")], &[], POLICY))
            .expect("the policy evaluates");
        assert!(output.injections.is_empty(), "{:?}", output.injections);
    }

    #[test]
    fn an_archive_evaluates_identically_to_the_same_files_attached_separately() {
        const POLICY: &str = r#"
package proof

import rego.v1

deny contains msg if {
    count(input.graph.spec.nodes) > data.limits.max_nodes
    msg := "more nodes than the limit allows"
}
"#;
        const DATA: &str = r#"{"limits":{"max_nodes":1}}"#;

        // Attached separately: the policy file, plus the same data as settings,
        // which is the only way to supply data without an archive.
        let separate = graph_payload(
            &["a", "b"],
            POLICY,
            Some(serde_json::from_str::<serde_json::Value>(DATA).expect("valid")),
        );
        let from_separate = graph_verdict(&separate).expect("the separate files evaluate");

        // Attached as one archive carrying both.
        let archive = encoded_archive(&[("data.json", DATA), ("policy.rego", POLICY)]);
        let from_archive = graph_verdict(&graph_payload_with_sources(
            &["a", "b"],
            vec![source("bundle.tar.gz.base64", &archive)],
        ))
        .expect("the archive evaluates");

        assert_eq!(
            serde_json::to_string(&from_separate).expect("serializes"),
            serde_json::to_string(&from_archive).expect("serializes"),
            "an archive and the same files attached separately must reach the same decisions"
        );
        assert_eq!(from_archive.results.len(), 1, "{:?}", from_archive.results);
        assert_eq!(from_archive.results[0].severity, SEVERITY_HALT);
    }

    #[test]
    fn an_archive_serves_the_label_role_too() {
        const POLICY: &str = r#"
package tagging

import rego.v1

labels contains {"node": id, "key": "tier", "value": data.tier} if {
    some id, _ in input.graph.nodes
}
"#;
        let archive = encoded_archive(&[("data.json", r#"{"tier":"gold"}"#), ("p.rego", POLICY)]);
        let mut input = MutatorInput {
            compilation_context: aggrega_abi::CompilationContext {
                release_name: "rel".to_string(),
                environment: "testing".to_string(),
            },
            ..Default::default()
        };
        input
            .graph
            .nodes
            .insert("app".to_string(), aggrega_abi::MutatorNode::default());
        input.sources = vec![aggrega_abi::MutatorSource {
            path: "bundle.tar.gz.base64".to_string(),
            content: archive,
        }];
        let output =
            label_changes(&input.encode_cbor().expect("encodes")).expect("the archive evaluates");
        let change: serde_json::Value = serde_json::from_str(output.patches[0].get())
            .expect("the emitted change is valid JSON");
        assert_eq!(change[0]["value"], serde_json::json!("gold"));
    }

    #[test]
    fn a_damaged_archive_fails_rather_than_evaluating_nothing() {
        let payload = graph_payload_with_sources(
            &["a"],
            vec![source("bundle.tar.gz.base64", "not an archive at all ###")],
        );
        let err = graph_verdict(&payload).expect_err("a damaged archive is refused");
        let message = err.to_string();
        assert!(message.contains("bundle.tar.gz.base64"), "{message}");
    }

    #[test]
    fn a_file_not_named_as_an_archive_is_read_as_policy_text() {
        // The name is the discriminator, so a plain policy file is never
        // mistaken for an archive however its content reads.
        let payload =
            graph_payload_with_sources(&["a", "b"], vec![source("policy.rego", GRAPH_POLICY)]);
        let output = graph_verdict(&payload).expect("policy text evaluates");
        assert_eq!(output.results.len(), 1, "{:?}", output.results);
    }

    #[test]
    fn every_role_is_repeatable() {
        const LABEL_POLICY: &str = r#"
package tagging

import rego.v1

labels contains {"node": id, "key": "a/b", "value": "1"} if { some id, _ in input.graph.nodes }
"#;
        const ANNOTATION_POLICY: &str = r#"
package tagging

import rego.v1

annotations contains {
    "boundary_path": target.boundary_path,
    "component_name": target.component_name,
    "annotation_key": "k",
    "annotation_value": "v",
} if { some target in input.targets }
"#;
        let label = label_payload(&[("app", "server"), ("db", "server")], LABEL_POLICY);
        let run_labels = || {
            serde_json::to_string(&label_changes(&label).expect("evaluates")).expect("serializes")
        };
        assert_eq!(run_labels(), run_labels());

        let annotation = annotation_payload(
            &[("main", "app"), ("main", "db")],
            &["k"],
            ANNOTATION_POLICY,
        );
        let run_annotations = || {
            serde_json::to_string(&annotation_injections(&annotation).expect("evaluates"))
                .expect("serializes")
        };
        assert_eq!(run_annotations(), run_annotations());
    }

    #[test]
    fn the_verdict_is_repeatable() {
        let payload = graph_payload(&["a", "b"], GRAPH_POLICY, None);
        let run = || {
            serde_json::to_string(&graph_verdict(&payload).expect("evaluation succeeds"))
                .expect("the output serializes")
        };
        assert_eq!(run(), run());
    }
}
