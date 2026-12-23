#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# hack/site-stale.sh names a product read more than 45 days ago and a record without the current month.
set -euo pipefail
cd "$(dirname "$0")/.."
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
echo '{"open": {"products": [{"name": "Maku"}, {"name": "Old", "checked": "2026-12-01"}]},
  "hosted": {"products": [{"name": "Edge", "checked": "2026-12-02"}]},
  "gate": {"products": [{"name": "Judge", "checked": "2026-12-02"}]}}' > "$tmp/compare.json"
echo '{"months": [{"month": "2027-01"}, {"month": "2026-12"}]}' > "$tmp/record.json"
run() { DATA="$tmp" TODAY=$1 bash hack/site-stale.sh; }
expect() { [ "$1" = "$2" ] || { printf 'FAIL: got:\n%s\nwant:\n%s\n' "$1" "$2" >&2; exit 1; }; }
expect "$(run 2027-01-15)" '==> site-stale: every reading is recent'
if out=$(run 2027-01-16); then echo "FAIL: an old reading passed" >&2; exit 1; fi
expect "$out" '- Compare: Old was read 46 days ago (2026-12-01)'
if out=$(run 2027-02-01); then echo "FAIL: a missing month passed" >&2; exit 1; fi
expect "$out" '- Compare: Old was read 62 days ago (2026-12-01)
- Compare: Edge was read 61 days ago (2026-12-02)
- Compare: Judge was read 61 days ago (2026-12-02)
- Public record: the newest month is 2027-01'
echo "==> site-stale_test: ok"
