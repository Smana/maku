#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# hack/stable.sh against a fake gh: it writes the file for a release that is old enough and uncorrected,
# and refuses a young one (unless it is a security fix), a corrected one and a missing
# proof of the upgrade.
set -euo pipefail
cd "$(dirname "$0")/.."
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
cat > "$tmp/gh" <<'EOF2'
#!/usr/bin/env bash
case "$2" in
  */releases/tags/*) echo "2027-01-10T00:00:00Z" ;;
  */releases\?*) printf 'v0.70.1\nv0.70.0\nv0.69.0\n' ;;
esac
EOF2
chmod +x "$tmp/gh"
run=https://github.com/Smana/maku/actions/runs/123
name() { GH="$tmp/gh" NOW=$(date -d "$1" +%s) STABLE_FILE="$tmp/stable.json" bash hack/stable.sh "${@:2}"; }
refuses() { if out=$(name "${@:2}" 2>&1); then echo "FAIL: passed: ${*:2}" >&2; exit 1; fi; grep -qF "$1" <<<"$out" || { echo "FAIL: want \"$1\": $out" >&2; exit 1; }; }
name 2027-01-18T00:00:00Z v0.70.1 v0.65.0 "$run"
[ "$(jq -c . "$tmp/stable.json")" = '{"version":"v0.70.1","date":"2027-01-18","from":"v0.65.0","upgradeRun":"'"$run"'"}' ] ||
  { echo "FAIL: $(cat "$tmp/stable.json")" >&2; exit 1; }
refuses 'is 6 days old' 2027-01-16T12:00:00Z v0.70.1 v0.65.0 "$run"
SECURITY=1 name 2027-01-16T12:00:00Z v0.70.1 v0.65.0 "$run"
refuses 'v0.70.1 corrects v0.70.0' 2027-01-18T00:00:00Z v0.70.0 v0.65.0 "$run"
refuses "the upgrade test's run" 2027-01-18T00:00:00Z v0.70.1 v0.65.0 'it passed on my laptop'
echo "==> stable_test: ok"
