#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# The harness image installs requirements.txt only. Dependabot raises upstream-constraints.txt only. So a
# merged security update reaches the image when somebody recompiles the lock, and this refuses the state in
# between: a package pinned in both files at two versions. It reads the two files: no resolver, no network.
set -euo pipefail
cd "${1:-$(dirname "$0")/..}"
dir=images/maku-harness

# pins FILE: "name version" for each name==version line, the name as PEP 503 normalises it.
pins() {
  sed -nE 's/^([A-Za-z0-9._-]+)(\[[^]]*\])?==([^ ;\\]+).*/\1 \3/p' "$1" |
    awk '{ n = tolower($1); gsub(/[-_.]+/, "-", n); print n, $2 }' | LC_ALL=C sort -u
}
drift=$(LC_ALL=C join <(pins "$dir/upstream-constraints.txt") <(pins "$dir/requirements.txt") | awk '$2 != $3 { print "  " $1 ": constraints " $2 ", lock " $3 }')
if [ -n "$drift" ]; then
  echo "FAIL: $dir/requirements.txt is behind upstream-constraints.txt, so the image misses these updates:" >&2
  printf '%s\n' "$drift" >&2
  echo "Recompile it (a few seconds): task lock" >&2
  exit 1
fi
echo "==> lock-check: the harness lock carries every constrained version"
