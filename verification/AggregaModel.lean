-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 Cognitio s.r.l.

import AggregaModel.OMap
import AggregaModel.Tree
import AggregaModel.IR
import AggregaModel.Record
import AggregaModel.Wiring
import AggregaModel.Theorems.Wiring
import AggregaModel.Emission
import AggregaModel.Theorems.Emission
import AggregaModel.Flatten
import AggregaModel.Theorems.Flatten
import AggregaModel.Cascade
import AggregaModel.Theorems.Cascade
import AggregaModel.Order
import AggregaModel.Theorems.Order

/-!
# AggregaModel

A Lean model of data the Aggrega compiler computes, with theorems about it. Its ordered map,
`OMap`, models the compiler's `types.OrderedMap`.

This file imports every module of the model. `AggregaModel.Audit`, the library's second root,
imports this file and fails the build when a theorem it lists is missing or rests on an axiom
beyond Lean's standard three, or when a module this file reaches declares an axiom.
-/
