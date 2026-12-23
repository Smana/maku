#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# scripts/public-record.py against a fake gh: only the agents App's pull requests are counted as written,
# only the factory App's comments are read, a bot's own merge or approval and an approval of an older commit
# are nobody's agreement, a merge Maku made of a commit a person had already approved is not one without a person,
# a merge GitHub names nobody for stops it unless a person approved it, a drill is
# never an earned merge, an unpriced task stays unpriced, a task counts under the workflow it started in, a workflow
# with too few tasks has counts and no figure, a private repository stops it, and a second run in the same month
# replaces the entry. It counts every example of internal/factory/evidence/testdata as the factory does.
set -euo pipefail
cd "$(dirname "$0")/.."
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
expect() { [ "$1" = "$2" ] || { echo "FAIL: $3: got $1, want $2" >&2; exit 1; }; }

cat > "$tmp/sources.json" <<'JSON'
{"agents": "agents[bot]", "factory": "factory[bot]", "merger": "merger[bot]", "maintainers": ["Maintainer"], "since": "2026-10-01", "repositories": ["o/r"]}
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
decision() { printf '<!-- agent-factory-decision head=%s class=%s decision=%s -->' "$@"; }
shadow() { decision "$1" "$2" shadow:shadow_would_arm; }
# would HEAD CLASS: the comment that judged a pull request before the decision records
# shellcheck disable=SC2016 # the backticks are markdown
would() { printf 'would auto-merge: `%s`\n<!-- agent-factory scope=x event=would-arm-1 head=%s -->' "$2" "$1"; }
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
  pr 9 'renovate[bot]' 2026-10-06T00:00:00Z ab9 factory/merged:deps
  pr 10 'renovate[bot]' 2026-10-06T00:00:00Z ac0
  pr 11 'agents[bot]' 2026-10-06T00:00:00Z ac1 factory/approved-merge
  pr 12 'agents[bot]' 2026-10-06T00:00:00Z ac2 factory/approved-merge
  pr 13 'agents[bot]' 2026-10-06T00:00:00Z ac3 factory/auto-merged:t-before
  pr 14 'agents[bot]' 2026-10-06T00:00:00Z ac4 factory/auto-merged:t-after
  pr 15 'agents[bot]' 2026-10-06T00:00:00Z ac5 factory/auto-merged:t-older
  pr 16 'agents[bot]' 2026-10-06T00:00:00Z ac6 factory/auto-merged:t-bot
  pr 17 'renovate[bot]' 2026-10-06T00:00:00Z ac7
  for n in 20 21 22 23 24; do pr $n 'renovate[bot]' 2026-10-06T00:00:00Z "b$n" factory/merged:images; done
  pr 25 'someone' 2026-10-08T00:00:00Z b25 'factory/follow-up-of:#24'
  pr 26 'agents[bot]' 2026-10-06T00:00:00Z b26
  pr 27 'someone' 2026-10-08T00:00:00Z b27 'factory/revert-of:#26'
  # judged only by the older would-arm comment
  pr 30 'renovate[bot]' 2026-10-06T00:00:00Z c30 factory/merged:w-bot
  pr 31 'renovate[bot]' 2026-10-06T00:00:00Z c31 factory/merged:w-person
  pr 32 'agents[bot]' 2026-10-06T00:00:00Z c32
  pr 33 'agents[bot]' 2026-10-06T00:00:00Z c33
  pr 34 'agents[bot]' 2026-10-06T00:00:00Z c34
  pr 35 'renovate[bot]' 2026-10-06T00:00:00Z c35
  # a merge a person approved, then reverted: the revert says so in its body only
  pr 36 'agents[bot]' 2026-10-06T00:00:00Z c36 factory/auto-merged:t-rev
  pr 37 'someone' 2026-10-08T00:00:00Z c37 | jq '.title = "Revert \"feat: x\"" | .body = "Reverts o/r#36"'
  # reverted by a drill: the agreement stays
  pr 38 'agents[bot]' 2026-10-06T00:00:00Z c38
  pr 39 'factory[bot]' 2026-10-07T00:00:00Z c39 'factory/revert-of:#38' factory/drill
  # an inconclusive verdict and a follow-up fix nobody merged: still waiting
  pr 40 'renovate[bot]' 2026-10-06T00:00:00Z c40 factory/merged:later
  pr 41 'someone' '' c41 'factory/follow-up-of:#40'
  # the newest verdict counts, and the regression label beats a healthy one
  pr 42 'renovate[bot]' 2026-10-06T00:00:00Z c42 factory/merged:regressed
  pr 43 'renovate[bot]' 2026-10-06T00:00:00Z c43 factory/merged:regressed factory/monitor:regression
  # a bot's merge not labelled as a merge of the type has no outcome
  pr 44 'renovate[bot]' 2026-10-06T00:00:00Z c44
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
  for n in 20 21 22 23 24; do
    comment $((n * 10)) $n 'factory[bot]' "$(shadow "b$n" images)"
    comment $((n * 10 + 1)) $n 'factory[bot]' "<!-- agent-factory scope=x event=monitor-$n verdict=healthy recovered -->"
  done
  comment 260 26 'factory[bot]' "$(shadow b26 docs-links)"
  comment 300 30 'factory[bot]' "$(would c30 w-bot)"
  comment 301 30 'factory[bot]' '<!-- agent-factory scope=x event=monitor-30 verdict=healthy -->'
  comment 310 31 'factory[bot]' "$(would c31 w-person)"
  comment 320 32 'factory[bot]' "$(decision c32 w-refused human:file_protected)"
  comment 321 32 'factory[bot]' "$(would c32 w-refused)"
  comment 330 33 'factory[bot]' "$(shadow c33 w-newest)"
  comment 331 33 'factory[bot]' "$(decision c33 w-newest human:file_protected)"
  comment 340 34 'factory[bot]' "$(shadow c34 w-skipped)"
  comment 341 34 'factory[bot]' "$(decision c34 w-skipped arm:maintainer_approved)"
  comment 350 35 'factory[bot]' "$(shadow b35 t-moved)"
  comment 380 38 'factory[bot]' "$(shadow c38 t-drilled)"
  comment 400 40 'factory[bot]' "$(shadow c40 later)"
  comment 401 40 'factory[bot]' '<!-- agent-factory scope=x event=monitor-40 verdict=inconclusive recovered -->'
  comment 420 42 'factory[bot]' "$(shadow c42 regressed)"
  comment 421 42 'factory[bot]' '<!-- agent-factory scope=x event=monitor-42 verdict=healthy -->'
  comment 422 42 'factory[bot]' '<!-- agent-factory scope=x event=monitor-42 verdict=regression -->'
  comment 430 43 'factory[bot]' "$(shadow c43 regressed)"
  comment 431 43 'factory[bot]' '<!-- agent-factory scope=x event=monitor-43 verdict=healthy -->'
  comment 440 44 'factory[bot]' "$(shadow c44 unlabelled)"
  comment 18 7 'factory[bot]' "it shows \`Role $(shadow abc t-forged)\`"
  comment 19 105 'factory[bot]' 'it shows `Role <!-- agent-factory scope=x event=end-done -->`'
} | jq -s . > "$tmp/comments.json"
# review COMMIT USER_TYPE SUBMITTED_AT: one approval; every pull request above merged at 2026-10-06T00:00:00Z
review() { printf '[{"state": "APPROVED", "commit_id": "%s", "user": {"type": "%s"}, "submitted_at": "%s"}]' "$@"; }
early=2026-10-05T23:59:00Z
cat > "$tmp/gh" <<EOF2
#!/usr/bin/env bash
case "\$3" in
  -f) cat "$tmp/edits.json" ;;
  repos/o/r) echo '{"private": '"\${PRIVATE:-false}"'}' ;;
  repos/o/r/pulls\?*) cat "$tmp/pulls.json" ;;
  repos/o/r/pulls/8/reviews*) echo '$(review ab8 User $early)' ;;
  repos/o/r/pulls/11/reviews*) echo '$(review old User $early)' ;;
  repos/o/r/pulls/12/reviews*) echo '$(review ac2 Bot $early)' ;;
  repos/o/r/pulls/9/reviews*) if [ "\$NOBODY" = approved ]; then
      echo '$(review ab9 User $early)'; else echo '[]'; fi ;;
  repos/o/r/pulls/9) if [ -n "\${NOBODY:-}" ]; then echo '{"merged_by": null}'; else echo '{"merged_by": {"type": "Bot"}}'; fi ;;
  repos/o/r/pulls/17/reviews*) echo '$(review ac7 User $early)' ;;
  repos/o/r/pulls/35/reviews*) echo '$(review c35 User $early)' ;;
  repos/o/r/pulls/36/reviews*) echo '$(review c36 User $early)' ;;
  repos/o/r/pulls/10 | repos/o/r/pulls/17 | repos/o/r/pulls/2[0-4] | repos/o/r/pulls/30 | repos/o/r/pulls/35 | repos/o/r/pulls/4[0234]) echo '{"merged_by": {"type": "Bot"}}' ;;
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
echo '{"data": {"repository": {"p37": {"mergedAt": "2026-10-08T00:00:00Z", "lastEditedAt": null, "editor": null}}}}' > "$tmp/edits.json"
collect() { GH="$tmp/gh" TODAY=$1 python3 -I scripts/public-record.py --sources "$tmp/sources.json" --out "$tmp/out.json" 2>"$tmp/log"; }
get() { jq -c "$1" "$tmp/out.json"; }

collect 2026-10-20
expect "$(get '.months[0].repositories[0]')" '{"name":"o/r","merged":17,"closed":1,"approved":5}' "the agents App's pull requests"
row() { get ".months[0].policies[] | select(.policy == \"$1\") | [.agreed, .changed, .agreed_worst, .by_bot, .unattended, .quiet, .bad, .waiting, .quiet_worst, .drills, .reverted]"; }
expect "$(row docs)" '[2,1,null,0,1,0,0,1,null,1,0]' "one type of change: three decisions are too few for a worst case"
expect "$(row deps)" '[0,0,null,1,0,0,0,1,null,0,0]' "a bot's own merge without a verdict is waiting, never quiet"
expect "$(row images)" '[0,0,null,5,0,4,1,0,0.657408,0,0]' "a later fix makes a quiet merge a wrong one, and five give a worst case"
expect "$(row docs-links)" '[0,0,null,0,0,0,0,0,null,0,0]' "a merge that a person agreed with and that was reverted is not an agreement"
expect "$(row w-bot)" '[0,0,null,1,0,1,0,0,null,0,0]' "a merge judged only by the older would-arm comment is judged"
expect "$(row w-person)" '[1,0,null,0,0,0,0,0,null,0,0]' "a person's merge judged only by the older comment is an agreement"
policies() { get "[.months[0].policies[] | select(.policy == \"$1\")]"; }
expect "$(policies w-refused)" '[]' "a decision record says more than the older comment"
expect "$(policies w-newest)" '[]' "the newest decision record is the gate's judgement"
expect "$(row w-skipped)" '[1,0,null,0,0,0,0,0,null,0,0]' "a record that a person approved hides no judgement"
expect "$(policies t-moved)" '[]' "a person approved another commit than the one judged, and a bot merged it"
expect "$(row t-rev)" '[0,0,null,0,0,0,0,0,null,0,0]' "an approved merge that was reverted is no agreement"
wrong() { get ".months[0].policies[] | select(.policy == \"$1\") | [.undone, .wrong]"; }
expect "$(wrong docs-links)" '[1,1]' "a merge a person made and that was reverted is a wrong call"
expect "$(wrong t-rev)" '[1,1]' "a merge a person approved and that was reverted is a wrong call"
expect "$(wrong t-drilled)" '[0,0]' "a drill is no wrong call"
expect "$(wrong regressed)" '[0,0]' "a merge Maku did not make alone, and that broke the main branch, is no wrong call"
expect "$(wrong images)" '[0,0]' "a merge Maku did not make alone, and that a later fix corrected, is no wrong call"
expect "$(wrong docs)" '[0,0]' "a changed pull request is no wrong call"
expect "$(row t-drilled)" '[1,0,null,0,0,0,0,0,null,0,0]' "a drill's revert keeps the agreement"
expect "$(row later)" '[0,0,null,1,0,0,0,1,null,0,0]' "an inconclusive verdict and an unmerged fix are waiting"
expect "$(row regressed)" '[0,0,null,2,0,0,2,0,null,0,0]' "the newest verdict and the regression label are wrong outcomes"
expect "$(policies unlabelled)" '[]' "a bot's merge not labelled with the type has no outcome"
alone() { get ".months[0].policies[] | select(.policy == \"$1\") | [.unattended, .agreed, .changed, .by_bot]"; }
expect "$(alone t-before)" '[0,0,0,0]' "a person approved the merged commit before Maku merged it"
expect "$(alone t-after)" '[1,0,0,0]' "an approval after the merge decided nothing"
expect "$(alone t-older)" '[1,0,0,0]' "an approval of an older commit decided nothing"
expect "$(alone t-bot)" '[1,0,0,0]' "a bot's approval is nobody's"
expect "$(get '[.months[0].policies[] | select(.policy == "t-other")]')" '[]' "what Maku merged is not merged by a bot"
expect "$(get '[.months[0].policies[] | select(.policy == "t-forged")]')" '[]' "a record inside a line is quoted text"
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

# status WORKFLOW PR: the factory's status comment, which names the workflow the task runs now.
# shellcheck disable=SC2016 # the dollars are prices
status() { printf 'Factory status · done\nWorkflow: %s · up to $5.10\nPR: [#%s](https://github.com/o/r/pull/%s)\n\n<!-- agent-factory issue-status -->' "$1" "$2" "$2"; }
# stepped SCOPE: the comment that says which workflow a task left
# shellcheck disable=SC2016 # the backticks are markdown
stepped() { printf 'Maku stepped this task up from `standard` to `careful`: a failed run.\n\n<!-- agent-factory scope=%s event=profile-escalated-1 -->' "$1"; }
up='careful · stepped up after a failed run'
# quoting TEXT: a factory comment that quotes an agent
quoting() { printf 'The answer:\n\n%s\n\n<!-- agent-factory scope=x event=answer-1 -->' "$1"; }
# shellcheck disable=SC2016 # the dollars are prices, the backticks markdown
{
  cat "$tmp/comments.json"
  for i in 1 2 3 4 5 6 7 8 9 10; do # ten tasks of $1 to $10 in one run or three, six of them on a merged pull request
    comment "3$i" "$((200 + i))" 'factory[bot]' "$(status standard "$((i <= 6 ? 1 : 6))")"
    comment "4$i" "$((200 + i))" 'factory[bot]' "$(end "$([ "$i" != 10 ] || echo 'at least ')\$$i.00 (9 k tokens)" "done-$((i % 2 ? 1 : 3))")"
  done
  comment 49 301 'factory[bot]' "$(stepped x)"
  comment 50 301 'factory[bot]' "$(status "$up" 6)"
  comment 51 301 'factory[bot]' "$(end '$2.00 (9 k tokens)' escalated-4-1)"
  comment 52 302 'factory[bot]' "$(status careful 6)" # not ended
  comment 53 303 'factory[bot]' "$(status careful 6)"
  comment 54 303 'factory[bot]' "$(end '$0.00 (0 tokens)' rejected-0)" # no run started
  comment 55 304 'someone' "$(status careful 1)"
  comment 56 304 'factory[bot]' "$(end '$1.00 (9 k tokens)' done-1)" # its workflow is not public
  comment 57 305 'factory[bot]' "$(status "$up" 1)"
  comment 58 305 'factory[bot]' "$(stepped x)"
  comment 59 305 'factory[bot]' "$(end '120k tokens' done-2)"
  comment 60 306 'factory[bot]' "$(status "$up" 6)" # which workflow it left is not public
  comment 61 306 'factory[bot]' "$(end '$1.00 (9 k tokens)' done-2)"
  comment 62 307 'factory[bot]' "$(stepped y)" # an earlier task on the same issue
  comment 63 307 'factory[bot]' "$(status 'careful · pinned by @someone' 6)"
  comment 64 307 'factory[bot]' "$(end '$2.00 (9 k tokens)' done-1)"
  comment 65 308 'factory[bot]' "$(printf 'Agent factory: this task runs the workflow `quick` (default).\n<!-- agent-factory scope=x event=profile-chosen-1 -->')"
  comment 66 308 'factory[bot]' "$(end '$1.00 (9 k tokens)' done-1)" # before the status comment named a workflow
  chosen='<!-- agent-factory scope=x event=profile-chosen-1 -->'
  comment 67 309 'factory[bot]' "$(quoting "this task runs the workflow \`evil-inline\` $chosen, it said")"
  comment 68 310 'factory[bot]' "$(quoting "> Agent factory: this task runs the workflow \`evil-quoted\`"$'\n'"> $chosen")"
  comment 69 311 'factory[bot]' "$(quoting "Agent factory: this task runs the workflow \`evil-line\`"$'\n'"$chosen")"
  comment 70 312 'factory[bot]' "$(quoting "$(status evil-status 1)")"
  for i in 09 10 11 12; do comment "7$i" "3$i" 'factory[bot]' "$(end '$1.00 (9 k tokens)' done-1)"; done
  comment 80 313 'factory[bot]' "$(quoting "$(end '$1.00 (9 k tokens)' done-1)")" # not ended
} | jq -s 'map(if type == "array" then .[] else . end)' > "$tmp/c3.json" && mv "$tmp/c3.json" "$tmp/comments.json"
collect 2026-11-04
workflow() { get ".months[0].workflows[] | select(.workflow == \"$1\") | [.tasks, .merged, .stepped_up, .stepped_up_merged, .median_usd, .priced, .at_least, .runs_after_first]"; }
expect "$(get '[.months[0].workflows[].workflow]')" '["careful","quick","standard"]' "the workflows"
expect "$(workflow standard)" '[12,7,2,1,5.0,11,1,1.2]' "a task that stepped up counts where it started, with its merge and its cost"
expect "$(workflow careful)" '[1,0,0,0,null,1,0,null]' "only a task that started there, whatever an earlier task on the issue did"
expect "$(workflow quick)" '[1,0,0,0,null,1,0,null]' "the comment that announced the workflow names it too"
expect "$(get '.months[0].workflow_unknown')" 6 "a starting workflow that is not public is never guessed, nor taken from a quoted agent, nor is an end"

if PRIVATE=true collect 2026-11-05; then echo "FAIL: a private repository was read" >&2; exit 1; fi
grep -q 'o/r is private' "$tmp/log" || { echo "FAIL: the refusal does not name the repository" >&2; exit 1; }

rm "$tmp/out.json"
if NOBODY=unknown collect 2026-11-05; then echo "FAIL: a merge by nobody was counted" >&2; exit 1; fi
grep -q 'repos/o/r/pulls/9: GitHub does not say who merged it' "$tmp/log" || { echo "FAIL: the refusal does not name the pull request: $(cat "$tmp/log")" >&2; exit 1; }
[ ! -e "$tmp/out.json" ] || { echo "FAIL: a stopped run wrote the record" >&2; exit 1; }
NOBODY=approved collect 2026-11-06
expect "$(get '.months[0].policies[] | select(.policy == "deps") | [.agreed, .by_bot]')" '[1,0]' "a person's approval says who decided"

# The shared examples, in GitHub's shapes: the same pull requests give the same counts in Go.
examples=internal/factory/evidence/testdata/examples.json
cat > "$tmp/gh" <<EOF2
#!/usr/bin/env bash
case "\$3" in
  -f) cat "$tmp/edits.json" ;;
  repos/o/r) echo '{"private": false}' ;;
  repos/o/r/issues/comments*) cat "$tmp/comments.json" ;;
  repos/o/r/pulls\?*) cat "$tmp/pulls.json" ;;
  repos/o/r/pulls/*/reviews*) n=\${3#repos/o/r/pulls/}; jq --arg n "\${n%%/*}" '.[\$n] // []' "$tmp/reviews.json" ;;
  repos/o/r/pulls/*) jq --arg n "\${3##*/}" '.[\$n]' "$tmp/merged.json" ;;
  *) echo "unexpected call: \$*" >&2; exit 1 ;;
esac
EOF2
ex() { jq --argjson i "$1" --argjson who '{"merger": {"login": "merger[bot]", "type": "Bot"}, "someone": {"login": "someone", "type": "User"},
  "maintainer": {"login": "maintainer", "type": "User"}}' ".[\$i] | $2" "$examples"; }
for i in $(jq 'keys[]' "$examples"); do
  ex "$i" '(.pulls | map({number, user: {login: "agents[bot]"}, state: "closed", title: "x", body: "", created_at: "2026-10-05T00:00:00Z",
      merged_at: .merged, head: {sha: .head}, labels: ((.labels // []) | map({name: .}))})) +
    ((.reverts // []) | map({number, user: {login: "maintainer"}, state: (if .state == "OPEN" then "open" else "closed" end),
      title: "Revert \"x\"", body: "Reverts o/r#\(.of)", created_at: "2026-10-05T00:00:00Z", merged_at: .merged, head: {sha: "ffff"},
      labels: (if .drill then [{name: "factory/drill"}] else [] end)}))' > "$tmp/pulls.json"
  ex "$i" '[.pulls[] | .number as $n | .records | group_by(.at)[] | {issue_url: "https://api.github.com/repos/o/r/issues/\($n)",
    user: {login: (.[0].by // "factory[bot]")}, created_at: .[0].at,
    body: (map("<!-- agent-factory-decision head=\(.head) class=\(.policy // "docs") decision=\(.decision) files=1/0 at=\(.at) proof=passed -->") | join("\n\n"))}]
    | to_entries | map(.value + {id: .key})' > "$tmp/comments.json"
  ex "$i" '[.pulls[] | {key: (.number | tostring), value: (((.requests // []) | map({user: $who[.by], state: "CHANGES_REQUESTED", commit_id: .head, submitted_at: .at})) +
    ((.approvals // []) | map({user: $who[.by], state: "APPROVED", commit_id: .head, submitted_at: .at})))}] | from_entries' > "$tmp/reviews.json"
  ex "$i" '[.pulls[] | select(.by) | {key: (.number | tostring), value: {merged_by: $who[.by]}}] | from_entries' > "$tmp/merged.json"
  ex "$i" '{data: {repository: ([(.reverts // [])[] | {key: "p\(.number)", value: {mergedAt: .merged, lastEditedAt: .edited,
    editor: (if .editor then {__typename: "User", login: .editor} else null end)}}] | from_entries)}}' > "$tmp/edits.json"
  collect 2026-11-03
  expect "$(get '.months[0].policies | map(select(.policy == "docs")) | .[0] // {} | [.agreed // 0, .changed // 0, .wrong // 0]')" \
    "$(ex "$i" '.want | [.agreed // 0, .changed // 0, .wrong // 0]' | jq -c .)" "$(jq -r --argjson i "$i" '.[$i].name' "$examples")"
done

# The breaker's reader of the same sentence (internal/factory/evidence) runs these cases too.
python3 -B - <<'PY'
import importlib.util
import json

spec = importlib.util.spec_from_file_location("record", "scripts/public-record.py")
record = importlib.util.module_from_spec(spec)
spec.loader.exec_module(record)
with open("scripts/testdata/reverts/bodies.json") as f:
    cases = json.load(f)
wrong = [(c["name"], got) for c in cases if (got := record.reverts(c["body"], "Smana/cloud-native-ref")) != c["reverts"]]
if wrong:
    raise SystemExit(f"FAIL: a revert's body is misread: {wrong}")
PY
echo "==> public-record_test: ok"
