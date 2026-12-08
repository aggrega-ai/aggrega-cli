// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// Command embed_subject must COMPILE, and what it prints is the claim under
// test. A type declared outside the constraint package may embed
// constraint.Subject, which promotes the unexported seal method, so the
// compiler accepts the type as a subject. What it cannot do is populate an
// objection: the objection's fields are unexported, so the only objection it
// can hand back is the zero value, which reports no sentinel.
//
// The type declares its own Raise rather than using the promoted one, because
// the promoted Raise would be a call on the nil embedded interface. Embedding
// is what carries the seal, and the own Raise is what a would-be forger writes.
package main

import (
	"fmt"
	"os"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// errFabricated is the condition the would-be forger raises under: registered,
// because every raise takes a registered identity, with a short code in a band no
// condition this program links occupies.
var errFabricated = cerrors.Register("fixture-fabricated", cerrors.Meta{
	ShortCode: "E9323",
	Message:   "fabricated",
})

type embedder struct {
	constraint.Subject // embedded: carries the seal
}

func (embedder) Raise(cerrors.Identity, ...string) constraint.Objection {
	return constraint.Objection{}
}

// accepted is the compiler taking the embedding type as a subject.
var accepted constraint.Subject = embedder{}

func main() {
	objection := accepted.Raise(errFabricated, "detail")
	if objection.Sentinel() != nil {
		fmt.Println("sentinel-present")
		os.Exit(1)
	}
	fmt.Println("sentinel-absent")
}
