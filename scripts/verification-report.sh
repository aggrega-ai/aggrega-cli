#!/usr/bin/env bash
# aggrega-cli/scripts/verification-report.sh — print one Markdown report of what
# the Lean model of the compiler's core proves and what the comparison of the
# compiler to that model covered, from a run it makes itself.
#
# It runs, in this order, from the repository root:
#   1. `lake build` in verification/, which checks every proof and runs the
#      audit that refuses an unproven theorem;
#   2. the report executable, `lake exe aggrega-model-report`, which prints each
#      theorem the audit lists with its statement and its axioms, the routes
#      the theorems do not cover or cover as declared routes, and what the
#      flattening and cascade models take as given;
#   3. the bridge tests, `go test -tags verification -run '^TestDifferentialModel'
#      -count=1 -timeout 120m -json ./cmd/aggrega`, which hold the compiler to
#      the model over the example corpus and over generated inputs, and take
#      tens of minutes. They compare the flattened composition, the
#      connections, each component's attachment cascade and the build's
#      verdict, and the graph's sections: nodes, edges, IR edges, pipes, uses,
#      the stamp and the outputs;
#   4. a summary that reads the `differential:` line each bridge test logs: the
#      records it compared and the sections it compared. A halting Release
#      compares only the sections its build reached, so the counts are what the
#      lines give and not a count of every section of every Release.
#
# The report goes to standard output, as Markdown: the aggrega-cli commit and
# whether the working tree differs from it, the Lean toolchain, the theorems, the
# routes, what the flattening and cascade models take as given, and the counts
# per bridge test. Progress and failures go to standard error. Run it with lake,
# lean, go, jq and git on the PATH; with no lake there, the elan in ELAN_HOME, or
# in ~/.elan, is used. The bridge needs the compiler binary and the sibling
# repositories the verification tests name.
#
# On a failed step it names the step on standard error and exits with that
# step's code; for a failed bridge test it prints the failing test and its
# output. A bridge that logs no `differential:` line fails the report.
#
# Usage:
#   scripts/verification-report.sh
#   scripts/verification-report.sh --help
#
# Exits 0 when the report was printed, the code of the first failed step
# otherwise, and 2 for an argument it cannot use.
set -euo pipefail

case "${1:-}" in
  -h|--help) sed -n '2,/^# otherwise, and 2 for an argument it cannot use\.$/p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
  '') ;;
  *) echo "verification-report.sh: no argument besides --help (see --help)" >&2; exit 2 ;;
esac

root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"

if ! command -v lake >/dev/null 2>&1; then
  PATH="${ELAN_HOME:-$HOME/.elan}/bin:$PATH"
  export PATH
fi

work="$(mktemp -d)"
trap 'rm -rf -- "$work"' EXIT

# step NAME COMMAND... runs the command with its output kept in
# $work/NAME.out, and on failure prints the step's name and output on standard
# error and exits with the step's code.
step() {
  local name="$1"; shift
  echo "verification-report: $name" >&2
  local rc=0
  "$@" >"$work/$name.out" 2>"$work/$name.err" || rc=$?
  if [ "$rc" -ne 0 ]; then
    echo "verification-report: the step '$name' failed with exit code $rc" >&2
    tail -n 60 "$work/$name.out" >&2
    tail -n 60 "$work/$name.err" >&2
    return "$rc"
  fi
}

lake_build() { (cd verification && lake build); }
lake_report() { (cd verification && lake exe aggrega-model-report); }
bridge() {
  go test -tags verification -run '^TestDifferentialModel' -count=1 -timeout 120m -json ./cmd/aggrega \
    >"$work/bridge.json"
}

step lake-build lake_build || exit $?
step model-report lake_report || exit $?

bridge_rc=0
echo "verification-report: bridge tests" >&2
bridge 2>"$work/bridge.err" || bridge_rc=$?
if [ "$bridge_rc" -ne 0 ]; then
  echo "verification-report: the step 'bridge tests' failed with exit code $bridge_rc" >&2
  # The failing tests, each with the output it wrote.
  jq -rs '
    [.[] | select(.Action == "fail" and .Test != null) | .Test] as $failed
    | ($failed | unique[]) as $t
    | "--- FAIL: \($t)\n" + ([.[] | select(.Test == $t and .Action == "output") | .Output] | join(""))
  ' "$work/bridge.json" >&2 2>/dev/null || true
  tail -n 40 "$work/bridge.err" >&2
  jq -rj 'select(.Action == "output" and .Test == null) | .Output' "$work/bridge.json" 2>/dev/null | tail -n 40 >&2 || true
  exit "$bridge_rc"
fi

# The differential lines: one per bridge test.
counts="$(jq -r 'select(.Action == "output") | .Output
  | capture("differential: (?<test>[^:]+): (?<records>[0-9]+) records, (?<sections>[0-9]+) sections compared") // empty
  | "| `\(.test)` | \(.records) | \(.sections) |"' "$work/bridge.json")"
if [ -z "$counts" ]; then
  echo "verification-report: the bridge tests passed and logged no 'differential:' line" >&2
  exit 1
fi

commit="$(git rev-parse HEAD)"
if [ -n "$(git status --porcelain)" ]; then
  tree="the working tree differs from it"
else
  tree="the working tree matches it"
fi
toolchain="$(tr -d '\n' <verification/lean-toolchain), $(cd verification && lake env lean --version | head -n 1)"

{
  echo "## Verification report"
  echo
  echo "- aggrega-cli commit: \`$commit\` ($tree)"
  echo "- Lean toolchain: \`$toolchain\`"
  echo
  cat "$work/model-report.out"
  echo
  echo "### What the comparison covered"
  echo
  echo "| Bridge test | Records compared | Sections compared |"
  echo "| --- | --- | --- |"
  echo "$counts"
  echo
  echo "The tests compare the flattened composition, the connections, each component's attachment cascade and the build's verdict, and the graph's sections: nodes, edges, IR edges, pipes, uses, the stamp and the outputs. A Release whose build halts compares the sections its build reached; the counts are the lines the tests logged."
}
