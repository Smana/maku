#!/usr/bin/env bash
# scripts/shadow-merge-tally.sh against a fake gh: only the factory's head-pinned would-arm
# comments count, the last one decides, and a merge at another head, a revert or an auto-merge
# is not "merged unchanged". The marker's paused= and capped= (AM4) follow the head.
set -euo pipefail
cd "$(dirname "$0")/.."
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
# The checked-in fixtures predate full bot logins; production and the shared fixture below use them.
export TALLY_FACTORY=ogenki-agent-factory
# shellcheck disable=SC2016 # the backticks are the comment's markdown
wa() { printf '{"author":{"login":"%s"},"createdAt":"%s","body":"would auto-merge: `%s`\\n\\n<!-- agent-factory scope=x event=would-arm-1 head=%s -->"}' "$1" "$2" "$3" "$4"; }
cat > "$tmp/prs.json" <<JSON
[
 {"number":1,"headRefOid":"aaa","mergedBy":{"login":"Smana"},"comments":[$(wa ogenki-agent-factory 2026-10-01T00:00:00Z docs-links aaa)]},
 {"number":2,"headRefOid":"bbb","mergedBy":{"login":"Smana"},"comments":[$(wa app/ogenki-agent-factory 2026-10-01T00:00:00Z docs-links aaa)]},
 {"number":3,"headRefOid":"ccc","mergedBy":{"login":"Smana"},"comments":[$(wa ogenki-agent-factory 2026-10-01T00:00:00Z docs-links bbb),$(wa ogenki-agent-factory 2026-10-02T00:00:00Z docs-links ccc)]},
 {"number":4,"headRefOid":"ddd","mergedBy":{"login":"Smana"},"comments":[$(wa someone 2026-10-01T00:00:00Z docs-links ddd)]},
 {"number":5,"headRefOid":"eee","mergedBy":{"login":"Smana"},"comments":[$(wa ogenki-agent-factory 2026-10-01T00:00:00Z review eee)]},
 {"number":6,"headRefOid":"fff","mergedBy":{"login":"Smana"},"comments":[$(wa ogenki-agent-factory 2026-10-01T00:00:00Z docs-links fff)]},
 {"number":7,"headRefOid":"abc","mergedBy":{"login":"ogenki-agent-merger"},"comments":[$(wa ogenki-agent-factory 2026-10-01T00:00:00Z docs-links abc)]},
 {"number":8,"headRefOid":"999","mergedBy":{"login":"Smana"},"comments":[{"author":{"login":"ogenki-agent-factory"},"createdAt":"2026-10-01T00:00:00Z","body":"would auto-merge: \`docs-links\`\n\n<!-- agent-factory scope=x event=would-arm-1 -->"}]},
 {"number":9,"headRefOid":"ab9","mergedBy":{"login":"Smana"},"comments":[{"author":{"login":"ogenki-agent-factory"},"createdAt":"2026-10-01T00:00:00Z","body":"would auto-merge: \`docs-links\`\n\n<!-- agent-factory scope=x event=would-arm-1 head=ab9 paused=true capped=false -->"}]}
]
JSON
cat > "$tmp/reverts.json" <<'JSON'
[{"body":"Reverts Smana/cloud-native-ref#6","labels":[],"state":"MERGED"},
 {"body":"","labels":[{"name":"factory/revert-of:#1"}],"state":"CLOSED"}]
JSON
cat > "$tmp/gh" <<EOF2
#!/usr/bin/env bash
case "\$*" in *"Revert in:title"*) cat "$tmp/reverts.json" ;; *) cat "$tmp/prs.json" ;; esac
EOF2
chmod +x "$tmp/gh"
out=$(GH="$tmp/gh" scripts/shadow-merge-tally.sh --class docs-links)
want='#1 merged_unchanged
#2 changed
#3 merged_unchanged
#6 reverted
#7 auto_merged
#9 merged_unchanged
merged_unchanged=3 changed=1 reverted=1 auto_merged=1 drill=0'
if [ "$out" != "$want" ]; then printf 'got:\n%s\nwant:\n%s\n' "$out" "$want"; exit 1; fi
if scripts/shadow-merge-tally.sh 2>/dev/null; then echo "--class is required"; exit 1; fi

# The merger's merge on a maintainer's approval of that commit, given before the merge, is an
# agreement; on an approval of an earlier commit or after the merge, or a stranger's, it is not.
approved() { printf '{"number":%s,"headRefOid":"%s","mergedAt":"2026-10-02T00:00:00Z","mergedBy":{"login":"ogenki-agent-merger"},"labels":[{"name":"factory/approved-merge"}],"reviews":[{"state":"APPROVED","authorAssociation":"%s","submittedAt":"%s","commit":{"oid":"%s"}}],"comments":[%s]}' "$1" "$2" "$4" "${5:-2026-10-01T23:00:00Z}" "$3" "$(wa ogenki-agent-factory 2026-10-01T00:00:00Z docs-links "$2")"; }
printf '[%s,%s,%s,%s]' "$(approved 1 aaa aaa OWNER)" "$(approved 2 bbb aaa OWNER)" "$(approved 3 ccc ccc NONE)" "$(approved 4 ddd ddd OWNER 2026-10-02T00:00:30Z)" > "$tmp/approved.json"
printf '#!/usr/bin/env bash\ncase "$*" in *"Revert in:title"*) echo "[]" ;; *) cat "%s/approved.json" ;; esac\n' "$tmp" > "$tmp/gh-approved"
chmod +x "$tmp/gh-approved"
out=$(GH="$tmp/gh-approved" scripts/shadow-merge-tally.sh --class docs-links)
want='#1 merged_unchanged
#2 auto_merged
#3 auto_merged
#4 auto_merged
merged_unchanged=1 changed=0 reverted=0 auto_merged=3 drill=0'
if [ "$out" != "$want" ]; then printf 'got:\n%s\nwant:\n%s\n' "$out" "$want"; exit 1; fi

# A refusal a maintainer then approved, merged by the merger: refused, never "merged unchanged" by a
# person, with or without the merge's own arm:maintainer_approved record (Go's strictness).
rec() { printf '{"author":{"login":"ogenki-agent-factory"},"createdAt":"%s","body":"<!-- agent-factory-decision head=eee class=docs-links decision=%s files=1/3 lines=30/20 shape=ok holdout=n/a oracle=n/a age=n/a evidence=ok paused=false capped=false reviewer=none -->"}' "$1" "$2"; }
refused() { printf '{"number":%s,"headRefOid":"eee","mergedAt":"2026-10-02T00:00:00Z","mergedBy":{"login":"ogenki-agent-merger"},"labels":[{"name":"factory/approved-merge"}],"reviews":[{"state":"APPROVED","authorAssociation":"OWNER","submittedAt":"2026-10-01T23:00:00Z","commit":{"oid":"eee"}}],"comments":[%s]}' "$1" "$2"; }
printf '[%s,%s]' "$(refused 1 "$(rec 2026-10-01T00:00:00Z human:patch_too_large)")" \
  "$(refused 2 "$(rec 2026-10-01T00:00:00Z human:patch_too_large),$(rec 2026-10-01T01:00:00Z arm:maintainer_approved)")" > "$tmp/approved.json"
expect_line='strictness: refused=2 refused_merged_unchanged=0'
out=$(GH="$tmp/gh-approved" scripts/shadow-merge-tally.sh --class docs-links --strictness | tail -1)
if [ "$out" != "$expect_line" ]; then printf 'got:\n%s\nwant:\n%s\n' "$out" "$expect_line"; exit 1; fi

# A hand-off to a maintainer who had already approved (human:maintainer_approved) hides neither the
# would-merge nor the refusal before it: the maintainer's merge at that head counts.
byhand() { printf '{"number":%s,"headRefOid":"eee","mergedAt":"2026-10-02T00:00:00Z","mergedBy":{"login":"Smana"},"comments":[%s,%s]}' "$1" "$(rec 2026-10-01T00:00:00Z "$2")" "$(rec 2026-10-01T01:00:00Z human:maintainer_approved)"; }
printf '[%s,%s]' "$(byhand 1 shadow:shadow_would_arm)" "$(byhand 2 human:patch_too_large)" > "$tmp/approved.json"
out=$(GH="$tmp/gh-approved" scripts/shadow-merge-tally.sh --class docs-links --strictness)
want='#1 merged_unchanged
merged_unchanged=1 changed=0 reverted=0 auto_merged=0 drill=0
reviewer none: merged_unchanged=1 changed=0
strictness: refused=1 refused_merged_unchanged=1'
if [ "$out" != "$want" ]; then printf 'got:\n%s\nwant:\n%s\n' "$out" "$want"; exit 1; fi

# A comment kept up to date holds several decisions: it counts as the same decisions in a comment each.
# What is judged is the last of a policy, and a hand-off's reason is its own decision's.
one() { printf '<!-- agent-factory-decision head=%s class=%s decision=%s files=1/3 lines=%s/20 shape=ok holdout=n/a oracle=n/a age=n/a evidence=ok paused=false capped=false at=2026-10-01T00:00:00Z reviewer=%s -->' "$@"; }
event() { printf '<!-- agent-factory scope=x event=%s -->' "$1"; }
refusal="$(one ddd docs-links arm:armed 30 glm)"$'\n'"$(event human-patch_too_large-1)"
beside="$(one ddd deps human:holdout_red 3 glm)"$'\n'"$(one ddd docs-links shadow:shadow_would_arm 3 glm)"$'\n'"$(event human-holdout_red-1)"
would="$(one eee docs-links shadow:shadow_would_arm 4 kimi)"$'\n'"$(event 'would-arm-1 head=eee paused=false capped=false')"
folds() { # want, then the decisions, oldest first
  local want=$1 out; shift
  for joined in false true; do
    jq -n --argjson joined "$joined" '$ARGS.positional as $d | def c($i; $b): {author: {login: "ogenki-agent-factory"}, createdAt: "2026-10-01T0\($i):00:00Z", body: $b};
      [{number: 1, headRefOid: "eee", mergedAt: "2026-10-02T00:00:00Z", mergedBy: {login: "Smana"},
        comments: (if $joined then [c(0; "Text.\n\n<details>\n\n- one\n" + ($d | join("\n- next\n")))] else [$d | to_entries[] | c(.key; "Text.\n\n" + .value)] end)}]' \
      --args "$@" > "$tmp/approved.json"
    out=$(GH="$tmp/gh-approved" scripts/shadow-merge-tally.sh --class docs-links --strictness --replay lines=10 | grep -v '^#' | paste -sd' ')
    if [ "$out" != "$want" ]; then printf 'joined %s got:\n%s\nwant:\n%s\n' "$joined" "$out" "$want"; exit 1; fi
  done
}
none='merged_unchanged=0 changed=0 reverted=0 auto_merged=0 drill=0'
agreed='merged_unchanged=1 changed=0 reverted=0 auto_merged=0 drill=0 reviewer kimi: merged_unchanged=1 changed=0'
moved='merged_unchanged=0 changed=1 reverted=0 auto_merged=0 drill=0 reviewer glm: merged_unchanged=0 changed=1'
folds "$none replay lines=10: would_arm=0 would_refuse=1 unreplayable=0 strictness: refused=1 refused_merged_unchanged=0" "$refusal"
folds "$agreed replay lines=10: would_arm=1 would_refuse=0 unreplayable=0 strictness: refused=0 refused_merged_unchanged=0" "$refusal" "$would"
folds "$agreed replay lines=10: would_arm=1 would_refuse=0 unreplayable=0 strictness: refused=0 refused_merged_unchanged=0" "$beside" "$would"
folds "$agreed replay lines=10: would_arm=0 would_refuse=1 unreplayable=0 strictness: refused=1 refused_merged_unchanged=0" "$would" "$refusal"
folds "$moved replay lines=10: would_arm=1 would_refuse=0 unreplayable=0 strictness: refused=0 refused_merged_unchanged=0" "$refusal" "$beside"

# A rendered proof's refusal is a class row's: --strictness counts it, a wait it does not.
printf '[%s,%s]' "$(refused 1 "$(rec 2026-10-01T00:00:00Z human:proof_fields)")" \
  "$(refused 2 "$(rec 2026-10-01T00:00:00Z wait:proof_pending)")" > "$tmp/approved.json"
out=$(GH="$tmp/gh-approved" scripts/shadow-merge-tally.sh --class docs-links --strictness | tail -1)
want='strictness: refused=1 refused_merged_unchanged=0'
if [ "$out" != "$want" ]; then printf 'got:\n%s\nwant:\n%s\n' "$out" "$want"; exit 1; fi

# An adopted hand-off's marker names its head and still overrides the record's verdict; two heads
# count once, on the newer record.
handoff() { printf '{"author":{"login":"ogenki-agent-factory"},"createdAt":"%s","body":"<!-- agent-factory scope=x event=human-proof_fields-0 head=%s -->\\n<!-- agent-factory-decision head=%s class=docs-links decision=wait:proof_pending files=1/3 lines=3/20 reviewer=none -->"}' "$1" "$2" "$2"; }
printf '[%s]' "$(refused 1 "$(handoff 2026-10-01T00:00:00Z ddd),$(handoff 2026-10-01T02:00:00Z eee)")" > "$tmp/approved.json"
out=$(GH="$tmp/gh-approved" scripts/shadow-merge-tally.sh --class docs-links --strictness | tail -1)
want='strictness: refused=1 refused_merged_unchanged=0'
if [ "$out" != "$want" ]; then printf 'got:\n%s\nwant:\n%s\n' "$out" "$want"; exit 1; fi

# Renovate's own merge of a judged commit a maintainer had approved is an agreement (the script also
# counts its unapproved ones, which the factory does not: see the --author paragraph).
printf '[{"number":1,"headRefOid":"eee","mergedAt":"2026-10-02T00:00:00Z","mergedBy":{"login":"renovate[bot]"},"reviews":[{"state":"APPROVED","authorAssociation":"OWNER","submittedAt":"2026-10-01T23:00:00Z","commit":{"oid":"eee"}}],"comments":[%s]}]' \
  "$(wa ogenki-agent-factory 2026-10-01T00:00:00Z docs-links eee)" > "$tmp/approved.json"
out=$(GH="$tmp/gh-approved" scripts/shadow-merge-tally.sh --class docs-links --author app/renovate | tail -1)
want='merged_unchanged=1 changed=0 reverted=0 auto_merged=0 drill=0'
if [ "$out" != "$want" ]; then printf 'got:\n%s\nwant:\n%s\n' "$out" "$want"; exit 1; fi

# --author reads another opener's pull requests: Renovate's, judged by WouldArmAdopted comments.
cat > "$tmp/gh-adopted" <<EOF3
#!/usr/bin/env bash
echo "\$*" >> "$tmp/adopted.log"
case "\$*" in *"Revert in:title"*) echo '[]' ;; *) cat scripts/testdata/tally/prs-adopted.json ;; esac
EOF3
chmod +x "$tmp/gh-adopted"
out=$(GH="$tmp/gh-adopted" scripts/shadow-merge-tally.sh --class deps-patch --author app/renovate)
want='#10 merged_unchanged
#11 changed
merged_unchanged=1 changed=1 reverted=0 auto_merged=0 drill=0'
if [ "$out" != "$want" ]; then printf 'got:\n%s\nwant:\n%s\n' "$out" "$want"; exit 1; fi
grep -qF -- '--author app/renovate' "$tmp/adopted.log" || { echo "FAIL: --author reaches the pull request list" >&2; exit 1; }

# An audit of a live policy (CS4) is judged on the head Maku first asked about.
q() { printf '{"author":{"login":"ogenki-agent-factory"},"createdAt":"%s","body":"<!-- agent-factory-decision head=%s class=docs-links decision=human:audit_sample files=1/3 lines=1/9 reviewer=- -->"}' "$1" "$2"; }
printf '[{"number":1,"headRefOid":"aaa","mergedBy":{"login":"Smana"},"comments":[%s]},{"number":2,"headRefOid":"bbb","mergedBy":{"login":"Smana"},"comments":[%s,%s]}]' \
  "$(q 2026-10-01T00:00:00Z aaa)" "$(q 2026-10-01T00:00:00Z aaa)" "$(q 2026-10-02T00:00:00Z bbb)" > "$tmp/audited.json"
printf '#!/usr/bin/env bash\ncase "$*" in *"Revert in:title"*) echo "[]" ;; *) cat "%s/audited.json" ;; esac\n' "$tmp" > "$tmp/gh-audited"; chmod +x "$tmp/gh-audited"
out=$(GH="$tmp/gh-audited" scripts/shadow-merge-tally.sh --class docs-links | sed -n 1,2p)
[ "$out" = '#1 merged_unchanged
#2 changed' ] || { printf 'audits:\n%s\n' "$out"; exit 1; }

# A maintainer's factory/wrong (CS6): a judged merge is no agreement, and an outcome is bad as "wrong".
printf '[{"number":1,"headRefOid":"aaa","mergedAt":"2026-10-02T00:00:00Z","mergedBy":{"login":"Smana"},"labels":[{"name":"factory/wrong"}],"comments":[%s]}]' \
  "$(wa ogenki-agent-factory 2026-10-01T00:00:00Z docs-links aaa)" > "$tmp/approved.json"
out=$(GH="$tmp/gh-approved" scripts/shadow-merge-tally.sh --class docs-links)
want='#1 wrong
merged_unchanged=0 changed=0 reverted=0 auto_merged=0 drill=0'
if [ "$out" != "$want" ]; then printf 'got:\n%s\nwant:\n%s\n' "$out" "$want"; exit 1; fi
printf '#!/usr/bin/env bash\ncase "$*" in *"Revert in:title"*|*follow-up-of*) echo "[]" ;; *) cat "%s/approved.json" ;; esac\n' "$tmp" > "$tmp/gh-wrong"
chmod +x "$tmp/gh-wrong"
out=$(GH="$tmp/gh-wrong" NOW=2026-10-23T00:00:00Z scripts/shadow-merge-tally.sh --class docs-links --outcomes --since 2026-08-01 | sed -n 1p)
if [ "$out" != "#1 mature none wrong" ]; then echo "FAIL: a reported merge is a bad outcome: $out" >&2; exit 1; fi

# Offline proof 7: the bound on fixtures. 0 bad in 28 fails 10%, 0 in 29 passes; 1 in 46 passes;
# immature (merged under followUpWindow ago) and inconclusive merges are left out of the bound. A
# stub gh serves scripts/testdata/tally/, so nothing reaches GitHub.
bound() { python3 -I scripts/clopper-pearson.py "$1" "$2" | awk '{print ($1 < 0.10) ? "pass" : "fail"}'; }
expect() { [ "$1" = "$2" ] || { echo "FAIL: $3: got $1, want $2" >&2; exit 1; }; }
expect "$(bound 0 28)" fail "0 in 28 is not under 10%"
expect "$(bound 0 29)" pass "0 in 29 is under 10%"
expect "$(bound 1 46)" pass "1 in 46 is under 10%"
expect "$(bound 1 45)" fail "1 in 45 is not"
expect "$(bound 2 61)" pass "2 in 61 is under 10%"
export GH_LOG="$tmp/gh.log"
tally() { GH=scripts/testdata/tally/gh-stub.sh NOW=2026-10-23T00:00:00Z scripts/shadow-merge-tally.sh \
  --class dead-links --outcomes --since 2026-08-01 --window 168h; }
out="$(tally)"
expect "$(grep -c '^#' <<<"$out")" 31 "31 merges listed"
expect "$(grep -o 'mature=[0-9]*' <<<"$out")" mature=30 "an immature merge left out"
expect "$(grep -o ' conclusive=[0-9]*' <<<"$out")" " conclusive=29" "the bound's merges: mature and conclusive"
expect "$(grep -o ' inconclusive=[0-9]*' <<<"$out")" " inconclusive=1" "an inconclusive merge counted apart"
expect "$(grep -o 'bad=[0-9]*' <<<"$out")" bad=0 "no bad outcome"
expect "$(grep -o 'widen=[a-z]*' <<<"$out")" widen=yes "0 bad in 29 conclusive mature merges: widen"
out="$(TALLY_FIXTURE=regression tally)"
expect "$(grep -o 'bad=[0-9]*' <<<"$out") $(grep -o 'regression=[0-9]*' <<<"$out")" "bad=1 regression=1" "a regression label is a bad outcome"
expect "$(grep -o 'widen=[a-z]*' <<<"$out")" widen=no "1 bad in 29: no widening"
# A follow-up is a later PR carrying factory/follow-up-of:#<n>, which is not one of the class's merges.
out="$(TALLY_FIXTURE=followup tally)"
expect "$(grep -o 'bad=[0-9]*' <<<"$out") $(grep -o 'follow_up=[0-9]*' <<<"$out")" "bad=1 follow_up=1" "a follow-up label on a later PR is a bad outcome"
expect "$(grep -o 'widen=[a-z]*' <<<"$out")" widen=no "a follow-up blocks widening"
grep -qF 'label:"factory/follow-up-of:#100"' "$GH_LOG" || { echo "FAIL: the follow-up search quotes the label (L11)" >&2; exit 1; }
# A posted regression verdict counts as bad even when its label write failed.
out="$(TALLY_FIXTURE=regcomment tally)"
expect "$(grep -o 'bad=[0-9]*' <<<"$out") $(grep -o 'regression=[0-9]*' <<<"$out")" "bad=1 regression=1" "a regression comment without its label is bad"
# A failed search stops the tally (S-12): read through a process substitution, its failure was lost
# and the tally counted the other search's merges alone, rc 0 and widen=yes.
if out="$(TALLY_FIXTURE=searchfail tally 2>&1)"; then
  echo "FAIL: a failed gh search must fail the tally, got rc 0: $out" >&2; exit 1
fi
# --window is whole hours: anything else is refused, not miscomputed.
for w in 7d 72h30m 168; do
  if GH=scripts/testdata/tally/gh-stub.sh scripts/shadow-merge-tally.sh --class dead-links --outcomes --since 2026-08-01 --window "$w" >/dev/null 2>&1; then
    echo "FAIL: --window $w is refused" >&2; exit 1
  fi
done
grep -qF 'label:"factory/merged:dead-links"' "$GH_LOG" || { echo "FAIL: the search quotes the label (L11)" >&2; exit 1; }
# A drill revert (AM6) is listed apart, never bad: prs-drill.json, reverts-drill.json. #200 is
# healthy, #201 reverted by a factory/drill revert (no verdict: inconclusive), #202 reverted for real.
out="$(TALLY_FIXTURE=drill tally)"
expect "$(grep '^#201' <<<"$out")" "#201 mature none - drill" "a drill-reverted merge is listed as a drill, not reverted"
expect "$(grep -o 'conclusive=.*drill=[0-9]*' <<<"$out")" "conclusive=2 inconclusive=1 bad=1 reverted=1 follow_up=0 regression=0 drill=1" "a drill is counted apart from bad"

# The decision record (AM8-AM10) on prs-decisions.json (merged pull requests, docs-links unless
# said) and reverts-drill.json. The newest factory record of each pull request counts:
#   #21 would-arm a21 files=1/3 lines=12/20 glm-5.3, merged at a21, drill-reverted
#   #22 holdout_red hand-off, then the newer would-arm a22 files=2/3 lines=4/20 glm-5.3, merged at a22
#       (a bound class's record: policygen=4 repogen=7 resolved=, counted like its neighbours)
#   #23 would-arm a23 files=1/3 lines=8/20 kimi-k3, merged at b23 (changed)
#   #24 hand-off patch_too_large a24 files=1/3 lines=30/20, merged at a24
#   #25 hand-off patch_too_large a25 files=-/3 lines=-/20 (diff unread), merged at a25
#   #26 hand-off file_not_allowed a26, merged at b26 (changed)
#   #27 hand-off not_mergeable whose record reads arm:armed files=1/3 lines=5/20, merged at a27
#   #28 class review: left out by --class
#   #29 would-arm a29 files=1/3 lines=3/20 reviewer=- (no model named), merged at a29, reverted
#   #31 armed a31 files=1/3 lines=15/20, merged by the merger
#   #32 a record in someone else's comment: left out
cat > "$tmp/gh-decisions" <<'EOF4'
#!/usr/bin/env bash
case "$*" in *"Revert in:title"*) cat scripts/testdata/tally/reverts-drill.json ;; *) cat scripts/testdata/tally/prs-decisions.json ;; esac
EOF4
chmod +x "$tmp/gh-decisions"
decisions() { GH="$tmp/gh-decisions" scripts/shadow-merge-tally.sh --class docs-links "$@"; }
# Would-arm pull requests: #21 and #22 merged unchanged (#21 a drill too), #23 changed, #29 reverted.
# Per model: glm-5.3 #21 #22; kimi-k3 #23; #29 names none.
out="$(decisions)"
want='#21 merged_unchanged drill
#22 merged_unchanged
#23 changed
#29 reverted
merged_unchanged=2 changed=1 reverted=1 auto_merged=0 drill=1
reviewer glm-5.3: merged_unchanged=2 changed=0
reviewer kimi-k3: merged_unchanged=0 changed=1'
if [ "$out" != "$want" ]; then printf 'got:\n%s\nwant:\n%s\n' "$out" "$want"; exit 1; fi
# --replay: the would-arm and arm decisions (#21 #22 #23 #29 #31) and the patch_too_large ones
# (#24, #25 unread). Not #26 (file_not_allowed) nor #27 (a hand-off, never an arm).
# lines=10: would arm #22(4) #23(8) #29(3); refuse #21(12) #24(30) #31(15); #25 unreplayable.
expect "$(decisions --replay lines=10 | tail -1)" "replay lines=10: would_arm=3 would_refuse=3 unreplayable=1" "--replay lines=10"
# lines=40: all six would arm (#24's files 1 is within its cap of 3).
expect "$(decisions --replay lines=40 | tail -1)" "replay lines=40: would_arm=6 would_refuse=0 unreplayable=1" "--replay lines=40"
# files=1: would arm #21 #23 #29 #31; refuse #22 (files 2) and #24 (lines 30 over its cap of 20).
expect "$(decisions --replay files=1 | tail -1)" "replay files=1: would_arm=4 would_refuse=2 unreplayable=1" "--replay files=1"
# --strictness: refused by a class row #24 #25 (patch_too_large) #26 (file_not_allowed); merged
# unchanged at that head #24 #25. #22's holdout_red is not its newest decision; #27 is not a row's.
expect "$(decisions --strictness | tail -1)" "strictness: refused=3 refused_merged_unchanged=2" "--strictness"
for bad in lines files=x size=3 lines=; do
  if decisions --replay "$bad" >/dev/null 2>&1; then echo "FAIL: --replay $bad is refused" >&2; exit 1; fi
done
# MR1: one comment carries a marker line per policy, the decision's first and then each shadow
# policy that held. Each class reads its own line, once: #40's decision is docs-links' cap, and
# revert's shadow line beside it is revert's would-merge, merged unchanged at a40.
mk() { printf '<!-- agent-factory-decision head=a40 class=%s decision=%s files=1/3 lines=2/20 shape=ok holdout=n/a oracle=n/a age=n/a evidence=ok paused=false capped=%s reviewer=none -->' "$1" "$2" "$3"; }
body="Waits for a human."$'\n\n'"$(mk docs-links human:auto_merge_cap true)"$'\n\n'"$(mk revert shadow:shadow_would_arm false)"$'\n\n'"<!-- agent-factory scope=x event=human-auto_merge_cap-1 -->"
jq -n --arg b "$body" '[{number: 40, headRefOid: "a40", mergedBy: {login: "Smana"},
  comments: [{author: {login: "ogenki-agent-factory"}, createdAt: "2026-10-01T00:00:00Z", body: $b}]}]' > "$tmp/prs-two.json"
cat > "$tmp/gh-two" <<EOF5
#!/usr/bin/env bash
case "\$*" in *"Revert in:title"*) echo '[]' ;; *) cat "$tmp/prs-two.json" ;; esac
EOF5
chmod +x "$tmp/gh-two"
expect "$(GH="$tmp/gh-two" scripts/shadow-merge-tally.sh --class revert | head -2 | paste -sd' ')" \
  "#40 merged_unchanged merged_unchanged=1 changed=0 reverted=0 auto_merged=0 drill=0" "a shadow line beside the decision counts for its class"
expect "$(GH="$tmp/gh-two" scripts/shadow-merge-tally.sh --class docs-links | paste -sd' ')" \
  "merged_unchanged=0 changed=0 reverted=0 auto_merged=0 drill=0" "the decision's own class is not a would-merge"
expect "$(GH="$tmp/gh-two" scripts/shadow-merge-tally.sh --class revert --replay lines=10 | tail -1)" \
  "replay lines=10: would_arm=1 would_refuse=0 unreplayable=0" "the replay reads the class's own line"
# S8/S12/S13: Go reads this same fixture. Both shadow records count once for their own policy;
# shadow_would_require_approval does not count, and the full factory bot login is required.
cat > "$tmp/gh-shared" <<EOF6
#!/usr/bin/env bash
case "\$*" in *"Revert in:title"*) echo '[]' ;; *) cat scripts/testdata/tally/prs-two-policies.json ;; esac
EOF6
chmod +x "$tmp/gh-shared"
for policy in docs-links docs; do
  expect "$(TALLY_FACTORY='ogenki-agent-factory[bot]' GH="$tmp/gh-shared" scripts/shadow-merge-tally.sh --class "$policy" | head -2 | paste -sd' ')" \
    "#40 merged_unchanged merged_unchanged=1 changed=0 reverted=0 auto_merged=0 drill=0" "shared two-policy fixture: $policy"
done
echo ok

# gh prints an App's comments as <app> or app/<app>. The default login still finds them, as long as no
# account of that bare name exists: one that does, or an answer other than 404, stops the tally.
unset TALLY_FACTORY
cat > "$tmp/gh-bare" <<EOF4
#!/usr/bin/env bash
case "\$*" in
  "api users/ogenki-agent-factory") echo "\${USER_ANSWER:-gh: Not Found (HTTP 404)}" >&2; exit "\${USER_EXIT:-1}" ;;
  *"Revert in:title"*) echo '[]' ;;
  *) cat "$tmp/prs.json" ;;
esac
EOF4
chmod +x "$tmp/gh-bare"
out=$(GH="$tmp/gh-bare" scripts/shadow-merge-tally.sh --class docs-links | tail -1)
expect "$out" 'merged_unchanged=4 changed=1 reverted=0 auto_merged=1 drill=0' "the App's comments under the logins gh prints"
if out=$(USER_EXIT=0 GH="$tmp/gh-bare" scripts/shadow-merge-tally.sh --class docs-links 2>&1); then
  echo "FAIL: an account named like the App was counted as the App: $out" >&2; exit 1
fi
grep -q 'is an account of its own' <<<"$out" || { echo "FAIL: the refusal does not say why: $out" >&2; exit 1; }
if USER_ANSWER='gh: HTTP 502' GH="$tmp/gh-bare" scripts/shadow-merge-tally.sh --class docs-links >/dev/null 2>&1; then
  echo "FAIL: an unanswered account check was taken for no account" >&2; exit 1
fi

# A marker counts only at the start of its line: the factory's comment quotes text it did not write.
jq -n --arg d "it shows \`Role $(mk docs-links shadow:shadow_would_arm false)\`" \
  --arg e 'would auto-merge: `docs-links` <!-- agent-factory scope=x event=would-arm-1 head=a41 -->' \
  --arg m 'it shows `Role <!-- agent-factory scope=x event=monitor-1 verdict=regression -->`' \
  'def c($b): {author: {login: "ogenki-agent-factory"}, createdAt: "2026-10-01T00:00:00Z", body: $b};
   [{number: 40, headRefOid: "a40", mergedAt: "2026-10-01T00:00:00Z", labels: [], mergedBy: {login: "Smana"}, comments: [c($d), c($m)]},
    {number: 41, headRefOid: "a41", mergedAt: "2026-10-01T00:00:00Z", labels: [], mergedBy: {login: "Smana"}, comments: [c($e)]}]' > "$tmp/prs-two.json"
export TALLY_FACTORY=ogenki-agent-factory
expect "$(GH="$tmp/gh-two" scripts/shadow-merge-tally.sh --class docs-links)" \
  "merged_unchanged=0 changed=0 reverted=0 auto_merged=0 drill=0" "a marker inside a line is quoted text"
cat > "$tmp/gh-quoted" <<EOF6
#!/usr/bin/env bash
case "\$*" in *"Revert in:title"* | *follow-up-of*) echo '[]' ;; *) cat "$tmp/prs-two.json" ;; esac
EOF6
chmod +x "$tmp/gh-quoted"
expect "$(NOW=2026-12-01T00:00:00Z GH="$tmp/gh-quoted" scripts/shadow-merge-tally.sh --class docs-links --outcomes --since 2026-09-01 | head -1)" \
  "#40 mature none -" "a quoted monitor verdict is not one"
