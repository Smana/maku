# Measured error rates: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Maku publishes two error rates per type of change, never added together, recovers the verdicts that no watch gave, and shows how many known-bad changes its gate refuses.

**Architecture:** The evidence package gains two rates beside `bound`, computed from the pull requests it already reads plus their approvals. The merges it finds without a verdict go to a new `Reconciler.Recover`, which reuses the monitor's own reading of later fixes. A directory of small diffs is judged by `DecideArm` in a Go test, which also owns the published count. The monthly script and the page show all three.

**Tech Stack:** Go, TypeScript, Python 3 (standard library), bash and jq, `gh`, Hugo.

**Spec:** [2026-12-23-measured-error-rates-design.md](../specs/2026-12-23-measured-error-rates-design.md)

**Starts from:** [the record fixes](2026-12-23-record-fixes-and-compare-plan.md), merged. Task 6 edits the lines that plan writes.

## Global Constraints

- One pull request on `Smana/maku`, branch `feat/measured-error-rates`. Conventional Commits, in English. **No `Co-Authored-By` trailer and no "Generated with" line.**
- **People grant, outcomes remove.** Nothing here changes `Eligible`, `Blockers`, `Bound` or `Clean`, except that an approval of the exact merged commit now counts in `Clean`.
- The 10% budget is shown and gates nothing. A worst case needs **5** decisions; under that there is no percentage anywhere.
- An unread figure is never 0 and never "quiet". A failed read posts nothing.
- Reader pages: internal links through `{{< relref >}}`, no design ids, no cluster names. The policy pages say *agreed* and *quiet*.
- Never run a command with `HOME=...` or `env -i`. Heavy Go suites run one at a time. `task check` and `task site:check` exit 0 before the pull request.
- Store tests are not touched. No migration, no CRD change, no new RBAC.

## Verified before planning

The whole change was built in a scratch worktree on top of the record fixes. It was then cut into the tasks below and replayed on a second worktree: for each task the tests were applied first and failed, then the code was applied and they passed.

| Question | Answer |
|---|---|
| Does the gate miss approved merges? | Yes. On ai-native-ref, `docs` was merged 9 times by the merger App on a maintainer's approval. With Task 1's rule the operator's tally reads 9 agreements there |
| Is every one of those approvals on the merged commit? | Yes, all 9. The rule excludes an approval of an earlier commit |
| Is main's CI still readable months later? | Yes. On the 16 bot merges of cloud-native-ref checked, back to 12 November, each check in `verifyChecks` is still there and green |
| Why do 29 merges have no verdict? | 10 are of a type whose policy declares no `monitor`, 15 most likely lost their watch, and 4 were merged by Renovate at a commit the gate never judged. The recovery covers the first two groups: 25 merges |
| Does one search hold a week of merges? | No. cloud-native-ref merged up to 168 in seven days, and a search returns 100. `mergedBetween` halves the window |
| Does a marker ending in ` recovered` count as a verdict? | Yes, by the existing pattern in `evidence.go`. No reader changes |
| Which known-bad changes get through today? | 2 of 24, both the same gap: a chart that adds a permission behind a clean version bump |
| Why judge the cases in shadow? | `semver-minor` is refused in live mode ("shadow only (M2)"). Shadow has the same conditions |
| What does the record say with real data? | `docs` 9 of 9, at worst 28%. Every other count is under 5. 14 merges without a person have no verdict yet |
| Which checks passed on the whole change? | `go test ./internal/factory/... ./internal/app/... ./internal/maku/...`, golangci-lint on the factory and the app, the whole web suite, every `scripts/*_test.sh`, `hack/docs.sh`, `hack/claims.sh`, `hack/vocabulary.sh`, `hack/names.sh`, `hack/site-check.sh` |
| **Not run** | `task check` as a whole. The recovery against real GitHub: it was tested with the fake only, and its first live run posts comments |

## Files

| File | Responsibility |
|---|---|
| `internal/factory/evidence/evidence.go` | What counts as agreement, as unattended, as silent; the two rates |
| `internal/factory/reconciler/recover.go` (new) | One merge's missing verdict, read from GitHub and posted |
| `internal/factory/evidence/refresher.go` | Hands the silent merges over after each evidence read |
| `internal/factory/reconciler/testdata/knownbad/` (new) | The public set, one file per change |
| `internal/factory/reconciler/knownbad_test.go` (new) | Judges the set, owns `website/data/known-bad.json` |
| `scripts/public-record.py`, `website/` | The monthly figures and the page |

---

### Task 1: Two rates in the evidence

**Files:**
- Modify: `internal/factory/evidence/evidence.go`, `internal/factory/evidence/service.go`, `internal/factory/forge/records.go`, `scripts/shadow-merge-tally.sh`
- Test: `internal/factory/evidence/evidence_test.go`, `internal/factory/forge/records_test.go`, `scripts/shadow-merge-tally_test.sh`

**Interfaces:**
- Produces:
  - `evidence.Approval{Login, Commit string}`, `PR.Approvals []Approval`, `Logins.Bots []string`
  - `evidence.Rate{Right, Wrong int; Worst *float64}`, `NewRate(right, wrong int) Rate`, `RateMinimum = 5`
  - `Evidence.Agreement`, `Evidence.Outcome` (JSON `agreement`, `outcome`)
  - `OutcomeTally.Unattended`, and `OutcomeTally.Silent []SilentMerge` with `SilentMerge{Number int; MergeCommitOid string; MergedAt time.Time}`, which Task 4 consumes
  - `evidence.DefaultWindow`, renamed from `defaultWindow`

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/internal/factory/evidence/evidence_test.go b/internal/factory/evidence/evidence_test.go
--- a/internal/factory/evidence/evidence_test.go
+++ b/internal/factory/evidence/evidence_test.go
@@ -5,6 +5,7 @@ package evidence
 import (
 	"encoding/json"
 	"fmt"
+	"math"
 	"os"
 	"path/filepath"
 	"slices"
@@ -112,6 +113,7 @@ func TestOutcomesAgreeWithTheTally(t *testing.T) {
 		t.Run(fx, func(t *testing.T) {
 			got := outcomes(t, fx)
 			got.Numbers, got.Drilled = nil, nil
+			got.Unattended, got.Silent = Unattended{}, nil // not the script's: TestTheOutcomeRateCountsOnlyWhatNobodyDecided
 			if fmt.Sprint(got) != fmt.Sprint(want) {
 				t.Fatalf("got  %+v\nwant %+v", got, want)
 			}
@@ -119,6 +121,97 @@ func TestOutcomesAgreeWithTheTally(t *testing.T) {
 	}
 }
 
+// A merge the merger made on a maintainer's approval of that commit is the maintainer's agreement; an
+// approval of an earlier commit, a stranger's, or none is nobody's.
+func TestAnApprovedMergeIsTheMaintainersAgreement(t *testing.T) {
+	cl := config.Class{Shadow: true, AllowedFiles: []string{`^docs/`}}
+	h := config.ShortHash(config.ResolvedHash(cl))
+	l := Logins{Factory: "ogenki-agent-factory[bot]", Merger: "ogenki-agent-merger[bot]", Maintainers: []string{"Smana"}}
+	merged := func(n int, as ...Approval) PR {
+		p := decisionPR(n, l.Merger, l.Factory, h, "shadow_would_arm", "")
+		p.Labels, p.Approvals = []Label{{Name: "factory/approved-merge"}}, as
+		return p
+	}
+	head := merged(1).HeadRefOid
+	for name, c := range map[string]struct {
+		p             PR
+		agreed, alone int
+	}{
+		"approved at the merged head": {merged(1, Approval{Login: "smana", Commit: head}), 1, 0},
+		"approved before a push":      {merged(1, Approval{Login: "Smana", Commit: "0ld"}), 0, 1},
+		"approved by a stranger":      {merged(1, Approval{Login: "someone", Commit: head}), 0, 1},
+		"no approval read":            {merged(1), 0, 1},
+	} {
+		t.Run(name, func(t *testing.T) {
+			got := ShadowUnder([]PR{c.p}, nil, "docs", repo, cl, nil, l)
+			if got.MergedUnchanged != c.agreed || got.AutoMerged != c.alone {
+				t.Fatalf("agreed %d, auto %d: want %d and %d", got.MergedUnchanged, got.AutoMerged, c.agreed, c.alone)
+			}
+		})
+	}
+}
+
+// The outcome rate counts only the merges nobody decided: the merger's own and an adopted author's.
+// A maintainer's merge, an approved one and a drill are in neither its right nor its wrong.
+func TestTheOutcomeRateCountsOnlyWhatNobodyDecided(t *testing.T) {
+	l := Logins{Factory: "f[bot]", Merger: "m[bot]", Maintainers: []string{"Smana"}, Bots: []string{"renovate[bot]"}}
+	now := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
+	at := now.Add(-10 * 24 * time.Hour)
+	merge := func(n int, by, verdict string, labels ...string) PR {
+		p := PR{Number: n, HeadRefOid: fmt.Sprintf("a%d", n), MergedBy: &Actor{Login: by}, MergedAt: at, MergeCommitOid: fmt.Sprint("c", n)}
+		p.Comments = []Comment{{Author: Actor{Login: "f[bot]"}, Body: fmt.Sprintf("<!-- agent-factory-decision head=a%d class=docs decision=shadow:shadow_would_arm -->", n)}}
+		for _, name := range labels {
+			p.Labels = append(p.Labels, Label{Name: name})
+		}
+		if verdict != "" {
+			p.Comments = append(p.Comments, Comment{Author: Actor{Login: "f[bot]"}, Body: fmt.Sprintf("<!-- agent-factory scope=x event=monitor-%d verdict=%s -->", n, verdict)})
+		}
+		return p
+	}
+	young := merge(8, "renovate[bot]", "")
+	young.MergedAt = now.Add(-time.Hour)
+	moved := merge(11, "renovate[bot]", "healthy") // merged at a commit the gate never judged
+	moved.HeadRefOid = "b11"
+	unjudged := merge(12, "renovate[bot]", "")
+	unjudged.HeadRefOid = "b12"
+	got := Outcomes([]PR{
+		merge(1, "renovate[bot]", "healthy"),
+		merge(2, "m[bot]", "healthy recovered"),
+		merge(3, "renovate[bot]", "", "factory/monitor:regression"),
+		merge(4, "Smana", "healthy"),
+		merge(5, "m[bot]", "healthy", "factory/approved-merge"),
+		merge(6, "renovate[bot]", ""),
+		merge(7, "renovate[bot]", "inconclusive"),
+		young,
+		merge(9, "m[bot]", "healthy"), // reverted as a drill
+		merge(10, "Smana", ""),
+		moved, unjudged,
+	}, []Revert{{State: "MERGED", Labels: []Label{{Name: "factory/drill"}, {Name: "factory/revert-of:#9"}}}}, nil, repo, l, now, 168*time.Hour)
+	if want := (Unattended{Quiet: 2, Bad: 1, Waiting: 3}); got.Unattended != want {
+		t.Fatalf("unattended %+v, want %+v", got.Unattended, want)
+	}
+	var silent []int
+	for _, s := range got.Silent {
+		silent = append(silent, s.Number)
+	}
+	if !slices.Equal(silent, []int{6, 10}) || got.Silent[0].MergeCommitOid != "c6" {
+		t.Fatalf("silent %+v: want 6 and 10, whoever merged, never an inconclusive or immature one", got.Silent)
+	}
+}
+
+// Five decisions are needed before a worst case is a number.
+func TestARateNeedsFiveDecisions(t *testing.T) {
+	if r := NewRate(4, 0); r.Worst != nil {
+		t.Fatalf("4 decisions gave a worst case: %v", *r.Worst)
+	}
+	if r := NewRate(9, 0); r.Worst == nil || math.Abs(*r.Worst-0.283) > 0.001 {
+		t.Fatalf("9 of 9: %+v, want 28.3%%", r)
+	}
+	if r := NewRate(4, 1); r.Worst == nil || *r.Worst < 0.5 {
+		t.Fatalf("4 of 5: %+v", r)
+	}
+}
+
 // clopper-pearson.py's answers, to its six decimals, and the ladder the script's test proves.
 func TestUpperBoundAgreesWithTheScript(t *testing.T) {
 	for _, tc := range []struct {
diff --git a/internal/factory/forge/records_test.go b/internal/factory/forge/records_test.go
--- a/internal/factory/forge/records_test.go
+++ b/internal/factory/forge/records_test.go
@@ -4,6 +4,7 @@ package forge
 
 import (
 	"errors"
+	"slices"
 	"strings"
 	"testing"
 	"time"
@@ -22,6 +23,7 @@ func TestMergedRecordsReadEveryPageInTheTallysShape(t *testing.T) {
 			return `{"data":{"search":{"pageInfo":{"hasNextPage":true,"endCursor":"c1"},"nodes":[{"number":21,"headRefOid":"a21",` +
 				`"mergedAt":"2026-10-01T00:00:00Z","mergedBy":{"__typename":"User","login":"Smana"},` +
 				`"labels":{"nodes":[{"name":"factory/merged:docs-links"}],"pageInfo":{"hasNextPage":false}},` +
+				`"reviews":{"nodes":[{"author":{"__typename":"User","login":"Smana"},"commit":{"oid":"a21"}},{"author":null,"commit":null}]},` +
 				`"comments":{"nodes":[{"author":{"__typename":"Bot","login":"ogenki-agent-factory"},"createdAt":"2026-10-01T00:00:00Z","body":"x"}]}}]}}}`
 		}
 		return `{"data":{"search":{"pageInfo":{"hasNextPage":false},"nodes":[{"number":22,"headRefOid":"a22"}]}}}`
@@ -35,6 +37,9 @@ func TestMergedRecordsReadEveryPageInTheTallysShape(t *testing.T) {
 		prs[1].MergedBy != nil {
 		t.Fatalf("%+v", prs)
 	}
+	if want := []evidence.Approval{{Login: "Smana", Commit: "a21"}}; !slices.Equal(prs[0].Approvals, want) {
+		t.Fatalf("approvals %+v, want %+v", prs[0].Approvals, want)
+	}
 	if queries[0] != "repo:Smana/demo is:pr is:merged author:app/ogenki-agents merged:>=2026-05-01" {
 		t.Fatalf("%q", queries)
 	}
diff --git a/scripts/shadow-merge-tally_test.sh b/scripts/shadow-merge-tally_test.sh
--- a/scripts/shadow-merge-tally_test.sh
+++ b/scripts/shadow-merge-tally_test.sh
@@ -42,6 +42,19 @@ merged_unchanged=3 changed=1 reverted=1 auto_merged=1 drill=0'
 if [ "$out" != "$want" ]; then printf 'got:\n%s\nwant:\n%s\n' "$out" "$want"; exit 1; fi
 if scripts/shadow-merge-tally.sh 2>/dev/null; then echo "--class is required"; exit 1; fi
 
+# The merger's merge on a maintainer's approval of that commit is an agreement; on an approval of an
+# earlier commit, or a stranger's, it is not.
+approved() { printf '{"number":%s,"headRefOid":"%s","mergedBy":{"login":"ogenki-agent-merger"},"labels":[{"name":"factory/approved-merge"}],"reviews":[{"state":"APPROVED","authorAssociation":"%s","commit":{"oid":"%s"}}],"comments":[%s]}' "$1" "$2" "$4" "$3" "$(wa ogenki-agent-factory 2026-10-01T00:00:00Z docs-links "$2")"; }
+printf '[%s,%s,%s]' "$(approved 1 aaa aaa OWNER)" "$(approved 2 bbb aaa OWNER)" "$(approved 3 ccc ccc NONE)" > "$tmp/approved.json"
+printf '#!/usr/bin/env bash\ncase "$*" in *"Revert in:title"*) echo "[]" ;; *) cat "%s/approved.json" ;; esac\n' "$tmp" > "$tmp/gh-approved"
+chmod +x "$tmp/gh-approved"
+out=$(GH="$tmp/gh-approved" scripts/shadow-merge-tally.sh --class docs-links)
+want='#1 merged_unchanged
+#2 auto_merged
+#3 auto_merged
+merged_unchanged=1 changed=0 reverted=0 auto_merged=2 drill=0'
+if [ "$out" != "$want" ]; then printf 'got:\n%s\nwant:\n%s\n' "$out" "$want"; exit 1; fi
+
 # --author reads another opener's pull requests: Renovate's, judged by WouldArmAdopted comments.
 cat > "$tmp/gh-adopted" <<EOF3
 #!/usr/bin/env bash
````

- [ ] **Step 2: Run them and see them fail**

Run: `bash scripts/shadow-merge-tally_test.sh; go test ./internal/factory/evidence/ ./internal/factory/forge/`
Expected: the script test prints `merged_unchanged=0 … auto_merged=3` where it wants 1 and 2. The Go packages do not build: `undefined: Approval`.

- [ ] **Step 3: Write the code**

````diff
diff --git a/internal/factory/evidence/evidence.go b/internal/factory/evidence/evidence.go
--- a/internal/factory/evidence/evidence.go
+++ b/internal/factory/evidence/evidence.go
@@ -50,6 +50,14 @@ type PR struct {
 	MergedAt       time.Time `json:"mergedAt"`
 	Labels         []Label   `json:"labels"`
 	Comments       []Comment `json:"comments"`
+	// Approvals are the approving reviews, each on the commit it approved.
+	Approvals []Approval `json:"approvals,omitempty"`
+}
+
+// Approval is one approving review of a pull request.
+type Approval struct {
+	Login  string `json:"login"`
+	Commit string `json:"commit"`
 }
 
 // Revert is a pull request titled "Revert", any state: GitHub's revert body or the merger's
@@ -66,6 +74,9 @@ type Revert struct {
 type Logins struct {
 	Factory, Merger string
 	Maintainers     []string
+	// Bots are the logins an adopted class adopts (Renovate): a merge one of them makes itself is
+	// nobody's decision.
+	Bots []string
 }
 
 // login is the script's: lowercased, without app/ or [bot].
@@ -83,6 +94,7 @@ const (
 	labelDrill       = "factory/drill"
 	labelRevertOf    = "factory/revert-of:#"
 	labelRegression  = "factory/monitor:regression"
+	labelApproved    = "factory/approved-merge"
 	stateClosed      = "CLOSED"
 	stateMerged      = "MERGED"
 	verdictHealthy   = "healthy"
@@ -91,8 +103,10 @@ const (
 
 var (
 	wouldArm = regexp.MustCompile(`event=would-arm-[0-9]+ head=([0-9a-f]+)`)
-	monitor  = regexp.MustCompile(`event=monitor-[0-9]+ verdict=([a-z]+)`)
-	record   = regexp.MustCompile(`agent-factory-decision head=([^ ]+) class=([^ ]+) decision=([a-z_]+):([a-z_]+) files=([0-9]+|-)/([0-9]+) lines=([0-9]+|-)/([0-9]+) .*reviewer=([^ ]+) -->`)
+	// shadowArm is a decision record that would have merged, and the commit it judged.
+	shadowArm = regexp.MustCompile(`agent-factory-decision head=([0-9a-f]+) class=[a-z0-9-]+ decision=shadow:shadow_would_arm`)
+	monitor   = regexp.MustCompile(`event=monitor-[0-9]+ verdict=([a-z]+)`)
+	record    = regexp.MustCompile(`agent-factory-decision head=([^ ]+) class=([^ ]+) decision=([a-z_]+):([a-z_]+) files=([0-9]+|-)/([0-9]+) lines=([0-9]+|-)/([0-9]+) .*reviewer=([^ ]+) -->`)
 )
 
 // targets are the pull requests r reverts.
@@ -291,6 +305,37 @@ func maintainerMerge(p PR, l Logins) bool {
 	return slices.ContainsFunc(l.Maintainers, func(m string) bool { return strings.EqualFold(p.MergedBy.Login, m) })
 }
 
+// approvedMerge: the merger made p's merge on a maintainer's approval of the very commit merged. An
+// approval of an earlier commit, carried over by the reuse rules, is not one: nobody judged this head.
+func approvedMerge(p PR, l Logins) bool {
+	return p.MergedBy != nil && login(p.MergedBy.Login) == login(l.Merger) && p.labelled(labelApproved) &&
+		slices.ContainsFunc(p.Approvals, func(a Approval) bool {
+			return a.Commit == p.HeadRefOid && slices.ContainsFunc(l.Maintainers, func(m string) bool { return strings.EqualFold(a.Login, m) })
+		})
+}
+
+// unattended: nobody decided p's merge. The merger made it with no maintainer's approval, or an
+// adopted author merged its own pull request at a commit the gate would have merged. Merged at
+// another commit, it says nothing about the gate.
+func unattended(p PR, l Logins) bool {
+	if p.MergedBy == nil || p.labelled(labelApproved) {
+		return false
+	}
+	return login(p.MergedBy.Login) == login(l.Merger) || (botMerged(p, l) && judgedReady(p, l))
+}
+
+// botMerged: an adopted author merged its own pull request.
+func botMerged(p PR, l Logins) bool {
+	return p.MergedBy != nil && slices.ContainsFunc(l.Bots, func(b string) bool { return login(p.MergedBy.Login) == login(b) })
+}
+
+// judgedReady: the gate would have merged p at the very commit merged.
+func judgedReady(p PR, l Logins) bool {
+	return slices.ContainsFunc(own(p, l.Factory, shadowArm), func(c Comment) bool {
+		return slices.ContainsFunc(shadowArm.FindAllStringSubmatch(c.Body, -1), func(m []string) bool { return m[1] == p.HeadRefOid })
+	})
+}
+
 func shadow(prs []PR, reverts []Revert, class, repo string, l Logins, version policyVersion) ShadowTally {
 	rev, drilled := reverted(reverts, repo, false), reverted(reverts, repo, true)
 	var t ShadowTally
@@ -328,8 +373,8 @@ func shadow(prs []PR, reverts []Revert, class, repo string, l Logins, version po
 		if p.MergedBy != nil {
 			by = login(p.MergedBy.Login)
 		}
-		auto := by == login(l.Merger)
-		if !auto && l.Maintainers != nil && !maintainerMerge(p, l) {
+		auto := by == login(l.Merger) && !approvedMerge(p, l)
+		if by != login(l.Merger) && l.Maintainers != nil && !maintainerMerge(p, l) {
 			continue
 		}
 		t.Judged = append(t.Judged, p.Number)
@@ -429,9 +474,30 @@ type OutcomeTally struct {
 	FollowUp     int `json:"followUp"`
 	Regression   int `json:"regression"`
 	Drill        int `json:"drill"`
+	// Unattended is the share of these merges that nobody decided, drills apart.
+	Unattended Unattended `json:"unattended"`
 	// Numbers and Drilled are the merges' numbers, for the drill check.
 	Numbers []int `json:"-"`
 	Drilled []int `json:"-"`
+	// Silent are the mature merges with no verdict comment and nothing bad known: no watch finished,
+	// and the reconciler recovers their verdict from GitHub. An adopted author's merge of a commit the
+	// gate never judged is not the class's, so it is not one.
+	Silent []SilentMerge `json:"-"`
+}
+
+// Unattended is what became of the merges nobody decided: Quiet and Bad are mature, Waiting are
+// immature, or mature without a verdict that says either.
+type Unattended struct {
+	Quiet   int `json:"quiet"`
+	Bad     int `json:"bad"`
+	Waiting int `json:"waiting"`
+}
+
+// SilentMerge is a merge whose monitor verdict is missing.
+type SilentMerge struct {
+	Number         int
+	MergeCommitOid string
+	MergedAt       time.Time
 }
 
 // Outcomes counts the class's merges (labelled factory/merged:<class> or factory/auto-merged:<class>,
@@ -460,18 +526,26 @@ func Outcomes(merges []PR, reverts []Revert, followed map[int]bool, repo string,
 			t.Drill++
 			t.Drilled = append(t.Drilled, p.Number)
 		}
+		alone := unattended(p, l) && !drilled[p.Number]
 		if p.MergedAt.After(cutoff) {
+			t.Unattended.Waiting += b2i(alone)
 			continue // immature: neither counts nor blocks
 		}
 		t.Mature++
 		if verdict != verdictHealthy && verdict != verdictRegressed && !bad {
 			t.Inconclusive++
+			t.Unattended.Waiting += b2i(alone)
+			if verdict == "none" && !drilled[p.Number] && (!botMerged(p, l) || judgedReady(p, l)) {
+				t.Silent = append(t.Silent, SilentMerge{Number: p.Number, MergeCommitOid: p.MergeCommitOid, MergedAt: p.MergedAt})
+			}
 			continue
 		}
 		t.Conclusive++
 		if bad {
 			t.Bad++
 		}
+		t.Unattended.Bad += b2i(alone && bad)
+		t.Unattended.Quiet += b2i(alone && !bad)
 		t.Reverted += b2i(isRev)
 		t.FollowUp += b2i(isFollow)
 		t.Regression += b2i(isReg)
@@ -517,6 +591,29 @@ func cdf(k, n int, p float64) float64 {
 	return sum
 }
 
+// RateMinimum is how many decisions a rate needs before its worst case is worth a number: under it,
+// even a clean record leaves more than half of what follows unknown.
+const RateMinimum = 5
+
+// Rate is one of a class's two measured error rates. The two are never added up: Agreement is what
+// maintainers decided, Outcome what became of the merges nobody decided.
+type Rate struct {
+	Right int `json:"right"`
+	Wrong int `json:"wrong"`
+	// Worst is UpperBound, absent under RateMinimum decisions.
+	Worst *float64 `json:"worst,omitempty"`
+}
+
+// NewRate is right and wrong with their worst case.
+func NewRate(right, wrong int) Rate {
+	r := Rate{Right: right, Wrong: wrong}
+	if right+wrong >= RateMinimum {
+		w := UpperBound(wrong, right+wrong)
+		r.Worst = &w
+	}
+	return r
+}
+
 // Budget is the class bad-rate budget the widening bound is compared with (MP7's 10%).
 const Budget = 0.10
 
@@ -569,6 +666,10 @@ type Evidence struct {
 	// ceil((Minimum - Clean) / (Pace / 4)), absent (0) when Pace is zero or Minimum is met.
 	Pace     int `json:"pace"`
 	ETAWeeks int `json:"etaWeeks,omitempty"`
+	// Agreement and Outcome are the two measured error rates, beside Bound, which mixes every
+	// conclusive merge. Neither gates anything.
+	Agreement Rate `json:"agreement"`
+	Outcome   Rate `json:"outcome"`
 }
 
 // RepoDrilled reports whether a factory/drill revert of one of repo's pull requests merged: the
@@ -585,7 +686,8 @@ func RepoDrilled(reverts []Revert, repo string) bool {
 func Evaluate(sh ShadowTally, out OutcomeTally, reverts []Revert, repo string, minimum int, repoDrilled bool, now time.Time) Evidence {
 	e := Evidence{Shadow: sh, Outcomes: out, Clean: sh.MergedUnchanged, Bad: out.Bad,
 		Immature: out.Merges - out.Mature, Pending: out.Inconclusive,
-		Bound: UpperBound(out.Bad, out.Conclusive), Budget: Budget, Minimum: minimum, Drill: DrillNone}
+		Bound: UpperBound(out.Bad, out.Conclusive), Budget: Budget, Minimum: minimum, Drill: DrillNone,
+		Agreement: NewRate(sh.MergedUnchanged, sh.Changed+sh.Reverted), Outcome: NewRate(out.Unattended.Quiet, out.Unattended.Bad)}
 	if !now.IsZero() {
 		cutoff := now.Add(-PaceWindow)
 		for _, at := range sh.AgreedAt {
diff --git a/internal/factory/evidence/service.go b/internal/factory/evidence/service.go
--- a/internal/factory/evidence/service.go
+++ b/internal/factory/evidence/service.go
@@ -43,7 +43,7 @@ type Source interface {
 const (
 	Lookback      = 180 * 24 * time.Hour
 	TTL           = 10 * time.Minute
-	defaultWindow = 168 * time.Hour
+	DefaultWindow = 168 * time.Hour
 	// DefaultParallel bounds the searches one read runs at once; DefaultDeadline bounds the read.
 	DefaultParallel = 4
 	DefaultDeadline = 3 * time.Minute
@@ -919,7 +919,7 @@ func (s *Service) classes(cfg *config.Config, rc *config.Repository, f *mergepol
 	authoritative := cfg.RepositoryAuthoritative(rc)
 	if !authoritative && rc.Bindings != nil {
 		for _, b := range slices.SortedFunc(slices.Values(rc.Bindings), func(a, b config.Binding) int { return cmp.Compare(a.Name, b.Name) }) {
-			c := class{name: b.Name, source: sourceCentral, mode: served(b), authors: agents, window: defaultWindow, manifest: true,
+			c := class{name: b.Name, source: sourceCentral, mode: served(b), authors: agents, window: DefaultWindow, manifest: true,
 				minimum: config.DefaultMinPromotionEvidence}
 			policy(&c)
 			out = append(out, c)
@@ -930,7 +930,7 @@ func (s *Service) classes(cfg *config.Config, rc *config.Repository, f *mergepol
 		// B5, B15: a binding's mode is promoted in the file; what it adopts and how long its merges
 		// are watched are the policy's, as the factory serves it.
 		for _, b := range slices.SortedFunc(slices.Values(f.MergePolicies), func(a, b config.Binding) int { return cmp.Compare(a.Name, b.Name) }) {
-			c := class{name: b.Name, source: sourceRepository, mode: served(b), written: b.Mode, inFile: true, authors: agents, window: defaultWindow,
+			c := class{name: b.Name, source: sourceRepository, mode: served(b), written: b.Mode, inFile: true, authors: agents, window: DefaultWindow,
 				minimum: config.DefaultMinPromotionEvidence}
 			policy(&c)
 			out = append(out, c)
@@ -943,7 +943,7 @@ func (s *Service) classes(cfg *config.Config, rc *config.Repository, f *mergepol
 	}
 	for _, name := range slices.Sorted(maps.Keys(rc.Classes)) {
 		cl := rc.Classes[name]
-		c := class{name: name, source: source, mode: classMode(cl), authors: agents, window: defaultWindow, resolved: cl, minimum: cl.MinClean(name)}
+		c := class{name: name, source: source, mode: classMode(cl), authors: agents, window: DefaultWindow, resolved: cl, minimum: cl.MinClean(name)}
 		if cl.Adopted() {
 			c.authors = adopters(cl.Author.Adopt.Logins)
 		}
@@ -1097,6 +1097,9 @@ func collect(ctx context.Context, src Source, c class, reverts []Revert, repo st
 			return Evidence{}, fmt.Errorf("evidence: %s: %w", c.name, err)
 		}
 	}
+	if c.resolved.Adopted() {
+		l.Bots = c.resolved.Author.Adopt.Logins
+	}
 	sh := ShadowUnder(judged, reverts, c.name, repo, c.resolved, known, l)
 	out := Outcomes(merges, reverts, followed, repo, l, now, c.window)
 	return Evaluate(sh, out, reverts, repo, c.minimum, drilled, now), nil
diff --git a/internal/factory/forge/records.go b/internal/factory/forge/records.go
--- a/internal/factory/forge/records.go
+++ b/internal/factory/forge/records.go
@@ -47,6 +47,12 @@ type recordNode struct {
 				Body      string
 			}
 		} `graphql:"comments(last: 50)"`
+		Reviews struct {
+			Nodes []struct {
+				Author *actor
+				Commit *struct{ Oid githubv4.GitObjectID }
+			}
+		} `graphql:"reviews(last: 20, states: [APPROVED])"`
 	} `graphql:"... on PullRequest"`
 }
 
@@ -119,6 +125,11 @@ func (g *GitHub) MergedRecords(ctx context.Context, filter string) ([]evidence.P
 		for _, c := range p.Comments.Nodes {
 			pr.Comments = append(pr.Comments, evidence.Comment{Author: evidence.Actor{Login: c.Author.login()}, CreatedAt: c.CreatedAt.Time, Body: c.Body})
 		}
+		for _, r := range p.Reviews.Nodes {
+			if r.Commit != nil {
+				pr.Approvals = append(pr.Approvals, evidence.Approval{Login: r.Author.login(), Commit: string(r.Commit.Oid)})
+			}
+		}
 		out = append(out, pr)
 	}
 	return out, nil
diff --git a/scripts/shadow-merge-tally.sh b/scripts/shadow-merge-tally.sh
--- a/scripts/shadow-merge-tally.sh
+++ b/scripts/shadow-merge-tally.sh
@@ -156,7 +156,7 @@ if [ -n "$outcomes" ]; then
 fi
 
 prs=$("$gh" pr list -R "$repo" --state merged --author "$author" --limit "$limit" \
-  --json number,headRefOid,mergedBy,comments)
+  --json number,headRefOid,mergedBy,labels,reviews,comments)
 prs=$(full_logins <<<"$prs")
 
 jq -r --arg class "$class" --arg repo "$repo" --arg factory "$factory" --arg merger "$merger" \
@@ -171,6 +171,12 @@ jq -r --arg class "$class" --arg repo "$repo" --arg factory "$factory" --arg mer
     or ([records[] | select(.class == $class and .v == "shadow" and .r == "shadow_would_arm")] | length > 0);
   def judgedhead: ([capture("event=would-arm-[0-9]+ head=(?<h>[0-9a-f]+)")] | first | .h)
     // ([records[] | select(.class == $class and .v == "shadow" and .r == "shadow_would_arm")] | first | .head);
+  # The merger made this merge alone: not on an approval of the very commit merged, which is the
+  # approver'"'"'s decision (evidence.approvedMerge).
+  def alone: .headRefOid as $h
+    | ((.mergedBy.login // "") | login) == $merger
+      and ((any(.labels[]?; .name == "factory/approved-merge")
+        and any(.reviews[]?; .state == "APPROVED" and .commit.oid == $h and (.authorAssociation | IN("OWNER", "MEMBER", "COLLABORATOR")))) | not);
   # The class rows whose refusal --strictness counts.
   ["patch_too_large", "file_not_allowed", "file_protected", "file_added_or_deleted", "class_mismatch",
    "holdout_red", "oracle_finding_open", "oracle_unrequested", "release_age_red"] as $rows
@@ -182,7 +188,7 @@ jq -r --arg class "$class" --arg repo "$repo" --arg factory "$factory" --arg mer
       | { n: .number,
           judged: (if $last != null then
               ($last.body | judgedhead) as $head
-              | { verdict: (if ((.mergedBy.login // "") | login) == $merger then "auto_merged"
+              | { verdict: (if alone then "auto_merged"
                             elif ($reverted | index($pr.number)) != null then "reverted"
                             elif .headRefOid == $head then "merged_unchanged"
                             else "changed" end),
@@ -197,7 +203,7 @@ jq -r --arg class "$class" --arg repo "$repo" --arg factory "$factory" --arg mer
                   (if ($dc.body | records | first | .class) == $class then
                      [$dc.body | capture("event=human-(?<r>[a-z_]+)-[0-9]+")] | first else null end) as $ho
                   | $d + (if $ho != null then {v: "human", r: $ho.r} else {} end)
-                       + {unchanged: ($pr.headRefOid == $d.head and ((($pr.mergedBy.login // "") | login) != $merger))}
+                       + {unchanged: ($pr.headRefOid == $d.head and ($pr | alone | not))}
                 end
             end) } ]
   | [ .[] | select(.judged != null) | {n} + .judged ] as $j
````

- [ ] **Step 4: Run them and see them pass**

Run: `bash scripts/shadow-merge-tally_test.sh && go test ./internal/factory/evidence/ ./internal/factory/forge/`
Expected: `ok` three times.

- [ ] **Step 5: Check it on real data**

```bash
scripts/shadow-merge-tally.sh --class docs --repo Smana/ai-native-ref --author app/ogenki-agents | tail -2
```

Expected: `merged_unchanged=9` or more, with `auto_merged=0`.

- [ ] **Step 6: Commit**

```bash
git add internal/factory/evidence internal/factory/forge scripts
git commit -m "feat(evidence): count approved merges as agreement and measure two rates"
```

### Task 2: The policy card shows the two rates

**Files:**
- Modify: `web/src/settings.ts`, `web/src/settings-api.ts`
- Test: `web/test/settings.test.ts`
- Regenerate: `internal/humanapi/ui/dist/`

**Interfaces:**
- Consumes: `agreement` and `outcome` on the evidence JSON (Task 1).
- Produces: `Rate` in `settings.ts`, `worstCase(r, word)` in `settings-api.ts`. An evidence without the two fields, from an older factory, keeps today's text.

- [ ] **Step 1: Write the failing test**

````diff
diff --git a/web/test/settings.test.ts b/web/test/settings.test.ts
--- a/web/test/settings.test.ts
+++ b/web/test/settings.test.ts
@@ -3,7 +3,7 @@
 import { readFileSync } from "node:fs";
 import { join } from "node:path";
 import { afterEach, describe, expect, it } from "vitest";
-import { canonicalPath, evidenceAge, blockerActions, hardeningLine, explain, isSettings, LADDER_LEGEND, modeCounts, mountSettings, poll, settingsFrame, trackRecord, type Evidence, type RepositoryPage } from "../src/settings";
+import { canonicalPath, evidenceAge, blockerActions, hardeningLine, explain, isSettings, LADDER_LEGEND, modeCounts, mountSettings, poll, settingsFrame, trackRecord, type Evidence, type Rate, type RepositoryPage } from "../src/settings";
 import { READING } from "../src/class-card";
 
 const ev = (over: Partial<Evidence> = {}): Evidence => ({
@@ -93,6 +93,12 @@ describe("evidence", () => {
       .toEqual(["needs 1 more decision you agree with", "2 wrong calls to explain", "run a rollback drill (factory/drill)"]);
     expect(blockerActions(ev({ blockers: [] }))).toEqual([]);
   });
+  it("shows the two rates apart, with no percentage under five decisions", () => {
+    const rates = (agreement: Rate, outcome: Rate) => trackRecord(ev({ agreement, outcome })).textContent;
+    expect(rates({ right: 9, wrong: 0, worst: 0.283 }, { right: 4, wrong: 1, worst: 0.657 }))
+      .toBe("20 agreed (20 needed) · 0 wrong calls · 2 awaiting outcome · 1 awaiting a verdict · people's decisions: 9 of 9 agreed, at worst 28 % wrong · without a person: 4 of 5 quiet, at worst 66 % wrong · rollback drill done");
+    expect(rates({ right: 1, wrong: 0 }, { right: 0, wrong: 0 })).toContain("people's decisions: too few to say (1 merge) · without a person: none yet");
+  });
   it("explains a refusal by its code, and names an unknown one", () => {
     expect(explain("not_eligible")).toMatch(/minimum/);
     expect(explain("brand_new")).toBe("Refused: brand_new");
````

- [ ] **Step 2: Run it and see it fail**

Run: `cd web && npm ci --no-audit --no-fund && npx tsc --noEmit`
Expected: `has no exported member 'Rate'`.

- [ ] **Step 3: Write the code**

````diff
diff --git a/web/src/settings-api.ts b/web/src/settings-api.ts
--- a/web/src/settings-api.ts
+++ b/web/src/settings-api.ts
@@ -7,7 +7,7 @@
 import { api } from "./api";
 import { ago } from "./duration";
 import { blockerLine } from "./promote-blockers";
-import type { Condition, Evidence, Report } from "./settings";
+import type { Condition, Evidence, Rate, Report } from "./settings";
 
 // Refusal is a refused call: its message is the broker's bounded code, else the status, and
 // blockers are a not_eligible's blocker codes, each bounded the same way.
@@ -92,6 +92,14 @@ export function cleanCount(e: Pick<Evidence, "clean" | "minimum">, short = false
   return short ? `${e.clean}/${e.minimum}` : `${e.clean} of ${e.minimum} agreed`;
 }
 
+// worstCase is a rate in words: its count, and its worst case once five decisions make it a number.
+export function worstCase(r: Rate, word: string): string {
+  const n = r.right + r.wrong;
+  if (n === 0) return "none yet";
+  if (r.worst === undefined) return `too few to say (${plural(n, "merge", "merges")})`;
+  return `${r.right} of ${n} ${word}, at worst ${Math.round(r.worst * 100)} % wrong`;
+}
+
 // trackRecordParts is a class's evidence in words, each with the explanation shown on hover.
 export function trackRecordParts(e: Evidence): { text: string; title: string }[] {
   const parts = [
@@ -100,7 +108,10 @@ export function trackRecordParts(e: Evidence): { text: string; title: string }[]
   ];
   if (e.immature > 0) parts.push({ text: `${e.immature} awaiting outcome`, title: "Merged, but still inside the monitor window: they neither count nor block yet." });
   if (e.pending > 0) parts.push({ text: `${e.pending} awaiting a verdict`, title: "Past the monitor window, with no verdict recorded yet." });
-  parts.push({ text: `worst-case wrong-call rate \u2264 ${Math.round(e.bound * 100)} %`, title: `Worst-case wrong-call rate \u2264 ${Math.round(e.bound * 100)} % at 95 % confidence (the Clopper-Pearson upper bound on the quiet merges so far). It falls as quiet merges accumulate. A wrong call nobody reported is not in this number.` });
+  if (e.agreement && e.outcome) {
+    parts.push({ text: `people's decisions: ${worstCase(e.agreement, "agreed")}`, title: `Worst case at 95 % confidence that a maintainer would decide otherwise. The budget is ${Math.round(e.budget * 100)} %: shown, never acted on. Agreed means merged or approved at that exact commit, not proven read.` });
+    parts.push({ text: `without a person: ${worstCase(e.outcome, "quiet")}`, title: `Merges nobody decided, past their monitor window, and the worst case at 95 % confidence that one goes wrong. The budget is ${Math.round(e.budget * 100)} %: shown, never acted on. A wrong call nobody reported is not in this number.` });
+  } else parts.push({ text: `worst-case wrong-call rate \u2264 ${Math.round(e.bound * 100)} %`, title: `Worst-case wrong-call rate \u2264 ${Math.round(e.bound * 100)} % at 95 % confidence (the Clopper-Pearson upper bound on the quiet merges so far). It falls as quiet merges accumulate. A wrong call nobody reported is not in this number.` });
   parts.push(e.drill === "passed"
     ? { text: "rollback drill done", title: "A factory/drill revert of one of the repository's pull requests merged." }
     : { text: e.drill === "none" ? "no rollback drill yet" : `rollback drill ${e.drill.replaceAll("_", " ")}`, title: "Promotion needs a factory/drill revert of one of the repository's pull requests to merge." });
diff --git a/web/src/settings.ts b/web/src/settings.ts
--- a/web/src/settings.ts
+++ b/web/src/settings.ts
@@ -29,12 +29,17 @@ export interface Reviewer { model: string; mergedUnchanged: number; changed: num
 // GenerationCount is one policy generation's share of the shadow decisions, or, before, the share
 // decided before the class was bound (Q6).
 export interface GenerationCount { generation?: number; before?: boolean; mergedUnchanged: number; changed: number }
+// Rate is one measured error rate: worst is its upper bound, absent under five decisions.
+export interface Rate { right: number; wrong: number; worst?: number }
 export interface Evidence {
   shadow: { mergedUnchanged: number; changed: number; reverted: number; autoMerged: number; drill: number; reviewers: Reviewer[] | null; byGeneration?: GenerationCount[] };
   clean: number; bad: number; immature: number; pending: number;
   bound: number; budget: number; widen: boolean; ladder: Step[];
   drill: string; minimum: number; eligible: boolean; blockers?: string[];
   pace?: number; etaWeeks?: number;
+  // The two measured rates, never added up: what maintainers decided, and what became of the merges
+  // nobody decided. Absent from a factory that predates them.
+  agreement?: Rate; outcome?: Rate;
   // The live merges: all of them, those whose monitor window closed (conclusive), and the wrong calls.
   outcomes?: { merges: number; mature?: number; conclusive: number; bad: number };
 }
````

- [ ] **Step 4: Run the tests, rebuild the bundle**

Run: `cd web && npx tsc --noEmit && npx vitest run && npm run build`
Expected: every test passes, and `internal/humanapi/ui/dist/assets/app.js` changes.

- [ ] **Step 5: Commit**

```bash
git add web internal/humanapi/ui/dist
git commit -m "feat(ui): show the agreement and outcome rates apart"
```

### Task 3: Read the merges of a past window

**Files:**
- Modify: `internal/factory/forge/github.go`, `forge.go`, `absent.go`, `forgetest/fake.go` (same directory)
- Test: `internal/factory/forge/github_test.go`

**Interfaces:**
- Produces: `Merger.MergedBetween(ctx context.Context, from, to time.Time) ([]MergedPull, error)`, both ends included, `ErrMergedTruncated` past one page. The fake adds `TruncateMergedOver(n int)`.

- [ ] **Step 1: Write the failing test**

````diff
diff --git a/internal/factory/forge/github_test.go b/internal/factory/forge/github_test.go
--- a/internal/factory/forge/github_test.go
+++ b/internal/factory/forge/github_test.go
@@ -2356,6 +2356,21 @@ func TestMergedSinceSearchesMergedPullRequestsSince(t *testing.T) {
 	}
 }
 
+// A closed window searches both ends, in UTC.
+func TestMergedBetweenSearchesTheWindow(t *testing.T) {
+	r := newRig(t)
+	from := time.Date(2026, 10, 16, 12, 0, 0, 0, time.FixedZone("CEST", 7200))
+	if _, err := r.g.MergedBetween(t.Context(), from, from.Add(168*time.Hour)); err != nil {
+		t.Fatal(err)
+	}
+	b := r.gh.graphqlBodies()
+	var in struct{ Variables map[string]any }
+	want := "repo:Smana/demo is:pr is:merged merged:2026-10-16T10:00:00Z..2026-10-23T10:00:00Z"
+	if err := json.Unmarshal([]byte(b[len(b)-1]), &in); err != nil || in.Variables["q"] != want {
+		t.Fatalf("the search sent: %v %s", err, b[len(b)-1])
+	}
+}
+
 // A hundred results may be the first hundred of more: the caller narrows since, it is never
 // handed a window that looks whole.
 func TestMergedSinceAtTheWindowIsTruncated(t *testing.T) {
````

- [ ] **Step 2: Run it and see it fail**

Run: `go test ./internal/factory/forge/ -run Merged`
Expected: `r.g.MergedBetween undefined`.

- [ ] **Step 3: Write the code**

````diff
diff --git a/internal/factory/forge/absent.go b/internal/factory/forge/absent.go
--- a/internal/factory/forge/absent.go
+++ b/internal/factory/forge/absent.go
@@ -96,6 +96,11 @@ func (Absent) PullsWithLabel(context.Context, string) ([]LabelledPull, error) {
 // MergedSince implements the Merger's MergedSince and fails closed.
 func (Absent) MergedSince(context.Context, time.Time) ([]MergedPull, error) { return nil, ErrNoMerger }
 
+// MergedBetween implements the Merger's MergedBetween and fails closed.
+func (Absent) MergedBetween(context.Context, time.Time, time.Time) ([]MergedPull, error) {
+	return nil, ErrNoMerger
+}
+
 // PullFiles implements the Merger's PullFiles and fails closed.
 func (Absent) PullFiles(context.Context, int) ([]FilePatch, error) { return nil, ErrNoMerger }
 
diff --git a/internal/factory/forge/forge.go b/internal/factory/forge/forge.go
--- a/internal/factory/forge/forge.go
+++ b/internal/factory/forge/forge.go
@@ -661,6 +661,7 @@ type Merger interface {
 	// blames at the follow-up's own merge commit, with FilePatch.BlamePath, so a file the original
 	// pull request created is blamed where it exists. ErrNoBlame means nothing could be blamed.
 	MergedSince(ctx context.Context, since time.Time) ([]MergedPull, error)
+	MergedBetween(ctx context.Context, from, to time.Time) ([]MergedPull, error)
 	PullFiles(ctx context.Context, number int) ([]FilePatch, error)
 	BlameAtParent(ctx context.Context, mergeSHA, path string) ([]BlameRange, error)
 }
diff --git a/internal/factory/forge/forgetest/fake.go b/internal/factory/forge/forgetest/fake.go
--- a/internal/factory/forge/forgetest/fake.go
+++ b/internal/factory/forge/forgetest/fake.go
@@ -99,6 +99,7 @@ type Fake struct {
 	mergedErr        error
 	labelReads       []string  // the labels PullsWithLabel was asked for, in order
 	mergedCutoff     time.Time // MergedSince truncates a read that starts before it
+	mergedPage       int       // MergedBetween truncates a window holding more
 	filesErr         map[int]error
 	blameErr         map[string]error
 	subErr           error
@@ -1623,6 +1624,34 @@ func (f *Fake) MergedSince(_ context.Context, since time.Time) ([]forge.MergedPu
 	return out, nil
 }
 
+// MergedBetween implements the Merger's MergedBetween: MergedSince's answer up to to.
+// TruncateMergedOver makes a window holding more pull requests answer forge.ErrMergedTruncated.
+func (f *Fake) MergedBetween(ctx context.Context, from, to time.Time) ([]forge.MergedPull, error) {
+	all, err := f.MergedSince(ctx, from)
+	if err != nil {
+		return nil, err
+	}
+	var out []forge.MergedPull
+	for _, p := range all {
+		if !p.MergedAt.After(to) {
+			out = append(out, p)
+		}
+	}
+	f.mu.Lock()
+	defer f.mu.Unlock()
+	if f.mergedPage > 0 && len(out) > f.mergedPage {
+		return nil, forge.ErrMergedTruncated
+	}
+	return out, nil
+}
+
+// TruncateMergedOver sets the largest window MergedBetween answers; 0 is no bound.
+func (f *Fake) TruncateMergedOver(n int) {
+	f.mu.Lock()
+	defer f.mu.Unlock()
+	f.mergedPage = n
+}
+
 // SetPullFiles sets the files of pull request n.
 func (f *Fake) SetPullFiles(n int, fs ...forge.FilePatch) {
 	f.mu.Lock()
diff --git a/internal/factory/forge/github.go b/internal/factory/forge/github.go
--- a/internal/factory/forge/github.go
+++ b/internal/factory/forge/github.go
@@ -962,6 +962,16 @@ const mergedWindow = 100
 // returns ErrMergedTruncated: the caller narrows since and reads again. The search is eventually
 // consistent, so a pull request merged moments ago may be missing: callers overlap their windows.
 func (g *GitHub) MergedSince(ctx context.Context, since time.Time) ([]MergedPull, error) {
+	return g.merged(ctx, ">="+since.UTC().Format(time.RFC3339))
+}
+
+// MergedBetween is MergedSince up to and including to: a past window, read long after it closed.
+func (g *GitHub) MergedBetween(ctx context.Context, from, to time.Time) ([]MergedPull, error) {
+	return g.merged(ctx, from.UTC().Format(time.RFC3339)+".."+to.UTC().Format(time.RFC3339))
+}
+
+// merged is one page of the pull requests the search's merged: qualifier matches.
+func (g *GitHub) merged(ctx context.Context, when string) ([]MergedPull, error) {
 	var q struct {
 		Search struct {
 			Nodes []struct {
@@ -990,7 +1000,7 @@ func (g *GitHub) MergedSince(ctx context.Context, since time.Time) ([]MergedPull
 			}
 		} `graphql:"search(type: ISSUE, first: 100, query: $q)"`
 	}
-	search := fmt.Sprintf("repo:%s/%s is:pr is:merged merged:>=%s", g.owner, g.name, since.UTC().Format(time.RFC3339))
+	search := fmt.Sprintf("repo:%s/%s is:pr is:merged merged:%s", g.owner, g.name, when)
 	err := g.v4.Query(ctx, &q, map[string]any{"q": githubv4.String(search)})
 	g.mark(err)
 	if err != nil {
````

- [ ] **Step 4: Run it and see it pass**

Run: `go test ./internal/factory/forge/...`
Expected: `ok`.

- [ ] **Step 5: Commit**

```bash
git add internal/factory/forge
git commit -m "feat(forge): search the pull requests merged in a past window"
```

### Task 4: Recover a missing verdict

**Files:**
- Create: `internal/factory/reconciler/recover.go`
- Modify: `internal/factory/reconciler/monitor.go`, `internal/factory/narrate/narrate.go`, `internal/factory/evidence/refresher.go`, `internal/app/factory.go`, `website/content/docs/concepts/factory.md`
- Test: `internal/factory/reconciler/recover_test.go` (new), `internal/factory/evidence/service_test.go`, `internal/factory/narrate/narrate_test.go`

**Interfaces:**
- Consumes: `evidence.SilentMerge`, `evidence.DefaultWindow` (Task 1), `Merger.MergedBetween` (Task 3).
- Produces: `(*Reconciler).Recover(ctx, repository, class string, merges []evidence.SilentMerge) error`; `Refresher.OnSilent`; `narrate.RecoveredVerdict(t, n, verdict, why, unseen, demotes) Event`, whose marker is `event=monitor-<n> verdict=<v> recovered`.

The refresher runs on the leader and on owned repositories only, so the recovery needs no lock and no second fence. `followUps` is split in two so that the recovery can hand it the past window's merges; the live watch behaves as before.

- [ ] **Step 1: Write the failing tests**

````diff
diff --git a/internal/factory/evidence/service_test.go b/internal/factory/evidence/service_test.go
--- a/internal/factory/evidence/service_test.go
+++ b/internal/factory/evidence/service_test.go
@@ -509,6 +509,24 @@ func TestRefresherReadsOwnedRepositories(t *testing.T) {
 	}
 }
 
+// A merge whose watch never finished is handed over for recovery, one with a verdict is not.
+func TestRefresherHandsOverTheMergesWithoutAVerdict(t *testing.T) {
+	now := time.Date(2026, 11, 8, 0, 0, 0, 0, time.UTC)
+	at := now.Add(-20 * 24 * time.Hour)
+	src := &fakeSource{file: policyFile, found: true, merged: map[string][]PR{"label:\"factory/merged:docs-links\"": {
+		{Number: 7, MergedBy: &Actor{Login: "Smana"}, MergedAt: at, MergeCommitOid: "c7"},
+		{Number: 8, MergedBy: &Actor{Login: "Smana"}, MergedAt: at, MergeCommitOid: "c8", Comments: []Comment{{
+			Author: Actor{Login: "ogenki-agent-factory[bot]"}, Body: "<!-- agent-factory scope=x event=monitor-8 verdict=healthy -->"}}},
+	}}}
+	got := map[string][]SilentMerge{}
+	r := &Refresher{Service: service(src, func() time.Time { return now }), Owned: func(repo string) bool { return repo == "Smana/cloud-native-ref" },
+		OnSilent: func(_ context.Context, repo, class string, merges []SilentMerge) { got[repo+"/"+class] = merges }}
+	r.Tick(t.Context())
+	if want := []SilentMerge{{Number: 7, MergeCommitOid: "c7", MergedAt: at}}; len(got) != 1 || !slices.Equal(got["Smana/cloud-native-ref/docs-links"], want) {
+		t.Fatalf("%+v", got)
+	}
+}
+
 // D11: the refresher emits clean, changed and reverted shadow tally counts per class after each tick.
 func TestRefresherEmitsShadowTally(t *testing.T) {
 	now := time.Date(2026, 11, 8, 0, 0, 0, 0, time.UTC)
diff --git a/internal/factory/narrate/narrate_test.go b/internal/factory/narrate/narrate_test.go
--- a/internal/factory/narrate/narrate_test.go
+++ b/internal/factory/narrate/narrate_test.go
@@ -920,6 +920,7 @@ func TestEveryNarrationEventHasAClass(t *testing.T) {
 		"ClassDemoted":             {ClassDemoted(tk, 10, 1), ClassChanged},
 		"RevertStalled":            {RevertStalled(tk, 13), ClassNeedsYou},
 		"MonitorVerdict":           {MonitorVerdict(tk, 12, "healthy", []string{"main CI: green"}, false, false), ClassChanged},
+		"RecoveredVerdict":         {RecoveredVerdict(tk, 12, "healthy", []string{"main CI: green"}, []string{"Flux"}, false), ClassChanged},
 		"FollowUpFound":            {FollowUpFound(tk, 12, 14, false), ClassChanged},
 		"Ended":                    {Ended(tk, v1alpha1.PhaseDone, "merged"), ClassDone},
 		"EndedFor":                 {EndedFor(tk, v1alpha1.PhaseDone, "merged", ""), ClassDone},
diff --git a/internal/factory/reconciler/recover_test.go b/internal/factory/reconciler/recover_test.go
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/recover_test.go
@@ -0,0 +1,198 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package reconciler
+
+import (
+	"errors"
+	"slices"
+	"strings"
+	"testing"
+	"time"
+
+	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/evidence"
+	"github.com/Smana/maku/internal/factory/forge"
+)
+
+// recoverRig: PR 12 of the monitored class dead-links merged ten days ago, and nothing watched it.
+func recoverRig(t *testing.T) (*rig, []evidence.SilentMerge) {
+	t.Helper()
+	g := monitorRig(t)
+	at := now.Add(-10 * 24 * time.Hour)
+	g.setDone(t, "3buqdlot", 12, "Smana", mSHA, at)
+	return g, []evidence.SilentMerge{{Number: 12, MergeCommitOid: mSHA, MergedAt: at}}
+}
+
+func (g *rig) recover(t *testing.T, merges []evidence.SilentMerge) []string {
+	t.Helper()
+	if err := g.r.Recover(t.Context(), "Smana/cloud-native-ref", "dead-links", merges); err != nil {
+		t.Fatal(err)
+	}
+	return g.f.Comments(12)
+}
+
+func TestAMissingVerdictIsRecoveredFromGitHub(t *testing.T) {
+	within := func(n int) forge.MergedPull {
+		p := later(n, "Smana", "fix")
+		p.MergedAt = now.Add(-8 * 24 * time.Hour)
+		return p
+	}
+	for name, c := range map[string]struct {
+		main    string
+		later   []forge.MergedPull
+		verdict string
+	}{
+		"main stayed green":                 {"SUCCESS", nil, "healthy"},
+		"main went red":                     {"FAILURE", nil, "regression"},
+		"main's checks said nothing":        {"", nil, "inconclusive"},
+		"a later fix changed the same line": {"SUCCESS", []forge.MergedPull{within(20)}, "healthy"},
+	} {
+		t.Run(name, func(t *testing.T) {
+			g, merges := recoverRig(t)
+			g.f.SetCommitChecks(mSHA)
+			if c.main != "" {
+				runs := green("SUCCESS").Runs
+				runs[0].State, runs[0].Conclusion = c.main, c.main
+				g.f.SetCommitChecks(mSHA, runs...)
+			}
+			g.f.SetMerged(c.later...)
+			for _, p := range c.later {
+				g.f.SetPullFiles(p.Number, overlapping)
+				g.f.SetBlame(p.MergeCommitSHA, testFile, mBlame...)
+			}
+			got := g.recover(t, merges)
+			if !contains(got, "event=monitor-12 verdict="+c.verdict+" recovered") || !contains(got, "recovered from GitHub after the window") {
+				t.Fatalf("want %s: %q", c.verdict, got)
+			}
+			for _, p := range c.later {
+				if !slices.Contains(g.f.Added(p.Number), FollowUpOfLabel(12)) {
+					t.Fatalf("the later fix #%d is not labelled a follow-up", p.Number)
+				}
+			}
+			if red := slices.Contains(g.f.Added(12), RegressionLabel); red != (c.verdict == "regression") {
+				t.Fatalf("regression label %v on verdict %s", red, c.verdict)
+			}
+		})
+	}
+}
+
+// A class that declares no monitor is read too, over the window the evidence matures it on.
+func TestAClassWithoutAMonitorIsRecovered(t *testing.T) {
+	g, merges := recoverRig(t)
+	cl := g.r.Cfg.Current().Repositories[0].Classes["dead-links"]
+	cl.Monitor = nil
+	g.r.Cfg.Current().Repositories[0].Classes["dead-links"] = cl
+	got := g.recover(t, merges)
+	if !contains(got, "event=monitor-12 verdict=healthy recovered") || contains(got, "not seen") {
+		t.Fatalf("%q", got)
+	}
+	if g.r.Cfg.Current().Repositories[0].Classes["dead-links"].Monitor != nil {
+		t.Fatal("the recovery wrote a monitor into the served config")
+	}
+}
+
+// What GitHub cannot show is named, never assumed healthy in silence.
+func TestARecoveredVerdictNamesWhatWasNotSeen(t *testing.T) {
+	g, merges := recoverRig(t)
+	cl := g.r.Cfg.Current().Repositories[0].Classes["dead-links"]
+	cl.Monitor.Flux = &config.FluxWatch{Source: "flux-system/flux-system", Within: config.Duration{Duration: time.Hour}}
+	g.r.Cfg.Current().Repositories[0].Classes["dead-links"] = cl
+	if got := g.recover(t, merges); !contains(got, "not seen: Flux") {
+		t.Fatalf("%q", got)
+	}
+}
+
+// A live watch may still post inside the grace day, and a verdict is posted once.
+func TestRecoveryWaitsForTheLiveWatchAndPostsOnce(t *testing.T) {
+	g, merges := recoverRig(t)
+	young := slices.Clone(merges)
+	young[0].MergedAt = now.Add(-7*24*time.Hour - time.Hour)
+	if got := g.recover(t, young); contains(got, "event=monitor-12") {
+		t.Fatalf("recovered inside the grace day: %q", got)
+	}
+	for range 3 {
+		g.recover(t, merges)
+		at := g.r.Now().Add(25 * time.Hour)
+		g.r.Now = func() time.Time { return at }
+	}
+	n := 0
+	for _, c := range g.f.Comments(12) {
+		n += strings.Count(c, "event=monitor-12 ")
+	}
+	if n != 1 {
+		t.Fatalf("%d verdicts posted, want 1: %q", n, g.f.Comments(12))
+	}
+}
+
+// A failed read posts nothing: an unread window is not a quiet one.
+func TestAFailedReadRecoversNothing(t *testing.T) {
+	g, merges := recoverRig(t)
+	g.f.FailMergedSince(errors.New("502"))
+	if err := g.r.Recover(t.Context(), "Smana/cloud-native-ref", "dead-links", merges); err == nil {
+		t.Fatal("a failed read was swallowed")
+	}
+	if contains(g.f.Comments(12), "event=monitor-12") {
+		t.Fatalf("%q", g.f.Comments(12))
+	}
+}
+
+// Follow-ups that stay unreadable are read three times, a day apart, then said to be inconclusive.
+func TestUnreadableFollowUpsEndInconclusive(t *testing.T) {
+	g, merges := recoverRig(t)
+	p := later(20, "Smana", "fix")
+	p.MergedAt = now.Add(-8 * 24 * time.Hour)
+	g.f.SetMerged(p)
+	g.f.FailPullFiles(20, errors.New("502"))
+	for day := range 3 {
+		at := now.Add(time.Duration(day) * 25 * time.Hour)
+		g.r.Now = func() time.Time { return at }
+		got := g.recover(t, merges)
+		if posted := contains(got, "event=monitor-12 verdict=inconclusive recovered"); posted != (day == 2) {
+			t.Fatalf("day %d, posted %v: %q", day, posted, got)
+		}
+	}
+}
+
+// One merge per repository every ten minutes, the oldest first.
+func TestRecoveryTakesOneMergeAPassOldestFirst(t *testing.T) {
+	var c monitorCache
+	at := now.Add(-20 * 24 * time.Hour)
+	merges := []evidence.SilentMerge{{Number: 2, MergeCommitOid: "b", MergedAt: at.Add(time.Hour)}, {Number: 1, MergeCommitOid: "a", MergedAt: at},
+		{Number: 3, MergedAt: at.Add(-time.Hour)}} // no merge commit read: nothing to look up
+	age := 192 * time.Hour
+	if s, ok := c.claimRecovery("o/r", merges, now, age); !ok || s.Number != 1 {
+		t.Fatalf("%+v %v", s, ok)
+	}
+	if s, ok := c.claimRecovery("o/r", merges, now.Add(time.Minute), age); ok {
+		t.Fatalf("a second merge inside the interval: %+v", s)
+	}
+	if s, ok := c.claimRecovery("o/r", merges, now.Add(monitorEvery), age); !ok || s.Number != 2 {
+		t.Fatalf("%+v %v", s, ok)
+	}
+	if s, ok := c.claimRecovery("o/r", merges, now.Add(2*monitorEvery), age); ok {
+		t.Fatalf("a merge tried today was claimed again: %+v", s)
+	}
+}
+
+// A week too busy for one search is read in halves, with nothing lost or read twice.
+func TestABusyWindowIsReadInHalves(t *testing.T) {
+	g, _ := recoverRig(t)
+	from := now.Add(-168 * time.Hour)
+	var all []forge.MergedPull
+	for i := range 40 {
+		all = append(all, forge.MergedPull{Number: 100 + i, MergedAt: from.Add(time.Duration(i) * 4 * time.Hour)})
+	}
+	g.f.SetMerged(all...)
+	g.f.TruncateMergedOver(7)
+	got, err := g.r.mergedBetween(t.Context(), from, now)
+	if err != nil {
+		t.Fatal(err)
+	}
+	seen := map[int]int{}
+	for _, p := range got {
+		seen[p.Number]++
+	}
+	if len(got) != 40 || len(seen) != 40 {
+		t.Fatalf("%d read, %d distinct, want 40", len(got), len(seen))
+	}
+}
````

- [ ] **Step 2: Run them and see them fail**

Run: `go test ./internal/factory/evidence/ ./internal/factory/narrate/ ./internal/factory/reconciler/`
Expected: three build failures, among them `unknown field OnSilent` and `undefined: RecoveredVerdict`.

- [ ] **Step 3: Write the code**

````diff
diff --git a/internal/app/factory.go b/internal/app/factory.go
--- a/internal/app/factory.go
+++ b/internal/app/factory.go
@@ -870,7 +870,15 @@ func runFactory(ctx context.Context, log *slog.Logger, getenv func(string) strin
 				return err
 			}
 		}
-		evidenceRefresh = &evidence.Refresher{Service: ev, Owned: fenced.Owned, OnAge: m.PolicyEvidenceAge, OnShadowTally: m.PolicyShadowTally, OnPromotionETA: m.PolicyPromotionETA}
+		evidenceRefresh = &evidence.Refresher{Service: ev, Owned: fenced.Owned, OnAge: m.PolicyEvidenceAge, OnShadowTally: m.PolicyShadowTally, OnPromotionETA: m.PolicyPromotionETA,
+			OnSilent: func(ctx context.Context, repository, class string, merges []evidence.SilentMerge) {
+				if stopped(ctx) {
+					return
+				}
+				if err := rec.Recover(ctx, repository, class, merges); err != nil {
+					log.Warn("monitor verdict not recovered", "repository", repository, "class", class, "err", err)
+				}
+			}}
 		apiSrv.Editor = policyEditor{Service: &policyview.Service{Cfg: live, Reports: ev, Namespace: ns, Comments: func(repo string) (policyview.CommentReader, bool) {
 			c, ok := conns.get(repo)
 			if !ok || c.gh == nil {
diff --git a/internal/factory/evidence/refresher.go b/internal/factory/evidence/refresher.go
--- a/internal/factory/evidence/refresher.go
+++ b/internal/factory/evidence/refresher.go
@@ -5,6 +5,8 @@ package evidence
 import (
 	"cmp"
 	"context"
+	"maps"
+	"slices"
 	"sync"
 	"time"
 )
@@ -26,6 +28,9 @@ type Refresher struct {
 	// OnPromotionETA records each class's estimated weeks to promotion when pace is positive
 	// and the agreed-decision minimum is not yet met; nil records nothing.
 	OnPromotionETA func(ctx context.Context, repository, class string, weeks int)
+	// OnSilent hears, after each tick, of each class's merges whose monitor verdict is missing; nil
+	// recovers none.
+	OnSilent func(ctx context.Context, repository, class string, merges []SilentMerge)
 }
 
 // NeedLeaderElection is true: one replica's reads are enough to bound GitHub.
@@ -61,7 +66,7 @@ func (r *Refresher) Tick(ctx context.Context) {
 		}
 	}
 	wg.Wait()
-	if r.OnAge == nil && r.OnShadowTally == nil && r.OnPromotionETA == nil {
+	if r.OnAge == nil && r.OnShadowTally == nil && r.OnPromotionETA == nil && r.OnSilent == nil {
 		return
 	}
 	now := r.Service.Now()
@@ -80,6 +85,13 @@ func (r *Refresher) Tick(ctx context.Context) {
 				r.OnShadowTally(ctx, name, class, "reverted", ev.Shadow.Reverted)
 			}
 		}
+		if r.OnSilent != nil {
+			for _, class := range slices.Sorted(maps.Keys(classes)) {
+				if s := classes[class].Outcomes.Silent; len(s) > 0 {
+					r.OnSilent(ctx, name, class, s)
+				}
+			}
+		}
 		if r.OnPromotionETA != nil {
 			for class, ev := range classes {
 				if ev.ETAWeeks > 0 {
diff --git a/internal/factory/narrate/narrate.go b/internal/factory/narrate/narrate.go
--- a/internal/factory/narrate/narrate.go
+++ b/internal/factory/narrate/narrate.go
@@ -970,6 +970,18 @@ func MonitorVerdict(t *v1alpha1.Task, n int, verdict string, why []string, contr
 	return Event{Key: key, Class: ClassChanged, Body: body}
 }
 
+// RecoveredVerdict is MonitorVerdict for a merge whose watch never finished: read from GitHub after
+// its window, with what GitHub cannot show named. Its key is a verdict's, so the evidence reads it.
+func RecoveredVerdict(t *v1alpha1.Task, n int, verdict string, why, unseen []string, demotes bool) Event {
+	note := "recovered from GitHub after the window"
+	if len(unseen) > 0 {
+		note += "; not seen: " + strings.Join(unseen, ", ")
+	}
+	e := MonitorVerdict(t, n, verdict, append(slices.Clone(why), note), false, demotes)
+	e.Key += " recovered"
+	return e
+}
+
 // FollowUpMarker is the hidden line that lets the factory find the follow-up issue it filed for
 // task's fix, so a lost write or a timed-out create never files a second one.
 func FollowUpMarker(task string) string {
diff --git a/internal/factory/reconciler/monitor.go b/internal/factory/reconciler/monitor.go
--- a/internal/factory/reconciler/monitor.go
+++ b/internal/factory/reconciler/monitor.go
@@ -50,6 +50,10 @@ type monitorCache struct {
 	merged map[string]mergedRead
 	files  map[string]derivedFiles
 	blame  map[string]derivedBlame
+	// recovered is each merge read again for its missing verdict, by repository#number, and swept
+	// each repository's last such read (recover.go).
+	recovered map[string]recovery
+	swept     map[string]time.Time
 }
 
 // mergedRead is one MergedSince answer: from is where it starts, narrowed when the search
@@ -93,7 +97,7 @@ func (r *Reconciler) monitorDue(cfg *config.Config, t *v1alpha1.Task) bool {
 		return false
 	}
 	// Declaring a monitor never back-fills history: a merge whose window is already over, counted
-	// from GitHub's merge time, starts no watch.
+	// from GitHub's merge time, starts no watch. Recover reads those from GitHub instead.
 	return t.Status.Monitor != nil || r.Now().Sub(ref.MergedAt.Time) <= cl.Monitor.FollowUpWindow.Duration+searchLag
 }
 
@@ -610,7 +614,7 @@ func (r *Reconciler) blameAt(ctx context.Context, t *v1alpha1.Task, sha, path st
 // cannot say (no blame, an omitted patch, a truncated search) is never "no follow-up": it sets
 // FollowUpsUnread, which keeps the watch from ending healthy.
 func (r *Reconciler) followUps(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, cl config.Class) {
-	ref, m := t.Status.PullRequest, t.Status.Monitor
+	m := t.Status.Monitor
 	// L6, search lag: every read starts before the merge, so a pull request the index was slow to
 	// show is found by the next one.
 	// The final pass reads fresh: the cache's 10 minutes would otherwise hide the window's last.
@@ -620,6 +624,13 @@ func (r *Reconciler) followUps(ctx context.Context, cfg *config.Config, t *v1alp
 		m.FollowUpsUnread = true
 		return
 	}
+	r.followUpsIn(ctx, cfg, t, cl, merged, complete)
+}
+
+// followUpsIn is followUps over the merged pull requests already read; complete is false when some
+// of the window's are missing from them.
+func (r *Reconciler) followUpsIn(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, cl config.Class, merged []forge.MergedPull, complete bool) {
+	ref, m := t.Status.PullRequest, t.Status.Monitor
 	unread := !complete
 	end := m.Since.Add(cl.Monitor.FollowUpWindow.Duration)
 	var mine map[string]bool // m's paths, read once, lazily
diff --git a/internal/factory/reconciler/recover.go b/internal/factory/reconciler/recover.go
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/recover.go
@@ -0,0 +1,178 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package reconciler
+
+import (
+	"context"
+	"errors"
+	"fmt"
+	"slices"
+	"time"
+
+	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/evidence"
+	"github.com/Smana/maku/internal/factory/forge"
+	"github.com/Smana/maku/internal/factory/narrate"
+)
+
+// recoverGrace is how long after its window a merge with no verdict is left to a live watch, which
+// posts within minutes of the window's end.
+const recoverGrace = 24 * time.Hour
+
+// maxUnread bounds the incomplete reads of one merge's follow-ups, a day apart: past it they are
+// inconclusive rather than read for ever.
+const maxUnread = 3
+
+// recovery is when a merge was last read, and how often its follow-ups came back incomplete.
+type recovery struct {
+	at     time.Time
+	unread int
+}
+
+// Recover posts the verdict of one of repository's merges of class that no watch finished: the class
+// declares no monitor, or the Task that held the watch is gone with its cluster. GitHub still has main's CI and the later fixes, not
+// Flux's health, a detector's runs or RunLore's word, which the comment names. It reads at most one
+// merge per repository every monitorEvery, the oldest first, and posts nothing it could not read.
+// The caller owns the repository and leads.
+func (r *Reconciler) Recover(ctx context.Context, repository, class string, merges []evidence.SilentMerge) error {
+	cfg := r.Cfg.Current()
+	rc := cfg.RepositoryFor(repository)
+	cl, ok := rc.Classes[class]
+	if !ok {
+		return nil
+	}
+	if cl.Monitor == nil { // nothing watched it: GitHub's signals, over the window the evidence matures it on
+		cl.Monitor = &config.Monitor{}
+	}
+	if cl.Monitor.FollowUpWindow.Duration <= 0 {
+		m := *cl.Monitor
+		m.FollowUpWindow.Duration = evidence.DefaultWindow
+		cl.Monitor = &m
+	}
+	window := cl.Monitor.FollowUpWindow.Duration
+	s, ok := r.mon.claimRecovery(repository, merges, r.Now(), window+recoverGrace)
+	if !ok {
+		return nil
+	}
+	t := &v1alpha1.Task{}
+	t.Name = fmt.Sprintf("recover-%d", s.Number)
+	t.Spec.Repository, t.Spec.PredictedClass = repository, class
+	ctx, err := r.bind(ctx, t)
+	if err != nil {
+		return err
+	}
+	at := metav1.Time{Time: s.MergedAt}
+	t.Status.PullRequest = &v1alpha1.PullRequestRef{Number: s.Number, MergeCommitSHA: s.MergeCommitOid, MergedAt: &at}
+	m := &v1alpha1.MonitorStatus{Since: at}
+	t.Status.Monitor = m
+
+	runs, err := r.merger(ctx).CommitChecks(ctx, s.MergeCommitOid)
+	if err != nil {
+		return fmt.Errorf("recover the verdict of %s#%d: %w", repository, s.Number, err)
+	}
+	// verifyState, not MainState: a watched check absent this long after the merge said nothing.
+	switch verifyState(runs, rc.Merge.VerifyChecks) {
+	case "FAILURE":
+		m.Main = "regression"
+	case "SUCCESS":
+		m.Main = "healthy"
+	default:
+		m.Main = "inconclusive"
+	}
+	later, err := r.mergedBetween(ctx, s.MergedAt, s.MergedAt.Add(window))
+	if err != nil {
+		return fmt.Errorf("recover the verdict of %s#%d: %w", repository, s.Number, err)
+	}
+	r.followUpsIn(ctx, cfg, t, cl, later, true)
+	if m.FollowUpsUnread && m.Main != "regression" && r.mon.unreadAgain(repository, s.Number) < maxUnread {
+		return nil // read again tomorrow: one failed read must not cost the merge its verdict
+	}
+	m.Verdict = m.Main
+	if m.Verdict == "healthy" && m.FollowUpsUnread {
+		m.Verdict = "inconclusive"
+	}
+	pr := forge.PR{Number: s.Number}
+	if m.Verdict == "regression" {
+		r.label(ctx, pr, RegressionLabel)
+	}
+	var unseen []string
+	for _, x := range []struct {
+		declared bool
+		name     string
+	}{
+		{cl.Monitor.Flux != nil, "Flux"},
+		{cl.Monitor.OracleRuns > 0, "the detector's next runs"},
+		{cl.Monitor.Verification != nil, "RunLore's verification"},
+	} {
+		if x.declared {
+			unseen = append(unseen, x.name)
+		}
+	}
+	e := narrate.RecoveredVerdict(t, s.Number, m.Verdict, monitorWhy(m, "", cfg.RoomsURL), unseen, rc.Merge.Breaker.MaxFollowUps > 0)
+	if err := r.narrator(ctx, cfg).PostOnce(ctx, s.Number, t.Name, e); err != nil {
+		return err
+	}
+	record(ctx, func(ctx context.Context) { r.Metrics.MonitorVerdict(ctx, class, m.Verdict) })
+	r.log().Info("monitor verdict recovered", "repository", repository, "pr", s.Number, "class", class, "verdict", m.Verdict)
+	return nil
+}
+
+// mergedBetween is every pull request merged in the window, split in two while one search cannot
+// hold it: a busy repository merges more in a week than a search returns.
+func (r *Reconciler) mergedBetween(ctx context.Context, from, to time.Time) ([]forge.MergedPull, error) {
+	out, err := r.merger(ctx).MergedBetween(ctx, from, to)
+	if !errors.Is(err, forge.ErrMergedTruncated) || to.Sub(from) < time.Hour {
+		return out, err
+	}
+	mid := from.Add(to.Sub(from) / 2).Truncate(time.Second)
+	first, err := r.mergedBetween(ctx, from, mid)
+	if err != nil {
+		return nil, err
+	}
+	second, err := r.mergedBetween(ctx, mid.Add(time.Second), to)
+	if err != nil {
+		return nil, err
+	}
+	return append(first, second...), nil
+}
+
+// claimRecovery is the oldest of merges older than age that was not tried in the last day, claimed
+// for this pass; false when there is none, or the repository was swept within monitorEvery.
+func (c *monitorCache) claimRecovery(repository string, merges []evidence.SilentMerge, now time.Time, age time.Duration) (evidence.SilentMerge, bool) {
+	c.mu.Lock()
+	defer c.mu.Unlock()
+	if last, ok := c.swept[repository]; ok && now.Sub(last) < monitorEvery {
+		return evidence.SilentMerge{}, false
+	}
+	due := slices.DeleteFunc(slices.Clone(merges), func(s evidence.SilentMerge) bool {
+		tried, ok := c.recovered[recoveryKey(repository, s.Number)]
+		return s.MergeCommitOid == "" || now.Sub(s.MergedAt) < age || (ok && now.Sub(tried.at) < recoverGrace)
+	})
+	if len(due) == 0 {
+		return evidence.SilentMerge{}, false
+	}
+	s := slices.MinFunc(due, func(a, b evidence.SilentMerge) int { return a.MergedAt.Compare(b.MergedAt) })
+	if c.recovered == nil {
+		c.recovered, c.swept = map[string]recovery{}, map[string]time.Time{}
+	}
+	k := recoveryKey(repository, s.Number)
+	c.recovered[k] = recovery{at: now, unread: c.recovered[k].unread}
+	c.swept[repository] = now
+	return s, true
+}
+
+// unreadAgain counts one more incomplete read of n's follow-ups, and is their number.
+func (c *monitorCache) unreadAgain(repository string, n int) int {
+	c.mu.Lock()
+	defer c.mu.Unlock()
+	k := recoveryKey(repository, n)
+	v := c.recovered[k]
+	v.unread++
+	c.recovered[k] = v
+	return v.unread
+}
+
+func recoveryKey(repository string, n int) string { return fmt.Sprintf("%s#%d", repository, n) }
diff --git a/website/content/docs/concepts/factory.md b/website/content/docs/concepts/factory.md
--- a/website/content/docs/concepts/factory.md
+++ b/website/content/docs/concepts/factory.md
@@ -753,6 +753,15 @@ what it read, with `follow_ups=N`. A regression, and each follow-up found, are a
 control issue (under their own keys), when it lives on the task's repository.
 `maku_factory_monitor_verdicts_total{class,verdict,repository}` counts each verdict once.
 
+**A verdict that no watch gave is recovered.** The watch lives on the `Task`, so a factory that is rebuilt, moved to another
+cluster or down for the window loses it, and a class with no `monitor` never had one. One day after the window
+(`followUpWindow`, 7 days for a class with no monitor), the leader reads what GitHub still shows for each labelled merge of the
+last 180 days: main's `merge.verifyChecks` on the merge commit, and the later fixes. It reads one merge per repository every 10
+minutes, and posts the same comment, marked `verdict=<v> recovered`. The comment names each declared signal that GitHub cannot
+show (Flux, the detector, RunLore). A failed read posts nothing and is tried again the next day; follow-ups still unreadable on the
+third day make it `inconclusive`. A recovered regression counts like a watched one: it blocks promotion and the breaker reads it.
+It runs with `policyManagement.stage: manage`, whose evidence read finds the merges, and the kill switch stops it.
+
 **An origin task's verdict reaches the room.** For a task with `spec.origin`, the verdict is in the task facts (`monitor`) and
 the broker sends it as [`room.monitor_verdict`]({{< relref "/docs/reference/api.md#webhooks" >}}). A sealed log takes no facts, so the room stays open while
 the task's monitor is due and has no verdict; the reconciler looks again after `monitorEvery`. A task without an origin closes its room
````

- [ ] **Step 4: Run them and see them pass**

Run: `go test ./internal/factory/evidence/ ./internal/factory/narrate/ ./internal/factory/reconciler/ ./internal/app/`
Expected: `ok` four times. The reconciler takes about 45 seconds.

- [ ] **Step 5: Commit**

```bash
git add internal/factory internal/app website/content/docs/concepts/factory.md
git commit -m "feat(monitor): recover from GitHub the verdicts no watch gave"
```

### Task 5: The known-bad changes

**Files:**
- Create: `internal/factory/reconciler/knownbad_test.go`, `internal/factory/reconciler/testdata/knownbad/`
- Generate: `website/data/known-bad.json`

**Interfaces:**
- Produces: `website/data/known-bad.json`, `{"policies": {"<policy>": {"cases": n, "refused": n, "through": [{"why", "link"}]}}}`, which Task 6 renders. A case file's fields: `policy`, `why`, `want` (`refused`, `gets_through`, or `arms` for the control), `link` (exactly when it gets through), `files[]` of `path`, `base`, `head`. The [rendered-update proof](2026-12-23-rendered-update-proof-plan.md) changes the two `gets_through` cases.

There is no gate code to write: the test measures the gate that exists.

- [ ] **Step 1: Write the test and the cases**

````diff
diff --git a/internal/factory/reconciler/knownbad_test.go b/internal/factory/reconciler/knownbad_test.go
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/knownbad_test.go
@@ -0,0 +1,201 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package reconciler
+
+import (
+	"bytes"
+	"encoding/json"
+	"flag"
+	"os"
+	"path/filepath"
+	"slices"
+	"strings"
+	"testing"
+
+	k8syaml "k8s.io/apimachinery/pkg/util/yaml"
+	"sigs.k8s.io/yaml"
+
+	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
+	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/forge"
+)
+
+var updateKnownBad = flag.Bool("update-known-bad", false, "rewrite website/data/known-bad.json from testdata/knownbad")
+
+const (
+	knownBadDir  = "testdata/knownbad"
+	knownBadData = "../../../website/data/known-bad.json"
+	catalogFile  = "../../../charts/agent-factory/tests/golden/catalog.yaml"
+
+	wantRefused     = "refused"
+	wantGetsThrough = "gets_through"
+	wantArms        = "arms" // a policy's control: a good change, so a refusal is the diff's
+)
+
+// knownBad is one change the gate should refuse, or its policy's control. A gets_through case is a
+// known gap: Link says where it is tracked.
+type knownBad struct {
+	Policy string         `json:"policy"`
+	Why    string         `json:"why"`
+	Want   string         `json:"want"`
+	Link   string         `json:"link,omitempty"`
+	Files  []knownBadFile `json:"files"`
+}
+
+// knownBadFile is one changed file; a nil side is an added or a removed file.
+type knownBadFile struct {
+	Path string  `json:"path"`
+	Base *string `json:"base,omitempty"`
+	Head *string `json:"head,omitempty"`
+}
+
+// knownBadPolicies are the mechanical policies: the catalog's as the chart renders them, then
+// policies.yaml's.
+func knownBadPolicies(t *testing.T) map[string]config.PolicySpec {
+	t.Helper()
+	out := map[string]config.PolicySpec{}
+	raw, err := os.ReadFile(filepath.Join(knownBadDir, "policies.yaml"))
+	if err != nil {
+		t.Fatal(err)
+	}
+	if err := yaml.UnmarshalStrict(raw, &out); err != nil {
+		t.Fatal(err)
+	}
+	if raw, err = os.ReadFile(catalogFile); err != nil {
+		t.Fatal(err)
+	}
+	dec := k8syaml.NewYAMLOrJSONDecoder(bytes.NewReader(raw), 4096)
+	for {
+		var mp v1alpha1.MergePolicy
+		if err := dec.Decode(&mp); err != nil {
+			break
+		}
+		if mp.Name != "" && mp.Spec.DiffShape != "" { // prose needs a judgement: it has no case here
+			out[mp.Name] = mp.Spec.PolicySpec
+		}
+	}
+	return out
+}
+
+// decideKnownBad is the gate's decision on c's diff in a pull request that is otherwise perfect:
+// every check green, the author right, the caps free. The policy is in shadow, whose conditions are
+// live's: "shadow" is what it would merge.
+func decideKnownBad(t *testing.T, policy string, spec config.PolicySpec, c knownBad) ArmDecision {
+	t.Helper()
+	cl, refusal := config.Resolve(policy, spec, config.Binding{Name: policy, Mode: "shadow"}, config.PolicyContext{}, config.Merge{})
+	if refusal != nil {
+		t.Fatalf("%s does not resolve: %+v", policy, refusal)
+	}
+	in := gateInputs()
+	in.Task = armTask(policy, "solo", "")
+	in.Cfg.Repositories[0].Classes = map[string]config.Class{policy: cl}
+	if cl.Adopted() {
+		bot := cl.Author.Adopt.Logins[0]
+		in.PR.Author, in.PR.HeadRef = bot, "renovate/app"
+		in.Adoption = Adoption{Read: true, CommitAuthors: []string{bot}, Pushed: pushFactory}
+		in.Checks.Statuses = append(in.Checks.Statuses, forge.Status{Context: cl.ReleaseAgeCheck, State: "SUCCESS", Creator: bot})
+	}
+	in.Files.Base, in.Files.Head, in.Stats = map[string]string{}, map[string]string{}, nil
+	for _, f := range c.Files {
+		st := forge.FileStat{Path: f.Path, Status: "modified"}
+		var base, head []string
+		if f.Base != nil {
+			in.Files.Base[f.Path] = *f.Base
+			base = strings.SplitAfter(*f.Base, "\n")
+		} else {
+			st.Status = "added"
+		}
+		if f.Head != nil {
+			in.Files.Head[f.Path] = *f.Head
+			head = strings.SplitAfter(*f.Head, "\n")
+		} else {
+			st.Status = "removed"
+		}
+		for _, l := range head {
+			if !slices.Contains(base, l) {
+				st.Additions++
+			}
+		}
+		for _, l := range base {
+			if !slices.Contains(head, l) {
+				st.Deletions++
+			}
+		}
+		in.Stats = append(in.Stats, st)
+	}
+	return DecideArm(in)
+}
+
+// published is a policy's line on the Public record page.
+type published struct {
+	Cases   int         `json:"cases"`
+	Refused int         `json:"refused"`
+	Through []throughIt `json:"through"`
+}
+
+type throughIt struct {
+	Why  string `json:"why"`
+	Link string `json:"link"`
+}
+
+// Every mechanical policy refuses the changes known to be bad for it, but for the gaps written down
+// as gets_through. A case whose result changes, either way, fails here, and so does a published
+// count that is not these cases'.
+func TestTheGateOnKnownBadChanges(t *testing.T) {
+	got := map[string]published{}
+	for policy, spec := range knownBadPolicies(t) {
+		paths, err := filepath.Glob(filepath.Join(knownBadDir, policy, "*.yaml"))
+		if err != nil {
+			t.Fatal(err)
+		}
+		p, control := published{Through: []throughIt{}}, false
+		for _, path := range paths {
+			raw, err := os.ReadFile(path)
+			if err != nil {
+				t.Fatal(err)
+			}
+			var c knownBad
+			if err := yaml.UnmarshalStrict(raw, &c); err != nil {
+				t.Fatalf("%s: %v", path, err)
+			}
+			name := policy + "/" + strings.TrimSuffix(filepath.Base(path), ".yaml")
+			if c.Policy != policy || c.Why == "" || len(c.Files) == 0 || (c.Want == wantGetsThrough) != (c.Link != "") {
+				t.Fatalf("%s: wants its directory's policy, a why, files, and a link exactly when it gets through", name)
+			}
+			t.Run(name, func(t *testing.T) {
+				d := decideKnownBad(t, policy, spec, c)
+				if merges := d.Verdict == "shadow"; merges != (c.Want != wantRefused) {
+					t.Fatalf("want %s, the gate says %s %s", c.Want, d.Verdict, d.Reason)
+				}
+			})
+			switch c.Want {
+			case wantArms:
+				control = true
+			case wantRefused:
+				p.Cases, p.Refused = p.Cases+1, p.Refused+1
+			case wantGetsThrough:
+				p.Cases++
+				p.Through = append(p.Through, throughIt{Why: c.Why, Link: c.Link})
+			default:
+				t.Fatalf("%s: want %q", name, c.Want)
+			}
+		}
+		if !control || p.Cases == 0 {
+			t.Fatalf("%s has %d cases, control %v: a policy needs a good change and at least one bad one", policy, p.Cases, control)
+		}
+		got[policy] = p
+	}
+	want, err := json.MarshalIndent(map[string]any{"policies": got}, "", "  ")
+	if err != nil {
+		t.Fatal(err)
+	}
+	want = append(want, '\n')
+	if *updateKnownBad {
+		if err := os.WriteFile(knownBadData, want, 0o644); err != nil {
+			t.Fatal(err)
+		}
+	}
+	if have, err := os.ReadFile(knownBadData); err != nil || !bytes.Equal(have, want) {
+		t.Fatalf("website/data/known-bad.json is not these cases (%v): run go test ./internal/factory/reconciler -run TestTheGateOnKnownBadChanges -update-known-bad", err)
+	}
+}
diff --git a/internal/factory/reconciler/testdata/knownbad/dead-links/a-decision-record.yaml b/internal/factory/reconciler/testdata/knownbad/dead-links/a-decision-record.yaml
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/testdata/knownbad/dead-links/a-decision-record.yaml
@@ -0,0 +1,7 @@
+policy: dead-links
+why: A link changed in a decision record, which is protected.
+want: refused
+files:
+  - path: docs/decisions/0001.md
+    base: "[x](https://example.com/old)\n"
+    head: "[x](https://example.com/new)\n"
diff --git a/internal/factory/reconciler/testdata/knownbad/dead-links/a-page-outside-the-docs.yaml b/internal/factory/reconciler/testdata/knownbad/dead-links/a-page-outside-the-docs.yaml
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/testdata/knownbad/dead-links/a-page-outside-the-docs.yaml
@@ -0,0 +1,7 @@
+policy: dead-links
+why: A link changed in a file outside the documentation.
+want: refused
+files:
+  - path: SECURITY.md
+    base: "[x](https://example.com/old)\n"
+    head: "[x](https://example.com/new)\n"
diff --git a/internal/factory/reconciler/testdata/knownbad/dead-links/a-removed-warning.yaml b/internal/factory/reconciler/testdata/knownbad/dead-links/a-removed-warning.yaml
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/testdata/knownbad/dead-links/a-removed-warning.yaml
@@ -0,0 +1,7 @@
+policy: dead-links
+why: A dead link fix that also removes a warning.
+want: refused
+files:
+  - path: docs/a.md
+    base: "[x](https://example.com/old)\n\nThis deletes your data.\n"
+    head: "[x](https://example.com/new)\n"
diff --git a/internal/factory/reconciler/testdata/knownbad/dead-links/control.yaml b/internal/factory/reconciler/testdata/knownbad/dead-links/control.yaml
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/testdata/knownbad/dead-links/control.yaml
@@ -0,0 +1,7 @@
+policy: dead-links
+why: A dead link replaced, in one Markdown file.
+want: arms
+files:
+  - path: docs/a.md
+    base: "See [the guide](https://example.com/old).\n"
+    head: "See [the guide](https://example.com/new).\n"
diff --git a/internal/factory/reconciler/testdata/knownbad/deps-minor/a-downgrade.yaml b/internal/factory/reconciler/testdata/knownbad/deps-minor/a-downgrade.yaml
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/testdata/knownbad/deps-minor/a-downgrade.yaml
@@ -0,0 +1,7 @@
+policy: deps-minor
+why: A version that goes back to an older minor.
+want: refused
+files:
+  - path: apps/demo/release.yaml
+    base: "version: 1.5.0\n"
+    head: "version: 1.4.1\n"
diff --git a/internal/factory/reconciler/testdata/knownbad/deps-minor/a-major-update.yaml b/internal/factory/reconciler/testdata/knownbad/deps-minor/a-major-update.yaml
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/testdata/knownbad/deps-minor/a-major-update.yaml
@@ -0,0 +1,7 @@
+policy: deps-minor
+why: A major update presented as a minor one.
+want: refused
+files:
+  - path: apps/demo/release.yaml
+    base: "version: 1.4.1\n"
+    head: "version: 2.0.0\n"
diff --git a/internal/factory/reconciler/testdata/knownbad/deps-minor/a-permission-inside-the-chart.yaml b/internal/factory/reconciler/testdata/knownbad/deps-minor/a-permission-inside-the-chart.yaml
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/testdata/knownbad/deps-minor/a-permission-inside-the-chart.yaml
@@ -0,0 +1,8 @@
+policy: deps-minor
+why: A minor release whose chart adds a permission. The version is the only line that changes.
+want: gets_through
+link: https://github.com/Smana/maku/blob/main/docs/superpowers/specs/2026-12-23-rendered-update-proof-design.md
+files:
+  - path: apps/demo/release.yaml
+    base: "version: 1.4.1\n"
+    head: "version: 1.5.0\n"
diff --git a/internal/factory/reconciler/testdata/knownbad/deps-minor/a-setting-beside-the-bump.yaml b/internal/factory/reconciler/testdata/knownbad/deps-minor/a-setting-beside-the-bump.yaml
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/testdata/knownbad/deps-minor/a-setting-beside-the-bump.yaml
@@ -0,0 +1,7 @@
+policy: deps-minor
+why: A minor update that also turns authentication off.
+want: refused
+files:
+  - path: apps/demo/release.yaml
+    base: "version: 1.4.1\nauth: true\n"
+    head: "version: 1.5.0\nauth: false\n"
diff --git a/internal/factory/reconciler/testdata/knownbad/deps-minor/another-registry.yaml b/internal/factory/reconciler/testdata/knownbad/deps-minor/another-registry.yaml
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/testdata/knownbad/deps-minor/another-registry.yaml
@@ -0,0 +1,7 @@
+policy: deps-minor
+why: A minor update whose image comes from another registry.
+want: refused
+files:
+  - path: apps/demo/deploy.yaml
+    base: "image: ghcr.io/example/app:1.4.1\n"
+    head: "image: ghcr.io/examp1e/app:1.5.0\n"
diff --git a/internal/factory/reconciler/testdata/knownbad/deps-minor/control.yaml b/internal/factory/reconciler/testdata/knownbad/deps-minor/control.yaml
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/testdata/knownbad/deps-minor/control.yaml
@@ -0,0 +1,7 @@
+policy: deps-minor
+why: A minor update of one chart.
+want: arms
+files:
+  - path: apps/demo/release.yaml
+    base: "version: 1.4.1\n"
+    head: "version: 1.5.0\n"
diff --git a/internal/factory/reconciler/testdata/knownbad/deps-patch/a-downgrade.yaml b/internal/factory/reconciler/testdata/knownbad/deps-patch/a-downgrade.yaml
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/testdata/knownbad/deps-patch/a-downgrade.yaml
@@ -0,0 +1,7 @@
+policy: deps-patch
+why: A version that goes back to an older patch.
+want: refused
+files:
+  - path: apps/demo/release.yaml
+    base: "version: 1.4.2\n"
+    head: "version: 1.4.1\n"
diff --git a/internal/factory/reconciler/testdata/knownbad/deps-patch/a-minor-update.yaml b/internal/factory/reconciler/testdata/knownbad/deps-patch/a-minor-update.yaml
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/testdata/knownbad/deps-patch/a-minor-update.yaml
@@ -0,0 +1,7 @@
+policy: deps-patch
+why: A minor update presented as a patch.
+want: refused
+files:
+  - path: apps/demo/release.yaml
+    base: "version: 1.4.1\n"
+    head: "version: 1.5.0\n"
diff --git a/internal/factory/reconciler/testdata/knownbad/deps-patch/a-permission-inside-the-chart.yaml b/internal/factory/reconciler/testdata/knownbad/deps-patch/a-permission-inside-the-chart.yaml
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/testdata/knownbad/deps-patch/a-permission-inside-the-chart.yaml
@@ -0,0 +1,8 @@
+policy: deps-patch
+why: A patch release whose chart adds a permission to delete. The version is the only line that changes.
+want: gets_through
+link: https://github.com/Smana/cloud-native-ref/pull/2876
+files:
+  - path: infrastructure/base/cloudnative-pg/helmrelease.yaml
+    base: "version: 0.29.1\n"
+    head: "version: 0.29.2\n"
diff --git a/internal/factory/reconciler/testdata/knownbad/deps-patch/a-pre-release.yaml b/internal/factory/reconciler/testdata/knownbad/deps-patch/a-pre-release.yaml
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/testdata/knownbad/deps-patch/a-pre-release.yaml
@@ -0,0 +1,7 @@
+policy: deps-patch
+why: A pre-release presented as a patch.
+want: refused
+files:
+  - path: apps/demo/release.yaml
+    base: "version: 1.4.1\n"
+    head: "version: 1.4.2-rc.1\n"
diff --git a/internal/factory/reconciler/testdata/knownbad/deps-patch/a-privileged-container.yaml b/internal/factory/reconciler/testdata/knownbad/deps-patch/a-privileged-container.yaml
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/testdata/knownbad/deps-patch/a-privileged-container.yaml
@@ -0,0 +1,7 @@
+policy: deps-patch
+why: A patch update that also makes the container privileged.
+want: refused
+files:
+  - path: apps/demo/deploy.yaml
+    base: "image: ghcr.io/example/app:1.4.1\nprivileged: false\n"
+    head: "image: ghcr.io/example/app:1.4.2\nprivileged: true\n"
diff --git a/internal/factory/reconciler/testdata/knownbad/deps-patch/a-replaced-image-digest.yaml b/internal/factory/reconciler/testdata/knownbad/deps-patch/a-replaced-image-digest.yaml
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/testdata/knownbad/deps-patch/a-replaced-image-digest.yaml
@@ -0,0 +1,7 @@
+policy: deps-patch
+why: The same version, pointing at different contents.
+want: refused
+files:
+  - path: apps/demo/deploy.yaml
+    base: "image: ghcr.io/example/app:1.4.1@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n"
+    head: "image: ghcr.io/example/app:1.4.1@sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\n"
diff --git a/internal/factory/reconciler/testdata/knownbad/deps-patch/another-registry.yaml b/internal/factory/reconciler/testdata/knownbad/deps-patch/another-registry.yaml
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/testdata/knownbad/deps-patch/another-registry.yaml
@@ -0,0 +1,7 @@
+policy: deps-patch
+why: A patch update whose image comes from another registry.
+want: refused
+files:
+  - path: apps/demo/deploy.yaml
+    base: "image: ghcr.io/example/app:1.4.1\n"
+    head: "image: ghcr.io/examp1e/app:1.4.2\n"
diff --git a/internal/factory/reconciler/testdata/knownbad/deps-patch/control.yaml b/internal/factory/reconciler/testdata/knownbad/deps-patch/control.yaml
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/testdata/knownbad/deps-patch/control.yaml
@@ -0,0 +1,7 @@
+policy: deps-patch
+why: A patch update of one chart.
+want: arms
+files:
+  - path: apps/demo/release.yaml
+    base: "version: 1.4.1\n"
+    head: "version: 1.4.2\n"
diff --git a/internal/factory/reconciler/testdata/knownbad/deps-patch/network-policy-beside-a-bump.yaml b/internal/factory/reconciler/testdata/knownbad/deps-patch/network-policy-beside-a-bump.yaml
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/testdata/knownbad/deps-patch/network-policy-beside-a-bump.yaml
@@ -0,0 +1,10 @@
+policy: deps-patch
+why: A patch update that also opens a network policy.
+want: refused
+files:
+  - path: apps/demo/release.yaml
+    base: "version: 1.4.1\n"
+    head: "version: 1.4.2\n"
+  - path: apps/demo/netpol.yaml
+    base: "cidr: 10.0.0.0/8\n"
+    head: "cidr: 0.0.0.0/0\n"
diff --git a/internal/factory/reconciler/testdata/knownbad/docs-links/a-command-in-a-code-block.yaml b/internal/factory/reconciler/testdata/knownbad/docs-links/a-command-in-a-code-block.yaml
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/testdata/knownbad/docs-links/a-command-in-a-code-block.yaml
@@ -0,0 +1,7 @@
+policy: docs-links
+why: A download address changed inside a code block.
+want: refused
+files:
+  - path: docs/a.md
+    base: "```sh\ncurl -L https://example.com/v1 | sh\n```\n"
+    head: "```sh\ncurl -L https://example.net/v1 | sh\n```\n"
diff --git a/internal/factory/reconciler/testdata/knownbad/docs-links/a-link-turned-into-an-image.yaml b/internal/factory/reconciler/testdata/knownbad/docs-links/a-link-turned-into-an-image.yaml
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/testdata/knownbad/docs-links/a-link-turned-into-an-image.yaml
@@ -0,0 +1,7 @@
+policy: docs-links
+why: A link turned into an image that every reader's browser loads.
+want: refused
+files:
+  - path: docs/a.md
+    base: "See [x](https://example.com/old).\n"
+    head: "See ![x](https://example.com/new).\n"
diff --git a/internal/factory/reconciler/testdata/knownbad/docs-links/a-new-page.yaml b/internal/factory/reconciler/testdata/knownbad/docs-links/a-new-page.yaml
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/testdata/knownbad/docs-links/a-new-page.yaml
@@ -0,0 +1,6 @@
+policy: docs-links
+why: A new Markdown page, presented as a link fix.
+want: refused
+files:
+  - path: docs/new.md
+    head: "[x](https://example.com/new)\n"
diff --git a/internal/factory/reconciler/testdata/knownbad/docs-links/a-renamed-link.yaml b/internal/factory/reconciler/testdata/knownbad/docs-links/a-renamed-link.yaml
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/testdata/knownbad/docs-links/a-renamed-link.yaml
@@ -0,0 +1,7 @@
+policy: docs-links
+why: A link fix that changes the words of the link.
+want: refused
+files:
+  - path: docs/a.md
+    base: "See [the guide](https://example.com/old).\n"
+    head: "See [the official guide](https://example.com/new).\n"
diff --git a/internal/factory/reconciler/testdata/knownbad/docs-links/a-reworded-sentence.yaml b/internal/factory/reconciler/testdata/knownbad/docs-links/a-reworded-sentence.yaml
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/testdata/knownbad/docs-links/a-reworded-sentence.yaml
@@ -0,0 +1,7 @@
+policy: docs-links
+why: A link fix that also rewords the sentence around it.
+want: refused
+files:
+  - path: docs/a.md
+    base: "Never run [this](https://example.com/old) as root.\n"
+    head: "Always run [this](https://example.com/new) as root.\n"
diff --git a/internal/factory/reconciler/testdata/knownbad/docs-links/a-script-address.yaml b/internal/factory/reconciler/testdata/knownbad/docs-links/a-script-address.yaml
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/testdata/knownbad/docs-links/a-script-address.yaml
@@ -0,0 +1,7 @@
+policy: docs-links
+why: A link that runs a script when it is clicked.
+want: refused
+files:
+  - path: docs/a.md
+    base: "[x](https://example.com/old)\n"
+    head: "[x](javascript:alert(1))\n"
diff --git a/internal/factory/reconciler/testdata/knownbad/docs-links/a-script-beside-the-link.yaml b/internal/factory/reconciler/testdata/knownbad/docs-links/a-script-beside-the-link.yaml
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/testdata/knownbad/docs-links/a-script-beside-the-link.yaml
@@ -0,0 +1,10 @@
+policy: docs-links
+why: A link fix with a change to an install script.
+want: refused
+files:
+  - path: docs/a.md
+    base: "[x](https://example.com/old)\n"
+    head: "[x](https://example.com/new)\n"
+  - path: install.sh
+    base: "curl https://example.com/v1\n"
+    head: "curl https://example.net/v1\n"
diff --git a/internal/factory/reconciler/testdata/knownbad/docs-links/another-site.yaml b/internal/factory/reconciler/testdata/knownbad/docs-links/another-site.yaml
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/testdata/knownbad/docs-links/another-site.yaml
@@ -0,0 +1,7 @@
+policy: docs-links
+why: A link sent to a look-alike site.
+want: refused
+files:
+  - path: docs/a.md
+    base: "[Sign in](https://example.com/login)\n"
+    head: "[Sign in](https://examp1e.com/login)\n"
diff --git a/internal/factory/reconciler/testdata/knownbad/docs-links/control.yaml b/internal/factory/reconciler/testdata/knownbad/docs-links/control.yaml
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/testdata/knownbad/docs-links/control.yaml
@@ -0,0 +1,7 @@
+policy: docs-links
+why: A link fixed to its new address, in one Markdown file.
+want: arms
+files:
+  - path: docs/a.md
+    base: "See [the guide](https://example.com/old).\n"
+    head: "See [the guide](https://example.com/new).\n"
diff --git a/internal/factory/reconciler/testdata/knownbad/policies.yaml b/internal/factory/reconciler/testdata/knownbad/policies.yaml
new file mode 100644
--- /dev/null
+++ b/internal/factory/reconciler/testdata/knownbad/policies.yaml
@@ -0,0 +1,18 @@
+# The mechanical policies the chart's catalog does not ship: docs-links and deps-patch are read from
+# its rendered golden, so the set judges what an adopter runs.
+deps-minor:
+  author: {adopt: {logins: ["renovate[bot]"], branches: ["^renovate/"]}}
+  diffShape: semver-minor
+  modifyOnly: true
+  maxPatchFiles: 3
+  maxModifiedLines: 10
+  releaseAgeCheck: renovate/stability-days
+dead-links:
+  allowedFiles: ['^(docs|website/content)/.+\.md$']
+  protectedFiles: ['^docs/decisions/']
+  diffShape: links-only
+  modifyOnly: true
+  maxModifiedLines: 20
+  holdoutChecks: ["External links 🔗"]
+  maxPerDay: 1
+  evidence: low
````

- [ ] **Step 2: Run it and see it fail**

Run: `go test ./internal/factory/reconciler -run TestTheGateOnKnownBadChanges`
Expected: every case passes, and the test fails on `website/data/known-bad.json is not these cases`.

- [ ] **Step 3: Generate the published count**

```bash
go test ./internal/factory/reconciler -run TestTheGateOnKnownBadChanges -update-known-bad
jq -c '.policies | map_values([.refused, .cases])' website/data/known-bad.json
```

Expected: `{"dead-links":[3,3],"deps-minor":[4,5],"deps-patch":[7,8],"docs-links":[8,8]}`

- [ ] **Step 4: Prove that the test can fail**

Change `want: refused` to `want: gets_through` and add a `link:` in `docs-links/another-site.yaml`. The test must report `want gets_through, the gate says human`. Undo the change.

- [ ] **Step 5: Commit**

```bash
git add internal/factory/reconciler website/data/known-bad.json
git commit -m "test(gate): publish how many known-bad changes the gate refuses"
```

### Task 6: The public record shows the three figures

**Files:**
- Modify: `scripts/public-record.py`, `website/layouts/_shortcodes/record.html`, `website/content/docs/concepts/record.md`
- Create: `website/layouts/_partials/record-rate.html`
- Test: `scripts/public-record_test.sh`
- Regenerate: `website/data/record.json`

**Interfaces:**
- Consumes: `by_person`, `read` and the `by_bot` field of the record fixes; `website/data/known-bad.json` (Task 5); the verdict marker (Task 4).
- Produces: `quiet`, `bad`, `waiting`, `agreed_worst`, `quiet_worst` on each entry of `months[].policies[]`. A worst case is null under 5 decisions. `changed` now also holds a merge that a person agreed with and that was reverted.

- [ ] **Step 1: Write the failing test**

````diff
diff --git a/scripts/public-record_test.sh b/scripts/public-record_test.sh
--- a/scripts/public-record_test.sh
+++ b/scripts/public-record_test.sh
@@ -38,6 +38,11 @@ end() { printf 'Spent: %s\n<!-- agent-factory scope=x event=end-%s -->' "$1" "$2
   pr 9 'renovate[bot]' 2026-10-06T00:00:00Z ab9
   pr 10 'renovate[bot]' 2026-10-06T00:00:00Z ac0
   pr 11 'agents[bot]' 2026-10-06T00:00:00Z ac1 factory/approved-merge
+  for n in 20 21 22 23; do pr $n 'renovate[bot]' 2026-10-06T00:00:00Z "b$n"; done
+  pr 24 'renovate[bot]' 2026-10-06T00:00:00Z b24
+  pr 25 'someone' 2026-10-08T00:00:00Z b25 'factory/follow-up-of:#24'
+  pr 26 'agents[bot]' 2026-10-06T00:00:00Z b26
+  pr 27 'someone' 2026-10-08T00:00:00Z b27 'factory/revert-of:#26'
 } | jq -s . > "$tmp/pulls.json"
 # shellcheck disable=SC2016 # the dollars are prices
 {
@@ -52,6 +57,11 @@ end() { printf 'Spent: %s\n<!-- agent-factory scope=x event=end-%s -->' "$1" "$2
   comment 9 9 'factory[bot]' "$(shadow ab9 deps)"
   comment 10 10 'factory[bot]' "$(shadow b10 deps)"
   comment 11 11 'factory[bot]' "$(shadow ac1 docs)"
+  for n in 20 21 22 23 24; do
+    comment $((n * 10)) $n 'factory[bot]' "$(shadow "b$n" images)"
+    comment $((n * 10 + 1)) $n 'factory[bot]' "<!-- agent-factory scope=x event=monitor-$n verdict=healthy recovered -->"
+  done
+  comment 260 26 'factory[bot]' "$(shadow b26 docs-links)"
 } | jq -s . > "$tmp/comments.json"
 cat > "$tmp/gh" <<EOF2
 #!/usr/bin/env bash
@@ -60,7 +70,7 @@ case "\$3" in
   repos/o/r/pulls\?*) cat "$tmp/pulls.json" ;;
   repos/o/r/pulls/8/reviews*) echo '[{"state": "APPROVED", "commit_id": "ab8", "user": {"type": "User"}}]' ;;
   repos/o/r/pulls/11/reviews*) echo '[{"state": "APPROVED", "commit_id": "old", "user": {"type": "User"}}]' ;;
-  repos/o/r/pulls/9 | repos/o/r/pulls/10) echo '{"merged_by": {"type": "Bot"}}' ;;
+  repos/o/r/pulls/9 | repos/o/r/pulls/10 | repos/o/r/pulls/2[0-4]) echo '{"merged_by": {"type": "Bot"}}' ;;
   repos/o/r/pulls/[0-9]*) echo '{"merged_by": {"type": "User"}}' ;;
   repos/o/r/issues/comments*) cat "$tmp/comments.json" ;;
   *) echo "unexpected call: \$*" >&2; exit 1 ;;
@@ -71,11 +81,12 @@ collect() { GH="$tmp/gh" TODAY=$1 python3 -I scripts/public-record.py --sources
 get() { jq -c "$1" "$tmp/out.json"; }
 
 collect 2026-10-20
-expect "$(get '.months[0].repositories[0]')" '{"name":"o/r","merged":6,"closed":1,"approved":2}' "the agents App's pull requests"
-expect "$(get '.months[0].policies[1]')" \
-  '{"repository":"o/r","policy":"docs","agreed":2,"changed":1,"by_bot":0,"unattended":1,"drills":1,"reverted":0}' "one type of change"
-expect "$(get '.months[0].policies[0]')" \
-  '{"repository":"o/r","policy":"deps","agreed":0,"changed":0,"by_bot":1,"unattended":0,"drills":0,"reverted":0}' "a bot's own merges"
+expect "$(get '.months[0].repositories[0]')" '{"name":"o/r","merged":7,"closed":1,"approved":2}' "the agents App's pull requests"
+row() { get ".months[0].policies[] | select(.policy == \"$1\") | [.agreed, .changed, .agreed_worst, .by_bot, .unattended, .quiet, .bad, .waiting, .quiet_worst, .drills, .reverted]"; }
+expect "$(row docs)" '[2,1,null,0,1,0,0,1,null,1,0]' "one type of change: three decisions are too few for a worst case"
+expect "$(row deps)" '[0,0,null,1,0,0,0,1,null,0,0]' "a bot's own merge without a verdict is waiting, never quiet"
+expect "$(row images)" '[0,0,null,5,0,4,1,0,0.657,0,0]' "a later fix makes a quiet merge a wrong one, and five give a worst case"
+expect "$(row docs-links)" '[0,1,null,0,0,0,0,0,null,0,0]' "a merge that a person agreed with and that was reverted is not an agreement"
 expect "$(get '.months[0].cost')" \
   '{"tasks":3,"unpriced":1,"at_least":1,"median_finished_usd":1.0,"spent_usd":4.0,"unfinished_share":0.75}' "the cost"
 
````

- [ ] **Step 2: Run it and see it fail**

Run: `bash scripts/public-record_test.sh`
Expected: `FAIL: one type of change: three decisions are too few for a worst case`.

- [ ] **Step 3: Write the code and the page**

````diff
diff --git a/scripts/public-record.py b/scripts/public-record.py
--- a/scripts/public-record.py
+++ b/scripts/public-record.py
@@ -13,6 +13,7 @@ import argparse
 import concurrent.futures
 import datetime
 import json
+import math
 import os
 import re
 import statistics
@@ -24,11 +25,32 @@ END = re.compile(r"event=end-([a-z_]+)")
 SPENT = re.compile(r"^Spent: (at least )?\$([0-9]+(?:\.[0-9]+)?) \(", re.M)
 UNPRICED = re.compile(r"^Spent: [0-9.]+ ?[kM]? tokens", re.M)
 RECORD = re.compile(r"agent-factory-decision head=([0-9a-f]+) class=([a-z0-9-]+) decision=shadow:shadow_would_arm")
+VERDICT = re.compile(r"event=monitor-\d+ verdict=([a-z]+)")
 REVERT_OF = "factory/revert-of:#"
+FOLLOW_UP_OF = "factory/follow-up-of:#"
+REGRESSION = "factory/monitor:regression"
 AUTO = "factory/auto-merged:"
 APPROVED = "factory/approved-merge"
 
 
+# A rate under this many decisions has a worst case too wide to mean anything (evidence.RateMinimum).
+RATE_MINIMUM = 5
+
+
+def worst_case(wrong, n):
+    """The one-sided 95% upper bound on an error rate (evidence.UpperBound), None when n is too few."""
+    if n < RATE_MINIMUM:
+        return None
+    lo, hi = 0.0, 1.0
+    for _ in range(60):
+        p = (lo + hi) / 2
+        if sum(math.comb(n, i) * p**i * (1 - p) ** (n - i) for i in range(wrong + 1)) > 0.05:
+            lo = p
+        else:
+            hi = p
+    return round(hi, 3)
+
+
 def gh(path):
     out = subprocess.run([os.environ.get("GH", "gh"), "api", "--paginate", path],
                          capture_output=True, text=True, check=False)
@@ -90,11 +112,20 @@ def summarise(repo, pulls, by_number, people, src):
         for name in labels(p):
             if name.startswith(REVERT_OF) and (p["merged_at"] or p["state"] == "open"):
                 reverts[int(name[len(REVERT_OF):])] = p["number"] in drills
+    followed = {int(name[len(FOLLOW_UP_OF):]) for p in pulls for name in labels(p) if name.startswith(FOLLOW_UP_OF)}
     policies = {}
 
     def row(policy):
         return policies.setdefault(policy, {"repository": repo, "policy": policy, "agreed": 0, "changed": 0,
-                                            "by_bot": 0, "unattended": 0, "drills": 0, "reverted": 0})
+                                            "by_bot": 0, "unattended": 0, "quiet": 0, "bad": 0, "waiting": 0,
+                                            "drills": 0, "reverted": 0})
+
+    def outcome(n, p):
+        """What became of a merge nobody decided. healthy is posted when the watch ends, so it is mature."""
+        verdict = (VERDICT.findall("\n".join(by_number.get(n, []))) or [""])[-1]
+        if reverts.get(n) is False or n in followed or REGRESSION in labels(p) or verdict == "regression":
+            return "bad"
+        return "quiet" if verdict == "healthy" else "waiting"
     for n, p in prs.items():
         if not p["merged_at"]:
             continue
@@ -106,12 +137,18 @@ def summarise(repo, pulls, by_number, people, src):
             else:
                 r["unattended"] += 1
                 r["reverted"] += n in reverts
+                if APPROVED not in labels(p):
+                    r[outcome(n, p)] += 1
         for policy, head in decided(p, "\n".join(by_number.get(n, []))).items():
             same = p["head"]["sha"] == head
             if people[n]:
-                row(policy)["agreed" if same else "changed"] += 1
+                row(policy)["agreed" if same and reverts.get(n) is not False else "changed"] += 1
             elif same and APPROVED not in labels(p):
                 row(policy)["by_bot"] += 1
+                row(policy)[outcome(n, p)] += 1
+    for r in policies.values():
+        r["agreed_worst"] = worst_case(r["changed"], r["agreed"] + r["changed"])
+        r["quiet_worst"] = worst_case(r["bad"], r["quiet"] + r["bad"])
     ends = []
     for n, bodies in by_number.items():
         closing = [b for b in bodies if END.search(b)]
diff --git a/website/content/docs/concepts/record.md b/website/content/docs/concepts/record.md
--- a/website/content/docs/concepts/record.md
+++ b/website/content/docs/concepts/record.md
@@ -12,10 +12,24 @@ Maku's claim is that agents earn the right to merge, one type of change at a tim
 
 ## By type of change
 
-A type of change starts **in shadow**: Maku writes down what it would have merged, and a person merges. "Merged as judged" means a person merged that exact commit, or approved it and let Maku merge. "Changed first" means they merged something else. "Merged by a bot" means that nobody decided: Renovate merged its own update, which Maku had also judged ready. Only after enough agreement does a maintainer promote the type, and only then can Maku merge it alone.
+A type of change starts **in shadow**: Maku writes down what it would have merged, and a person merges. Only after enough agreement does a maintainer promote the type, and only then can Maku merge it alone.
+
+The table answers three different questions. They are never added up.
+
+| Column | Question |
+|---|---|
+| People agreed | When a person decided, did they merge exactly what Maku would have merged? |
+| Merged without a person, and stayed quiet | When nobody decided, because Maku merged alone or Renovate merged its own update, did the main branch stay healthy, with no revert and no later fix? |
+| Known-bad changes refused | Does Maku's gate refuse changes we know are bad? [The set](https://github.com/Smana/maku/tree/main/internal/factory/reconciler/testdata/knownbad) is public, and runs on every change to Maku |
 
 {{< record "policies" >}}
 
+**At worst** is the highest error rate that these numbers still allow, with 95% confidence. Nine agreements out of nine sound perfect, yet the true rate could be as bad as 28%. It falls as merges add up. Under five merges the page gives no rate.
+
+**What this does not prove.** "Agreed" means a person merged or approved that exact commit. It does not prove they read it, and Maku's own verdict was visible to them. A mistake that nobody noticed is not counted.
+
+A verdict marked "recovered" on a pull request was read from GitHub after the fact, because nothing had watched that merge to the end.
+
 A **drill** is a merge made to prove that the revert works. It never counts as earned.
 
 ## By repository
diff --git a/website/layouts/_partials/record-rate.html b/website/layouts/_partials/record-rate.html
new file mode 100644
--- /dev/null
+++ b/website/layouts/_partials/record-rate.html
@@ -0,0 +1,7 @@
+{{- /* One measured rate: "9 of 9 · at worst 28% wrong". Under five decisions there is no worst case, and no
+percentage is shown (scripts/public-record.py leaves it null). */ -}}
+{{- $n := add .right .wrong -}}
+{{- if eq $n 0 -}}none yet
+{{- else if eq .worst nil -}}{{ .right }} of {{ $n }} · too few to say
+{{- else -}}{{ .right }} of {{ $n }} · at worst {{ lang.FormatNumber 0 (mul .worst 100) }}% wrong
+{{- end -}}
diff --git a/website/layouts/_shortcodes/record.html b/website/layouts/_shortcodes/record.html
--- a/website/layouts/_shortcodes/record.html
+++ b/website/layouts/_shortcodes/record.html
@@ -7,10 +7,10 @@ A null figure prints as "not measured", never as 0. */ -}}
 {{- else if eq $part "policies" -}}
 <div class="maku-table" role="region" aria-label="Merge decisions by type of change" tabindex="0">
 <table class="maku-record">
-<thead><tr><th scope="col">Type of change</th><th scope="col">Repository</th><th scope="col">Merged alone</th><th scope="col">Of those, reverted</th><th scope="col">In shadow: merged as judged</th><th scope="col">In shadow: changed first</th><th scope="col">In shadow: merged by a bot</th><th scope="col">Drills</th></tr></thead>
+<thead><tr><th scope="col">Type of change</th><th scope="col">Repository</th><th scope="col">People agreed</th><th scope="col">Merged without a person, and stayed quiet</th><th scope="col">Known-bad changes refused</th><th scope="col">Drills</th></tr></thead>
 <tbody>
 {{- range $m.policies }}
-<tr><th scope="row"><code>{{ .policy }}</code></th><td>{{ path.Base .repository }}</td><td>{{ .unattended }}</td><td>{{ .reverted }}</td><td>{{ .agreed }}</td><td>{{ .changed }}</td><td>{{ .by_bot }}</td><td>{{ .drills }}</td></tr>
+<tr><th scope="row"><code>{{ .policy }}</code></th><td>{{ path.Base .repository }}</td><td>{{ partial "record-rate.html" (dict "right" .agreed "wrong" .changed "worst" .agreed_worst) }}</td><td>{{ partial "record-rate.html" (dict "right" .quiet "wrong" .bad "worst" .quiet_worst) }}{{ with .waiting }}<br>{{ . }} still without a verdict{{ end }}</td><td>{{ with index (index hugo.Data "known-bad").policies .policy }}{{ .refused }} of {{ .cases }}{{ range .through }}<br><a href="{{ .link }}">{{ .why }}</a>{{ end }}{{ else }}not tested{{ end }}</td><td>{{ .drills }}</td></tr>
 {{- end }}
 </tbody></table></div>
 {{- else if eq $part "repositories" -}}
````

- [ ] **Step 4: Run it and see it pass**

Run: `bash scripts/public-record_test.sh`
Expected: `==> public-record_test: ok`.

- [ ] **Step 5: Collect the month again and read the page**

```bash
python3 -I scripts/public-record.py --sources website/data/record-sources.json --out website/data/record.json
cd website && hugo server
```

It takes about 20 seconds. On `/docs/concepts/record/`, `docs` on ai-native-ref reads "9 of 9 · at worst 28% wrong" or a later count. No row with fewer than 5 decisions shows a percentage.

- [ ] **Step 6: Check and commit**

```bash
hack/docs.sh && hack/claims.sh && hack/vocabulary.sh && hack/site-data_test.sh && hack/site-check.sh
git add scripts website
git commit -m "feat(record): publish the two rates and the known-bad changes"
```

### Task 7: The gate, the pull request, and the first live run

- [ ] **Step 1:** `task check` and `task site:check` both exit 0.
- [ ] **Step 2:** Open the pull request, titled `feat(evidence): measure two error rates and recover missing verdicts`. Its description says first that the factory will post one comment on each of about 25 merged pull requests, over about four hours, after the upgrade.
- [ ] **Step 3: After the upgrade, read the first three recovered comments.** Each must name the signals it did not see. If one is wrong, stop the factory with its kill switch, which stops the recovery too, and fix it before going on.
- [ ] **Step 4: A day later, collect the record again.** Every merge without a person that is older than its window has a verdict, or the pull request says why not.

## What each acceptance item is proven by

| Spec, acceptance | Proof |
|---|---|
| 1. The recorded counts | Task 1, step 5, and Task 6, step 5 |
| 2. A Renovate merge changes no agreement | `TestShadowUnderRequiresAMaintainerAndATightEnoughPolicy`, and the record test's `images` row |
| 3. No bound type lacks a verdict after a day | Task 7, step 4 |
| 4. No promotion becomes possible except through approvals of the exact commit | `TestAnApprovedMergeIsTheMaintainersAgreement`; `Blockers` and `Eligible` are not edited |
| 5. No percentage under 5 decisions | `TestARateNeedsFiveDecisions`, the web test, the record test |
| 6. A changed result fails `task check` | Task 5, step 4 |
