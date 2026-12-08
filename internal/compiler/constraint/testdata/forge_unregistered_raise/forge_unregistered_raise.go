// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// Package forgeunregisteredraise must NOT compile. Its check is declared over a
// registered identity, and its predicate raises under an error no registration
// produced, which is the second place an unregistered condition could enter.
//
// It fails because every raise takes the registered identity type, for the
// reason a check's sentinel does.
package forgeunregisteredraise

import (
	"errors"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// errRegistered is the check's own sentinel, registered with a short code in a
// band no condition this package links occupies.
var errRegistered = cerrors.Register("fixture-registered-rule", cerrors.Meta{
	ShortCode: "E9324",
	Message:   "registered rule",
})

type view struct{}

// RaisesUnregistered raises under a plain error.
var RaisesUnregistered = constraint.Check[view, constraint.DocumentSubject]{
	Sentinel: errRegistered,
	Severity: constraint.SeverityFatal,
	Run: func(_ view, s constraint.DocumentSubject) []constraint.Objection {
		return []constraint.Objection{s.Raise(errors.New("x"))}
	},
}
