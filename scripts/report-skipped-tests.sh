#!/usr/bin/env bash
# aggrega-cli/scripts/report-skipped-tests.sh — read one run of `go test -json`
# and fail on a test that skipped for a reason nobody listed.
#
# `go test` without -v prints no skipped test, so a green run does not say which
# tests ran. This reads the -json stream on standard input and prints each
# package's result line as the package finishes, the build output of a package
# that does not build, and the whole output of a failed or unfinished test; then
# one line per skipped test:
#     skipped: <package> <test>: <reason>
# where the reason is what the test logged before it skipped, on one line.
#
# Every skip must match a row of the expected list, a file of tab-separated
# columns (empty lines and lines starting with # are ignored):
#     package  test  part of the reason  why the skip is right
# The package is the import path. The test is a test's or subtest's full name; a
# trailing * matches every name starting with what precedes it. The third column
# must occur in the reason. The last is for the reader, and may not be empty.
#
# Usage:
#   go test -json ... | scripts/report-skipped-tests.sh --part NAME --expected FILE [--used OUT]
#   scripts/report-skipped-tests.sh --self-test
#   scripts/report-skipped-tests.sh --help
#
#   --part NAME      names the run in the messages
#   --expected FILE  the expected list
#   --used OUT       receives the rows of the list that matched a skip, as they
#                    are written there, so that a caller running the tests in
#                    parts can find a row no part matched
#
# Run it under `set -o pipefail`, which keeps go test's own failure.
#
# Exit status: 0 every package passed and every skip is listed; 1 a package
# failed, did not build or did not finish, or a skip is not listed; 2 an argument
# it cannot use, a malformed list, or an input holding no go test event.
set -euo pipefail

usage() { sed -n '2,/^# it cannot use, a malformed list/p' "$0" | sed 's/^# \{0,1\}//'; }
refuse() { printf 'report-skipped-tests: %s\n' "$*" >&2; exit 2; }

read -r -d '' program <<'PY' || true
import json
import re
import sys

part, expected, used_out = sys.argv[1:4]
sys.stdin.reconfigure(encoding="utf-8", errors="replace")
sys.stdout.reconfigure(encoding="utf-8", errors="replace")


def refuse(message):
    print("report-skipped-tests: " + message, file=sys.stderr)
    sys.exit(2)


rows = []
try:
    with open(expected, encoding="utf-8") as listing:
        for number, line in enumerate(listing, 1):
            line = line.rstrip("\n")
            if not line.strip() or line.startswith("#"):
                continue
            columns = line.split("\t")
            if len(columns) != 4 or not all(column.strip() for column in columns):
                refuse("%s:%d: a row is four non-empty tab-separated columns" % (expected, number))
            rows.append((line, columns))
except OSError as error:
    refuse("cannot read the expected list: %s" % error)


def emit(text):
    sys.stdout.write(text)
    sys.stdout.flush()


result_line = re.compile(r"(ok|FAIL|\?)\s")
events = 0
failed = False
# Output not yet printed, by package and then by test; "" is the package's own.
outputs = {}
unfinished = set()
skips = []


def dump(package):
    for test, lines in outputs.get(package, {}).items():
        # The package's result lines are already printed.
        emit("".join(line for line in lines if test or not result_line.match(line)))


for raw in sys.stdin:
    try:
        event = json.loads(raw)
        action = event["Action"]
    except (ValueError, TypeError, KeyError):
        emit(raw)
        continue
    events += 1
    package = event.get("Package", "")
    test = event.get("Test", "")
    output = event.get("Output", "")
    if action == "build-output":
        emit(output)
    elif action == "build-fail":
        failed = True
    elif action == "start":
        unfinished.add(package)
    elif action == "output":
        outputs.setdefault(package, {}).setdefault(test, []).append(output)
        if not test and result_line.match(output):
            emit(output)
    elif test and action in ("pass", "skip"):
        lines = outputs.get(package, {}).pop(test, [])
        if action == "skip":
            logged = (line.strip() for line in "".join(lines).splitlines())
            reason = " ".join(line for line in logged if line and not line.startswith(("=== ", "--- ")))
            skips.append((package, test, reason))
    elif test and action == "fail":
        failed = True
    elif not test and action in ("pass", "fail", "skip"):
        unfinished.discard(package)
        if action == "fail":
            failed = True
            dump(package)
        outputs.pop(package, None)

if events == 0:
    refuse("part %s: the input holds no go test event" % part)

for package in sorted(unfinished):
    failed = True
    dump(package)
    emit("::error::part %s: %s did not finish\n" % (part, package))

used = set()
unlisted = []
for package, test, reason in sorted(skips):
    emit("skipped: %s %s: %s\n" % (package, test, reason))
    matching = [
        line
        for line, (row_package, row_test, row_reason, _) in rows
        if row_package == package
        and (test.startswith(row_test[:-1]) if row_test.endswith("*") else test == row_test)
        and row_reason in reason
    ]
    used.update(matching)
    if not matching:
        unlisted.append((package, test, reason))

for package, test, reason in unlisted:
    emit("::error::part %s: unlisted skip: %s %s: %s\n" % (part, package, test, reason))
emit("part %s: %d skipped, %d of them unlisted\n" % (part, len(skips), len(unlisted)))

if used_out:
    try:
        with open(used_out, "w", encoding="utf-8") as out:
            out.writelines(line + "\n" for line, _ in rows if line in used)
    except OSError as error:
        refuse("cannot write the used rows: %s" % error)

sys.exit(1 if failed or unlisted else 0)
PY

# self_test runs this script over streams recorded from go test -json, holding
# each to its exit status and to what it must print.
self_test() {
  local dir bad=0
  dir="$(mktemp -d)"
  # shellcheck disable=SC2064 # the directory is known now
  trap "rm -rf '$dir'" EXIT

  cat > "$dir/passed" <<'STREAM'
{"Action":"start","Package":"example.test/m/ok"}
{"Action":"run","Package":"example.test/m/ok","Test":"TestPasses"}
{"Action":"output","Package":"example.test/m/ok","Test":"TestPasses","Output":"=== RUN   TestPasses\n"}
{"Action":"output","Package":"example.test/m/ok","Test":"TestPasses","Output":"--- PASS: TestPasses (0.00s)\n"}
{"Action":"pass","Package":"example.test/m/ok","Test":"TestPasses","Elapsed":0}
{"Action":"output","Package":"example.test/m/ok","Output":"PASS\n"}
{"Action":"output","Package":"example.test/m/ok","Output":"ok  \texample.test/m/ok\t0.006s\n"}
{"Action":"pass","Package":"example.test/m/ok","Elapsed":0.007}
STREAM
  cat > "$dir/failed" <<'STREAM'
{"Action":"start","Package":"example.test/m/bad"}
{"Action":"run","Package":"example.test/m/bad","Test":"TestFails"}
{"Action":"output","Package":"example.test/m/bad","Test":"TestFails","Output":"=== RUN   TestFails\n"}
{"Action":"output","Package":"example.test/m/bad","Test":"TestFails","Output":"    a_test.go:3: context line\n"}
{"Action":"output","Package":"example.test/m/bad","Test":"TestFails","Output":"    a_test.go:3: got 1, want 2\n"}
{"Action":"output","Package":"example.test/m/bad","Test":"TestFails","Output":"--- FAIL: TestFails (0.00s)\n"}
{"Action":"fail","Package":"example.test/m/bad","Test":"TestFails","Elapsed":0}
{"Action":"output","Package":"example.test/m/bad","Output":"FAIL\n"}
{"Action":"output","Package":"example.test/m/bad","Output":"FAIL\texample.test/m/bad\t0.007s\n"}
{"Action":"fail","Package":"example.test/m/bad","Elapsed":0.008}
STREAM
  cat > "$dir/skipped" <<'STREAM'
{"Action":"start","Package":"example.test/m/skip"}
{"Action":"run","Package":"example.test/m/skip","Test":"TestSkips"}
{"Action":"output","Package":"example.test/m/skip","Test":"TestSkips","Output":"=== RUN   TestSkips\n"}
{"Action":"run","Package":"example.test/m/skip","Test":"TestSkips/case"}
{"Action":"output","Package":"example.test/m/skip","Test":"TestSkips/case","Output":"=== RUN   TestSkips/case\n"}
{"Action":"output","Package":"example.test/m/skip","Test":"TestSkips/case","Output":"    a_test.go:3: the tool is not installed\n"}
{"Action":"output","Package":"example.test/m/skip","Test":"TestSkips/case","Output":"--- SKIP: TestSkips/case (0.00s)\n"}
{"Action":"skip","Package":"example.test/m/skip","Test":"TestSkips/case","Elapsed":0}
{"Action":"output","Package":"example.test/m/skip","Test":"TestSkips","Output":"--- PASS: TestSkips (0.00s)\n"}
{"Action":"pass","Package":"example.test/m/skip","Test":"TestSkips","Elapsed":0}
{"Action":"output","Package":"example.test/m/skip","Output":"PASS\n"}
{"Action":"output","Package":"example.test/m/skip","Output":"ok  \texample.test/m/skip\t0.030s\n"}
{"Action":"pass","Package":"example.test/m/skip","Elapsed":0.031}
STREAM
  cat > "$dir/unbuilt" <<'STREAM'
{"ImportPath":"example.test/m/brk [example.test/m/brk.test]","Action":"build-output","Output":"brk/a_test.go:3:26: undefined: undefined\n"}
{"ImportPath":"example.test/m/brk [example.test/m/brk.test]","Action":"build-fail"}
{"Action":"start","Package":"example.test/m/brk"}
{"Action":"output","Package":"example.test/m/brk","Output":"FAIL\texample.test/m/brk [build failed]\n"}
{"Action":"fail","Package":"example.test/m/brk","Elapsed":0,"FailedBuild":"example.test/m/brk [example.test/m/brk.test]"}
STREAM
  : > "$dir/empty"

  printf 'example.test/m/skip\tTestSkips/*\tis not installed\tthe self-test lists it\n' > "$dir/listed.tsv"
  printf 'example.test/m/skip\tTestSkips\tis not installed\tanother test name\n' > "$dir/other.tsv"

  # expect NAME STREAM LIST STATUS [TEXT...]: the run over STREAM with LIST exits
  # STATUS and prints every TEXT.
  expect() {
    local name="$1" stream="$2" list="$3" want="$4" got=0 text
    shift 4
    bash "$0" --part self-test --expected "$dir/$list" --used "$dir/used" \
      < "$dir/$stream" > "$dir/out" 2>&1 || got=$?
    if [ "$got" != "$want" ]; then
      echo "FAIL $name: exit $got, want $want"; sed 's/^/    /' "$dir/out"; bad=1; return
    fi
    for text in "$@"; do
      if ! grep -qF -- "$text" "$dir/out"; then
        echo "FAIL $name: the output lacks: $text"; sed 's/^/    /' "$dir/out"; bad=1; return
      fi
    done
    echo "ok   $name"
  }

  expect 'all passed' passed listed.tsv 0 'example.test/m/ok'
  expect 'one failed' failed listed.tsv 1 'context line' 'got 1, want 2' '--- FAIL: TestFails'
  expect 'one listed skip' skipped listed.tsv 0 \
    'skipped: example.test/m/skip TestSkips/case: a_test.go:3: the tool is not installed'
  if ! cmp -s "$dir/used" "$dir/listed.tsv"; then echo 'FAIL one listed skip: --used lacks the matched row'; bad=1; fi
  expect 'one unlisted skip' skipped other.tsv 1 'unlisted skip: example.test/m/skip TestSkips/case'
  expect 'a package that does not build' unbuilt listed.tsv 1 'undefined: undefined' '[build failed]'
  expect 'empty input' empty listed.tsv 2
  return "$bad"
}

part="" expected="" used=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    --help|-h) usage; exit 0 ;;
    --self-test) [ "$#" = 1 ] || refuse "--self-test takes no other argument"; self_test; exit ;;
    --part|--expected|--used)
      [ "$#" -ge 2 ] && [ -n "$2" ] || refuse "$1 needs a value"
      case "$1" in
        --part) part="$2" ;;
        --expected) expected="$2" ;;
        --used) used="$2" ;;
      esac
      shift 2 ;;
    *) refuse "unknown argument $1 (--help says what it takes)" ;;
  esac
done
[ -n "$part" ] || refuse "--part is required"
[ -n "$expected" ] || refuse "--expected is required"

exec python3 -I -c "$program" "$part" "$expected" "$used"
