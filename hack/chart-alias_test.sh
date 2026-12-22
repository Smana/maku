#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
#
# hack/chart-alias.sh publishes a chart under its former name: the same chart but its name and one line
# of its notes, so an install that upgrades under the old name renders the same objects.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
fail() { echo "FAIL: $*" >&2; exit 1; }

for notes in with without; do
  src="$tmp/$notes/new"
  mkdir -p "$src/templates"
  printf 'apiVersion: v2\nname: new\nversion: 1.2.3\n' >"$src/Chart.yaml"
  printf 'kind: ConfigMap\napiVersion: v1\nmetadata: {name: x, labels: {v: "{{ .Chart.Version }}"}}\n' >"$src/templates/cm.yaml"
  [[ $notes == without ]] || printf '{{ .Release.Name }} is installed.\n' >"$src/templates/NOTES.txt"
  bash "$here/chart-alias.sh" "$src" old "$tmp/$notes/old" "old is published until v9."
  diff -r -x Chart.yaml -x NOTES.txt "$src" "$tmp/$notes/old" || fail "$notes notes: the alias differs by more than its name and its notice"
  diff <(sed 's/^name: new$/name: old/' "$src/Chart.yaml") "$tmp/$notes/old/Chart.yaml" || fail "$notes notes: Chart.yaml differs by more than its name"
  {
    echo "DEPRECATED: the chart old is now new, with the same values: oci://ghcr.io/smana/charts/new. old is published until v9."
    cat "$src/templates/NOTES.txt" 2>/dev/null || true
  } | diff - "$tmp/$notes/old/templates/NOTES.txt" || fail "$notes notes: the notice"
  diff <(helm template r "$src" | grep -v '^# Source') <(helm template r "$tmp/$notes/old" | grep -v '^# Source') || fail "$notes notes: the objects differ"
done
if bash "$here/chart-alias.sh" "$tmp/with/new" new "$tmp/x" y 2>/dev/null; then fail "an alias of a chart's own name was made"; fi
if bash "$here/chart-alias.sh" "$tmp/with/new" old "$tmp/with/old" y 2>/dev/null; then fail "an existing directory was written over"; fi
echo "==> chart-alias_test: ok"
