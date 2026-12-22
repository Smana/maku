#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# The Record page is rendered from website/data/record.json: a figure nobody could read is printed as
# "not measured", never 0, and an earlier month stays on the page. It builds a copy of website/ with the
# data changed.
set -euo pipefail
repo=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/web/src" "$tmp/web/preview" "$tmp/docs"
cp -R "$repo/website" "$tmp/website"
rm -rf "$tmp/website/public"
ln -s "$repo/web/src/assets" "$tmp/web/src/assets"
ln -s "$repo/web/preview/media" "$tmp/web/preview/media"
ln -s "$repo/docs/assets" "$tmp/docs/assets"
data="$tmp/website/data"

build() { (cd "$tmp/website" && HUGO_ENABLEGITINFO=false hugo --destination "$tmp/site") > "$tmp/log" 2>&1; }

jq '.months[0].cost.median_finished_usd = null | .months += [.months[0] | .month = "2026-11"]' \
  "$repo/website/data/record.json" > "$data/record.json"
build || { cat "$tmp/log" >&2; exit 1; }
page="$tmp/site/docs/concepts/record/index.html"
grep -q 'Median cost of a finished task: <strong>not measured' "$page" || { echo "FAIL: an unread figure is not shown as not measured" >&2; exit 1; }
grep -q '<li>2026-11: ' "$page" || { echo "FAIL: an earlier month left the page" >&2; exit 1; }
echo "==> site-data_test: ok"
