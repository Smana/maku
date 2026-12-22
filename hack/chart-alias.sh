#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
#
# chart-alias.sh SRC OLD DST UNTIL: copy the chart SRC to DST under its former name OLD, which
# releases still publish for a while (docs/operate/upgrading.md#the-chart-and-file-rename). Two things
# differ from SRC: Chart.yaml's name, and one line at the top of NOTES.txt, which ends with UNTIL.
set -euo pipefail
[[ $# -eq 4 && -f $1/Chart.yaml && ! -e $3 ]] || { echo "usage: chart-alias.sh SRC OLD DST UNTIL (DST must not exist)" >&2; exit 2; }
src=$1 old=$2 dst=$3 until=$4
new="$(yq -er .name "$src/Chart.yaml")"
[[ $new != "$old" ]] || { echo "chart-alias: $src is already named $old" >&2; exit 2; }
mkdir -p "$(dirname "$dst")"
cp -R "$src" "$dst"
old="$old" yq -i '.name = env(old)' "$dst/Chart.yaml"
mkdir -p "$dst/templates"
line="DEPRECATED: the chart $old is now $new, with the same values: oci://ghcr.io/smana/charts/$new. $until"
{
  printf '%s\n' "$line"
  [[ ! -f $src/templates/NOTES.txt ]] || cat "$src/templates/NOTES.txt"
} >"$dst/templates/NOTES.txt"
