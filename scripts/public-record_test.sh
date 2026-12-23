#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# scripts/public-record.py against a fake gh: only the agents App's pull requests are counted as written,
# only the factory App's comments are read, a bot's own merge or approval and an approval of an older commit
# are nobody's agreement, a merge Maku made of a commit a person had already approved is not one without a person,
# a merge GitHub names nobody for stops it unless a person approved it, a drill is
# never an earned merge, an unpriced task stays unpriced, a private repository stops it, and a second run in
# the same month replaces the entry.
set -euo pipefail
cd "$(dirname "$0")/.."
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
expect() { [ "$1" = "$2" ] || { echo "FAIL: $3: got $1, want $2" >&2; exit 1; }; }

cat > "$tmp/sources.json" <<'JSON'
{"agents": "agents[bot]", "factory": "factory[bot]", "since": "2026-10-01", "repositories": ["o/r"]}
JSON
# pr NUMBER AUTHOR MERGED_AT HEAD LABEL...
pr() {
  local n=$1 user=$2 merged=$3 head=$4; shift 4
  jq -n --argjson n "$n" --arg u "$user" --arg m "$merged" --arg h "$head" '{number: $n, user: {login: $u}, state: "closed",
    created_at: "2026-10-05T00:00:00Z", merged_at: (if $m == "" then null else $m end), head: {sha: $h},
    labels: ($ARGS.positional | map({name: .}))}' --args "$@"
}
# comment ID ISSUE AUTHOR BODY
comment() {
  jq -n --argjson id "$1" --arg i "https://api.github.com/repos/o/r/issues/$2" --arg u "$3" --arg b "$4" \
    '{id: $id, issue_url: $i, user: {login: $u}, created_at: "2026-10-06T00:00:00Z", body: $b}'
}
shadow() { printf 'agent-factory-decision head=%s class=%s decision=shadow:shadow_would_arm' "$1" "$2"; }
end() { printf 'Spent: %s\n<!-- agent-factory scope=x event=end-%s -->' "$1" "$2"; }
{
  pr 1 'agents[bot]' 2026-10-06T00:00:00Z aaa
  pr 2 'agents[bot]' 2026-10-06T00:00:00Z bbb
  pr 3 'agents[bot]' 2026-10-06T00:00:00Z ccc factory/auto-merged:docs
  pr 4 'agents[bot]' 2026-10-06T00:00:00Z ddd factory/auto-merged:docs
  pr 5 'factory[bot]' 2026-10-07T00:00:00Z eee factory/revert-of:#4 factory/drill
  pr 6 'agents[bot]' '' fff
  pr 7 'someone' 2026-10-06T00:00:00Z abc
  pr 8 'agents[bot]' 2026-10-06T00:00:00Z ab8 factory/approved-merge
  pr 9 'renovate[bot]' 2026-10-06T00:00:00Z ab9
  pr 10 'renovate[bot]' 2026-10-06T00:00:00Z ac0
  pr 11 'agents[bot]' 2026-10-06T00:00:00Z ac1 factory/approved-merge
  pr 12 'agents[bot]' 2026-10-06T00:00:00Z ac2 factory/approved-merge
  pr 13 'agents[bot]' 2026-10-06T00:00:00Z ac3 factory/auto-merged:t-before
  pr 14 'agents[bot]' 2026-10-06T00:00:00Z ac4 factory/auto-merged:t-after
  pr 15 'agents[bot]' 2026-10-06T00:00:00Z ac5 factory/auto-merged:t-older
  pr 16 'agents[bot]' 2026-10-06T00:00:00Z ac6 factory/auto-merged:t-bot
  pr 17 'renovate[bot]' 2026-10-06T00:00:00Z ac7
} | jq -s . > "$tmp/pulls.json"
# shellcheck disable=SC2016 # the dollars are prices
{
  comment 1 1 'factory[bot]' "$(shadow aaa docs)"
  comment 2 2 'factory[bot]' "$(shadow b00 docs)"
  comment 3 7 'factory' "$(shadow abc docs)"
  comment 4 101 'factory[bot]' "$(end '$1.00 (10 calls)' 'done')"
  comment 5 102 'factory[bot]' "$(end 'at least $3.00 (9 calls)' escalated)"
  comment 6 103 'factory[bot]' "$(end '120k tokens' 'done')"
  comment 7 104 'someone' "$(end '$99.00 (1 call)' 'done')"
  comment 8 8 'factory[bot]' "$(shadow ab8 docs)"
  comment 9 9 'factory[bot]' "$(shadow ab9 deps)"
  comment 10 10 'factory[bot]' "$(shadow b10 deps)"
  comment 11 11 'factory[bot]' "$(shadow ac1 docs)"
  comment 12 12 'factory[bot]' "$(shadow ac2 docs)"
  comment 14 14 'factory[bot]' "$(shadow ac4 t-other)"
  comment 17 17 'factory[bot]' "$(shadow ac7 t-botok)"
} | jq -s . > "$tmp/comments.json"
# review COMMIT USER_TYPE SUBMITTED_AT: one approval; every pull request above merged at 2026-10-06T00:00:00Z
review() { printf '[{"state": "APPROVED", "commit_id": "%s", "user": {"type": "%s"}, "submitted_at": "%s"}]' "$@"; }
early=2026-10-05T23:59:00Z
cat > "$tmp/gh" <<EOF2
#!/usr/bin/env bash
case "\$3" in
  repos/o/r) echo '{"private": '"\${PRIVATE:-false}"'}' ;;
  repos/o/r/pulls\?*) cat "$tmp/pulls.json" ;;
  repos/o/r/pulls/8/reviews*) echo '$(review ab8 User $early)' ;;
  repos/o/r/pulls/11/reviews*) echo '$(review old User $early)' ;;
  repos/o/r/pulls/12/reviews*) echo '$(review ac2 Bot $early)' ;;
  repos/o/r/pulls/9/reviews*) if [ "\$NOBODY" = approved ]; then
      echo '$(review ab9 User $early)'; else echo '[]'; fi ;;
  repos/o/r/pulls/9) if [ -n "\${NOBODY:-}" ]; then echo '{"merged_by": null}'; else echo '{"merged_by": {"type": "Bot"}}'; fi ;;
  repos/o/r/pulls/17/reviews*) echo '$(review ac7 User $early)' ;;
  repos/o/r/pulls/10 | repos/o/r/pulls/17) echo '{"merged_by": {"type": "Bot"}}' ;;
  repos/o/r/pulls/13/reviews*) echo '$(review ac3 User $early)' ;;
  repos/o/r/pulls/14/reviews*) echo '$(review ac4 User 2026-10-06T00:00:01Z)' ;;
  repos/o/r/pulls/15/reviews*) echo '$(review old User $early)' ;;
  repos/o/r/pulls/16/reviews*) echo '$(review ac6 Bot $early)' ;;
  repos/o/r/pulls/[0-9]*/reviews*) echo '[]' ;;
  repos/o/r/pulls/[0-9]*) echo '{"merged_by": {"type": "User"}}' ;;
  repos/o/r/issues/comments*) cat "$tmp/comments.json" ;;
  *) echo "unexpected call: \$*" >&2; exit 1 ;;
esac
EOF2
chmod +x "$tmp/gh"
collect() { GH="$tmp/gh" TODAY=$1 python3 -I scripts/public-record.py --sources "$tmp/sources.json" --out "$tmp/out.json" 2>"$tmp/log"; }
get() { jq -c "$1" "$tmp/out.json"; }

collect 2026-10-20
expect "$(get '.months[0].repositories[0]')" '{"name":"o/r","merged":11,"closed":1,"approved":4}' "the agents App's pull requests"
expect "$(get '.months[0].policies[1]')" \
  '{"repository":"o/r","policy":"docs","agreed":2,"changed":1,"by_bot":0,"unattended":1,"drills":1,"reverted":0}' "one type of change"
expect "$(get '.months[0].policies[0]')" \
  '{"repository":"o/r","policy":"deps","agreed":0,"changed":0,"by_bot":1,"unattended":0,"drills":0,"reverted":0}' "a bot's own merges"
alone() { get ".months[0].policies[] | select(.policy == \"$1\") | [.unattended, .agreed, .changed, .by_bot]"; }
expect "$(alone t-before)" '[0,0,0,0]' "a person approved the merged commit before Maku merged it"
expect "$(alone t-after)" '[1,0,0,0]' "an approval after the merge decided nothing"
expect "$(alone t-older)" '[1,0,0,0]' "an approval of an older commit decided nothing"
expect "$(alone t-bot)" '[1,0,0,0]' "a bot's approval is nobody's"
expect "$(get '[.months[0].policies[] | select(.policy == "t-other")]')" '[]' "what Maku merged is not merged by a bot"
expect "$(alone t-botok)" '[0,1,0,0]' "a bot's merge of a commit a person approved is that person's decision"
expect "$(get '.months[0].cost')" \
  '{"tasks":3,"unpriced":1,"at_least":1,"median_finished_usd":1.0,"spent_usd":4.0,"unfinished_share":0.75}' "the cost"

cp "$tmp/out.json" "$tmp/first.json"
collect 2026-10-20
cmp -s "$tmp/first.json" "$tmp/out.json" || { echo "FAIL: two runs on one day differ" >&2; exit 1; }
collect 2026-11-02
expect "$(get '[.months[].month]')" '["2026-11","2026-10"]' "a new month goes first and the old one stays"

jq '[.[] | select(.id != 4 and .id != 5)]' "$tmp/comments.json" > "$tmp/c2.json" && mv "$tmp/c2.json" "$tmp/comments.json"
collect 2026-11-03
expect "$(get '.months[0].cost | [.median_finished_usd, .spent_usd, .unfinished_share]')" '[null,null,null]' "no price is not zero"

if PRIVATE=true collect 2026-11-04; then echo "FAIL: a private repository was read" >&2; exit 1; fi
grep -q 'o/r is private' "$tmp/log" || { echo "FAIL: the refusal does not name the repository" >&2; exit 1; }

rm "$tmp/out.json"
if NOBODY=unknown collect 2026-11-05; then echo "FAIL: a merge by nobody was counted" >&2; exit 1; fi
grep -q 'repos/o/r/pulls/9: GitHub does not say who merged it' "$tmp/log" || { echo "FAIL: the refusal does not name the pull request: $(cat "$tmp/log")" >&2; exit 1; }
[ ! -e "$tmp/out.json" ] || { echo "FAIL: a stopped run wrote the record" >&2; exit 1; }
NOBODY=approved collect 2026-11-06
expect "$(get '.months[0].policies[0] | [.agreed, .by_bot]')" '[1,0]' "a person's approval says who decided"
echo "==> public-record_test: ok"
