#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Unit tests of lib.sh's functions (task demo:check). No cluster, no docker, no network.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/../.."
# shellcheck source=hack/demo/lib.sh
. hack/demo/lib.sh
fail=0
ok() { "$@" 2>/dev/null || { echo "FAIL: expected success: $*" >&2; fail=1; }; }
no() { if "$@" 2>/dev/null; then echo "FAIL: expected failure: $*" >&2; fail=1; fi; }
eq() { [[ $1 == "$2" ]] || { echo "FAIL: $3: got '$1', want '$2'" >&2; fail=1; }; }
tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT

# the state file
no demo_state_done "$tmp" cluster
demo_state_mark "$tmp" cluster; demo_state_mark "$tmp" cluster; demo_state_mark "$tmp" app
ok demo_state_done "$tmp" cluster; ok demo_state_done "$tmp" app
no demo_state_done "$tmp" clus
eq "$(wc -l <"$tmp/state" | tr -d ' ')" 2 "a step is recorded once"

# .env parsing
cat >"$tmp/.env" <<'ENV'
# a comment
MODEL_NAME=glm-5
export MODEL_BASE_URL="https://api.example.com/v1"
MODEL_API_KEY='sk-a=b c'
EMPTY=
MODEL_NAME_X=other
ENV
eq "$(demo_env_get MODEL_NAME "$tmp/.env")" glm-5 "plain value (a longer name does not match)"
# demo_bool: only true or false pass; gh's 404 body on stdout means unknown
eq "$(demo_bool true)" true "demo_bool true"
eq "$(demo_bool false)" false "demo_bool false"
eq "$(demo_bool '{"message":"Not Found","status":"404"}')" "" "demo_bool drops gh's 404 body"
eq "$(demo_bool '')" "" "demo_bool empty"

# demo_env_load: .env fills what the environment leaves unset, never overrides it
printf '%s\n' 'LOAD_A=from-file' 'export LOAD_B="quoted"' 'LOAD_C=from-file' 'LOAD_E=' >"$tmp/load.env"
(
  LOAD_C=from-env
  demo_env_load "$tmp/load.env" LOAD_A LOAD_B LOAD_C LOAD_E LOAD_ABSENT
  eq "${LOAD_A-}" from-file "demo_env_load sets an unset variable"
  eq "${LOAD_B-}" quoted "demo_env_load reads an export line"
  eq "$LOAD_C" from-env "demo_env_load keeps the environment's value"
  eq "${LOAD_E-unset}" unset "demo_env_load leaves an empty value unset"
  eq "${LOAD_ABSENT-unset}" unset "demo_env_load leaves an absent variable unset"
  eq "$(bash -c 'echo "$LOAD_A"')" from-file "demo_env_load exports"
  exit $fail
) || fail=1
eq "$(demo_env_get MODEL_BASE_URL "$tmp/.env")" https://api.example.com/v1 "export and double quotes"
eq "$(demo_env_get MODEL_API_KEY "$tmp/.env")" 'sk-a=b c' "single quotes, = and a space kept"
eq "$(demo_env_get EMPTY "$tmp/.env")" '' "an empty value"
eq "$(demo_env_get ABSENT "$tmp/.env")" '' "an absent key"
eq "$(demo_env_get MODEL_NAME "$tmp/none")" '' "an absent file"

# the CLUSTER choice
eq "$(demo_pick_cluster '' 1 1)" k3d "default prefers k3d"
eq "$(demo_pick_cluster '' 0 1)" kind "default falls back to kind"
no demo_pick_cluster '' 0 0
eq "$(demo_pick_cluster kind 1 1)" kind "kind when asked"
no demo_pick_cluster k3d 0 1
no demo_pick_cluster kind 1 0
eq "$(demo_pick_cluster current 0 0)" current "current needs no tool"
no demo_pick_cluster minikube 1 1

# repository names and the private-repository refusal
ok demo_repo_valid Smana/maku-demo; ok demo_repo_valid octocat/Hello-World; ok demo_repo_valid a/b.c_d
no demo_repo_valid nope; no demo_repo_valid a/b/c; no demo_repo_valid 'a b/c'; no demo_repo_valid ''
ok demo_public_only false
no demo_public_only true
no demo_public_only ''
[[ $(demo_public_only true 2>&1) == *"public repositories only"* ]] || { echo "FAIL: the private refusal names the reason" >&2; fail=1; }

# logins and slugs; the demo app probe against fake binaries
ok demo_login_valid octocat; ok demo_login_valid maku-demo-1
no demo_login_valid ''; no demo_login_valid 'a b'; no demo_login_valid 'x: {y}'; no demo_login_valid "a'b"; no demo_login_valid -a
printf '#!/bin/sh\necho "usage: maku skill install [--dir DIR]"\n' >"$tmp/old"
printf '#!/bin/sh\necho "  -dir string"\necho "  -owner string  an organization to own the App (default: your account)"\n' >"$tmp/new"
chmod +x "$tmp/old" "$tmp/new"
no demo_app_probe "$tmp/old"; ok demo_app_probe "$tmp/new"; no demo_app_probe "$tmp/missing"

# the seeded issues
n="$(demo_issue_count examples/demo-repo/ISSUES.md)"
eq "$n" 2 "two seeded issues"
eq "$(demo_issue_field examples/demo-repo/ISSUES.md 1 title)" "Fix the broken link in docs/guide.md" "issue 1 title"
eq "$(demo_issue_field examples/demo-repo/ISSUES.md 1 labels)" "class:docs-links" "issue 1 labels"
eq "$(demo_issue_field examples/demo-repo/ISSUES.md 2 labels)" "documentation" "issue 2 labels"
[[ $(demo_issue_field examples/demo-repo/ISSUES.md 1 body) == "The second link in"*"Change only that file." ]] || { echo "FAIL: issue 1 body" >&2; fail=1; }
[[ $(demo_issue_field examples/demo-repo/ISSUES.md 1 body) != *"Add a sentence"* ]] || { echo "FAIL: issue 1 body runs into issue 2" >&2; fail=1; }
[[ $(demo_issue_field examples/demo-repo/ISSUES.md 2 body) == *"says what the repository is"*"small issues." ]] || { echo "FAIL: issue 2 body" >&2; fail=1; }
printf '## T\n\nLabels: a, b\n\nbody\n' >"$tmp/i.md"
eq "$(demo_issue_field "$tmp/i.md" 1 labels | paste -sd, -)" "a,b" "two labels"

# the ruleset
rs="$(demo_ruleset_json)"
yq -e -p json '.name == "maku-demo" and .conditions.ref_name.include[0] == "~DEFAULT_BRANCH"' - <<<"$rs" >/dev/null 2>&1 || { echo "FAIL: ruleset name or target" >&2; fail=1; }
yq -e -p json '[.rules[].type] | contains(["pull_request", "required_status_checks"])' - <<<"$rs" >/dev/null 2>&1 || { echo "FAIL: ruleset rules" >&2; fail=1; }
yq -e -p json '.rules[] | select(.type == "required_status_checks") | .parameters.required_status_checks | (length == 1 and .[0].context == "ci" and .[0].integration_id == 15368)' - <<<"$rs" >/dev/null 2>&1 || { echo "FAIL: ruleset requires ci from integration 15368" >&2; fail=1; }
[[ $rs != *merge-gate* ]] || { echo "FAIL: the ruleset names maku/merge-gate" >&2; fail=1; }

# a trial repository's own check name (spaces, emoji) and app id
rs2="$(demo_ruleset_json 'Terraform CI 🛃' 15368)"
eq "$(yq -p json '.rules[] | select(.type == "required_status_checks") | .parameters.required_status_checks[0].context' - <<<"$rs2")" 'Terraform CI 🛃' "ruleset context"
eq "$(yq -p json '.rules[] | select(.type == "required_status_checks") | .parameters.required_status_checks[0].integration_id' - <<<"$rs2")" 15368 "ruleset app id"
no demo_ruleset_json ci 'x1'
# DEMO_SKILL_SCAN=1: the ruleset also requires maku/skill-scan from the merger App (D45's hold)
rs3="$(demo_ruleset_json ci 15368 4242)"
yq -e -p json '.rules[] | select(.type == "required_status_checks") | .parameters.required_status_checks | (length == 2 and .[0].context == "ci" and .[1].context == "maku/skill-scan" and .[1].integration_id == 4242)' - <<<"$rs3" >/dev/null 2>&1 || { echo "FAIL: ruleset requires maku/skill-scan from the merger App" >&2; fail=1; }
no demo_ruleset_json ci 15368 'x1'
# helm's -f list: the chart's demo values, the rendered ones, then DEMO_VALUES_EXTRA last
eq "$(demo_values_files a.yaml b.yaml | paste -sd' ')" "-f a.yaml -f b.yaml" "values files without an extra"
printf 'x: 1\n' >"$tmp/extra.yaml"
eq "$(demo_values_files a.yaml b.yaml "$tmp/extra.yaml" | paste -sd' ')" "-f a.yaml -f b.yaml -f $tmp/extra.yaml" "values files: the extra comes last"
no demo_values_files a.yaml b.yaml "$tmp/missing.yaml"

# demo_csa_patch: a JSON patch taking the kubectl-client-side-apply field managers off a ConfigMap (trial
# 4: helm's server-side apply conflicts with them on .data.config.yaml), each op guarded by a test. With
# helm's Apply entry there, they are removed, the higher index first; without it, the first becomes
# helm's Apply entry (removing the last entry makes the apiserver attribute every field to
# before-first-apply, which conflicts the same way) and the others are removed.
mf() { jq -cn --argjson m "$1" '{metadata: {name: "agent-factory-config", managedFields: ($m | map({manager: ., operation: (if . == "helm" then "Apply" else "Update" end)}))}}'; }
eq "$(mf '["helm","kubectl-client-side-apply"]' | demo_csa_patch)" \
  '[{"op":"test","path":"/metadata/managedFields/1/manager","value":"kubectl-client-side-apply"},{"op":"remove","path":"/metadata/managedFields/1"}]' \
  "csa patch: beside helm's entry, removed"
eq "$(mf '["kubectl-client-side-apply","helm","kubectl-client-side-apply"]' | demo_csa_patch | jq -c '[.[] | select(.op == "remove") | .path]')" \
  '["/metadata/managedFields/2","/metadata/managedFields/0"]' "csa patch: two beside helm's entry, the higher index first"
eq "$(mf '["kubectl-client-side-apply"]' | demo_csa_patch)" \
  '[{"op":"test","path":"/metadata/managedFields/0/manager","value":"kubectl-client-side-apply"},{"op":"replace","path":"/metadata/managedFields/0/manager","value":"helm"},{"op":"replace","path":"/metadata/managedFields/0/operation","value":"Apply"}]' \
  "csa patch: alone, it becomes helm's Apply entry"
eq "$(mf '["kubectl-client-side-apply","kubectl-edit","kubectl-client-side-apply"]' | demo_csa_patch | jq -c 'map(.op + " " + .path)')" \
  '["test /metadata/managedFields/2/manager","remove /metadata/managedFields/2","test /metadata/managedFields/0/manager","replace /metadata/managedFields/0/manager","replace /metadata/managedFields/0/operation"]' \
  "csa patch: without helm's entry, the others removed before the first is rewritten"
eq "$(mf '["helm","kubectl-edit"]' | demo_csa_patch)" '' "csa patch: none to drop, no patch"
ok demo_csa_patch <<<"$(mf '["helm"]')"
eq "$(jq -cn '{metadata: {name: "x"}}' | demo_csa_patch)" '' "csa patch: no managedFields, no patch"
no demo_csa_patch <<<'not json'

# demo_config_state CM_JSON DEPLOY_JSON: one line, "<data checksum>;<pod template checksum>", each part
# empty for an object that does not exist yet (a fresh cluster)
cmj='{"data":{"config.yaml":"a"}}'; cmj2='{"data":{"config.yaml":"b"}}'
dj='{"metadata":{"generation":4},"spec":{"replicas":1,"template":{"metadata":{"annotations":{"checksum/config":"x"}}}}}'
dj_scaled='{"metadata":{"generation":5},"spec":{"replicas":2,"template":{"metadata":{"annotations":{"checksum/config":"x"}}}}}'
dj_rolled='{"metadata":{"generation":5},"spec":{"replicas":1,"template":{"metadata":{"annotations":{"checksum/config":"y"}}}}}'
eq "$(demo_config_state '' '')" ';' "config state: a fresh cluster is one line of two empty parts"
eq "$(demo_config_state "$cmj" '' | grep -c '^[0-9][0-9 ]*;$')" 1 "config state: the ConfigMap alone"
eq "$(demo_config_state '' "$dj" | grep -c '^;[0-9][0-9 ]*$')" 1 "config state: the Deployment alone"
eq "$(demo_config_state "$cmj" "$dj" | wc -l | tr -d ' ')" 1 "config state: one line"
[[ "$(demo_config_state "$cmj" "$dj")" == "$(demo_config_state "$cmj" "$dj_scaled")" ]] || { echo "FAIL: config state: a scale is not a roll" >&2; fail=1; }
no demo_config_state 'not json' "$dj"

# demo_restart_needed BEFORE AFTER: the ConfigMap's data changed across the upgrade and the pod template did not
b="$(demo_config_state "$cmj" "$dj")"
ok demo_restart_needed "$b" "$(demo_config_state "$cmj2" "$dj")"
ok demo_restart_needed "$b" "$(demo_config_state "$cmj2" "$dj_scaled")"
no demo_restart_needed "$b" "$(demo_config_state "$cmj2" "$dj_rolled")"
no demo_restart_needed "$b" "$b"
no demo_restart_needed "$(demo_config_state '' '')" "$(demo_config_state "$cmj2" "$dj")"
no demo_restart_needed "$(demo_config_state "$cmj" '')" "$(demo_config_state "$cmj2" "$dj")"
no demo_restart_needed '' "$(demo_config_state "$cmj2" "$dj")"
no demo_restart_needed '' ''
# the fresh-cluster path under set -e (trial 4 C1): up.sh's own config_state and restart_if_stale, with
# a kc that finds nothing before the upgrade and both objects after it, return and restart nothing
# shellcheck disable=SC2034,SC2329 # NS, warn and kc serve the functions eval'd from up.sh
fresh_restart() {
  set -euo pipefail
  eval "$(sed -n '/^config_state()/,/^}/p;/^restart_if_stale()/,/^}/p' "${1:-hack/demo/up.sh}")"
  NS=maku
  warn() { :; }
  kc() {
    [[ ${*: -1} == json ]] || { echo restarted; return 0; }
    [[ -n ${AFTER:-} ]] || return 1
    if [[ $* == *configmap* ]]; then echo "$cmj"; else echo "$dj"; fi
  }
  local before
  before=$(config_state agent-factory-config agent-factory)
  AFTER=1 restart_if_stale agent-factory-config agent-factory "$before"
  echo reached
}
fresh_out=$( (fresh_restart) 2>&1) || true
grep -qx reached <<<"$fresh_out" || { echo "FAIL: the fresh-cluster restart check exits under set -e: $fresh_out" >&2; fail=1; }
! grep -q restarted <<<"$fresh_out" || { echo "FAIL: a fresh cluster restarts a Deployment" >&2; fail=1; }

# pid guard
no demo_pid_is_forward 'abc'
no demo_pid_is_forward $$
sleep 30 & fake=$!
no demo_pid_is_forward "$fake"
kill "$fake" 2>/dev/null || true
# a process whose command line is the port-forward we start passes; another port-forward does not
(exec -a "kubectl -n maku port-forward --address 127.0.0.1 deploy/room-broker 8080:8080" sleep 30) & ours=$!
(exec -a "kubectl -n maku port-forward svc/other 9090:9090" sleep 30) & other=$!
sleep 0.3
ok demo_pid_is_forward "$ours"; no demo_pid_is_forward "$other"
kill "$ours" "$other" 2>/dev/null || true; wait 2>/dev/null || true

# which maku runs `demo app`; the confirmed context; digests
eq "$(demo_maku_choice 1 1)" bin "the fetched maku wins"
eq "$(demo_maku_choice 0 1)" go "go is the fallback"
no demo_maku_choice 0 0
[[ $(demo_maku_choice 0 0 2>&1) == *"MAKU_VERSION"*"GITHUB_APP_ID"* ]] || { echo "FAIL: the refusal names both ways out" >&2; fail=1; }
ok demo_context_ok kind-a kind-a
no demo_context_ok kind-a kind-b
no demo_context_ok '' kind-a
ok demo_digest_ok "sha256:$(printf 'a%.0s' {1..64})"
no demo_digest_ok 'sha256:abc'; no demo_digest_ok ''; no demo_digest_ok 'error: not found'

# release version and chart source resolution (works on release tags, ahead-of-tag main, shallow clones)
ok demo_is_release_tag v0.58.1
no demo_is_release_tag v0.59.0-pr123.abcdef12
no demo_is_release_tag main
eq "$(demo_resolve_version 'v0.59.0-pr9.12345678' '' '' 'v0.58.1' 1 '')" 'v0.59.0-pr9.12345678 local' "explicit PR pre-release uses local charts"
eq "$(demo_resolve_version 'v0.58.1' '' '' 'v0.58.1' 0 '')" 'v0.58.1 local' "explicit release on matching charts uses local"
eq "$(demo_resolve_version 'v0.58.1' '' '' 'v0.58.1' 1 '')" 'v0.58.1 oci' "explicit release on drifted charts uses oci"
eq "$(demo_resolve_version '' '' 'v0.58.1' 'v0.58.1' 0 '')" 'v0.58.1 local' "exact release tag uses local charts"
eq "$(demo_resolve_version '' '' 'v0.58.1' 'v0.58.1' 1 '')" 'v0.58.1 oci' "exact tag with dirty local charts uses oci"
eq "$(demo_resolve_version '' '' '' 'v0.58.1' 0 '')" 'v0.58.1 local' "main ahead of release with unchanged charts uses latest release + local"
eq "$(demo_resolve_version '' '' '' 'v0.58.1' 1 '')" 'v0.58.1 oci' "main ahead of release with changed charts uses latest release + oci"
eq "$(demo_resolve_version '' '' '' '' 1 'v0.58.1')" 'v0.58.1 oci' "shallow clone / tarball uses GitHub latest + oci"
eq "$(demo_resolve_version '' 'v0.57.0' '' 'v0.58.1' 0 '')" 'v0.57.0 oci' "saved older release uses oci charts"
no demo_resolve_version '' '' '' '' 1 ''

# demo_charts_dirty: ignores READMEs, tests, and examples; catches chart/config runtime edits and missing tags
repo="$tmp/repo"
mkdir -p "$repo/charts/agent-factory/tests" "$repo/config/agentgateway"
printf 'x: 1\n' >"$repo/charts/agent-factory/values.yaml"
printf 'readme\n' >"$repo/charts/agent-factory/README.md"
printf 'test\n' >"$repo/charts/agent-factory/tests/install.sh"
printf 'example\n' >"$repo/charts/agent-factory/values-mine.example.yaml"
printf 'crd\n' >"$repo/config/agentgateway/crds.yaml"
git -C "$repo" init -q
git -C "$repo" -c user.name=t -c user.email=t@t add -A
git -C "$repo" -c user.name=t -c user.email=t@t commit -qm init
git -C "$repo" tag v0.58.1
no demo_charts_dirty v0.58.1 "$repo"
printf 'updated docs\n' >"$repo/charts/agent-factory/README.md"
printf 'updated test\n' >"$repo/charts/agent-factory/tests/install.sh"
printf 'updated example\n' >"$repo/charts/agent-factory/values-mine.example.yaml"
no demo_charts_dirty v0.58.1 "$repo"
printf 'x: 2\n' >"$repo/charts/agent-factory/values.yaml"
ok demo_charts_dirty v0.58.1 "$repo"
ok demo_charts_dirty v9.9.9 "$repo"

# demo_yq_str quotes apostrophes without Bash 3.2 backslash corruption
eq "$(demo_yq_str "a'b")" "'a''b'" "demo_yq_str escapes single quote cleanly"

# demo_port_in_use: curl exit 7 (connection refused) means free; any other exit means busy
mkdir -p "$tmp/fake-free" "$tmp/fake-busy"
printf '#!/bin/sh\nexit 7\n' >"$tmp/fake-free/curl"
printf '#!/bin/sh\nexit 28\n' >"$tmp/fake-busy/curl"
chmod +x "$tmp/fake-free/curl" "$tmp/fake-busy/curl"
no env PATH="$tmp/fake-free:$PATH" bash -c '. hack/demo/lib.sh; demo_port_in_use 8080'
ok env PATH="$tmp/fake-busy:$PATH" bash -c '. hack/demo/lib.sh; demo_port_in_use 8080'

# the price and the cap: dollars per million tokens and dollars a run, plain decimals above zero
for v in 1 0.27 0.006 12.5; do ok demo_price_valid "$v"; done
for v in 0 0.00 -1 .5 1. 1e3 010 1,5 ''; do no demo_price_valid "$v"; done
for v in 1 0.02 2.5 0.000001; do ok demo_max_usd_valid "$v"; done
for v in 0 0.0 -1 0.0000001 1e3 abc ''; do no demo_max_usd_valid "$v"; done
eq "$(demo_usd 1) $(demo_usd 0.02 3) $(demo_usd 0.006) $(demo_usd 2.5 3)" "1.00 0.06 0.006 7.50" "dollars, two to six decimals"
eq "$(LC_ALL=fr_FR.UTF-8 demo_usd 0.02 3)" 0.06 "a decimal point whatever the locale"
for m in glm-5.3 deepseek/deepseek-chat Qwen/Qwen3-Coder llama3:8b; do ok demo_price_model_ok "$m"; done
for m in "m'1" 'a b' /m ''; do no demo_price_model_ok "$m"; done
# prices.yaml: YAML to a person, one line a price to awk; each line has a price, a link and a date
prices=hack/demo/prices.yaml
eq "$(yq 'length' "$prices")" "$(grep -c '^- {' "$prices")" "prices.yaml: one price a line"
while IFS=$'\t' read -r h m want src; do
  got=$(demo_price_lookup "$prices" "$h" "$m")
  eq "$got" "$want" "prices.yaml: awk and yq read $h $m alike"
  read -r pi pc po day <<<"$got"
  ok demo_price_valid "$pi"; ok demo_price_valid "$pc"; ok demo_price_valid "$po"; ok demo_price_model_ok "$m"
  [[ $day =~ ^20[0-9]{2}-[0-9]{2}-[0-9]{2}$ && $src == https://* ]] || { echo "FAIL: prices.yaml: $h $m has no date or no https source" >&2; fail=1; }
done < <(yq -r '.[] | [.host, .model, ([.input, .cacheRead, .output, .checked] | join(" ")), .source] | @tsv' "$prices")
cat >"$tmp/prices.yaml" <<'YAML'
# a comment
- {host: api.example.com, model: big-1, input: 1.40, cacheRead: 0.26, output: 4.40, checked: 2026-12-01, source: "https://example.com/p"}
- {host: api.example.com, model: big-1-mini, input: 0.10, cacheRead: 0.01, output: 0.50, checked: 2026-12-02, source: "https://example.com/p"}
YAML
pick() { demo_price_pick "$tmp/prices.yaml" "$@"; }
eq "$(pick api.example.com big-1 '')" "list 1.40 0.26 4.40 2026-12-01" "a listed price"
eq "$(pick api.example.com big-2 '')" ask "never a similar name's price"
eq "$(pick api.example.com big '')" ask "nor a prefix's"
eq "$(pick other.example.com big-1 '')" ask "nor another host's"
eq "$(pick api.example.com "m'1" '')" none "a name the factory cannot price is not asked about"
eq "$(MODEL_PRICE_INPUT=2 MODEL_PRICE_OUTPUT=6 pick api.example.com big-1 '')" "env 2 2 6 yours" "the environment wins; a cache read defaults to the input price"
eq "$(MODEL_PRICE_INPUT=2 MODEL_PRICE_OUTPUT=6 MODEL_PRICE_CACHE_READ=0.2 pick x big-1 '')" "env 2 0.2 6 yours" "a cache-read price"
no env MODEL_PRICE_INPUT=2 bash -c '. hack/demo/lib.sh; demo_price_pick /dev/null h m ""'
no env MODEL_PRICE_INPUT=0 MODEL_PRICE_OUTPUT=0 bash -c '. hack/demo/lib.sh; demo_price_pick /dev/null h m ""'
eq "$(pick api.example.com big-2 'api.example.com big-2 3 3 9 yours')" "saved 3 3 9 yours" "a price typed on an earlier run"
eq "$(pick api.example.com big-1 'api.example.com big-1 3 3 9 yours')" "saved 3 3 9 yours" "a typed price wins over the list"
eq "$(pick api.example.com big-1 'api.example.com big-1 1.40 0.26 4.40 2026-12-01')" "saved 1.40 0.26 4.40 2026-12-01" "an accepted price is not asked about again"
eq "$(pick api.example.com big-1 'api.example.com big-1 1.00 0.26 4.40 2026-11-01')" "list 1.40 0.26 4.40 2026-12-01" "until the list changes"
eq "$(pick api.example.com big-2 'api.example.com big-1 3 3 9 yours')" ask "a saved price is not another model's"
eq "$(pick api.example.com big-2 'api.example.com big-2 none')" none "no price, said on an earlier run"
eq "$(pick api.example.com big-1 'api.example.com big-1 none')" "list 1.40 0.26 4.40 2026-12-01" "until the list has one"
# the closing message about money
eq "$(demo_spending big-1 "1.4 0.26 4.4" 2026-12-01 1 '')" "  Spending:    capped at \$1.00 a run and \$3.00 a task
               (big-1 at \$1.40 in / \$4.40 out per million, checked 2026-12-01)" "the closing message, priced"
eq "$(demo_spending big-1 "1.4 1.4 4.4" yours 0.02 '')" "  Spending:    capped at \$0.02 a run and \$0.06 a task
               (big-1 at \$1.40 in / \$4.40 out per million, the price you gave)" "the closing message, your price"
eq "$(demo_spending big-2 "" "" 1 'no price for big-2')" "  Spending:    no dollar cap: no price for big-2
               (each run still stops at its token limit)" "the closing message, no price"
# up.sh's price step and closing message, taken from up.sh itself with their helpers stubbed: no cluster
upfn() { sed -n "/^$1() {/,/^}/p" hack/demo/up.sh; }
priced() { # DIR INTERACTIVE STDIN [VAR=VALUE...]: what the step decides, then the answer it kept in DIR
  local dir=$tmp/price-$1 tty=$2 in=$3; shift 3
  (
    unset MODEL_PRICE_INPUT MODEL_PRICE_OUTPUT MODEL_PRICE_CACHE_READ
    export MODEL_BASE_URL=https://api.example.com/v1 MODEL_NAME=big-1
    for a in "$@"; do export "${a?}"; done
    # shellcheck disable=SC2034 # read by the extracted functions
    DEMO_DIR=$dir PRICES=$tmp/prices.yaml DEMO_MAX_USD=1
    mkdir -p "$DEMO_DIR"
    # shellcheck disable=SC2329 # the extracted functions call them
    {
      step() { :; }
      took() { :; }
      die() { echo "die: $*"; exit 1; }
      interactive() { [[ $tty == 1 ]]; }
    }
    eval "$(upfn save_answer)"; eval "$(upfn price)"
    price <<<"$in" >/dev/null 2>&1
    echo "[$DEMO_PRICE] [$PRICE_CHECKED] [$NO_CAP_WHY] [$(demo_env_get DEMO_PRICE_SAVED "$DEMO_DIR/answers.env")]"
  )
}
eq "$(priced a 0 '')" "[1.40 0.26 4.40] [2026-12-01] [] [api.example.com big-1 1.40 0.26 4.40 2026-12-01]" "a listed price, without a terminal"
eq "$(priced b 0 '' MODEL_NAME=big-2)" "[] [] [no price for big-2] []" "no price and no terminal: tokens only, and asked next time"
eq "$(priced c 0 '' MODEL_NAME=big-2 MODEL_PRICE_INPUT=2 MODEL_PRICE_OUTPUT=6)" "[2 2 6] [yours] [] [api.example.com big-2 2 2 6 yours]" "a price from the environment is kept"
eq "$(priced c 0 '' MODEL_NAME=big-2)" "[2 2 6] [yours] [] [api.example.com big-2 2 2 6 yours]" "and used on the next run"
eq "$(priced d 1 '')" "[1.40 0.26 4.40] [2026-12-01] [] [api.example.com big-1 1.40 0.26 4.40 2026-12-01]" "Enter accepts the listed price"
eq "$(priced e 1 $'n\n3\n9\n')" "[3 3 9] [yours] [] [api.example.com big-1 3 3 9 yours]" "or type your own"
eq "$(priced f 1 '' MODEL_NAME=big-2)" "[] [] [no price for big-2] [api.example.com big-2 none]" "Enter alone: tokens only, and not asked again"
eq "$(priced g 1 $'2\n6\n0.2\n' MODEL_NAME=big-2)" "[2 0.2 6] [yours] [] [api.example.com big-2 2 0.2 6 yours]" "a typed price, with its cached input"
closing() { # DEMO_SHADOW DEMO_PRICE PRICE_CHECKED NO_CAP_WHY: the last message
  (
    # shellcheck disable=SC2034 # read by the extracted function
    DEMO_SHADOW=$1 DEMO_PRICE=$2 PRICE_CHECKED=$3 NO_CAP_WHY=$4 HAVE_GH=0 PORT=8080 T0=$SECONDS MODEL_NAME=big-1 DEMO_MAX_USD=1 DEMO_REPO=octocat/it
    eval "$(upfn next_step)"; next_step
  )
}
msg=$(closing true "1.40 0.26 4.40" 2026-12-01 '')
[[ $msg == *"capped at \$1.00 a run and \$3.00 a task"*"this type of change is in shadow, so you merge."*"issues/new?template=demo.yaml"* ]] || { echo "FAIL: the closing message, in shadow: $msg" >&2; fail=1; }
msg=$(closing false "" "" "no price for big-1")
[[ $msg == *"no dollar cap: no price for big-1"*"This type of change is live"* && $msg != *shadow* ]] || { echo "FAIL: the closing message, live: $msg" >&2; fail=1; }

# the values file renders, is 0600, leaks nothing odd, and the chart's config parses (plan B's Parse test)
openssl genrsa -out "$tmp/app.pem" 2048 2>/dev/null
export DEMO_ISSUER=https://kubernetes.default.svc.cluster.local
export DEMO_SLUG=maku-demo-it DEMO_REPO=octocat/it DEMO_LOGIN=octocat MODEL_BASE_URL=http://model.example.test/v1 \
  MODEL_NAME="m'1" MODEL_API_KEY=sk-test GITHUB_APP_ID=123 GITHUB_APP_KEY_FILE="$tmp/app.pem"
d='v0.0.0@sha256:0000'
export DEMO_TAG_BROKER=$d DEMO_TAG_RUN_CONTROLLER=$d DEMO_TAG_HARNESS=$d DEMO_TAG_BRIDGE=$d DEMO_TAG_FACTORY=$d DEMO_TAG_OPENCODE=$d
no env GITHUB_APP_KEY_FILE=/nonexistent bash -c '. hack/demo/lib.sh; demo_render_values /dev/null'
demo_render_values "$tmp/values.yaml"
yq -e '.maku.runController.images.opencode.tag == "v0.0.0@sha256:0000"' "$tmp/values.yaml" >/dev/null 2>&1 || { echo "FAIL: values: the OpenCode image" >&2; fail=1; }
eq "$(stat -c %a "$tmp/values.yaml" 2>/dev/null || stat -f %Lp "$tmp/values.yaml")" 600 "values file mode"
yq -e '.maku-factory.config.factoryLogin == "maku-demo-it[bot]" and .maku-factory.config.repositories[0].merge.mergerLogin == "maku-demo-it[bot]"' "$tmp/values.yaml" >/dev/null 2>&1 || { echo "FAIL: values: the bot logins" >&2; fail=1; }
yq -e '.maku-factory.config.repositories[0].name == "octocat/it" and .maku-factory.config.repositories[0].maintainers[0] == "octocat"' "$tmp/values.yaml" >/dev/null 2>&1 || { echo "FAIL: values: repository and maintainer" >&2; fail=1; }
yq -e '.maku-gateway.aliases.public.agent-default.model == "m'"'"'1" and (.demo.githubApp.privateKey | test("BEGIN"))' "$tmp/values.yaml" >/dev/null 2>&1 || { echo "FAIL: values: quoting and the key" >&2; fail=1; }
# step 7 R4: the runs reach the model through the gateway; MODEL_BASE_URL becomes its provider
yq -e '.maku-gateway.providers.demo.host == "model.example.test" and .maku-gateway.providers.demo.port == 80 and .maku-gateway.providers.demo.path == "/v1/chat/completions" and .maku-gateway.providers.demo.tls == false and (.demo.model | keys | join(",")) == "apiKey"' "$tmp/values.yaml" >/dev/null 2>&1 || { echo "FAIL: values: the gateway's provider from MODEL_BASE_URL" >&2; fail=1; }
eq "$(demo_provider https://api.example.com:8443/v1/ | paste -sd' ')" "api.example.com 8443 /v1/chat/completions true" "provider from an https base with a port"
eq "$(demo_provider https://api.example.com | paste -sd' ')" "api.example.com 443 /chat/completions true" "provider from a bare https base"
no demo_provider ftp://x
no env DEMO_ISSUER= bash -c '. hack/demo/lib.sh; demo_render_values /dev/null'
yq -e '.maku-factory.config.repositories[0].classes.docs-links.shadow == true' "$tmp/values.yaml" >/dev/null 2>&1 || { echo "FAIL: values: shadow by default" >&2; fail=1; }
yq -e '.maku-factory.config.repositories[0].merge.approveToMerge == true' "$tmp/values.yaml" >/dev/null 2>&1 || { echo "FAIL: values: approve-to-merge on" >&2; fail=1; }
DEMO_SHADOW=false demo_render_values "$tmp/live.yaml"
yq -e '.maku-factory.config.repositories[0].classes.docs-links.shadow == false and .maku-factory.config.repositories[0].classes.revert.shadow == true' "$tmp/live.yaml" >/dev/null 2>&1 || { echo "FAIL: values: DEMO_SHADOW=false" >&2; fail=1; }
demo_render_values "$tmp/ci.yaml" 'Terraform CI 🛃' 15368
eq "$(yq '.maku-factory.config.repositories[0].merge.requiredChecks[0]' "$tmp/ci.yaml")" 'Terraform CI 🛃' "values: requiredChecks names the configured check"
eq "$(yq '.maku-factory.config.repositories[0].merge.verifyChecks[0]' "$tmp/ci.yaml")" 'Terraform CI 🛃' "values: verifyChecks names the configured check"
eq "$(yq '.maku-factory.config.repositories[0].merge.leakScanCheck' "$tmp/ci.yaml")" 'Terraform CI 🛃' "values: leakScanCheck names the configured check"
eq "$(yq '.maku-factory.config.repositories[0].merge.requiredChecks[0]' "$tmp/values.yaml")" ci "values: default check is ci"
no demo_render_values "$tmp/bad.yaml" ci 'abc'
# the renderer's repositories[0] entry is the example's, key for key (apart from what the reader sets)
norm() { yq -o=json -I0 'del(.name, .maintainers, .merge.mergerLogin) | sort_keys(..)' - ; }
[[ "$(yq '.maku-factory.config.repositories[0]' "$tmp/values.yaml" | norm)" == "$(yq '.maku-factory.config.repositories[0]' charts/agent-factory/values-mine.example.yaml | norm)" ]] || { echo "FAIL: the rendered repositories[0] drifted from values-mine.example.yaml" >&2; fail=1; }
# DEMO_SKILL_SCAN=1: the factory's config carries the scan, pinned like the other images, on NetworkPolicy
no env DEMO_SKILL_SCAN=1 DEMO_TAG_SKILLSPECTOR= bash -c '. hack/demo/lib.sh; demo_render_values /dev/null'
ss="v0.0.0@sha256:$(printf '%064d' 0)"
DEMO_SKILL_SCAN=1 DEMO_TAG_SKILLSPECTOR=$ss demo_render_values "$tmp/scan.yaml"
yq -e '.maku-factory.config.skillScan.enabled == true and .maku-factory.config.skillScan.image == "ghcr.io/smana/maku-skillspector:'"$ss"'" and .maku-factory.config.skillScan.isolation == "networkpolicy"' "$tmp/scan.yaml" >/dev/null 2>&1 || { echo "FAIL: values: DEMO_SKILL_SCAN=1 renders the scan" >&2; fail=1; }
yq -e '.maku-factory.config | has("skillScan") | not' "$tmp/values.yaml" >/dev/null 2>&1 || { echo "FAIL: values: no scan by default" >&2; fail=1; }
# Find more by default (trial 4 T4-5): the broker's recommender block, its gateway route, the gateway's client
yq -e '.maku.broker.modelGateway.service == "model-gateway" and .maku.broker.factoryApp.publicEgress == true and (.maku.broker.human.skillRecommendations | (tag == "!!map" and length == 0)) and .maku-gateway.clients.recommender.enabled == true and .maku-gateway.clients.recommender.provider == "demo" and .maku-gateway.clients.recommender.model == "m'"'"'1"' "$tmp/values.yaml" >/dev/null 2>&1 || { echo "FAIL: values: Find more on by default" >&2; fail=1; }
helm dependency build charts/agent-factory >/dev/null
if out="$(helm template af charts/agent-factory -n maku -f charts/agent-factory/values-demo.yaml -f "$tmp/scan.yaml")"; then
  grep -qx maku-skill-scan-deny <<<"$(yq ea 'select(.kind == "NetworkPolicy" and .metadata.name == "maku-skill-scan-deny") | .metadata.name' - <<<"$out")" || { echo "FAIL: the scan's NetworkPolicy is not rendered" >&2; fail=1; }
  yq ea 'select(.kind == "ConfigMap" and .metadata.name == "agent-factory-config") | .data."config.yaml"' - <<<"$out" >"$tmp/scan-config.yaml"
  CHART_DEMO_FACTORY_CONFIG="$tmp/scan-config.yaml" go test -count=1 -run TestRenderedDemoChartConfigParses ./internal/factory/config >"$tmp/scan-parse.log" 2>&1 || { echo "FAIL: the scan config does not parse:" >&2; cat "$tmp/scan-parse.log" >&2; fail=1; }
else
  echo "FAIL: the scan values do not render with the chart" >&2; fail=1
fi
if out="$(helm template af charts/agent-factory -n maku -f charts/agent-factory/values-demo.yaml -f "$tmp/values.yaml")"; then
  yq ea 'select(.kind == "ConfigMap" and .metadata.name == "agent-factory-config") | .data."config.yaml"' - <<<"$out" >"$tmp/factory-config.yaml"
  eq "$(yq '.repositories[0].name' "$tmp/factory-config.yaml")" octocat/it "rendered chart config names the repository"
  yq ea -e 'select(.kind == "Deployment" and .metadata.name == "room-broker") | .spec.template.spec | ((.volumes[] | select(.name == "factory-app") | .secret.secretName == "agent-factory-github") and (.containers[0].env[] | select(.name == "ROOMS_VISIBILITY_GITHUB_APP_DIR") | .value == "/etc/room-broker/factory-app") and (.containers[0].env | map(select(.name == "ROOMS_GITHUB_APP_DIR")) | length == 0))' - <<<"$out" >/dev/null 2>&1 || { echo "FAIL: the demo's broker does not mount the factory App for Find more" >&2; fail=1; }
  yq ea 'select(.kind == "ConfigMap" and .metadata.name == "room-broker-config") | .data."config.yaml"' - <<<"$out" | yq -e '.human.mode == "local" and (.human.skillRecommendations.url | test("/clients/recommender/v1$"))' - >/dev/null 2>&1 || { echo "FAIL: the demo's broker config has no Find more" >&2; fail=1; }
  CHART_DEMO_FACTORY_CONFIG="$tmp/factory-config.yaml" go test -count=1 -run TestRenderedDemoChartConfigParses ./internal/factory/config >"$tmp/parse.log" 2>&1 || { echo "FAIL: the rendered config does not parse:" >&2; cat "$tmp/parse.log" >&2; fail=1; }
else
  echo "FAIL: the values file does not render with the chart" >&2; fail=1
fi

# the dollar cap: one price in three places (the meter, the gateway's catalog through the umbrella, the
# harness's own counter), a cap on every tier, and a config the factory loads
no env MODEL_NAME=m1 DEMO_PRICE="1 1" bash -c '. hack/demo/lib.sh; demo_render_values /dev/null'
no env MODEL_NAME=m1 DEMO_PRICE="1 1 2" DEMO_MAX_USD=0 bash -c '. hack/demo/lib.sh; demo_render_values /dev/null'
no env DEMO_PRICE="1 1 2" bash -c '. hack/demo/lib.sh; demo_render_values /dev/null' # the test's MODEL_NAME, m'1, keys no price
yq -e '(.maku-factory.config | has("meter") | not) and (.maku-factory.config | has("tiers") | not) and (.maku.runController | has("model") | not)' "$tmp/values.yaml" >/dev/null 2>&1 || { echo "FAIL: values: no price, yet a cap in dollars" >&2; fail=1; }
MODEL_NAME=Qwen/Qwen3-Coder DEMO_PRICE="1.40 0.26 4.40" DEMO_MAX_USD=0.02 demo_render_values "$tmp/usd.yaml"
eq "$(yq -o=json -I0 '.maku-factory.config.meter.prices' "$tmp/usd.yaml")" '{"Qwen/Qwen3-Coder":{"input":1.40,"cacheRead":0.26,"output":4.40}}' "values: the served model's price"
eq "$(yq -o=json -I0 '.maku-factory.config.tiers' "$tmp/usd.yaml")" '{"light":{"runUSD":0.02,"taskUSD":0.06},"standard":{"runUSD":0.02,"taskUSD":0.06},"frontier":{"runUSD":0.02,"taskUSD":0.06}}' "values: every tier's cap"
eq "$(yq -o=json -I0 '.maku.runController.model.gateway.prices' "$tmp/usd.yaml")" '{"agent-default":{"input":"1.40","cacheRead":"0.26","output":"4.40"},"tier-light":{"input":"1.40","cacheRead":"0.26","output":"4.40"}}' "values: the harness's rates, as strings"
yq -e '.maku.runController.image.tag == "v0.0.0@sha256:0000"' "$tmp/usd.yaml" >/dev/null 2>&1 || { echo "FAIL: values: a price drops the run-controller's image" >&2; fail=1; }
if out="$(helm template af charts/agent-factory -n maku -f charts/agent-factory/values-demo.yaml -f "$tmp/usd.yaml")"; then
  yq ea 'select(.kind == "ConfigMap" and .metadata.name == "agent-factory-config") | .data."config.yaml"' - <<<"$out" >"$tmp/usd-config.yaml"
  yq -e '.tiers.standard.runUSD == 0.02 and .tiers.standard.runTokens == 1500000 and (.meter.url | test("^http://demo-metrics\\.maku\\.svc\\.")) and .meter.prices."Qwen/Qwen3-Coder".output == 4.4' "$tmp/usd-config.yaml" >/dev/null 2>&1 || { echo "FAIL: the rendered factory config lacks the cap, its tokens, the meter or the price" >&2; fail=1; }
  CHART_DEMO_FACTORY_CONFIG="$tmp/usd-config.yaml" go test -count=1 -run TestRenderedDemoChartConfigParses ./internal/factory/config >"$tmp/usd-parse.log" 2>&1 || { echo "FAIL: the priced config does not parse:" >&2; cat "$tmp/usd-parse.log" >&2; fail=1; }
  eq "$(yq ea 'select(.kind == "ConfigMap" and .metadata.name == "model-gateway-model-catalog") | .data."catalog.json" | from_yaml | .providers.demo.models | keys | join(",")' - <<<"$out")" Qwen/Qwen3-Coder "the gateway's catalog takes the same price"
  eq "$(yq ea 'select(.kind == "ConfigMap" and .metadata.name == "run-controller-config") | .data."config.yaml" | from_yaml | .model.gateway.prices.agent-default.output' - <<<"$out")" 4.40 "the run-controller hands the harness the same price"
  ok yq ea -e 'select(.kind == "Deployment" and .metadata.name == "demo-metrics")' - <<<"$out" >/dev/null
else
  echo "FAIL: the priced values do not render with the chart" >&2; fail=1
fi
ok demo_chart_meters charts/agent-factory
no demo_chart_meters "$tmp"

[[ $fail == 0 ]] || exit 1
echo "demo lib tests passed"
