# verification

A Lean model of the compiler's shared core, the theorems proved of it, and the record format that ties it to a
compiler build. The chapter [The Verified Core](https://github.com/aggrega-ai/aggrega-docs/blob/main/architecture/17-verified-core.md)
states what the theorems say and what they do not cover.

## What the folder holds

- `AggregaModel/`: the model (`IR.lean`, `Wiring.lean`, `Emission.lean`, `Order.lean`, `OMap.lean`) and the theorems
  about it (`Theorems/`).
- `AggregaModel/Record.lean`: the capture record's layout and its reader. The Go side writes the record; the model
  reads it.
- `AggregaModel/Audit.lean`: the list of theorems, by full name. Building it fails when a listed theorem is not
  proved, rests on an axiom beyond `propext`, `Classical.choice` and `Quot.sound`, or when the model declares an
  axiom.
- `Main.lean`: `aggrega-model`, which reads a record and answers each section from the model.
- `Report.lean`: `aggrega-model-report`, which prints each listed theorem with its statement and axioms.

## Build

Install the pinned toolchain with `scripts/pinned-elan.sh` (its `--help` states the steps), then:

```bash
cd verification
lake build
lake exe aggrega-model-report
```

`lake build` checks every proof and runs the audit; a warning fails it.

## Compare the model to the compiler

The tests whose names begin `TestDifferentialModel`, in `cmd/aggrega`, build Releases with the compiler under the
`verification` build tag and compare what the build captured with the model's answer. `scripts/verification-report.sh`
runs the proofs, the report and these tests, and prints one Markdown report; `scripts/verification-report.sh --help`
states its contract.
