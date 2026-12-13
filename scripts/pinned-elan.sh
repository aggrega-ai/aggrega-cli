#!/usr/bin/env bash
# aggrega-cli/scripts/pinned-elan.sh — install elan, the Lean toolchain manager,
# at one pinned release, checked against the SHA-256 pinned here, into a
# directory of the caller's, and install the Lean toolchain a project names from
# its release archive, checked the same way. The full-checks workflow's
# lean-model job and a contributor's setup both install Lean through this script
# and never through one the machine happens to carry.
#
#   install <dir>
#       Fetches the elan release archive for this machine's platform from the
#       elan project's GitHub release below, and refuses it, before anything in
#       it runs, unless its SHA-256 is the one pinned here for that platform,
#       naming both digests. It then runs the elan-init inside it to install
#       elan into <dir> (ELAN_HOME), with no toolchain and no change to any
#       shell profile, and refuses an installed elan that does not report the
#       pinned release. <dir> must be absent or empty, so whatever is used from
#       it is what this run installed. A platform with no pinned digest is
#       refused, naming it, before anything is fetched. On success it prints, on
#       standard output and nothing else, one line,
#           ELAN_HOME=<dir>
#       for the caller to put in the environment of every later command that
#       runs elan, lean or lake: the elan it installed, and the lean and lake it
#       puts in <dir>/bin, find their toolchains through it. Everything else it
#       reports goes to standard error.
#
#   toolchain <dir> <lean-toolchain-file>
#       Installs the Lean toolchain the file names, into the elan at <dir>,
#       which install made. elan does not check the SHA-256 of a toolchain
#       archive it downloads, so this fetches the archive itself from the Lean
#       project's GitHub release, refuses it unless its SHA-256 is the one
#       pinned here for that release and this platform, naming both digests,
#       unpacks it under <dir>/archives and links it with `elan toolchain link`
#       under the name the file gives. The file's content is
#       leanprover/lean4:v<version>; a release with no digest pinned here, or a
#       platform with none, is refused, naming it, before anything is fetched.
#       A toolchain already linked is left as it is. On success it prints, on
#       standard output and nothing else, the toolchain's name.
#
# Which toolchain a project uses is not decided here: the project's
# lean-toolchain file names it, and moving to another release adds that
# release's digests below.
#
# It runs curl, sha256sum, tar, zstd, uname and the fetched elan, and nothing else
# beside the shell's own utilities.
#
# Usage:
#   scripts/pinned-elan.sh install <dir>
#   scripts/pinned-elan.sh toolchain <dir> <lean-toolchain-file>
#   scripts/pinned-elan.sh --help
#
# Exits 0 when it did what it was asked, 1 when it could not, and 2 for an
# argument it cannot use.
set -euo pipefail

# elan v4.5.0, from the elan project's GitHub release. One SHA-256 per platform
# asset elan-<triple>.tar.gz, each the digest the release API reports for that
# asset. The project publishes no checksum file beside them. An archive with any
# other digest is refused before anything in it runs; moving to another release
# changes the version and every digest.
ELAN_VERSION=4.5.0
ELAN_RELEASES=https://github.com/leanprover/elan/releases/download

# elan_platform MACHINE — print the target triple the elan archive for MACHINE
# (uname -s/uname -m) is published under, and the SHA-256 pinned for it, or fail
# for a machine with none pinned.
elan_platform() {
  case "$1" in
    Linux/x86_64)
      echo "x86_64-unknown-linux-gnu 797beeb1244d07a6887942f85b32b5c03339c5a69adbb24ffa6ca747eb6bd5e4" ;;
    Linux/aarch64)
      echo "aarch64-unknown-linux-gnu bcbd317af7c5b6a14c55cbaa601045f4bd2513ec36ae38cc0764bd894e270695" ;;
    *) return 1 ;;
  esac
}

# Lean toolchain releases, from the Lean project's GitHub releases, one SHA-256
# per release and platform asset lean-<version>-<suffix>.tar.zst, each the digest
# the release API reports for that asset.
LEAN_RELEASES=https://github.com/leanprover/lean4/releases/download

# lean_platform MACHINE VERSION — print the asset suffix the toolchain archive
# for MACHINE is published under, and the SHA-256 pinned for VERSION on it, or
# fail for a machine or a release with none pinned.
lean_platform() {
  case "$2/$1" in
    4.36.0/Linux/x86_64)
      echo "linux 2b7ab1ed8b92d2e6abfaf41344823b510064dbc9c0260cac73eb496ab2dea6eb" ;;
    4.36.0/Linux/aarch64)
      echo "linux_aarch64 35471998152191ef809418ce5bf61f8fc5f209e5e3be05b48bdc4949fdb3e726" ;;
    *) return 1 ;;
  esac
}

refuse() { printf 'pinned-elan: %s\n' "$*" >&2; exit 1; }
usage_error() { printf 'pinned-elan: %s\n' "$*" >&2; exit 2; }

# fetch_checked URL DEST DIGEST LABEL — download URL to DEST and refuse, removing
# it, unless its SHA-256 is DIGEST.
fetch_checked() {
  local url="$1" dest="$2" pinned="$3" label="$4" actual
  curl -sSfL --proto '=https' --tlsv1.2 --retry 3 -o "$dest" "$url"
  actual="$(sha256sum < "$dest")"
  actual="${actual%% *}"
  if [ "$actual" != "$pinned" ]; then
    rm -f -- "$dest"
    refuse "$url has SHA-256 $actual, not $pinned, the digest this script pins for $label; refusing to use it"
  fi
  echo "elan: $url, SHA-256 $actual, the pinned digest" >&2
}

install_elan() {
  local dir="$1" machine platform triple pinned url archive reported
  machine="$(uname -s)/$(uname -m)"
  if ! platform="$(elan_platform "$machine")"; then
    refuse "elan $ELAN_VERSION is pinned here for Linux/x86_64 and Linux/aarch64 only, and this machine is $machine: no digest is pinned for its archive, so none is fetched"
  fi
  triple="${platform%% *}"
  pinned="${platform#* }"
  if [ -e "$dir" ] && [ -n "$(find "$dir" -mindepth 1 -print -quit)" ]; then
    refuse "$dir is not empty: elan is installed only into an absent or empty directory, so nothing found there is used"
  fi
  mkdir -p "$dir"
  dir="$(cd "$dir" && pwd -P)"

  url="$ELAN_RELEASES/v$ELAN_VERSION/elan-$triple.tar.gz"
  archive="$dir/elan-$triple.tar.gz"
  fetch_checked "$url" "$archive" "$pinned" "$triple"
  mkdir "$dir/unpack"
  tar -xzf "$archive" -C "$dir/unpack"
  rm -f -- "$archive"
  ELAN_HOME="$dir" "$dir/unpack/elan-init" -y --no-modify-path --default-toolchain none >&2
  rm -rf -- "$dir/unpack"

  reported="$(ELAN_HOME="$dir" "$dir/bin/elan" --version 2>/dev/null)" ||
    refuse "the elan installed at $dir/bin did not report its version"
  case "$reported" in
    "elan $ELAN_VERSION "*|"elan $ELAN_VERSION") ;;
    *) refuse "the elan installed at $dir/bin reports ${reported:-nothing}, not $ELAN_VERSION" ;;
  esac
  echo "elan: $reported, installed at $dir/bin" >&2
  printf 'ELAN_HOME=%s\n' "$dir"
}

install_toolchain() {
  local dir="$1" file="$2" name version machine platform suffix pinned url archive target
  [ -x "$dir/bin/elan" ] || refuse "$dir holds no elan: run install for it first"
  [ -f "$file" ] || refuse "$file is not a file"
  name="$(tr -d '[:space:]' < "$file")"
  case "$name" in
    leanprover/lean4:v[0-9]*.[0-9]*.[0-9]*) version="${name#leanprover/lean4:v}" ;;
    *) refuse "$file names ${name:-nothing}, not a release of the form leanprover/lean4:v<version>" ;;
  esac
  machine="$(uname -s)/$(uname -m)"
  if ! platform="$(lean_platform "$machine" "$version")"; then
    refuse "Lean $version has no SHA-256 pinned here for $machine: no digest is pinned for its archive, so none is fetched"
  fi
  suffix="${platform%% *}"
  pinned="${platform#* }"
  dir="$(cd "$dir" && pwd -P)"
  if ELAN_HOME="$dir" "$dir/bin/elan" toolchain list 2>/dev/null | grep -qxF -- "$name"; then
    echo "elan: $name is already linked" >&2
    printf '%s\n' "$name"
    return 0
  fi

  target="$dir/archives/lean-$version-$suffix"
  url="$LEAN_RELEASES/v$version/lean-$version-$suffix.tar.zst"
  mkdir -p "$dir/archives"
  archive="$dir/archives/lean-$version-$suffix.tar.zst"
  fetch_checked "$url" "$archive" "$pinned" "Lean $version on $machine"
  rm -rf -- "$target"
  tar --zstd -xf "$archive" -C "$dir/archives"
  rm -f -- "$archive"
  [ -x "$target/bin/lean" ] || refuse "the archive for Lean $version holds no $target/bin/lean"
  ELAN_HOME="$dir" "$dir/bin/elan" toolchain link "$name" "$target" >&2
  echo "elan: $name linked to $target" >&2
  printf '%s\n' "$name"
}

case "${1:-}" in
  -h|--help) sed -n '2,/^# argument it cannot use\.$/p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
  install)
    [ "$#" = 2 ] && [ -n "$2" ] || usage_error "install takes the directory to install elan into"
    install_elan "$2"
    ;;
  toolchain)
    [ "$#" = 3 ] && [ -n "$2" ] && [ -n "$3" ] || usage_error "toolchain takes the elan directory and the lean-toolchain file"
    install_toolchain "$2" "$3"
    ;;
  '') usage_error "name what to do: install or toolchain (see --help)" ;;
  *) usage_error "unknown command: $1 (see --help)" ;;
esac
