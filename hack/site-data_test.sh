#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# The Compare and Record pages are rendered from website/data: a claim about another project without a
# source, an unpinned GitHub link or a missing cell fails the site build, and a figure nobody could read
# is printed as "not measured", never 0. Page counts are off without a code, and with one they load our
# own copy of the script, which sends no query string. Each case builds a copy of website/ with one thing changed.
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
# refuses NAME JQ WANT: compare.json changed by JQ must fail the build with WANT in its message.
refuses() {
  jq "$2" "$repo/website/data/compare.json" > "$data/compare.json"
  if build; then echo "FAIL: the build passed with $1" >&2; exit 1; fi
  grep -qF -- "$3" "$tmp/log" || { echo "FAIL: $1: want \"$3\" in:" >&2; cat "$tmp/log" >&2; exit 1; }
}

build || { cat "$tmp/log" >&2; exit 1; }
page="$tmp/site/docs/concepts/compare/index.html"
grep -q 'Not found in their docs' "$page" || { echo "FAIL: an unknown cell is not named as such" >&2; exit 1; }
grep -q 'blob/a0ce671851d1eff684378c517592a795327a2cfd/docs/merge-confirmation.md#L8' "$page" ||
  { echo "FAIL: a file link is not pinned to its commit" >&2; exit 1; }
grep -q 'Dash0 AutoMerge' "$page" || { echo "FAIL: the merge gates are not compared" >&2; exit 1; }
[ -f "$tmp/site/docs/concepts/alternatives/index.html" ] || { echo "FAIL: the old Alternatives address is gone" >&2; exit 1; }

refuses "a claim without a source" 'del(.open.rows[0].cells.optio.file)' 'a claim needs its source'
refuses "a missing cell" 'del(.open.rows[0].cells.kora)' 'has no cell for'
refuses "an unknown tone" '.open.rows[0].cells.maku.tone = "best"' 'unknown tone'
refuses "an unpinned GitHub link" \
  '.open.rows[0].cells.hive = {text: "x", url: "https://github.com/hivecommons/hive/blob/v6/README.md"}' 'pin the GitHub link'
cp "$repo/website/data/compare.json" "$data/compare.json"

jq '.months[0].cost.median_finished_usd = null
    | .months[0].workflows = [{workflow: "careful", tasks: 3, merged: 0, stepped_up: 0, stepped_up_merged: 0,
                               median_usd: null, priced: 2, at_least: 0, runs_after_first: null},
                              {workflow: "standard", tasks: 30, merged: 12, stepped_up: 9, stepped_up_merged: 4,
                               median_usd: 0.5, priced: 20, at_least: 3, runs_after_first: 0}]
    | .months[0].workflow_unknown = 17
    | .months += [.months[0] | .month = "2026-11"]' \
  "$repo/website/data/record.json" > "$data/record.json"
build || { cat "$tmp/log" >&2; exit 1; }
page="$tmp/site/docs/concepts/record/index.html"
grep -q 'Median cost of a finished task: <strong>not measured' "$page" || { echo "FAIL: an unread figure is not shown as not measured" >&2; exit 1; }
grep -q '<code>careful</code></th><td>3</td><td>0</td><td>0</td><td>too few to say<br>2 priced</td><td>too few to say</td>' "$page" ||
  { echo "FAIL: a workflow with few tasks shows a figure" >&2; exit 1; }
# shellcheck disable=SC2016 # a price
grep -q '<code>standard</code></th><td>30</td><td>12</td><td>9, 4 of them merged</td><td>$0.50<br>20 priced, 3 of them a minimum</td><td>0.0</td>' "$page" ||
  { echo "FAIL: a workflow's figures are not on the page" >&2; exit 1; }
grep -q 'Starting workflow <strong>unknown</strong>: 17 more tasks' "$page" || { echo "FAIL: the tasks with no known workflow are not counted" >&2; exit 1; }
grep -q '<li>2026-11: ' "$page" || { echo "FAIL: an earlier month left the page" >&2; exit 1; }
home="$tmp/site/index.html"
if grep -q goatcounter "$home"; then echo "FAIL: page counts are on without a code" >&2; exit 1; fi
yq -i '.params.analytics.goatCounter.code = "test-code"' "$tmp/website/hugo.yaml"
build || { cat "$tmp/log" >&2; exit 1; }
grep -q 'https://test-code.goatcounter.com/count' "$home" || { echo "FAIL: a code does not turn page counts on" >&2; exit 1; }
if grep -q 'gc\.zgo\.at' "$home"; then echo "FAIL: the counting script comes from another host" >&2; exit 1; fi
if grep -q 'q: location\.search' "$repo/website/static/js/count.js"; then echo "FAIL: count.js sends the query string" >&2; exit 1; fi
grep -q 'This site counts page views' "$home" || { echo "FAIL: the footer does not say what is counted" >&2; exit 1; }
echo "==> site-data_test: ok"
