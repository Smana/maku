#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
#
# hack/subissues-probe.sh: what GitHub's sub-issues do for a GitHub App's installation token, asked
# of a real installation (the projects design, phase 0). It records GitHub's behaviour and tests
# nothing of maku: run it again when GitHub changes sub-issues, or against a GitHub Enterprise Server.
#
#   PROBE_PARENT=owner/scratch-a PROBE_CHILD=owner/scratch-b \
#   PROBE_APP_ID=123456 PROBE_APP_KEY_FILE=/path/to/private-key.pem bash hack/subissues-probe.sh
#
# PROBE_PARENT and PROBE_CHILD are two scratch repositories the App is installed on, private so
# that "can this token see it" has an answer. Give them two owners to ask question 1. The probe
# opens issues titled "subissues-probe <run>" in both and closes them when it ends (PROBE_KEEP=1
# leaves them open). It mints its own installation tokens from the App's id and private key file,
# each with the factory App's permissions (internal/factory/forge/app.go, permissions()) and
# scoped to the repositories a step names. No token is printed or passed on a command line: every
# credential travels in a header file under a private temporary directory.
#
#   PROBE_TOKEN        one installation token for every call, instead of the App's id and key: the
#                      token's coverage is then whatever it is, and question 2 has one row
#   PROBE_PR_HEAD      a branch of PROBE_PARENT ahead of its default branch: the probe opens a
#                      pull request from it that closes a child, and closes it again
#   PROBE_API          the REST root (default https://api.github.com; a server's is https://HOST/api/v3)
#   PROBE_GRAPHQL      the GraphQL endpoint, when it is not derived from PROBE_API
#   PROBE_WAIT         seconds to wait after a change before reading an ETag (default 3)
#   PROBE_RUN          the run's name in issue titles (default: the UTC time)
#
# Each line is "Q<n>  <what was asked>  <what GitHub answered>". Q0 lines are the baseline the
# other answers rest on. The exit status is 0 when the probe ran to its end, whatever the answers.
# Needs curl 7.55 or later (a header read from a file), jq and openssl. CURL names another curl,
# which is how the test fakes GitHub.
set -euo pipefail
umask 077

curl="${CURL:-curl}"
api="${PROBE_API:-https://api.github.com}"
api="${api%/}"
if [ -n "${PROBE_GRAPHQL:-}" ]; then graphql="$PROBE_GRAPHQL"
elif [ "$api" = "https://api.github.com" ]; then graphql="https://api.github.com/graphql"
else graphql="${api%/v3}/graphql"; fi
parent="${PROBE_PARENT:-}" child="${PROBE_CHILD:-}"
wait_s="${PROBE_WAIT:-3}" run="${PROBE_RUN:-$(date -u +%Y%m%dT%H%M%SZ)}"

die() { echo "subissues-probe: $*" >&2; exit 1; }
name='^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$'
[[ "$parent" =~ $name && "$child" =~ $name ]] || die "set PROBE_PARENT and PROBE_CHILD to two repositories, each owner/name"
[ "$parent" != "$child" ] || die "PROBE_PARENT and PROBE_CHILD must be two repositories"
if [ -z "${PROBE_TOKEN:-}" ]; then
  [ -n "${PROBE_APP_ID:-}" ] && [ -r "${PROBE_APP_KEY_FILE:-}" ] ||
    die "set PROBE_APP_ID and PROBE_APP_KEY_FILE (a readable private key), or PROBE_TOKEN"
fi
po="${parent%%/*}" pn="${parent#*/}" co="${child%%/*}" cn="${child#*/}"

work="$(mktemp -d)"
made=() # "<auth file> <owner/name> <issue number>" of every issue opened, for the end
pull=""
# shellcheck disable=SC2329 # the EXIT trap calls it
finish() {
  local m auth repo num
  if [ -z "${PROBE_KEEP:-}" ]; then
    [ -z "$pull" ] || call "$work/auth.p" PATCH "$api/repos/$parent/pulls/$pull" '{"state":"closed"}' >/dev/null || true
    for m in "${made[@]}"; do
      read -r auth repo num <<<"$m"
      call "$auth" PATCH "$api/repos/$repo/issues/$num" '{"state":"closed"}' >/dev/null || true
    done
  fi
  rm -rf "$work"
}
trap finish EXIT

row() { printf '%-3s %-72s %s\n' "$1" "$2" "$3"; }

# call AUTH METHOD URL JSON [curl argument...]: the status on stdout, the reply's body in
# $work/body and its headers in $work/head. AUTH is a header file: the credential never reaches argv.
call() {
  local auth="$1" method="$2" url="$3" data="$4"
  shift 4
  local args=(-sS -o "$work/body" -D "$work/head" -w '%{http_code}' -X "$method"
    -H "@$auth" -H 'Accept: application/vnd.github+json' -H 'X-GitHub-Api-Version: 2022-11-28')
  if [ -n "$data" ]; then
    printf '%s' "$data" >"$work/data"
    args+=(-H 'Content-Type: application/json' --data "@$work/data")
  fi
  : >"$work/body"
  "$curl" "${args[@]}" "$@" "$url" || echo 000
}
# hdr NAME: a header of the last reply, lower-case name.
hdr() { tr -d '\r' <"$work/head" | awk -F': ' -v k="$1" 'tolower($1) == k { v = $2 } END { print v }'; }
# said: the last reply's error message, short.
said() { jq -r '.message // empty' "$work/body" 2>/dev/null | head -c 120; }

b64url() { openssl base64 -A | tr '+/' '-_' | tr -d '='; }
# app_jwt writes the App's JWT (RS256, nine minutes) as $work/auth.app.
app_jwt() {
  local now h p s
  now=$(date +%s)
  h=$(printf '{"alg":"RS256","typ":"JWT"}' | b64url)
  p=$(printf '{"iat":%d,"exp":%d,"iss":"%s"}' "$((now - 60))" "$((now + 540))" "$PROBE_APP_ID" | b64url)
  s=$(printf '%s.%s' "$h" "$p" | openssl dgst -sha256 -sign "$PROBE_APP_KEY_FILE" -binary | b64url)
  printf 'Authorization: Bearer %s.%s.%s\n' "$h" "$p" "$s" >"$work/auth.app"
}
# mint NAME OWNER REPO...: an installation token of OWNER's installation scoped to the named
# repositories, with the factory App's permissions, as the header file $work/auth.NAME. It
# returns 1, saying why on stderr, when GitHub refuses.
mint() {
  local key="$1" owner="$2" st id repos
  shift 2
  if [ -n "${PROBE_TOKEN:-}" ]; then
    printf 'Authorization: Bearer %s\n' "$PROBE_TOKEN" >"$work/auth.$key"
    return 0
  fi
  st=$(call "$work/auth.app" GET "$api/repos/$owner/$1/installation" "")
  [ "$st" = 200 ] || { echo "subissues-probe: no installation of the App on $owner/$1: $st $(said)" >&2; return 1; }
  id=$(jq -r .id "$work/body")
  repos=$(printf '%s\n' "$@" | jq -R . | jq -sc .)
  st=$(call "$work/auth.app" POST "$api/app/installations/$id/access_tokens" \
    "{\"repositories\":$repos,\"permissions\":{\"contents\":\"read\",\"issues\":\"write\",\"pull_requests\":\"write\",\"metadata\":\"read\"}}")
  [ "$st" = 201 ] || { echo "subissues-probe: no token for $owner ($*): $st $(said)" >&2; return 1; }
  jq -r '"Authorization: Bearer " + .token' "$work/body" >"$work/auth.$key"
}

# issue AUTH REPO TITLE opens an issue and sets num and id to its number and its REST id.
num="" id=""
issue() {
  local st
  st=$(call "$1" POST "$api/repos/$2/issues" \
    "$(jq -nc --arg t "subissues-probe $run: $3" '{title: $t, body: "Opened by hack/subissues-probe.sh. Safe to close."}')")
  [ "$st" = 201 ] || die "open an issue in $2: $st $(said)"
  num=$(jq -r .number "$work/body")
  id=$(jq -r .id "$work/body")
  made+=("$1 $2 $num")
}
# add AUTH PARENT_NUMBER CHILD_ID: the status of adding a sub-issue under an issue of PROBE_PARENT,
# with GitHub's message when it refuses.
add() {
  local st
  st=$(call "$1" POST "$api/repos/$parent/issues/$2/sub_issues" "{\"sub_issue_id\":$3}")
  if [ "$st" = 201 ]; then echo 201; else echo "$st $(said)"; fi
}
close_issue() { call "$work/auth.p" PATCH "$api/repos/$parent/issues/$1" '{"state":"closed"}' >/dev/null; }
# etag reads the umbrella's sub-issues list again and prints its ETag.
etag() {
  call "$work/auth.p" GET "$api/repos/$parent/issues/$umbrella/sub_issues?per_page=100" "" >/dev/null
  hdr etag
}
moved() { if [ "$1" = "$2" ]; then echo same; else echo moved; fi; }
settle() { [ "$wait_s" = 0 ] || sleep "$wait_s"; }

# --- Tokens and the baseline -------------------------------------------------------------------
[ -n "${PROBE_TOKEN:-}" ] || app_jwt
mint p "$po" "$pn" || die "no token for $parent"
mint c "$co" "$cn" || die "no token for $child"
owners=different
[ "$po" != "$co" ] || owners=same

st=$(call "$work/auth.p" GET "$api/repos/$parent" "")
[ "$st" = 200 ] || die "read $parent: $st $(said)"
ghes=$(hdr x-github-enterprise-version)
base=$(jq -r .default_branch "$work/body")
pvis=$(jq -r 'if .private then "private" else "public" end' "$work/body")
st=$(call "$work/auth.c" GET "$api/repos/$child" "")
[ "$st" = 200 ] || die "read $child: $st $(said)"
cvis=$(jq -r 'if .private then "private" else "public" end' "$work/body")
row Q0 "repositories" "parent $pvis, child $cvis, owners $owners"

issue "$work/auth.p" "$parent" "umbrella"
umbrella="$num"
issue "$work/auth.p" "$parent" "child, same repository"
kid="$num" kid_id="$id"
issue "$work/auth.p" "$parent" "grandchild, same repository"
grandkid="$num" grandkid_id="$id"
got=$(add "$work/auth.p" "$umbrella" "$kid_id")
row Q0 "add a sub-issue of the same repository" "$got"
[ "$got" = 201 ] || die "the baseline failed: the App needs Issues: write on $parent, and sub-issues on"
row Q0 "add a grandchild of the same repository" "$(add "$work/auth.p" "$kid" "$grandkid_id")"

# --- Q1 and Q2: a sub-issue of another repository, by what the token covers ---------------------
linked=0 answers=""
cross() { # LABEL AUTH
  issue "$work/auth.c" "$child" "child, other repository ($1)"
  got=$(add "$2" "$umbrella" "$id")
  row Q2 "add a sub-issue of the other repository, token covers $1" "$got"
  answers="$answers $1=${got%% *}"
  [ "$got" != 201 ] || linked=$((linked + 1))
}
if [ -n "${PROBE_TOKEN:-}" ]; then
  cross "what PROBE_TOKEN covers" "$work/auth.p"
else
  cross "the parent only" "$work/auth.p"
  cross "the child only" "$work/auth.c"
  if [ "$owners" = same ] && mint both "$po" "$pn" "$cn"; then cross "both" "$work/auth.both"
  else row Q2 "add a sub-issue of the other repository, token covers both" "not tested: one token cannot span two installations"; fi
fi
if [ "$owners" = same ]; then row Q1 "a sub-issue of another owner" "not tested: PROBE_PARENT and PROBE_CHILD share an owner"
elif [ "$linked" -gt 0 ]; then row Q1 "a sub-issue of another owner" "yes"
else row Q1 "a sub-issue of another owner" "no:$answers"; fi

st=$(call "$work/auth.p" GET "$api/repos/$parent/issues/$umbrella/sub_issues?per_page=100" "")
seen=$(jq --arg r "/repos/$child" '[.[] | select(.repository_url | endswith($r))] | length' "$work/body" 2>/dev/null || echo "?")
row Q2 "the parent-only token lists the other repository's children" "$st: $seen of $linked linked"
if [ -n "$ghes" ]; then row Q5 "sub-issues list with no preview header, server $ghes" "$st"
else row Q5 "sub-issues list with no preview header" "not tested: $api is not a GitHub Enterprise Server ($st here)"; fi

# --- Q3: what moves the list's ETag ---------------------------------------------------------------
e0=$(hdr etag)
r0=$(hdr x-ratelimit-remaining)
st=$(call "$work/auth.p" GET "$api/repos/$parent/issues/$umbrella/sub_issues?per_page=100" "" -H "If-None-Match: $e0")
row Q3 "the unchanged list, asked with If-None-Match" "$st, rate limit remaining $r0 then $(hdr x-ratelimit-remaining)"
if [ -n "${PROBE_PR_HEAD:-}" ]; then
  st=$(call "$work/auth.p" POST "$api/repos/$parent/pulls" \
    "$(jq -nc --arg t "subissues-probe $run" --arg h "$PROBE_PR_HEAD" --arg b "$base" --arg k "Fixes #$kid" '{title: $t, head: $h, base: $b, body: $k}')")
  if [ "$st" = 201 ]; then
    pull=$(jq -r .number "$work/body")
    settle
    e1=$(etag)
    row Q3 "ETag after a pull request is linked to a child" "$(moved "$e0" "$e1")"
    e0="$e1"
  else
    row Q3 "ETag after a pull request is linked to a child" "not tested: the pull request was refused: $st $(said)"
  fi
else
  row Q3 "ETag after a pull request is linked to a child" "not tested: PROBE_PR_HEAD is unset"
fi
close_issue "$grandkid"
settle
e1=$(etag)
row Q3 "ETag after a grandchild closes" "$(moved "$e0" "$e1")"
close_issue "$kid"
settle
e2=$(etag)
row Q3 "ETag after a child closes" "$(moved "$e1" "$e2")"

# --- Q4: GraphQL, one field per query so that one refusal hides nothing ----------------------------
# gql LABEL ISSUE FIELDS [curl argument...]: one row; returns 1 when GitHub answered an error.
gql() {
  local label="$1" issue_no="$2" fields="$3" st q
  shift 3
  q="query(\$o:String!,\$n:String!,\$i:Int!){repository(owner:\$o,name:\$n){issue(number:\$i){$fields}} rateLimit{cost nodeCount}}"
  st=$(call "$work/auth.p" POST "$graphql" \
    "$(jq -nc --arg q "$q" --arg o "$po" --arg n "$pn" --argjson i "$issue_no" '{query: $q, variables: {o: $o, n: $n, i: $i}}')" "$@")
  if [ "$st" = 200 ] && jq -e '.data and (.errors | not)' "$work/body" >/dev/null 2>&1; then
    row Q4 "$label" "ok, cost $(jq -r .data.rateLimit.cost "$work/body"), nodes $(jq -r .data.rateLimit.nodeCount "$work/body")"
    return 0
  fi
  row Q4 "$label" "$st $(jq -r '(.errors[0] | "\(.type // "error"): \(.message)") // .message // empty' "$work/body" 2>/dev/null | head -c 160)"
  return 1
}
kids='number title state stateReason url repository{nameWithOwner}'
gql "GraphQL subIssues" "$umbrella" "subIssues(first:50){totalCount nodes{$kids}}" ||
  gql "GraphQL subIssues, with GraphQL-Features: sub_issues" "$umbrella" "subIssues(first:50){totalCount nodes{$kids}}" -H 'GraphQL-Features: sub_issues' || true
gql "GraphQL parent" "$kid" "parent{number repository{nameWithOwner}}" || true
gql "GraphQL subIssuesSummary" "$umbrella" "subIssuesSummary{total completed percentCompleted}" || true
gql "GraphQL closedByPullRequestsReferences" "$kid" \
  "closedByPullRequestsReferences(first:5,includeClosedPrs:true){nodes{number state url repository{nameWithOwner}}}" || true
gql "GraphQL tree, 2 levels of 100" "$umbrella" "subIssues(first:100){nodes{$kids subIssues(first:100){nodes{$kids}}}}" || true
gql "GraphQL tree, 3 levels of 50" "$umbrella" \
  "subIssues(first:50){nodes{$kids subIssues(first:50){nodes{$kids subIssues(first:50){nodes{$kids}}}}}}" || true

echo "subissues-probe: run $run done on $api"
