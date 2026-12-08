// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// Package forgeunregisteredsentinel must NOT compile. It declares a check whose
// sentinel is an error no registration produced, which is the rule an author
// writes before registering its condition.
//
// It fails because a check's sentinel is the registered identity type: a rule
// carries a registered condition — its codes and its sentence — from the moment
// it is declared, so one without has nothing for a message to open with and no
// code for a diagnostic to name.
package forgeunregisteredsentinel

import (
	"errors"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
)

type view struct{}

// Unregistered declares the check over a plain error.
var Unregistered = constraint.Check[view, constraint.DocumentSubject]{
	Sentinel: errors.New("x"),
	Severity: constraint.SeverityFatal,
	Run:      func(view, constraint.DocumentSubject) []constraint.Objection { return nil },
}
