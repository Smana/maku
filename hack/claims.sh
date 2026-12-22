#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Sentences the public pages may not contain, because they are false or because a reader cannot check
# them: a revert is a maintainer's merge unless merge.autoRevert is set, other projects keep audit logs
# too, no source classes coding agents under the AI Act, and the slogans say nothing. Decision records
# and the upgrade guide are history and are skipped. Text in backticks is code and passes.
set -euo pipefail
cd "${1:-$(dirname "$0")/..}"

banned='bad merges? (are|is|gets?) (automatically )?reverted|reverts? bad merges? (automatically|by itself|on its own)'
banned+='|only (auditable|audited) (software )?factory|(required|mandated) by the (eu )?ai act|(eu )?ai act (requires|mandates)'
banned+='|zero vendor lock-in|black-box saas|zero seat tax|dark factory'
files=()
while IFS= read -r f; do files+=("$f"); done < <(
  find README.md CONTRIBUTING.md website/hugo.yaml website/content website/layouts -type f \
    \( -name '*.md' -o -name '*.html' -o -name '*.yaml' \) \
    -not -path 'website/content/docs/decisions/*' -not -path 'website/content/docs/operate/upgrading.md' 2>/dev/null | sort)
hits=$(for f in "${files[@]}"; do
  # shellcheck disable=SC2016 # the backticks are markdown
  sed 's/`[^`]*`//g' "$f" | grep -niE -- "$banned" | sed "s#^#$f:#" || true
done)
if [ -n "$hits" ]; then
  printf '%s\n' "$hits" >&2
  echo "FAIL: a claim readers cannot check, or that is not true (above): say what Maku does instead" >&2
  exit 1
fi
echo "==> claims: no sentence we cannot stand behind"
