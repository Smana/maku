# Record fixes and the Compare page: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The Public record stops presenting Renovate's own merges as a person's agreement, the Compare page is right again and names the two merge gates closest to Maku's, and Maku stops advising a flag that does not exist.

**Architecture:** Corrections to files that exist. The record script reads who merged each judged pull request, one call each, since GitHub's list of pull requests does not say. The Compare page gains a third table from the same data file and shortcode.

**Tech Stack:** Python 3 (standard library), bash and jq, `gh`, Hugo, Go.

**Spec:** none of its own. The small fixes come from the grilling of 2026-12-23 (questions 2, 4 and 13). The rates themselves are in [2026-12-23-measured-error-rates-design.md](../specs/2026-12-23-measured-error-rates-design.md) and [its plan](2026-12-23-measured-error-rates-plan.md), which starts from this one.

## Global Constraints

- One pull request on `Smana/maku`, branch `fix/record-and-compare`. Conventional Commits, in English. **No `Co-Authored-By` trailer and no "Generated with" line.**
- **A figure that cannot be read is "not measured", never 0.** Bad numbers stay on the page, and a correction is dated on the page it corrects.
- Every claim about another product links to that product's own page or file. A GitHub link names a commit.
- Reader pages: internal links through `{{< relref >}}`, no design ids, no cluster names.
- Never run a command with `HOME=...` or `env -i`. `task check` and `task site:check` exit 0 before the pull request.

## Verified before planning

Every diff below was applied together in a scratch worktree at `9fe288c3`, then tested there.

| Question | Answer |
|---|---|
| Does the record overstate agreement? | Yes. `scripts/public-record.py:92` compares commits and never reads who merged. Of 34 "merged as judged", 13 were merged by `renovate[bot]`; of 5 "changed first", 4 were |
| Does the fix work on real data? | Yes. Agreed: `docs` 9 (ai-native-ref) and 4 (headlamp-crossplane-trace), `docs-links` 4, `deps-minor` 3, `deps-patch` 1. By a bot: `deps-minor` 5, `deps-patch` 8. 21 + 13 = 34 |
| Does the gate make the same mistake? | No. `internal/factory/evidence/evidence.go:287` skips a merge that is not a maintainer's |
| Does the new test fail on today's script? | Yes: it reports 3 agreements where 2 are a person's |
| Does `maku policy check` accept `--committed`? | No. `internal/app/maku_policy.go:38-43` defines `--config`, `--repository`, `--output` and `--manifests`. The flag is designed in [2026-11-29-local-policy-check-design.md](../specs/2026-11-29-local-policy-check-design.md), not built |
| Is `mergeGuardrails.minPromotionEvidence` still read? | No: `internal/factory/config/deprecated.go:62` points to `evidence` on each policy |
| Were the Compare sources read again? | Yes, on 2026-12-23: all seven pages answered 200, and each sentence was found. Devin: "does not currently support third-party LLM API keys". gh-aw, line 401 at the commit already pinned: "Merges to the repository default branch are always refused" |
| Which checks passed? | `scripts/public-record_test.sh`, `hack/site-data_test.sh`, `hack/site-stale_test.sh`, `hack/site-check.sh`, `hack/docs.sh`, `hack/claims.sh`, `hack/vocabulary.sh`, `go test ./internal/app -run TestPolicyInit` |
| **Not run** | `task check` as a whole. None of the other products was tried |

---

### Task 1: The record reads who merged

**Files:**
- Modify: `scripts/public-record.py`
- Test: `scripts/public-record_test.sh`
- Modify: `website/layouts/_shortcodes/record.html`, `website/content/docs/concepts/record.md`
- Regenerate: `website/data/record.json`

**Interfaces:**
- Produces: `by_bot` on each entry of `months[].policies[]`, the merges that nobody decided and that Maku had judged ready. `read(repo, src)` returns `(pulls, by_number, people)`, and `by_person(repo, p) -> bool` says whether a person merged `p` or approved its merged commit. Plan 2 extends both.

- [ ] **Step 1: Write the failing test**

````diff
--- a/scripts/public-record_test.sh
+++ b/scripts/public-record_test.sh
@@ -1,8 +1,9 @@
 #!/usr/bin/env bash
 # SPDX-License-Identifier: Apache-2.0
 # scripts/public-record.py against a fake gh: only the agents App's pull requests are counted as written,
-# only the factory App's comments are read, a drill is never an earned merge, an unpriced task stays
-# unpriced, a private repository stops it, and a second run in the same month replaces the entry.
+# only the factory App's comments are read, a bot's own merge or an approval of an older commit is nobody's
+# agreement, a drill is never an earned merge, an unpriced task stays unpriced, a private repository stops
+# it, and a second run in the same month replaces the entry.
 set -euo pipefail
 cd "$(dirname "$0")/.."
 tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
@@ -34,6 +35,9 @@ end() { printf 'Spent: %s\n<!-- agent-factory scope=x event=end-%s -->' "$1" "$2
   pr 6 'agents[bot]' '' fff
   pr 7 'someone' 2026-10-06T00:00:00Z abc
   pr 8 'agents[bot]' 2026-10-06T00:00:00Z ab8 factory/approved-merge
+  pr 9 'renovate[bot]' 2026-10-06T00:00:00Z ab9
+  pr 10 'renovate[bot]' 2026-10-06T00:00:00Z ac0
+  pr 11 'agents[bot]' 2026-10-06T00:00:00Z ac1 factory/approved-merge
 } | jq -s . > "$tmp/pulls.json"
 # shellcheck disable=SC2016 # the dollars are prices
 {
@@ -44,12 +48,20 @@ end() { printf 'Spent: %s\n<!-- agent-factory scope=x event=end-%s -->' "$1" "$2
   comment 5 102 'factory[bot]' "$(end 'at least $3.00 (9 calls)' escalated)"
   comment 6 103 'factory[bot]' "$(end '120k tokens' 'done')"
   comment 7 104 'someone' "$(end '$99.00 (1 call)' 'done')"
+  comment 8 8 'factory[bot]' "$(shadow ab8 docs)"
+  comment 9 9 'factory[bot]' "$(shadow ab9 deps)"
+  comment 10 10 'factory[bot]' "$(shadow b10 deps)"
+  comment 11 11 'factory[bot]' "$(shadow ac1 docs)"
 } | jq -s . > "$tmp/comments.json"
 cat > "$tmp/gh" <<EOF2
 #!/usr/bin/env bash
 case "\$3" in
   repos/o/r) echo '{"private": '"\${PRIVATE:-false}"'}' ;;
-  repos/o/r/pulls*) cat "$tmp/pulls.json" ;;
+  repos/o/r/pulls\?*) cat "$tmp/pulls.json" ;;
+  repos/o/r/pulls/8/reviews*) echo '[{"state": "APPROVED", "commit_id": "ab8", "user": {"type": "User"}}]' ;;
+  repos/o/r/pulls/11/reviews*) echo '[{"state": "APPROVED", "commit_id": "old", "user": {"type": "User"}}]' ;;
+  repos/o/r/pulls/9 | repos/o/r/pulls/10) echo '{"merged_by": {"type": "Bot"}}' ;;
+  repos/o/r/pulls/[0-9]*) echo '{"merged_by": {"type": "User"}}' ;;
   repos/o/r/issues/comments*) cat "$tmp/comments.json" ;;
   *) echo "unexpected call: \$*" >&2; exit 1 ;;
 esac
@@ -59,9 +71,11 @@ collect() { GH="$tmp/gh" TODAY=$1 python3 -I scripts/public-record.py --sources
 get() { jq -c "$1" "$tmp/out.json"; }
 
 collect 2026-10-20
-expect "$(get '.months[0].repositories[0]')" '{"name":"o/r","merged":5,"closed":1,"approved":1}' "the agents App's pull requests"
+expect "$(get '.months[0].repositories[0]')" '{"name":"o/r","merged":6,"closed":1,"approved":2}' "the agents App's pull requests"
+expect "$(get '.months[0].policies[1]')" \
+  '{"repository":"o/r","policy":"docs","agreed":2,"changed":1,"by_bot":0,"unattended":1,"drills":1,"reverted":0}' "one type of change"
 expect "$(get '.months[0].policies[0]')" \
-  '{"repository":"o/r","policy":"docs","agreed":1,"changed":1,"unattended":1,"drills":1,"reverted":0}' "one type of change"
+  '{"repository":"o/r","policy":"deps","agreed":0,"changed":0,"by_bot":1,"unattended":0,"drills":0,"reverted":0}' "a bot's own merges"
 expect "$(get '.months[0].cost')" \
   '{"tasks":3,"unpriced":1,"at_least":1,"median_finished_usd":1.0,"spent_usd":4.0,"unfinished_share":0.75}' "the cost"
 
````

- [ ] **Step 2: Run it and see it fail**

Run: `bash scripts/public-record_test.sh`
Expected: `FAIL: one type of change: got {"repository":"o/r","policy":"docs","agreed":3,…`

- [ ] **Step 3: Read who merged**

````diff
--- a/scripts/public-record.py
+++ b/scripts/public-record.py
@@ -26,6 +26,7 @@ UNPRICED = re.compile(r"^Spent: [0-9.]+ ?[kM]? tokens", re.M)
 RECORD = re.compile(r"agent-factory-decision head=([0-9a-f]+) class=([a-z0-9-]+) decision=shadow:shadow_would_arm")
 REVERT_OF = "factory/revert-of:#"
 AUTO = "factory/auto-merged:"
+APPROVED = "factory/approved-merge"
 
 
 def gh(path):
@@ -46,20 +47,41 @@ def labels(pr):
     return [label["name"] for label in pr["labels"]]
 
 
-def read(repo, since):
+def decided(p, body):
+    """The judged head by policy, for a merged pull request Maku did not merge alone."""
+    auto = [name[len(AUTO):] for name in labels(p) if name.startswith(AUTO)]
+    return {policy: head for head, policy in RECORD.findall(body) if policy not in auto}
+
+
+def by_person(repo, p):
+    """Whether a person merged p, or approved the very commit that was merged. A list of pull requests
+    does not say who merged, so each one is read."""
+    if APPROVED in labels(p):
+        return any(r["state"] == "APPROVED" and r["user"] and r["user"]["type"] == "User" and r["commit_id"] == p["head"]["sha"]
+                   for r in gh(f"repos/{repo}/pulls/{p['number']}/reviews?per_page=100"))
+    by = gh(f"repos/{repo}/pulls/{p['number']}")[0]["merged_by"]
+    return bool(by) and by["type"] == "User"
+
+
+def read(repo, src):
     if gh(f"repos/{repo}")[0]["private"]:
         raise SystemExit(f"{repo} is private: the record reads public repositories only")
+    since = src["since"]
     with concurrent.futures.ThreadPoolExecutor(2) as pool:
         pulls = pool.submit(gh, f"repos/{repo}/pulls?state=all&sort=created&direction=desc&per_page=100")
         comments = pool.submit(gh, f"repos/{repo}/issues/comments?since={since}T00:00:00Z&per_page=100")
-        return [p for p in pulls.result() if p["created_at"][:10] >= since], comments.result()
-
-
-def summarise(repo, pulls, comments, src):
-    own = [c for c in comments if c["user"] and c["user"]["login"] == src["factory"]]
+        pulls = [p for p in pulls.result() if p["created_at"][:10] >= since]
+        own = [c for c in comments.result() if c["user"] and c["user"]["login"] == src["factory"]]
     by_number = {}
     for c in sorted(own, key=lambda c: (c["created_at"], c["id"])):
         by_number.setdefault(int(c["issue_url"].rsplit("/", 1)[1]), []).append(c["body"])
+    judged = [p for p in pulls if p["merged_at"] and decided(p, "\n".join(by_number.get(p["number"], [])))]
+    with concurrent.futures.ThreadPoolExecutor(8) as pool:
+        people = dict(zip([p["number"] for p in judged], pool.map(lambda p: by_person(repo, p), judged)))
+    return pulls, by_number, people
+
+
+def summarise(repo, pulls, by_number, people, src):
     prs = {p["number"]: p for p in pulls}
     written = [p for p in pulls if p["user"]["login"] == src["agents"]]
     drills = {n for n, p in prs.items() if "factory/drill" in labels(p)}
@@ -72,7 +94,7 @@ def summarise(repo, pulls, comments, src):
 
     def row(policy):
         return policies.setdefault(policy, {"repository": repo, "policy": policy, "agreed": 0, "changed": 0,
-                                            "unattended": 0, "drills": 0, "reverted": 0})
+                                            "by_bot": 0, "unattended": 0, "drills": 0, "reverted": 0})
     for n, p in prs.items():
         if not p["merged_at"]:
             continue
@@ -84,12 +106,12 @@ def summarise(repo, pulls, comments, src):
             else:
                 r["unattended"] += 1
                 r["reverted"] += n in reverts
-        newest = {}
-        for body in by_number.get(n, []):
-            newest.update({policy: head for head, policy in RECORD.findall(body)})
-        for policy, head in newest.items():
-            if policy not in auto:
-                row(policy)["agreed" if p["head"]["sha"] == head else "changed"] += 1
+        for policy, head in decided(p, "\n".join(by_number.get(n, []))).items():
+            same = p["head"]["sha"] == head
+            if people[n]:
+                row(policy)["agreed" if same else "changed"] += 1
+            elif same and APPROVED not in labels(p):
+                row(policy)["by_bot"] += 1
     ends = []
     for n, bodies in by_number.items():
         closing = [b for b in bodies if END.search(b)]
@@ -128,7 +150,7 @@ def main():
         src = json.load(f)
     today = os.environ.get("TODAY") or datetime.datetime.now(datetime.timezone.utc).date().isoformat()
     with concurrent.futures.ThreadPoolExecutor(4) as pool:
-        data = list(pool.map(lambda r: read(r, src["since"]), src["repositories"]))
+        data = list(pool.map(lambda r: read(r, src), src["repositories"]))
     parts = [summarise(r, *d, src) for r, d in zip(src["repositories"], data)]
     entry = {"month": today[:7], "collected": today, "since": src["since"],
              "repositories": [p["repository"] for p in parts],
````

- [ ] **Step 4: Run the test and see it pass**

Run: `bash scripts/public-record_test.sh`
Expected: `==> public-record_test: ok`

- [ ] **Step 5: Show the column, and correct the page in public**

````diff
--- a/website/content/docs/concepts/record.md
+++ b/website/content/docs/concepts/record.md
@@ -12,7 +12,7 @@ Maku's claim is that agents earn the right to merge, one type of change at a tim
 
 ## By type of change
 
-A type of change starts **in shadow**: Maku writes down what it would have merged, and a person merges. "Merged as judged" means the person merged that exact commit. "Changed first" means they did not. Only after enough agreement does a maintainer promote the type, and only then can Maku merge it alone.
+A type of change starts **in shadow**: Maku writes down what it would have merged, and a person merges. "Merged as judged" means a person merged that exact commit, or approved it and let Maku merge. "Changed first" means they merged something else. "Merged by a bot" means that nobody decided: Renovate merged its own update, which Maku had also judged ready. Only after enough agreement does a maintainer promote the type, and only then can Maku merge it alone.
 
 {{< record "policies" >}}
 
@@ -30,6 +30,8 @@ The factory writes the price on the issue when a task ends. Early tasks were clo
 
 ## What went wrong
 
+**23 December 2026: this page overstated agreement.** It counted 34 changes as "merged as judged" by a person. Renovate had merged 13 of them itself: 8 of the 9 `deps-patch` and 5 of the 8 `deps-minor`. Four of the five "changed first" were also Renovate's. The script now reads who merged each pull request, and those merges have their own column. Promotions were not affected: the factory reads who merged on its own.
+
 **December 2026.** Under a recent version of GitHub's command line, the script that maintainers read before a promotion counted none of Maku's decisions: the factory's name comes back in a form it did not expect. It now counts them. The table above is collected separately and was not affected.
 
 ## Earlier months
--- a/website/layouts/_shortcodes/record.html
+++ b/website/layouts/_shortcodes/record.html
@@ -7,10 +7,10 @@ A null figure prints as "not measured", never as 0. */ -}}
 {{- else if eq $part "policies" -}}
 <div class="maku-table" role="region" aria-label="Merge decisions by type of change" tabindex="0">
 <table class="maku-record">
-<thead><tr><th scope="col">Type of change</th><th scope="col">Repository</th><th scope="col">Merged alone</th><th scope="col">Of those, reverted</th><th scope="col">In shadow: merged as judged</th><th scope="col">In shadow: changed first</th><th scope="col">Drills</th></tr></thead>
+<thead><tr><th scope="col">Type of change</th><th scope="col">Repository</th><th scope="col">Merged alone</th><th scope="col">Of those, reverted</th><th scope="col">In shadow: merged as judged</th><th scope="col">In shadow: changed first</th><th scope="col">In shadow: merged by a bot</th><th scope="col">Drills</th></tr></thead>
 <tbody>
 {{- range $m.policies }}
-<tr><th scope="row"><code>{{ .policy }}</code></th><td>{{ path.Base .repository }}</td><td>{{ .unattended }}</td><td>{{ .reverted }}</td><td>{{ .agreed }}</td><td>{{ .changed }}</td><td>{{ .drills }}</td></tr>
+<tr><th scope="row"><code>{{ .policy }}</code></th><td>{{ path.Base .repository }}</td><td>{{ .unattended }}</td><td>{{ .reverted }}</td><td>{{ .agreed }}</td><td>{{ .changed }}</td><td>{{ .by_bot }}</td><td>{{ .drills }}</td></tr>
 {{- end }}
 </tbody></table></div>
 {{- else if eq $part "repositories" -}}
````

- [ ] **Step 6: Collect the month again**

```bash
scripts/public-record.py --sources website/data/record-sources.json --out website/data/record.json
jq -c '.months[0].policies[]' website/data/record.json
```

Expected: `deps-patch` reads `"agreed":1,"changed":1,"by_bot":8`, and `deps-minor` reads `"agreed":3,"changed":0,"by_bot":5`. Merges made since 23 December add to these. If a number is lower, stop: the correction on the page quotes them.

- [ ] **Step 7: Check the page and commit**

```bash
bash hack/site-data_test.sh && bash hack/site-check.sh && bash hack/docs.sh
git add scripts/public-record.py scripts/public-record_test.sh website/layouts/_shortcodes/record.html \
  website/content/docs/concepts/record.md website/data/record.json
git commit -m "fix(record): count a bot's own merge as nobody's agreement"
```

### Task 2: `maku policy init` stops advising a flag that does not exist

**Files:**
- Modify: `internal/app/maku_policy_init.go`
- Test: `internal/app/maku_policy_init_test.go`

**Interfaces:**
- Produces: `maku policy init --json` no longer has `prePushHook`. Nothing in the repository reads it. The local-check design adds the line back with the flag.

- [ ] **Step 1: Change the tests first**, the second file of the diff below, then run them

Run: `go test ./internal/app/ -run TestPolicyInit -count=1`
Expected: FAIL, `init advises a flag that policy check does not have`

- [ ] **Step 2: Remove the constant, the field and the line**

````diff
--- a/internal/app/maku_policy_init.go
+++ b/internal/app/maku_policy_init.go
@@ -17,8 +17,6 @@ import (
 	makucli "github.com/Smana/maku/internal/maku"
 )
 
-const policyInitPrePushHook = "maku policy check --committed"
-
 var (
 	policyInitCatalog = []string{"docs-links", "docs", "deps-patch"}
 	policyInitNameRE  = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,38}[a-z0-9])?$`)
@@ -31,13 +29,12 @@ func (p *patternList) String() string     { return strings.Join(*p, ",") }
 func (p *patternList) Set(v string) error { *p = append(*p, v); return nil }
 
 type policyInitResult struct {
-	Repository  string               `json:"repository,omitempty"`
-	Factory     string               `json:"factory"`
-	Binding     config.Binding       `json:"binding"`
-	YAML        string               `json:"yaml"`
-	Backtest    *policyview.Backtest `json:"backtest,omitempty"`
-	Summary     string               `json:"summary,omitempty"`
-	PrePushHook string               `json:"prePushHook"`
+	Repository string               `json:"repository,omitempty"`
+	Factory    string               `json:"factory"`
+	Binding    config.Binding       `json:"binding"`
+	YAML       string               `json:"yaml"`
+	Backtest   *policyview.Backtest `json:"backtest,omitempty"`
+	Summary    string               `json:"summary,omitempty"`
 }
 
 // policyInit is `maku policy init`: prints one shadow binding from a catalogue policy or a
@@ -101,13 +98,12 @@ func (r Maku) policyInit(ctx context.Context, args []string) error {
 
 	if *asJSON {
 		return writePolicyJSON(r.Out, policyInitResult{
-			Repository:  repo,
-			Factory:     factoryName,
-			Binding:     binding,
-			YAML:        string(raw),
-			Backtest:    bt,
-			Summary:     summary,
-			PrePushHook: policyInitPrePushHook,
+			Repository: repo,
+			Factory:    factoryName,
+			Binding:    binding,
+			YAML:       string(raw),
+			Backtest:   bt,
+			Summary:    summary,
 		})
 	}
 
@@ -119,8 +115,7 @@ func (r Maku) policyInit(ctx context.Context, args []string) error {
 			return err
 		}
 	}
-	_, err = fmt.Fprintf(r.Out, "# Pre-push hook: %s\n", policyInitPrePushHook)
-	return err
+	return nil
 }
 
 func buildInitBinding(from, name string, files []string) (config.Binding, error) {
--- a/internal/app/maku_policy_init_test.go
+++ b/internal/app/maku_policy_init_test.go
@@ -71,10 +71,11 @@ func TestPolicyInitFromCatalog(t *testing.T) {
 			if f.Factory != "aws-0" || len(f.MergePolicies) != 1 || f.MergePolicies[0].Name != cat || f.MergePolicies[0].Mode != config.ModeShadow {
 				t.Fatalf("parsed file = %+v", f)
 			}
-			for _, want := range []string{"would have held on 3 of 10 recent pull requests", "maku policy check --committed"} {
-				if !strings.Contains(out.String(), want) {
-					t.Errorf("missing %q in:\n%s", want, out.String())
-				}
+			if want := "would have held on 3 of 10 recent pull requests"; !strings.Contains(out.String(), want) {
+				t.Errorf("missing %q in:\n%s", want, out.String())
+			}
+			if strings.Contains(out.String(), "--committed") {
+				t.Errorf("init advises a flag that policy check does not have:\n%s", out.String())
 			}
 			if len(*calls) != 1 {
 				t.Fatalf("backtest calls = %d, want 1", len(*calls))
@@ -94,13 +95,12 @@ func TestPolicyInitCustomFilesAndJSON(t *testing.T) {
 		t.Fatal(err)
 	}
 	var res struct {
-		Repository  string               `json:"repository"`
-		Factory     string               `json:"factory"`
-		Binding     config.Binding       `json:"binding"`
-		YAML        string               `json:"yaml"`
-		Backtest    *policyview.Backtest `json:"backtest"`
-		Summary     string               `json:"summary"`
-		PrePushHook string               `json:"prePushHook"`
+		Repository string               `json:"repository"`
+		Factory    string               `json:"factory"`
+		Binding    config.Binding       `json:"binding"`
+		YAML       string               `json:"yaml"`
+		Backtest   *policyview.Backtest `json:"backtest"`
+		Summary    string               `json:"summary"`
 	}
 	if err := json.Unmarshal([]byte(out.String()), &res); err != nil {
 		t.Fatalf("json decode: %v\n%s", err, out.String())
@@ -117,8 +117,8 @@ func TestPolicyInitCustomFilesAndJSON(t *testing.T) {
 	if res.Summary != "would have held on 3 of 10 recent pull requests" {
 		t.Errorf("summary = %q", res.Summary)
 	}
-	if res.PrePushHook != "maku policy check --committed" {
-		t.Errorf("prePushHook = %q", res.PrePushHook)
+	if strings.Contains(out.String(), "--committed") {
+		t.Errorf("init advises a flag that policy check does not have:\n%s", out.String())
 	}
 	if res.Backtest == nil || res.Backtest.Counts.Matched != 3 || res.Backtest.Counts.Considered != 10 {
 		t.Errorf("backtest = %+v", res.Backtest)
@@ -141,9 +141,6 @@ func TestPolicyInitOfflineEmitsValidFile(t *testing.T) {
 	if len(f.MergePolicies) != 1 || f.MergePolicies[0].Name != "docs" || f.MergePolicies[0].Mode != config.ModeShadow {
 		t.Fatalf("parsed = %+v", f)
 	}
-	if !strings.Contains(out.String(), "maku policy check --committed") {
-		t.Errorf("missing pre-push hook line in:\n%s", out.String())
-	}
 }
 
 func TestPolicyInitValidationErrors(t *testing.T) {
````

- [ ] **Step 3: Run the tests and commit**

Run: `go test ./internal/app/ -run TestPolicyInit -count=1`
Expected: `ok  github.com/Smana/maku/internal/app`

```bash
git add internal/app/maku_policy_init.go internal/app/maku_policy_init_test.go
git commit -m "fix(cli): stop policy init from advising a flag that does not exist"
```

### Task 3: Two passages of the factory page match the code

**Files:**
- Modify: `website/content/docs/concepts/factory.md` (around lines 659 and 820)

- [ ] **Step 1: Correct both**

````diff
--- a/website/content/docs/concepts/factory.md
+++ b/website/content/docs/concepts/factory.md
@@ -659,9 +659,10 @@ a maintainer and never stale-closes Renovate's pull request, which would fight R
 **The tally.** `scripts/shadow-merge-tally.sh --class deps-patch --author app/renovate` counts, as
 for any class, the pull requests merged at the head a would-arm comment judged
 (`merged_unchanged`) against those merged after a push (`changed`). `--author` is who opened the
-pull requests and defaults to `app/ogenki-agents`. For an adopted class `merged_unchanged` is
-Renovate's own automerge of the judged head, not a maintainer's judgement, so what the tally shows
-is how often the gate agreed with Renovate; the evidence for going live is `--outcomes`.
+pull requests and defaults to `app/ogenki-agents`. For an adopted class, `merged_unchanged`
+includes Renovate's own automerge of the judged head, which is nobody's judgement. The factory does
+not count those toward going live: it counts only what a maintainer merged. `--outcomes` shows what
+became of the merges, and a bad one blocks promotion, whoever merged.
 
 ### The post-merge monitor
 
@@ -817,8 +818,8 @@ Each class's evidence:
 | reviewers | Per reviewer model, merged unchanged against changed |
 | drill | `passed` when a `factory/drill` revert of one of the class's pull requests merged; `open`; `none` |
 
-A class is eligible with at least `mergeGuardrails.minPromotionEvidence` agreed decisions (20, the `clean` count), no
-bad mature outcome, and a passed drill. **Promote to live** reads the evidence again server side
+A class is eligible with enough agreed decisions (the `clean` count: 20, or 5 for a policy with
+`evidence: low`), no bad mature outcome, and a passed drill. **Promote to live** reads the evidence again server side
 and records the request in `policy_promotions` with that evidence, its threshold and the requester.
 Where the bindings live decides the rest:
 
````

- [ ] **Step 2: Check and commit**

```bash
bash hack/docs.sh && bash hack/vocabulary.sh && bash hack/claims.sh
git add website/content/docs/concepts/factory.md
git commit -m "docs(factory): say what counts toward going live for adopted updates"
```

### Task 4: The Compare page

**Files:**
- Modify: `website/data/compare.json`, `website/content/docs/concepts/compare.md`, `website/layouts/_shortcodes/compare.html` (its comment)
- Modify: `hack/site-stale.sh` (every table is watched for age, not two named ones)
- Test: `hack/site-data_test.sh`

**Interfaces:**
- Produces: `.gate` in `compare.json`, with the shape of `.open` and `.hosted`.

- [ ] **Step 1: Add the failing check and the page's new section**

````diff
--- a/hack/site-data_test.sh
+++ b/hack/site-data_test.sh
@@ -28,6 +28,7 @@ page="$tmp/site/docs/concepts/compare/index.html"
 grep -q 'Not found in their docs' "$page" || { echo "FAIL: an unknown cell is not named as such" >&2; exit 1; }
 grep -q 'blob/a0ce671851d1eff684378c517592a795327a2cfd/docs/merge-confirmation.md#L8' "$page" ||
   { echo "FAIL: a file link is not pinned to its commit" >&2; exit 1; }
+grep -q 'Dash0 AutoMerge' "$page" || { echo "FAIL: the merge gates are not compared" >&2; exit 1; }
 [ -f "$tmp/site/docs/concepts/alternatives/index.html" ] || { echo "FAIL: the old Alternatives address is gone" >&2; exit 1; }
 
 refuses "a claim without a source" 'del(.open.rows[0].cells.optio.file)' 'a claim needs its source'
--- a/hack/site-stale.sh
+++ b/hack/site-stale.sh
@@ -10,7 +10,7 @@ data=${DATA:-website/data} today=${TODAY:-$(date -u +%F)}
 
 stale=$(jq -r --arg today "$today" '
   def days: (($today + "T00:00:00Z" | fromdate) - (. + "T00:00:00Z" | fromdate)) / 86400 | floor;
-  [.open.products[], .hosted.products[]][] | select(.checked and (.checked | days) > 45)
+  [.[].products[]][] | select(.checked and (.checked | days) > 45)
   | "- Compare: \(.name) was read \(.checked | days) days ago (\(.checked))"' "$data/compare.json")
 month=$(jq -r '.months[0].month' "$data/record.json")
 if [ "$month" != "${today%-*}" ]; then
--- a/website/content/docs/concepts/compare.md
+++ b/website/content/docs/concepts/compare.md
@@ -39,6 +39,12 @@ GitHub Agentic Workflows is [open source under MIT](https://github.com/github/gh
 
 GitHub's **Agent Merge** has a similar name and a different job. It fixes failing checks, conflicts and review comments so that a pull request can be merged. It does not decide which types of change may merge without you.
 
+## If you only want the merge gate
+
+Two products judge pull requests and write no code. If you already have agents you like and only want to decide which of their changes merge without you, start there: Maku's gate comes with the rest of the factory.
+
+{{< compare "gate" "Merge gates compared" >}}
+
 ## How this page is checked
 
 - Every claim links to the project's own documentation or code, at a fixed commit where there is one.
--- a/website/layouts/_shortcodes/compare.html
+++ b/website/layouts/_shortcodes/compare.html
@@ -1,4 +1,4 @@
-{{- /* Renders one table of data/compare.json: {{< compare "open" >}} or {{< compare "hosted" >}}.
+{{- /* Renders one table of data/compare.json: {{< compare "open" >}}, "hosted" or "gate".
 A cell is {text, doc} for a page of this site, {text, file, line} for a file at the product's pinned
 commit, {text, url} for any other page, or {none: true}, with an optional tone ("strong", "partial",
 or "gap") for scannable visual cues. Anything else fails the build, and so does a GitHub file link
````

- [ ] **Step 2: Run it and see it fail**

Run: `bash hack/site-data_test.sh`
Expected: the build fails with `compare: no table "gate" in data/compare.json`

- [ ] **Step 3: Correct the cells and add the table**

````diff
--- a/website/data/compare.json
+++ b/website/data/compare.json
@@ -203,7 +203,7 @@
         "label": "Agents that do the work",
         "cells": {
           "maku": {
-            "text": "OpenCode, OpenHands (no Claude Code: vendor commercial terms)",
+            "text": "OpenCode, OpenHands, and Codex if you turn it on (no Claude Code: vendor commercial terms)",
             "doc": "/docs/decisions/0065-harnesses-that-are-not-open-source.md"
           },
           "optio": {
@@ -261,7 +261,7 @@
         "label": "Talk to a run while it works",
         "cells": {
           "maku": {
-            "text": "Yes: web, command line or Slack",
+            "text": "Yes, from the web; the command line and Slack leave a note for the next run",
             "doc": "/docs/use/workflow/following-and-steering.md",
             "tone": "strong"
           },
@@ -388,17 +388,17 @@
         "name": "GitHub Agentic Workflows",
         "repo": "https://github.com/github/gh-aw",
         "commit": "a3eaac6c29196f420eb4e52e731e67927c5bae26",
-        "checked": "2026-12-22"
+        "checked": "2026-12-23"
       },
       {
         "key": "grok",
         "name": "Grok Build (Cursor)",
-        "checked": "2026-12-22"
+        "checked": "2026-12-23"
       },
       {
         "key": "devin",
         "name": "Devin",
-        "checked": "2026-12-22"
+        "checked": "2026-12-23"
       },
       {
         "key": "factory",
@@ -408,7 +408,7 @@
       {
         "key": "warp",
         "name": "Warp Factories",
-        "checked": "2026-12-22"
+        "checked": "2026-12-23"
       }
     ],
     "rows": [
@@ -459,7 +459,8 @@
             "url": "https://docs.grok.com/build/agents-window/help/models-and-usage/api-keys"
           },
           "devin": {
-            "none": true
+            "text": "They do; your own keys are not supported",
+            "url": "https://docs.devin.ai/enterprise/deployment/overview"
           },
           "factory": {
             "text": "They do, or you: your own keys stay on your machine",
@@ -479,15 +480,17 @@
             "url": "https://docs.github.com/en/copilot/how-tos/copilot-on-github/use-copilot-agents/watch-and-fix-pull-requests"
           },
           "ghaw": {
-            "text": "You; an experimental step can merge into branches you declare",
+            "text": "You; an experimental step can merge into branches you declare, never into the default one",
             "file": "docs/src/content/docs/reference/safe-outputs-pull-requests.md",
-            "line": 398
+            "line": 401
           },
           "grok": {
-            "none": true
+            "text": "You; an agent can approve pull requests it scores as low risk",
+            "url": "https://docs.grok.com/build/agents-window/approval-agents"
           },
           "devin": {
-            "none": true
+            "text": "You; Autoapprover, in beta, can approve the pull requests your rules select",
+            "url": "https://docs.devin.ai/work-with-devin/devin-review"
           },
           "factory": {
             "text": "You, from its app",
@@ -524,8 +527,79 @@
             "url": "https://docs.factory.com/enterprise/shared-usage-limits"
           },
           "warp": {
-            "text": "A shared balance; runs can be blocked when it is empty",
-            "url": "https://docs.warp.dev/support-and-community/plans-and-billing/factory-billing/"
+            "text": "Limits for cloud, local and total usage, and for each person, on Enterprise",
+            "url": "https://docs.warp.dev/support-and-community/plans-and-billing/enterprise-billing/"
+          }
+        }
+      }
+    ]
+  },
+  "gate": {
+    "products": [
+      {
+        "key": "maku",
+        "name": "Maku"
+      },
+      {
+        "key": "dash0",
+        "name": "Dash0 AutoMerge",
+        "checked": "2026-12-23"
+      },
+      {
+        "key": "claude",
+        "name": "Claude Approvals",
+        "checked": "2026-12-23"
+      }
+    ],
+    "rows": [
+      {
+        "label": "What judges a change",
+        "cells": {
+          "maku": {
+            "text": "Rules on the diff and your own CI checks, then a reviewer agent for prose",
+            "doc": "/docs/use/automation/merge-policies.md"
+          },
+          "dash0": {
+            "text": "AI evaluators that score each criterion from 0 to 100, after fixed limits on paths and size",
+            "url": "https://www.dash0.com/docs/dash0/ai-sdlc/automerge"
+          },
+          "claude": {
+            "text": "Rules in a file in your repository, which can ask a model to classify the change",
+            "url": "https://code.claude.com/docs/en/approvals"
+          }
+        }
+      },
+      {
+        "label": "What makes autonomy rise or fall",
+        "cells": {
+          "maku": {
+            "text": "A maintainer promotes a type of change on its record; repeated reverts or later fixes pause it",
+            "doc": "/docs/use/automation/merge-policies.md"
+          },
+          "dash0": {
+            "text": "An admin moves a repository, or some of its paths, between dry run, approve and merge",
+            "url": "https://www.dash0.com/docs/dash0/ai-sdlc/automerge/key-concepts"
+          },
+          "claude": {
+            "text": "You edit the file; an observe mode first shows what it would decide",
+            "url": "https://code.claude.com/docs/en/approvals"
+          }
+        }
+      },
+      {
+        "label": "Where it runs",
+        "cells": {
+          "maku": {
+            "text": "On your Kubernetes cluster, as part of the whole factory",
+            "doc": "/docs/install/_index.md"
+          },
+          "dash0": {
+            "text": "In Dash0, connected to GitHub, GitLab or Bitbucket Cloud",
+            "url": "https://www.dash0.com/docs/dash0/ai-sdlc/automerge"
+          },
+          "claude": {
+            "text": "On github.com, with a Claude Team or Enterprise plan",
+            "url": "https://code.claude.com/docs/en/approvals"
           }
         }
       }
````

- [ ] **Step 4: Read each changed claim at its source once more**

Open the link of every changed cell. A cell whose source no longer says it is changed or removed, never kept. Set that product's `checked` to the day it was read.

- [ ] **Step 5: Check and commit**

```bash
bash hack/site-data_test.sh && bash hack/site-stale_test.sh && bash hack/site-check.sh
git add website/data/compare.json website/content/docs/concepts/compare.md website/layouts/_shortcodes/compare.html \
  hack/site-stale.sh hack/site-data_test.sh
git commit -m "docs(compare): correct seven cells and compare the merge gates"
```

### Task 5: The gate and the pull request

- [ ] **Step 1:** `task check` and `task site:check` both exit 0.
- [ ] **Step 2:** Open the pull request, titled `fix(record): count only a person's merge as agreement, and refresh Compare`. Its description says, first, what the record overstated and by how much.

## After this plan

**Keep Renovate's automerge on.** Merging updates by hand now would earn agreements that the [rendered-update proof](../specs/2026-12-23-rendered-update-proof-design.md) resets.
