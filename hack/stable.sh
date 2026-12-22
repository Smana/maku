#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Names a release stable: hack/stable.sh vNEW vPREVIOUS (the previous stable, or the release NEW was
# upgraded from the first time). It refuses a release younger than seven days, or one a later patch of the
# same minor corrects. The upgrade test is run by hand before it, and its run is recorded.
#   hack/stable.sh v0.70.1 v0.65.0 https://github.com/Smana/maku/actions/runs/123
# SECURITY=1 names a security fix at once: the seven days are skipped, never the upgrade test.
# GH names another gh; NOW (epoch seconds) overrides the clock.
set -euo pipefail
cd "$(dirname "$0")/.."
new=${1:?usage: hack/stable.sh vNEW vPREVIOUS UPGRADE_RUN_URL} from=${2:?vPREVIOUS} run=${3:?UPGRADE_RUN_URL}
gh=${GH:-gh} now=${NOW:-$(date +%s)} data=${STABLE_FILE:-website/data/stable.json}

[[ $new =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ && $from =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "a release is vX.Y.Z" >&2; exit 2; }
[[ $run =~ ^https://github\.com/Smana/maku/actions/runs/[0-9]+$ ]] || { echo "the upgrade test's run is a Smana/maku Actions URL" >&2; exit 2; }
published=$("$gh" api "repos/Smana/maku/releases/tags/$new" --jq .published_at)
age=$(((now - $(date -d "$published" +%s)) / 86400))
[ "$age" -ge 7 ] || [ "${SECURITY:-}" = 1 ] || { echo "$new is $age days old: a stable release has run for seven" >&2; exit 1; }
patch=$("$gh" api "repos/Smana/maku/releases?per_page=100" --jq '.[].tag_name' |
  grep -E "^${new%.*}\.[0-9]+$" | sort -V | tail -1)
[ "$patch" = "$new" ] || { echo "$patch corrects $new: name that one, once it is seven days old" >&2; exit 1; }
jq -n --arg v "$new" --arg d "$(date -u -d "@$now" +%F)" --arg f "$from" --arg r "$run" \
  '{version: $v, date: $d, from: $f, upgradeRun: $r}' > "$data"
echo "==> $data: $new is stable, upgraded from $from"
