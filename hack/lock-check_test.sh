#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# hack/lock-check.sh refuses a package pinned at two versions, whatever its spelling, extras or marker, and
# passes a package only one file names.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
dir="$tmp/images/maku-harness"; mkdir -p "$dir"
cat > "$dir/upstream-constraints.txt" <<'TXT'
# filelock 9.9.9 in a comment is not a pin
filelock==4.3.0
Jinja2==3.1.6
ruamel.yaml==0.18.1 ; python_version < "3.14"
only-here==1.0
TXT
cat > "$dir/requirements.txt" <<'TXT'
filelock==4.3.0 \
    --hash=sha256:aa
jinja2==3.1.6 \
    --hash=sha256:bb
ruamel-yaml==0.18.1 ; python_version < '3.14' \
    --hash=sha256:cc
httpx[http2]==0.28.1 \
    --hash=sha256:dd
TXT
bash "$here/lock-check.sh" "$tmp"
sed -i 's/^filelock==4.3.0/filelock==3.20.3/; s/^ruamel-yaml==0.18.1/ruamel-yaml==0.18.0/' "$dir/requirements.txt"
if out=$(bash "$here/lock-check.sh" "$tmp" 2>&1); then echo "lock-check.sh passed a stale lock: $out"; exit 1; fi
for want in 'filelock: constraints 4.3.0, lock 3.20.3' 'ruamel-yaml: constraints 0.18.1, lock 0.18.0' 'task lock'; do
  grep -qF "$want" <<<"$out" || { echo "lock-check.sh did not say \"$want\": $out"; exit 1; }
done
if grep -qE 'only-here|httpx|jinja2' <<<"$out"; then echo "unexpected package: $out"; exit 1; fi
echo "==> lock-check_test: ok"
