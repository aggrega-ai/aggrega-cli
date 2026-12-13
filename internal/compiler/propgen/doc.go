// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// Package propgen holds the generators the property tests draw their inputs
// from. It is a non-test package that only tests import, so no generator, and
// not the property-testing library behind them, reaches the compiler binary.
//
// Each generator pairs the input it draws with the value the contract says the
// code under test returns for that input. That expected value is an independent
// statement of the contract, written from the authored input alone: it never
// calls the function under test, and it never shares a helper with it, so a
// defect in the function cannot also move the expectation.
package propgen
