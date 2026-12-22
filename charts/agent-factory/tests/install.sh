#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
#
# Installs charts/agent-factory with values-demo.yaml on a throwaway cluster and asserts it.
#   usage: install.sh k3d|kind        (task chart:install:k3d | chart:install:kind)
# The CRD chart (release af-crds) installs first. ADOPT=1 instead creates the CRDs as a release before
# the CRD chart did (its subcharts' crds/: created, unowned), installs the umbrella, creates a Room,
# adopts the CRDs into af-crds with docs/upgrading.md's commands, and asserts the Room survives.
# Images: broker, run-controller and factory are built from this checkout (PREBUILT=1: already built) and loaded; harness and
# bridge are the latest release's, by digest (no run starts here). A dummy GitHub App means the
# factory cannot pass start-up: the assertion is that it parses its config, mounts everything and
# logs the App lookup failure. The cluster is always deleted, with its own kubeconfig.
# NETPOL (k3d only) picks the network leg (v4 D6):
#   none        the demo as shipped: networkPolicies.mode none (default);
#   kubernetes  mode kubernetes on k3s's kube-router, which enforces NetworkPolicy: the run-controller's
#               preflight passes within 3 minutes, its probe went through the egress proxy;
#   unenforced  mode kubernetes on a k3s started with --disable-network-policy: the preflight refuses
#               runs (`preflight failed: network:`, gauge network 0).
# Every leg installs the demo as shipped, with its model gateway (step 7 R4): Gateway API's standard CRDs,
# agentgateway's CRDs (config/agentgateway, server-side) and controller (the umbrella), maku-gateway with
# source apiserver, and the probe's echo provider as a `custom` provider over http; the run-controller
# runs in model.mode gateway, and agents holds no provider key.
# GATEWAY=1 (k3d only; task chart:gateway:k3d) adds the gateway's proofs (plan v4 step 4, Task 5): a
# run-like pod's token for maku-gateway.public.tier-light gets 200 on its alias, 403 on tier-frontier's,
# and no token gets 401; the proxy's NetworkPolicy is enforced by k3s; and a run the leg creates reaches
# its model through the gateway as its own ServiceAccount.
# METERING=1 (with GATEWAY=1; task chart:metering:k3d) adds the metering proof (plan v4 step 4, Task 17):
# tests/metering-values.yaml prices the demo's own meter and splits standard, and the config loads. The run's
# tokens reach the demo's usage store under agentgateway's own names, labelled with its subject, and the meter's
# parser prices that reply above zero (internal/factory/meter TestRecordedAgentgatewayReply).
# EXTERNAL_DB=1 (k3d only; task chart:install:k3d:external-db) brings its own Postgres (v4 D9): a plain
# postgres:16 in namespace external-db, outside the chart, bootstrapped with docs/database.md's SQL block
# as written, its three DSN Secrets created by hand, and postgres.enabled=false. The broker migrates it
# from empty and serves, and every leg's manual run of the retention CronJob purges as rooms_retention.
# PILOT_DB=1 (k3d only, with NETPOL=kubernetes and PREFLIGHT=1; task chart:install:k3d:pilot-db) layers
# charts/agent-factory/values-pilot.example.yaml on the install (v5 AC1, AC3, AC4): bundled Postgres with
# TLS 1.3 (postgres.tls.mode=helm), hostssl + scram-sha-256, sslmode=verify-full, operational banner
# notices (db_single_replica, db_backups_off) on GET /api/install, negative-control NetworkPolicy checks
# from agents and an untrusted pod in the release namespace, and a CronJob/rooms-db-backup dump + restore
# drill into a fresh Postgres instance.
# TRACING=1 (with GATEWAY=1; task chart:tracing:k3d) adds the run traces proof (plan v4 step 6, Task 2):
# the e2e stub (hack/e2e-stub) runs as an OTLP/HTTP sink in namespace e2e, maku.runController.tracing
# names it, and the gateway leg's run, annotated with a traceparent as the factory stamps it, exports its
# span to the stub under that trace id. With NETPOL=kubernetes (the gw-caller probe gets its own egress
# policy, F9) the step also asserts the run's own NetworkPolicy opens exactly the collector's port.
# PREFLIGHT=1 (CI's kubernetes and unenforced legs) runs the install's preflight (v4 D24; rendered in
# every leg, on by default since step 8) once with `maku preflight` (from its CronJob): the cluster checks pass, the broker's database check passes through the broker's
# own policy and DSN, and the run-controller's run-path passes, or, unenforced, fails on the netprobe.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/../../.."
CLUSTER_KIND="${1:?usage: install.sh k3d|kind}"
# shellcheck source=hack/quickstart/versions.env
. hack/quickstart/versions.env
NETPOL="${NETPOL:-none}"
case "$NETPOL" in
  none) ;;
  kubernetes | unenforced) [[ $CLUSTER_KIND == k3d ]] || { echo "FAIL: NETPOL=$NETPOL runs on k3d only" >&2; exit 2; } ;;
  *) echo "FAIL: NETPOL=$NETPOL is not none, kubernetes or unenforced" >&2; exit 2 ;;
esac
GATEWAY="${GATEWAY:-}"
[[ -z $GATEWAY || $CLUSTER_KIND == k3d ]] || { echo "FAIL: GATEWAY=1 runs on k3d only" >&2; exit 2; }
METERING="${METERING:-}"
[[ -z $METERING || -n $GATEWAY ]] || { echo "FAIL: METERING=1 needs GATEWAY=1" >&2; exit 2; }
EXTERNAL_DB="${EXTERNAL_DB:-}"
[[ -z $EXTERNAL_DB || ($CLUSTER_KIND == k3d && $NETPOL == none && -z $GATEWAY && -z ${ADOPT:-}) ]] ||
  { echo "FAIL: EXTERNAL_DB=1 runs on k3d alone, without NETPOL, GATEWAY or ADOPT" >&2; exit 2; }
PILOT_DB="${PILOT_DB:-}"
[[ -z $PILOT_DB || ($CLUSTER_KIND == k3d && $NETPOL == kubernetes && -z $EXTERNAL_DB && -z $GATEWAY && -z ${ADOPT:-}) ]] ||
  { echo "FAIL: PILOT_DB=1 runs on k3d with NETPOL=kubernetes alone, without EXTERNAL_DB, GATEWAY or ADOPT" >&2; exit 2; }
# The external database's image: postgres:16, the support floor (D26), by digest.
EXTERNAL_PG_IMAGE=docker.io/library/postgres:16-alpine@sha256:f377d590e5474681d4d7838635031a2b50647923b7abfa803ce9b5ff35d5c663
# Bundled Postgres image from charts/agent-factory/values.yaml, reused for the PILOT_DB restore target so
# pg_restore matches the pg_dump major version and reuses the image already pulled by rooms-db.
BUNDLED_PG_IMAGE=$(sed -nE '/^postgres:/,/^[a-z]/s/^  image: *([^ ]+)$/\1/p' charts/agent-factory/values.yaml | head -1)
[[ -z $PILOT_DB || -n $BUNDLED_PG_IMAGE ]] || { echo "FAIL: could not read postgres.image from charts/agent-factory/values.yaml" >&2; exit 2; }
TRACING="${TRACING:-}"
PREFLIGHT="${PREFLIGHT:-}"
[[ -z $TRACING || -n $GATEWAY ]] || { echo "FAIL: TRACING=1 needs GATEWAY=1" >&2; exit 2; }
CLUSTER_TOOLS="${CLUSTER_TOOLS:-}"
[[ -z $CLUSTER_TOOLS || (-n $GATEWAY && -n $TRACING) ]] || { echo "FAIL: CLUSTER_TOOLS=1 needs GATEWAY=1 TRACING=1" >&2; exit 2; }
# The probe's pins (charts/maku-gateway/tests/probe): Gateway API's floor, the echo provider's image.
GATEWAY_API=v1.2.1
ECHO_IMAGE=docker.io/library/python:3.15-alpine@sha256:ff4d3c9b1a48f646eedd93182aaea385c7a5452f4c8a8cd7cef686babacf4928
# k3d caps a cluster name at 32 characters: each leg's suffix is short.
NAME="maku-chart-$CLUSTER_KIND"
[[ $NETPOL == none ]] || NAME="$NAME-${NETPOL:0:4}"
[[ -z $GATEWAY ]] || NAME="$NAME-gw"
[[ -z $METERING ]] || NAME="$NAME-mt"
[[ -z $EXTERNAL_DB ]] || NAME="$NAME-xdb"
[[ -z $PILOT_DB ]] || NAME="maku-$CLUSTER_KIND-pilot-db"
[[ -z $TRACING ]] || NAME="maku-$CLUSTER_KIND-tracing-$NETPOL"
K3S_IMAGE="${K3S_IMAGE:-rancher/k3s:v1.35.0-k3s1}"
# TAG: the local images' tag; parallel runs on one Docker host set their own, or one build replaces the other's.
TAG="${TAG:-e2e}"
# PREBUILT=1: the images are already in the local Docker, tagged $TAG (demo-e2e.yaml builds them once
# for all its legs); each must be there, or the run fails before any cluster exists.
PREBUILT="${PREBUILT:-}"
NS=maku
step() { printf '\n==> %s\n' "$*"; }
die() { echo "FAIL: $*" >&2; exit 1; }
# wait_established CRD...: just after a server-side apply, `kubectl wait` can fail before the CRDs
# are served (once: an accessor error), so it is retried a few times before the last, failing try.
wait_established() {
  for _ in 1 2 3 4; do
    kubectl wait --for=condition=Established "$@" --timeout=120s >/dev/null && return
    sleep 3
  done
  kubectl wait --for=condition=Established "$@" --timeout=120s >/dev/null
}

work="$(mktemp -d)"
export KUBECONFIG="$work/kubeconfig"
dump() {
  [[ -s $KUBECONFIG ]] || return 0
  echo "--- install failed: diagnostics ---" >&2
  kubectl get pods,pvc,svc -A -o wide >&2 || true
  kubectl -n "$NS" describe pods >&2 || true
  kubectl -n "$NS" logs deploy/room-broker -c migrate --tail=40 >&2 || true
  # the cluster's own DNS and forwarding, apart from the chart: CoreDNS, its endpoints, the node's filter table
  kubectl -n kube-system logs deploy/coredns --tail=40 >&2 || true
  kubectl -n kube-system get endpointslice -l kubernetes.io/service-name=kube-dns -o wide >&2 || true
  [[ $CLUSTER_KIND != k3d ]] || docker exec "k3d-$NAME-server-0" sh -c 'iptables-save -t filter; iptables-save -t nat | grep -c KUBE-SVC' >&2 || true
  kubectl get events -A --sort-by=.lastTimestamp >&2 || true
  for d in room-broker run-controller agent-factory egress-proxy model-gateway af-agentgateway; do kubectl -n "$NS" logs "deploy/$d" --all-containers --tail=80 >&2 || true; done
  [[ -z $TRACING ]] || kubectl -n e2e logs deploy/e2e-stub --tail=40 >&2 || true
  kubectl get networkpolicy -A >&2 || true
  kubectl -n "$NS" logs sts/rooms-db --tail=40 >&2 || true
}
delete_cluster() {
  case "$CLUSTER_KIND" in
    k3d) k3d cluster delete "$NAME" ;;
    kind) kind delete cluster --name "$NAME" ;;
  esac
}
onexit() {
  local rc=$?
  [[ $rc -eq 0 ]] || dump
  step "delete the cluster $NAME"
  delete_cluster || true
  rm -rf "$work"
  exit "$rc"
}
trap onexit EXIT

# k3d_import IMAGE: k3d image import, checked in the node and retried. k3d reports success even when
# the node's ctr fails to ingest the tarball ("short read ... unexpected EOF"), which leaves the pod in
# ErrImageNeverPull minutes later; the image is only imported once containerd lists it.
k3d_import() {
  for _ in 1 2 3; do
    k3d image import -c "$NAME" "$1"
    docker exec "k3d-$NAME-server-0" ctr -n k8s.io images ls -q | grep -qxF "$1" && return
    echo "k3d image import: $1 is not in the node; importing again" >&2
    sleep 2
  done
  die "k3d image import: $1 never reached the node"
}

images=(maku-broker maku-run-controller maku-factory)
if [[ -n $PREBUILT ]]; then
  step "the images from this checkout, built beforehand (PREBUILT)"
  for i in "${images[@]}"; do
    docker image inspect "ghcr.io/smana/$i:$TAG" >/dev/null 2>&1 || die "PREBUILT: ghcr.io/smana/$i:$TAG is not in the local Docker"
  done
else
  step "build the images from this checkout"
  for i in "${images[@]}"; do
    docker build -q -f "images/$i/Dockerfile" -t "ghcr.io/smana/$i:$TAG" . >/dev/null
  done
fi
if [[ -n $TRACING ]]; then
  docker build -q -f hack/e2e-stub/Dockerfile -t "ghcr.io/smana/maku-e2e-stub:$TAG" . >/dev/null
  images+=(maku-e2e-stub)
fi
rel="${MAKU_RELEASE:-$(gh api repos/Smana/maku/releases/latest -q .tag_name)}"
digest() { docker buildx imagetools inspect "ghcr.io/smana/$1:$rel" --format '{{.Manifest.Digest}}'; }
harness="$rel@$(digest maku-harness)"
bridge="$rel@$(digest maku-bridge)"
echo "harness $harness, bridge $bridge"

step "create the $CLUSTER_KIND cluster $NAME"
# A cluster that already bears the name is somebody's: refuse rather than delete it in the trap.
case "$CLUSTER_KIND" in
  k3d)
    ! k3d cluster get "$NAME" >/dev/null 2>&1 || { trap - EXIT; die "cluster $NAME exists"; }
    k3s_args=(--k3s-arg '--disable=traefik@server:0' --k3s-arg '--disable=servicelb@server:0')
    # the unenforced leg: k3s without its NetworkPolicy controller, a CNI that does not enforce
    [[ $NETPOL != unenforced ]] || k3s_args+=(--k3s-arg '--disable-network-policy@server:0')
    # the demo's gateway: agentgateway's controller fetches the apiserver's JWKS anonymously (probe P1),
    # and k3s turns anonymous requests off, where kubeadm and kind leave them on
    k3s_args+=(--k3s-arg '--kube-apiserver-arg=anonymous-auth=true@server:0')
    # K3S_EXTRA_ARGS: more k3s flags, space-separated (e.g. a laptop's relaxed kubelet eviction
    # thresholds: --kubelet-arg=eviction-hard=nodefs.available<1%,imagefs.available<1%)
    for a in ${K3S_EXTRA_ARGS:-}; do k3s_args+=(--k3s-arg "$a@server:0"); done
    k3d cluster create "$NAME" --image "$K3S_IMAGE" --no-lb --wait "${k3s_args[@]}" \
      --kubeconfig-update-default=false --kubeconfig-switch-context=false
    k3d kubeconfig get "$NAME" >"$KUBECONFIG"
    for i in "${images[@]}"; do k3d_import "ghcr.io/smana/$i:$TAG"; done ;;
  kind)
    ! kind get clusters 2>/dev/null | grep -qx "$NAME" || { trap - EXIT; die "cluster $NAME exists"; }
    kind create cluster --name "$NAME" --image "$KIND_NODE_IMAGE" --wait 120s --kubeconfig "$KUBECONFIG"
    for i in maku-broker maku-run-controller maku-factory; do kind load docker-image --name "$NAME" "ghcr.io/smana/$i:$TAG"; done ;;
esac
kubectl get nodes

step "the cluster's own DNS resolves, before the chart"
# A fault here is the cluster's or the runner's, never the chart's: say so rather than time out later.
if [[ $NETPOL == unenforced ]]; then
  # k3s's NetworkPolicy controller is what loads br_netfilter; with it disabled, a host that has not
  # loaded the module bridges a same-node Service backend's reply past the reverse NAT: DNS times out.
  bnf=$(docker exec "k3d-$NAME-server-0" cat /proc/sys/net/bridge/bridge-nf-call-iptables 2>/dev/null) || bnf=absent
  [[ $bnf == 1 ]] || die "net.bridge.bridge-nf-call-iptables is '$bnf' in the k3d node: load br_netfilter on the host (sudo modprobe br_netfilter); without k3s's NetworkPolicy controller nothing loads it, and pod DNS times out"
  echo "ok: br_netfilter is active in the node (bridge-nf-call-iptables=1)"
fi
kubectl -n kube-system rollout status deploy/coredns --timeout=120s
dnsok=0
for _ in $(seq 20); do
  kubectl -n default delete pod dns-smoke --ignore-not-found --now >/dev/null 2>&1 || true
  kubectl -n default run dns-smoke --image="$PROBE_IMAGE" --restart=Never --command -- \
    nslookup kubernetes.default.svc.cluster.local >/dev/null 2>&1 || true
  kubectl -n default wait --for=jsonpath='{.status.phase}'=Succeeded pod/dns-smoke --timeout=20s >/dev/null 2>&1 && { dnsok=1; break; }
  sleep 3
done
kubectl -n default logs dns-smoke 2>&1 | tail -4 || true
kubectl -n default delete pod dns-smoke --ignore-not-found --now >/dev/null 2>&1 || true
((dnsok)) || die "the $CLUSTER_KIND cluster's DNS does not resolve kubernetes.default from a pod, before any chart object exists: an environment fault"
echo "ok: the cluster's DNS resolves"

step "install"
openssl genrsa -out "$work/app.pem" 2048 2>/dev/null
helm dependency build charts/agent-factory >/dev/null
values=(-f charts/agent-factory/values-demo.yaml
  --set demo.githubApp.id=123456 --set-file demo.githubApp.privateKey="$work/app.pem"
  --set maku.e2e.unpinnedImages=true --set maku-factory.e2e.unpinnedImages=true
  --set maku.broker.image.tag="$TAG" --set maku.runController.image.tag="$TAG" --set maku-factory.image.tag="$TAG"
  --set maku.runController.images.harness.tag="$harness" --set maku.runController.images.bridge.tag="$bridge"
  --set maku-factory.replicas=1
  # the NetworkPolicy probe below runs PROBE_IMAGE in agents: the run-pod policy must allow it
  --set "maku.runPodPolicy.extraImages={${PROBE_IMAGE%%[:@]*}}")
[[ $NETPOL == none ]] || values+=(--set maku.networkPolicies.mode=kubernetes)
[[ -z $EXTERNAL_DB ]] || values+=(--set postgres.enabled=false)
[[ -z $PILOT_DB ]] || values+=(-f charts/agent-factory/values-pilot.example.yaml --set postgres.storage=1Gi)
issuer="$(kubectl get --raw /.well-known/openid-configuration | jq -r .issuer)"
# The demo's gateway with the probe's echo as its provider: the umbrella
# renders the provider's key Secret demo-model from demo.model.apiKey ("Bearer not-a-key", 16
# characters on the wire), and the run-controller runs in model.mode gateway.
cat >"$work/gateway.yaml" <<EOF
maku:
  runController:
    model:
      gateway:
        aliases: {public: [agent-default, tier-frontier, tier-light], internal: []}
maku-gateway:
  identity:
    issuer: $issuer
  providers:
    demo:
      host: echo-llm.models.svc.cluster.local
      port: 8080
      path: /provider/v1/chat/completions
      tls: false
      egress:
        peers: [{namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: models}}}]
  aliases:
    public:
      agent-default: {provider: demo, model: echo-default}
      tier-light: {provider: demo, model: echo-light}
      tier-frontier: {provider: demo, model: echo-frontier}
  modelCatalog:
    prices:
      echo-light: {input: 1.00, cacheRead: 0.10, output: 2.00}
EOF
if [[ -n $CLUSTER_TOOLS ]]; then
  cat >"$work/cluster-tools-gateway.yaml" <<EOF
maku:
  runController:
    model:
      gateway:
        aliases:
          internal: [agent-default, tier-light]
maku-gateway:
  providers:
    stub:
      preset: custom
      existingSecret: demo-model
      key: apiKey
      dataClasses: [internal]
      host: e2e-stub.e2e.svc.cluster.local
      port: 8080
      path: /v1/chat/completions
      tls: false
      egress:
        peers: [{namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: e2e}}}]
  aliases:
    internal:
      agent-default: {provider: stub, model: e2e-stub}
      tier-light: {provider: stub, model: e2e-stub}
EOF
fi
# the gateway's caller below runs the echo image in agents: the run-pod policy must allow it
values+=(-f "$work/gateway.yaml" --set demo.model.apiKey=not-a-key
  --set "maku.runPodPolicy.extraImages={${PROBE_IMAGE%%[:@]*},${ECHO_IMAGE%%[:@]*}}")
[[ -z $METERING ]] || values+=(-f charts/agent-factory/tests/metering-values.yaml)
# The OTLP sink is the e2e stub's plain http port; each run's policy opens it to the stub's pods.
[[ -z $TRACING ]] || values+=(--set maku.runController.tracing.otlpEndpoint=http://e2e-stub.e2e.svc.cluster.local:8080
  --set maku.runController.tracing.collector.namespace=e2e --set-json 'maku.runController.tracing.collector.labels={"app.kubernetes.io/name":"e2e-stub"}')
if [[ -n $CLUSTER_TOOLS ]]; then
  values+=(--set maku.runController.clusterTools.url="http://cluster-tools.$NS.svc.cluster.local:8081/mcp"
    --set maku.runController.clusterTools.audiencePrefix=cluster-tools
    --set-json 'maku.runController.clusterTools.roles=["triager"]' --set-json 'maku.runController.clusterTools.classes=["internal"]'
    --set maku.runController.clusterTools.gateway.namespace="$NS" --set maku.runController.clusterTools.gateway.port=8081
    --set-json 'maku.runController.clusterTools.gateway.podLabels={"gateway.networking.k8s.io/gateway-name":"cluster-tools"}'
    --set-json 'maku.runController.clusterTools.readOnlyTools=["stub_read_status"]'
    --set maku.broker.roomTools.enabled=true --set maku.broker.roomTools.auth=tokenreview
    -f "$work/cluster-tools-gateway.yaml")
fi
# Not --wait: Helm's status poller once held a fresh CI cluster's rooms CRD "InProgress" for 2m; Established is what matters.
install_crds() {
  helm install af-crds charts/agent-factory-crds -n "$NS" --create-namespace --timeout 2m &&
    kubectl wait --for=condition=Established crd -l app.kubernetes.io/part-of=agent-factory --timeout=120s
}
# No --wait: the factory cannot become Ready with a dummy App; each part is awaited below.
install_umbrella() { helm install af charts/agent-factory -n "$NS" --create-namespace "${values[@]}" --timeout 5m; }
# gateway_prereqs: what the demo's gateway needs before the umbrella (step 7 R4).
gateway_prereqs() {
  step "the gateway's prerequisites: Gateway API $GATEWAY_API, agentgateway's CRDs and the echo provider"
  curl -fsSL "https://github.com/kubernetes-sigs/gateway-api/releases/download/$GATEWAY_API/standard-install.yaml" |
    kubectl apply --server-side -f - >/dev/null
  kubectl wait --for=condition=Established crd/gateways.gateway.networking.k8s.io crd/httproutes.gateway.networking.k8s.io --timeout=120s >/dev/null
  # agentgateway's CRDs, vendored and applied apart from any Helm release (too big for one, docs/gateway.md)
  kubectl apply --server-side -f config/agentgateway >/dev/null
  wait_established crd/agentgatewaybackends.agentgateway.dev crd/agentgatewaypolicies.agentgateway.dev \
    crd/agentgatewayparameters.agentgateway.dev crd/agentgatewaymodels.agentgateway.dev
  kubectl create namespace models >/dev/null
  kubectl -n models create configmap echo-llm --from-file=charts/maku-gateway/tests/probe/echo-llm.py >/dev/null
  kubectl -n models apply -f - >/dev/null <<EOF
apiVersion: apps/v1
kind: Deployment
metadata: {name: echo-llm}
spec:
  replicas: 1
  selector: {matchLabels: {app.kubernetes.io/name: echo-llm}}
  template:
    metadata: {labels: {app.kubernetes.io/name: echo-llm}}
    spec:
      automountServiceAccountToken: false
      securityContext: {runAsNonRoot: true, runAsUser: 65534, runAsGroup: 65534, seccompProfile: {type: RuntimeDefault}}
      containers:
        - name: echo
          image: $ECHO_IMAGE
          command: [python3, -u, /app/echo-llm.py, "8080"]
          ports: [{name: http, containerPort: 8080}]
          readinessProbe: {httpGet: {path: /healthz, port: http}}
          resources: {requests: {cpu: 10m, memory: 32Mi}, limits: {cpu: 200m, memory: 64Mi}}
          securityContext: {allowPrivilegeEscalation: false, readOnlyRootFilesystem: true, capabilities: {drop: [ALL]}}
          volumeMounts: [{name: app, mountPath: /app, readOnly: true}]
      volumes: [{name: app, configMap: {name: echo-llm}}]
---
apiVersion: v1
kind: Service
metadata: {name: echo-llm}
spec:
  selector: {app.kubernetes.io/name: echo-llm}
  ports: [{name: http, port: 8080, targetPort: http}]
EOF
}
crds=(agentruns factories mergepolicies repositories rooms tasks)
if [[ ${ADOPT:-} == 1 ]]; then
  # PR2: an install from before the CRD chart. Its subcharts' crds/ created the CRDs, with no Helm
  # ownership (Helm creates crds/ and never labels them); v4 step 8 removed those crds/, so this leg
  # creates them the same way. A Room is created, the CRDs are handed to the af-crds release
  # (docs/upgrading.md), and the CRD chart installs.
  gateway_prereqs
  step "ADOPT: the CRDs as a release's subcharts' crds/ created them, then the umbrella"
  for c in "${crds[@]}"; do kubectl create -f "config/crd/maku.ogenki.io_$c.yaml" >/dev/null; done
  install_umbrella
  for c in "${crds[@]}"; do kubectl wait --for=condition=Established "crd/$c.maku.ogenki.io" --timeout=60s; done
  # a Room is named with a C2 id: 8 characters of [a-z2-7]
  kubectl apply -f - <<EOF
apiVersion: maku.ogenki.io/v1alpha1
kind: Room
metadata: {name: adoptab2, namespace: $NS}
spec: {owner: "human:local", driver: "human:local", dataClass: public, repository: e2e/unused}
EOF
  uid=$(kubectl -n "$NS" get room adoptab2 -o jsonpath='{.metadata.uid}')
  msg=$(install_crds 2>&1) && die "agent-factory-crds installed over unowned CRDs; Helm must refuse them"
  grep -qF 'cannot be imported into the current release' <<<"$msg" || die "the refusal is not the import error: $msg"
  echo "ok: Helm refuses the CRDs before adoption"
  step "ADOPT: hand the CRDs to the af-crds release, then install the CRD chart"
  mapfile -t owned < <(kubectl get crd -o name | grep '\.maku\.ogenki\.io$')
  [[ ${#owned[@]} == "${#crds[@]}" ]] || die "expected ${#crds[@]} maku.ogenki.io CRDs, found ${#owned[@]}"
  kubectl label "${owned[@]}" app.kubernetes.io/managed-by=Helm --overwrite
  kubectl annotate "${owned[@]}" meta.helm.sh/release-name=af-crds meta.helm.sh/release-namespace="$NS" --overwrite
  install_crds
  [[ $(kubectl -n "$NS" get room adoptab2 -o jsonpath='{.metadata.uid}') == "$uid" ]] || die "the Room created before adoption is gone or replaced"
  for c in "${crds[@]}"; do
    [[ $(kubectl get "crd/$c.maku.ogenki.io" -o jsonpath='{.metadata.annotations.helm\.sh/resource-policy}') == keep ]] || die "$c.maku.ogenki.io lacks the keep annotation after adoption"
  done
  helm -n "$NS" get manifest af-crds | grep -c '^kind: CustomResourceDefinition$' | grep -qx 6 || die "the af-crds release does not own six CRDs"
  echo "ok: the CRDs are adopted by af-crds, kept, and the Room survived (uid $uid)"
else
  step "the CRD chart first, then the umbrella"
  install_crds
  gateway_prereqs
  if [[ -n $GATEWAY ]]; then
    if [[ -n $TRACING ]]; then
      step "the OTLP sink: the e2e stub, its throwaway TLS, and ingress from the runs namespace on http"
      kubectl create namespace e2e >/dev/null
      openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj '/CN=e2e-stub.e2e.svc.cluster.local' \
        -addext 'subjectAltName=DNS:e2e-stub.e2e.svc.cluster.local' -keyout "$work/stub.key" -out "$work/stub.crt" >/dev/null 2>&1
      kubectl -n e2e create secret generic e2e-stub-tls --from-file=tls.crt="$work/stub.crt" --from-file=tls.key="$work/stub.key" >/dev/null
      sed "s#ghcr.io/smana/maku-e2e-stub:e2e#ghcr.io/smana/maku-e2e-stub:$TAG#" charts/agent-factory/tests/e2e-stub.yaml | kubectl apply -f - >/dev/null
      kubectl -n e2e apply -f - >/dev/null <<EOF
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata: {name: e2e-stub-otlp}
spec:
  podSelector: {matchLabels: {app.kubernetes.io/name: e2e-stub}}
  policyTypes: [Ingress]
  ingress: [{from: [{namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: agents}}}], ports: [{protocol: TCP, port: http}]}]
EOF
      kubectl -n e2e rollout status deploy/e2e-stub --timeout=180s >/dev/null
    fi
  fi
  if [[ -n $EXTERNAL_DB ]]; then
    step "EXTERNAL_DB: a plain postgres:16 outside the chart, bootstrapped with docs/database.md"
    kubectl create namespace external-db >/dev/null
    kubectl -n external-db apply -f - >/dev/null <<EOF
apiVersion: apps/v1
kind: Deployment
metadata: {name: pg}
spec:
  replicas: 1
  selector: {matchLabels: {app.kubernetes.io/name: pg}}
  template:
    metadata: {labels: {app.kubernetes.io/name: pg}}
    spec:
      automountServiceAccountToken: false
      securityContext: {runAsNonRoot: true, runAsUser: 70, runAsGroup: 70, fsGroup: 70, seccompProfile: {type: RuntimeDefault}}
      containers:
        - name: postgres
          image: $EXTERNAL_PG_IMAGE
          env:
            - {name: POSTGRES_PASSWORD, value: e2e-superuser-only}
            - {name: PGDATA, value: /var/lib/postgresql/data/pgdata}
          ports: [{name: postgres, containerPort: 5432}]
          readinessProbe: {exec: {command: [pg_isready, -h, 127.0.0.1, -U, postgres]}, periodSeconds: 3}
          resources: {requests: {cpu: 100m, memory: 128Mi}, limits: {cpu: "1", memory: 512Mi}}
          securityContext: {allowPrivilegeEscalation: false, capabilities: {drop: [ALL]}}
          volumeMounts: [{name: data, mountPath: /var/lib/postgresql/data}, {name: run, mountPath: /var/run/postgresql}]
      volumes: [{name: data, emptyDir: {}}, {name: run, emptyDir: {}}]
---
apiVersion: v1
kind: Service
metadata: {name: pg}
spec:
  selector: {app.kubernetes.io/name: pg}
  ports: [{name: postgres, port: 5432, targetPort: postgres}]
EOF
    kubectl -n external-db rollout status deploy/pg --timeout=180s
    # The page's first sql block, as written: the five statements and the \connect between them.
    awk '/^```sql$/ {on=1; next} on && /^```$/ {exit} on' website/content/docs/install/database.md >"$work/bootstrap.sql"
    [[ $(grep -c '^CREATE ROLE' "$work/bootstrap.sql") == 3 ]] || die "docs/database.md's first sql block is not the bootstrap"
    kubectl -n external-db exec -i deploy/pg -- psql -v ON_ERROR_STOP=1 -U postgres -d postgres <"$work/bootstrap.sql"
    for r in owner broker retention; do
      pw=$(sed -nE "s/^CREATE ROLE rooms_$r LOGIN PASSWORD '([^']+)';$/\1/p" "$work/bootstrap.sql")
      [[ -n $pw ]] || die "no password for rooms_$r in the bootstrap"
      kubectl -n "$NS" create secret generic "rooms-$r-dsn" \
        --from-literal=uri="postgresql://rooms_$r:$pw@pg.external-db.svc:5432/rooms?sslmode=disable" >/dev/null
    done
    echo "ok: postgres:16 bootstrapped from docs/database.md, three DSN Secrets created"
  fi
  install_umbrella
fi

step "readiness"
if [[ -z $EXTERNAL_DB ]]; then
  kubectl -n "$NS" rollout status sts/rooms-db --timeout=180s
else
  ! kubectl -n "$NS" get sts rooms-db >/dev/null 2>&1 || die "postgres.enabled=false still installed the bundled rooms-db"
fi
kubectl -n "$NS" rollout status deploy/room-broker --timeout=180s
kubectl -n "$NS" rollout status deploy/run-controller --timeout=180s
init=$(kubectl -n "$NS" get pods -l app.kubernetes.io/name=room-broker -o jsonpath='{.items[0].status.initContainerStatuses[*].state.terminated.reason}')
[[ "$init" == *Completed* ]] || die "the broker's migrate init container did not complete: '$init'"
echo "ok: Postgres, broker (migrate init: $init) and run-controller are Ready"

step "the usage store: Ready, and it scrapes the model gateway"
# Two NetworkPolicies stand in between, on a CNI that enforces them: the store's, which admits the factory,
# and the gateway's, which admits the store on 15020. The API server's proxy reads the store for the test.
vmq() { kubectl get --raw "/api/v1/namespaces/$NS/services/demo-metrics:8428/proxy/api/v1/query?query=$(jq -rn --arg q "$1" '$q|@uri')"; }
kubectl -n "$NS" rollout status deploy/demo-metrics --timeout=180s
kubectl -n "$NS" rollout status deploy/af-agentgateway --timeout=180s
kubectl -n "$NS" wait --for=condition=Programmed gateway/model-gateway --timeout=180s
kubectl -n "$NS" rollout status deploy/model-gateway --timeout=180s
scraped=0
for _ in $(seq 24); do
  if vmq 'sum(up{job="model-gateway"})' 2>/dev/null | jq -e '(.data.result[0].value[1] // "0" | tonumber) >= 1' >/dev/null 2>&1; then scraped=1; break; fi
  sleep 5
done
((scraped)) || { vmq 'up' >&2 || true; kubectl -n "$NS" logs deploy/demo-metrics --tail=40 >&2 || true; die "the usage store does not scrape the model gateway"; }
echo "ok: the usage store is Ready and scrapes the model gateway"
if [[ -n $EXTERNAL_DB ]]; then
  mig=$(kubectl -n "$NS" logs deploy/room-broker -c migrate)
  [[ $(grep -c 'migration applied' <<<"$mig") -ge 16 ]] || { echo "$mig" >&2; die "migrate did not apply the schema to the external Postgres"; }
  grep -q 'schema up to date' <<<"$mig" || die "migrate did not finish on the external Postgres"
  echo "ok: the broker migrated postgres:16 from empty and serves"
fi

step "the retention CronJob (v4 D9): a manual run connects as rooms_retention and purges"
kubectl -n "$NS" create job --from=cronjob/room-broker-retention retention-now >/dev/null || die "no CronJob room-broker-retention"
kubectl -n "$NS" wait --for=condition=Complete job/retention-now --timeout=180s ||
  { kubectl -n "$NS" logs job/retention-now >&2 || true; die "the retention job did not complete"; }
kubectl -n "$NS" logs job/retention-now | grep -F 'purged expired rooms' || die "the retention job did not purge"
kubectl -n "$NS" delete job retention-now --wait=false >/dev/null

step "the factory parses its config, mounts everything and reports the dummy App"
found=0
for _ in $(seq 60); do
  kubectl -n "$NS" logs deploy/agent-factory --all-containers >"$work/all.log" 2>&1 || true
  # the App lookup is the first thing the factory does once its config has parsed
  if grep -F "find the App's installation" "$work/all.log" >"$work/factory.log"; then found=1; break; fi
  sleep 3
done
((found)) || { cat "$work/all.log" >&2; die "the factory did not log the App lookup failure (find the App's installation)"; }
head -3 "$work/factory.log"
! grep -E '(^|[^a-z])config: ' "$work/all.log" || die "the factory logged a config error"
kubectl -n "$NS" get pods -l app.kubernetes.io/name=agent-factory
reasons=$(kubectl -n "$NS" get pods -l app.kubernetes.io/name=agent-factory -o jsonpath='{.items[*].status.containerStatuses[*].state.waiting.reason}{.items[*].status.containerStatuses[*].lastState.terminated.reason}') || die "kubectl could not read the factory pods"
! grep -qE 'CreateContainerConfigError|ContainerCannotRun|InvalidImageName|ErrImage' <<<"$reasons" ||
  die "the factory failed before it started (a mount or the image)"

step "the merge policy catalog: three labelled MergePolicies admitted; a platform's own of a catalog name fails the render"
n=$(kubectl -n "$NS" get mergepolicies -l maku.ogenki.io/catalog=true -o name | wc -l)
[[ $n == 3 ]] || die "the API server holds $n catalog MergePolicies, want 3"
# A platform's own MergePolicy/docs: the installed one with its catalog label removed. The render
# reads it (lookup) and fails naming it, before any apply; listed in exclude, the render passes.
kubectl -n "$NS" label mergepolicy docs maku.ogenki.io/catalog- >/dev/null
msg=$(helm template af charts/agent-factory -n "$NS" "${values[@]}" --dry-run=server 2>&1 >/dev/null) &&
  die "the render over an unlabelled MergePolicy/docs passed; it must fail"
grep -qF 'MergePolicy docs exists and is not the catalog'"'"'s: add it to mergePolicies.catalog.exclude' <<<"$msg" ||
  die "the render over an unlabelled MergePolicy/docs failed otherwise: $msg"
helm template af charts/agent-factory -n "$NS" "${values[@]}" --dry-run=server --set-json 'mergePolicies.catalog.exclude=["docs"]' >/dev/null ||
  die "the render with docs excluded fails"
kubectl -n "$NS" label mergepolicy docs maku.ogenki.io/catalog=true >/dev/null
echo "ok: four catalog policies; MergePolicy docs not the catalog's fails the render, and passes once excluded"

step "per-run tokens (v4 D10): the factory writes run token Secrets and reads none; a run waits for its own"
# The dummy App never mints, and the factory never passes start-up: the Roles, the admission policy
# and the run-controller's wait are what is proved. The nightly proves a real mint.
sa=system:serviceaccount:$NS
for v in create patch delete; do
  kubectl auth can-i "$v" secrets -n agents --as="$sa:agent-factory" >/dev/null || die "the factory cannot $v Secrets in agents"
done
for v in get list watch; do
  ! kubectl auth can-i "$v" secrets -n agents --as="$sa:agent-factory" >/dev/null || die "the factory may $v Secrets in agents"
done
kubectl auth can-i get secret/run-abcdefgh-git -n agents --as="$sa:run-controller" >/dev/null || die "the run-controller cannot read a run's token Secret"
# The policy bounds the factory's writes: an apply over agent-model is refused, and answers no object.
# Server-side apply, as the minter writes: one PATCH, no read first (kubectl patch reads, which RBAC refuses).
for _ in $(seq 30); do
  refused=$(printf '%s\n' 'apiVersion: v1' 'kind: Secret' 'metadata: {name: agent-model, namespace: agents, labels: {x: "y"}}' |
    kubectl apply --server-side --force-conflicts --field-manager=probe --dry-run=server --as="$sa:agent-factory" -f - 2>&1) && refused=""
  grep -qF 'ValidatingAdmissionPolicy' <<<"$refused" && break
  sleep 2
done
grep -qF 'run token Secrets' <<<"$refused" || die "the factory's patch of agent-model was not refused by the run token policy: $refused"
echo "ok: the factory's patch of agent-model is refused (run token policy)"
# A run the factory creates waits Pending for its own Secret. In the unenforced leg the network
# preflight refuses every run first (by design): the run must end Failed, PreflightFailed, with no pod.
kubectl apply --as="$sa:agent-factory" -f - <<EOF
apiVersion: maku.ogenki.io/v1alpha1
kind: AgentRun
metadata: {name: run-abcdefgh, namespace: agents}
spec:
  role: implementer
  repository: Smana/demo
  baseRef: main
  principal: system:factory
  dataClass: public
  task: {text: "a run that never starts"}
  budget: {maxMinutes: 5}
EOF
want='Pending/SecretMissing/*run-abcdefgh-git*' what="waits Pending (SecretMissing) for its own token Secret"
[[ $NETPOL != unenforced ]] || { want='Failed/PreflightFailed/network:*' what="is refused by the network preflight (PreflightFailed)"; }
reason=""
for _ in $(seq 60); do
  reason=$(kubectl -n agents get agentruns.maku.ogenki.io run-abcdefgh -o jsonpath='{.status.phase}/{.status.conditions[?(@.type=="Ready")].reason}/{.status.conditions[?(@.type=="Ready")].message}') || reason=""
  # shellcheck disable=SC2053 # $want is a glob on purpose
  [[ $reason == $want ]] && break
  sleep 3
done
# shellcheck disable=SC2053
[[ $reason == $want ]] || die "the run is '$reason', want $want: a run without its token Secret $what"
! kubectl -n agents get pod run-abcdefgh >/dev/null 2>&1 || die "a pod started without the run's token Secret"
echo "ok: a run without its token Secret $what, with no pod"
kubectl -n agents delete agentruns.maku.ogenki.io run-abcdefgh --wait=false >/dev/null

step "no Cilium, cert-manager or CNPG objects"
# By API group: a core name such as `certificates` is not cert-manager's.
res=$(kubectl api-resources -o name) || die "kubectl api-resources failed"
! grep -E '(^|\.)(cilium\.io|cert-manager\.io|cnpg\.io)$' <<<"$res" || die "the cluster has Cilium, cert-manager or CNPG APIs; the test cluster must lack them"
for r in ciliumnetworkpolicies.cilium.io certificates.cert-manager.io issuers.cert-manager.io; do
  ! kubectl -n "$NS" get "$r" >/dev/null 2>&1 || die "$r is served"
done
objs=$(kubectl get all,cm,secret -A -o name) || die "kubectl could not list the objects"
! grep -E 'ciliumnetworkpolic|cert-manager' <<<"$objs" || die "a Cilium or cert-manager object exists"
echo "ok: the cluster has none of those APIs, and the install needed none"

# The probe helpers below are defined in every leg: later steps create pods in agents with them.
# The rooms-db assertions skip EXTERNAL_DB, which has no rooms-db.
if [[ -z $EXTERNAL_DB ]]; then
step "the bundled Postgres's NetworkPolicy: a run-labelled pod cannot reach rooms-db, the broker's pods can"
kubectl -n "$NS" get networkpolicy rooms-db
fi
# probe NAMESPACE LABELS: a short-lived pod connects to rooms-db:5432. Returns 0 when nc connected and
# 1 when nc itself failed (refused or timed out); a kubectl or image-pull failure, where the pod never
# printed its marker, dies instead of passing as "cannot reach".
# The pod passes the run-pod policy (charts/maku-core/templates/run-pod-policy.yaml): restricted, with
# limits (the runs quota needs them too), its image allow-listed through runPodPolicy.extraImages, and
# created in agents as the run-controller (impersonated): only it creates pods there.
probe_pod() { # probe_pod NAME LABELS
  local labels
  labels=$(tr ',' '\n' <<<"$2" | sed -E 's/^([^=]+)=(.*)$/"\1": "\2"/' | paste -sd, -)
  cat <<JSON
{"apiVersion": "v1", "kind": "Pod", "metadata": {"name": "$1", "labels": {$labels}},
 "spec": {"restartPolicy": "Never", "automountServiceAccountToken": false,
  "securityContext": {"runAsNonRoot": true, "runAsUser": 65534, "seccompProfile": {"type": "RuntimeDefault"}},
  "containers": [{"name": "probe", "image": "$PROBE_IMAGE",
   "command": ["sh", "-c", "echo np-probe-started; nc -z -w 5 rooms-db.$NS.svc 5432"],
   "resources": {"requests": {"cpu": "10m", "memory": "16Mi"}, "limits": {"cpu": "100m", "memory": "32Mi"}},
   "securityContext": {"allowPrivilegeEscalation": false, "readOnlyRootFilesystem": true, "capabilities": {"drop": ["ALL"]}}}]}}
JSON
}
probe() {
  local pod="np-probe-$RANDOM" out phase="" rc=0 _ as=()
  [[ $1 != agents ]] || as=(--as "system:serviceaccount:$NS:run-controller")
  probe_pod "$pod" "$2" | kubectl -n "$1" create "${as[@]}" -f - >/dev/null || die "kubectl could not create the probe pod in $1"
  for _ in $(seq 60); do
    phase=$(kubectl -n "$1" get pod "$pod" -o jsonpath='{.status.phase}') || phase=""
    [[ $phase == Succeeded || $phase == Failed ]] && break
    sleep 2
  done
  out=$(kubectl -n "$1" logs "$pod" 2>&1) || out=""
  kubectl -n "$1" delete pod "$pod" --now --wait=false >/dev/null 2>&1 || true
  grep -qF np-probe-started <<<"$out" || die "the probe pod in $1 did not run (phase '$phase'; image pull or kubectl failure): $out"
  [[ $phase == Succeeded ]] || rc=1
  return "$rc"
}
if [[ -z $EXTERNAL_DB ]]; then
kubectl get ns agents >/dev/null || die "the runs namespace agents does not exist"
# control: the broker's label from the release namespace connects (so a failure below is the policy, not DNS or the image)
# (the policy engine syncs a new pod's labels a moment after it starts: retry the control)
ctl=0
for _ in 1 2 3 4 5; do
  probe "$NS" app.kubernetes.io/name=room-broker && { ctl=1; break; }
  sleep 3
done
((ctl)) || die "the control pod labelled like the broker cannot reach rooms-db:5432"
echo "ok: a broker-labelled pod reaches rooms-db:5432"
# a run in the runs namespace, labelled as the run controller labels it
if probe agents agents.ogenki.io/run-id=np-probe,agents.ogenki.io/role=implementer,app.kubernetes.io/managed-by=run-controller; then
  case "$CLUSTER_KIND/$NETPOL" in
    # the unenforced leg's point: nothing enforces, and the preflight must say so (below)
    */unenforced) echo "ok: unenforced: a run-labelled pod reaches rooms-db:5432, as expected without enforcement" ;;
    # kindnet enforces NetworkPolicy from kind v0.24; if this node does not, say so rather than fail
    kind/*) echo "NOTE: kind did not enforce the NetworkPolicy here: enforcement is asserted on k3d only" ;;
    *) die "a run-labelled pod reached rooms-db:5432 although the policy admits only the broker" ;;
  esac
else
  echo "ok: a run-labelled pod in agents cannot reach rooms-db:5432 ($CLUSTER_KIND enforces NetworkPolicy)"
fi
if [[ -n $PILOT_DB ]]; then
  if probe "$NS" app.kubernetes.io/name=untrusted-neighbor; then
    die "an untrusted pod in $NS reached rooms-db:5432 although the policy admits only the broker, retention and backup jobs"
  fi
  echo "ok: an untrusted pod in $NS cannot reach rooms-db:5432 (AC3)"
fi
kubectl get pods -A -o name | grep -F np-probe- && die "a probe pod was left behind"
fi

if [[ $NETPOL != none ]]; then
  step "networkPolicies.mode kubernetes ($NETPOL): the egress proxy, the policies and the run-controller's network preflight"
  kubectl -n "$NS" rollout status deploy/egress-proxy --timeout=180s
  kubectl -n agents get networkpolicy default-deny >/dev/null || die "no default-deny NetworkPolicy in agents"
  for np in room-broker run-controller egress-proxy; do kubectl -n "$NS" get networkpolicy "$np" >/dev/null || die "no NetworkPolicy $np"; done
  # The first tick runs once the Secrets above exist; a probe pod takes up to a minute (pull, start, its
  # two denied attempts 3 s apart), so 3 minutes is the bound.
  want="preflight passed"
  [[ $NETPOL == kubernetes ]] || want="preflight failed: network:"
  found=0
  for _ in $(seq 90); do
    kubectl -n "$NS" logs deploy/run-controller >"$work/rc.log" 2>&1 || true
    if grep -qF "$want" "$work/rc.log"; then found=1; break; fi
    sleep 2
  done
  ((found)) || { tail -40 "$work/rc.log" >&2; die "the run-controller did not log '$want' within 3 minutes"; }
  grep -F "$want" "$work/rc.log" | head -1
  if [[ $NETPOL == kubernetes ]]; then
    # every replica: deploy/egress-proxy would read one of the two, and the probe's CONNECT may be on the other
    kubectl -n "$NS" logs -l app.kubernetes.io/name=egress-proxy --all-containers --prefix --tail=-1 >"$work/proxy.log" 2>&1 || true
    grep -qF "allow run=preflight github.com:443" "$work/proxy.log" ||
      { cat "$work/proxy.log" >&2; die "the egress proxy did not log the probe's CONNECT (allow run=preflight github.com:443)"; }
    echo "ok: the preflight passed, and its probe went through the egress proxy"
  else
    grep -F "preflight failed: network:" "$work/rc.log" | grep -qF "the CNI does not enforce NetworkPolicy" ||
      die "the network refusal does not say the CNI does not enforce NetworkPolicy"
    kubectl -n "$NS" port-forward deploy/run-controller 19090:9090 >/dev/null 2>&1 &
    pf=$!
    gauge=""
    for _ in $(seq 20); do
      gauge=$(curl -fsS http://127.0.0.1:19090/metrics 2>/dev/null | grep -F 'maku_run_controller_preflight_passed{check="network"}') && break
      sleep 1
    done
    kill "$pf" 2>/dev/null || true
    [[ $gauge == 'maku_run_controller_preflight_passed{check="network"} 0' ]] || die "the gauge is not network 0: '$gauge'"
    echo "ok: unenforced: the preflight refuses runs, and the gauge says $gauge"
  fi
  kubectl -n agents get pods -l agents.ogenki.io/run-id=preflight -o name | grep -q . && {
    sleep 10
    kubectl -n agents get pods -l agents.ogenki.io/run-id=preflight -o name | grep -q . && die "a probe pod was left behind"
  }
  true
fi

if [[ -n $PREFLIGHT ]]; then
  # After the run-controller's own preflight has decided (the step above), so run-path reads it.
  step "the install's preflight (v4 D24): maku preflight, each component's /preflight collected through the policies"
  # maku preflight runs the Job from the CronJob, reads its lines and deletes it; the demo's dummy App
  # and stub model fail by design, so its exit is 1, and 2 (no report) is the failure.
  rc=0
  go run ./cmd/maku preflight --namespace "$NS" --release af --json --no-outside >"$work/preflight.jsonl" || rc=$?
  ((rc <= 1)) || { cat "$work/preflight.jsonl" >&2; die "maku preflight exited $rc: no report"; }
  for _ in $(seq 10); do kubectl -n "$NS" get jobs -o name | grep -q maku-preflight- || break; sleep 1; done
  ! kubectl -n "$NS" get jobs -o name | grep -q maku-preflight- || die "maku preflight left its Job behind"
  cat "$work/preflight.jsonl"
  # outcome[/code] of one check, as the runner printed it
  pf() { jq -r --arg c "$1" --arg k "$2" 'select(.component == $c and .check == $k) | .outcome + (if .code != "" then "/" + .code else "" end)' "$work/preflight.jsonl"; }
  for k in kubernetes crds; do
    [[ $(pf "" "$k") == pass ]] || die "the cluster check $k is '$(pf "" "$k")', want pass"
  done
  [[ $(pf broker database) == pass ]] || die "the broker's database check is '$(pf broker database)', want pass"
  want=pass
  [[ $NETPOL != unenforced ]] || want=fail/run_path_network
  [[ $(pf run-controller run-path) == "$want" ]] || die "the run-controller's run-path is '$(pf run-controller run-path)', want $want"
  ! grep -q component_too_old "$work/preflight.jsonl" || die "a component does not serve /preflight"
  ! grep -qE 'postgres(ql)?://|password=|Bearer ' "$work/preflight.jsonl" || die "the preflight output holds a credential"
  [[ $(pf cli exposure) == skip ]] || die "maku preflight --no-outside did not skip the outside checks"
  echo "ok: maku preflight collects the cluster, the broker (database: pass) and the run-controller (run-path: $want)"
fi

if [[ -n $PILOT_DB ]]; then
  step "Tier-1 Pilot bundled Postgres (v5 AC1): TLS 1.3, hostssl, verify-full DSNs and operational notices"
  for s in rooms-db-ca rooms-db-tls; do
    kubectl -n "$NS" get secret "$s" >/dev/null || die "missing Tier-1 Pilot TLS Secret $s"
  done
  for s in rooms-broker-dsn rooms-owner-dsn rooms-retention-dsn; do
    dsn=$(kubectl -n "$NS" get secret "$s" -o jsonpath='{.data.uri}' | base64 -d)
    grep -qF 'sslmode=verify-full&sslrootcert=/etc/room-broker/db-ca/ca.crt' <<<"$dsn" ||
      die "$s does not enforce sslmode=verify-full with the database CA"
  done
  for guc in "ssl=on" "ssl_min_protocol_version=TLSv1.3" "password_encryption=scram-sha-256"; do
    k=${guc%%=*} want=${guc#*=}
    got=$(kubectl -n "$NS" exec sts/rooms-db -- psql -U postgres -d rooms -tAc "SHOW $k;" | tr -d '\r')
    [[ $got == "$want" ]] || die "rooms-db GUC $k is '$got', want '$want'"
  done
  echo "ok: rooms-db enforces ssl=on, TLSv1.3, scram-sha-256 and verify-full DSNs"

  # Negative control for hostssl: a broker-labelled pod passes NetworkPolicy, but pg_hba.conf must
  # refuse a plaintext connection (sslmode=disable) over the cluster network.
  broker_pw=$(kubectl -n "$NS" get secret rooms-db-passwords -o jsonpath='{.data.rooms_broker}' | base64 -d)
  kubectl -n "$NS" apply -f - >/dev/null <<EOF
apiVersion: v1
kind: Pod
metadata:
  name: pg-plain-probe
  labels: {app.kubernetes.io/name: room-broker}
spec:
  restartPolicy: Never
  automountServiceAccountToken: false
  securityContext: {runAsNonRoot: true, runAsUser: 999, runAsGroup: 999, seccompProfile: {type: RuntimeDefault}}
  containers:
    - name: psql
      image: $BUNDLED_PG_IMAGE
      command:
        - sh
        - -c
        - |
          echo plain-probe-started
          # Retry while kube-router syncs the new pod's room-broker label into the rooms-db NetworkPolicy ipset.
          rc=1
          out=""
          for _ in 1 2 3 4 5 6 7 8 9 10; do
            rc=0
            out=\$(psql "postgresql://rooms_broker:\$PW@rooms-db.$NS.svc:5432/rooms?sslmode=disable" -c 'SELECT 1' 2>&1) || rc=\$?
            if [ "\$rc" -eq 0 ] || ! printf '%s\n' "\$out" | grep -qE 'Connection refused|timeout expired'; then
              printf '%s\n' "\$out"
              exit "\$rc"
            fi
            sleep 2
          done
          printf '%s\n' "\$out"
          exit "\$rc"
      env: [{name: PW, value: "$broker_pw"}]
      resources: {requests: {cpu: 10m, memory: 32Mi}, limits: {cpu: 200m, memory: 128Mi}}
      securityContext: {allowPrivilegeEscalation: false, readOnlyRootFilesystem: true, capabilities: {drop: [ALL]}}
EOF
  plain_phase=""
  for _ in $(seq 60); do
    plain_phase=$(kubectl -n "$NS" get pod pg-plain-probe -o jsonpath='{.status.phase}') || plain_phase=""
    [[ $plain_phase == Succeeded || $plain_phase == Failed ]] && break
    sleep 2
  done
  plain_out=$(kubectl -n "$NS" logs pg-plain-probe 2>&1) || plain_out=""
  kubectl -n "$NS" delete pod pg-plain-probe --now --wait=false >/dev/null 2>&1 || true
  grep -qF plain-probe-started <<<"$plain_out" || die "plain TLS probe did not run (phase '$plain_phase'): $plain_out"
  [[ $plain_phase == Failed ]] || die "plaintext connection to rooms-db succeeded despite hostssl: $plain_out"
  grep -qE 'no pg_hba\.conf entry|no encryption' <<<"$plain_out" ||
    die "plaintext connection failed, but not because of hostssl: $plain_out"
  echo "ok: hostssl rejects plaintext connections from a broker-labelled pod"

  # Operational banner notices: GET /api/install must surface db_single_replica and db_backups_off.
  fetch_install_unsafe() {
    local pf out=""
    kubectl -n "$NS" port-forward deploy/room-broker 18080:8080 >/dev/null 2>&1 &
    pf=$!
    for _ in $(seq 20); do
      # human.mode=local gates every route on LoopbackOrigins(publicURL), which defaults to http://localhost:8080.
      out=$(curl -fsS -H 'Host: localhost:8080' -H 'Origin: http://localhost:8080' http://127.0.0.1:18080/api/install 2>/dev/null) && break
      sleep 1
    done
    kill "$pf" 2>/dev/null || true
    wait "$pf" 2>/dev/null || true
    [[ -n $out ]] || die "GET /api/install returned nothing"
    printf '%s\n' "$out"
  }
  install_json=$(fetch_install_unsafe)
  jq -e '(.unsafe | index("db_single_replica") != null) and (.unsafe | index("db_backups_off") != null)' <<<"$install_json" >/dev/null ||
    die "GET /api/install missing db_single_replica or db_backups_off: $install_json"
  echo "ok: GET /api/install surfaces db_single_replica and db_backups_off"

  step "Tier-1 Pilot backup & restore drill (v5 AC4): CronJob/rooms-db-backup -> fresh Postgres -> maku-broker migrate"
  src_revs=$(kubectl -n "$NS" exec sts/rooms-db -- psql -U postgres -d rooms -tAc 'SELECT count(*) FROM room_broker_revisions;' | tr -d '[:space:]')
  src_rls=$(kubectl -n "$NS" exec sts/rooms-db -- psql -U postgres -d rooms -tAc "SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = 'public' AND c.relrowsecurity;" | tr -d '[:space:]')
  [[ $src_revs =~ ^[0-9]+$ && $src_revs -ge 16 ]] || die "expected >= 16 room_broker_revisions in rooms-db, got '$src_revs'"
  [[ $src_rls =~ ^[0-9]+$ && $src_rls -gt 0 ]] || die "expected RLS-enabled tables in rooms-db, got '$src_rls'"

  kubectl create namespace backup-sink >/dev/null
  kubectl -n backup-sink apply -f - >/dev/null <<EOF
apiVersion: apps/v1
kind: Deployment
metadata: {name: backup-sink}
spec:
  replicas: 1
  selector: {matchLabels: {app.kubernetes.io/name: backup-sink}}
  template:
    metadata: {labels: {app.kubernetes.io/name: backup-sink}}
    spec:
      automountServiceAccountToken: false
      securityContext: {runAsNonRoot: true, runAsUser: 65534, runAsGroup: 65534, seccompProfile: {type: RuntimeDefault}}
      containers:
        - name: sink
          image: $ECHO_IMAGE
          command:
            - python3
            - -u
            - -c
            - |
              import http.server, os
              class H(http.server.BaseHTTPRequestHandler):
                  def do_PUT(self):
                      n = int(self.headers.get("Content-Length", "0"))
                      data = self.rfile.read(n)
                      with open("/tmp/rooms.dump", "wb") as f:
                          f.write(data)
                      self.send_response(200); self.end_headers(); self.wfile.write(b"ok\n")
                  def do_GET(self):
                      if self.path == "/healthz":
                          self.send_response(200); self.end_headers(); self.wfile.write(b"ok\n"); return
                      if not os.path.exists("/tmp/rooms.dump"):
                          self.send_response(404); self.end_headers(); return
                      data = open("/tmp/rooms.dump", "rb").read()
                      self.send_response(200); self.send_header("Content-Length", str(len(data))); self.end_headers(); self.wfile.write(data)
              http.server.HTTPServer(("0.0.0.0", 8080), H).serve_forever()
          ports: [{name: http, containerPort: 8080}]
          readinessProbe: {httpGet: {path: /healthz, port: http}}
          resources: {requests: {cpu: 10m, memory: 32Mi}, limits: {cpu: 200m, memory: 64Mi}}
          securityContext: {allowPrivilegeEscalation: false, readOnlyRootFilesystem: true, capabilities: {drop: [ALL]}}
          volumeMounts: [{name: tmp, mountPath: /tmp}]
      volumes: [{name: tmp, emptyDir: {}}]
---
apiVersion: v1
kind: Service
metadata: {name: backup-sink}
spec:
  selector: {app.kubernetes.io/name: backup-sink}
  ports: [{name: http, port: 8080, targetPort: http}]
EOF
  kubectl -n backup-sink rollout status deploy/backup-sink --timeout=120s >/dev/null

  cat >"$work/pilot-backup.yaml" <<EOF
postgres:
  backup:
    enabled: true
    destination: http://backup-sink.backup-sink.svc.cluster.local:8080/rooms.dump
    uploader:
      image: $ECHO_IMAGE
      command:
        - python3
        - -c
        - |
          import os, urllib.request
          name = open("/backup/latest.name").read().strip()
          data = open("/backup/" + name, "rb").read()
          req = urllib.request.Request(os.environ["BACKUP_DESTINATION"], data=data, method="PUT")
          with urllib.request.urlopen(req, timeout=30) as r:
              print("uploaded", name, len(data), r.status)
    egress:
      to:
        - to:
            - namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: backup-sink}}
              podSelector: {matchLabels: {app.kubernetes.io/name: backup-sink}}
          ports: [{protocol: TCP, port: 8080}]
maku:
  broker:
    database:
      backupsOff: false
EOF
  values+=(-f "$work/pilot-backup.yaml")
  helm upgrade af charts/agent-factory -n "$NS" "${values[@]}" --timeout 5m >/dev/null
  kubectl -n "$NS" rollout status deploy/room-broker --timeout=180s >/dev/null
  kubectl -n "$NS" get networkpolicy rooms-db-backup >/dev/null || die "missing NetworkPolicy rooms-db-backup"
  install_json_after=$(fetch_install_unsafe)
  jq -e '(.unsafe | index("db_single_replica") != null) and (.unsafe | index("db_backups_off") == null)' <<<"$install_json_after" >/dev/null ||
    die "enabling backup did not clear db_backups_off while keeping db_single_replica: $install_json_after"
  echo "ok: enabling backup cleared db_backups_off and kept db_single_replica"

  kubectl -n "$NS" create job --from=cronjob/rooms-db-backup backup-drill >/dev/null || die "missing CronJob rooms-db-backup"
  kubectl -n "$NS" wait --for=condition=Complete job/backup-drill --timeout=180s ||
    { kubectl -n "$NS" logs job/backup-drill --all-containers >&2 || true; die "backup-drill job did not complete"; }
  kubectl -n "$NS" logs job/backup-drill -c upload | grep -F 'uploaded rooms-' || die "backup-drill did not upload dump"
  kubectl -n "$NS" delete job backup-drill --wait=false >/dev/null
  kubectl get --raw /api/v1/namespaces/backup-sink/services/http:backup-sink:8080/proxy/rooms.dump >"$work/rooms.dump"
  [[ -s $work/rooms.dump && $(head -c 5 "$work/rooms.dump") == "PGDMP" ]] || die "uploaded backup is not a custom-format PostgreSQL dump"
  echo "ok: CronJob/rooms-db-backup dumped over TLS verify-full and uploaded $(wc -c <"$work/rooms.dump" | tr -d ' ') bytes"

  # Restore into a fresh Postgres instance bootstrapped from docs/database.md and verify with maku-broker migrate.
  kubectl create namespace restore-db >/dev/null
  kubectl -n restore-db apply -f - >/dev/null <<EOF
apiVersion: apps/v1
kind: Deployment
metadata: {name: pg-restore}
spec:
  replicas: 1
  selector: {matchLabels: {app.kubernetes.io/name: pg-restore}}
  template:
    metadata: {labels: {app.kubernetes.io/name: pg-restore}}
    spec:
      automountServiceAccountToken: false
      securityContext: {runAsNonRoot: true, runAsUser: 999, runAsGroup: 999, fsGroup: 999, seccompProfile: {type: RuntimeDefault}}
      containers:
        - name: postgres
          image: $BUNDLED_PG_IMAGE
          env:
            - {name: POSTGRES_PASSWORD, value: e2e-restore-only}
            - {name: PGDATA, value: /var/lib/postgresql/data/pgdata}
          ports: [{name: postgres, containerPort: 5432}]
          readinessProbe: {exec: {command: [pg_isready, -h, 127.0.0.1, -U, postgres]}, periodSeconds: 3}
          resources: {requests: {cpu: 100m, memory: 128Mi}, limits: {cpu: "1", memory: 512Mi}}
          securityContext: {allowPrivilegeEscalation: false, capabilities: {drop: [ALL]}}
          volumeMounts: [{name: data, mountPath: /var/lib/postgresql/data}, {name: run, mountPath: /var/run/postgresql}]
      volumes: [{name: data, emptyDir: {}}, {name: run, emptyDir: {}}]
---
apiVersion: v1
kind: Service
metadata: {name: pg-restore}
spec:
  selector: {app.kubernetes.io/name: pg-restore}
  ports: [{name: postgres, port: 5432, targetPort: postgres}]
EOF
  kubectl -n restore-db rollout status deploy/pg-restore --timeout=180s >/dev/null
  awk '/^```sql$/ {on=1; next} on && /^```$/ {exit} on' website/content/docs/install/database.md >"$work/restore-bootstrap.sql"
  kubectl -n restore-db exec -i deploy/pg-restore -- psql -v ON_ERROR_STOP=1 -U postgres -d postgres <"$work/restore-bootstrap.sql" >/dev/null
  owner_pw=$(sed -nE "s/^CREATE ROLE rooms_owner LOGIN PASSWORD '([^']+)';$/\1/p" "$work/restore-bootstrap.sql")
  [[ -n $owner_pw ]] || die "no password for rooms_owner in docs/database.md"
  kubectl -n restore-db exec -i deploy/pg-restore -- \
    pg_restore --no-owner --exit-on-error --dbname="postgresql://rooms_owner:$owner_pw@127.0.0.1:5432/rooms" <"$work/rooms.dump"
  dst_revs=$(kubectl -n restore-db exec deploy/pg-restore -- psql -U postgres -d rooms -tAc 'SELECT count(*) FROM room_broker_revisions;' | tr -d '[:space:]')
  dst_rls=$(kubectl -n restore-db exec deploy/pg-restore -- psql -U postgres -d rooms -tAc "SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = 'public' AND c.relrowsecurity;" | tr -d '[:space:]')
  [[ $dst_revs == "$src_revs" ]] || die "restored room_broker_revisions count is '$dst_revs', want '$src_revs'"
  [[ $dst_rls == "$src_rls" ]] || die "restored RLS table count is '$dst_rls', want '$src_rls'"

  kubectl -n restore-db apply -f - >/dev/null <<EOF
apiVersion: v1
kind: Pod
metadata: {name: migrate-verify}
spec:
  restartPolicy: Never
  automountServiceAccountToken: false
  securityContext: {runAsNonRoot: true, runAsUser: 65532, runAsGroup: 65532, seccompProfile: {type: RuntimeDefault}}
  containers:
    - name: migrate
      image: ghcr.io/smana/maku-broker:$TAG
      imagePullPolicy: Never
      args: [migrate]
      env:
        - {name: ROOMS_MIGRATION_DATABASE_URL, value: "postgresql://rooms_owner:$owner_pw@pg-restore.restore-db.svc:5432/rooms?sslmode=disable"}
      resources: {requests: {cpu: 50m, memory: 64Mi}, limits: {cpu: 200m, memory: 128Mi}}
      securityContext: {allowPrivilegeEscalation: false, readOnlyRootFilesystem: true, capabilities: {drop: [ALL]}}
EOF
  mig_phase=""
  for _ in $(seq 60); do
    mig_phase=$(kubectl -n restore-db get pod migrate-verify -o jsonpath='{.status.phase}') || mig_phase=""
    [[ $mig_phase == Succeeded || $mig_phase == Failed ]] && break
    sleep 2
  done
  mig_out=$(kubectl -n restore-db logs migrate-verify 2>&1) || mig_out=""
  if [[ $mig_phase != Succeeded ]] || ! grep -qF 'schema up to date' <<<"$mig_out"; then
    die "maku-broker migrate verification on restored DB failed (phase '$mig_phase'): $mig_out"
  fi
  echo "ok: restored into fresh Postgres ($dst_revs revisions, $dst_rls RLS tables) and maku-broker migrate reported schema up to date (AC4)"
fi

step "the runs namespace: its ResourceQuota, and the run-pod policy refuses a pod nobody but the run-controller made"
kubectl -n agents get resourcequota runs >/dev/null || die "the ResourceQuota runs is missing from agents"
kubectl get validatingadmissionpolicy "maku-$NS-run-pods" >/dev/null || die "the run-pod policy is missing"
refused=$(probe_pod np-refused app.kubernetes.io/name=np-refused | kubectl -n agents create -f - 2>&1) &&
  die "an admin's pod in agents was admitted: $refused"
grep -qF "only the run-controller" <<<"$refused" || die "an admin's pod in agents was refused, but not by the run-pod policy: $refused"
echo "ok: the quota is present and the run-pod policy refuses an admin's pod in agents"
# Not asserted here: the factory's ops port (9090, probes) stays open. The factory crash-loops on the
# dummy GitHub App, so nothing serves 9090 and a live check could not pass; render.sh asserts the rule.

if [[ -n $GATEWAY ]]; then
  step "the model gateway: a run-like token reaches its alias, and only its alias"
  kubectl -n "$NS" rollout status deploy/af-agentgateway --timeout=180s
  kubectl -n "$NS" wait --for=condition=Programmed gateway/model-gateway --timeout=180s
  kubectl -n "$NS" rollout status deploy/model-gateway --timeout=180s
  kubectl -n "$NS" get networkpolicy model-gateway >/dev/null || die "no NetworkPolicy model-gateway"
  kubectl -n agents create serviceaccount run-gwprobe2 >/dev/null
  if [[ $NETPOL != none ]]; then
    # The runs namespace is default-deny: the probe gets the egress a run's own policy gives it to the
    # gateway (F9), DNS and the gateway's proxies, and nothing else.
    kubectl apply -f - >/dev/null <<EOF
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata: {name: gw-caller, namespace: agents}
spec:
  podSelector: {matchLabels: {agents.ogenki.io/run-id: gwprobe2}}
  policyTypes: [Egress]
  egress:
    - to: [{namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: kube-system}}}]
      ports: [{port: 53, protocol: UDP}, {port: 53, protocol: TCP}]
    - to:
        - namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: $NS}}
          podSelector: {matchLabels: {gateway.networking.k8s.io/gateway-name: model-gateway}}
EOF
  fi
  # A run-like pod (the run-controller's label, created as the run-controller: only it creates pods in
  # agents), holding a projected token for maku-gateway.public.tier-light. It calls three times: its
  # alias with its token, another alias with the same token, its alias with no token. The JWKS is
  # fetched and pushed asynchronously, so the first call is retried for up to 2 minutes.
  kubectl -n agents create --as "system:serviceaccount:$NS:run-controller" -f - >/dev/null <<EOF
apiVersion: v1
kind: Pod
metadata: {name: gw-caller, labels: {agents.ogenki.io/run-id: gwprobe2}}
spec:
  serviceAccountName: run-gwprobe2
  restartPolicy: Never
  automountServiceAccountToken: false
  securityContext: {runAsNonRoot: true, runAsUser: 65534, seccompProfile: {type: RuntimeDefault}}
  containers:
    - name: caller
      image: $ECHO_IMAGE
      command:
        - python3
        - -c
        - |
          import json, time, urllib.error, urllib.request
          base = "http://model-gateway.$NS.svc.cluster.local:8080/m/%s/v1/chat/completions"
          def call(alias, token):
              req = urllib.request.Request(base % alias, method="POST",
                  data=json.dumps({"model": alias, "messages": [{"role": "user", "content": "hi"}]}).encode(),
                  headers={"Content-Type": "application/json"})
              if token:
                  req.add_header("Authorization", "Bearer " + open("/tokens/model").read().strip())
              try:
                  with urllib.request.urlopen(req, timeout=20) as r:
                      return r.status, r.read().decode()
              except urllib.error.HTTPError as e:
                  return e.code, e.read().decode()
              except OSError as e:
                  return 0, str(e)
          for _ in range(40):
              code, body = call("tier-light", True)
              if code == 200:
                  break
              time.sleep(3)
          print("own", code, body, flush=True)
          print("other", *call("tier-frontier", True), flush=True)
          print("none", *call("tier-light", False), flush=True)
      resources: {requests: {cpu: 10m, memory: 32Mi}, limits: {cpu: 200m, memory: 64Mi}}
      securityContext: {allowPrivilegeEscalation: false, readOnlyRootFilesystem: true, capabilities: {drop: [ALL]}}
      volumeMounts: [{name: tokens, mountPath: /tokens, readOnly: true}]
  volumes:
    - name: tokens
      projected:
        sources: [{serviceAccountToken: {audience: maku-gateway.public.tier-light, expirationSeconds: 3600, path: model}}]
EOF
  phase=""
  for _ in $(seq 90); do
    phase=$(kubectl -n agents get pod gw-caller -o jsonpath='{.status.phase}') || phase=""
    [[ $phase == Succeeded || $phase == Failed ]] && break
    sleep 2
  done
  out=$(kubectl -n agents logs gw-caller 2>&1) || out=""
  echo "$out"
  own=$(grep '^own ' <<<"$out") || die "the gateway caller printed nothing (phase '$phase')"
  [[ $own == "own 200 "* ]] || { kubectl -n "$NS" logs deploy/model-gateway --tail=40 >&2 || true; kubectl -n "$NS" logs deploy/af-agentgateway --tail=40 >&2 || true; die "the run-like token was not served on its alias: $own"; }
  report=$(sed -E 's/^own 200 //' <<<"$own" | jq -r '.choices[0].message.content')
  # the provider sees the gateway's key from demo-model ("Bearer not-a-key", 16 characters), never the run's token
  jq -e '.model == "echo-light" and .path == "/provider/v1/chat/completions" and .authorization == "len=16" and .["x-ar-agent"] == "system:serviceaccount:agents:run-gwprobe2"' <<<"$report" >/dev/null ||
    die "the provider saw the wrong request: $report"
  grep -q '^other 403 ' <<<"$out" || die "the tier-light token was not refused 403 on tier-frontier: $(grep '^other' <<<"$out")"
  grep -q '^none 401 ' <<<"$out" || die "a call without a token was not refused 401: $(grep '^none' <<<"$out")"
  kubectl -n agents delete pod gw-caller --now --wait=false >/dev/null 2>&1 || true
  kubectl -n agents delete networkpolicy gw-caller --ignore-not-found >/dev/null
  echo "ok: 200 on its alias (model echo-light, sub run-gwprobe2, the provider key from its Secret, never the token), 403 on another alias, 401 without a token"

  step "a run in model.mode gateway: its own token, no provider key in the runs namespace"
  ! kubectl -n agents get secret agent-model >/dev/null 2>&1 || die "agent-model exists in agents: model.mode gateway puts no provider key there"
  ! kubectl -n agents get secret -o name | grep -v -E '/(agent-git|agent-git-read|run-[a-z2-7]{8}-git)$' || die "a Secret other than git tokens exists in agents"
  # A run created as the factory creates it (the dummy App starts none, and only the factory may create
  # AgentRuns). Its token Secret is written as the minter writes it, with a dummy token: the harness
  # clones a public repository anonymously, then calls its model, agent-default, through the gateway.
  run="run-gwrunab2"
  # The traceparent the factory stamps at CREATE (runs.AnnTraceparent): TRACING=1 finds the run's span under it.
  trace_id=4bf92f3577b34da6a3ce929d0e0e4736
  kubectl apply --as="$sa:agent-factory" -f - >/dev/null <<EOF
apiVersion: maku.ogenki.io/v1alpha1
kind: AgentRun
metadata: {name: $run, namespace: agents, annotations: {agents.ogenki.io/traceparent: 00-$trace_id-00f067aa0ba902b7-01}}
spec:
  role: implementer
  repository: ${GATEWAY_RUN_REPO:-Smana/maku-demo}
  principal: system:factory
  dataClass: public
  model: agent-default
  task: {text: "Reply with one short sentence; change nothing."}
  budget: {maxMinutes: 10}
EOF
  uid=$(kubectl -n agents get agentruns.maku.ogenki.io "$run" -o jsonpath='{.metadata.uid}')
  kubectl apply -f - >/dev/null <<EOF
apiVersion: v1
kind: Secret
metadata:
  name: $run-git
  namespace: agents
  labels: {app.kubernetes.io/managed-by: maku-factory, maku.ogenki.io/run: $run}
  annotations: {maku.ogenki.io/expires-at: "$(date -u -d '+1 hour' +%Y-%m-%dT%H:%M:%SZ)"}
  ownerReferences: [{apiVersion: maku.ogenki.io/v1alpha1, kind: AgentRun, name: $run, uid: $uid}]
stringData: {token: dummy-not-a-token}
EOF
  for _ in $(seq 90); do kubectl -n agents get pod "$run" >/dev/null 2>&1 && break; sleep 2; done
  kubectl -n agents get pod "$run" >/dev/null 2>&1 || { kubectl -n agents get agentrun "$run" -o yaml >&2; die "the run-controller created no pod for $run"; }
  pod=$(kubectl -n agents get pod "$run" -o json)
  jq -e '[.spec.volumes[] | select(.secret.secretName == "agent-model")] | length == 0' <<<"$pod" >/dev/null || die "the run pod mounts agent-model"
  jq -e '[.spec.volumes[] | select(.name == "model-token") | .projected.sources[].serviceAccountToken | .audience + " " + (.expirationSeconds | tostring)] == ["maku-gateway.public.agent-default 1200"]' <<<"$pod" >/dev/null ||
    die "the run pod's token is not maku-gateway.public.agent-default for the deadline plus 600 s: $(jq -c '.spec.volumes' <<<"$pod")"
  jq -e '[.spec.containers[0].env[] | select(.name == "LLM_BASE_URL" or .name == "LLM_API_KEY_FILE" or .name == "MODEL") | .value] == ["agent-default", "http://model-gateway.'"$NS"'.svc.cluster.local:8080/m/agent-default/v1", "/run/agent/model/token"]' <<<"$pod" >/dev/null ||
    die "the run pod's model env is wrong: $(jq -c '[.spec.containers[0].env[] | select(.name | test("MODEL|LLM_"))]' <<<"$pod")"
  echo "ok: the run pod holds its own token (maku-gateway.public.agent-default, 1200 s) and no model Secret"
  # The harness's first model call: the provider reports the verified subject the gateway forwarded.
  sub="system:serviceaccount:agents:$run"
  seen=0
  for _ in $(seq 150); do
    if kubectl -n models logs deploy/echo-llm 2>/dev/null | jq -c "select(.[\"x-ar-agent\"] == \"$sub\")" 2>/dev/null | grep -q .; then seen=1; break; fi
    sleep 4
  done
  ((seen)) || { kubectl -n agents logs "$run" -c harness --tail=60 >&2 || true; kubectl -n "$NS" logs deploy/model-gateway --tail=40 >&2 || true; die "the run's harness never reached its model through the gateway as $sub"; }
  kubectl -n models logs deploy/echo-llm | jq -c "select(.[\"x-ar-agent\"] == \"$sub\")" | head -1
  # The gateway's access log names the run by its token's subject (x_ar_agent), the field ANR's dashboards read.
  kubectl -n "$NS" logs deploy/model-gateway --tail=400 | grep -F "$sub" | grep -qF x_ar_agent || die "the gateway's access log has no x_ar_agent=$sub"
  kubectl -n "$NS" logs deploy/model-gateway --tail=400 | grep -F "$sub" | head -1 | cut -c1-400
  phase=$(kubectl -n agents get agentrun "$run" -o jsonpath='{.status.phase}')
  echo "ok: the run reached its model through the gateway as $sub (run phase now '$phase'); agents holds no provider key"
  if [[ -n $TRACING ]]; then
    step "run traces: the run's span reaches the OTLP sink under its task's trace id"
    jq -e --arg tp "00-$trace_id-00f067aa0ba902b7-01" '[.spec.containers[0].env[] | select(.name == "OTEL_EXPORTER_OTLP_ENDPOINT" or .name == "TRACEPARENT") | .value] == ["http://e2e-stub.e2e.svc.cluster.local:8080", $tp]' <<<"$pod" >/dev/null ||
      die "the run's harness lacks its trace env: $(jq -c '[.spec.containers[0].env[] | select(.name | test("OTEL|TRACE"))]' <<<"$pod")"
    if [[ $NETPOL == kubernetes ]]; then
      kubectl -n agents get networkpolicy "$run" -o json | jq -e '[.spec.egress[] | select(.to[0].namespaceSelector.matchLabels."kubernetes.io/metadata.name" == "e2e")] == [{"to": [{"namespaceSelector": {"matchLabels": {"kubernetes.io/metadata.name": "e2e"}}, "podSelector": {"matchLabels": {"app.kubernetes.io/name": "e2e-stub"}}}], "ports": [{"protocol": "TCP", "port": 8080}]}]' >/dev/null ||
        die "the run's NetworkPolicy does not open exactly the collector's port: $(kubectl -n agents get networkpolicy "$run" -o jsonpath='{.spec.egress}')"
      echo "ok: the run's NetworkPolicy opens the collector's pods on 8080, and nothing else in e2e"
    fi
    traced=0
    for _ in $(seq 90); do
      if kubectl get --raw "/api/v1/namespaces/e2e/services/http:e2e-stub:8080/proxy/__traces" 2>/dev/null | jq -e --arg id "$trace_id" 'index($id) != null' >/dev/null 2>&1; then traced=1; break; fi
      sleep 4
    done
    ((traced)) || { kubectl -n agents logs "$run" -c harness --tail=60 >&2 || true; die "no span with the task's trace id $trace_id reached the sink: $(kubectl get --raw /api/v1/namespaces/e2e/services/http:e2e-stub:8080/proxy/__traces 2>&1)"; }
    echo "ok: the run's span reached the sink under the task's trace id $trace_id"
  fi
  if [[ -n $CLUSTER_TOOLS ]]; then
    step "cluster tools: a triager reads through the gateway, another role has no server, and a write is denied"
    sed -e "s#__ISSUER__#$issuer#" -e "s/namespace: maku/namespace: $NS/g" -e "s/kubernetes.io\/metadata.name: maku/kubernetes.io\/metadata.name: $NS/g" \
      charts/agent-factory/tests/cluster-tools.yaml | kubectl apply -f - >/dev/null
    kubectl -n "$NS" wait gateway/cluster-tools --for=condition=Programmed --timeout=180s >/dev/null
    kubectl apply -f - >/dev/null <<EOF
apiVersion: maku.ogenki.io/v1alpha1
kind: Room
metadata: {name: clustab2, namespace: $NS}
spec: {owner: "human:local", driver: "human:local", dataClass: internal, repository: ${GATEWAY_RUN_REPO:-Smana/maku-demo}, approvals: {profile: unattended}}
EOF
    cluster_run() {
      local run="$1" role="$2" task="$3" uid
      kubectl apply --as="$sa:agent-factory" -f - >/dev/null <<EOF
apiVersion: maku.ogenki.io/v1alpha1
kind: AgentRun
metadata: {name: $run, namespace: agents}
spec:
  role: $role
  repository: ${GATEWAY_RUN_REPO:-Smana/maku-demo}
  baseRef: main
  principal: system:factory
  dataClass: internal
  model: agent-default
  roomRef: clustab2
  task: {text: "$task"}
  budget: {maxMinutes: 10}
EOF
      uid=$(kubectl -n agents get agentrun "$run" -o jsonpath='{.metadata.uid}')
      kubectl apply -f - >/dev/null <<EOF
apiVersion: v1
kind: Secret
metadata:
  name: $run-git
  namespace: agents
  labels: {app.kubernetes.io/managed-by: maku-factory, maku.ogenki.io/run: $run}
  annotations: {maku.ogenki.io/expires-at: "$(date -u -d '+1 hour' +%Y-%m-%dT%H:%M:%SZ)"}
  ownerReferences: [{apiVersion: maku.ogenki.io/v1alpha1, kind: AgentRun, name: $run, uid: $uid}]
stringData: {token: dummy-not-a-token}
EOF
      for _ in $(seq 90); do kubectl -n agents get pod "$run" >/dev/null 2>&1 && break; sleep 2; done
      kubectl -n agents get pod "$run" >/dev/null 2>&1 || die "the run-controller created no pod for $run"
    }
    cluster_run run-cltriage triager "cluster-tools-acceptance cluster_stub_read_status"
    cluster_run run-climplem implementer "Finish without changing anything."
    triage_pod=$(kubectl -n agents get pod run-cltriage -o json)
    jq -e '[.spec.volumes[] | select(.name == "cluster-tools-token") | .projected.sources[].serviceAccountToken.audience] == ["cluster-tools.triager.internal"]' <<<"$triage_pod" >/dev/null ||
      die "the triager lacks its cluster tools audience: $(jq -c '.spec.volumes' <<<"$triage_pod")"
    jq -e '[.spec.containers[0].env[] | select(.name == "CLUSTER_MCP_URL" or .name == "CLUSTER_MCP_TOKEN_FILE")] | length == 2' <<<"$triage_pod" >/dev/null ||
      die "the triager lacks CLUSTER_MCP_URL or CLUSTER_MCP_TOKEN_FILE"
    implementer_pod=$(kubectl -n agents get pod run-climplem -o json)
    jq -e '[.spec.volumes[].name] | index("cluster-tools-token") == null' <<<"$implementer_pod" >/dev/null || die "an implementer got the cluster tools token"
    jq -e '[.spec.containers[0].env[] | select(.name | startswith("CLUSTER_MCP"))] | length == 0' <<<"$implementer_pod" >/dev/null || die "an implementer got the cluster tools environment"
    echo "ok: an implementer run has no cluster server, token or variables"
    calls=""
    for _ in $(seq 90); do
      calls=$(kubectl get --raw /api/v1/namespaces/e2e/services/http:e2e-stub:8080/proxy/__mcp 2>/dev/null || true)
      jq -e 'index("read_status") != null' <<<"$calls" >/dev/null 2>&1 && break
      sleep 4
    done
    jq -e 'index("read_status") != null' <<<"$calls" >/dev/null || die "the triager never called the read tool: $calls"
    echo "ok: an internal triager called the gateway's read tool and got its answer"
    cluster_run run-clwrites triager "cluster-tools-acceptance cluster_stub_write_restart"
    denied=0
    for _ in $(seq 90); do
      if kubectl -n agents logs run-clwrites -c harness 2>/dev/null | grep -qF 'mcp.write'; then denied=1; break; fi
      sleep 4
    done
    ((denied)) || die "the bridge did not deny the unlisted write tool as mcp.write"
    calls=$(kubectl get --raw /api/v1/namespaces/e2e/services/http:e2e-stub:8080/proxy/__mcp)
    jq -e 'index("write_restart") == null' <<<"$calls" >/dev/null || die "the denied write reached the MCP backend: $calls"
    echo "ok: the bridge denied the triager's unlisted write tool and the backend never saw it"
  fi
  if [[ -n $METERING ]]; then
    step "metering: the run's tokens reach the meter's query, under agentgateway's names, and are priced"
    # the factory's own meter.query, as the release set it, run where the meter runs it
    query=$(helm -n "$NS" get values af -o json | jq -r '."maku-factory".config.meter.query')
    [[ $query == *agentgateway_gen_ai_client_token_usage_sum* ]] || die "the factory's meter.query is not the documented agentgateway query: $query"
    got=0
    for _ in $(seq 40); do
      reply=$(vmq "$query" 2>/dev/null || true)
      if jq -e --arg sub "$sub" '[.data.result[] | select(.metric.ar_agent == $sub) | .metric.gen_ai_token_type] | (index("input") != null and index("output") != null)' <<<"$reply" >/dev/null 2>&1; then got=1; break; fi
      sleep 5
    done
    ((got)) || { echo "$reply" >&2; die "VictoriaMetrics has no input and output series for $sub under the meter's query"; }
    jq -c --arg sub "$sub" '.data.result[] | select(.metric.ar_agent == $sub) | [.metric.gen_ai_request_model, .metric.gen_ai_token_type, .value[1]]' <<<"$reply"
    printf '%s\n' "$reply" >"$work/meter-reply.json"
    METER_REPLY="$work/meter-reply.json" METER_RUN="${run#run-}" go test -count=1 -v -run TestRecordedAgentgatewayReply ./internal/factory/meter >"$work/meter-test.log" 2>&1 ||
      { cat "$work/meter-test.log" >&2; die "the meter does not price the gateway's reply for $sub"; }
    grep -F 'micro-USD at' "$work/meter-test.log" || true
    # the throttle source answers (a vector, empty unless a run was 429'd)
    tq=$(helm -n "$NS" get values af -o json | jq -r '."maku-factory".config.meter.throttle.promQuery')
    vmq "$tq" | jq -e '.status == "success" and .data.resultType == "vector"' >/dev/null || die "meter.throttle.promQuery is not a vector on VictoriaMetrics"
    echo "ok: the run's tokens are in VictoriaMetrics as $sub, the meter prices them, and the PromQL throttle answers"
  fi
  kubectl -n agents delete agentrun "$run" --wait=false >/dev/null 2>&1 || true
fi

step "a second helm upgrade with the same values keeps the CA, the certificate and both DSNs"
snap() {
  local secrets=(room-broker-ca room-broker-tls rooms-broker-dsn rooms-owner-dsn)
  [[ -z $PILOT_DB ]] || secrets+=(rooms-db-ca rooms-db-tls)
  for s in "${secrets[@]}"; do
    local d
    d=$(kubectl -n "$NS" get secret "$s" -o jsonpath='{.data}') || die "kubectl get secret $s failed"
    printf '%s %s\n' "$s" "$(sha256sum <<<"$d" | cut -d' ' -f1)"
  done
}
before="$(snap)" || exit 1
helm upgrade af charts/agent-factory -n "$NS" "${values[@]}" --timeout 5m >/dev/null
after="$(snap)" || exit 1
[[ "$before" == "$after" ]] || { echo "before:" >&2; echo "$before" >&2; echo "after:" >&2; echo "$after" >&2; die "a Secret changed across helm upgrade"; }
echo "$after"
if [[ ${ADOPT:-} == 1 ]]; then
  [[ $(kubectl -n "$NS" get room adoptab2 -o jsonpath='{.metadata.uid}') == "$uid" ]] || die "the adopted Room did not survive the umbrella's upgrade"
  echo "ok: the adopted Room survived the umbrella's upgrade"
fi
echo "install OK on $CLUSTER_KIND${ADOPT:+ (ADOPT)}${GATEWAY:+ (gateway)}${METERING:+ (metering)}${PILOT_DB:+ (pilot-db)}"
