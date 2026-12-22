#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# hack/claims.sh refuses each banned sentence, names its line, and passes the true wording, code spans
# and the decision records.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/website/content/docs/decisions" "$tmp/website/layouts"
# shellcheck disable=SC2016 # the backticks are markdown
printf 'Maku opens the revert; a maintainer merges it. Set `dark factory` in code.\n' > "$tmp/README.md"
printf 'The dark factory turns issues into pull requests.\n' > "$tmp/website/content/docs/decisions/0048.md"
bash "$here/claims.sh" "$tmp"
n=0
for claim in 'Bad merges are reverted automatically.' 'Maku reverts bad merges by itself.' 'The only auditable factory.' \
  'The EU AI Act requires this.' 'zero vendor lock-in' 'a black-box SaaS' 'Zero seat tax' 'Our dark factory'; do
  n=$((n + 1))
  printf 'line one\n%s\n' "$claim" > "$tmp/website/content/docs/bad$n.md"
done
printf '<span>zero seat tax</span>\n' > "$tmp/website/layouts/home.html"
if out=$(bash "$here/claims.sh" "$tmp" 2>&1); then echo "claims.sh passed a banned claim: $out"; exit 1; fi
for i in $(seq 1 "$n"); do
  grep -q "^website/content/docs/bad$i.md:2:" <<<"$out" || { echo "claims.sh missed bad$i.md: $out"; exit 1; }
done
grep -q '^website/layouts/home.html:1:' <<<"$out" || { echo "claims.sh missed the layout: $out"; exit 1; }
if grep -qE 'README\.md|0048\.md' <<<"$out"; then echo "unexpected match: $out"; exit 1; fi
echo "==> claims_test: ok"
