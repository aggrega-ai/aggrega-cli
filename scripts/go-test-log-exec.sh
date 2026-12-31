#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 Cognitio s.r.l.
#
# aggrega-cli/scripts/go-test-log-exec.sh — a `go test -exec` wrapper that keeps,
# for each package, the test log of its binary: every file it opened or stat'd,
# every environment variable it read. The toolchain reads that log itself to
# decide whether a cached result is still valid; this keeps it for a tool that
# wants to know what a package's tests read.
#
# Usage:
#   AGGREGA_TEST_LOG_DIR=<dir> go test -exec <this script> <packages>
#
# A package in directory /a/b writes <dir>/a/b/testlog.txt, with the directory's
# symbolic links resolved. It exits 2 with no test binary given, with
# AGGREGA_TEST_LOG_DIR unset, or when the directory cannot be made; otherwise
# with the test binary's own status.
#
# The toolchain runs a test binary as `<exec> <binary> <flags>...` with the
# package's own directory as the working directory, and passes no test-log flag
# of its own when -exec is set, so a run under this wrapper is never served from
# the test cache.
#
# - The binary replaces this process, so a test that runs its own binary again
#   finds it.
# - The flag goes last: the toolchain passes flags only.
# - The log is keyed on the directory, not the binary's name, which is <pkg>.test
#   and repeats across a tree; and the directory is mirrored under the log root,
#   not flattened into one name, so two packages never share a log.
set -uo pipefail

if [ "$#" -lt 1 ]; then
  # shellcheck disable=SC2016  # the backticks are words of the message
  printf 'go-test-log-exec.sh: no test binary given; this script is only meaningful as `go test -exec`\n' >&2
  exit 2
fi

# Refused rather than defaulted: a default would write the logs where their
# reader does not look, and every package would seem not to have run.
if [ -z "${AGGREGA_TEST_LOG_DIR:-}" ]; then
  printf 'go-test-log-exec.sh: AGGREGA_TEST_LOG_DIR is unset, so there is nowhere to write the test log\n' >&2
  exit 2
fi

bin="$1"
shift

dir="$(pwd -P)"
logdir="$AGGREGA_TEST_LOG_DIR$dir"

if ! mkdir -p "$logdir"; then
  printf 'go-test-log-exec.sh: could not create %s, so the test log for %s cannot be collected\n' "$logdir" "$dir" >&2
  exit 2
fi

exec "$bin" "$@" -test.testlogfile="$logdir/testlog.txt"
