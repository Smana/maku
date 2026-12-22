#!/usr/bin/env bash
# The Codex contract suite, the role x provider matrix in it, as a run's container runs it: read-only,
# uid 10001, no capability, no network, under gVisor. Set DOCKER_RUNTIME='' on a host without runsc.
# Set SKIP_BUILD=1 when MAKU_CODEX_IMAGE is already built and loaded.
set -euo pipefail

root="$(cd "$(dirname "$0")/../../.." && pwd)"
image="${MAKU_CODEX_IMAGE:-maku-codex:runsc-contract}"
runtime="${DOCKER_RUNTIME-runsc}"

[[ ${SKIP_BUILD:-} == 1 ]] || docker build --load --target harness -t "$image" -f "$root/images/maku-codex/Dockerfile" "$root"
echo "==> $image: $(($(docker image inspect "$image" --format '{{.Size}}') / 1024 / 1024)) MiB"

# shellcheck disable=SC2054 # the commas are tmpfs options
args=(--rm --network=none --read-only --user 10001:10001 --cap-drop=ALL --security-opt=no-new-privileges
  --tmpfs /tmp:rw,nosuid,nodev,size=256m -v "$root/images/maku-codex/tests:/opt/agent/tests:ro" -w /opt/agent
  --entrypoint /opt/agent/.venv/bin/python)
if [[ -n $runtime ]]; then
  docker info --format '{{.Runtimes}}' | grep -w "$runtime" >/dev/null ||
    { echo "error: docker has no runtime '$runtime' (set DOCKER_RUNTIME='' for the default one)" >&2; exit 1; }
  args+=("--runtime=$runtime")
fi

log="$(mktemp)"
trap 'rm -f "$log"' EXIT
docker run "${args[@]}" "$image" -m unittest discover -s tests -v 2>&1 | tee "$log"
grep '^test_matrix .*ok$' "$log" >/dev/null || { echo 'error: the role x provider matrix did not run' >&2; exit 1; }
! grep -i 'skipped' "$log" || { echo 'error: a case was skipped' >&2; exit 1; }
