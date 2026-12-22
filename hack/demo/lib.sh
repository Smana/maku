#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# The laptop demo's shared functions, sourced by up.sh, down.sh and lib_test.sh.
# Functions only: sourcing it runs nothing. Nothing here prints a secret.

# demo_state_done DIR STEP: has STEP finished (one line per finished step in DIR/state)?
demo_state_done() { [[ -f $1/state ]] && grep -qxF -- "$2" "$1/state"; }

# demo_state_mark DIR STEP: record STEP as finished (once).
demo_state_mark() {
  mkdir -p "$1"
  demo_state_done "$1" "$2" || printf '%s\n' "$2" >>"$1/state"
}

# demo_bool VALUE: print VALUE when it is exactly true or false, else nothing (an API error body, a
# 404 page, an empty answer all mean "unknown").
demo_bool() { [[ $1 == true || $1 == false ]] && printf '%s' "$1"; return 0; }

# demo_env_load FILE VAR...: export each VAR the environment leaves unset from FILE (.env), so every
# variable task demo documents can live there; the environment still wins.
demo_env_load() {
  local file=$1 var v; shift
  for var in "$@"; do
    [[ -z ${!var:-} ]] || continue
    v=$(demo_env_get "$var" "$file")
    [[ -z $v ]] || export "$var=$v"
  done
}

# demo_env_get KEY FILE: the value of KEY in a .env file (KEY=value, optional `export `, one pair of
# surrounding quotes dropped, # lines ignored). Prints nothing and succeeds when absent.
demo_env_get() {
  local key=$1 file=$2 line v last=''
  [[ -f $file ]] || return 0
  while IFS= read -r line || [[ -n $line ]]; do
    line=${line#"${line%%[![:space:]]*}"}
    [[ $line == '#'* ]] && continue
    line=${line#export }
    [[ $line == "$key="* ]] || continue
    v=${line#"$key="}
    v=${v%$'\r'}
    if [[ $v == \"*\" && ${#v} -ge 2 ]] || [[ $v == \'*\' && ${#v} -ge 2 ]]; then v=${v:1:${#v}-2}; fi
    last=$v
  done <"$file"
  printf '%s' "$last"
}

# demo_pick_cluster WANT HAVE_K3D HAVE_KIND: k3d, kind or current. WANT empty means k3d if installed
# (HAVE_K3D=1), else kind. A named tool that is missing is an error.
demo_pick_cluster() {
  local want=$1 k3d=$2 kind=$3
  case $want in
  "")
    if [[ $k3d == 1 ]]; then echo k3d; return 0; fi
    if [[ $kind == 1 ]]; then echo kind; return 0; fi
    echo "neither k3d nor kind is installed: install one, or set CLUSTER=current" >&2; return 1 ;;
  k3d) [[ $k3d == 1 ]] && { echo k3d; return 0; }; echo "CLUSTER=k3d but k3d is not installed" >&2; return 1 ;;
  kind) [[ $kind == 1 ]] && { echo kind; return 0; }; echo "CLUSTER=kind but kind is not installed" >&2; return 1 ;;
  current) echo current ;;
  *) echo "CLUSTER is k3d, kind or current, not '$want'" >&2; return 1 ;;
  esac
}

# demo_repo_valid REPO: owner/name.
demo_repo_valid() { [[ $1 =~ ^[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9._-]+$ ]]; }

# demo_login_valid NAME: a GitHub login (the owner half of demo_repo_valid); an App slug fits it too.
demo_login_valid() { [[ $1 =~ ^[A-Za-z0-9][A-Za-z0-9-]{0,38}$ ]]; }

# demo_gh_curl URL: GET URL from the GitHub API, authenticated when GITHUB_TOKEN is set (anonymous calls
# share a rate limit that CI runners exhaust).
demo_gh_curl() {
  if [[ -n ${GITHUB_TOKEN:-} ]]; then curl -fsS -H "Authorization: Bearer $GITHUB_TOKEN" "$1"; else curl -fsS "$1"; fi
}

# demo_app_probe BIN: does BIN have `maku demo app`? Matches a flag help only that command prints (an
# older maku's usage also names -dir, for `skill install`).
demo_app_probe() { [[ -x $1 ]] && "$1" demo app --help 2>&1 | grep -q 'to own the App'; }

# demo_public_only PRIVATE: PRIVATE is the repository's "private" field. The demo takes public
# repositories only (Q15): anything but "false" refuses.
demo_public_only() {
  case $1 in
  false) return 0 ;;
  true) echo "the repository is private: the demo takes public repositories only" >&2; return 1 ;;
  *) echo "could not tell whether the repository is public: the GitHub API did not answer (rate limit? set GITHUB_TOKEN or log in with gh), or the repository does not exist. The demo takes public repositories only" >&2; return 1 ;;
  esac
}

# demo_yq_str VALUE: a single-quoted YAML scalar (Bash 3.2 safe: no backslash-escaped quotes).
demo_yq_str() {
  local sq="'"
  printf "'%s'" "${1//"$sq"/$sq$sq}"
}

# demo_provider URL: the model gateway's provider fields for an OpenAI-compatible base URL, one per line:
# host, port, path (the base's /chat/completions) and tls.
demo_provider() {
  local url=$1 scheme rest hostport path port
  scheme=${url%%://*}
  [[ $scheme == https || $scheme == http ]] || return 1
  rest=${url#*://}
  hostport=${rest%%/*}
  path=""
  [[ $rest != */* ]] || path="/${rest#*/}"
  path="${path%/}/chat/completions"
  port=443
  [[ $scheme == https ]] || port=80
  [[ $hostport != *:* ]] || port=${hostport##*:}
  printf '%s\n%s\n%s\n%s\n' "${hostport%%:*}" "$port" "$path" "$([[ $scheme == https ]] && echo true || echo false)"
}

# demo_price_valid VALUE: a price in dollars per million tokens: a plain decimal above zero, which is
# what the factory's meter and the chart's schema take. A model that costs nothing has no price.
demo_price_valid() { [[ $1 =~ ^(0|[1-9][0-9]*)(\.[0-9]+)?$ && $1 =~ [1-9] ]]; }

# demo_max_usd_valid VALUE: a run's cap in dollars: a plain decimal of at most six places (a micro-dollar)
# above zero.
demo_max_usd_valid() { [[ $1 =~ ^(0|[1-9][0-9]{0,5})(\.[0-9]{1,6})?$ && $1 =~ [1-9] ]]; }

# demo_usd VALUE [TIMES]: VALUE times TIMES (default 1) with two to six decimals: 1.00, 0.02, 0.006.
# awk under LC_ALL=C, never printf: a French locale's decimal comma would break both the YAML and the sum.
demo_usd() {
  LC_ALL=C awk -v v="$1" -v n="${2:-1}" 'BEGIN {
    s = sprintf("%.6f", v * n)
    while (s ~ /0$/ && length(s) - index(s, ".") > 2) s = substr(s, 1, length(s) - 1)
    print s
  }'
}

# demo_price_model_ok MODEL: may MODEL key the factory's price table (internal/factory/config modelRE)?
demo_price_model_ok() { [[ $1 =~ ^[A-Za-z0-9][A-Za-z0-9._:@/-]{0,127}$ ]]; }

# demo_price_lookup FILE HOST MODEL: "INPUT CACHE_READ OUTPUT CHECKED" of the line of prices.yaml whose
# host and model are exactly these, else nothing.
demo_price_lookup() {
  awk -v h="$2" -v m="$3" '
    /^- \{/ {
      line = $0; sub(/^- \{/, "", line); sub(/\}[ \t]*$/, "", line)
      n = split(line, f, /, */); split("", v)
      for (i = 1; i <= n; i++) { k = f[i]; sub(/:.*/, "", k); x = f[i]; sub(/^[^:]*: */, "", x); gsub(/"/, "", x); v[k] = x }
      if ((v["host"] "") == (h "") && (v["model"] "") == (m "")) { print v["input"], v["cacheRead"], v["output"], v["checked"]; exit }
    }' "$1"
}

# demo_price_pick FILE HOST MODEL SAVED: where MODEL's price comes from, on one line:
#   env INPUT CACHE_READ OUTPUT yours      MODEL_PRICE_INPUT, MODEL_PRICE_OUTPUT and MODEL_PRICE_CACHE_READ
#                                          (the input price when unset, which can only stop a run earlier)
#   saved INPUT CACHE_READ OUTPUT CHECKED  SAVED, an earlier run's answer for this very host and model: a
#                                          price you typed, or one of FILE you accepted and that has not changed
#   list INPUT CACHE_READ OUTPUT CHECKED   FILE (prices.yaml), to accept
#   none                                   an earlier run was told there is no price, or MODEL cannot key one
#   ask                                    nothing is known
# SAVED is DEMO_PRICE_SAVED of answers.env: "HOST MODEL INPUT CACHE_READ OUTPUT CHECKED", or "HOST MODEL none".
demo_price_pick() {
  local file=$1 host=$2 model=$3 in=${MODEL_PRICE_INPUT:-} out=${MODEL_PRICE_OUTPUT:-} cache p found kept=()
  cache=${MODEL_PRICE_CACHE_READ:-$in}
  if [[ -n $in$out$cache ]]; then
    for p in "$in" "$cache" "$out"; do
      demo_price_valid "$p" || { echo "MODEL_PRICE_INPUT and MODEL_PRICE_OUTPUT (and MODEL_PRICE_CACHE_READ, optional) are dollars per million tokens, above 0, such as 0.27: got '$in', '$out' and '$cache'. Unset all three for a model that has no price" >&2; return 1; }
    done
    demo_price_model_ok "$model" || { echo "the model name '$model' cannot carry a price (letters, digits and . _ : @ / - only): unset MODEL_PRICE_*, and the runs are capped in tokens" >&2; return 1; }
    echo "env $in $cache $out yours"
    return 0
  fi
  demo_price_model_ok "$model" || { echo none; return 0; }
  read -r -a kept <<<"${4:-}" || true
  [[ ${kept[0]:-} == "$host" && ${kept[1]:-} == "$model" ]] || kept=()
  found=$(demo_price_lookup "$file" "$host" "$model")
  if [[ ${#kept[@]} == 6 && ( ${kept[5]} == yours || -z $found || "${kept[2]} ${kept[3]} ${kept[4]} ${kept[5]}" == "$found" ) ]]; then
    echo "saved ${kept[2]} ${kept[3]} ${kept[4]} ${kept[5]}"
  elif [[ -n $found ]]; then echo "list $found"
  elif [[ ${kept[2]:-} == none ]]; then echo none
  else echo ask; fi
}

# demo_chart_meters CHART_DIR: does this chart ship the demo's usage store? A release from before it has
# no meter in its demo, and its factory refuses a price or a cap in dollars.
demo_chart_meters() { [[ -f $1/templates/demo-metrics.yaml ]]; }

# demo_spending MODEL PRICE CHECKED RUN_USD WHY: the closing message's lines about money. PRICE is
# "INPUT CACHE_READ OUTPUT", empty when runs are capped in tokens; WHY then says why.
demo_spending() {
  local model=$1 checked=$3 run=$4 why=$5 price=()
  read -r -a price <<<"$2" || true
  if [[ ${#price[@]} != 3 ]]; then
    printf '  Spending:    no dollar cap: %s\n               (each run still stops at its token limit)\n' "$why"
    return 0
  fi
  if [[ $checked == yours ]]; then checked="the price you gave"; else checked="checked $checked"; fi
  printf '  Spending:    capped at $%s a run and $%s a task\n' "$(demo_usd "$run")" "$(demo_usd "$run" 3)"
  printf '               (%s at $%s in / $%s out per million, %s)\n' "$model" "$(demo_usd "${price[0]}")" "$(demo_usd "${price[2]}")" "$checked"
}

# demo_render_values OUT [CHECK [APP_ID]]: the demo's values file, mode 0600. CHECK (default ci) is the
# required CI check's name, quoted into the three merge keys; APP_ID (default 15368) is validated here.
# The rest comes from the environment: DEMO_SLUG, DEMO_REPO,
# DEMO_LOGIN, DEMO_ISSUER (the cluster's ServiceAccount issuer, for the model gateway), MODEL_BASE_URL,
# MODEL_NAME, MODEL_API_KEY, GITHUB_APP_ID, GITHUB_APP_KEY_FILE, and
# optionally DEMO_SHADOW (true, the default, or false: live merging for docs-links), and the five image
# tags DEMO_TAG_BROKER, DEMO_TAG_RUN_CONTROLLER, DEMO_TAG_HARNESS, DEMO_TAG_BRIDGE, DEMO_TAG_FACTORY
# (`<version>@sha256:<digest>`), and optionally DEMO_TAG_OPENCODE (the same shape). DEMO_SKILL_SCAN=1
# turns the skill scan on, with DEMO_TAG_SKILLSPECTOR (the same shape) and the NetworkPolicy isolation
# k3s and kind enforce. DEMO_PRICE ("INPUT CACHE_READ OUTPUT", dollars per million tokens; empty: no dollar
# cap) and DEMO_MAX_USD (a run's cap, default 1; a task's is three times that) price the served model for the
# factory's meter and the gateway's catalog, price the runs' two aliases for the harness's own counter, and
# cap every tier. Helm replaces a list whole, so the whole repositories[0] entry is here.
demo_render_values() {
  local out=$1 check=${2:-ci} app_id=${3:-15368} q bot shadow=${DEMO_SHADOW:-true} prov=() _line
  local price=() _p max=${DEMO_MAX_USD:-1} run_usd='' task_usd=''
  read -r -a price <<<"${DEMO_PRICE:-}" || true
  if [[ ${#price[@]} != 0 ]]; then
    [[ ${#price[@]} == 3 ]] || { echo "DEMO_PRICE is INPUT CACHE_READ OUTPUT, not '$DEMO_PRICE'" >&2; return 1; }
    for _p in "${price[@]}"; do demo_price_valid "$_p" || { echo "DEMO_PRICE holds '$_p', not a price above 0" >&2; return 1; }; done
    demo_price_model_ok "$MODEL_NAME" || { echo "the model name '$MODEL_NAME' cannot carry a price" >&2; return 1; }
    demo_max_usd_valid "$max" || { echo "DEMO_MAX_USD is a run's cap in dollars, such as 1 or 0.02, not '$max'" >&2; return 1; }
    run_usd=$(demo_usd "$max"); task_usd=$(demo_usd "$max" 3)
  fi
  demo_ci_app_id_valid "$app_id" || { echo "DEMO_CI_APP_ID must be digits only, not '$app_id'" >&2; return 1; }
  demo_skill_scan_on && { [[ ${DEMO_TAG_SKILLSPECTOR:-} == *@sha256:* ]] || { echo "DEMO_SKILL_SCAN=1 needs DEMO_TAG_SKILLSPECTOR (<version>@sha256:<digest>)" >&2; return 1; }; }
  [[ -n $check ]] || { echo "DEMO_CI_CHECK must not be empty" >&2; return 1; }
  [[ $shadow == true || $shadow == false ]] || { echo "DEMO_SHADOW is true or false" >&2; return 1; }
  [[ -r ${GITHUB_APP_KEY_FILE:-} ]] || { echo "the App key file is not readable" >&2; return 1; }
  [[ -n ${DEMO_ISSUER:-} ]] || { echo "DEMO_ISSUER (the cluster's ServiceAccount issuer) is required" >&2; return 1; }
  while IFS= read -r _line; do prov+=("$_line"); done < <(demo_provider "$MODEL_BASE_URL")
  [[ ${#prov[@]} == 4 ]] || { echo "MODEL_BASE_URL is not an http(s) URL" >&2; return 1; }
  q=demo_yq_str
  bot="${DEMO_SLUG}[bot]"
  (
    umask 077
    {
      echo "# Written by task demo; holds the model key and the App key: keep it out of Git."
      echo "demo:"
      echo "  model:"
      echo "    apiKey: $($q "$MODEL_API_KEY")"
      echo "  githubApp:"
      echo "    id: $($q "$GITHUB_APP_ID")"
      echo "    privateKey: |"
      sed 's/^/      /' "$GITHUB_APP_KEY_FILE"
      echo
      echo "maku:"
      echo "  broker:"
      [[ -z ${DEMO_TAG_BROKER:-} ]] || echo "    image: {tag: $($q "$DEMO_TAG_BROKER")}"
      # Find more (trial 4 T4-5): the recommender through the model gateway; the chart then mounts
      # the factory App, through which the broker reads each repository's visibility.
      echo "    modelGateway: {service: model-gateway}"
      # The visibility read's egress under --set maku.networkPolicies.mode=kubernetes, which names no
      # host (public 443); mode none and cilium need nothing more.
      echo "    factoryApp: {publicEgress: true}"
      echo "    human: {skillRecommendations: {}}"
      if [[ -n ${DEMO_TAG_BROKER:-} || ${#price[@]} != 0 ]]; then echo "  runController:"; fi
      if [[ ${#price[@]} != 0 ]]; then
        # The harness counts its own spend at these, warns at 80 % of the cap and stops at it. Strings.
        echo "    model:"
        echo "      gateway:"
        echo "        prices:"
        for _p in agent-default tier-light; do
          echo "          $_p: {input: $($q "${price[0]}"), cacheRead: $($q "${price[1]}"), output: $($q "${price[2]}")}"
        done
      fi
      if [[ -n ${DEMO_TAG_BROKER:-} ]]; then
        echo "    image: {tag: $($q "$DEMO_TAG_RUN_CONTROLLER")}"
        echo "    images:"
        echo "      harness: {tag: $($q "$DEMO_TAG_HARNESS")}"
        echo "      bridge: {tag: $($q "$DEMO_TAG_BRIDGE")}"
        [[ -z ${DEMO_TAG_OPENCODE:-} ]] || echo "      opencode: {tag: $($q "$DEMO_TAG_OPENCODE")}"
      fi
      # The model gateway (step 7 R4): the runs reach MODEL_BASE_URL through it, and only it holds the key.
      echo "maku-gateway:"
      echo "  identity: {issuer: $($q "$DEMO_ISSUER")}"
      echo "  providers:"
      echo "    demo: {host: $($q "${prov[0]}"), port: ${prov[1]}, path: $($q "${prov[2]}"), tls: ${prov[3]}}"
      echo "  aliases:"
      echo "    public:"
      echo "      agent-default: {provider: demo, model: $($q "$MODEL_NAME")}"
      echo "      tier-light: {provider: demo, model: $($q "$MODEL_NAME")}"
      echo "  clients:"
      echo "    recommender: {enabled: true, provider: demo, model: $($q "$MODEL_NAME")}"
      echo "maku-factory:"
      [[ -z ${DEMO_TAG_FACTORY:-} ]] || echo "  image: {tag: $($q "$DEMO_TAG_FACTORY")}"
      echo "  config:"
      echo "    factoryLogin: $($q "$bot")"
      echo "    agentsLogin: $($q "$bot")"
      if [[ ${#price[@]} != 0 ]]; then
        # Keyed by the model the gateway serves: the meter prices by it, and the gateway's catalog reads it.
        echo "    meter:"
        echo "      prices:"
        echo "        $($q "$MODEL_NAME"): {input: ${price[0]}, cacheRead: ${price[1]}, output: ${price[2]}}"
        echo "    tiers:"
        for _p in light standard frontier; do echo "      $_p: {runUSD: $run_usd, taskUSD: $task_usd}"; done
      fi
      if demo_skill_scan_on; then
        echo "    skillScan: {enabled: true, image: $($q "ghcr.io/smana/maku-skillspector:$DEMO_TAG_SKILLSPECTOR"), isolation: networkpolicy}"
      fi
      echo "    repositories:"
      echo "      - name: $($q "$DEMO_REPO")"
      echo "        maintainers: [$($q "$DEMO_LOGIN")]"
      echo "        triggerLabel: factory/ready"
      echo "        classes:"
      echo "          docs-links: {shadow: $shadow, allowedFiles: ['^.+\\.(md|mdx|adoc|rst)\$']}"
      echo "          revert: {shadow: true, allowedFiles: ['^.+\$']}"
      echo "        merge:"
      echo "          requiredChecks: [$($q "$check")]"
      echo "          verifyChecks: [$($q "$check")]"
      echo "          leakScanCheck: $($q "$check")"
      echo "          gateStatus: true"
      echo "          policyBot: false"
      echo "          approveToMerge: true"
      echo "          mergerLogin: $($q "$bot")"
      echo "          maxPerDay: 5"
      echo "          fixRuns: 2"
      echo "          checkReruns: 1"
      echo "          verifyFor: 30m"
      echo "          revertWindow: 168h"
      echo "          breaker: {window: 10, maxReverts: 1}"
    } >"$out"
  )
  chmod 600 "$out"
}

# demo_issue_count FILE: how many seeded issues (## headings) ISSUES.md lists.
demo_issue_count() { grep -c '^## ' "$1" || true; }

# demo_issue_field FILE N title|labels|body: field of the Nth (1-based) seeded issue. Labels come out
# one per line. The body is everything after the Labels line and its blank line, up to the next ##.
demo_issue_field() {
  awk -v n="$2" -v want="$3" '
    /^## / { i++; if (i == n) { title = substr($0, 4); inbody = 0; seen = 0 } else if (i > n) exit; next }
    i != n { next }
    !seen && /^Labels:/ { l = substr($0, 8); gsub(/^ +| +$/, "", l); labels = l; seen = 1; skip = 1; next }
    seen { if (skip) { skip = 0; if ($0 == "") next } body = body $0 "\n" }
    END {
      if (want == "title") print title
      else if (want == "labels") { m = split(labels, a, /, */); for (k = 1; k <= m; k++) if (a[k] != "") print a[k] }
      else { sub(/\n+$/, "", body); print body }
    }' "$1"
}

# demo_ci_app_id_valid ID: digits only (a GitHub App's integration id).
demo_ci_app_id_valid() { [[ $1 =~ ^[0-9]+$ ]]; }

# demo_skill_scan_on: DEMO_SKILL_SCAN=1 (trial 4: the skill scan and its required status).
demo_skill_scan_on() { [[ ${DEMO_SKILL_SCAN:-} == 1 ]]; }

# demo_ruleset_json CHECK APP_ID [SCAN_APP_ID]: the ruleset the demo adds (owner decision D2): pull
# requests, and the repository's CI check CHECK from GitHub App APP_ID (the template's GitHub Actions
# `ci`, 15368) on the default branch. With SCAN_APP_ID (the merger App, DEMO_SKILL_SCAN=1), also
# maku/skill-scan from that App: D45's hold. Never maku/merge-gate.
demo_ruleset_json() {
  local check=${1:-ci} app_id=${2:-15368} scan_id=${3:-}
  demo_ci_app_id_valid "$app_id" || { echo "DEMO_CI_APP_ID must be digits only, not '$app_id'" >&2; return 1; }
  [[ -z $scan_id ]] || demo_ci_app_id_valid "$scan_id" || { echo "the merger App id must be digits only, not '$scan_id'" >&2; return 1; }
  jq -n --arg ctx "$check" --argjson id "$app_id" --arg scan "$scan_id" '{
    name: "maku-demo", target: "branch", enforcement: "active",
    conditions: {ref_name: {include: ["~DEFAULT_BRANCH"], exclude: []}},
    rules: [
      {type: "pull_request", parameters: {required_approving_review_count: 0, dismiss_stale_reviews_on_push: false, require_code_owner_review: false, require_last_push_approval: false, required_review_thread_resolution: false}},
      {type: "required_status_checks", parameters: {strict_required_status_checks_policy: false, required_status_checks: ([{context: $ctx, integration_id: $id}] + (if $scan == "" then [] else [{context: "maku/skill-scan", integration_id: ($scan | tonumber)}] end))}}
    ]}'
}

# demo_values_files DEMO_VALUES VALUES [EXTRA]: helm's -f arguments, one per line, in order: the chart's
# demo values, the rendered values, then EXTRA (DEMO_VALUES_EXTRA: trial settings such as trustedSources
# that survive a re-run) last, so it wins. An EXTRA that is not a readable file fails.
demo_values_files() {
  [[ -z ${3:-} || ( -f $3 && -r $3 ) ]] || { echo "DEMO_VALUES_EXTRA '$3' is not a readable file" >&2; return 1; }
  printf -- '-f\n%s\n-f\n%s\n' "$1" "$2"
  [[ -z ${3:-} ]] || printf -- '-f\n%s\n' "$3"
}

# demo_csa_patch: reads an object's JSON (with its managedFields) on stdin and prints a JSON patch that
# takes every kubectl-client-side-apply field manager off it, each op guarded by a test of its manager;
# nothing when there is none. Trial 4: a ConfigMap once applied with kubectl makes helm's server-side
# apply conflict on .data.config.yaml. Beside helm's Apply entry they are removed, the higher index
# first. Without one, the first becomes helm's Apply entry and the others are removed: removing the
# last entry makes the apiserver attribute every field to before-first-apply, which conflicts the same
# way. Assumes helm v4, whose upgrade is a server-side apply as the field manager helm: under helm v3
# (client-side, no helm Apply entry) the rewrite makes a helm Apply owner helm itself never wrote.
# Field paths and manager names only, never a value.
demo_csa_patch() {
  jq -c '(.metadata.managedFields // []) as $mf
    | ([$mf | to_entries[] | select(.value.manager == "kubectl-client-side-apply") | .key] | sort) as $csa
    | ([$mf[] | select(.manager == "helm" and .operation == "Apply")] | length > 0) as $helm
    | def t(i): {op: "test", path: "/metadata/managedFields/\(i)/manager", value: "kubectl-client-side-apply"};
      (if $helm then $csa else $csa[1:] end | reverse | map([t(.), {op: "remove", path: "/metadata/managedFields/\(.)"}]) | add // [])
      + (if $helm or ($csa | length) == 0 then [] else
          [t($csa[0]), {op: "replace", path: "/metadata/managedFields/\($csa[0])/manager", value: "helm"},
           {op: "replace", path: "/metadata/managedFields/\($csa[0])/operation", value: "Apply"}] end)
    | if length == 0 then empty else . end'
}

# demo_config_state CM_JSON DEPLOY_JSON: one line, "<data checksum>;<pod template checksum>", of a
# ConfigMap and the Deployment that reads it, each part empty for an object that does not exist yet
# (empty JSON). The template, not the generation: a scale bumps the generation without a roll.
demo_config_state() {
  local data='' tmpl=''
  if [[ -n $1 ]]; then data=$(jq -cS .data <<<"$1" | cksum) || return 1; fi
  if [[ -n $2 ]]; then tmpl=$(jq -cS .spec.template <<<"$2" | cksum) || return 1; fi
  printf '%s;%s\n' "$data" "$tmpl"
}

# demo_restart_needed BEFORE AFTER: demo_config_state's lines from before and after the upgrade. True
# when the upgrade changed the ConfigMap's data but not the pod template: a run that failed halfway
# already rolled the pods with the old ConfigMap, and they read their config once, at start. A part
# empty on either side (a first install, a missing object) is false.
demo_restart_needed() {
  local bd=${1%%;*} bt=${1#*;} ad=${2%%;*} at=${2#*;}
  [[ $1 == *';'* && $2 == *';'* && -n $bd && -n $bt && -n $ad && -n $at && $bd != "$ad" && $bt == "$at" ]]
}

# demo_pid_is_forward PID: is PID alive and a kubectl port-forward (guards against pid reuse)?
demo_pid_is_forward() {
  [[ $1 =~ ^[0-9]+$ ]] || return 1
  local cmd
  cmd=$(ps -p "$1" -o args= 2>/dev/null) || return 1
  [[ $cmd == *kubectl*port-forward*deploy/room-broker*8080:8080* ]]
}

# demo_sha256_check FILE: `sha256sum -c` on Linux, `shasum -a 256 -c` on macOS (reads the sums on stdin).
demo_sha256_check() {
  if command -v sha256sum >/dev/null; then sha256sum -c - >/dev/null; else shasum -a 256 -c - >/dev/null; fi
}

# demo_fetch_maku VERSION DEST: the release's maku for this OS and CPU, checked against the release's
# maku.sha256, installed 0755 at DEST. Linux and macOS, amd64 and arm64.
demo_fetch_maku() {
  local os arch tmp base rc=0
  case $(uname -s) in Linux) os=linux ;; Darwin) os=darwin ;; *) echo "no maku release for $(uname -s)" >&2; return 1 ;; esac
  case $(uname -m) in
  x86_64) arch=amd64 ;;
  aarch64 | arm64) arch=arm64 ;;
  *) echo "no maku release for $(uname -m)" >&2; return 1 ;;
  esac
  base="https://github.com/Smana/maku/releases/download/$1"
  tmp=$(mktemp -d)
  if ! {
    curl -fsSL -o "$tmp/maku-$os-$arch" "$base/maku-$os-$arch" &&
      curl -fsSL -o "$tmp/maku.sha256" "$base/maku.sha256" &&
      (cd "$tmp" && grep " maku-$os-$arch\$" maku.sha256 | demo_sha256_check) &&
      mkdir -p "$(dirname "$2")" && install -m 0755 "$tmp/maku-$os-$arch" "$2"
  }; then
    rc=1
  fi
  rm -rf "$tmp" # this function's own temp dir
  ((rc == 0)) || echo "could not fetch maku $1 for $os-$arch (or its checksum did not match)" >&2
  return "$rc"
}

# demo_maku_choice BIN_OK GO_OK: how to run `maku demo app`. BIN_OK=1 when the fetched maku has it,
# GO_OK=1 when go is on PATH. Prints bin, go, or fails naming the two ways out.
demo_maku_choice() {
  if [[ $1 == 1 ]]; then echo bin; return 0; fi
  if [[ $2 == 1 ]]; then echo go; return 0; fi
  echo "this MAKU_VERSION's maku has no 'demo app' and go is not installed: use a MAKU_VERSION whose maku has 'demo app', or set GITHUB_APP_ID and GITHUB_APP_KEY_FILE" >&2
  return 1
}

# demo_context_ok STORED CURRENT: a CLUSTER=current run may go on only against the context the reader
# confirmed (STORED empty means none confirmed yet: ask).
demo_context_ok() { [[ -n $1 && $1 == "$2" ]]; }

# demo_digest_ok VALUE: a manifest digest.
demo_digest_ok() { [[ $1 =~ ^sha256:[0-9a-f]{64}$ ]]; }

# demo_is_release_tag VALUE: exact semver release tag vX.Y.Z (not a PR pre-release vX.Y.Z-prN.sha).
demo_is_release_tag() { [[ $1 =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; }

# demo_charts_dirty TAG [DIR]: returns 0 when runtime chart or agentgateway files differ from TAG
# (or TAG is absent from git, e.g. a shallow clone or tarball), 1 when local charts match TAG.
demo_charts_dirty() {
  local tag=$1 dir=${2:-.}
  git -C "$dir" rev-parse -q --verify "refs/tags/$tag^{commit}" >/dev/null 2>&1 || return 0
  ! git -C "$dir" diff --quiet "$tag" -- charts config/agentgateway \
    ':(exclude,glob)**/README.md' ':(exclude,glob)charts/*/tests/**' ':(exclude,glob)charts/*/*.example.yaml'
}

# demo_resolve_version EXPLICIT SAVED EXACT_TAG LATEST_TAG CHARTS_DIRTY [API_LATEST]:
# Pick the image version and chart source ("local" or "oci"), printed as "<version> <source>".
# Precedence: EXPLICIT (env/.env) > EXACT_TAG (HEAD on vX.Y.Z) > SAVED (.demo/answers.env) >
# LATEST_TAG (nearest release tag) > API_LATEST (GitHub releases/latest for shallow clones/tarballs).
# Chart source: "local" for non-release tags (e.g. PR pre-releases) or when local charts match the
# chosen release tag (CHARTS_DIRTY=0); "oci" when charts drifted since that release tag or no git
# tag is present, so images and charts always stay compatible.
demo_resolve_version() {
  local explicit=$1 saved=$2 exact=$3 latest=$4 dirty=$5 api=${6:-} v='' src='local'
  if [[ -n $explicit ]]; then v=$explicit
  elif [[ -n $exact ]]; then v=$exact
  elif [[ -n $saved ]]; then v=$saved
  elif [[ -n $latest ]]; then v=$latest
  elif [[ -n $api ]]; then v=$api
  else
    echo "could not resolve a Maku release version: set MAKU_VERSION=vX.Y.Z or check GitHub connectivity" >&2
    return 1
  fi
  if demo_is_release_tag "$v"; then
    if [[ $dirty == 1 ]] || { [[ $v != "$exact" ]] && [[ $v != "$latest" ]]; }; then
      src='oci'
    fi
  fi
  printf '%s %s\n' "$v" "$src"
}

# demo_latest_release: latest release tag from GitHub Releases (fallback for shallow clones / zip downloads).
demo_latest_release() {
  demo_gh_curl "https://api.github.com/repos/Smana/maku/releases/latest" 2>/dev/null |
    jq -r '.tag_name // empty' 2>/dev/null || true
}

# demo_port_in_use PORT: returns 0 if something listens on 127.0.0.1:PORT, 1 if connection refused.
# Uses curl (required by preflight) so it works identically on macOS and minimal Linux bash.
demo_port_in_use() {
  local rc=0
  curl -s --connect-timeout 1 --max-time 1 "http://127.0.0.1:$1/" >/dev/null 2>&1 || rc=$?
  [[ $rc -ne 7 ]]
}
