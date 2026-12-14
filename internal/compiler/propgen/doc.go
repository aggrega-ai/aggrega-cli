// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

// Package propgen holds the generators the property tests draw their inputs
// from, and the readers that turn the documents a test writes into what a build
// reads. It is a non-test package that only tests import, so no generator, and
// not the property-testing library behind them, reaches the compiler binary.
//
// Key, Wiring and Placements draw inputs alone: a property over them states
// what the code must do as a relation its outputs meet, or against a reference
// the test writes beside it. NestedCompositions and Cascades draw inputs alone
// as well, for a comparison of what the build computes from them with the
// model of the compiler in verification/, which is their expectation.
// Compositions and Attachments pair each input they
// draw with the value the contract says the build returns for it: the graph a
// composition's documents describe, and the Feature attachments each of its
// components holds, with where each of their leaves comes from. That expected
// value is an independent statement of the contract, written from the authored
// input alone: it never calls the code under test, and it never shares a helper
// with it, so a defect in the code cannot also move the expectation.
package propgen
