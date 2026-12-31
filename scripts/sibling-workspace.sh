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
# --github-env is the same for a step of a GitHub Actions job, and reads what it
# is given from the environment: SIBLING_SCHEMAS, SIBLING_PDK and SIBLING_ABI,
# each non-empty when the run names that repository, whose checkout then stands in
# GITHUB_WORKSPACE under the repository's name. It writes the workspace under
# RUNNER_TEMP, prints for each of the three modules the version go.mod requires
# and the directory go reads it from, fails when a named repository's module is
# read from anywhere but its checkout, and only then appends GOWORK to the file
# GITHUB_ENV names, which the job's later steps run with. With none of the three
# set it does nothing.
#
# go.mod may require a version of a named repository that nobody has published
# yet, the checkout being the commit the version will name. What runs with
# GOWORK=off reads that version all the same: --github-env puts it in the module
# cache from the checkout's HEAD commit, and says so. It does this only when go,
# with the environment's own proxy settings, cannot resolve the version, and only
# when the module and its go.mod have the sums go.sum records; otherwise it
# fails, naming both sums, and the module cache holds nothing of that checkout.
# Both messages carry go's reason, which tells a version nobody has published
# from a proxy that does not answer. The checkout itself is left as it is.
#
# --required-version prints the version of REPOSITORY's module that go.mod
# requires, reading go.mod alone: it asks no network.
#
# Usage:
#   scripts/sibling-workspace.sh DIR REPOSITORY=PATH [REPOSITORY=PATH ...]
#   scripts/sibling-workspace.sh --github-env
#   scripts/sibling-workspace.sh --required-version REPOSITORY
#   scripts/sibling-workspace.sh --self-test
#   scripts/sibling-workspace.sh --help
#
# Exit status: 0 the file is written or the version printed, or --github-env was
# given no repository; 1 --github-env found a named module read from elsewhere or
# could not serve its unpublished version as go.sum records it, or go could not
# say; 2 no repository named to DIR, an unknown one, one named twice, a PATH or a
# checkout holding no such module, an environment --github-env cannot use, or an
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

# required_version MODULE — the version of MODULE that go.mod requires.
required_version() {
  local json version
  json="$(GOWORK=off go mod edit -json "$root/go.mod")" || return 1
  version="$(awk -F'"' -v module="$1" '
    $2 == "Require" { inside = 1; next }
    inside && /^\t\]/ { inside = 0 }
    inside && $2 == "Path" { path = $4 }
    inside && $2 == "Version" && path == module { print $4 }
  ' <<< "$json")"
  [ -n "$version" ] || { echo "sibling-workspace: go.mod requires no $1" >&2; return 1; }
  echo "$version"
}

# replaced MODULE — whether go.mod replaces MODULE, whose required version go
# then never reads.
replaced() {
  local json
  json="$(GOWORK=off go mod edit -json "$root/go.mod")" || return 1
  awk -F'"' -v module="$1" '
    $2 == "Replace" { inside = 1; next }
    inside && /^\t\]/ { inside = 0 }
    inside && $2 == "Old" { old = 1; next }
    inside && old && $2 == "Path" { if ($4 == module) found = 1; old = 0 }
    END { exit !found }
  ' <<< "$json"
}

# json_field NAME — the first string value of NAME in the JSON on standard
# input, which go prints one field a line. It comes out as one line of text: an
# escaped quote is a quote again, a line end a blank.
json_field() {
  awk -v name="$1" '
    !seen && match($0, "^[ \t]*\"" name "\": \"") {
      value = substr($0, RSTART + RLENGTH)
      sub(/",?$/, "", value)
      gsub(/\\n(\\t)*/, " ", value)
      gsub(/\\"/, "\"", value)
      print value
      seen = 1
    }'
}

# fetch_module MODULE VERSION — go mod download -json, from a folder that holds
# no module, so that neither a go.mod nor a go.sum takes part. The caller sets
# the environment that says where from.
fetch_module() { (cd "$scratch/empty" && GOWORK=off go mod download -json "$1@$2"); }

# serve_unpublished REPOSITORY — when go cannot resolve the version go.mod
# requires of REPOSITORY's module, put it in the module cache from the
# checkout's HEAD commit, holding it to go.sum first.
serve_unpublished() {
  local name="$1" module version repository sub tag commit json unresolved field line want got
  module="$(module_of "$name")"
  version="$(required_version "$module")" || return 1
  ! replaced "$module" || return 0
  ! json="$(fetch_module "$module" "$version")" || return 0
  unresolved="go resolves no published copy: $(json_field Error <<< "$json")"

  sub="$(subdirectory_of "$name")"
  tag="$version"
  repository="${checkout[$name]}"
  if [ "$sub" != . ]; then
    tag="$sub/$version"
    repository="${repository%/"$sub"}"
  fi
  # The tag go resolves the version by stands in a scratch repository: one left
  # in the checkout would change what git describe says there.
  rm -rf "$scratch/repository"
  git init --quiet --bare "$scratch/repository" \
    && git -C "$scratch/repository" fetch --quiet --no-tags --update-shallow "$repository" HEAD \
    && git -C "$scratch/repository" tag "$tag" FETCH_HEAD \
    && commit="$(git -C "$scratch/repository" rev-parse FETCH_HEAD)" || return 1
  printf '[url "file://%s"]\n\tinsteadOf = https://github.com/aggrega-ai/%s\n' \
    "$scratch/repository" "$name" > "$scratch/gitconfig"

  # Into a module cache of its own first: what go.sum does not record never
  # reaches the one the builds read.
  rm -rf "$scratch/modules"
  if ! json="$(GIT_CONFIG_GLOBAL="$scratch/gitconfig" GIT_CONFIG_NOSYSTEM=1 GOPROXY=direct GONOPROXY=none \
      GONOSUMDB=github.com/aggrega-ai GOFLAGS=-modcacherw GOMODCACHE="$scratch/modules" \
      fetch_module "$module" "$version")"; then
    echo "sibling-workspace: go cannot read $module $version from $repository: $(json_field Error <<< "$json")" >&2
    return 1
  fi
  for field in Sum GoModSum; do
    line="$version"
    [ "$field" = Sum ] || line="$version/go.mod"
    got="$(json_field "$field" <<< "$json")"
    want="$(awk -v module="$module" -v version="$line" '$1 == module && $2 == version { print $3 }' "$root/go.sum")"
    if [ -z "$got" ] || [ "$got" != "$want" ]; then
      echo "sibling-workspace: $module $line of $repository (commit $commit) is not what go.sum records:" \
        "the checkout has ${got:-no sum}, go.sum ${want:-no line for it}; $unresolved" >&2
      return 1
    fi
  done

  if ! json="$(GOPROXY="file://$scratch/modules/cache/download" GONOPROXY=none \
      GONOSUMDB=github.com/aggrega-ai fetch_module "$module" "$version")"; then
    echo "sibling-workspace: go cannot put $module $version of $repository in the module cache:" \
      "$(json_field Error <<< "$json")" >&2
    return 1
  fi
  echo "served $module $version from $repository (commit $commit): $unresolved"
}

# write_workspace DIR — write DIR/go.work from what read_siblings filled, and
# print its path.
write_workspace() {
  local dir="$1" name version file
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

# show_modules — where go reads each module under GOWORK; fails when one that
# read_siblings filled is read from anywhere but its checkout.
show_modules() {
  local name module version dir status=0
  echo "GOWORK=$GOWORK"
  for name in "${repositories[@]}"; do
    module="$(module_of "$name")"
    version="$(go -C "$root" list -m -f '{{.Version}}' "$module")" || return 1
    dir="$(go -C "$root" list -m -f '{{.Dir}}' "$module")" || return 1
    echo "go list -m: $module $version ${dir:-(not downloaded)}"
    if [ -n "${checkout[$name]:-}" ] && [ "$dir" != "${checkout[$name]}" ]; then
      echo "sibling-workspace: $module is not read from ${checkout[$name]}" >&2
      status=1
    fi
  done
  return "$status"
}

github_env() {
  local name variable file given=()
  for name in "${repositories[@]}"; do
    variable="SIBLING_${name#aggrega-}"
    variable="${variable^^}"
    [ -z "${!variable:-}" ] || given+=("$name")
  done
  [ "${#given[@]}" -gt 0 ] || return 0
  for variable in GITHUB_ENV GITHUB_WORKSPACE RUNNER_TEMP; do
    [ -n "${!variable:-}" ] || refuse "--github-env needs $variable, and it is unset or empty"
  done
  local -a arguments=()
  for name in "${given[@]}"; do arguments+=("$name=$GITHUB_WORKSPACE/$name"); done
  read_siblings "${arguments[@]}"
  scratch="$(mktemp -d)"
  trap 'rm -rf "$scratch"' EXIT
  mkdir "$scratch/empty"
  for name in "${given[@]}"; do serve_unpublished "$name" || exit 1; done
  file="$(write_workspace "$RUNNER_TEMP/workspace")"
  export GOWORK="$file"
  show_modules || exit 1
  echo "GOWORK=$file" >> "$GITHUB_ENV"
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

  # A runner as --github-env reads it: the checkouts in one folder, and the
  # files a job's steps hand on.
  export GITHUB_WORKSPACE="$dir/beside" RUNNER_TEMP="$dir/temp" GITHUB_ENV="$dir/github-env"
  # runner STATUS PDK ABI SCHEMAS — --github-env with those values given.
  runner() {
    : > "$GITHUB_ENV"
    rm -rf "$RUNNER_TEMP"
    SIBLING_PDK="$2" SIBLING_ABI="$3" SIBLING_SCHEMAS="$4" run "$1" --github-env
  }
  untouched() { [ ! -s "$GITHUB_ENV" ] && [ ! -e "$RUNNER_TEMP/workspace" ]; }

  if runner 0 '' '' '' && [ ! -s "$dir/out" ] && untouched; then
    echo "ok   runner, no sibling given"
  else
    fail "runner, no sibling given"
  fi
  if runner 0 '' some-commit '' && [ "$(cat "$GITHUB_ENV")" = "GOWORK=$RUNNER_TEMP/workspace/go.work" ] \
    && reads "$RUNNER_TEMP/workspace/go.work" aggrega-abi "$dir/beside/aggrega-abi/go" \
    && grep -qF "github.com/aggrega-ai/aggrega-abi/go v0.1.0 $dir/beside/aggrega-abi/go" "$dir/out" \
    && grep -qF "github.com/aggrega-ai/aggrega-pdk/go v0.1.0 $dir/released/aggrega-pdk" "$dir/out"; then
    echo "ok   runner, one sibling given"
  else
    fail "runner, one sibling given"
  fi
  mv "$dir/beside/aggrega-pdk" "$dir/aside"
  if runner 2 some-commit some-commit '' && grep -q 'holds no module' "$dir/out" && untouched; then
    echo "ok   runner, a given sibling not checked out"
  else
    fail "runner, a given sibling not checked out"
  fi
  mv "$dir/aside" "$dir/beside/aggrega-pdk"
  # A go that reports another directory than the workspace names.
  mkdir -p "$dir/stub"
  printf '#!/bin/sh\necho /elsewhere\n' > "$dir/stub/go"
  chmod +x "$dir/stub/go"
  if PATH="$dir/stub:$PATH" runner 1 '' some-commit '' && [ ! -s "$GITHUB_ENV" ]; then
    echo "ok   runner, a module read from elsewhere"
  else
    fail "runner, a module read from elsewhere"
  fi
  refused "no repository named"
  refused "an unknown repository" "aggrega-hub=$dir/beside/aggrega-abi"
  refused "a path holding no such module" "aggrega-abi=$dir/beside/aggrega-abi" "aggrega-pdk=$dir/beside/aggrega-schemas"
  refused "a path that does not exist" "aggrega-schemas=$dir/nowhere"
  refused "a repository named twice" "aggrega-abi=$dir/beside/aggrega-abi" "aggrega-abi=$dir/beside/aggrega-abi"

  # A module at a version go.mod requires: published, a proxy holds it; not
  # published, only the checkout the run was given does.
  export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 GIT_TERMINAL_PROMPT=0
  export GOENV=off GOSUMDB=off GOFLAGS=-modcacherw
  unset GOPRIVATE GONOPROXY GONOSUMDB
  local commit=(-c user.name=self-test -c user.email=self-test@example.test -c commit.gpgsign=false)
  # repository DIR NAME TEXT — a git repository holding NAME's module.
  repository() {
    local sub
    sub="$(subdirectory_of "$2")"
    mkdir -p "$1/$sub"
    printf 'module %s\n\ngo 1.24.0\n' "$(module_of "$2")" > "$1/$sub/go.mod"
    printf 'package sibling\n\n// %s\n' "$3" > "$1/$sub/sibling.go"
    git init --quiet "$1" && git -C "$1" add . && git -C "$1" "${commit[@]}" commit --quiet -m "$3"
  }
  # download REPOSITORY NAME VERSION CACHE — the go.sum lines of NAME's module at
  # VERSION as REPOSITORY holds it, left in the module cache CACHE.
  download() {
    local module tag sub json
    module="$(module_of "$2")"
    sub="$(subdirectory_of "$2")"
    tag="$3"
    [ "$sub" = . ] || tag="$sub/$3"
    git -C "$1" tag -f "$tag" > /dev/null
    printf '[url "file://%s"]\n\tinsteadOf = https://github.com/aggrega-ai/%s\n' "$1" "$2" > "$dir/gitconfig"
    mkdir -p "$dir/empty"
    json="$(cd "$dir/empty" && GIT_CONFIG_GLOBAL="$dir/gitconfig" GOMODCACHE="$4" GOPROXY=direct \
      GOWORK=off go mod download -json "$module@$3")" || return 1
    awk -F'"' -v m="$module" -v v="$3" \
      '$2 == "Sum" { sum = $4 } $2 == "GoModSum" { mod = $4 } END { print m, v, sum; print m, v "/go.mod", mod }' <<< "$json"
  }

  mkdir -p "$dir/unpublished/cli/scripts" "$dir/unpublished/runner"
  cp "$0" "$dir/unpublished/cli/scripts/sibling-workspace.sh"
  script="$dir/unpublished/cli/scripts/sibling-workspace.sh"
  export GITHUB_WORKSPACE="$dir/unpublished/runner"
  {
    printf 'module example.test/cli\n\ngo 1.24.0\n\n'
    for name in "${repositories[@]}"; do printf 'require %s v0.2.0\n' "$(module_of "$name")"; done
  } > "$dir/unpublished/cli/go.mod"
  : > "$dir/go.sum"
  for name in "${repositories[@]}"; do
    repository "$dir/source/$name" "$name" "the commit of the run"
    # A checkout as a job has it: one commit deep, at no branch.
    git clone --quiet --depth 1 "file://$dir/source/$name" "$GITHUB_WORKSPACE/$name"
    git -C "$GITHUB_WORKSPACE/$name" checkout --quiet --detach
    download "$dir/source/$name" "$name" v0.2.0 "$dir/expected" >> "$dir/go.sum" || fail "fixture: $name"
  done

  # fresh PROXY — go.sum as recorded and an empty module cache; go is served by
  # PROXY and nothing else.
  fresh() {
    cp "$dir/go.sum" "$dir/unpublished/cli/go.sum"
    rm -rf "$dir/modcache"
    export GOMODCACHE="$dir/modcache" GOPROXY="$1"
  }
  # held NAME — NAME's module at v0.2.0 is read offline, outside any workspace.
  held() {
    GOWORK=off GOPROXY=off go -C "$dir/unpublished/cli" list -m -f '{{.Dir}}' "$(module_of "$1")" 2> /dev/null | grep -q .
  }
  mkdir -p "$dir/no-proxy"

  fresh "file://$dir/no-proxy"
  if run 0 --required-version aggrega-pdk && [ "$(cat "$dir/out")" = v0.2.0 ] && [ ! -e "$dir/modcache/cache/download" ]; then
    echo "ok   the required version, asking nobody"
  else
    fail "the required version, asking nobody"
  fi
  if runner 0 some-commit some-commit some-commit \
    && held aggrega-pdk && held aggrega-abi && held aggrega-schemas \
    && grep -qF "served github.com/aggrega-ai/aggrega-pdk/go v0.2.0 from $GITHUB_WORKSPACE/aggrega-pdk" "$dir/out" \
    && grep -F "served github.com/aggrega-ai/aggrega-schemas v0.2.0 from $GITHUB_WORKSPACE/aggrega-schemas" "$dir/out" \
      | grep -q 'go resolves no published copy: .*no such file or directory' \
    && [ -z "$(git -C "$GITHUB_WORKSPACE/aggrega-pdk" tag)$(git -C "$GITHUB_WORKSPACE/aggrega-schemas" tag)" ]; then
    echo "ok   runner, an unpublished version served from its checkout"
  else
    fail "runner, an unpublished version served from its checkout"
  fi

  # The published copy differs from the checkout, and go.sum records it.
  repository "$dir/published/aggrega-abi" aggrega-abi "the published release"
  : > "$dir/published.sum"
  for name in "${repositories[@]}"; do
    sub="$dir/source/$name"
    [ "$name" != aggrega-abi ] || sub="$dir/published/$name"
    download "$sub" "$name" v0.2.0 "$dir/proxy" >> "$dir/published.sum" || fail "fixture: published $name"
  done
  fresh "file://$dir/proxy/cache/download"
  cp "$dir/published.sum" "$dir/unpublished/cli/go.sum"
  if runner 0 '' some-commit '' && ! grep -q served "$dir/out" \
    && grep -q 'the published release' "$dir/modcache/$(module_of aggrega-abi)@v0.2.0/sibling.go"; then
    echo "ok   runner, a published version left alone"
  else
    fail "runner, a published version left alone"
  fi

  # wrong LINE LABEL PROXY REASON — one go.sum line of aggrega-pdk, the module's
  # or its go.mod's, records another sum than the checkout has. The message says
  # with REASON why go took nothing from PROXY.
  wrong() {
    local module recorded actual
    module="$(module_of aggrega-pdk)"
    actual="$(awk -v m="$module" -v v="$1" '$1 == m && $2 == v { print $3 }' "$dir/go.sum")"
    recorded=h1:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=
    fresh "$3"
    awk -v m="$module" -v v="$1" -v s="$recorded" '$1 == m && $2 == v { $3 = s } { print }' "$dir/go.sum" \
      > "$dir/unpublished/cli/go.sum"
    if runner 1 some-commit some-commit some-commit && [ ! -s "$GITHUB_ENV" ] && ! held aggrega-pdk \
      && grep -F "$module $1" "$dir/out" | grep -F "$actual" | grep -F "$recorded" \
        | grep -q "go resolves no published copy: .*$4"; then
      echo "ok   runner, $2"
    else
      fail "runner, $2"
    fi
  }
  wrong v0.2.0 "a checkout go.sum does not record" "file://$dir/no-proxy" 'no such file or directory'
  wrong v0.2.0/go.mod "a go.mod go.sum does not record" "file://$dir/no-proxy" 'no such file or directory'
  # Nothing listens on port 1.
  wrong v0.2.0 "a proxy that does not answer" http://127.0.0.1:1 'connection refused'
  return "$bad"
}

case "${1:-}" in
  --help|-h) usage ;;
  --required-version)
    [ "$#" = 2 ] || refuse "--required-version takes one REPOSITORY"
    module="$(module_of "$2")" || refuse "$2 is not a repository this module takes a Go module from"
    required_version "$module"
    ;;
  --self-test) [ "$#" = 1 ] || refuse "--self-test takes no other argument"; self_test ;;
  --github-env) [ "$#" = 1 ] || refuse "--github-env takes no argument"; github_env ;;
  -*) refuse "unknown argument $1 (--help says what it takes)" ;;
  '') refuse "name DIR and at least one REPOSITORY=PATH (--help says which)" ;;
  *)
    target="$1"
    shift
    read_siblings "$@"
    write_workspace "$target"
    ;;
esac
