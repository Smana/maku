#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Which pages rest on old readings: a product on the Compare page read more than 45 days ago, or a public
# record without the current month. It prints one line each and exits 1. It reads website/data only, and
# never runs in the gate: a pull request does not fail because time passed. TODAY (YYYY-MM-DD) overrides
# the clock, DATA the directory.
set -euo pipefail
cd "$(dirname "$0")/.."
data=${DATA:-website/data} today=${TODAY:-$(date -u +%F)}

stale=$(jq -r --arg today "$today" '
  def days: (($today + "T00:00:00Z" | fromdate) - (. + "T00:00:00Z" | fromdate)) / 86400 | floor;
  [.open.products[], .hosted.products[]][] | select(.checked and (.checked | days) > 45)
  | "- Compare: \(.name) was read \(.checked | days) days ago (\(.checked))"' "$data/compare.json")
month=$(jq -r '.months[0].month' "$data/record.json")
if [ "$month" != "${today%-*}" ]; then
  stale+="${stale:+$'\n'}- Public record: the newest month is $month"
fi
[ -z "$stale" ] || { printf '%s\n' "$stale"; exit 1; }
echo "==> site-stale: every reading is recent"
