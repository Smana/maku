# Maku on its own repository, and the public record: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Maku writes small changes to `Smana/maku` without ever being able to merge the code its own promises rest on, and a public page shows, month by month, what its agents did, good or bad.

**Architecture:** A stdlib-only Python script reads public GitHub data through `gh api` and writes `website/data/record.json`; a Hugo shortcode renders it. The protected paths are two policy bindings on the `Repository` object in `ai-native-ref`, the pattern `cloud-native-ref` already uses there.

**Tech Stack:** Python 3 (standard library), bash and jq, `gh`, Hugo 0.168, Kubernetes manifests validated by `maku config validate`.

**Spec:** [`docs/superpowers/specs/2026-12-22-maku-on-maku-design.md`](../specs/2026-12-22-maku-on-maku-design.md). Decisions M1 to M5 are fixed there. Reader pages never cite them.

## Global Constraints

- **Two repositories.** Tasks 1 and 2 are one PR on `Smana/maku` (`feat/public-record`). Task 3 is one PR on `Smana/ai-native-ref`. Tasks 4 and 5 are done by people.
- Conventional Commits, in English, squash-merged. **No `Co-Authored-By` trailer and no "Generated with" line.**
- **Public data only.** The collector refuses a private repository. The room log, cluster metrics and the owner's traffic numbers are not sources, and never enter this repository.
- **A figure that cannot be read is "not measured", never 0. A drill is never an earned merge.** Bad numbers stay on the page.
- Every policy on `Smana/maku` stays in `shadow`. This plan promotes nothing.
- Never run a command with `HOME=...` or `env -i`. `task check` exits 0 before the PR.
- Reader pages: internal links through `{{< relref >}}`, no design ids, no cluster names (`aws-0`, `gcp-0`).

## Verified before planning

Tasks 1 and 2 were built as commits in a scratch clone, on top of the public-trust plan's. The diffs below are those commits; where that plan has not merged yet, only the neighbouring lines of `taskfile.yaml` differ.

| Question | Answer |
|---|---|
| Why does the tally print zeros? | `gh` 2.36.0 returns the App's comments as `ogenki-agent-factory` or `app/ogenki-agent-factory`. The script compares with `ogenki-agent-factory[bot]`. No account of the bare name exists (`GET /users/ogenki-agent-factory` is a 404) |
| Does the fix work on real data? | `deps-patch` on `cloud-native-ref` goes from 0 to 9 unchanged and 2 changed. The new test fails on today's script |
| Are the record's numbers right? | 174 merged since 26 September (58, 59, 57, 0); 76 closed; 1 unattended merge that was not a drill, 2 drills; 34 shadow decisions merged as judged, 5 changed first. Two runs on one day write the same file |
| What do protected paths cover? | Every merge the factory makes. A path protected by any policy of a repository also stops a merge a maintainer approved: `gate_path`, "yours to merge" (`internal/factory/reconciler/arm.go:391-409`) |
| Is the binding valid? | Yes: `scripts/ci/validate-factory-config.sh` of `ai-native-ref` passes with it on both clouds (22 bindings, 18 objects accepted, maku v0.65.0) |
| **Not run** | Anything on a cluster, any agent task, `task check` as a whole |

## Spec deviations

| Spec | Here | Why |
|---|---|---|
| M2: the list lives on the binding, so that a new class inherits it | It lives on two bindings, shared by a YAML anchor | `Repository.spec` has no repository-wide list. The effect is the same: one binding protects the path for the whole repository, and a policy with no binding cannot go live |
| M2: the paths | Adds `api/`, `charts/`, `scripts/`, `internal/factory/config/`, `internal/factory/killswitch/` and the record's own data | The gate reads the config and the CRDs, and an agent must not edit its own results |
| M4: a "what went wrong" part | A short section written by hand in each monthly PR | No label says why something went wrong |

---

### Task 1: The tally counts the factory's decisions again

**Files:**
- Modify: `scripts/shadow-merge-tally.sh` (a function `full_logins`, called where the pull requests are read)
- Test: `scripts/shadow-merge-tally_test.sh` (append)

**Interfaces:**
- Produces: no change to the command line or the output. `TALLY_FACTORY` still overrides the login.

- [ ] **Step 1: Append the failing test** to `scripts/shadow-merge-tally_test.sh`

```diff
--- a/scripts/shadow-merge-tally_test.sh
+++ b/scripts/shadow-merge-tally_test.sh
@@ -181,2 +181,24 @@ for policy in docs-links docs; do
 done
 echo ok
+
+# gh prints an App's comments as <app> or app/<app>. The default login still finds them, as long as no
+# account of that bare name exists: one that does, or an answer other than 404, stops the tally.
+unset TALLY_FACTORY
+cat > "$tmp/gh-bare" <<EOF4
+#!/usr/bin/env bash
+case "\$*" in
+  "api users/ogenki-agent-factory") echo "\${USER_ANSWER:-gh: Not Found (HTTP 404)}" >&2; exit "\${USER_EXIT:-1}" ;;
+  *"Revert in:title"*) echo '[]' ;;
+  *) cat "$tmp/prs.json" ;;
+esac
+EOF4
+chmod +x "$tmp/gh-bare"
+out=$(GH="$tmp/gh-bare" scripts/shadow-merge-tally.sh --class docs-links | tail -1)
+expect "$out" 'merged_unchanged=4 changed=1 reverted=0 auto_merged=1 drill=0' "the App's comments under the logins gh prints"
+if out=$(USER_EXIT=0 GH="$tmp/gh-bare" scripts/shadow-merge-tally.sh --class docs-links 2>&1); then
+  echo "FAIL: an account named like the App was counted as the App: $out" >&2; exit 1
+fi
+grep -q 'is an account of its own' <<<"$out" || { echo "FAIL: the refusal does not say why: $out" >&2; exit 1; }
+if USER_ANSWER='gh: HTTP 502' GH="$tmp/gh-bare" scripts/shadow-merge-tally.sh --class docs-links >/dev/null 2>&1; then
+  echo "FAIL: an unanswered account check was taken for no account" >&2; exit 1
+fi
```

- [ ] **Step 2: Run it to see it fail**

Run: `bash scripts/shadow-merge-tally_test.sh`
Expected: `FAIL: the App's comments under the logins gh prints: got merged_unchanged=0 changed=0 reverted=0 auto_merged=0 drill=0, want merged_unchanged=4 changed=1 reverted=0 auto_merged=1 drill=0`

- [ ] **Step 3: Fix the script**

```diff
--- a/scripts/shadow-merge-tally.sh
+++ b/scripts/shadow-merge-tally.sh
@@ -69,4 +69,25 @@ done
 gh="${GH:-gh}"
 
+# full_logins: the pull requests on stdin, the factory's comments under its full `<app>[bot]` login.
+# gh prints an App's comments as `<app>` or `app/<app>`, and the exact compare below would then count
+# none of them. The bare name is only the App's while no account holds it, so one that does stops the tally.
+full_logins() {
+  local prs bare=${factory%"[bot]"} err
+  # shellcheck disable=SC2016 # jq's variables
+  local rename='(.[].comments[]?.author | select(.login == $from)).login = $to'
+  prs=$(cat)
+  if [[ $factory != "$bare" ]]; then
+    prs=$(jq --arg from "app/$bare" --arg to "$factory" "$rename" <<<"$prs")
+    if jq -e --arg b "$bare" 'any(.[].comments[]?; .author.login == $b)' <<<"$prs" >/dev/null; then
+      if err=$("$gh" api "users/$bare" 2>&1); then
+        echo "$bare is an account of its own: its comments cannot be told from $factory's" >&2; return 1
+      fi
+      [[ $err == *"HTTP 404"* ]] || { echo "could not check who owns $bare: $err" >&2; return 1; }
+      prs=$(jq --arg from "$bare" --arg to "$factory" "$rename" <<<"$prs")
+    fi
+  fi
+  printf '%s\n' "$prs"
+}
+
 # A revert of any merged PR: GitHub's revert body, or the merger's revert-of label (D1).
 reverts_of() {
@@ -94,5 +115,5 @@ if [ -n "$outcomes" ]; then
   merged=$(merged_with factory/merged)
   auto=$(merged_with factory/auto-merged)
-  prs=$(printf '%s\n%s\n' "$merged" "$auto" | jq -s 'add | unique_by(.number)')
+  prs=$(printf '%s\n%s\n' "$merged" "$auto" | jq -s 'add | unique_by(.number)' | full_logins)
   # The follow-up label sits on the later fixing pull request, not on a merge of the class: one
   # quoted search per merge (L11) says which merges were followed up.
@@ -137,4 +158,5 @@ fi
 prs=$("$gh" pr list -R "$repo" --state merged --author "$author" --limit "$limit" \
   --json number,headRefOid,mergedBy,comments)
+prs=$(full_logins <<<"$prs")
 
 jq -r --arg class "$class" --arg repo "$repo" --arg factory "$factory" --arg merger "$merger" \
```

The script stops, rather than guess, when somebody owns the bare name: that person could otherwise write comments that count as the factory's.

- [ ] **Step 4: Run the test, then the real thing**

```bash
bash scripts/shadow-merge-tally_test.sh && shellcheck scripts/shadow-merge-tally*.sh
scripts/shadow-merge-tally.sh --class deps-patch --author app/renovate --repo Smana/cloud-native-ref --limit 120 | tail -2
```

Expected: exit 0, then counts that are not all zero (9 unchanged and 2 changed on 22 December).

- [ ] **Step 5: Commit**

```bash
git add scripts/shadow-merge-tally.sh scripts/shadow-merge-tally_test.sh
git commit -m "fix(scripts): count the factory's decisions under the login gh prints"
```

---

### Task 2: The public record

**Files:**
- Create: `scripts/public-record.py`, `scripts/public-record_test.sh`, `hack/site-data_test.sh`, `website/data/record-sources.json`, `website/data/record.json` (collected), `website/layouts/_shortcodes/record.html`, `website/layouts/_partials/record-headline.html`, `website/content/docs/concepts/record.md`
- Modify: `taskfile.yaml` (`scripts`, `site:check`), `website/assets/css/custom.css` (append), `website/content/docs/concepts/_index.md`

**Interfaces:**
- Produces, for the Compare page plan:
  - the partial `record-headline.html`: the newest month in one sentence;
  - the CSS class `maku-table`, a box in which a wide table scrolls with its first column fixed;
  - `hack/site-data_test.sh`, which that plan extends;
  - `website/data/record.json`: `{"months": [{month, collected, since, repositories: [{name, merged, closed, approved}], policies: [{repository, policy, agreed, changed, unattended, drills, reverted}], cost: {tasks, unpriced, at_least, median_finished_usd, spent_usd, unfinished_share}}]}`, newest first, null for a figure nobody could read.

- [ ] **Step 1: Write the failing test**, `scripts/public-record_test.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# scripts/public-record.py against a fake gh: only the agents App's pull requests are counted as written,
# only the factory App's comments are read, a drill is never an earned merge, an unpriced task stays
# unpriced, a private repository stops it, and a second run in the same month replaces the entry.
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
} | jq -s . > "$tmp/comments.json"
cat > "$tmp/gh" <<EOF2
#!/usr/bin/env bash
case "\$3" in
  repos/o/r) echo '{"private": '"\${PRIVATE:-false}"'}' ;;
  repos/o/r/pulls*) cat "$tmp/pulls.json" ;;
  repos/o/r/issues/comments*) cat "$tmp/comments.json" ;;
  *) echo "unexpected call: \$*" >&2; exit 1 ;;
esac
EOF2
chmod +x "$tmp/gh"
collect() { GH="$tmp/gh" TODAY=$1 python3 -I scripts/public-record.py --sources "$tmp/sources.json" --out "$tmp/out.json" 2>"$tmp/log"; }
get() { jq -c "$1" "$tmp/out.json"; }

collect 2026-10-20
expect "$(get '.months[0].repositories[0]')" '{"name":"o/r","merged":5,"closed":1,"approved":1}' "the agents App's pull requests"
expect "$(get '.months[0].policies[0]')" \
  '{"repository":"o/r","policy":"docs","agreed":1,"changed":1,"unattended":1,"drills":1,"reverted":0}' "one type of change"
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
echo "==> public-record_test: ok"
```

- [ ] **Step 2: Run it to see it fail**

Run: `bash scripts/public-record_test.sh`
Expected: exit 2 and no message (the test keeps the collector's errors in its own log; here Python found no script to run)

- [ ] **Step 3: Write the collector**, `scripts/public-record.py`:

```python
#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
"""Collects Maku's public record from GitHub's public data (docs/concepts/record.md).

    scripts/public-record.py --sources website/data/record-sources.json --out website/data/record.json

Reads each public repository's pull requests and the factory's own comments through `gh api`, and
writes one entry per month: the newest replaces the entry of the same month, older ones stay. A
figure that cannot be read is null, which the page prints as "not measured", never 0.
GH names another gh; TODAY (YYYY-MM-DD) overrides the clock.
"""
import argparse
import concurrent.futures
import datetime
import json
import os
import re
import statistics
import subprocess
import sys

MARK = re.compile(r"<!-- agent-factory .*?event=([a-z_-]+?)(?:-\d+)? ")
END = re.compile(r"event=end-([a-z_]+)")
SPENT = re.compile(r"^Spent: (at least )?\$([0-9]+(?:\.[0-9]+)?) \(", re.M)
UNPRICED = re.compile(r"^Spent: [0-9.]+ ?[kM]? tokens", re.M)
RECORD = re.compile(r"agent-factory-decision head=([0-9a-f]+) class=([a-z0-9-]+) decision=shadow:shadow_would_arm")
REVERT_OF = "factory/revert-of:#"
AUTO = "factory/auto-merged:"


def gh(path):
    out = subprocess.run([os.environ.get("GH", "gh"), "api", "--paginate", path],
                         capture_output=True, text=True, check=False)
    if out.returncode != 0:
        raise SystemExit(f"gh api {path}: {out.stderr.strip()}")
    # --paginate prints one JSON array per page, back to back.
    items, text, dec = [], out.stdout.strip(), json.JSONDecoder()
    while text:
        page, end = dec.raw_decode(text)
        items += page if isinstance(page, list) else [page]
        text = text[end:].lstrip()
    return items


def labels(pr):
    return [label["name"] for label in pr["labels"]]


def read(repo, since):
    if gh(f"repos/{repo}")[0]["private"]:
        raise SystemExit(f"{repo} is private: the record reads public repositories only")
    with concurrent.futures.ThreadPoolExecutor(2) as pool:
        pulls = pool.submit(gh, f"repos/{repo}/pulls?state=all&sort=created&direction=desc&per_page=100")
        comments = pool.submit(gh, f"repos/{repo}/issues/comments?since={since}T00:00:00Z&per_page=100")
        return [p for p in pulls.result() if p["created_at"][:10] >= since], comments.result()


def summarise(repo, pulls, comments, src):
    own = [c for c in comments if c["user"] and c["user"]["login"] == src["factory"]]
    by_number = {}
    for c in sorted(own, key=lambda c: (c["created_at"], c["id"])):
        by_number.setdefault(int(c["issue_url"].rsplit("/", 1)[1]), []).append(c["body"])
    prs = {p["number"]: p for p in pulls}
    written = [p for p in pulls if p["user"]["login"] == src["agents"]]
    drills = {n for n, p in prs.items() if "factory/drill" in labels(p)}
    reverts = {}  # reverted pull request -> True when a drill reverted it
    for p in pulls:
        for name in labels(p):
            if name.startswith(REVERT_OF) and (p["merged_at"] or p["state"] == "open"):
                reverts[int(name[len(REVERT_OF):])] = p["number"] in drills
    policies = {}

    def row(policy):
        return policies.setdefault(policy, {"repository": repo, "policy": policy, "agreed": 0, "changed": 0,
                                            "unattended": 0, "drills": 0, "reverted": 0})
    for n, p in prs.items():
        if not p["merged_at"]:
            continue
        auto = [name[len(AUTO):] for name in labels(p) if name.startswith(AUTO)]
        for policy in auto:
            r = row(policy)
            if n in drills or reverts.get(n) is True:
                r["drills"] += 1
            else:
                r["unattended"] += 1
                r["reverted"] += n in reverts
        newest = {}
        for body in by_number.get(n, []):
            newest.update({policy: head for head, policy in RECORD.findall(body)})
        for policy, head in newest.items():
            if policy not in auto:
                row(policy)["agreed" if p["head"]["sha"] == head else "changed"] += 1
    ends = []
    for n, bodies in by_number.items():
        closing = [b for b in bodies if END.search(b)]
        if n in prs or not closing:
            continue
        body, spent = closing[-1], SPENT.search(closing[-1])
        ends.append({"done": END.search(body)[1] == "done", "usd": float(spent[2]) if spent else None,
                     "floor": bool(spent and spent[1])})
    return {
        "repository": {"name": repo, "merged": sum(bool(p["merged_at"]) for p in written),
                       "closed": sum(p["state"] == "closed" and not p["merged_at"] for p in written),
                       "approved": sum("factory/approved-merge" in labels(p) and bool(p["merged_at"]) for p in written)},
        "policies": [policies[k] for k in sorted(policies)],
        "ends": ends,
    }


def cost(ends):
    priced = [e for e in ends if e["usd"] is not None]
    done = [e["usd"] for e in priced if e["done"]]
    total = sum(e["usd"] for e in priced)
    return {
        "tasks": len(ends), "unpriced": len(ends) - len(priced), "at_least": sum(e["floor"] for e in priced),
        "median_finished_usd": round(statistics.median(done), 2) if done else None,
        "spent_usd": round(total, 2) if priced else None,
        "unfinished_share": round((total - sum(done)) / total, 3) if total else None,
    }


def main():
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("--sources", required=True)
    ap.add_argument("--out", required=True)
    args = ap.parse_args()
    with open(args.sources, encoding="utf-8") as f:
        src = json.load(f)
    today = os.environ.get("TODAY") or datetime.datetime.now(datetime.timezone.utc).date().isoformat()
    with concurrent.futures.ThreadPoolExecutor(4) as pool:
        data = list(pool.map(lambda r: read(r, src["since"]), src["repositories"]))
    parts = [summarise(r, *d, src) for r, d in zip(src["repositories"], data)]
    entry = {"month": today[:7], "collected": today, "since": src["since"],
             "repositories": [p["repository"] for p in parts],
             "policies": [r for p in parts for r in p["policies"]],
             "cost": cost([e for p in parts for e in p["ends"]])}
    months = []
    if os.path.exists(args.out):
        with open(args.out, encoding="utf-8") as f:
            months = json.load(f)["months"]
    months = [entry] + [m for m in months if m["month"] != entry["month"]]
    with open(args.out, "w", encoding="utf-8") as f:
        json.dump({"months": months}, f, indent=2)
        f.write("\n")
    print(f"{args.out}: {entry['month']}, {len(parts)} repositories", file=sys.stderr)


if __name__ == "__main__":
    main()
```

- [ ] **Step 4: Run the test**

Run: `bash scripts/public-record_test.sh`
Expected: `==> public-record_test: ok`

- [ ] **Step 5: Collect the real data**

`website/data/record-sources.json`:

```json
{
  "agents": "ogenki-agents[bot]",
  "factory": "ogenki-agent-factory[bot]",
  "since": "2026-09-26",
  "repositories": ["Smana/ai-native-ref", "Smana/cloud-native-ref", "Smana/headlamp-crossplane-trace", "Smana/maku"]
}
```

```bash
chmod +x scripts/public-record.py scripts/public-record_test.sh
scripts/public-record.py --sources website/data/record-sources.json --out website/data/record.json
jq '.months[0] | {merged: ([.repositories[].merged] | add), alone: ([.policies[].unattended] | add), drills: ([.policies[].drills] | add), cost}' website/data/record.json
```

Expected, on 22 December: 174 merged, 1 alone, 2 drills, a median of 0.77 and `unfinished_share` 0.55. Later runs count more. Open two pull requests behind the numbers and check them by eye.

- [ ] **Step 6: Write the page's failing test**, `hack/site-data_test.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# The Record page is rendered from website/data/record.json: a figure nobody could read is printed as
# "not measured", never 0, and an earlier month stays on the page. It builds a copy of website/ with the
# data changed.
set -euo pipefail
repo=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/web/src" "$tmp/web/preview" "$tmp/docs"
cp -R "$repo/website" "$tmp/website"
rm -rf "$tmp/website/public"
ln -s "$repo/web/src/assets" "$tmp/web/src/assets"
ln -s "$repo/web/preview/media" "$tmp/web/preview/media"
ln -s "$repo/docs/assets" "$tmp/docs/assets"
data="$tmp/website/data"

build() { (cd "$tmp/website" && HUGO_ENABLEGITINFO=false hugo --destination "$tmp/site") > "$tmp/log" 2>&1; }

jq '.months[0].cost.median_finished_usd = null | .months += [.months[0] | .month = "2026-11"]' \
  "$repo/website/data/record.json" > "$data/record.json"
build || { cat "$tmp/log" >&2; exit 1; }
page="$tmp/site/docs/concepts/record/index.html"
grep -q 'Median cost of a finished task: <strong>not measured' "$page" || { echo "FAIL: an unread figure is not shown as not measured" >&2; exit 1; }
grep -q '<li>2026-11: ' "$page" || { echo "FAIL: an earlier month left the page" >&2; exit 1; }
echo "==> site-data_test: ok"
```

Run: `bash hack/site-data_test.sh`
Expected: FAIL, `grep: …/docs/concepts/record/index.html: No such file or directory`

- [ ] **Step 7: Write the page**

`website/layouts/_partials/record-headline.html`:

```html
{{- /* The newest month of data/record.json in one sentence: the homepage and the record page say the same. */ -}}
{{- $m := index hugo.Data.record.months 0 -}}
{{- $merged := 0 }}{{ $closed := 0 -}}
{{- range $m.repositories }}{{ $merged = add $merged .merged }}{{ $closed = add $closed .closed }}{{ end -}}
{{- $alone := 0 }}{{ $drills := 0 -}}
{{- range $m.policies }}{{ $alone = add $alone .unattended }}{{ $drills = add $drills .drills }}{{ end -}}
Since {{ $m.since | time.Format ":date_long" }}, agents wrote {{ $merged }} merged pull requests. <strong>{{ $alone }} merged without a person</strong>, not counting {{ $drills }} made to test the revert. {{ $closed }} more were closed without merging.
```

`website/layouts/_shortcodes/record.html`:

```html
{{- /* Renders data/record.json, newest month first (scripts/public-record.py writes it).
A null figure prints as "not measured", never as 0. */ -}}
{{- $m := index hugo.Data.record.months 0 -}}
{{- $part := .Get 0 -}}
{{- if eq $part "headline" -}}
<p>{{ partial "record-headline.html" .Page }}</p>
{{- else if eq $part "policies" -}}
<div class="maku-table" role="region" aria-label="Merge decisions by type of change" tabindex="0">
<table class="maku-record">
<thead><tr><th scope="col">Type of change</th><th scope="col">Repository</th><th scope="col">Merged alone</th><th scope="col">Of those, reverted</th><th scope="col">In shadow: merged as judged</th><th scope="col">In shadow: changed first</th><th scope="col">Drills</th></tr></thead>
<tbody>
{{- range $m.policies }}
<tr><th scope="row"><code>{{ .policy }}</code></th><td>{{ path.Base .repository }}</td><td>{{ .unattended }}</td><td>{{ .reverted }}</td><td>{{ .agreed }}</td><td>{{ .changed }}</td><td>{{ .drills }}</td></tr>
{{- end }}
</tbody></table></div>
{{- else if eq $part "repositories" -}}
<div class="maku-table" role="region" aria-label="Pull requests by repository" tabindex="0">
<table class="maku-record">
<thead><tr><th scope="col">Repository</th><th scope="col">Merged</th><th scope="col">Of those, merged by Maku after a person approved</th><th scope="col">Closed without merging</th></tr></thead>
<tbody>
{{- range $m.repositories }}
<tr><th scope="row"><a href="https://github.com/{{ .name }}/pulls?q=is%3Apr+is%3Amerged+author%3Aapp%2Fogenki-agents">{{ path.Base .name }}</a></th><td>{{ .merged }}</td><td>{{ .approved }}</td><td>{{ .closed }}</td></tr>
{{- end }}
</tbody></table></div>
{{- else if eq $part "cost" -}}
{{- with $m.cost -}}
<ul>
<li>Median cost of a finished task: <strong>{{ with .median_finished_usd }}${{ lang.FormatNumber 2 . }}{{ else }}not measured{{ end }}</strong>.</li>
<li>Share of the spend that went to tasks that did not finish: <strong>{{ with .unfinished_share }}{{ lang.FormatNumber 0 (mul . 100) }}%{{ else }}not measured{{ end }}</strong>.</li>
<li>{{ .tasks }} tasks ended. {{ sub .tasks .unpriced }} of them carry a price, and only those are counted here; {{ .at_least }} of the prices are a minimum.</li>
</ul>
{{- end -}}
{{- else if eq $part "months" -}}
{{- with after 1 hugo.Data.record.months }}
<ul>
{{- range . }}{{ $n := 0 }}{{ range .repositories }}{{ $n = add $n .merged }}{{ end }}{{ $a := 0 }}{{ $r := 0 }}{{ range .policies }}{{ $a = add $a .unattended }}{{ $r = add $r .reverted }}{{ end }}
<li>{{ .month }}: {{ $n }} merged, {{ $a }} without a person, {{ $r }} of those reverted.</li>
{{- end }}
</ul>
{{- else }}<p>This is the first month.</p>{{ end -}}
{{- else -}}
{{- errorf "record: unknown part %q (%s)" $part .Position -}}
{{- end -}}
```

`website/content/docs/concepts/record.md`:

````markdown
---
title: The public record
linkTitle: Public record
weight: 86
diataxis: explanation
description: "What Maku's agents wrote, what merged without a person, what was reverted and what it cost, collected each month from public GitHub data."
---

{{< record "headline" >}}

Maku's claim is that agents earn the right to merge, one type of change at a time. This page is the evidence so far, good or bad. It covers the public repositories that Maku works on, all run by Maku's maintainer.

## By type of change

A type of change starts **in shadow**: Maku writes down what it would have merged, and a person merges. "Merged as judged" means the person merged that exact commit. "Changed first" means they did not. Only after enough agreement does a maintainer promote the type, and only then can Maku merge it alone.

{{< record "policies" >}}

A **drill** is a merge made to prove that the revert works. It never counts as earned.

## By repository

{{< record "repositories" >}}

## What it cost

{{< record "cost" >}}

The factory writes the price on the issue when a task ends. Early tasks were closed before it did, so their cost is unknown, not zero.

## What went wrong

**December 2026.** Under a recent version of GitHub's command line, the script that maintainers read before a promotion counted none of Maku's decisions: the factory's name comes back in a form it did not expect. It now counts them. The table above is collected separately and was not affected.

## Earlier months

{{< record "months" >}}

## Check it yourself

The numbers come from public pull requests, their labels, and the factory's own comments. Nothing is read from a private log.

```bash
git clone https://github.com/Smana/maku && cd maku
scripts/public-record.py --sources website/data/record-sources.json --out /tmp/record.json
```

It needs the `gh` command line, signed in to any GitHub account.
````

- [ ] **Step 8: Style, menu card and gate**

```diff
--- a/taskfile.yaml
+++ b/taskfile.yaml
@@ -80,4 +80,5 @@ tasks:
     cmds:
       - bash scripts/shadow-merge-tally_test.sh
+      - bash scripts/public-record_test.sh
       - bash scripts/stall-steps_test.sh
       - bash hack/ci-changes_test.sh
@@ -410,4 +411,5 @@ tasks:
       - bash hack/site-check_test.sh
       - bash hack/site-check.sh
+      - bash hack/site-data_test.sh
       - cd website && hugo --gc --minify
 
--- a/website/assets/css/custom.css
+++ b/website/assets/css/custom.css
@@ -2065,2 +2065,56 @@ dialog.maku-diagram-zoom::backdrop {
   }
 }
+
+/* Wide tables scroll in their own box, and the first column stays in view. */
+.content .maku-table {
+  overflow-x: auto;
+  margin-top: 1.5rem;
+  border: 1px solid var(--line);
+  border-radius: 0.5rem;
+}
+.content .maku-table table {
+  display: table;
+  width: 100%;
+  min-width: 62rem;
+  margin: 0;
+  border-collapse: separate;
+  border-spacing: 0;
+  overflow: visible;
+  font-size: 0.875rem;
+}
+.content .maku-table tr {
+  background: none;
+}
+.content .maku-table th,
+.content .maku-table td {
+  border: 0;
+  border-bottom: 1px solid var(--maku-line-subtle);
+  min-width: 9rem;
+}
+.content .maku-table tbody tr:last-child > * {
+  border-bottom: 0;
+}
+.content .maku-table th:first-child {
+  position: sticky;
+  left: 0;
+  z-index: 1;
+  min-width: 7.5rem;
+  max-width: 9rem;
+  border-right: 1px solid var(--line);
+}
+.content .maku-table tbody th {
+  vertical-align: top;
+}
+.content .maku-table td a {
+  color: var(--foreground);
+  text-decoration-color: var(--line);
+}
+.content .maku-table td a:hover {
+  color: var(--blue);
+}
+.content .maku-table table.maku-record {
+  min-width: 40rem;
+}
+.content .maku-record td {
+  text-align: right;
+}
--- a/website/content/docs/concepts/_index.md
+++ b/website/content/docs/concepts/_index.md
@@ -19,4 +19,5 @@ description: "Vocabulary, service architecture, trust boundaries, factory lifecy
   {{< card link="providers/" title="Model providers" subtitle="Data-class separation, per-role provider overrides, and hosted vs self-hosted models." >}}
   {{< card link="routing-and-cost/" title="Model routing & cost" subtitle="Static per-run routing, step-ups, provider aliases, prompt caching economics, metering, and dollar caps." >}}
+  {{< card link="record/" title="The public record" subtitle="What agents wrote, what merged without a person, what was reverted and what it cost, month by month." >}}
   {{< card link="alternatives/" title="Alternatives considered" subtitle="Why each layer's choice won and concrete triggers to reconsider." >}}
 {{< /cards >}}
```

- [ ] **Step 9: Run the checks and look at the page**

```bash
bash hack/site-data_test.sh && shellcheck hack/site-data_test.sh scripts/public-record_test.sh
task docs && task site:check && task scripts
(cd website && hugo server)     # then open /docs/concepts/record/ at 360 px and at 1280 px wide
```

Expected: every command exits 0. At 360 px the tables scroll inside their own box and the page itself does not.

- [ ] **Step 10: Commit and open the PR**

```bash
git add hack/site-data_test.sh scripts/public-record.py scripts/public-record_test.sh taskfile.yaml website
git commit -m "docs: publish what the agents wrote, what merged and what it cost"
task check
```

PR title: `docs: publish the public record of what Maku's agents did`.

---

### Task 3: Protect what the promises rest on (`Smana/ai-native-ref`)

**Files:**
- Modify: `tooling/base/agent-factory/resources/repository-maku.yaml` (its last line)

**Interfaces:**
- Consumes: nothing from Tasks 1 and 2.
- Produces: the YAML anchor `maku-gate-paths`, which any later binding of this repository must use.

- [ ] **Step 1: Replace the last comment with two bindings**

```diff
--- a/tooling/base/agent-factory/resources/repository-maku.yaml
+++ b/tooling/base/agent-factory/resources/repository-maku.yaml
@@ -18,3 +18,21 @@ spec:
     verifyChecks: [check, analyze, harness-test]
     leakScanCheck: check
-  # No binding: catalog policies run in shadow, so every merge stays a maintainer's.
+  # Both in shadow: every merge stays a maintainer's. The bindings exist for their protected paths, which
+  # hold for the whole repository: a pull request that touches one is merged by hand, approved or not. They
+  # are the code the merge gate, the budgets and the credentials rest on. Bind any other policy with them.
+  mergePolicies:
+    - name: docs-links
+      mode: shadow
+      protectedFiles: &maku-gate-paths
+        - '^internal/factory/(reconciler|mergepolicy|filefence|semverdiff|decision|evidence|promote|fence|config)/'
+        - '^internal/factory/(minter|ledger|meter|killswitch)/'
+        - '^internal/(authn|github|httpx|tlsreload|redact|store)/'
+        - '^api/'
+        - '^charts/'
+        - '^(hack|images|scripts)/'
+        - '^(go\.(mod|sum)|taskfile\.yaml|mise\.toml)$'
+        - '(^|/)(package-lock\.json|requirements\.txt)$'
+        - '^website/data/record(-sources)?\.json$'
+    - name: docs
+      mode: shadow
+      protectedFiles: *maku-gate-paths
```

- [ ] **Step 2: Validate**

Run: `bash scripts/ci/validate-factory-config.sh`
Expected: `ok    aws-0: guardrails: 22 bindings within`, the same for `gcp-0`, then `PASS`. The script pins its own `maku`.

- [ ] **Step 3: Commit and open the PR**

```bash
git add tooling/base/agent-factory/resources/repository-maku.yaml
git commit -m "feat(agent-factory): keep Maku's merge, budget and credential code out of every factory merge"
```

- [ ] **Step 4: After Flux has applied it, prove it on one pull request** (a maintainer)

1. Open an issue on `Smana/maku`: "docs(ledger): say in the package comment of `internal/factory/ledger` that a day starts at 00:00 UTC". Label it `factory/ready`.
2. When the pull request is open and its checks are green, approve it. The factory's shared settings have `merge.approveToMerge` on, so an approval would normally merge it.
3. Run `maku policy explain Smana/maku#<number>`.

Expected: the decision is `human` with the reason `gate_path`, and the factory's comment says the merge is yours. If it merges by itself, set the kill switch and open an incident: nothing else in this plan goes on.

---

### Task 4: The first ten issues (a maintainer)

- [ ] **Step 1: Choose ten** of the open issues that fit: documentation, dead links, typos, a small bug whose issue says how to see it. On 22 December #949, #943, #942, #904 and #877 fit. #947, #946, #941, #940, #939 and #944 do not: they concern budgets, the harness or the factory.

- [ ] **Step 2: Make each one ready.** One paragraph on what is wrong, one on what done looks like, and the file if you know it. An issue that needs a protected path is not for an agent.

- [ ] **Step 3: Label two** with `factory/ready`. Label the next when one ends. Five merges a day at most.

- [ ] **Step 4: After ten, count.** Fewer than six merged without a maintainer rewriting them: stop, write down the cause in an issue, fix it first. Otherwise go on.

---

### Task 5: Every month (a maintainer, about ten minutes)

- [ ] **Step 1: Collect**

```bash
git switch -c docs/record-$(date +%Y-%m) origin/main
scripts/public-record.py --sources website/data/record-sources.json --out website/data/record.json
git diff --stat
```

- [ ] **Step 2: Write what went wrong** in `website/content/docs/concepts/record.md`: a revert, a wrong shadow call, a stuck batch, with a link. Nothing went wrong: say so.

- [ ] **Step 3: Open the PR**, `docs: public record for <month>`. A person reads it and merges.

A policy goes live here only through the documented promotion (enough agreed decisions, a passed drill, a merged pull request). When it does, the monthly text says so and links the evidence.

---

## Acceptance

| Spec | Proved by |
|---|---|
| 1. A pull request that touches the ledger is held for a person | Task 3, Step 4 |
| 2. Ten labelled issues have finished, and the page shows them | Task 4, then Task 5 |
| 3. Two runs on one day give the same file | `scripts/public-record_test.sh` |
| 4. The page names the two drills as drills | `scripts/public-record_test.sh`, and the page's "Drills" column |
