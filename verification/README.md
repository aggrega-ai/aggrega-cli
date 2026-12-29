# verification

A Lean model of the compiler's shared core, the theorems proved of it, and the record format that ties it to a
compiler build. The chapter [The Verified Core](https://github.com/aggrega-ai/aggrega-docs/blob/main/architecture/17-verified-core.md)
states what the theorems say and what they do not cover.

## What the folder holds

- `AggregaModel/`: the model and the theorems about it (`Theorems/`). `IR.lean`, `Wiring.lean`, `Emission.lean`,
  `Order.lean` and `OMap.lean` model the graph, its connections and what a build emits; `Tree.lean` holds the value
  trees attachments carry; `Flatten.lean` flattens the Aggregate documents a build read into one composition; and
  `Cascade.lean` assembles each component's attachments with their values and origins. `Theorems/Flatten.lean` and
  `Theorems/Cascade.lean` state what those two keep.
- `AggregaModel/Record.lean`: the capture record's layout and its reader. The Go side writes the record; the model
  reads it. Besides the graph's sections, the record holds the composition (the documents flattening read and the
  composition it built), the components each component's Component exports with the keys each lists, each component's
  placement, the cascade's inputs (the attachment names each component held before annotation expansion ran, the
  Release's boundary tree, the annotation side table and the Feature defaults) and the cascade (each component's
  contributions and attachments).
- `AggregaModel/Audit.lean`: the list of theorems, by full name. Building it fails when a listed theorem is not
  proved, rests on an axiom beyond `propext`, `Classical.choice` and `Quot.sound`, or when the model declares an
  axiom.
- `Main.lean`: `aggrega-model`, which reads a record and answers each section from the model: the composition, the
  connections, each component's attachment cascade and the build's verdict, beside the graph's sections.
- `Report.lean`: `aggrega-model-report`, which prints each listed theorem with its statement and axioms, the routes
  beyond a component's own connections, and what the flattening and cascade models take as given.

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

The comparison covers the flattened composition, the connections, each component's attachment cascade and the build's
verdict, and the graph's sections: nodes, edges, IR edges, pipes, uses, the stamp and the outputs. It cannot exercise the authority half of the cascade's ranking
(`Cascade.outranks`): on every record the compiler produces, the contributions to one leaf share one authority. A
module's component reads only its module's document, a root component reads only the root Aggregate, and the Release
writes infrastructure only. The theorem still states and proves the ranking.
