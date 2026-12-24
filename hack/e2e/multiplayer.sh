#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
#
# Proves multi-persona collaboration on a throwaway k3d cluster against the in-cluster e2e-stub
# (generic OIDC issuer + GitHub OAuth account link + GitHub App permissions). Nothing external is
# contacted except image registries.
#
# Personas served by hack/e2e-stub:
#   - alice (sub alice, id 1001): agents-admin, GitHub admin + maintainer
#   - bob   (sub bob,   id 1002): agents-member, GitHub write + maintainer
#   - carol (sub carol, id 1003): agents-member, GitHub read only
#
# Assertions:
#   1. All three personas link their distinct GitHub accounts via /link/github PKCE flow; all user
#      tokens are revoked at once and zero ZITADEL endpoints are read.
#   2. On a factory-owned room (owner/driver system:factory, github:alice and github:bob approvers)
#      without any manual human:<sub> member entries:
#        - alice gets owner + approver;
#        - bob gets collaborator + approver and can queue a note;
#        - carol gets watcher (not approver) and is refused queueing a note (not_permitted).
#   3. Follow subscriptions: bob follows the room (PUT /api/subscriptions/room/<id>), sees it in
#      GET /api/rooms?following=1 with following=true while carol sees none, then unfollows cleanly.
#   4. Live presence: alice and bob connect to /v1/ws; both appear in transient presence frames,
#      and bob disappears when his socket closes.
#   5. Team comments & @mentions (Phase 2): while still a watcher, carol posts a team_comment
#      mentioning @bob; /api/rooms/<id>/participants lists all three logins; bob sees the unread
#      mention in GET /api/needs and clears it via POST /api/rooms/<id>/mentions/read.
#   6. Projects, inherited follow & MCP read-only surface (Phase 4): a mirrored Project CR
#      referencing the room exposes project subscription inheritance (?following=1 with
#      followInherited=true), GET /api/needs?scope=team, and POST /mcp tools (project, task with
#      recent Team comments, inbox(scope="team"), and zero Team/comment write tools).
#   7. GitHub-login invite override: alice invites @carol as collaborator; Room.spec.members records
#      human:carol and carol's standing upgrades from watcher to collaborator.
#
# PREBUILT=1 reuses local ghcr.io/smana/{maku-broker,maku-e2e-stub}:${TAG:-e2e} images (CI's
# demo-e2e/images artifact) instead of rebuilding them.
# The cluster, its kubeconfig and the images' tag belong to this run alone: the current kubectl
# context is never read or changed.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/../.."

PREBUILT="${PREBUILT:-}"
if [[ -n $PREBUILT ]]; then
  TAG="${TAG:-e2e}"
else
  TAG="${TAG:-mp-$(date +%s)-$$}"
fi
# k3d caps cluster names at 32 characters.
NAME="${CLUSTER_NAME:-maku-mp-$$}"
NS=maku
ROOM_ID="${ROOM_ID:-mp222222}"
PROJECT_ID="${PROJECT_ID:-mpproj22}"
K3S_IMAGE="${K3S_IMAGE:-rancher/k3s:v1.35.0-k3s1}"
VALUES=charts/agent-factory/tests/identity-values.yaml
LINK_VALUES=charts/agent-factory/tests/identity-link-values.yaml
STUB=charts/agent-factory/tests/e2e-stub.yaml
images=(maku-broker maku-e2e-stub)
origin=https://rooms.e2e.test

step() { printf '\n==> %s\n' "$*"; }
die() { echo "FAIL: $*" >&2; exit 1; }

umask 077
work="$(mktemp -d "${TMPDIR:-/tmp}/maku-multiplayer-k3d.XXXXXX")"
export KUBECONFIG="$work/kubeconfig"
k() { kubectl --kubeconfig "$KUBECONFIG" --context "k3d-$NAME" "$@"; }
h() { helm --kubeconfig "$KUBECONFIG" --kube-context "k3d-$NAME" "$@"; }
created=false
pf_pids=()
onexit() {
  local rc=$?
  trap - EXIT
  if ((${#pf_pids[@]} > 0)); then
    for pid in "${pf_pids[@]}"; do kill "$pid" >/dev/null 2>&1 || true; done
    wait "${pf_pids[@]}" >/dev/null 2>&1 || true
  fi
  if [[ $rc -ne 0 ]] && $created; then
    k get pods -A -o wide >&2 || true
    k -n "$NS" logs deploy/room-broker --all-containers --tail=120 >&2 || true
    k -n e2e logs deploy/e2e-stub --tail=60 >&2 || true
  fi
  if $created; then
    step "delete the cluster $NAME"
    k3d cluster delete "$NAME" >/dev/null || true
  fi
  if [[ -z $PREBUILT ]]; then
    for image in "${images[@]}"; do docker rmi "ghcr.io/smana/$image:$TAG" >/dev/null 2>&1 || true; done
  fi
  rm -rf "$work"
  exit "$rc"
}
trap onexit EXIT

if [[ -n $PREBUILT ]]; then
  step "verify prebuilt broker and stub images, tag $TAG"
  for image in "${images[@]}"; do
    docker image inspect "ghcr.io/smana/$image:$TAG" >/dev/null 2>&1 ||
      die "PREBUILT=1: missing local image ghcr.io/smana/$image:$TAG"
  done
else
  step "build the broker and the stub from this checkout, tag $TAG"
  docker build -q -f images/maku-broker/Dockerfile -t "ghcr.io/smana/maku-broker:$TAG" . >/dev/null
  docker build -q -f hack/e2e-stub/Dockerfile -t "ghcr.io/smana/maku-e2e-stub:$TAG" . >/dev/null
fi

step "create the k3d cluster $NAME"
! k3d cluster get "$NAME" >/dev/null 2>&1 || die "cluster $NAME already exists; refusing to adopt or delete it"
created=true
k3d cluster create "$NAME" --image "$K3S_IMAGE" --no-lb --wait \
  --k3s-arg '--disable=servicelb@server:0' --k3s-arg '--disable=traefik@server:0' \
  --kubeconfig-update-default=false --kubeconfig-switch-context=false >/dev/null
k3d kubeconfig get "$NAME" >"$KUBECONFIG"
for image in "${images[@]}"; do
  for _ in 1 2 3; do
    k3d image import -c "$NAME" "ghcr.io/smana/$image:$TAG" >/dev/null
    if grep -qxF "ghcr.io/smana/$image:$TAG" < <(docker exec "k3d-$NAME-server-0" ctr -n k8s.io images ls -q); then
      continue 2
    fi
    sleep 2
  done
  die "k3d image import: $image never reached the node"
done

step "create throwaway CA, stub certificate, and OIDC/GitHub link Secrets"
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj '/CN=maku-multiplayer-e2e-ca' \
  -addext 'basicConstraints=critical,CA:TRUE' -addext 'keyUsage=critical,keyCertSign,cRLSign' \
  -keyout "$work/ca.key" -out "$work/ca.crt" >/dev/null 2>&1
openssl req -newkey rsa:2048 -nodes -subj '/CN=e2e-stub.e2e.svc.cluster.local' \
  -keyout "$work/stub.key" -out "$work/stub.csr" >/dev/null 2>&1
printf 'subjectAltName=DNS:e2e-stub.e2e.svc.cluster.local,IP:127.0.0.1\nextendedKeyUsage=serverAuth\nauthorityKeyIdentifier=keyid,issuer\n' >"$work/stub.ext"
openssl x509 -req -days 1 -in "$work/stub.csr" -CA "$work/ca.crt" -CAkey "$work/ca.key" \
  -CAcreateserial -extfile "$work/stub.ext" -out "$work/stub.crt" >/dev/null 2>&1
k create namespace e2e >/dev/null
k -n e2e create secret generic e2e-stub-tls --from-file=tls.crt="$work/stub.crt" --from-file=tls.key="$work/stub.key" >/dev/null
k create namespace "$NS" >/dev/null
k -n "$NS" create secret generic e2e-stub-ca --from-file=ca.crt="$work/ca.crt" >/dev/null
k -n "$NS" create secret generic e2e-broker-oidc --from-literal=web-client-id=rooms-web --from-literal=cli-client-id=maku-cli >/dev/null
k -n "$NS" create secret generic e2e-github-link --from-literal=client_id=Iv1.e2e-link --from-literal=client_secret=e2e-throwaway-secret >/dev/null
openssl genrsa -out "$work/app.pem" 2048 2>/dev/null
sed "s|ghcr.io/smana/maku-e2e-stub:e2e|ghcr.io/smana/maku-e2e-stub:$TAG|" "$STUB" | k apply -f - >/dev/null
k -n e2e rollout status deploy/e2e-stub --timeout=180s

step "install the broker in preset generic with GitHub account linking"
helm dependency build charts/agent-factory >/dev/null
h install multiplayer-crds charts/agent-factory-crds -n "$NS" --timeout 2m >/dev/null
h install multiplayer charts/agent-factory -n "$NS" \
  -f charts/agent-factory/values-demo.yaml -f charts/agent-factory/tests/values-demo-secret.yaml \
  -f "$VALUES" -f "$LINK_VALUES" \
  --set maku.e2e.unpinnedImages=true --set "maku.broker.image.tag=$TAG" \
  --set maku.broker.human.mcp.enabled=true --set maku.broker.human.projects.enabled=true \
  --set maku.preflight.enabled=false \
  --set maku.runController.enabled=false --set maku-factory.enabled=false \
  --set demo.model.baseURL=http://model.e2e.test/v1 --set demo.model.name=m --set demo.model.apiKey=e2e-throwaway \
  --set demo.githubApp.id=1 --set-file demo.githubApp.privateKey="$work/app.pem" --timeout 5m >/dev/null
k -n "$NS" rollout status sts/rooms-db --timeout=180s
k -n "$NS" rollout status deploy/room-broker --timeout=180s

forward() {
  local log="$work/pf-${2//\//-}.log" port=""
  k -n "$1" port-forward --address=127.0.0.1 "$2" ":$3" >"$log" 2>&1 &
  pf_pids+=("$!")
  for _ in $(seq 1 60); do
    port="$(sed -n 's/^Forwarding from 127.0.0.1:\([0-9]*\).*/\1/p' "$log" | head -1)"
    if [[ -n $port ]]; then printf -v "$4" '%s' "$port"; return; fi
    sleep 1
  done
  die "port-forward to $2 never started: $(cat "$log")"
}
stub='' broker=''
forward e2e svc/e2e-stub 443 stub
forward "$NS" deploy/room-broker 8080 broker

write_persona_token() { # write_persona_token NAME [AUD] [SUFFIX] -> writes token and auth cfg
  local name="$1" aud="${2:-rooms-web}" suffix="${3:-$1}" tok
  tok="$(curl -fsS --cacert "$work/ca.crt" --resolve "e2e-stub.e2e.svc.cluster.local:$stub:127.0.0.1" \
    "https://e2e-stub.e2e.svc.cluster.local:$stub/test/id-token?persona=$name&aud=$aud" | jq -r .id_token)"
  [[ -n $tok && $tok != null ]] || die "failed to mint token for $name ($aud)"
  printf '%s' "$tok" >"$work/token-$suffix"
  printf 'header = "Authorization: Bearer %s"\nheader = "X-Forwarded-Access-Token: opaque-access-token"\n' \
    "$tok" >"$work/auth-$suffix.cfg"
}

mcp_call() { # mcp_call AUTH_SUFFIX BODY -> HTTP status, body in $work/body
  curl -sS -o "$work/body" -D "$work/headers" -w '%{http_code}' -X POST \
    -H 'Content-Type: application/json' \
    -H 'Accept: application/json' \
    -H 'MCP-Protocol-Version: 2025-06-18' \
    -K "$work/auth-$1.cfg" \
    --data "$2" \
    "http://127.0.0.1:$broker/mcp"
}

api() { # api METHOD PATH PERSONA [BODY]
  local args=(-sS -o "$work/body" -D "$work/headers" -w '%{http_code}' -X "$1" \
    -H "Origin: $origin" -K "$work/auth-$3.cfg")
  [[ -n ${4:-} ]] && args+=(-H 'Content-Type: application/json' --data "$4")
  curl "${args[@]}" "http://127.0.0.1:$broker$2"
}

link_req() { # link_req METHOD PATH PERSONA [COOKIE] [FORM]
  local args=(-sS -o "$work/body" -D "$work/headers" -w '%{http_code}' -X "$1" -H "Origin: $origin")
  [[ -n ${3:-} ]] && args+=(-K "$work/auth-$3.cfg")
  if [[ -n ${4:-} ]]; then
    printf 'header = "Cookie: __Host-maku-ghlink=%s"\n' "$4" >"$work/cookie.cfg"
    args+=(-K "$work/cookie.cfg")
  fi
  [[ -n ${5:-} ]] && args+=(-H 'Content-Type: application/x-www-form-urlencoded' --data "$5")
  curl "${args[@]}" "http://127.0.0.1:$broker$2"
}

header() { sed -n "s/^$1: //Ip" "$work/headers" | tr -d '\r' | head -1; }

link_persona() { # link_persona NAME GITHUB_ID
  local name="$1" gh_id="$2" code location nonce back callback state
  code="$(link_req POST /link/github/start "$name" '' 'x=1')"
  location="$(header Location)"
  nonce="$(header Set-Cookie | sed -n 's/^__Host-maku-ghlink=\([^;]*\);.*/\1/p')"
  [[ $code == 303 && $location == https://e2e-stub.e2e.svc.cluster.local/login/oauth/authorize\?* && -n $nonce ]] ||
    die "$name link start: $code '$location'"
  back="$(curl -sS -o /dev/null -w '%{redirect_url}' --cacert "$work/ca.crt" \
    --resolve "e2e-stub.e2e.svc.cluster.local:$stub:127.0.0.1" \
    "${location/e2e-stub.e2e.svc.cluster.local/e2e-stub.e2e.svc.cluster.local:$stub}&persona=$name")"
  [[ $back == "$origin/link/github/callback?"* ]] || die "$name authorize redirect: '$back'"
  callback="${back#"$origin"}"
  state="$(sed -n 's/.*[?&]state=\([^&]*\).*/\1/p' <<<"$callback")"
  code="$(link_req GET "$callback" '' "$nonce")"
  if [[ $code != 200 ]] || ! grep -qF -- "GitHub says you are <strong>@$name</strong> (id $gh_id)" "$work/body"; then
    die "$name callback: $code $(cat "$work/body")"
  fi
  # A finished link answers with a redirect to its own page, which says so.
  code="$(link_req POST /link/github/confirm "$name" "$nonce" "state=$state")"
  location="$(header Location)"
  [[ $code == 303 && $location == '/link/github?done=linked' ]] || die "$name confirm: $code '$location' $(cat "$work/body")"
  code="$(link_req GET "$location" "$name")"
  if [[ $code != 200 ]] || ! grep -qF -- "Linked: rooms and the factory now know you as @$name." "$work/body"; then
    die "$name linked page: $code $(cat "$work/body")"
  fi
}

step "mint OIDC tokens and link GitHub accounts for alice, bob, and carol"
write_persona_token alice
write_persona_token bob
write_persona_token carol
link_persona alice 1001
link_persona bob 1002
link_persona carol 1003
counts="$(curl -fsS --cacert "$work/ca.crt" --resolve "e2e-stub.e2e.svc.cluster.local:$stub:127.0.0.1" \
  "https://e2e-stub.e2e.svc.cluster.local:$stub/__oauth")"
[[ $(jq -r '.revoked, .liveTokens, .zitadel' <<<"$counts" | paste -sd' ') == "3 0 0" ]] ||
  die "unexpected stub OAuth counts after linking 3 personas: $counts"
echo "ok   alice (@alice/1001), bob (@bob/1002), and carol (@carol/1003) linked via PKCE; all 3 user tokens revoked"

step "create a factory-owned room ($ROOM_ID) without manual human:<sub> invites"
k apply -f - >/dev/null <<YAML
apiVersion: maku.ogenki.io/v1alpha1
kind: Room
metadata:
  name: $ROOM_ID
  namespace: $NS
spec:
  owner: system:factory
  driver: system:factory
  dataClass: public
  repository: owner/repo
  members:
    - principal: github:alice
      role: watcher
      approver: true
    - principal: github:bob
      role: watcher
      approver: true
YAML
for _ in $(seq 1 60); do
  phase="$(k -n "$NS" get room "$ROOM_ID" -o jsonpath='{.status.phase}' 2>/dev/null || true)"
  [[ $phase == Open ]] && break
  sleep 1
done
[[ $(k -n "$NS" get room "$ROOM_ID" -o jsonpath='{.status.phase}') == Open ]] ||
  die "room $ROOM_ID never reached Open phase"

# Create the mirrored Project CR before the first GET /api/rooms call so the broker's projectList
# cache populates with it immediately (no TTL wait).
k apply -f - >/dev/null <<YAML
apiVersion: maku.ogenki.io/v1alpha1
kind: Project
metadata:
  name: $PROJECT_ID
  namespace: $NS
spec:
  repository: owner/repo
  issue: 42
YAML
k -n "$NS" patch project "$PROJECT_ID" --subresource=status --type=merge -p "$(jq -cn --arg room "$ROOM_ID" '{
  status: {
    title: "Multiplayer rollout",
    url: "https://github.com/owner/repo/issues/42",
    state: "open",
    members: [{
      repository: "owner/repo",
      issue: 43,
      title: "Rollout task",
      url: "https://github.com/owner/repo/issues/43",
      state: "open",
      tasks: [{name: $room}]
    }]
  }
}')" >/dev/null

# Write a stdlib-only Python WebSocket helper for snapshot, act, and live presence checks.
cat >"$work/ws_probe.py" <<'PY'
import base64
import json
import os
import socket
import struct
import sys
import time
import urllib.parse


def read_token(path):
    with open(path, encoding="utf-8") as fh:
        return fh.read().strip()


def ws_connect(port, room_id, token_file, origin):
    token = read_token(token_file)
    host = urllib.parse.urlsplit(origin).netloc
    sock = socket.create_connection(("127.0.0.1", int(port)), timeout=15)
    key = base64.b64encode(os.urandom(16)).decode()
    lines = [
        f"GET /v1/ws?room={room_id} HTTP/1.1",
        f"Host: {host}",
        "Upgrade: websocket",
        "Connection: Upgrade",
        f"Sec-WebSocket-Key: {key}",
        "Sec-WebSocket-Version: 13",
        f"Origin: {origin}",
        f"Authorization: Bearer {token}",
        "X-Forwarded-Access-Token: opaque-access-token",
    ]
    sock.sendall(("\r\n".join(lines) + "\r\n\r\n").encode())
    resp = b""
    while b"\r\n\r\n" not in resp:
        chunk = sock.recv(1)
        if not chunk:
            raise EOFError("closed during handshake")
        resp += chunk
    status = resp.split(b" ", 2)[1].decode()
    if status != "101":
        raise RuntimeError(f"handshake answered {status}: {resp.decode(errors='replace')}")
    ws_send(sock, 0x1, json.dumps({"type": "hello", "roomId": room_id}).encode())
    return sock


def ws_send(sock, opcode, payload=b""):
    mask = os.urandom(4)
    head = bytes([0x80 | opcode])
    n = len(payload)
    if n < 126:
        head += bytes([0x80 | n])
    elif n < 65536:
        head += bytes([0x80 | 126]) + struct.pack("!H", n)
    else:
        head += bytes([0x80 | 127]) + struct.pack("!Q", n)
    sock.sendall(head + mask + bytes(c ^ mask[i % 4] for i, c in enumerate(payload)))


def ws_recv_frame(sock):
    def exact(n):
        buf = b""
        while len(buf) < n:
            chunk = sock.recv(n - len(buf))
            if not chunk:
                raise EOFError("closed by peer")
            buf += chunk
        return buf

    b0, b1 = exact(2)
    n = b1 & 0x7F
    if n == 126:
        n = struct.unpack("!H", exact(2))[0]
    elif n == 127:
        n = struct.unpack("!Q", exact(8))[0]
    payload = exact(n)
    return b0 & 0x0F, payload


def ws_next_json(sock, timeout=10.0):
    deadline = time.time() + timeout
    while time.time() < deadline:
        sock.settimeout(max(0.2, deadline - time.time()))
        op, data = ws_recv_frame(sock)
        if op == 0x9:
            ws_send(sock, 0xA, data)
            continue
        if op == 0x8:
            raise EOFError("peer closed socket")
        if op == 0x1:
            return json.loads(data.decode())
    raise TimeoutError("timed out waiting for frame")


def wait_for(sock, pred, timeout=10.0):
    deadline = time.time() + timeout
    while time.time() < deadline:
        frame = ws_next_json(sock, timeout=max(0.5, deadline - time.time()))
        if pred(frame):
            return frame
    raise TimeoutError("timed out waiting for matching frame")


def cmd_act(port, room_id, origin, token_file, action_json):
    sock = ws_connect(port, room_id, token_file, origin)
    try:
        state = wait_for(sock, lambda f: f.get("type") == "state")
        ws_send(
            sock,
            0x1,
            json.dumps({"type": "act", "clientSeq": 1, "action": json.loads(action_json)}).encode(),
        )
        ack = wait_for(sock, lambda f: f.get("type") == "ack" and f.get("clientSeq") == 1)
        print(json.dumps({"you": state["snapshot"]["you"], "ack": ack}))
    finally:
        try:
            ws_send(sock, 0x8, struct.pack("!H", 1000))
        except OSError:
            pass
        sock.close()


def cmd_presence(port, room_id, origin, alice_token_file, bob_token_file):
    a = ws_connect(port, room_id, alice_token_file, origin)
    b = None
    try:
        wait_for(a, lambda f: f.get("type") == "state")
        b = ws_connect(port, room_id, bob_token_file, origin)
        wait_for(b, lambda f: f.get("type") == "state")
        both = wait_for(
            a,
            lambda f: f.get("type") == "transient"
            and {"alice", "bob"}.issubset({v.get("login") for v in f.get("presence") or []}),
        )
        ws_send(b, 0x8, struct.pack("!H", 1000))
        b.close()
        b = None
        after_leave = wait_for(
            a,
            lambda f: f.get("type") == "transient"
            and "alice" in {v.get("login") for v in f.get("presence") or []}
            and "bob" not in {v.get("login") for v in f.get("presence") or []},
        )
        print(json.dumps({"both": both["presence"], "afterLeave": after_leave["presence"]}))
    finally:
        for s in (a, b):
            if s is not None:
                try:
                    ws_send(s, 0x8, struct.pack("!H", 1000))
                except OSError:
                    pass
                s.close()


mode = sys.argv[1]
if mode == "act":
    cmd_act(*sys.argv[2:7])
elif mode == "presence":
    cmd_presence(*sys.argv[2:7])
else:
    raise SystemExit(f"unknown mode: {mode}")
PY

has_standing() { # has_standing PERSONA WANT_ROLE WANT_APPROVER -> returns 0 if matched
  local name="$1" want_role="$2" want_approver="$3" code row
  code="$(api GET /api/rooms "$name")"
  [[ $code == 200 ]] || return 1
  row="$(jq -c --arg id "$ROOM_ID" '.[] | select(.id == $id)' "$work/body")"
  [[ -n $row ]] || return 1
  [[ $(jq -r '.you.role' <<<"$row") == "$want_role" && $(jq -r '.you.approver' <<<"$row") == "$want_approver" ]]
}

assert_standing() { # assert_standing PERSONA WANT_ROLE WANT_APPROVER
  local name="$1" want_role="$2" want_approver="$3" code row
  code="$(api GET /api/rooms "$name")"
  [[ $code == 200 ]] || die "$name GET /api/rooms: $code $(cat "$work/body")"
  row="$(jq -c --arg id "$ROOM_ID" '.[] | select(.id == $id)' "$work/body")"
  [[ -n $row ]] || die "$name did not see room $ROOM_ID: $(cat "$work/body")"
  [[ $(jq -r '.you.role' <<<"$row") == "$want_role" && $(jq -r '.you.approver' <<<"$row") == "$want_approver" ]] ||
    die "$name standing on $ROOM_ID: $(jq -c '.you' <<<"$row"), want role=$want_role approver=$want_approver"
}

step "verify unified GitHub standing on the factory room (alice, bob, carol)"
assert_standing alice owner true
assert_standing bob collaborator true
assert_standing carol watcher false
echo "ok   standing derived from GitHub without manual invites: alice=owner/approver, bob=collaborator/approver, carol=watcher"

bob_queue="$(python3 "$work/ws_probe.py" act "$broker" "$ROOM_ID" "$origin" "$work/token-bob" '{"kind":"message","delivery":"queued","text":"bob next-run guidance"}')"
[[ $(jq -r '.you.role == "collaborator" and .you.approver == true and ((.ack.rejected // "") == "")' <<<"$bob_queue") == true ]] ||
  die "bob queueing a note on factory room failed: $bob_queue"
carol_queue="$(python3 "$work/ws_probe.py" act "$broker" "$ROOM_ID" "$origin" "$work/token-carol" '{"kind":"message","delivery":"queued","text":"carol should be refused"}')"
[[ $(jq -r '.you.role == "watcher" and .you.approver == false and .ack.rejected == "not_permitted"' <<<"$carol_queue") == true ]] ||
  die "carol queueing a note was not refused as watcher: $carol_queue"
echo "ok   bob queued a next-run note as collaborator; carol was refused (not_permitted) as watcher"

step "verify Follow subscriptions and ?following=1 filter"
code="$(api PUT "/api/subscriptions/room/$ROOM_ID" bob '{"mode":"follow"}')"
[[ $code == 200 || $code == 204 ]] || die "bob follow room: $code $(cat "$work/body")"
code="$(api GET '/api/rooms?following=1' bob)"
[[ $code == 200 && $(jq -r --arg id "$ROOM_ID" '[.[] | select(.id == $id and .following == true)] | length' "$work/body") == 1 ]] ||
  die "bob GET /api/rooms?following=1: $code $(cat "$work/body")"
code="$(api GET '/api/rooms?following=1' carol)"
[[ $code == 200 && $(jq length "$work/body") == 0 ]] ||
  die "carol GET /api/rooms?following=1 expected empty: $code $(cat "$work/body")"
code="$(api DELETE "/api/subscriptions/room/$ROOM_ID" bob)"
[[ $code == 200 || $code == 204 ]] || die "bob unfollow room: $code $(cat "$work/body")"
code="$(api GET '/api/rooms?following=1' bob)"
[[ $code == 200 && $(jq length "$work/body") == 0 ]] ||
  die "bob GET /api/rooms?following=1 after unfollow: $code $(cat "$work/body")"
echo "ok   bob followed and unfollowed $ROOM_ID; ?following=1 filtered accurately"

step "verify ephemeral live presence (Watching now) over /v1/ws"
presence="$(python3 "$work/ws_probe.py" presence "$broker" "$ROOM_ID" "$origin" "$work/token-alice" "$work/token-bob")"
echo "ok   live presence frames observed join and leave: $presence"

step "verify Phase 2 Team comments, @mentions, participants, and read-through as watcher"
carol_comment="$(python3 "$work/ws_probe.py" act "$broker" "$ROOM_ID" "$origin" "$work/token-carol" '{"kind":"team_comment","text":"Hey @bob please check the migration rollback"}')"
[[ $(jq -r '.you.role == "watcher" and ((.ack.rejected // "") == "") and (.ack.seq > 0)' <<<"$carol_comment") == true ]] ||
  die "carol watcher team_comment failed: $carol_comment"
code="$(api GET "/api/rooms/$ROOM_ID/participants" bob)"
[[ $code == 200 && $(jq -r '(.participants | index("alice") != null) and (.participants | index("bob") != null) and (.participants | index("carol") != null)' "$work/body") == true ]] ||
  die "participants missing alice/bob/carol: $code $(cat "$work/body")"
code="$(api GET /api/needs bob)"
[[ $code == 200 && $(jq -r --arg id "$ROOM_ID" '[.items[] | select(.room == $id and .kind == "mention")] | length' "$work/body") == 1 ]] ||
  die "bob GET /api/needs missing carol's unread @mention: $code $(cat "$work/body")"
code="$(api POST "/api/rooms/$ROOM_ID/mentions/read" bob '{}')"
[[ $code == 200 && $(jq -r '.read >= 1' "$work/body") == true ]] ||
  die "bob POST /api/rooms/$ROOM_ID/mentions/read failed: $code $(cat "$work/body")"
code="$(api GET /api/needs bob)"
[[ $code == 200 && $(jq -r --arg id "$ROOM_ID" '[.items[] | select(.room == $id and .kind == "mention")] | length' "$work/body") == 0 ]] ||
  die "bob GET /api/needs still shows cleared mention: $code $(cat "$work/body")"
echo "ok   carol posted team_comment as watcher; @bob mention surfaced in /api/needs and cleared cleanly"

step "verify Phase 4 Project follow inheritance, team needs, and read-only MCP tools"
code="$(api PUT "/api/subscriptions/project/$PROJECT_ID" bob '{"mode":"follow"}')"
[[ $code == 200 || $code == 204 ]] || die "bob follow project $PROJECT_ID: $code $(cat "$work/body")"
code="$(api GET '/api/rooms?following=1' bob)"
[[ $code == 200 && $(jq -r --arg id "$ROOM_ID" --arg proj "$PROJECT_ID" '[.[] | select(.id == $id and .following == true and .project.id == $proj)] | length' "$work/body") == 1 ]] ||
  die "bob GET /api/rooms?following=1 missing inherited project follow: $code $(cat "$work/body")"
code="$(api DELETE "/api/subscriptions/project/$PROJECT_ID" bob)"
[[ $code == 200 || $code == 204 ]] || die "bob unfollow project $PROJECT_ID: $code $(cat "$work/body")"
code="$(api GET '/api/rooms?following=1' bob)"
[[ $code == 200 && $(jq length "$work/body") == 0 ]] ||
  die "bob GET /api/rooms?following=1 after project unfollow expected empty: $code $(cat "$work/body")"

code="$(api GET '/api/needs?scope=team' bob)"
[[ $code == 200 && $(jq -r '.scope == "team"' "$work/body") == true ]] ||
  die "bob GET /api/needs?scope=team failed: $code $(cat "$work/body")"

write_persona_token bob maku-cli bob-cli
code="$(mcp_call bob-cli '{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}')"
[[ $code == 200 ]] || die "MCP tools/list failed: $code $(cat "$work/body")"
[[ $(jq -r '([.result.tools[].name] | (index("project") != null and index("inbox") != null and index("task") != null and index("wait") != null and index("comment") == null and index("team_comment") == null))' "$work/body") == true ]] ||
  die "MCP tools/list missing multiplayer tools or leaked comment write tool: $(cat "$work/body")"

code="$(mcp_call bob-cli "$(jq -cn --arg proj "$PROJECT_ID" '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"project","arguments":{"project":$proj}}}')")"
[[ $code == 200 && $(jq -r '(.result.isError != true) and ([.result.content[]?.text] | join("\n") | contains("Multiplayer rollout"))' "$work/body") == true ]] ||
  die "MCP project tool failed: $code $(cat "$work/body")"

code="$(mcp_call bob-cli "$(jq -cn --arg room "$ROOM_ID" '{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"task","arguments":{"task":$room}}}')")"
[[ $code == 200 && $(jq -r '(.result.isError != true) and ([.result.content[]?.text] | join("\n") | contains("migration rollback"))' "$work/body") == true ]] ||
  die "MCP task tool did not surface recent Team comment: $code $(cat "$work/body")"

code="$(mcp_call bob-cli '{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"inbox","arguments":{"scope":"team"}}}')"
[[ $code == 200 && $(jq -r '.result.isError != true' "$work/body") == true ]] ||
  die "MCP inbox(scope=team) failed: $code $(cat "$work/body")"
echo "ok   Project follow inheritance, /api/needs?scope=team, and read-only MCP project/task/inbox verified"

step "verify @carol invite override by alice"
invite_out="$(python3 "$work/ws_probe.py" act "$broker" "$ROOM_ID" "$origin" "$work/token-alice" '{"kind":"invite","principal":"@carol","memberRole":"collaborator","approver":false}')"
[[ $(jq -r '(.ack.rejected // "") == ""' <<<"$invite_out") == true ]] ||
  die "alice inviting @carol failed: $invite_out"
members_json="$(k -n "$NS" get room "$ROOM_ID" -o json | jq -c '.spec.members // []')"
[[ $(jq -r '[.[] | select(.principal == "human:carol" and .role == "collaborator")] | length' <<<"$members_json") == 1 ]] ||
  die "Room.spec.members missing human:carol override: $members_json"
for _ in $(seq 1 10); do
  has_standing carol collaborator false && break
  sleep 1
done
assert_standing carol collaborator false
echo "ok   alice invited @carol -> Room.spec.members recorded human:carol and carol upgraded to collaborator"

echo "multiplayer k3d OK"
