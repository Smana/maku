#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
#
# Proves repository lessons (slice 1: teach, recall into the brief, room listing, forget, and
# broker metrics) against a real broker and factory on a throwaway k3d cluster. Every external
# dependency is the in-cluster e2e-stub: no real GitHub, OIDC or model endpoint is contacted.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/../../.."
# shellcheck source=hack/quickstart/versions.env
. hack/quickstart/versions.env

NAME=maku-lessons-k3d
NS=maku
# TAG: the local images' tag; parallel runs on one Docker host set their own.
TAG="${TAG:-e2e}"
PREBUILT="${PREBUILT:-}"
K3S_IMAGE="${K3S_IMAGE:-rancher/k3s:v1.35.0-k3s1}"
VALUES=charts/agent-factory/tests/intake-values.yaml
STUB=charts/agent-factory/tests/e2e-stub.yaml
GATEWAY_API=v1.2.1
PROVIDER_KEY=e2e-gateway-key
step() { printf '\n==> %s\n' "$*"; }
die() { echo "FAIL: $*" >&2; exit 1; }
wait_established() {
  for _ in 1 2 3 4; do
    kubectl wait --for=condition=Established "$@" --timeout=120s >/dev/null && return
    sleep 3
  done
  kubectl wait --for=condition=Established "$@" --timeout=120s >/dev/null
}

issue_view() {
  gh issue view "$1" --repo=owner/repo --json body,labels,updatedAt,comments
}

has_question_labels() {
  issue_view "$1" | jq -e '[.labels[].name] |
    ((index("factory/needs-author") != null) and (index("factory/ready") == null))' >/dev/null
}

wait_question() {
  local issue=$1
  for _ in $(seq 90); do
    if has_question_labels "$issue"; then return 0; fi
    sleep 2
  done
  issue_view "$issue" >&2 || true
  die "issue #$issue did not reach factory/needs-author without factory/ready"
}

new_issue() {
  local title=$1 body=$2 url number
  url=$(printf '%s' "$body" | gh issue create --repo=owner/repo "--title=$title" --body-file=-)
  number=${url##*/}
  [[ $number =~ ^[0-9]+$ ]] || die "fakegh returned an invalid issue URL: $url"
  gh issue edit "$number" --repo=owner/repo --add-label=class:docs
  gh issue edit "$number" --repo=owner/repo --add-label=factory/ready
  printf '%s\n' "$number"
}

tasks_for_issue() {
  local issue=$1
  kubectl -n "$NS" get tasks -l "agents.ogenki.io/issue=$issue" -o json |
    jq -r '.items | sort_by(.metadata.creationTimestamp) | .[].metadata.name'
}

wait_new_task() {
  local issue=$1 prev=$2 name=""
  for _ in $(seq 90); do
    if [[ -n $prev ]]; then
      name=$(tasks_for_issue "$issue" | grep -vxFf <(printf '%s\n' "$prev") | tail -1 || true)
    else
      name=$(tasks_for_issue "$issue" | tail -1 || true)
    fi
    if [[ -n $name ]]; then
      printf '%s\n' "$name"
      return 0
    fi
    sleep 2
  done
  kubectl -n "$NS" get tasks -l "agents.ogenki.io/issue=$issue" >&2 || true
  die "no new Task created for issue #$issue"
}

wait_task_phase() {
  local task=$1 want=$2 phase=""
  for _ in $(seq 90); do
    phase=$(kubectl -n "$NS" get task "$task" -o jsonpath='{.status.phase}' 2>/dev/null || true)
    if [[ $phase == "$want" ]]; then
      return 0
    fi
    sleep 2
  done
  kubectl -n "$NS" get task "$task" -o yaml >&2 || true
  die "task $task stayed in phase '$phase', want '$want'"
}

wait_task_terminal() {
  local task=$1 phase=""
  for _ in $(seq 90); do
    phase=$(kubectl -n "$NS" get task "$task" -o jsonpath='{.status.phase}' 2>/dev/null || true)
    case "$phase" in
      Rejected|NoOp|Done|Reverted|Closed|Stopped) return 0 ;;
    esac
    sleep 2
  done
  kubectl -n "$NS" get task "$task" -o yaml >&2 || true
  die "task $task did not reach a terminal phase (last: '$phase')"
}

wait_comment_contains() {
  local issue=$1 needle=$2 out=$3
  for _ in $(seq 90); do
    issue_view "$issue" >"$out"
    if jq -e --arg needle "$needle" '
      any(.comments[]; .author.login == "maku-demo[bot]" and (.body | contains($needle)))' "$out" >/dev/null; then
      return 0
    fi
    sleep 2
  done
  cat "$out" >&2
  die "issue #$issue did not receive factory comment containing '$needle'"
}

wait_implementer_run() {
  local task=$1 out=$2
  for _ in $(seq 90); do
    kubectl -n agents get agentruns.maku.ogenki.io \
      -l "agents.ogenki.io/task=$task,agents.ogenki.io/role=implementer" -o json >"$out"
    if jq -e '.items | length >= 1' "$out" >/dev/null; then
      return 0
    fi
    sleep 2
  done
  kubectl -n "$NS" get task "$task" -o yaml >&2 || true
  kubectl -n agents get agentruns.maku.ogenki.io -o wide >&2 || true
  die "no implementer AgentRun created for task $task"
}

umask 077
work="$(mktemp -d "${TMPDIR:-/tmp}/maku-lessons-k3d.XXXXXX")"
export KUBECONFIG="$work/kubeconfig"
created=false
stub_port=
stub_url=
broker_port=
metrics_port=
pf_pids=()
dump() {
  $created && [[ -s $KUBECONFIG ]] || return 0
  echo "--- lessons scenario failed: diagnostics ---" >&2
  kubectl get pods,pvc,svc,networkpolicy -A -o wide >&2 || true
  kubectl -n "$NS" get tasks -o jsonpath='{range .items[*]}{.metadata.name}{" issue="}{.spec.issue}{" phase="}{.status.phase}{" room="}{.status.roomRef}{"\n"}{end}' >&2 || true
  kubectl -n agents get agentruns.maku.ogenki.io -o wide >&2 || true
  kubectl -n "$NS" describe pods >&2 || true
  kubectl get events -A --sort-by=.lastTimestamp >&2 || true
  for d in room-broker run-controller agent-factory model-gateway lessons-agentgateway; do
    kubectl -n "$NS" logs "deploy/$d" --all-containers --tail=120 >&2 || true
  done
  for p in $(kubectl -n agents get pods -o name 2>/dev/null); do kubectl -n agents logs "$p" --all-containers --prefix --tail=80 >&2 || true; done
  kubectl -n "$NS" logs sts/rooms-db --tail=60 >&2 || true
  kubectl -n e2e logs deploy/e2e-stub --tail=120 >&2 || true
  for log in "$work"/port-forward-*.log; do
    if [[ -f $log ]]; then echo "--- $log ---" >&2; cat "$log" >&2; fi
  done
  return 0
}
onexit() {
  local rc=$?
  trap - EXIT
  for pid in "${pf_pids[@]}"; do kill "$pid" >/dev/null 2>&1 || true; done
  for pid in "${pf_pids[@]}"; do wait "$pid" >/dev/null 2>&1 || true; done
  [[ $rc -eq 0 ]] || dump
  if $created; then
    step "delete the cluster $NAME"
    k3d cluster delete "$NAME" || true
  fi
  rm -rf "$work"
  exit "$rc"
}
trap onexit EXIT

step "build fakegh and images from this checkout"
mkdir -p "$work/bin"
go build -o "$work/bin/gh" ./hack/e2e-stub/fakegh
export PATH="$work/bin:$PATH" SSL_CERT_FILE="$work/ca.crt"

images=(maku-broker maku-run-controller maku-factory maku-e2e-stub)
if [[ -n $PREBUILT ]]; then
  for i in "${images[@]}"; do
    docker image inspect "ghcr.io/smana/$i:$TAG" >/dev/null 2>&1 || die "PREBUILT: ghcr.io/smana/$i:$TAG is not in local Docker"
  done
else
  for image in maku-broker maku-run-controller maku-factory; do
    docker build -q -f "images/$image/Dockerfile" -t "ghcr.io/smana/$image:$TAG" . >/dev/null
  done
  docker build -q -f hack/e2e-stub/Dockerfile -t "ghcr.io/smana/maku-e2e-stub:$TAG" . >/dev/null
fi
rel="${MAKU_RELEASE:-v0.41.0}"
digest() { docker buildx imagetools inspect "ghcr.io/smana/$1:$rel" --format '{{.Manifest.Digest}}'; }
harness_release="$rel@$(digest maku-harness)"
bridge="$rel@$(digest maku-bridge)"
harness="$TAG"
echo "harness $harness_release, bridge $bridge"

step "create the k3d cluster $NAME"
! k3d cluster get "$NAME" >/dev/null 2>&1 || die "cluster $NAME already exists; refusing to adopt or delete it"
created=true
k3s_args=(--k3s-arg '--disable=traefik@server:0' --k3s-arg '--disable=servicelb@server:0'
  --k3s-arg '--kube-apiserver-arg=anonymous-auth=true@server:0'
  --k3s-arg '--kubelet-arg=eviction-hard=imagefs.available<1%,nodefs.available<1%@server:0'
  --k3s-arg '--kubelet-arg=eviction-minimum-reclaim=imagefs.available=1%,nodefs.available=1%@server:0')
for a in ${K3S_EXTRA_ARGS:-}; do k3s_args+=(--k3s-arg "$a@server:0"); done
k3d cluster create "$NAME" --image "$K3S_IMAGE" --no-lb --wait "${k3s_args[@]}" \
  --kubeconfig-update-default=false --kubeconfig-switch-context=false
k3d kubeconfig get "$NAME" >"$KUBECONFIG"
k3d_import() {
  for _ in 1 2 3; do
    k3d image import -c "$NAME" "$1"
    docker exec "k3d-$NAME-server-0" ctr -n k8s.io images ls -q | grep -qxF "$1" && return
    echo "k3d image import: $1 is not in the node; importing again" >&2
    sleep 2
  done
  die "k3d image import: $1 never reached the node"
}
for image in "${images[@]}"; do
  k3d_import "ghcr.io/smana/$image:$TAG"
done
kubectl get nodes

[[ -f $VALUES && -f $STUB ]] || die "missing scenario assets: $VALUES and $STUB are required"
step "create throwaway TLS and test credentials, then start the external-service stub"
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj '/CN=maku-lessons-e2e-ca' \
  -addext 'basicConstraints=critical,CA:TRUE' -addext 'keyUsage=critical,keyCertSign,cRLSign' \
  -keyout "$work/ca.key" -out "$work/ca.crt" >/dev/null 2>&1
openssl req -newkey rsa:2048 -nodes -subj '/CN=e2e-stub.e2e.svc.cluster.local' \
  -keyout "$work/stub.key" -out "$work/stub.csr" >/dev/null 2>&1
cat >"$work/stub.ext" <<'EOF'
subjectAltName=DNS:e2e-stub,DNS:e2e-stub.e2e.svc,DNS:e2e-stub.e2e.svc.cluster.local,DNS:github.com,IP:127.0.0.1
extendedKeyUsage=serverAuth
authorityKeyIdentifier=keyid,issuer
EOF
openssl x509 -req -days 1 -in "$work/stub.csr" -CA "$work/ca.crt" -CAkey "$work/ca.key" \
  -CAcreateserial -extfile "$work/stub.ext" -out "$work/stub.crt" >/dev/null 2>&1
kubectl create namespace e2e
kubectl -n e2e create secret generic e2e-stub-tls \
  --from-file=tls.crt="$work/stub.crt" --from-file=tls.key="$work/stub.key"
kubectl create namespace "$NS"
kubectl -n "$NS" create secret generic e2e-stub-ca --from-file=ca.crt="$work/ca.crt"
printf 'rooms-proxy' >"$work/client-id"
printf 'roomctl' >"$work/roomctl-client-id"
printf 'project' >"$work/project-id"
printf 'slack-app' >"$work/sponsored-client-id"
kubectl -n "$NS" create secret generic e2e-broker-config \
  --from-file=client-id="$work/client-id" --from-file=roomctl-client-id="$work/roomctl-client-id" \
  --from-file=project-id="$work/project-id" --from-file=sponsored-client-id="$work/sponsored-client-id"
kubectl -n "$NS" create secret generic e2e-github-link --from-literal=client_id=Iv1.e2e-link \
  --from-literal=client_secret=e2e-throwaway-secret
kubectl -n "$NS" create secret generic e2e-provider-key --from-literal=apiKey="$PROVIDER_KEY"
sed "s#ghcr.io/smana/maku-e2e-stub:e2e#ghcr.io/smana/maku-e2e-stub:$TAG#" "$STUB" | kubectl apply -f -
cat >"$work/coredns-custom.yaml" <<'EOF'
apiVersion: v1
kind: ConfigMap
metadata:
  name: coredns-custom
  namespace: kube-system
data:
  maku-lessons.override: |
    rewrite name exact github.com e2e-stub.e2e.svc.cluster.local.
EOF
kubectl apply -f "$work/coredns-custom.yaml"
kubectl -n kube-system rollout restart deploy/coredns
kubectl -n kube-system rollout status deploy/coredns --timeout=180s
kubectl -n e2e rollout status deploy/e2e-stub --timeout=180s

step "derive the test harness with only the throwaway CA added"
cat >"$work/harness.Dockerfile" <<EOF
FROM ghcr.io/smana/maku-harness:$harness_release
USER root
COPY ca.crt /usr/local/share/ca-certificates/maku-lessons-e2e.crt
RUN update-ca-certificates
ENV SSL_CERT_FILE=/etc/ssl/certs/ca-certificates.crt
USER 10001
EOF
docker build -q -f "$work/harness.Dockerfile" -t "ghcr.io/smana/maku-harness:$TAG" "$work" >/dev/null
k3d_import "ghcr.io/smana/maku-harness:$TAG"

step "install the chart with learning enabled"
openssl genrsa -out "$work/app.pem" 2048 2>/dev/null
helm dependency build charts/agent-factory >/dev/null
values=(-f charts/agent-factory/values-demo.yaml
  --set maku.e2e.unpinnedImages=true --set maku-factory.e2e.unpinnedImages=true
  --set "maku.broker.image.tag=$TAG" --set "maku.runController.image.tag=$TAG" --set "maku-factory.image.tag=$TAG"
  --set "maku.runController.images.harness.tag=$harness"
  --set "maku.runController.images.bridge.tag=$bridge"
  --set maku-factory.replicas=1
  --set maku.learning.enabled=true
  --set maku-factory.config.poll.issues=5s --set maku-factory.config.poll.tasks=5s
  --set demo.githubApp.id=1 --set-file demo.githubApp.privateKey="$work/app.pem")
values+=(-f "$VALUES" --set "maku-gateway.identity.issuer=$(kubectl get --raw /.well-known/openid-configuration | jq -r .issuer)")
(unset SSL_CERT_FILE; curl -fsSL --retry 4 --retry-delay 2 --retry-all-errors "https://github.com/kubernetes-sigs/gateway-api/releases/download/$GATEWAY_API/standard-install.yaml") |
  kubectl apply --server-side -f - >/dev/null
kubectl wait --for=condition=Established crd/gateways.gateway.networking.k8s.io crd/httproutes.gateway.networking.k8s.io --timeout=120s
kubectl apply --server-side -f config/agentgateway >/dev/null
wait_established crd/agentgatewaybackends.agentgateway.dev crd/agentgatewaypolicies.agentgateway.dev \
  crd/agentgatewayparameters.agentgateway.dev crd/agentgatewaymodels.agentgateway.dev
helm install lessons-crds charts/agent-factory-crds -n "$NS" --create-namespace --timeout 2m
kubectl wait --for=condition=Established crd -l app.kubernetes.io/part-of=agent-factory --timeout=120s
helm install lessons charts/agent-factory -n "$NS" --create-namespace "${values[@]}" --timeout 5m

step "wait for the database, the broker, the factory and the model gateway"
kubectl -n "$NS" rollout status sts/rooms-db --timeout=180s
kubectl -n "$NS" rollout status deploy/room-broker --timeout=180s
kubectl -n "$NS" exec rooms-db-0 -- psql -q -v ON_ERROR_STOP=1 -U postgres -d rooms -c \
  "INSERT INTO github_links (sub, github_id, login_at_link, linked_at, last_seen_at) VALUES ('dev', 123, 'dev', now(), now())"
kubectl -n "$NS" rollout status deploy/run-controller --timeout=180s
kubectl -n "$NS" rollout status deploy/agent-factory --timeout=180s
kubectl -n "$NS" rollout status deploy/lessons-agentgateway --timeout=180s
kubectl -n "$NS" wait --for=condition=Programmed gateway/model-gateway --timeout=180s
kubectl -n "$NS" rollout status deploy/model-gateway --timeout=180s

start_port_forward() {
  local ns=$1 resource=$2 remote=$3 log=$4 variable=$5 pid line port
  kubectl -n "$ns" port-forward --address=127.0.0.1 "$resource" ":$remote" >"$log" 2>&1 &
  pid=$!
  pf_pids+=("$pid")
  for _ in $(seq 60); do
    if ! kill -0 "$pid" >/dev/null 2>&1; then cat "$log" >&2; die "port-forward $resource stopped"; fi
    line=$(grep -m1 'Forwarding from 127.0.0.1:' "$log" || true)
    if [[ $line =~ 127\.0\.0\.1:([0-9]+) ]]; then
      port=${BASH_REMATCH[1]}
      printf -v "$variable" '%s' "$port"
      return 0
    fi
    sleep 1
  done
  cat "$log" >&2
  die "port-forward $resource did not become ready"
}

curl_stub() {
  curl -fsS --cacert "$work/ca.crt" \
    --resolve "e2e-stub.e2e.svc.cluster.local:$stub_port:127.0.0.1" "$@"
}

step "mint a throwaway OIDC token from the stub and connect to the broker"
start_port_forward e2e svc/e2e-stub 443 "$work/port-forward-stub.log" stub_port
stub_url="https://e2e-stub.e2e.svc.cluster.local:$stub_port"
export E2E_STUB_URL="https://127.0.0.1:$stub_port" E2E_STUB_CA_FILE="$work/ca.crt"
for _ in $(seq 60); do
  if curl_stub "$stub_url/healthz" >/dev/null 2>&1; then break; fi
  sleep 1
done
curl_stub -X POST "$stub_url/token" |
  jq -er '.access_token | select(length > 0)' >"$work/token"
printf 'header = "Authorization: Bearer %s"\n' "$(cat "$work/token")" >"$work/curl-token.conf"

start_port_forward "$NS" deploy/room-broker 8080 "$work/port-forward-broker.log" broker_port
start_port_forward "$NS" deploy/room-broker 9090 "$work/port-forward-metrics.log" metrics_port

issue_body=$(cat <<'EOF'
# Document the verification command

## Acceptance check
The documentation names a verification command that succeeds.

## Decisions
D1: retain the original decision
EOF
)

step "Step 1: post /factory remember as a maintainer and wait for Learned **L-1**"
issue1=$(new_issue 'docs: teach a repository lesson' "$issue_body")
wait_question "$issue1"
task1_gen1=$(tasks_for_issue "$issue1" | tail -1)
[[ -n $task1_gen1 ]] || die "no Task found for issue #$issue1"
gh issue edit "$issue1" --repo=owner/repo --add-label=factory/stop
wait_task_phase "$task1_gen1" Stopped
curl_stub -X POST "$stub_url/repos/owner/repo/issues/$issue1/comments" \
  -H 'Content-Type: application/json' \
  -d '{"body":"/factory remember Run the render suite before handoff.","author":"dev"}' >/dev/null
gh issue edit "$issue1" --repo=owner/repo --add-label=factory/ready
task1_gen2=$(wait_new_task "$issue1" "$task1_gen1")
wait_comment_contains "$issue1" 'Learned **L-1**' "$work/issue1-learned.json"
jq -e 'any(.comments[]; .author.login == "maku-demo[bot]" and (.body | contains("Learned **L-1**") and contains("Run the render suite before handoff.")))' \
  "$work/issue1-learned.json" >/dev/null || { cat "$work/issue1-learned.json" >&2; die "Learned **L-1** reply missing lesson text"; }
echo "ok: factory replied Learned **L-1** on issue #$issue1"
wait_task_terminal "$task1_gen2"

step "Step 2: file a second issue and assert its implementer AgentRun carries LESSONS- with L-1"
issue2=$(new_issue 'docs: apply taught lesson' "$issue_body")
wait_question "$issue2"
task2_gen1=$(tasks_for_issue "$issue2" | tail -1)
[[ -n $task2_gen1 ]] || die "no Task found for issue #$issue2"
gh issue edit "$issue2" --repo=owner/repo --add-label=factory/ready
task2_gen2=$(wait_new_task "$issue2" "$task2_gen1")
wait_implementer_run "$task2_gen2" "$work/run2.json"
run2_name=$(jq -r '.items[0].metadata.name' "$work/run2.json")
run2_text=$(jq -r '.items[0].spec.task.text' "$work/run2.json")
grep -qF 'LESSONS-' <<<"$run2_text" || { printf '%s\n' "$run2_text" >&2; die "$run2_name spec.task.text lacks LESSONS-"; }
grep -qF -- '- L-1: Run the render suite before handoff.' <<<"$run2_text" || {
  printf '%s\n' "$run2_text" >&2
  die "$run2_name spec.task.text lacks '- L-1: Run the render suite before handoff.'"
}
echo "ok: implementer AgentRun $run2_name spec.task.text contains LESSONS- and L-1"

step "Step 3: query GET /api/rooms/<room>/lessons and assert outcome=served with L-1"
room2_gen2=$(kubectl -n "$NS" get task "$task2_gen2" -o jsonpath='{.status.roomRef}')
[[ -n $room2_gen2 ]] || die "task $task2_gen2 has empty status.roomRef"
curl -fsS --config "$work/curl-token.conf" "http://127.0.0.1:$broker_port/api/rooms/$room2_gen2/lessons" >"$work/room2-lessons.json"
jq -e '
  .enabled == true and
  (.runs | length == 1) and
  .runs[0].outcome == "served" and
  any(.runs[0].lessons[]; .id == "L-1" and .text == "Run the render suite before handoff.")
' "$work/room2-lessons.json" >/dev/null || {
  cat "$work/room2-lessons.json" >&2
  die "GET /api/rooms/$room2_gen2/lessons did not report one served run with L-1"
}
echo "ok: GET /api/rooms/$room2_gen2/lessons reports one served run with L-1"

step "Step 4: post /factory forget L-1 and wait for the factory's reply"
wait_task_terminal "$task2_gen2"
prev_tasks2=$(tasks_for_issue "$issue2")
curl_stub -X POST "$stub_url/repos/owner/repo/issues/$issue2/comments" \
  -H 'Content-Type: application/json' \
  -d '{"body":"/factory forget L-1","author":"dev"}' >/dev/null
gh issue edit "$issue2" --repo=owner/repo --add-label=factory/ready
task2_gen3=$(wait_new_task "$issue2" "$prev_tasks2")
wait_comment_contains "$issue2" 'Stopped **L-1**' "$work/issue2-stopped.json"
echo "ok: factory replied Stopped **L-1** on issue #$issue2"
wait_task_phase "$task2_gen3" Escalated
wait_question "$issue2"

step "Step 5: file a third issue and assert its implementer AgentRun has no LESSONS- block"
issue3=$(new_issue 'docs: run after forgetting lesson' "$issue_body")
task3=$(wait_new_task "$issue3" "")
wait_implementer_run "$task3" "$work/run3.json"
run3_name=$(jq -r '.items[0].metadata.name' "$work/run3.json")
run3_text=$(jq -r '.items[0].spec.task.text' "$work/run3.json")
if grep -qF 'LESSONS-' <<<"$run3_text"; then
  printf '%s\n' "$run3_text" >&2
  die "$run3_name spec.task.text unexpectedly contains LESSONS- after /factory forget L-1"
fi
echo "ok: implementer AgentRun $run3_name spec.task.text has no LESSONS- block"

step "Step 6: assert maku_learning_actions_total teach=1 and stop=1 on broker :9090/metrics"
curl -fsS "http://127.0.0.1:$metrics_port/metrics" >"$work/broker.metrics"
teach_val=$(awk -F' ' '/^maku_learning_actions_total\{/ && /action="teach"/ && /repository="owner\/repo"/ {print $2}' "$work/broker.metrics" | tail -1)
stop_val=$(awk -F' ' '/^maku_learning_actions_total\{/ && /action="stop"/ && /repository="owner\/repo"/ {print $2}' "$work/broker.metrics" | tail -1)
[[ $teach_val == 1 ]] || { grep '^maku_learning_' "$work/broker.metrics" >&2 || true; die "maku_learning_actions_total teach='$teach_val', want '1'"; }
[[ $stop_val == 1 ]] || { grep '^maku_learning_' "$work/broker.metrics" >&2 || true; die "maku_learning_actions_total stop='$stop_val', want '1'"; }
echo "ok: broker metrics report maku_learning_actions_total teach=1 and stop=1"

echo 'lessons k3d OK'
