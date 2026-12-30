#!/usr/bin/env bash
# aggrega-cli/scripts/sibling-workspace.sh — build this module against checkouts
# of the Aggrega repositories it takes Go modules from.
#
# go.mod requires released versions of aggrega-schemas and of the Go modules of
# aggrega-pdk and aggrega-abi. This writes DIR/go.work, a Go workspace that uses
# this checkout and replaces the module of each named repository with the one in
# the checkout at PATH; a repository that is not named stays at the release
# go.mod requires. It prints the file's path, to be given to go as GOWORK:
#
#   GOWORK="$(scripts/sibling-workspace.sh /tmp/w aggrega-abi=../aggrega-abi)" scripts/build.sh
#
# The workspace reaches what go builds with that GOWORK. The WebAssembly guests
# the binary embeds are built with GOWORK=off whatever it is, against the
# releases go.mod requires.
#
#   REPOSITORY        the module PATH holds
#   aggrega-schemas   github.com/aggrega-ai/aggrega-schemas at PATH
#   aggrega-pdk       github.com/aggrega-ai/aggrega-pdk/go at PATH/go
#   aggrega-abi       github.com/aggrega-ai/aggrega-abi/go at PATH/go
#
# --show prints, for each of the three modules, the version go.mod requires and
# the directory go reads it from under the GOWORK of the environment, and fails
# when a named repository's module is read from anywhere but its checkout.
#
# Usage:
#   scripts/sibling-workspace.sh DIR REPOSITORY=PATH [REPOSITORY=PATH ...]
#   scripts/sibling-workspace.sh --show REPOSITORY=PATH [REPOSITORY=PATH ...]
#   scripts/sibling-workspace.sh --self-test
#   scripts/sibling-workspace.sh --help
#
# Exit status: 0 the file is written, or every named module is read from its
# checkout; 1 --show found one that is not, or go could not say; 2 no repository
# named, an unknown one, one named twice, a PATH holding no such module, or an
# argument it cannot use, with nothing written.
set -euo pipefail

usage() { sed -n '2,/^# argument it cannot use, with nothing written/p' "$0" | sed 's/^# \{0,1\}//'; }
refuse() { printf 'sibling-workspace: %s\n' "$*" >&2; exit 2; }

root="$(cd "$(dirname "$0")/.." && pwd)"
repositories=(aggrega-schemas aggrega-pdk aggrega-abi)

module_of() {
  case "$1" in
    aggrega-schemas) echo github.com/aggrega-ai/aggrega-schemas ;;
    aggrega-pdk) echo github.com/aggrega-ai/aggrega-pdk/go ;;
    aggrega-abi) echo github.com/aggrega-ai/aggrega-abi/go ;;
    *) return 1 ;;
  esac
}

# The directory of a repository's checkout that holds its Go module.
subdirectory_of() {
  case "$1" in
    aggrega-schemas) echo . ;;
    *) echo go ;;
  esac
}

# directive GO_MOD NAME — the value of the file's first NAME line.
directive() { awk -v name="$2" '$1 == name { gsub(/"/, "", $2); print $2; exit }' "$1"; }

declare -A checkout=()

# read_siblings REPOSITORY=PATH... — fill checkout with each named module's
# directory, refusing the whole set at the first argument it cannot use.
read_siblings() {
  local argument name path module dir
  [ "$#" -gt 0 ] || refuse "name at least one REPOSITORY=PATH (--help says which)"
  for argument in "$@"; do
    case "$argument" in
      *=?*) ;;
      *) refuse "$argument is not REPOSITORY=PATH" ;;
    esac
    name="${argument%%=*}"
    path="${argument#*=}"
    module="$(module_of "$name")" || refuse "$name is not a repository this module takes a Go module from"
    [ -z "${checkout[$name]:-}" ] || refuse "$name is named twice"
    dir="$path/$(subdirectory_of "$name")"
    [ -f "$dir/go.mod" ] && [ "$(directive "$dir/go.mod" module)" = "$module" ] \
      || refuse "$path holds no module $module"
    checkout[$name]="$(cd "$dir" && pwd -P)"
  done
}

write_workspace() {
  local dir="$1" name version file
  shift
  read_siblings "$@"
  # go refuses a workspace whose go line is below that of a module it takes.
  version="$(
    {
      directive "$root/go.mod" go
      for name in "${!checkout[@]}"; do directive "${checkout[$name]}/go.mod" go; done
    } | sort -V | tail -n 1
  )"
  mkdir -p "$dir"
  file="$(cd "$dir" && pwd -P)/go.work"
  {
    printf 'go %s\n\nuse "%s"\n\n' "$version" "$root"
    for name in "${repositories[@]}"; do
      [ -z "${checkout[$name]:-}" ] || printf 'replace %s => "%s"\n' "$(module_of "$name")" "${checkout[$name]}"
    done
  } > "$file"
  echo "$file"
}

show() {
  local name module version dir status=0
  read_siblings "$@"
  echo "GOWORK=${GOWORK:-}"
  for name in "${repositories[@]}"; do
    module="$(module_of "$name")"
    version="$(go -C "$root" list -m -f '{{.Version}}' "$module")" || exit 1
    dir="$(go -C "$root" list -m -f '{{.Dir}}' "$module")" || exit 1
    echo "go list -m: $module $version ${dir:-(not downloaded)}"
    if [ -n "${checkout[$name]:-}" ] && [ "$dir" != "${checkout[$name]}" ]; then
      echo "sibling-workspace: $module is not read from ${checkout[$name]}" >&2
      status=1
    fi
  done
  return "$status"
}

self_test() {
  local dir script bad=0 name sub
  dir="$(mktemp -d)"
  # shellcheck disable=SC2064
  trap "rm -rf '$dir'" EXIT
  dir="$(cd "$dir" && pwd -P)"
  export GOPROXY=off GOFLAGS='' GOTOOLCHAIN=local

  # A checkout of this module's shape, whose go.mod stands the releases in
  # released/, and one checkout of each sibling in beside/.
  mkdir -p "$dir/cli/scripts"
  cp "$0" "$dir/cli/scripts/sibling-workspace.sh"
  script="$dir/cli/scripts/sibling-workspace.sh"
  {
    printf 'module example.test/cli\n\ngo 1.24.0\n\n'
    for name in "${repositories[@]}"; do
      printf 'require %s v0.1.0\nreplace %s => ../released/%s\n' "$(module_of "$name")" "$(module_of "$name")" "$name"
    done
  } > "$dir/cli/go.mod"
  for name in "${repositories[@]}"; do
    sub="$(subdirectory_of "$name")"
    mkdir -p "$dir/released/$name" "$dir/beside/$name/$sub"
    printf 'module %s\n\ngo 1.24.0\n' "$(module_of "$name")" > "$dir/released/$name/go.mod"
    printf 'module %s\n\ngo 1.24.1\n' "$(module_of "$name")" > "$dir/beside/$name/$sub/go.mod"
  done

  fail() { echo "FAIL $1"; [ ! -s "$dir/out" ] || sed 's/^/    /' "$dir/out"; bad=1; }
  # run STATUS ARGUMENT... — whether the script exits STATUS; its output in out.
  run() {
    local want="$1" got=0
    shift
    bash "$script" "$@" > "$dir/out" 2>&1 || got=$?
    [ "$got" = "$want" ]
  }
  # reads WORKSPACE REPOSITORY DIRECTORY — whether go reads the module there.
  reads() {
    [ "$(GOWORK="$1" go -C "$dir/cli" list -m -f '{{.Dir}}' "$(module_of "$2")")" = "$3" ]
  }
  # refused NAME ARGUMENT... — exit 2 and no file written.
  refused() {
    local label="$1"
    shift
    if run 2 "$dir/refused" "$@" && [ ! -e "$dir/refused" ]; then echo "ok   $label"; else fail "$label"; fi
  }

  local one="$dir/one/go.work" all="$dir/all/go.work"
  if run 0 "$dir/one" "aggrega-abi=$dir/beside/aggrega-abi" && [ "$(cat "$dir/out")" = "$one" ] \
    && reads "$one" aggrega-abi "$dir/beside/aggrega-abi/go" \
    && reads "$one" aggrega-pdk "$dir/released/aggrega-pdk" \
    && reads "$one" aggrega-schemas "$dir/released/aggrega-schemas"; then
    echo "ok   one sibling"
  else
    fail "one sibling"
  fi
  if run 0 "$dir/all" "aggrega-pdk=$dir/beside/aggrega-pdk" "aggrega-abi=$dir/beside/aggrega-abi" \
      "aggrega-schemas=$dir/beside/aggrega-schemas" && [ "$(cat "$dir/out")" = "$all" ] \
    && reads "$all" aggrega-abi "$dir/beside/aggrega-abi/go" \
    && reads "$all" aggrega-pdk "$dir/beside/aggrega-pdk/go" \
    && reads "$all" aggrega-schemas "$dir/beside/aggrega-schemas"; then
    echo "ok   three siblings"
  else
    fail "three siblings"
  fi
  if GOWORK="$one" run 0 --show "aggrega-abi=$dir/beside/aggrega-abi" \
    && grep -qF "github.com/aggrega-ai/aggrega-abi/go v0.1.0 $dir/beside/aggrega-abi/go" "$dir/out"; then
    echo "ok   show names the checkout"
  else
    fail "show names the checkout"
  fi
  if GOWORK=off run 1 --show "aggrega-abi=$dir/beside/aggrega-abi"; then
    echo "ok   show fails on a module read from elsewhere"
  else
    fail "show fails on a module read from elsewhere"
  fi
  refused "no repository named"
  refused "an unknown repository" "aggrega-hub=$dir/beside/aggrega-abi"
  refused "a path holding no such module" "aggrega-abi=$dir/beside/aggrega-abi" "aggrega-pdk=$dir/beside/aggrega-schemas"
  refused "a path that does not exist" "aggrega-schemas=$dir/nowhere"
  refused "a repository named twice" "aggrega-abi=$dir/beside/aggrega-abi" "aggrega-abi=$dir/beside/aggrega-abi"
  return "$bad"
}

case "${1:-}" in
  --help|-h) usage ;;
  --self-test) [ "$#" = 1 ] || refuse "--self-test takes no other argument"; self_test ;;
  --show) shift; show "$@" ;;
  -*) refuse "unknown argument $1 (--help says what it takes)" ;;
  '') refuse "name DIR and at least one REPOSITORY=PATH (--help says which)" ;;
  *) write_workspace "$@" ;;
esac
