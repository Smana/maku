#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# quickstart-e2e: this checkout's images and maku in kind, a stub model, one run to Succeeded through maku run.
# Env: GITHUB_TOKEN REPO (the throwaway repo the harness clones). `.github/workflows/quickstart-e2e.yaml`.
# E2E_NETPOL=kubernetes installs networkPolicies.mode kubernetes (plain NetworkPolicies and the egress
# proxy, v4 D6) on the same Cilium, which enforces standard policies, and asserts the run went through
# the proxy; unset or cilium is the default mode.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/../.."
# shellcheck source=hack/quickstart/versions.env
. hack/quickstart/versions.env
: "${GITHUB_TOKEN:?}" "${REPO:?}"
step() { printf '\n==> %s\n' "$*"; }
export KUBECONFIG="$PWD/.quickstart/kubeconfig"
TAG=e2e
STUB_URL=http://stub-model.e2e.svc.cluster.local:8080/v1

dump() {
  echo "--- e2e failed: diagnostics ---" >&2
  kubectl get agentrun,rooms,pods -A -o wide >&2 || true
  kubectl get events -A --sort-by=.lastTimestamp >&2 || true
  kubectl get cnp -A -o yaml >&2 || true
  for ns in maku agents e2e; do kubectl -n "$ns" describe pods >&2 || true; done
  kubectl -n agents describe agentrun >&2 || true
  kubectl -n maku logs deploy/run-controller --tail=200 >&2 || true
  kubectl -n maku logs deploy/room-broker --tail=200 >&2 || true
  kubectl -n maku logs -l app.kubernetes.io/name=egress-proxy --prefix --tail=100 >&2 || true
  kubectl get networkpolicy -A >&2 || true
  for p in $(kubectl -n agents get pods -o name 2>/dev/null); do
    kubectl -n agents logs "$p" --all-containers --prefix --tail=200 >&2 || true
  done
  kubectl -n e2e logs deploy/stub-model --tail=50 >&2 || true
  cat .quickstart/e2e/port-forward.log >&2 || true
  # The agent's own ring buffer: drops that happened minutes ago, not a live stream.
  kubectl -n kube-system exec ds/cilium -c cilium-agent -- hubble observe --verdict DROPPED --last 200 >&2 || true
}
onexit() {
  local rc=$?
  [[ -z ${pf:-} ]] || kill "$pf" 2>/dev/null || true
  [[ $rc -eq 0 ]] || dump
  exit "$rc"
}
trap onexit EXIT

step "build the images"
docker build -t "ghcr.io/smana/maku-harness:$TAG" images/maku-harness
for i in maku-broker maku-bridge maku-run-controller; do
  docker build -f "images/$i/Dockerfile" -t "ghcr.io/smana/$i:$TAG" .
done
docker build -f hack/quickstart/stub-model/Dockerfile -t "ghcr.io/smana/stub-model:$TAG" .
mkdir -p .quickstart/e2e && go build -o .quickstart/e2e/maku ./cmd/maku

step "cluster and image load"
hack/quickstart/fetch-runsc.sh
clusters=$(kind get clusters 2>/dev/null || true)
grep -qx "$KIND_CLUSTER" <<<"$clusters" || kind create cluster --config hack/quickstart/kind-config.yaml --image "$KIND_NODE_IMAGE"
for i in maku-harness maku-broker maku-bridge maku-run-controller stub-model; do
  kind load docker-image --name "$KIND_CLUSTER" "ghcr.io/smana/$i:$TAG"
  # CI only: the runner's disk is tight and the node holds the image now; locally this would wipe your caches.
  [[ -z ${CI:-} ]] || docker rmi "ghcr.io/smana/$i:$TAG" >/dev/null
done
[[ -z ${CI:-} ]] || docker builder prune -af >/dev/null

step "up.sh (it keeps the cluster that exists)"
export MODEL_API_KEY=stub MODEL=stub MODEL_BASE_URL="$STUB_URL" CHART_REF=charts/maku-core
# A non-default port exercises the publicURL/port agreement.
export ROOMCTL="$PWD/.quickstart/e2e/maku" LOCAL_PORT=18080
export UP_HELM_ARGS="--set e2e.unpinnedImages=true --set broker.image.tag=$TAG --set runController.image.tag=$TAG --set runController.images.harness.tag=$TAG --set runController.images.bridge.tag=$TAG"
E2E_NETPOL="${E2E_NETPOL:-cilium}"
case "$E2E_NETPOL" in
  cilium) ;;
  kubernetes) UP_HELM_ARGS="$UP_HELM_ARGS --set networkPolicies.mode=kubernetes" ;;
  *) echo "E2E_NETPOL=$E2E_NETPOL is not cilium or kubernetes" >&2; exit 2 ;;
esac
hack/quickstart/up.sh

step "local mode through a real port-forward"
kubectl -n maku port-forward deploy/room-broker 18080:8080 >.quickstart/e2e/port-forward.log 2>&1 &
pf=$!
ready=0
for _ in $(seq 30); do
  if curl -fsS -o /dev/null http://localhost:18080/.well-known/maku 2>/dev/null; then ready=1; break; fi
  sleep 1
done
((ready)) || { echo "port-forward never ready" >&2; exit 1; }
code() { curl -s -o /dev/null -w '%{http_code}' "$@"; }
[[ $(curl -fsS http://localhost:18080/.well-known/maku | yq -p=json '.humanMode + " " + .url') == "local http://localhost:18080" ]] ||
  { echo "discovery is not local at http://localhost:18080" >&2; exit 1; }
[[ $(code http://localhost:18080/api/rooms) == 200 ]] || { echo "localhost: no 200" >&2; exit 1; }
[[ $(code http://127.0.0.1:18080/api/rooms) == 200 ]] || { echo "127.0.0.1 (the loopback-literal fix): no 200" >&2; exit 1; }
[[ $(code -H 'Origin: https://evil.example' http://localhost:18080/api/rooms) == 403 ]] || { echo "a foreign Origin is not 403" >&2; exit 1; }
[[ $(code -H 'Host: evil.example:18080' http://127.0.0.1:18080/api/rooms) == 403 ]] || { echo "a rebound Host is not 403" >&2; exit 1; }
[[ -z $(kubectl -n maku get pods -l app.kubernetes.io/name=room-broker -o jsonpath='{.items[*].spec.runtimeClassName}') ]] ||
  { echo "the broker pod has a runtimeClassName: port-forward cannot reach a runsc pod" >&2; exit 1; }

step "stub model"
kubectl apply -f hack/quickstart/stub-model.yaml.tmpl
kubectl -n e2e rollout status deploy/stub-model --timeout=120s

step "maku run"
export XDG_CONFIG_HOME="$PWD/.quickstart/e2e/config" # never the developer's maku config, never HOME
mkdir -p "$XDG_CONFIG_HOME"
.quickstart/e2e/maku configure --url http://localhost:18080
rc=0
timeout 900 .quickstart/e2e/maku run --repo "$REPO" --task 'quickstart-e2e: change nothing' | tee .quickstart/e2e/run.log || rc=$?
room=$(sed -n 's/^room \([a-z2-7]\{8\}\): .*/\1/p' .quickstart/e2e/run.log)
claim=$(sed -n 's#^run requested: \([a-z0-9-]*\)/\([a-z0-9-]*\)$#\2#p' .quickstart/e2e/run.log)
((rc == 0)) || { echo "maku run exited $rc" >&2; exit 1; }
[[ -n $room && -n $claim ]] || { echo "maku run printed no room or claim" >&2; exit 1; }
phase=$(kubectl -n agents get agentrun "$claim" -o jsonpath='{.status.phase}')
[[ $phase == Succeeded ]] || { echo "AgentRun $claim is '$phase', maku run said Succeeded" >&2; exit 1; }

# lastSeq is not evidence: the Room's Open event and the broker's own run events raise it with no
# bridge. Only a harness-origin row proves the bridge mirrored the agent into the room.
n=$(kubectl -n maku exec rooms-1 -c postgres -- psql -d rooms -tAc \
  "select count(*) from events where room_id='$room' and origin='harness'")
((${n:-0} > 0)) || { echo "room $room has no harness-origin event" >&2; exit 1; }

# Harness overhead budget (boot + clone + conversation + other, excluding image pull/scheduling).
# Provisional default until calibrated over 10 CI runs (ceil(p95 * 1.3)); overridable via env.
HARNESS_OVERHEAD_BUDGET_S=${HARNESS_OVERHEAD_BUDGET_S:-120}
timings_json=$(kubectl -n maku exec rooms-1 -c postgres -- psql -d rooms -tAc \
  "select payload->'timings'->'phases' from events where room_id='$room' and type='message' and payload->>'kind'='run_timings' order by seq desc limit 1")
if [[ -z $timings_json ]]; then
  # Quickstart disables broker.roomTools (no MCP_URL in the sandbox), so fall back to the harness log line.
  timings_line=$(kubectl -n agents logs "$claim" -c harness | sed -n 's/^agent-run timings: //p' | tail -n 1)
  if [[ -n $timings_line ]]; then
    timings_json=$(yq -p=json -o=json '.phases // {}' <<<"$timings_line")
  fi
fi
[[ -n $timings_json ]] || { echo "room $room has no run_timings event or harness timings line" >&2; exit 1; }
overhead=$(yq -p=json '(.boot // 0) + (.clone // 0) + (.conversation // 0) + (.other // 0)' <<<"$timings_json")
echo "harness timings ($room): $timings_json (overhead=${overhead}s, budget=${HARNESS_OVERHEAD_BUDGET_S}s)"
((overhead <= HARNESS_OVERHEAD_BUDGET_S)) || {
  echo "harness overhead ${overhead}s exceeded CI budget ${HARNESS_OVERHEAD_BUDGET_S}s: $timings_json" >&2
  exit 1
}

if [[ $E2E_NETPOL == kubernetes ]]; then
  step "networkPolicies.mode kubernetes: the run went through the egress proxy, under its own NetworkPolicy"
  id=${claim#run-}
  kubectl -n maku logs -l app.kubernetes.io/name=egress-proxy --prefix --tail=-1 >.quickstart/e2e/proxy.log
  grep -qF "allow run=$id github.com:443" .quickstart/e2e/proxy.log ||
    { cat .quickstart/e2e/proxy.log >&2; echo "the egress proxy has no 'allow run=$id github.com:443'" >&2; exit 1; }
  kubectl -n agents get networkpolicy "$claim" >/dev/null || { echo "the run has no NetworkPolicy $claim" >&2; exit 1; }
  [[ -z $(kubectl -n agents get cnp -o name) ]] || { echo "a CiliumNetworkPolicy exists in agents in mode kubernetes" >&2; exit 1; }
  grep -qF "preflight passed" <<<"$(kubectl -n maku logs deploy/run-controller --tail=-1)" ||
    { echo "the run-controller never logged 'preflight passed'" >&2; exit 1; }
  echo "ok: the proxy allowed run $id github.com:443, its NetworkPolicy exists, no CNP, and the preflight passed"
fi
echo "quickstart-e2e OK ($E2E_NETPOL): maku run took $claim to Succeeded; room $room has $n harness events"
