#!/usr/bin/env bash
# hack/names.sh refuses an old artifact name outside the historical docs, and passes the
# identities that keep their names (the maku rebrand, phase 1, plan D1 and D6).
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
git -C "$tmp" init -q
# With no instrument found, the gate refuses to run rather than pass every old metric name.
out=$(bash "$here/names.sh" "$tmp" 2>&1 || true)
grep -q 'FAIL: no instrument name found' <<<"$out" || { echo "names.sh ran with no metric list: $out"; exit 1; }
# The fixture gives names.sh its metric list in the temporary tree.
mkdir -p "$tmp/internal/metrics" && printf 'const x = "rooms_events_appended_total"\nconst y = "rooms_fanout_seconds"\n' > "$tmp/internal/metrics/m.go"
mkdir -p "$tmp/docs/superpowers/plans" "$tmp/website/content/docs/decisions" "$tmp/internal/humanapi"
printf 'old plan: ghcr.io/smana/room-broker and roomctl\n' > "$tmp/docs/superpowers/plans/p.md"
printf 'historical ADR: ghcr.io/smana/room-broker, roomctl and agents.ogenki.io/v1alpha1\n' > "$tmp/website/content/docs/decisions/0041-history.md"
printf 'mux.HandleFunc("GET /api/roomctl", s.setup)\nViaRoomctl = "roomctl"\n' > "$tmp/internal/humanapi/server.go"
printf 'The audience room-broker and the Service room-broker.agent-system keep their names.\n' > "$tmp/docs/ok.md"
printf 'The pre-rebrand OIDC client id and audiences keep roomctl: {"client_id":"roomctl","aud":["project","roomctl"]}.\n' > "$tmp/docs/ok-oidc.md"
printf 'Releases before v0.30.0 carry the `Smana/agent-platform` identity.\n' > "$tmp/docs/history.md"
bash "$here/names.sh" "$tmp"
printf 'image: ghcr.io/smana/room-broker:v0.29.9\n' > "$tmp/docs/bad-image.md"
printf 'run roomctl status\n' > "$tmp/docs/bad-cli.md"
printf 'import "github.com/Smana/agent-platform/internal/store"\n' > "$tmp/bad.go"
printf 'see cmd/agent-factory/main.go\n' > "$tmp/docs/bad-path.md"
printf 'helm pull oci://ghcr.io/smana/charts/agent-platform\n' > "$tmp/docs/bad-chart.md"
printf 'the umbrella chart is charts/agent-factory, at oci://ghcr.io/smana/charts/agent-factory and agent-factory-crds\n' > "$tmp/docs/ok-umbrella.md"
out=$(bash "$here/names.sh" "$tmp" 2>&1 || true)
for f in docs/bad-image.md docs/bad-cli.md bad.go docs/bad-path.md docs/bad-chart.md; do
  grep -q "^$f:1:" <<<"$out" || { echo "names.sh missed $f"; exit 1; }
done
grep -q 'FAIL: an old name' <<<"$out"
if grep -qE 'superpowers|humanapi|ok(-oidc|-umbrella)?\.md|history\.md' <<<"$out"; then echo "unexpected match: $out"; exit 1; fi
# Phase 2: the group as a group fails; a label or annotation key and the lease pass (plan D1, D12).
printf 'apiVersion: agents.ogenki.io/v1alpha1\n' > "$tmp/docs/bad-group.md"
printf '  - apiGroups: [agents.ogenki.io]\n' > "$tmp/bad-rbac.yaml"
printf 'kubectl get rooms.agents.ogenki.io\n' > "$tmp/docs/bad-plural.md"
printf 'the `rooms_events_appended_total` counter\n' > "$tmp/docs/bad-metric.md"
printf 'kubectl annotate task x agents.ogenki.io/stop=true; lease `agent-factory.agents.ogenki.io`; maku_rooms_events_appended_total; maku_rooms_fanout_seconds_bucket\n' > "$tmp/docs/ok-keys.md"
printf 'rate(rooms_fanout_seconds_bucket[5m])\n' > "$tmp/docs/bad-bucket.md"
printf 'see config/crd/agents.ogenki.io_rooms.yaml\n' > "$tmp/docs/bad-crdfile.md"
printf 'group: agents.ogenki.io\n' > "$tmp/bad-group.yaml"
out=$(bash "$here/names.sh" "$tmp" 2>&1 || true)
for f in docs/bad-group.md bad-rbac.yaml docs/bad-plural.md docs/bad-metric.md docs/bad-bucket.md docs/bad-crdfile.md bad-group.yaml; do
  grep -q "^$f:1:" <<<"$out" || { echo "names.sh missed $f"; exit 1; }
done
if grep -q 'ok-keys\.md' <<<"$out"; then echo "a key, the lease or a maku_ name was refused: $out"; exit 1; fi
# The Slack App's pre-v4 metric names (v4 step 8, R5) are refused outside the history and the
# upgrade note, which must name what moved.
printf 'rate(factory_slack_requests_total[5m])\n' > "$tmp/docs/bad-slack.md"
printf 'expr: factory_slack_build_info\n' > "$tmp/bad-slack.yaml"
mkdir -p "$tmp/docs" && printf 'factory_slack_requests_total is now maku_slack_app_requests_total\n' > "$tmp/docs/upgrading.md"
printf 'factory_slack_requests_total in an old plan\n' > "$tmp/docs/superpowers/plans/slack.md"
out=$(bash "$here/names.sh" "$tmp" 2>&1 || true)
for f in docs/bad-slack.md bad-slack.yaml; do
  grep -q "^$f:1:" <<<"$out" || { echo "names.sh missed $f"; exit 1; }
done
if grep -qE 'upgrading\.md|superpowers' <<<"$out"; then echo "the upgrade note or the history was refused: $out"; exit 1; fi
# The website moved to maku.build: a link to the old host fails outside the history; the CRD
# group maku.ogenki.io (a group, a CRD file, an apiVersion) passes.
printf 'see https://maku.ogenki.io/docs/install/\n' > "$tmp/docs/bad-site.md"
printf 'apiVersion: maku.ogenki.io/v1alpha1; config/crd/maku.ogenki.io_tasks.yaml; https://maku.build/docs/\n' > "$tmp/docs/ok-group.md"
printf 'baseURL: https://maku.ogenki.io/\n' > "$tmp/docs/superpowers/plans/site.md"
out=$(bash "$here/names.sh" "$tmp" 2>&1 || true)
grep -q '^docs/bad-site.md:1:' <<<"$out" || { echo "names.sh missed docs/bad-site.md"; exit 1; }
if grep -qE 'ok-group\.md|superpowers' <<<"$out"; then echo "the CRD group or the history was refused: $out"; exit 1; fi
# Coordination was removed: its name is refused, in any case, outside the history, the upgrade note and
# the refusals of a leftover block; the Kubernetes Lease group and the plain verb pass.
mkdir -p "$tmp/website/content/docs/operate" "$tmp/internal/config"
printf 'coordination: {mode: off}\n' > "$tmp/bad-coordination.yaml"
printf 'const PhaseWaiting = "Coordinating"\n' > "$tmp/bad-phase.go"
printf 'type CoordinationPlan struct{}\n' > "$tmp/bad-type.go"
printf '  - apiGroups: [coordination.k8s.io]\nreuse the work or coordinate with its author\n' > "$tmp/ok-lease.yaml"
printf '## Coordination is gone\n' > "$tmp/website/content/docs/operate/upgrading.md"
printf 'if top.Coordination != nil {\n' > "$tmp/internal/config/config.go"
printf 'coordination in an old plan\n' > "$tmp/docs/superpowers/plans/coordination.md"
out=$(bash "$here/names.sh" "$tmp" 2>&1 || true)
for f in bad-coordination.yaml bad-phase.go bad-type.go; do
  grep -q "^$f:1:" <<<"$out" || { echo "names.sh missed $f"; exit 1; }
done
if grep -qE 'ok-lease|upgrading\.md|internal/config|superpowers' <<<"$out"; then echo "an allowed use of the name was refused: $out"; exit 1; fi
# Local agent worktrees under .claude/ are copies of the tree: the gates must never read them (S-11).
git -C "$here/.." check-ignore -q .claude/worktrees/any/AGENTS.md || { echo "names_test: .claude/ is not ignored, so names.sh and spdx.sh read every local worktree"; exit 1; }
echo "==> names_test: ok"
