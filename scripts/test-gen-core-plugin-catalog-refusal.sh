#!/usr/bin/env bash
# aggrega-cli/scripts/test-gen-core-plugin-catalog-refusal.sh
#
# Holds gen-core-plugin-catalog.sh to refusing a rewrite of an existing version
# directory whose content would change. The generator runs in a throwaway tree
# laid out like the repositories it expects (a CLI checkout beside a hub), with a
# stand-in `go` and a stand-in aggrega binary that write fixed entities, so no
# guest is built and nothing outside the throwaway tree is read or written.
#
# Cases: (1) an existing version directory with altered bytes is refused, named,
# and left byte-identical; (2) identical bytes regenerate and leave the tree
# byte-identical; (3) a version with no directory yet is written, and the stale
# directory of another version is removed as before.
set -euo pipefail
HERE="$(cd "$(dirname "$0")" && pwd)"
ROOT="$(mktemp -d)"
trap 'rm -rf "$ROOT"' EXIT

CLI="$ROOT/aggrega-cli"
HUB="$ROOT/aggrega-hub"
OUT="$HUB/aggrega-catalog/plugin"
mkdir -p "$CLI/scripts/lib" "$CLI/internal/wasm/embedded/published-only" \
  "$HUB/plugin-overlays/importer" "$HUB/plugin-overlays/governance" "$OUT" "$ROOT/bin"
cp "$HERE/gen-core-plugin-catalog.sh" "$CLI/scripts/"
cp "$HERE/lib/core-plugins.sh" "$CLI/scripts/lib/"
printf 'governance\temb\t-\t-\t\t\nimporter\tpub\t-\t-\t\tno\n' > "$CLI/internal/wasm/embedded/embedded-plugins.tsv"
echo overlay > "$HUB/plugin-overlays/governance/emb.yaml"
echo overlay > "$HUB/plugin-overlays/importer/pub.yaml"
echo guest | gzip > "$CLI/internal/wasm/embedded/published-only/pub.wasm.gz"

# The stand-in `go build -o BIN ...` writes BIN, a script that stands in for the
# aggrega binary: gen-catalog writes <output-dir>/<socket>/<name>/$STUB_VERSION/plugin.yaml
# holding $STUB_BODY and prints `generated <path>`, as the real one does.
cat > "$ROOT/bin/go" <<'GO'
#!/usr/bin/env bash
while [ "$#" -gt 0 ]; do
  [ "$1" = -o ] && { out="$2"; break; }
  shift
done
cat > "$out" <<'BIN'
#!/usr/bin/env bash
dir=""; mode=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    --output-dir) dir="$2"; shift ;;
    --from-embedded) mode=embedded ;;
  esac
  shift
done
if [ "$mode" = embedded ]; then socket=governance; name=emb; else socket=importer; name=pub; fi
mkdir -p "$dir/$socket/$name/$STUB_VERSION"
printf '%s\n' "$STUB_BODY" > "$dir/$socket/$name/$STUB_VERSION/plugin.yaml"
echo "generated $dir/$socket/$name/$STUB_VERSION/plugin.yaml"
BIN
chmod +x "$out"
GO
chmod +x "$ROOT/bin/go"

run() { ( cd "$CLI" && PATH="$ROOT/bin:$PATH" STUB_VERSION="$1" STUB_BODY="$2" bash scripts/gen-core-plugin-catalog.sh ) ; }
snapshot() { ( cd "$OUT" && find . -type f | LC_ALL=C sort | xargs -r sha256sum ); }
fail() { echo "FAIL: $*" >&2; exit 1; }

# Seed: a first generation into an empty output directory writes both entities.
run 1.0.0 original >/dev/null 2>&1 || fail "the first generation into an empty output directory failed"
[ "$(cat "$OUT/governance/emb/1.0.0/plugin.yaml")" = original ] || fail "the first generation did not write the entity"

# Case 2: identical bytes regenerate, the tree byte-identical.
before="$(snapshot)"
run 1.0.0 original >/dev/null 2>&1 || fail "regenerating identical bytes was refused"
[ "$before" = "$(snapshot)" ] || fail "regenerating identical bytes changed the tree"

# Case 1: altered bytes in an existing version directory are refused.
echo altered > "$OUT/governance/emb/1.0.0/plugin.yaml"
before="$(snapshot)"
if err="$(run 1.0.0 original 2>&1 >/dev/null)"; then fail "a changed existing version directory was not refused"; fi
case "$err" in *"$OUT/governance/emb/1.0.0"*) ;; *) fail "the refusal does not name the directory: $err" ;; esac
[ "$before" = "$(snapshot)" ] || fail "the refused run changed the output directory"
[ "$(cat "$OUT/governance/emb/1.0.0/plugin.yaml")" = altered ] || fail "the planted file was rewritten"

# Case 3: a different version only is written; the older directory is cleared as before.
run 2.0.0 original >/dev/null 2>&1 || fail "a new version was refused"
[ -f "$OUT/governance/emb/2.0.0/plugin.yaml" ] || fail "the new version directory was not written"
[ -f "$OUT/importer/pub/2.0.0/plugin.yaml" ] || fail "the unembedded entity of the new version was not written"
[ ! -e "$OUT/governance/emb/1.0.0" ] || fail "the stale version directory was kept"

echo PASS
