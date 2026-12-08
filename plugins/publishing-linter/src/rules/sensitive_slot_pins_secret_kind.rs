// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

//! Advise when an attachment slot declares that it handles secret material
//! but its selector admits a Feature of any kind.
//!
//! This is the mirror of `secret-slot-declares-sensitive`. An entity
//! declares an attachment slot in two places: a Component or a Feature
//! declares the slots of its own attachment block under
//! `spec.featuresSchema`, and a Component's dependency socket declares,
//! under `spec.usesSchema.<socket>.featuresSchema`, the slots each
//! connection wired through that socket may fill. A slot takes the same
//! keys in both places. It may constrain which Feature can fill it with a
//! label selector, and it may separately declare `sensitive: true` to
//! record that whatever fills it handles secret material. The sibling
//! rule reads a slot whose selector pins the Feature kind to `secret`
//! while declaring no marker. This rule reads the other disagreement: a
//! slot that declares the marker while its selector does not pin the kind
//! to `secret`, so a Feature of another kind can fill a slot that says it
//! handles secret material. A slot with no selector is the plainest case
//! of it, and is reported with the rest. Both places are read, and a
//! socket's slot is reported naming its socket.
//!
//! The rule is a standard-catalog convention, not a constraint. It emits
//! a non-halting `warning`: nothing is rejected, and an enterprise
//! catalog that declares slots differently is free to.
//!
//! Scope and limits, both deliberate:
//!
//!   - Only a Component's sockets declare slots. A Feature's dependency
//!     socket admits a selector and an `inject` list and nothing else, so
//!     a Feature is read for its own block alone.
//!   - It reads the linted entity alone: re-declaring a slot on an
//!     extending entity replaces the inherited slot whole, so a slot an
//!     entity does not re-declare is read where it is declared.
//!   - A selector counts as pinning the kind exactly as the sibling rule
//!     reads it, through the same function: `kind=secret`, or a set
//!     membership whose only member is `secret`.

use aggrega_pdk_rust::{Diagnostic, LinterInput};

use crate::rules::secret_slot_declares_sensitive::{
    selector_pins_secret_kind, KIND_LABEL, SECRET_KIND,
};
use crate::{raw, sensitivity};

/// The rule's identifier, as the host dispatches it.
pub const RULE_ID: &str = "sensitive-slot-pins-secret-kind";

pub fn classify(input: &LinterInput) -> Vec<Diagnostic> {
    // Both entity kinds that can declare attachment slots.
    if input.entity_kind != "Component" && input.entity_kind != "Feature" {
        return vec![];
    }
    let proposed = raw::parse(&input.proposed);
    let Some(spec) = proposed.get("spec") else {
        return vec![];
    };

    // The entity's own slots first, then each socket's in socket order, so
    // the finding order is stable across runs of the same input.
    sensitivity::declared_slots(&input.entity_kind, spec)
        .into_iter()
        .filter(|declared| sensitivity::slot_declares_sensitive(declared.slot))
        .filter_map(|declared| {
            let selector = declared
                .slot
                .get("selector")
                .and_then(serde_json::Value::as_str);
            if selector.is_some_and(selector_pins_secret_kind) {
                return None;
            }
            Some(finding(declared.name, declared.socket, selector))
        })
        .collect()
}

/// Builds the finding for one slot. A socket's slot is named with its
/// socket, because the same slot name may be declared on the entity's own
/// block and on several sockets, and each is a separate declaration to fix.
fn finding(slot_name: &str, socket: Option<&str>, selector: Option<&str>) -> Diagnostic {
    let slot = match socket {
        None => format!("attachment slot {slot_name:?}"),
        Some(socket) => format!(
            "attachment slot {slot_name:?} of socket {socket:?}, filled by each connection wired \
             through it,"
        ),
    };
    let selector = match selector {
        None => "declares no selector".to_string(),
        Some(selector) => format!(
            "has a selector ({selector:?}) that does not pin {KIND_LABEL} to {SECRET_KIND:?}"
        ),
    };
    Diagnostic {
        rule_id: RULE_ID.to_string(),
        severity: "warn".to_string(),
        message: format!(
            "{slot} declares sensitive: true but {selector}, so a Feature of any kind can fill it. \
             The standard-catalog convention pairs sensitive: true with a selector pinning \
             {KIND_LABEL}={SECRET_KIND}, so that what the slot admits matches the handling it \
             declares."
        ),
        ..Default::default()
    }
}
