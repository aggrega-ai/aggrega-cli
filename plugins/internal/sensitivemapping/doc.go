// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// Package sensitivemapping holds the rule a sourced provider applies to what a
// Recipe's or FeatureRecipe's valuesMapping binds when the render payload marks
// the mapping's output as depending on a value an author declared sensitive.
//
// The mark covers the mapping's output as a whole. A mapping's output keys are
// the mapping's own invention, so no declaration names one of them, and nothing
// tells which of them carries the value. So every input the mapping binds to a
// literal — a value the target writes into its output as it stands — is refused,
// and one refusal names every such input and quotes none of their values. A value
// the target evaluates when it deploys passes as written. What counts as such a
// value is the target's own syntax, so each provider decides it and hands this
// package the verdict, never the value.
//
// The package is linked by provider guest cores and imports nothing that reaches
// a WebAssembly runtime.
package sensitivemapping
