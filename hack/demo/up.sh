#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
#
# task demo: the Agent Factory on a laptop, in one command. A kind or k3d cluster, a GitHub App, your
# repository from the template, the umbrella chart with values-demo.yaml, and the room page.
# Resumes where it stopped (.demo/state), prints the time per step, never prints a key.
#
# Environment, then .env, for every variable below; the six asked ones (MODEL_BASE_URL, MODEL_NAME,
# MODEL_API_KEY, DEMO_REPO, DEMO_LOGIN, DEMO_SLUG) then fall back to the answers of an earlier run, else ask:
#   MODEL_BASE_URL MODEL_NAME MODEL_API_KEY   an OpenAI-compatible model
#   DEMO_MAX_USD=1                            what one run may spend, in dollars; a task gets three times that
#   MODEL_PRICE_INPUT MODEL_PRICE_OUTPUT      the model's price in dollars per million tokens, and MODEL_PRICE_CACHE_READ
#                                             (default: the input price); else hack/demo/prices.yaml, else asked, else no
#                                             dollar cap: the runs keep their token limits. Kept for this host and model
#   DEMO_REPO=owner/name                      your repository (public); created from Smana/maku-demo
#   GITHUB_APP_ID GITHUB_APP_KEY_FILE         an existing App (with DEMO_SLUG): skips the browser
#   CLUSTER=k3d|kind|current                  default k3d if installed, else kind
#   MAKU_VERSION                              the images' tag; default: this checkout's tag, else the latest release
#                                             (pulling matching OCI charts when local charts changed since that release).
#                                             Set to a PR pre-release tag (vX.Y.Z-prN.<sha8>) to test local chart edits.
#   DEMO_LIVE=1                               turn the docs-links class live (Q13); kept for the next run, DEMO_LIVE=0 undoes it
#   DEMO_CI_CHECK=ci DEMO_CI_APP_ID=15368     the CI check the merge gate requires, and the id of the GitHub App that
#                                             reports it (defaults: the template's GitHub Actions `ci`); set both for a
#                                             repository whose workflow reports another name
#   DEMO_SKILL_SCAN=1                         the skill scan (trial 4): the maku-skillspector image pinned like the
#                                             others, NetworkPolicy isolation, and maku/skill-scan from the demo's App
#                                             required by the ruleset; DEMO_SKILL_SCAN=0 undoes it
#   DEMO_VALUES_EXTRA=FILE                    a values file applied last (trial settings such as trustedSources);
#                                             absolute or relative to this checkout; DEMO_VALUES_EXTRA=none drops it
#   DEMO_NO_GH=1                              never use gh, never write to GitHub
#   DEMO_LOGIN                                the GitHub login allowed to file work
# Find more (the Skills tab's model pass) is on: the recommender through the model gateway, the factory
# App mounted in the broker. A re-run takes a stale kubectl-client-side-apply field manager off the
# factory's ConfigMap, and restarts the factory or the broker when the upgrade changed its config but
# did not roll it.
# .demo/answers.env (0600) keeps your answers, the model key included, and the four DEMO_CI_CHECK,
# DEMO_CI_APP_ID, DEMO_SKILL_SCAN and DEMO_VALUES_EXTRA settings, so a re-run does not ask again;
# task demo:down removes it. .demo/values.yaml (0600) holds the model key and the App key too.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/../.."
ROOT="$PWD"
# shellcheck source=hack/quickstart/versions.env
. hack/quickstart/versions.env
# shellcheck source=hack/demo/lib.sh
. hack/demo/lib.sh
demo_env_load "$ROOT/.env" MODEL_BASE_URL MODEL_NAME MODEL_API_KEY DEMO_REPO DEMO_LOGIN DEMO_SLUG \
  GITHUB_APP_ID GITHUB_APP_KEY_FILE CLUSTER MAKU_VERSION DEMO_LIVE DEMO_NO_GH DEMO_CONFIRM_CONTEXT \
  K3S_IMAGE KIND_NODE_IMAGE DEMO_CI_CHECK DEMO_CI_APP_ID DEMO_SKILL_SCAN DEMO_VALUES_EXTRA \
  DEMO_MAX_USD MODEL_PRICE_INPUT MODEL_PRICE_CACHE_READ MODEL_PRICE_OUTPUT

DEMO_DIR="$ROOT/.demo"
# The settings an earlier run kept: the environment and .env still win.
demo_env_load "$DEMO_DIR/answers.env" DEMO_CI_CHECK DEMO_CI_APP_ID DEMO_SKILL_SCAN DEMO_VALUES_EXTRA
DEMO_CI_CHECK="${DEMO_CI_CHECK:-ci}"
DEMO_CI_APP_ID="${DEMO_CI_APP_ID:-15368}"
DEMO_SKILL_SCAN="${DEMO_SKILL_SCAN:-0}"
DEMO_VALUES_EXTRA="${DEMO_VALUES_EXTRA:-none}"
demo_ci_app_id_valid "$DEMO_CI_APP_ID" || { echo "DEMO_CI_APP_ID must be digits only (a GitHub App id), not '$DEMO_CI_APP_ID'" >&2; exit 1; }
[[ $DEMO_SKILL_SCAN == 0 || $DEMO_SKILL_SCAN == 1 ]] || { echo "DEMO_SKILL_SCAN is 0 or 1, not '$DEMO_SKILL_SCAN'" >&2; exit 1; }
[[ $DEMO_VALUES_EXTRA == none || -r $DEMO_VALUES_EXTRA ]] || { echo "DEMO_VALUES_EXTRA '$DEMO_VALUES_EXTRA' is not readable (none drops it)" >&2; exit 1; }
DEMO_MAX_USD="${DEMO_MAX_USD:-1}"
demo_max_usd_valid "$DEMO_MAX_USD" || { echo "DEMO_MAX_USD is what one run may spend, in dollars above 0, such as 1 or 0.02, not '$DEMO_MAX_USD'" >&2; exit 1; }
export DEMO_SKILL_SCAN DEMO_MAX_USD
PRICES=hack/demo/prices.yaml
NS=maku
NAME=maku-demo
K3S_IMAGE="${K3S_IMAGE:-rancher/k3s:v1.35.0-k3s1}"
TEMPLATE=Smana/maku-demo
PORT=8080
umask 077
mkdir -p "$DEMO_DIR"
chmod 700 "$DEMO_DIR"

KCTX=''
# kc ARGS: kubectl against the confirmed context when CLUSTER=current (never the default's drift).
kc() { if [[ -n $KCTX ]]; then kubectl --context "$KCTX" "$@"; else kubectl "$@"; fi; }
hl() { if [[ -n $KCTX ]]; then helm --kube-context "$KCTX" "$@"; else helm "$@"; fi; }
die() { echo "FAIL: $*" >&2; exit 1; }
warn() { echo "WARN: $*" >&2; }
interactive() { [[ -t 0 ]]; }
step() { printf '\n==> %s\n' "$1"; STEP_START=$SECONDS; }
took() { printf '    done in %ds\n' $((SECONDS - STEP_START)); }

# save_answer VAR: keep an answer for the next run (.demo/answers.env, 0600).
save_answer() {
  local f="$DEMO_DIR/answers.env" v=${!1}
  { grep -v "^$1=" "$f" 2>/dev/null || true; printf '%s=%s\n' "$1" "$v"; } >"$f.tmp"
  mv "$f.tmp" "$f"
}
# resolve VAR PROMPT [secret]: the environment, .env, the last run's answer, else ask.
resolve() {
  local var=$1 v=${!1:-}
  [[ -n $v ]] || v=$(demo_env_get "$var" "$ROOT/.env")
  [[ -n $v ]] || v=$(demo_env_get "$var" "$DEMO_DIR/answers.env")
  if [[ -z $v ]]; then
    interactive || die "$var is not set: export it, put it in .env, or run in a terminal to be asked"
    if [[ ${3:-} == secret ]]; then read -rsp "$2: " v; echo; else read -rp "$2: " v; fi
  fi
  [[ -n $v ]] || die "$var is required"
  printf -v "$var" %s "$v"
  save_answer "$var"
}
for _s in DEMO_CI_CHECK DEMO_CI_APP_ID DEMO_SKILL_SCAN DEMO_VALUES_EXTRA; do save_answer "$_s"; done

# ---------------------------------------------------------------------------------------------
preflight() {
  step "preflight"
  case "$(uname -s)" in
  Linux | Darwin) ;;
  *) die "Linux or macOS only" ;;
  esac
  for t in docker helm kubectl curl jq; do command -v "$t" >/dev/null || die "$t is not installed"; done
  docker info >/dev/null 2>&1 || die "the Docker daemon is not reachable"
  docker buildx version >/dev/null 2>&1 || die "docker buildx is not installed (it resolves the images' digests)"
  MAKU_VERSION=${MAKU_VERSION:-}
  local explicit_ver=$MAKU_VERSION saved_ver exact_tag latest_tag dirty=1 api_latest='' resolved
  saved_ver=$(demo_env_get MAKU_VERSION "$DEMO_DIR/answers.env")
  exact_tag=$(git describe --tags --exact-match --match 'v[0-9]*.[0-9]*.[0-9]*' 2>/dev/null || true)
  latest_tag=$(git describe --tags --abbrev=0 --match 'v[0-9]*.[0-9]*.[0-9]*' 2>/dev/null || true)
  if [[ -n $exact_tag ]]; then
    if demo_charts_dirty "$exact_tag" "$ROOT"; then dirty=1; else dirty=0; fi
  elif [[ -n $latest_tag ]]; then
    if demo_charts_dirty "$latest_tag" "$ROOT"; then dirty=1; else dirty=0; fi
  fi
  if [[ -z $explicit_ver && -z $exact_tag && -z $saved_ver && -z $latest_tag ]]; then
    api_latest=$(demo_latest_release)
  fi
  resolved=$(demo_resolve_version "$explicit_ver" "$saved_ver" "$exact_tag" "$latest_tag" "$dirty" "$api_latest") || exit 1
  MAKU_VERSION=${resolved%% *}
  CHART_SOURCE=${resolved#* }
  save_answer MAKU_VERSION
  if [[ $CHART_SOURCE == oci ]]; then
    echo "    maku $MAKU_VERSION (published OCI charts; set MAKU_VERSION=<prerelease> to test local chart edits)"
  else
    echo "    maku $MAKU_VERSION"
  fi
  local have_k3d=0 have_kind=0
  command -v k3d >/dev/null && have_k3d=1
  command -v kind >/dev/null && have_kind=1
  if [[ -f $DEMO_DIR/cluster ]]; then CLUSTER_KIND=$(<"$DEMO_DIR/cluster")
  else CLUSTER_KIND=$(demo_pick_cluster "${CLUSTER:-}" "$have_k3d" "$have_kind") || exit 1; fi
  HAVE_GH=0
  if [[ -z ${DEMO_NO_GH:-} ]] && command -v gh >/dev/null && gh auth status >/dev/null 2>&1; then HAVE_GH=1; fi
  echo "    cluster: $CLUSTER_KIND; gh: $([[ $HAVE_GH == 1 ]] && echo logged in || echo "not used (you will be told what to do by hand)")"
  took
}

# ---------------------------------------------------------------------------------------------
model() {
  step "model"
  resolve MODEL_BASE_URL "Model base URL (OpenAI-compatible, e.g. https://api.example.com/v1)"
  resolve MODEL_NAME "Model name"
  resolve MODEL_API_KEY "Model API key (not echoed)" secret
  demo_state_mark "$DEMO_DIR" model
  took
}

# price: what the model costs, for the runs' cap in dollars. Sets DEMO_PRICE ("INPUT CACHE_READ OUTPUT";
# empty: no dollar cap), PRICE_CHECKED (the day it was read, or "yours") and NO_CAP_WHY. An unknown price
# never stops the demo: the runs keep their token limits, and the closing message says so.
price() {
  step "price"
  local host='' picked from in cache out a p
  DEMO_PRICE='' PRICE_CHECKED='' NO_CAP_WHY=''
  read -r host < <(demo_provider "$MODEL_BASE_URL") || die "MODEL_BASE_URL is not an http(s) URL"
  picked=$(demo_price_pick "$PRICES" "$host" "$MODEL_NAME" "$(demo_env_get DEMO_PRICE_SAVED "$DEMO_DIR/answers.env")") || exit 1
  read -r from in cache out PRICE_CHECKED <<<"$picked"
  if [[ $from == list ]]; then
    echo "    $MODEL_NAME on $host: \$$in in, \$$cache cached, \$$out out per million tokens ($PRICES, checked $PRICE_CHECKED)"
    if interactive; then
      read -rp "    Press Enter to use it, or type n to give your own: " a
      [[ -z $a ]] || from=ask
    fi
  fi
  if [[ $from == ask ]] && interactive; then
    echo "    What does $MODEL_NAME cost, in dollars per million tokens? It sets the runs' cap in dollars."
    read -rp "    Input price (Enter alone: no dollar cap, the token limits only): " in
    if [[ -z $in ]]; then
      from=none
      DEMO_PRICE_SAVED="$host $MODEL_NAME none"
      save_answer DEMO_PRICE_SAVED
    else
      read -rp "    Output price: " out
      read -rp "    Cached input price (Enter: the input price): " cache
      cache=${cache:-$in}
      for p in "$in" "$cache" "$out"; do
        demo_price_valid "$p" || die "'$p' is not a price in dollars per million tokens, such as 0.27: run task demo again"
      done
      from=typed PRICE_CHECKED=yours
    fi
  fi
  case $from in
  none | ask)
    PRICE_CHECKED='' NO_CAP_WHY="no price for $MODEL_NAME"
    echo "    $NO_CAP_WHY: the runs are capped in tokens, not in dollars (MODEL_PRICE_INPUT and MODEL_PRICE_OUTPUT set one)" ;;
  *)
    DEMO_PRICE="$in $cache $out"
    # shellcheck disable=SC2034 # save_answer reads it by name
    DEMO_PRICE_SAVED="$host $MODEL_NAME $DEMO_PRICE $PRICE_CHECKED"
    save_answer DEMO_PRICE_SAVED
    echo "    a run stops at \$$(demo_usd "$DEMO_MAX_USD"), a task at \$$(demo_usd "$DEMO_MAX_USD" 3) (DEMO_MAX_USD)" ;;
  esac
  took
}

# maku_demo_app ARGS: `maku demo app` from the release's maku (fetched into .demo/bin, checksum-verified)
# when it has the command, else go run ./cmd/maku if go is on PATH, else die naming the ways out.
maku_demo_app() {
  local bin="$DEMO_DIR/bin/maku" bin_ok=0 go_ok=0
  if [[ $(cat "$DEMO_DIR/bin/maku.version" 2>/dev/null || true) != "$MAKU_VERSION" || ! -x $bin ]]; then
    rm -f "$bin"
    if demo_fetch_maku "$MAKU_VERSION" "$bin"; then printf '%s' "$MAKU_VERSION" >"$DEMO_DIR/bin/maku.version"; fi
  fi
  if demo_app_probe "$bin"; then bin_ok=1; fi
  command -v go >/dev/null && [[ -d cmd/maku ]] && go_ok=1
  case $(demo_maku_choice "$bin_ok" "$go_ok") in
  bin) "$bin" demo app "$@" ;;
  go) go run ./cmd/maku demo app "$@" ;;
  *) exit 1 ;;
  esac
}

github_app() {
  step "GitHub App"
  local app="$DEMO_DIR/app"
  APP_FROM_FLOW=0
  if [[ -n ${GITHUB_APP_ID:-} && -n ${GITHUB_APP_KEY_FILE:-} ]]; then
    [[ -r $GITHUB_APP_KEY_FILE ]] || die "GITHUB_APP_KEY_FILE is not readable"
    resolve DEMO_SLUG "The App's slug (its name in the URL github.com/apps/<slug>)"
    demo_login_valid "$DEMO_SLUG" || die "DEMO_SLUG must be an App slug (letters, digits, dashes), not '$DEMO_SLUG'"
    if ! demo_state_done "$DEMO_DIR" app || [[ $(cat "$app/app_id" 2>/dev/null) != "$GITHUB_APP_ID" ]]; then
      if [[ -s $app/slug ]]; then
        echo "    replacing the App from an earlier run; delete the old one on GitHub: https://github.com/settings/apps/$(<"$app/slug")/advanced"
      fi
      rm -rf "$app"; mkdir -p "$app"
      printf '%s' "$GITHUB_APP_ID" >"$app/app_id"
      printf '%s' "$DEMO_SLUG" >"$app/slug"
      install -m 600 "$GITHUB_APP_KEY_FILE" "$app/private_key"
    fi
    echo "    using the App $GITHUB_APP_ID from the environment (slug $DEMO_SLUG)"
  elif [[ -s $app/html_url && -s $app/app_id && -s $app/private_key && -s $app/slug ]]; then
    echo "    the App from the earlier run: $(cat "$app/html_url")"
    APP_FROM_FLOW=1
  else
    if [[ -d $app ]]; then
      echo "    a previous run left a half-made App: a NEW App will be created."
      [[ ! -s $app/slug ]] || echo "    Delete the old one on GitHub: https://github.com/settings/apps/$(cat "$app/slug")/advanced"
      [[ -s $app/slug ]] || echo "    Delete it on GitHub: https://github.com/settings/apps"
    fi
    rm -rf "$app"
    interactive || die "no GITHUB_APP_ID and GITHUB_APP_KEY_FILE, and no terminal for the browser flow"
    maku_demo_app --dir "$app"
    [[ -s $app/html_url ]] || die "the App was not created ($app/html_url is missing)"
    APP_FROM_FLOW=1
  fi
  DEMO_SLUG=$(<"$app/slug")
  GITHUB_APP_ID=$(<"$app/app_id")
  GITHUB_APP_KEY_FILE="$app/private_key"
  export GITHUB_APP_ID GITHUB_APP_KEY_FILE DEMO_SLUG
  demo_state_mark "$DEMO_DIR" app
  took
}

# ---------------------------------------------------------------------------------------------
repo_private() { # prints true/false/empty (on a 404, gh api prints the error body to stdout despite --jq)
  local v
  if [[ $HAVE_GH == 1 ]]; then v=$(gh api "repos/$DEMO_REPO" --jq .private 2>/dev/null || true)
  else v=$(demo_gh_curl "https://api.github.com/repos/$DEMO_REPO" 2>/dev/null | sed -n -E 's/.*"private": *(true|false).*/\1/p' | head -1 || true); fi
  demo_bool "$v"
}

seed_github() {
  local open i title body
  local labels=(factory/ready class:docs-links documentation)
  local existing
  existing=$(gh label list -R "$DEMO_REPO" -L 200 --json name --jq '.[].name' 2>/dev/null || gh label list -R "$DEMO_REPO" -L 200 | cut -f1)
  for l in "${labels[@]}"; do
    grep -qxF "$l" <<<"$existing" || gh label create "$l" -R "$DEMO_REPO" >/dev/null 2>&1 || warn "could not create the label $l"
  done
  open=$(gh issue list -R "$DEMO_REPO" --state open --limit 1) || { warn "could not list the issues of $DEMO_REPO: none seeded"; open=skip; }
  if [[ $open == skip ]]; then :
  elif [[ -z $open ]]; then
    local f="$ROOT/examples/demo-repo/ISSUES.md"
    for ((i = 1; i <= $(demo_issue_count "$f"); i++)); do
      title=$(demo_issue_field "$f" "$i" title)
      body=$(demo_issue_field "$f" "$i" body)
      local args=()
      while IFS= read -r l; do args+=(-l "$l"); done < <(demo_issue_field "$f" "$i" labels)
      gh issue create -R "$DEMO_REPO" -t "$title" -b "$body" ${args[@]+"${args[@]}"} >/dev/null || warn "could not create the issue '$title'"
    done
    echo "    seeded the issues from the template"
  else
    echo "    the repository has open issues: none seeded"
  fi
  local rs rs_id scan_id='' checks="the check $DEMO_CI_CHECK (app $DEMO_CI_APP_ID)"
  if demo_skill_scan_on; then scan_id=$GITHUB_APP_ID; checks+=" and maku/skill-scan (app $scan_id)"; fi
  rs=$(demo_ruleset_json "$DEMO_CI_CHECK" "$DEMO_CI_APP_ID" "$scan_id") || die "could not render the ruleset"
  rs_id=$(gh api "repos/$DEMO_REPO/rulesets" --jq '.[] | select(.name == "maku-demo") | .id' 2>/dev/null | head -1 || true)
  if [[ $rs_id =~ ^[0-9]+$ ]]; then
    # The demo made it: keep it to what this run renders (a changed check, the scan turned on or off).
    if gh api -X PUT "repos/$DEMO_REPO/rulesets/$rs_id" --input - <<<"$rs" >/dev/null 2>&1; then
      echo "    updated the ruleset maku-demo: pull requests and $checks"
    else
      warn "could not update the ruleset maku-demo (admin rights needed): make it require pull requests and $checks by hand"
    fi
  elif gh api -X POST "repos/$DEMO_REPO/rulesets" --input - <<<"$rs" >/dev/null 2>&1; then
    echo "    added the ruleset maku-demo: pull requests and $checks"
  else
    warn "could not add the ruleset (admin rights needed): require pull requests and $checks (set DEMO_CI_CHECK and DEMO_CI_APP_ID to change the CI check) on the default branch by hand"
  fi
}

repository() {
  step "repository"
  resolve DEMO_REPO "Your repository, owner/name (public; created from $TEMPLATE if absent)"
  demo_repo_valid "$DEMO_REPO" || die "DEMO_REPO must be owner/name, not '$DEMO_REPO'"
  local priv
  priv=$(repo_private)
  if [[ -z $priv ]]; then
    if [[ $HAVE_GH == 1 ]]; then
      echo "    creating $DEMO_REPO from $TEMPLATE"
      gh repo create "$DEMO_REPO" --public --template "$TEMPLATE" >/dev/null || die "could not create $DEMO_REPO"
      sleep 3
    else
      echo "    $DEMO_REPO does not exist (or gh is not in use). Create it from the template:"
      echo "      https://github.com/$TEMPLATE/generate   (owner and name as above, Public)"
      interactive || die "$DEMO_REPO does not exist"
      read -rp "    Press Enter once it exists: " _
    fi
    priv=$(repo_private)
  fi
  demo_public_only "${priv:-}" || exit 1
  if [[ -z ${DEMO_LOGIN:-} && $HAVE_GH == 1 ]]; then DEMO_LOGIN=$(gh api user --jq .login 2>/dev/null || true); fi
  resolve DEMO_LOGIN "Your GitHub login (who may file work for the factory)"
  demo_login_valid "$DEMO_LOGIN" || die "DEMO_LOGIN must be a GitHub login, not '$DEMO_LOGIN'"
  if [[ $HAVE_GH == 1 ]] && ! gh api "repos/$DEMO_REPO/contents/.github/maku.yaml" >/dev/null 2>&1 &&
    ! gh api "repos/$DEMO_REPO/contents/.github/agent-factory.yaml" >/dev/null 2>&1; then # its name until v0.80
    warn "$DEMO_REPO has no .github/maku.yaml (it is not from the template): the factory will ignore it."
    warn "add that file on the default branch, containing exactly:  factory: demo"
  fi
  local admin=false
  [[ $HAVE_GH != 1 ]] || admin=$(gh api "repos/$DEMO_REPO" --jq .permissions.admin 2>/dev/null || echo false)
  if [[ $admin == true ]]; then seed_github
  else
    [[ $HAVE_GH != 1 ]] || echo "    gh is logged in but has no admin rights on $DEMO_REPO."
    cat <<MSG
    By hand on https://github.com/$DEMO_REPO:
      - create the labels factory/ready, class:docs-links and documentation
      - add .github/maku.yaml containing exactly  factory: demo  (the factory only works on a
        repository that names it; the template already has it)
      - open the issues of examples/demo-repo/ISSUES.md if the repository has none
      - add a ruleset on the default branch: require pull requests and the status check "$DEMO_CI_CHECK"
        from GitHub App $DEMO_CI_APP_ID, set with DEMO_CI_CHECK and DEMO_CI_APP_ID (never maku/merge-gate)$(
  ! demo_skill_scan_on || printf '\n        and, with DEMO_SKILL_SCAN=1, the status check "maku/skill-scan" from GitHub App %s' "$GITHUB_APP_ID")
MSG
  fi
  if [[ $APP_FROM_FLOW == 1 ]]; then
    echo "    Install the App on $DEMO_REPO: $(cat "$DEMO_DIR/app/html_url")/installations/new"
    if interactive && ! demo_state_done "$DEMO_DIR" repository; then read -rp "    Press Enter once it is installed: " _; fi
  else
    echo "    Make sure the App is installed on $DEMO_REPO (without it the factory cannot find its installation)."
  fi
  demo_state_mark "$DEMO_DIR" repository
  took
}

# ---------------------------------------------------------------------------------------------
cluster() {
  step "cluster"
  case $CLUSTER_KIND in
  current)
    local ctx stored=''
    ctx=$(kubectl config current-context) || die "no current kubectl context"
    [[ ! -s $DEMO_DIR/context ]] || stored=$(<"$DEMO_DIR/context")
    if ! demo_context_ok "$stored" "$ctx"; then
      [[ -z $stored ]] || echo "    the current context is now '$ctx', not the '$stored' you confirmed."
      echo "    CLUSTER=current: the demo will install into the context '$ctx'."
      if interactive; then
        read -rp "    Type the context name to confirm: " a
        [[ $a == "$ctx" ]] || die "not confirmed"
      else
        [[ ${DEMO_CONFIRM_CONTEXT:-} == "$ctx" ]] || die "set DEMO_CONFIRM_CONTEXT=$ctx to confirm the context without a terminal"
      fi
      printf '%s' "$ctx" >"$DEMO_DIR/context"
    fi
    KCTX=$ctx
    ;;
  k3d | kind)
    export KUBECONFIG="$DEMO_DIR/kubeconfig"
    local exists=0
    case $CLUSTER_KIND in
    k3d) k3d cluster get "$NAME" >/dev/null 2>&1 && exists=1 ;;
    kind) grep -qx "$NAME" <<<"$(kind get clusters 2>/dev/null)" && exists=1 ;;
    esac
    if [[ $exists == 1 ]]; then
      demo_state_done "$DEMO_DIR" cluster || die "a $CLUSTER_KIND cluster named $NAME exists and this script did not create it: delete it or use another CLUSTER"
      case $CLUSTER_KIND in
      k3d) k3d kubeconfig get "$NAME" >"$KUBECONFIG" ;;
      kind) kind export kubeconfig --name "$NAME" --kubeconfig "$KUBECONFIG" ;;
      esac
      echo "    reusing the cluster $NAME"
    else
      rm -f "$KUBECONFIG"
      case $CLUSTER_KIND in
      k3d)
        # anonymous-auth: the model gateway's controller reads the apiserver's JWKS anonymously, which
        # k3s alone turns off (kind and kubeadm leave it on)
        k3d cluster create "$NAME" --image "$K3S_IMAGE" --no-lb --wait \
          --k3s-arg '--disable=traefik@server:0' --k3s-arg '--disable=servicelb@server:0' \
          --k3s-arg '--kube-apiserver-arg=anonymous-auth=true@server:0' \
          --kubeconfig-update-default=false --kubeconfig-switch-context=false
        k3d kubeconfig get "$NAME" >"$KUBECONFIG" ;;
      kind) kind create cluster --name "$NAME" --image "$KIND_NODE_IMAGE" --wait 120s --kubeconfig "$KUBECONFIG" ;;
      esac
    fi
    ;;
  esac
  printf '%s' "$CLUSTER_KIND" >"$DEMO_DIR/cluster"
  kc wait --for=condition=Ready node --all --timeout=120s >/dev/null 2>&1 || die "the cluster's nodes are not Ready after 120s (kubectl get nodes)"
  demo_state_mark "$DEMO_DIR" cluster
  took
}

# ---------------------------------------------------------------------------------------------
# rollout KIND/NAME: wait for it; when it fails, show its last logs and die.
rollout() {
  kc -n "$NS" rollout status "$1" --timeout=240s && return 0
  warn "$1 did not roll out; its last log lines:"
  kc -n "$NS" logs "$1" --tail=40 --all-containers 2>&1 | sed 's/^/      /' >&2 || true
  die "$1 did not roll out (kubectl -n $NS get pods; with a MAKU_VERSION older than this chart, the images refuse its values)"
}

# drop_csa_manager KIND/NAME: drop a stale kubectl-client-side-apply field manager from the object, if
# any (trial 4: helm's server-side apply then conflicts on .data.config.yaml). Idempotent; the patch,
# field paths only, goes through a file, never argv.
drop_csa_manager() {
  local obj patch f="$DEMO_DIR/csa-patch.json"
  obj=$(kc -n "$NS" get "$1" -o json --show-managed-fields 2>/dev/null) || return 0
  patch=$(demo_csa_patch <<<"$obj") || die "could not read the field managers of $1"
  [[ -n $patch ]] || return 0
  printf '%s' "$patch" >"$f"
  # Each op tests its entry first, and the patch is atomic: a changed managedFields fails it whole,
  # nothing half-applied, and a re-run reads the new state.
  kc -n "$NS" patch "$1" --type=json --patch-file "$f" >/dev/null || die "could not drop the kubectl-client-side-apply field manager from $1 (it changed meanwhile: run task demo again)"
  rm -f "$f"
  echo "    dropped a stale kubectl-client-side-apply field manager from $1"
}

# config_state CONFIGMAP DEPLOYMENT: demo_config_state of the two objects, as the cluster holds them now.
config_state() {
  local cm dep
  cm=$(kc -n "$NS" get configmap "$1" -o json 2>/dev/null) || cm=''
  dep=$(kc -n "$NS" get deploy "$2" -o json 2>/dev/null) || dep=''
  demo_config_state "$cm" "$dep"
}

# restart_if_stale CONFIGMAP DEPLOYMENT BEFORE: restart the Deployment when the upgrade changed its
# ConfigMap but not its pod template (demo_restart_needed); the wait below then sees the new pods.
restart_if_stale() {
  local after
  after=$(config_state "$1" "$2")
  demo_restart_needed "$3" "$after" || return 0
  echo "    $1 changed under a running $2: restarting it"
  kc -n "$NS" rollout restart "deploy/$2" >/dev/null
  kc -n "$NS" rollout status "deploy/$2" --timeout=240s >/dev/null 2>&1 || warn "deploy/$2 did not finish restarting"
}

install_chart() {
  step "install"
  local v=$MAKU_VERSION
  pin() {
    local d
    d=$(docker buildx imagetools inspect "ghcr.io/smana/$1:$v" --format '{{.Manifest.Digest}}') || die "ghcr.io/smana/$1:$v not found"
    demo_digest_ok "$d" || die "ghcr.io/smana/$1:$v gave '$d', not a sha256 digest"
    printf '%s@%s' "$v" "$d"
  }
  DEMO_TAG_BROKER=$(pin maku-broker)
  DEMO_TAG_RUN_CONTROLLER=$(pin maku-run-controller)
  DEMO_TAG_HARNESS=$(pin maku-harness)
  DEMO_TAG_BRIDGE=$(pin maku-bridge)
  DEMO_TAG_FACTORY=$(pin maku-factory)
  # OpenCode runs (a harness:opencode label) need their image; a release without it pins none.
  DEMO_TAG_OPENCODE=""
  if docker buildx imagetools inspect "ghcr.io/smana/maku-opencode:$v" >/dev/null 2>&1; then
    DEMO_TAG_OPENCODE=$(pin maku-opencode)
  else
    warn "ghcr.io/smana/maku-opencode:$v could not be read (not released, or the registry did not answer): the OpenCode harness will be unavailable; the demo goes on without it"
  fi
  # The skill scan (DEMO_SKILL_SCAN=1) runs the scanner at the same version, pinned the same way.
  DEMO_TAG_SKILLSPECTOR=""
  if demo_skill_scan_on; then DEMO_TAG_SKILLSPECTOR=$(pin maku-skillspector); fi
  export DEMO_TAG_BROKER DEMO_TAG_RUN_CONTROLLER DEMO_TAG_HARNESS DEMO_TAG_BRIDGE DEMO_TAG_FACTORY DEMO_TAG_OPENCODE DEMO_TAG_SKILLSPECTOR
  DEMO_LIVE=${DEMO_LIVE:-$(demo_env_get DEMO_LIVE "$DEMO_DIR/answers.env")}
  save_answer DEMO_LIVE
  DEMO_SHADOW=true
  [[ $DEMO_LIVE != 1 ]] || DEMO_SHADOW=false
  # The model gateway's prerequisites (step 7 R4): Gateway API's CRDs and agentgateway's, apart from any
  # Helm release (docs/gateway.md), and the cluster's issuer, whose keys the gateway checks runs against.
  kc apply --server-side -f "https://github.com/kubernetes-sigs/gateway-api/releases/download/v1.2.1/standard-install.yaml" >/dev/null
  kc apply --server-side -f config/agentgateway >/dev/null
  kc wait --for=condition=Established crd/gateways.gateway.networking.k8s.io crd/agentgatewaybackends.agentgateway.dev --timeout=120s >/dev/null
  DEMO_ISSUER=$(kc get --raw /.well-known/openid-configuration | jq -r .issuer) || die "the cluster's ServiceAccount issuer could not be read"
  export DEMO_SHADOW DEMO_REPO DEMO_LOGIN MODEL_BASE_URL MODEL_NAME DEMO_ISSUER
  local crds_chart="charts/agent-factory-crds" af_chart="charts/agent-factory" demo_vals="charts/agent-factory/values-demo.yaml"
  if [[ ${CHART_SOURCE:-local} == oci ]]; then
    local oci_dir="$DEMO_DIR/charts/$v" cv="${v#v}"
    if [[ ! -f $oci_dir/agent-factory/values-demo.yaml || ! -d $oci_dir/agent-factory-crds ]]; then
      rm -rf "$oci_dir"
      mkdir -p "$oci_dir"
      hl pull oci://ghcr.io/smana/charts/agent-factory-crds --version "$cv" --untar -d "$oci_dir" >/dev/null ||
        die "could not pull oci://ghcr.io/smana/charts/agent-factory-crds:$cv"
      hl pull oci://ghcr.io/smana/charts/agent-factory --version "$cv" --untar -d "$oci_dir" >/dev/null ||
        die "could not pull oci://ghcr.io/smana/charts/agent-factory:$cv"
    fi
    crds_chart="$oci_dir/agent-factory-crds"
    af_chart="$oci_dir/agent-factory"
    demo_vals="$oci_dir/agent-factory/values-demo.yaml"
  else
    hl dependency build "$af_chart" >/dev/null
  fi
  # A release from before the usage store refuses a price: its demo has no meter.
  if [[ -n $DEMO_PRICE ]] && ! demo_chart_meters "$af_chart"; then
    warn "maku $v has no usage store in its demo: no dollar cap, the runs keep their token limits"
    DEMO_PRICE='' NO_CAP_WHY="maku $v has no usage store"
  fi
  export DEMO_PRICE
  demo_render_values "$DEMO_DIR/values.yaml" "$DEMO_CI_CHECK" "$DEMO_CI_APP_ID"
  # The CRD chart first. A demo cluster from before it holds the CRDs from the subcharts' crds/:
  # hand them to the af-crds release (docs/upgrading.md), which is a no-op once they are its own.
  local crds
  crds=$(kc get crd -o name | grep '\.maku\.ogenki\.io$' || true)
  if [[ -n $crds ]]; then
    # shellcheck disable=SC2086 # one CRD name per word
    kc label $crds app.kubernetes.io/managed-by=Helm --overwrite >/dev/null
    # shellcheck disable=SC2086
    kc annotate $crds meta.helm.sh/release-name=af-crds meta.helm.sh/release-namespace="$NS" --overwrite >/dev/null
  fi
  # The cluster's shared ClusterRoles moved from the umbrella to the CRD chart (step 7 R10): a demo
  # from before hands them over (docs/upgrading.md); keep stops the umbrella's upgrade deleting them.
  local roles
  roles=$(kc get clusterrole maku-factory-admin maku-mergepolicy-editor maku-viewer agent-factory-flux-reader \
    --ignore-not-found -o name 2>/dev/null || true)
  if [[ -n $roles ]]; then
    # shellcheck disable=SC2086 # one role per word
    kc label $roles app.kubernetes.io/managed-by=Helm --overwrite >/dev/null
    # shellcheck disable=SC2086
    kc annotate $roles meta.helm.sh/release-name=af-crds meta.helm.sh/release-namespace="$NS" helm.sh/resource-policy=keep --overwrite >/dev/null
  fi
  hl upgrade --install af-crds "$crds_chart" -n "$NS" --create-namespace --timeout 2m >/dev/null
  kc wait --for=condition=Established crd -l app.kubernetes.io/part-of=agent-factory --timeout=120s >/dev/null
  local vf=() _f extra=$DEMO_VALUES_EXTRA
  [[ $extra != none ]] || extra=''
  while IFS= read -r _f; do vf+=("$_f"); done < <(demo_values_files "$demo_vals" "$DEMO_DIR/values.yaml" "$extra")
  [[ ${#vf[@]} -ge 4 ]] || die "DEMO_VALUES_EXTRA '$extra' is not a readable file"
  [[ -z $extra ]] || echo "    applying $extra last (DEMO_VALUES_EXTRA)"
  drop_csa_manager configmap/agent-factory-config
  local before_f before_b
  before_f=$(config_state agent-factory-config agent-factory)
  before_b=$(config_state room-broker-config room-broker)
  hl upgrade --install af "$af_chart" -n "$NS" --create-namespace "${vf[@]}" --timeout 5m >/dev/null
  restart_if_stale agent-factory-config agent-factory "$before_f"
  restart_if_stale room-broker-config room-broker "$before_b"
  echo "    waiting for the workloads"
  rollout sts/rooms-db
  rollout deploy/room-broker
  rollout deploy/run-controller
  # The usage store: a release from before it has none, and DEMO_VALUES_EXTRA may turn it off.
  if kc -n "$NS" get deploy demo-metrics >/dev/null 2>&1; then rollout deploy/demo-metrics; fi
  FACTORY_OK=0
  local i
  for ((i = 0; i < 40; i++)); do
    if [[ $(kc -n "$NS" get deploy agent-factory -o jsonpath='{.status.readyReplicas}' 2>/dev/null) == 1 ]]; then FACTORY_OK=1; break; fi
    sleep 3
  done
  if [[ $FACTORY_OK == 1 ]]; then echo "    the factory is Ready"
  else
    warn "the factory is not Ready; its last log lines:"
    kc -n "$NS" logs deploy/agent-factory --tail=8 2>&1 | sed 's/^/      /' >&2 || true
    warn "if it says it cannot find the App's installation, install the App on $DEMO_REPO, then run task demo again"
  fi
  demo_state_mark "$DEMO_DIR" install
  took
}

# ---------------------------------------------------------------------------------------------
room_page() {
  step "room page"
  local pidf="$DEMO_DIR/port-forward.pid" pid='' i
  [[ ! -s $pidf ]] || pid=$(<"$pidf")
  if demo_pid_is_forward "$pid" && curl -fs -o /dev/null --max-time 3 "http://127.0.0.1:$PORT/"; then
    echo "    the port-forward is running (pid $pid)"
  else
    if demo_pid_is_forward "$pid"; then
      kill "$pid" 2>/dev/null || true
      for ((i = 0; i < 50; i++)); do demo_pid_is_forward "$pid" || break; sleep 0.1; done
    fi
    if demo_port_in_use "$PORT"; then die "port $PORT is in use by something else: free it, the room page needs it"; fi
    local start=(kubectl)
    [[ -z $KCTX ]] || start+=(--context "$KCTX")
    start+=(-n "$NS" port-forward --address 127.0.0.1 deploy/room-broker "$PORT:8080")
    if command -v setsid >/dev/null; then setsid nohup "${start[@]}" </dev/null >"$DEMO_DIR/port-forward.log" 2>&1 &
    else nohup "${start[@]}" </dev/null >"$DEMO_DIR/port-forward.log" 2>&1 & fi
    echo $! >"$pidf"
    local ok=0
    for ((i = 0; i < 30; i++)); do
      if curl -fs -o /dev/null --max-time 2 "http://127.0.0.1:$PORT/"; then ok=1; break; fi
      sleep 1
    done
    [[ $ok == 1 ]] || { cat "$DEMO_DIR/port-forward.log" >&2; die "the room page does not answer on port $PORT"; }
    echo "    port-forward started (pid $(<"$pidf"))"
  fi
  demo_state_mark "$DEMO_DIR" room
  took
}

next_step() {
  local issue=''
  if [[ $HAVE_GH == 1 ]]; then
    issue=$(gh issue list -R "$DEMO_REPO" --label class:docs-links --state open --limit 1 --json url --jq '.[0].url' 2>/dev/null || true)
    [[ -n $issue ]] || warn "could not look up the issue to label: use the issues page"
  fi
  [[ -n $issue ]] || issue="https://github.com/$DEMO_REPO/issues"
  local gate="The merge gate will say on it whether it would have merged:
this type of change is in shadow, so you merge.
To let it merge for real, run:  DEMO_LIVE=1 task demo"
  [[ $DEMO_SHADOW == true ]] || gate="This type of change is live: the merge gate merges it once every check passes.
To take that back, run:  DEMO_LIVE=0 task demo"
  cat <<MSG

==> ready ($((SECONDS - T0))s in all)

  Room page:   http://localhost:$PORT
$(demo_spending "$MODEL_NAME" "$DEMO_PRICE" "$PRICE_CHECKED" "$DEMO_MAX_USD" "$NO_CAP_WHY")
  Label this issue factory/ready:  $issue

The agents will open a pull request. $gate
The room page's port-forward keeps running in the background; task demo:down stops it and deletes the cluster.
It worked, or it did not? Tell us in two minutes:  https://github.com/Smana/maku/issues/new?template=demo.yaml
MSG
}

T0=$SECONDS
preflight
model
price
github_app
repository
cluster
install_chart
room_page
next_step
