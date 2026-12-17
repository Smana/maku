#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
#
# hack/subissues-probe.sh against a fake curl: the table it prints for a GitHub that links a
# sub-issue of another repository only for a token covering both, moves the list's ETag when a
# child closes or a pull request is linked but not when a grandchild closes, and refuses one
# GraphQL field. No credential reaches a command line, and every issue opened is closed.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
mkdir "$tmp/state"
echo 0 >"$tmp/state/issues"; echo 0 >"$tmp/state/etag"; : >"$tmp/state/links"; : >"$tmp/argv"; : >"$tmp/calls"
openssl genrsa -out "$tmp/key.pem" 2048 2>/dev/null

cat >"$tmp/curl" <<'FAKE'
#!/usr/bin/env bash
# A GitHub in files: $FAKE/state holds the issue counter, the list's ETag version and the links.
set -euo pipefail
echo "$*" >>"$FAKE/argv"
out="" head="" method=GET auth="" data="" url="" inm="" features=""
while [ $# -gt 0 ]; do
  case "$1" in
    -o) out="$2"; shift 2 ;;
    -D) head="$2"; shift 2 ;;
    -X) method="$2"; shift 2 ;;
    -w) shift 2 ;;
    --data) data=$(cat "${2#@}"); shift 2 ;;
    -H) case "$2" in
          @*) auth=$(cat "${2#@}") ;;
          "If-None-Match: "*) inm="${2#If-None-Match: }" ;;
          "GraphQL-Features: "*) features="${2#GraphQL-Features: }" ;;
        esac; shift 2 ;;
    -*) shift ;;
    *) url="$1"; shift ;;
  esac
done
s="$FAKE/state"
path="${url#https://api.github.test}"
echo "$method $path" >>"$FAKE/calls"
covers="${auth#Authorization: Bearer tok:}" # the repositories a minted token names, +-joined
answer() { printf '%s\n' "${3:-}" >"$head"; printf '%s' "$2" >"$out"; printf '%s' "$1"; exit 0; }
bump() { echo $(($(cat "$s/etag") + 1)) >"$s/etag"; }
case "$method $path" in
  "GET /repos/"*"/installation") case "$auth" in "Authorization: Bearer "*.*.*) answer 200 '{"id":7}' ;; *) answer 401 '{"message":"Bad credentials"}' ;; esac ;;
  "POST /app/installations/7/access_tokens") answer 201 "$(jq -c '{token: ("tok:" + (.repositories | join("+")))}' <<<"$data")" ;;
  "GET /repos/acme/a"|"GET /repos/acme/b") answer 200 '{"private":true,"default_branch":"main"}' ;;
  "POST /repos/acme/"*"/issues")
    n=$(($(cat "$s/issues") + 1)); echo "$n" >"$s/issues"
    repo="${path#/repos/acme/}"; echo "${repo%%/*}" >"$s/repo.$((1000 + n))"
    answer 201 "{\"number\":$n,\"id\":$((1000 + n))}" ;;
  "POST /repos/acme/a/issues/"*"/sub_issues")
    kid=$(jq -r .sub_issue_id <<<"$data"); from=$(cat "$s/repo.$kid")
    case "+$covers+" in *"+a+"*) ;; *) answer 404 '{"message":"Not Found"}' ;; esac
    case "+$covers+" in *"+$from+"*) ;; *) answer 422 '{"message":"The sub-issue is not accessible"}' ;; esac
    up="${path#/repos/acme/a/issues/}"; echo "${up%%/*} $((kid - 1000)) $from" >>"$s/links"; bump
    answer 201 '{}' ;;
  "GET /repos/acme/a/issues/1/sub_issues?per_page=100")
    tag="W/\"v$(cat "$s/etag")\""
    [ "$inm" != "$tag" ] || answer 304 '' "ETag: $tag"$'\r\n'"X-RateLimit-Remaining: 4990"$'\r'
    answer 200 "$(awk '$1 == 1 { printf "%s{\"number\":%s,\"repository_url\":\"https://api.github.test/repos/acme/%s\"}", sep, $2, $3; sep = "," } BEGIN { printf "[" } END { printf "]" }' "$s/links")" \
      "ETag: $tag"$'\r\n'"X-RateLimit-Remaining: 4990"$'\r' ;;
  "PATCH /repos/acme/"*"/issues/"*)
    n="${path##*/}"; repo="${path#/repos/acme/}"; echo "closed ${repo%%/*}#$n" >>"$s/closed"
    # Only a direct child of the umbrella moves the umbrella's list.
    if [ "${repo%%/*}" = a ] && grep -q "^1 $n a\$" "$s/links"; then bump; fi
    answer 200 '{}' ;;
  "POST /repos/acme/a/pulls") bump; answer 201 '{"number":50}' ;;
  "PATCH /repos/acme/a/pulls/50") echo "closed pull 50" >>"$s/closed"; answer 200 '{}' ;;
  "POST /graphql")
    q=$(jq -r .query <<<"$data")
    case "$q" in
      *closedByPullRequestsReferences*) answer 200 '{"data":{"repository":{"issue":null}},"errors":[{"type":"FORBIDDEN","message":"Resource not accessible by integration"}]}' ;;
      *"subIssues(first:50){nodes"*) answer 200 '{"data":{"repository":{"issue":{}},"rateLimit":{"cost":26,"nodeCount":127550}}}' ;;
      *) answer 200 '{"data":{"repository":{"issue":{}},"rateLimit":{"cost":1,"nodeCount":50}}}' ;;
    esac ;;
esac
answer 500 "{\"message\":\"the fake has no answer for $method $path ($features)\"}"
FAKE
chmod +x "$tmp/curl"

probe() {
  FAKE="$tmp" CURL="$tmp/curl" PROBE_API=https://api.github.test PROBE_WAIT=0 PROBE_RUN=test \
    PROBE_PARENT=acme/a PROBE_CHILD=acme/b "$@" bash "$here/subissues-probe.sh"
}
out=$(probe env PROBE_APP_ID=42 PROBE_APP_KEY_FILE="$tmp/key.pem" PROBE_PR_HEAD=probe/linked)
want='Q0  repositories                                                             parent private, child private, owners same
Q0  add a sub-issue of the same repository                                   201
Q0  add a grandchild of the same repository                                  201
Q2  add a sub-issue of the other repository, token covers the parent only    422 The sub-issue is not accessible
Q2  add a sub-issue of the other repository, token covers the child only     404 Not Found
Q2  add a sub-issue of the other repository, token covers both               201
Q1  a sub-issue of another owner                                             not tested: PROBE_PARENT and PROBE_CHILD share an owner
Q2  the parent-only token lists the other repository'"'"'s children              200: 1 of 1 linked
Q5  sub-issues list with no preview header                                   not tested: https://api.github.test is not a GitHub Enterprise Server (200 here)
Q3  the unchanged list, asked with If-None-Match                             304, rate limit remaining 4990 then 4990
Q3  ETag after a pull request is linked to a child                           moved
Q3  ETag after a grandchild closes                                           same
Q3  ETag after a child closes                                                moved
Q4  GraphQL subIssues                                                        ok, cost 1, nodes 50
Q4  GraphQL parent                                                           ok, cost 1, nodes 50
Q4  GraphQL subIssuesSummary                                                 ok, cost 1, nodes 50
Q4  GraphQL closedByPullRequestsReferences                                   200 FORBIDDEN: Resource not accessible by integration
Q4  GraphQL tree, 2 levels of 100                                            ok, cost 1, nodes 50
Q4  GraphQL tree, 3 levels of 50                                             ok, cost 26, nodes 127550
subissues-probe: run test done on https://api.github.test'
if [ "$out" != "$want" ]; then printf 'got:\n%s\nwant:\n%s\n' "$out" "$want"; exit 1; fi

# No credential on a command line: neither a minted token nor the App's JWT.
if grep -qE 'tok:|Bearer' "$tmp/argv"; then echo "FAIL: a credential reached curl's arguments" >&2; exit 1; fi
# Everything opened is closed again: three issues in each repository, and the pull request.
for c in "closed a#1" "closed a#2" "closed a#3" "closed b#4" "closed b#5" "closed b#6" "closed pull 50"; do
  grep -qxF "$c" "$tmp/state/closed" || { echo "FAIL: not closed at the end: $c" >&2; exit 1; }
done

# One token for every call: question 2 has one row, and no token is minted.
echo 0 >"$tmp/state/issues"; echo 0 >"$tmp/state/etag"; : >"$tmp/state/links"; : >"$tmp/calls"
out=$(probe env PROBE_TOKEN=tok:a+b)
grep -qF 'token covers what PROBE_TOKEN covers 201' <<<"$out" || { printf 'FAIL: the PROBE_TOKEN row:\n%s\n' "$out" >&2; exit 1; }
grep -qF 'not tested: PROBE_PR_HEAD is unset' <<<"$out" || { echo "FAIL: no pull request without PROBE_PR_HEAD" >&2; exit 1; }
if grep -q access_tokens "$tmp/calls"; then echo "FAIL: PROBE_TOKEN still minted a token" >&2; exit 1; fi

# It refuses to start without its repositories or a credential, before any call.
: >"$tmp/calls"
if FAKE="$tmp" CURL="$tmp/curl" bash "$here/subissues-probe.sh" 2>/dev/null; then echo "FAIL: ran with no repository" >&2; exit 1; fi
if FAKE="$tmp" CURL="$tmp/curl" PROBE_PARENT=acme/a PROBE_CHILD=acme/b bash "$here/subissues-probe.sh" 2>/dev/null; then echo "FAIL: ran with no credential" >&2; exit 1; fi
[ ! -s "$tmp/calls" ] || { echo "FAIL: called GitHub before checking its inputs" >&2; exit 1; }
echo "subissues-probe: ok"
