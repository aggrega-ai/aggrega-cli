// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package pipeline

import (
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// ErrPolicySettingsInvalid is the ABI-stable sentinel for a policy attachment
// whose operator-supplied with.settings does not satisfy the settings schema the
// attached plugin declares in its describe(). It is a build fault — a
// misconfigured attachment — surfaced before the plugin is dispatched, distinct
// from a policy verdict (a plugin that ran and rejected the build) and from a
// descriptor load fault (a plugin whose own self-report the host refuses). The
// wrapping error names the plugin, the offending settings key or path, and the
// schema's expectation, so the operator sees exactly which setting to fix. A
// build halts on it loudly rather than handing the plugin ill-shaped settings.
func ErrPolicySettingsInvalid() error { return errPolicySettingsInvalid }

var errPolicySettingsInvalid = cerrors.Register("policy-settings-invalid", cerrors.Meta{
	ShortCode: "E0018",
	Message:   "policy attachment settings do not satisfy the plugin's declared settings schema",
	RulePlace: cerrors.RuleOverAuthoredInput(),
})

// ErrAnnotationInjectionRejected is the ABI-stable sentinel for an
// annotation-transform plugin whose output the host refuses to apply: an
// injection naming a component coordinate the host did not supply as a target,
// or carrying a value that is not one an author could write on an annotation — a
// string, or an object of subkeys. The annotation-transform role is host-confined
// to adding annotations onto existing component coordinates; the wire shape
// admits nothing else, and an injection that reaches outside the supplied target
// set, or would remove or opt out of an annotation rather than add one, halts the
// build loudly rather than being silently absorbed. It is the annotation-role
// analogue of the label role's patch-confinement halt — the structural facet
// guarantee for the annotation-transform role.
func ErrAnnotationInjectionRejected() error { return errAnnotationInjectionRejected }

var errAnnotationInjectionRejected = cerrors.Register("annotation-injection-rejected", cerrors.Meta{
	ShortCode: "E0017",
	Message: "annotation-transform plugin output was rejected: an injection targets a component coordinate the host did not supply, " +
		"or carries a value that is not a string or an object of subkeys",
	RulePlace: cerrors.NotARule("A plugin returned an injection naming a component coordinate the host never supplied as a " +
		"target, or carrying a value no annotation takes. It reports a guest whose returned output does not conform to the " +
		"shape the annotation-transform role admits; nothing an author wrote decides it."),
})

// ErrAnnotationInjectionDuplicateTarget is the ABI-stable sentinel for an
// annotation-transform plugin whose output carries two injections that set one
// annotation key on one component: the same boundary path, component name and
// annotation key, whatever the two values are. Applying both would leave the
// later one standing, and the order the plugin reports its injections in is its
// own: the CEL engine and a Rego set order their decisions by value, a Rego array
// keeps author order, and the role takes one decision per annotation, so no
// ordering an author writes picks the survivor. The build halts rather
// than pick one, and the wrapping error names the component, the annotation key
// and the position of both injections, so whoever maintains the plugin or its
// policy can remove one.
func ErrAnnotationInjectionDuplicateTarget() error { return errAnnotationInjectionDuplicateTarget }

var errAnnotationInjectionDuplicateTarget = cerrors.Register("annotation-injection-duplicate-target", cerrors.Meta{
	ShortCode: "E0385",
	Message:   "annotation-transform plugin output was rejected: two injections set one annotation on one component",
	RulePlace: cerrors.NotARule("A plugin returned two injections naming one boundary path, component and annotation key. " +
		"It reports a guest whose returned output does not conform to the shape the annotation-transform role admits, " +
		"one injection for each annotation on a component; the check reads only that output."),
})
