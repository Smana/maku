// SPDX-License-Identifier: Apache-2.0

package evidence

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/decision"
)

// fixture is a file of testdata/records, pull requests or reverts in gh's shape.
func fixture[T any](t *testing.T, name string) T {
	t.Helper()
	return testData[T](t, filepath.Join("testdata", "records", name))
}

func testData[T any](t *testing.T, name string) T {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

var logins = Logins{Factory: "ogenki-agent-factory", Merger: "ogenki-agent-merger"}

const repo = "Smana/cloud-native-ref"

// The newest factory record of each pull request counts, for docs-links:
//
//	#21 would-arm a21, merged at a21, drill-reverted
//	#22 a holdout_red hand-off, then the newer would-arm a22, merged at a22
//	#23 would-arm a23, merged at b23 (changed)
//	#24, #25 hand-offs patch_too_large, merged at the head they judged (#25's diff unread)
//	#26 hand-off file_not_allowed a26, merged at b26
//	#27 a not_mergeable hand-off whose record reads arm:armed: no arm, and no class row's refusal
//	#28 another class's
//	#29 would-arm a29 that names no reviewer, merged at a29, reverted
//	#31 armed, merged by the merger
//	#32 a record in someone else's comment
func TestShadowOnTheDecisionFixture(t *testing.T) {
	got := Shadow(fixture[[]PR](t, "prs-decisions.json"), fixture[[]Revert](t, "reverts-drill.json"), "docs-links", repo, logins)
	want := ShadowTally{MergedUnchanged: 2, Changed: 1, Reverted: 1, Drill: 1, Refused: 3, RefusedMergedUnchanged: 2,
		Reviewers:    []Reviewer{{Model: "glm-5.3", MergedUnchanged: 2}, {Model: "kimi-k3", Changed: 1}},
		ByGeneration: []GenerationCount{{Generation: 4, MergedUnchanged: 1}, {Before: true, MergedUnchanged: 1, Changed: 1}},
		Judged:       []int{21, 22, 23, 29}, Drilled: []int{21}}
	got.Agreed, got.Wrong = nil, nil // TestTheCountRestartsAfterAWrongCall
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

// The adopted block: Renovate's pull requests, judged by WouldArmAdopted comments.
func TestShadowOnTheAdoptedFixture(t *testing.T) {
	got := Shadow(fixture[[]PR](t, "prs-adopted.json"), nil, "deps-patch", repo, logins)
	if got.MergedUnchanged != 1 || got.Changed != 1 || got.Reverted != 0 || got.AutoMerged != 0 || got.Drill != 0 {
		t.Fatalf("%+v", got)
	}
}

// Only the factory's head-pinned would-arm comments count,
// the newest decides, a merge at another head is changed, a merger's merge is auto_merged.
func TestShadowCountsOnlyTheFactorysHeadPinnedComments(t *testing.T) {
	wa := func(author, at, class, head string) Comment {
		ts, _ := time.Parse(time.RFC3339, at)
		return Comment{Author: Actor{Login: author}, CreatedAt: ts,
			Body: "would auto-merge: `" + class + "`\n\n<!-- agent-factory scope=x event=would-arm-1 head=" + head + " -->"}
	}
	pr := func(n int, head, by string, cs ...Comment) PR {
		return PR{Number: n, HeadRefOid: head, MergedBy: &Actor{Login: by}, Comments: cs}
	}
	prs := []PR{
		pr(1, "aaa", "Smana", wa("ogenki-agent-factory", "2026-10-01T00:00:00Z", "docs-links", "aaa")),
		pr(2, "bbb", "Smana", wa("app/ogenki-agent-factory", "2026-10-01T00:00:00Z", "docs-links", "aaa")),
		pr(3, "ccc", "Smana", wa("ogenki-agent-factory", "2026-10-01T00:00:00Z", "docs-links", "bbb"), wa("ogenki-agent-factory", "2026-10-02T00:00:00Z", "docs-links", "ccc")),
		pr(4, "ddd", "Smana", wa("someone", "2026-10-01T00:00:00Z", "docs-links", "ddd")),
		pr(5, "eee", "Smana", wa("ogenki-agent-factory", "2026-10-01T00:00:00Z", "review", "eee")),
		pr(6, "fff", "Smana", wa("ogenki-agent-factory", "2026-10-01T00:00:00Z", "docs-links", "fff")),
		pr(7, "abc", "ogenki-agent-merger", wa("ogenki-agent-factory", "2026-10-01T00:00:00Z", "docs-links", "abc")),
		// From before the head was recorded, and one with fields after it.
		pr(8, "ab8", "Smana", Comment{Author: Actor{Login: "ogenki-agent-factory"}, Body: "would auto-merge: `docs-links`\n\n<!-- agent-factory scope=x event=would-arm-1 -->"}),
		pr(9, "ab9", "Smana", Comment{Author: Actor{Login: "ogenki-agent-factory"}, Body: "would auto-merge: `docs-links`\n\n<!-- agent-factory scope=x event=would-arm-1 head=ab9 paused=true capped=false -->"}),
	}
	reverts := []Revert{{Body: "Reverts Smana/cloud-native-ref#6", State: "MERGED"},
		{Labels: []Label{{Name: "factory/revert-of:#1"}}, State: "CLOSED"}}
	got := Shadow(prs, reverts, "docs-links", repo, logins)
	if got.MergedUnchanged != 3 || got.Changed != 1 || got.Reverted != 1 || got.AutoMerged != 1 || !slices.Equal(got.Judged, []int{1, 2, 3, 6, 7, 9}) {
		t.Fatalf("%+v", got)
	}
}

func outcomes(t *testing.T, fx string) OutcomeTally {
	t.Helper()
	name, rev := "prs.json", []Revert(nil)
	if fx != "" {
		name = "prs-" + fx + ".json"
	}
	if fx == "drill" {
		rev = fixture[[]Revert](t, "reverts-drill.json")
	}
	followed := map[int]time.Time{}
	if fx == "followup" {
		followed[100] = time.Date(2026, 10, 9, 0, 0, 0, 0, time.UTC) // only #100 has a follow-up
	}
	now := time.Date(2026, 10, 23, 0, 0, 0, 0, time.UTC)
	return Outcomes(fixture[[]PR](t, name), rev, followed, "docs-links", repo, logins, now, 168*time.Hour)
}

// Immature and inconclusive merges stay out of the bound; a label, a comment or a later fix makes one bad.
func TestOutcomesByFixture(t *testing.T) {
	for fx, want := range map[string]OutcomeTally{
		"":           {Merges: 31, Mature: 30, Conclusive: 29, Inconclusive: 1},
		"regression": {Merges: 31, Mature: 30, Conclusive: 29, Inconclusive: 1, Bad: 1, Regression: 1},
		"followup":   {Merges: 31, Mature: 30, Conclusive: 29, Inconclusive: 1, Bad: 1, FollowUp: 1},
		"regcomment": {Merges: 31, Mature: 30, Conclusive: 29, Inconclusive: 1, Bad: 1, Regression: 1},
		"drill":      {Merges: 3, Mature: 3, Conclusive: 2, Inconclusive: 1, Bad: 1, Reverted: 1, Drill: 1},
	} {
		t.Run(fx, func(t *testing.T) {
			got := outcomes(t, fx)
			got.Numbers, got.Drilled, got.Alone = nil, nil, nil
			got.Unattended, got.Silent, got.Wrong = Unattended{}, nil, nil // TestTheOutcomeRateCountsOnlyWhatNobodyDecided
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Fatalf("got  %+v\nwant %+v", got, want)
			}
		})
	}
}

// A merge the merger made on a maintainer's approval of that commit, given before the merge, is the
// maintainer's agreement; an approval of an earlier commit or after the merge, a stranger's, or none
// is nobody's.
func TestAnApprovedMergeIsTheMaintainersAgreement(t *testing.T) {
	cl := config.Class{Shadow: true, AllowedFiles: []string{`^docs/`}}
	h := config.ShortHash(config.ResolvedHash(cl))
	l := Logins{Factory: "ogenki-agent-factory[bot]", Merger: "ogenki-agent-merger[bot]", Maintainers: []string{"Smana"}}
	at := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	before, after := at.Add(-time.Minute), at.Add(time.Minute)
	merged := func(n int, as ...Approval) PR {
		p := decisionPR(n, l.Merger, l.Factory, h, "shadow_would_arm", "")
		p.Labels, p.Approvals, p.MergedAt = []Label{{Name: "factory/approved-merge"}}, as, at
		return p
	}
	head := merged(1).HeadRefOid
	for name, c := range map[string]struct {
		p             PR
		agreed, alone int
	}{
		"approved at the merged head": {merged(1, Approval{Login: "smana", Commit: head, SubmittedAt: before}), 1, 0},
		"approved before a push":      {merged(1, Approval{Login: "Smana", Commit: "0ld", SubmittedAt: before}), 0, 1},
		"approved after the merge":    {merged(1, Approval{Login: "Smana", Commit: head, SubmittedAt: after}), 0, 1},
		"approval time not read":      {merged(1, Approval{Login: "Smana", Commit: head}), 0, 1},
		"approved by a stranger":      {merged(1, Approval{Login: "someone", Commit: head, SubmittedAt: before}), 0, 1},
		"no approval read":            {merged(1), 0, 1},
	} {
		t.Run(name, func(t *testing.T) {
			got := ShadowUnder([]PR{c.p}, nil, "docs", repo, cl, nil, l)
			if got.MergedUnchanged != c.agreed || got.AutoMerged != c.alone {
				t.Fatalf("agreed %d, auto %d: want %d and %d", got.MergedUnchanged, got.AutoMerged, c.agreed, c.alone)
			}
		})
	}
}

// The outcome rate counts only the merges nobody decided: the merger's own and an adopted author's.
// A maintainer's merge, an approved one and a drill are in neither its right nor its wrong.
func TestTheOutcomeRateCountsOnlyWhatNobodyDecided(t *testing.T) {
	l := Logins{Factory: "f[bot]", Merger: "m[bot]", Maintainers: []string{"Smana"}, Bots: []string{"renovate[bot]"}}
	now := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	at := now.Add(-10 * 24 * time.Hour)
	merge := func(n int, by, verdict string, labels ...string) PR {
		p := PR{Number: n, HeadRefOid: fmt.Sprintf("a%d", n), MergedBy: &Actor{Login: by}, MergedAt: at, MergeCommitOid: fmt.Sprint("c", n)}
		p.Comments = []Comment{{Author: Actor{Login: "f[bot]"}, Body: fmt.Sprintf("<!-- agent-factory-decision head=a%d class=docs decision=shadow:shadow_would_arm -->", n)}}
		for _, name := range labels {
			p.Labels = append(p.Labels, Label{Name: name})
		}
		if verdict != "" {
			p.Comments = append(p.Comments, Comment{Author: Actor{Login: "f[bot]"}, Body: fmt.Sprintf("<!-- agent-factory scope=x event=monitor-%d verdict=%s -->", n, verdict)})
		}
		return p
	}
	young := merge(8, "renovate[bot]", "")
	young.MergedAt = now.Add(-time.Hour)
	moved := merge(11, "renovate[bot]", "healthy") // merged at a commit the gate never judged
	moved.HeadRefOid = "b11"
	unjudged := merge(12, "renovate[bot]", "")
	unjudged.HeadRefOid = "b12"
	got := Outcomes([]PR{
		merge(1, "renovate[bot]", "healthy"),
		merge(2, "m[bot]", "healthy recovered"),
		merge(3, "renovate[bot]", "", "factory/monitor:regression"),
		merge(4, "Smana", "healthy"),
		merge(5, "m[bot]", "healthy", "factory/approved-merge"),
		merge(6, "renovate[bot]", ""),
		merge(7, "renovate[bot]", "inconclusive"),
		young,
		merge(9, "m[bot]", "healthy"), // reverted as a drill
		merge(10, "Smana", ""),
		moved, unjudged,
	}, []Revert{{State: "MERGED", Labels: []Label{{Name: "factory/drill"}, {Name: "factory/revert-of:#9"}}}}, map[int]time.Time{10: now}, "docs", repo, l, now, 168*time.Hour)
	if want := (Unattended{Quiet: 2, Bad: 1, Waiting: 3}); got.Unattended != want {
		t.Fatalf("unattended %+v, want %+v", got.Unattended, want)
	}
	var silent []int
	for _, s := range got.Silent {
		silent = append(silent, s.Number)
	}
	// 3 is labelled a regression and 10 has a follow-up: bad already, and still owed their comment.
	if !slices.Equal(silent, []int{3, 6, 10}) || got.Silent[0].MergeCommitOid != "c3" || !got.Silent[0].Regressed || got.Silent[1].Regressed || got.Silent[1].Followed || !got.Silent[2].Followed ||
		got.Silent[0].Approved {
		t.Fatalf("silent %+v: want 3, 6 and 10, whoever merged, never an inconclusive or immature one", got.Silent)
	}
}

// The recovery's comment must not say a policy merged what a maintainer had approved.
func TestASilentMergeSaysItWasApproved(t *testing.T) {
	l := Logins{Factory: "f[bot]", Merger: "m[bot]", Maintainers: []string{"Smana"}}
	at := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	got := Outcomes([]PR{{Number: 5, MergedBy: &Actor{Login: "m[bot]"}, MergedAt: at, MergeCommitOid: "c5",
		Labels: []Label{{Name: "factory/approved-merge"}}}}, nil, nil, "docs", "o/r", l, at.Add(20*24*time.Hour), 168*time.Hour)
	if len(got.Silent) != 1 || !got.Silent[0].Approved {
		t.Fatalf("%+v", got.Silent)
	}
}

// A merger's merge a maintainer approved before it happened was decided by someone, labelled or
// not: it is not unattended, and without the label it is no agreement either.
func TestAnApprovalBeforeTheMergeIsNotUnattended(t *testing.T) {
	l := Logins{Factory: "f[bot]", Merger: "m[bot]", Maintainers: []string{"Smana"}}
	now := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	at := now.Add(-10 * 24 * time.Hour)
	for name, c := range map[string]struct {
		a     Approval
		alone int
	}{
		"on the merged commit, before": {Approval{Login: "smana", Commit: "a1", SubmittedAt: at.Add(-time.Minute)}, 0},
		"after the merge":              {Approval{Login: "Smana", Commit: "a1", SubmittedAt: at.Add(time.Minute)}, 1},
		"on an earlier commit":         {Approval{Login: "Smana", Commit: "0ld", SubmittedAt: at.Add(-time.Minute)}, 1},
		"by a stranger":                {Approval{Login: "someone", Commit: "a1", SubmittedAt: at.Add(-time.Minute)}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			p := PR{Number: 1, HeadRefOid: "a1", MergedBy: &Actor{Login: "m[bot]"}, MergedAt: at, Approvals: []Approval{c.a},
				Comments: []Comment{{Author: Actor{Login: "f[bot]"}, Body: "<!-- agent-factory scope=x event=monitor-1 verdict=healthy -->"}}}
			if got := Outcomes([]PR{p}, nil, nil, "docs", repo, l, now, 168*time.Hour); got.Unattended.Quiet != c.alone {
				t.Fatalf("unattended %+v, want quiet %d", got.Unattended, c.alone)
			}
			if got := approvedMerge(p, l); got {
				t.Fatal("no factory/approved-merge label: no agreement")
			}
		})
	}
}

// recordLine is one decision record line, as the factory's comments carry it.
func recordLine(head, class, decision string) string {
	return "<!-- agent-factory-decision head=" + head + " class=" + class + " decision=" + decision +
		" files=1/3 lines=2/40 shape=ok holdout=n/a oracle=n/a age=n/a evidence=ok paused=false capped=false reviewer=glm-5.3 -->"
}

func factoryComment(minute int, body string) Comment {
	return Comment{Author: Actor{Login: "f[bot]"}, CreatedAt: time.Date(2026, 11, 1, 0, minute, 0, 0, time.UTC), Body: body}
}

// approvedByMaintainer is a merge of head a1 the merger made on Smana's approval of it.
func approvedByMaintainer(n int, comments ...Comment) PR {
	at := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	return PR{Number: n, HeadRefOid: "a1", MergedBy: &Actor{Login: "m[bot]"}, MergedAt: at, Comments: comments,
		Labels:    []Label{{Name: "factory/approved-merge"}},
		Approvals: []Approval{{Login: "Smana", Commit: "a1", SubmittedAt: at.Add(-time.Minute)}}}
}

// The record of the merge a maintainer approved is not the gate's judgement: it hides neither the
// would-merge before it nor a refusal.
func TestAnApprovedMergesOwnRecordHidesNoJudgement(t *testing.T) {
	l := Logins{Factory: "f[bot]", Merger: "m[bot]", Maintainers: []string{"Smana"}}
	approved := factoryComment(2, recordLine("a1", "docs", "arm:maintainer_approved"))
	held := approvedByMaintainer(1, factoryComment(1, recordLine("a1", "docs", "shadow:shadow_would_arm")), approved)
	if got := Shadow([]PR{held}, nil, "docs", repo, l); got.MergedUnchanged != 1 || got.AutoMerged != 0 {
		t.Fatalf("would-merge then approved: %+v, want 1 agreement", got)
	}
	refused := approvedByMaintainer(2, factoryComment(1, recordLine("a1", "docs", "human:patch_too_large")), approved)
	if got := Shadow([]PR{refused}, nil, "docs", repo, l); got.MergedUnchanged != 0 || got.Refused != 1 || got.RefusedMergedUnchanged != 0 {
		t.Fatalf("refused then approved: %+v, want refused=1 and no agreement", got)
	}
}

// An adopted class's hand-off to a maintainer who had already approved reads human:maintainer_approved:
// a person decided there, so it hides no earlier judgement either.
func TestAHandOffToAnApproverHidesNoJudgement(t *testing.T) {
	l := Logins{Factory: "f[bot]", Merger: "m[bot]", Maintainers: []string{"Smana"}}
	handOff := factoryComment(2, recordLine("a1", "docs", "human:maintainer_approved"))
	for name, c := range map[string]struct {
		first                             string
		agreed, refused, refusedUnchanged int
	}{
		"after a would-merge": {"shadow:shadow_would_arm", 1, 0, 0},
		"after a refusal":     {"human:patch_too_large", 0, 1, 1},
	} {
		t.Run(name, func(t *testing.T) {
			p := PR{Number: 1, HeadRefOid: "a1", MergedBy: &Actor{Login: "Smana"},
				Comments: []Comment{factoryComment(1, recordLine("a1", "docs", c.first)), handOff}}
			got := Shadow([]PR{p}, nil, "docs", repo, l)
			if got.MergedUnchanged != c.agreed || got.Refused != c.refused || got.RefusedMergedUnchanged != c.refusedUnchanged {
				t.Fatalf("%+v", got)
			}
		})
	}
}

// The gate would have merged the commit Renovate merged, whichever way it said so: the older
// would-arm comment with no record, or a live policy's arm:armed record.
func TestTheGatesEarlierWaysOfSayingReadyCount(t *testing.T) {
	l := Logins{Factory: "f[bot]", Merger: "m[bot]", Bots: []string{"renovate[bot]"}}
	now := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	older := func(head string) string {
		return "Agent factory: would auto-merge: `deps-patch`, checks green.\n\n<!-- agent-factory scope=x event=would-arm-0 head=" + head + " -->"
	}
	for name, c := range map[string]struct {
		body  string
		ready bool
	}{
		"the older would-arm marker":      {older("a1"), true},
		"an older marker at another head": {older("b1"), false},
		"a live policy armed":             {recordLine("a1", "deps-patch", "arm:armed"), true},
		"armed at another head":           {recordLine("b1", "deps-patch", "arm:armed"), false},
		"a refusal":                       {recordLine("a1", "deps-patch", "human:patch_too_large"), false},
	} {
		t.Run(name, func(t *testing.T) {
			p := PR{Number: 1, HeadRefOid: "a1", MergedBy: &Actor{Login: "renovate[bot]"}, MergedAt: now.Add(-10 * 24 * time.Hour),
				Comments: []Comment{factoryComment(1, c.body)}}
			got := Outcomes([]PR{p}, nil, nil, "docs", repo, l, now, 168*time.Hour)
			if (got.Unattended.Waiting == 1) != c.ready || (len(got.Silent) == 1) != c.ready {
				t.Fatalf("unattended %+v, silent %+v, want ready=%t", got.Unattended, got.Silent, c.ready)
			}
		})
	}
}

// An adopted author's merge that a maintainer approved first is their decision: agreement when the gate
// judged that commit, and never an outcome. No label: the merger App made no merge.
func TestAnApprovedBotMergeIsAgreement(t *testing.T) {
	l := Logins{Factory: "f[bot]", Merger: "m[bot]", Maintainers: []string{"Smana"}, Bots: []string{"renovate[bot]"}}
	now := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	at := now.Add(-10 * 24 * time.Hour)
	approval := func(commit string, d time.Duration) []Approval {
		return []Approval{{Login: "Smana", Commit: commit, SubmittedAt: at.Add(d)}}
	}
	for name, c := range map[string]struct {
		judged        string
		approvals     []Approval
		agreed, alone int
	}{
		"approved at the judged commit": {"a1", approval("a1", -time.Minute), 1, 0},
		"approved, another judged":      {"b1", approval("a1", -time.Minute), 0, 0},
		"approved after the merge":      {"a1", approval("a1", time.Minute), 0, 1},
		"approved an earlier commit":    {"a1", approval("0ld", -time.Minute), 0, 1},
		"not approved":                  {"a1", nil, 0, 1},
	} {
		t.Run(name, func(t *testing.T) {
			p := PR{Number: 1, HeadRefOid: "a1", MergedBy: &Actor{Login: "renovate[bot]"}, MergedAt: at, Approvals: c.approvals,
				Comments: []Comment{factoryComment(1, recordLine(c.judged, "docs", "shadow:shadow_would_arm")),
					factoryComment(2, "<!-- agent-factory scope=x event=monitor-1 verdict=healthy -->")}}
			sh := Shadow([]PR{p}, nil, "docs", repo, l)
			out := Outcomes([]PR{p}, nil, nil, "docs", repo, l, now, 168*time.Hour)
			if sh.MergedUnchanged != c.agreed || sh.Changed != 0 || out.Unattended.Quiet != c.alone {
				t.Fatalf("agreed %d, changed %d, unattended %+v: want %d agreed, %d alone", sh.MergedUnchanged, sh.Changed, out.Unattended, c.agreed, c.alone)
			}
		})
	}
}

// Agreement is what a person decided and outcome what nobody did: one merge is never in both.
func TestNoMergeIsInBothRates(t *testing.T) {
	l := Logins{Factory: "f[bot]", Merger: "m[bot]", Maintainers: []string{"Smana"}, Bots: []string{"renovate[bot]"}}
	now := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	would := factoryComment(1, recordLine("a1", "docs", "shadow:shadow_would_arm"))
	healthy := factoryComment(3, "<!-- agent-factory scope=x event=monitor-1 verdict=healthy -->")
	merge := func(n int, by string) PR {
		return PR{Number: n, HeadRefOid: "a1", MergedBy: &Actor{Login: by}, MergedAt: time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC),
			Comments: []Comment{would, healthy}}
	}
	unlabelled := approvedByMaintainer(4, would, healthy)
	unlabelled.Labels = nil
	prs := []PR{merge(1, "Smana"), merge(2, "m[bot]"), approvedByMaintainer(3, would, healthy), unlabelled, merge(5, "renovate[bot]")}
	var agreed, alone []int
	for _, p := range prs {
		sh := Shadow([]PR{p}, nil, "docs", repo, l)
		out := Outcomes([]PR{p}, nil, nil, "docs", repo, l, now, 168*time.Hour)
		if sh.MergedUnchanged+sh.Changed+sh.Reverted > 0 {
			agreed = append(agreed, p.Number)
		}
		if out.Unattended.Quiet+out.Unattended.Bad+out.Unattended.Waiting > 0 {
			alone = append(alone, p.Number)
		}
	}
	if !slices.Equal(agreed, []int{1, 3}) || !slices.Equal(alone, []int{2, 5}) {
		t.Fatalf("agreement %v, unattended %v: want [1 3] and [2 5]", agreed, alone)
	}
}

// Five decisions are needed before a worst case is a number.
func TestARateNeedsFiveDecisions(t *testing.T) {
	if r := NewRate(4, 0); r.Worst != nil {
		t.Fatalf("4 decisions gave a worst case: %v", *r.Worst)
	}
	if r := NewRate(9, 0); r.Worst == nil || math.Abs(*r.Worst-0.283) > 0.001 {
		t.Fatalf("9 of 9: %+v, want 28.3%%", r)
	}
	if r := NewRate(4, 1); r.Worst == nil || *r.Worst < 0.5 {
		t.Fatalf("4 of 5: %+v", r)
	}
}

// The bound to six decimals: under 10% from 29 merges with none bad, 46 with one, 61 with two.
func TestUpperBound(t *testing.T) {
	for _, tc := range []struct {
		bad, n int
		want   string
	}{{0, 20, "0.139108"}, {0, 29, "0.098145"}, {0, 28, "0.101466"}, {1, 45, "0.101134"}, {1, 46, "0.099024"}, {2, 61, "0.099635"}, {3, 10, "0.606624"}} {
		if got := fmt.Sprintf("%.6f", UpperBound(tc.bad, tc.n)); got != tc.want {
			t.Errorf("UpperBound(%d, %d) = %s, want %s", tc.bad, tc.n, got, tc.want)
		}
	}
	if UpperBound(0, 0) != 1 {
		t.Fatal("nothing observed bounds nothing")
	}
}

// Twenty agreed since the last wrong call and a passed drill.
func TestEligibility(t *testing.T) {
	clean := func(n int) ShadowTally { return ShadowTally{Agreed: make([]Agreement, n), Judged: []int{21}} }
	drilled := []Revert{{Body: "Reverts " + repo + "#21", Labels: []Label{{Name: "factory/drill"}}, State: "MERGED"}}
	open := []Revert{{Body: "Reverts " + repo + "#21", Labels: []Label{{Name: "factory/drill"}}, State: "OPEN"}}
	for name, tc := range map[string]struct {
		sh       ShadowTally
		out      OutcomeTally
		reverts  []Revert
		min      int
		eligible bool
		blockers []string
		drill    string
	}{
		"twenty, clean, drilled":   {clean(20), OutcomeTally{}, drilled, 20, true, nil, DrillPassed},
		"nineteen":                 {clean(19), OutcomeTally{}, drilled, 20, false, []string{BlockBelowMinimum}, DrillPassed},
		"a raised minimum":         {clean(20), OutcomeTally{}, drilled, 29, false, []string{BlockBelowMinimum}, DrillPassed},
		"a wrong call since":       {clean(20), OutcomeTally{Wrong: []WrongCall{{PullRequest: 5, At: at(1, 0)}}}, drilled, 20, false, []string{BlockBelowMinimum}, DrillPassed},
		"no drill":                 {clean(20), OutcomeTally{}, nil, 20, false, []string{BlockNoDrill}, DrillNone},
		"a drill not yet merged":   {clean(20), OutcomeTally{}, open, 20, false, []string{BlockNoDrill}, DrillOpen},
		"everything short at once": {clean(3), OutcomeTally{}, nil, 20, false, []string{BlockBelowMinimum, BlockNoDrill}, DrillNone},
	} {
		t.Run(name, func(t *testing.T) {
			e := Evaluate(tc.sh, tc.out, tc.reverts, repo, tc.min, false, time.Time{})
			if e.Eligible != tc.eligible || !slices.Equal(e.Blockers, tc.blockers) || e.Drill != tc.drill || e.Minimum != tc.min {
				t.Fatalf("%+v", e)
			}
		})
	}
}

// The widening ladder (MP7: 29/46/61) is reported, never acted on: each step tolerates one more
// bad outcome among the mature, conclusive merges.
func TestTheWideningLadder(t *testing.T) {
	e := Evaluate(ShadowTally{}, OutcomeTally{Merges: 50, Mature: 47, Conclusive: 46, Inconclusive: 1, Bad: 1}, nil, repo, 20, false, time.Time{})
	want := []Step{{Merges: 29, MaxBad: 0}, {Merges: 46, MaxBad: 1, Reached: true}, {Merges: 61, MaxBad: 2}}
	if !slices.Equal(e.Ladder, want) || !e.Widen || e.Immature != 3 || e.Pending != 1 {
		t.Fatalf("%+v", e)
	}
	if e := Evaluate(ShadowTally{}, OutcomeTally{Conclusive: 28}, nil, repo, 20, false, time.Time{}); e.Widen || e.Ladder[0].Reached {
		t.Fatalf("0 in 28 is not under 10%%: %+v", e)
	}
}

// Q6, PR13: the card splits shadow decisions by the policy generation they were made under; a
// record without repogen= was made before the binding, and is bucketed "before". Promotion still
// counts every one.
func TestShadowByGeneration(t *testing.T) {
	var prs []PR
	add := func(n int, gens string) {
		head := fmt.Sprintf("a%03x", n)
		prs = append(prs, PR{Number: n, HeadRefOid: head, MergedBy: &Actor{Login: "Smana"}, Comments: []Comment{{
			Author: Actor{Login: "ogenki-agent-factory"}, CreatedAt: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC),
			Body: "would auto-merge: `dead-links`\n\n<!-- agent-factory scope=x event=would-arm-1 head=" + head + " -->\n\n" +
				"<!-- agent-factory-decision head=" + head + " class=dead-links decision=shadow:shadow_would_arm files=1/3 lines=2/20 shape=ok holdout=n/a oracle=n/a age=n/a evidence=ok paused=false capped=false" +
				gens + " reviewer=glm-5.3 -->"}}})
	}
	n := 0
	for range 3 {
		n++
		add(n, " policygen=4 repogen=7 resolved=0123456789ab")
	}
	for range 17 {
		n++
		add(n, " policygen=3 repogen=6 resolved=0123456789ab")
	}
	for range 12 {
		n++
		add(n, " policygen=2")
	}
	sh := Shadow(prs, nil, "dead-links", repo, logins)
	want := []GenerationCount{{Generation: 4, MergedUnchanged: 3}, {Generation: 3, MergedUnchanged: 17}, {Before: true, MergedUnchanged: 12}}
	if !slices.Equal(sh.ByGeneration, want) {
		t.Fatalf("by generation %+v, want %+v", sh.ByGeneration, want)
	}
	if e := Evaluate(sh, OutcomeTally{}, nil, repo, 30, false, time.Time{}); e.Clean != 32 {
		t.Fatalf("clean %d, want 32: promotion counts every shadow decision (Q6)", e.Clean)
	}
	// The script's fixture: #22's record is a bound class's (policygen=4 repogen=7), the rest before.
	fx := Shadow(fixture[[]PR](t, "prs-decisions.json"), fixture[[]Revert](t, "reverts-drill.json"), "docs-links", repo, logins)
	if want := []GenerationCount{{Generation: 4, MergedUnchanged: 1}, {Before: true, MergedUnchanged: 1, Changed: 1}}; !slices.Equal(fx.ByGeneration, want) {
		t.Fatalf("fixture by generation %+v, want %+v", fx.ByGeneration, want)
	}
}

// The drill is per repository (merge policies review MR4): a passed drill on any of the repository's
// pull requests counts for every class, so a class with no drilled pull request of its own is not
// blocked on one.
func TestDrillIsPerRepository(t *testing.T) {
	clean := ShadowTally{Agreed: make([]Agreement, 20), Judged: []int{21}}
	e := Evaluate(clean, OutcomeTally{}, nil, repo, 20, true, time.Time{})
	if !e.Eligible || slices.Contains(e.Blockers, BlockNoDrill) || e.Drill != DrillPassed {
		t.Fatalf("a drilled repository: %+v", e)
	}
	if e := Evaluate(clean, OutcomeTally{}, nil, repo, 20, false, time.Time{}); e.Eligible || !slices.Equal(e.Blockers, []string{BlockNoDrill}) {
		t.Fatalf("no drill in the repository: %+v", e)
	}
	other := []Revert{{Body: "Reverts " + repo + "#99", Labels: []Label{{Name: "factory/drill"}}, State: "MERGED"},
		{Body: "Reverts " + repo + "#98", Labels: []Label{{Name: "factory/drill"}}, State: "OPEN"},
		{Body: "Reverts Smana/other#97", Labels: []Label{{Name: "factory/drill"}}, State: "MERGED"}}
	if !RepoDrilled(other, repo) || RepoDrilled(other[1:], repo) || RepoDrilled(nil, repo) {
		t.Fatal("RepoDrilled: a merged factory/drill revert of one of the repository's pull requests, and only that")
	}
}

// Shadow evidence spans the label-chosen and diff-chosen gates (merge policies review MR1): both
// eras fill class=<policy> on the decision marker and the would-arm comment, so five clean
// decisions from each era give ShadowTally and Evaluate a clean count of 10 with no migration.
func TestEvidenceCountsBothEras(t *testing.T) {
	var prs []PR
	add := func(n int, extra string) {
		head := fmt.Sprintf("b%03x", n)
		prs = append(prs, PR{
			Number:     n,
			HeadRefOid: head,
			MergedBy:   &Actor{Login: "Smana"},
			Comments: []Comment{{
				Author:    Actor{Login: "ogenki-agent-factory"},
				CreatedAt: time.Date(2026, 11, n, 12, 0, 0, 0, time.UTC),
				Body: "Agent factory task `task`: would auto-merge: `docs`, checks green, verdict approve. " +
					"<!-- agent-factory scope=x event=would-arm-1 head=" + head + " paused=false capped=false -->\n\n" +
					"<!-- agent-factory-decision head=" + head + " class=docs decision=shadow:shadow_would_arm files=2/5 lines=31/100 shape=n/a holdout=n/a oracle=n/a age=n/a evidence=ok paused=false capped=false" +
					extra + " reviewer=glm-5.3 -->",
			}},
		})
	}
	for i := 1; i <= 5; i++ {
		// Label-chosen gate era (release N): class fixed at intake, no considered= field.
		add(i, " policygen=1 repogen=2 resolved=0123456789ab")
	}
	for i := 6; i <= 10; i++ {
		// Diff-chosen gate era (release N+1): policy picked from the diff, with considered= naming candidates that refused.
		add(i, " policygen=2 repogen=3 resolved=fedcba987654 considered=docs-links:class_mismatch,revert:class_mismatch")
	}
	sh := Shadow(prs, nil, "docs", repo, logins)
	if sh.MergedUnchanged != 10 || sh.Changed != 0 || len(sh.Judged) != 10 {
		t.Fatalf("ShadowTally = %+v, want MergedUnchanged=10 across both eras", sh)
	}
	if e := Evaluate(sh, OutcomeTally{}, nil, repo, 10, true, time.Time{}); e.Clean != 10 || !e.Eligible {
		t.Fatalf("Evaluate = %+v, want Clean=10 and Eligible=true", e)
	}
}

// D14: promotion pace counts agreed merges in the last 28 days and computes ceil((min-clean)/(pace/4)),
// absent (0, omitted in JSON) when pace is zero or minimum is met.
func TestPromotionPaceAndETA(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	daysAgo := func(d int) time.Time { return now.Add(-time.Duration(d) * 24 * time.Hour) }

	cases := []struct {
		name      string
		minimum   int
		agreedAt  []time.Time
		wantPace  int
		wantWeeks int
	}{
		{
			name:      "5 of 7 at 1/week (4 in 28d) -> 2 weeks",
			minimum:   7,
			agreedAt:  []time.Time{daysAgo(1), daysAgo(7), daysAgo(14), daysAgo(28), daysAgo(29)},
			wantPace:  4,
			wantWeeks: 2,
		},
		{
			name:      "fractional weeks round up (3 of 5 at 3 in 28d -> 3 weeks)",
			minimum:   5,
			agreedAt:  []time.Time{daysAgo(2), daysAgo(10), daysAgo(20)},
			wantPace:  3,
			wantWeeks: 3,
		},
		{
			name:      "4 of 5 at 4 in 28d -> 1 week",
			minimum:   5,
			agreedAt:  []time.Time{daysAgo(1), daysAgo(5), daysAgo(12), daysAgo(25)},
			wantPace:  4,
			wantWeeks: 1,
		},
		{
			name:      "zero pace -> no ETA",
			minimum:   5,
			agreedAt:  []time.Time{daysAgo(29), daysAgo(45)},
			wantPace:  0,
			wantWeeks: 0,
		},
		{
			name:      "already at minimum -> no ETA",
			minimum:   4,
			agreedAt:  []time.Time{daysAgo(1), daysAgo(2), daysAgo(3), daysAgo(4)},
			wantPace:  4,
			wantWeeks: 0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var sh ShadowTally
			for _, at := range tc.agreedAt {
				sh.Agreed = append(sh.Agreed, Agreement{At: at})
			}
			e := Evaluate(sh, OutcomeTally{}, nil, repo, tc.minimum, false, now)
			if e.Pace != tc.wantPace || e.ETAWeeks != tc.wantWeeks {
				t.Fatalf("got pace=%d etaWeeks=%d, want pace=%d etaWeeks=%d", e.Pace, e.ETAWeeks, tc.wantPace, tc.wantWeeks)
			}
			raw, err := json.Marshal(e)
			if err != nil {
				t.Fatal(err)
			}
			var wire map[string]any
			if err := json.Unmarshal(raw, &wire); err != nil {
				t.Fatal(err)
			}
			_, hasETA := wire["etaWeeks"]
			if hasETA != (tc.wantWeeks > 0) {
				t.Fatalf("wire etaWeeks present=%v, want %v (json: %s)", hasETA, tc.wantWeeks > 0, raw)
			}
		})
	}
}

func decisionPR(n int, mergedBy, author, resolvedHash, reason string, companion string) PR {
	head := fmt.Sprintf("c%03x", n)
	marker := func(class, decision string) string {
		return "<!-- agent-factory-decision head=" + head + " class=" + class + " decision=" + decision +
			" files=1/3 lines=2/40 shape=ok holdout=n/a oracle=n/a age=n/a evidence=ok paused=false capped=false resolved=" +
			resolvedHash + " reviewer=glm-5.3 -->"
	}
	body := marker("docs-links", "human:auto_merge_cap") + "\n" + marker("docs", "shadow:"+reason)
	if companion != "" {
		body += "\n" + companion
	}
	return PR{Number: n, HeadRefOid: head, MergedBy: &Actor{Login: mergedBy}, Comments: []Comment{{
		Author: Actor{Login: author}, CreatedAt: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), Body: body}}}
}

func TestShadowReadsEveryPolicyRecord(t *testing.T) {
	current := config.Class{Shadow: true, AllowedFiles: []string{`^docs/`}, MaxModifiedLines: 40}
	h := config.ShortHash(config.ResolvedHash(current))
	l := Logins{Factory: "ogenki-agent-factory[bot]", Merger: "ogenki-agent-merger[bot]", Maintainers: []string{"Smana"}}
	pr := decisionPR(1, "Smana", l.Factory, h, "shadow_would_arm", "")
	if got := ShadowUnder([]PR{pr}, nil, "docs", repo, current, nil, l); got.MergedUnchanged != 1 {
		t.Fatalf("the companion policy's shadow record did not count: %+v", got)
	}
	pr = decisionPR(2, "Smana", l.Factory, h, "shadow_would_require_approval", "")
	if got := ShadowUnder([]PR{pr}, nil, "docs", repo, current, nil, l); got.MergedUnchanged != 0 || len(got.Judged) != 0 {
		t.Fatalf("an approval wait is not clean evidence: %+v", got)
	}
	pr = decisionPR(3, "Smana", "app/ogenki-agent-factory", h, "shadow_would_arm", "")
	if got := ShadowUnder([]PR{pr}, nil, "docs", repo, current, nil, l); got.MergedUnchanged != 0 {
		t.Fatalf("a slug-only impersonation counted: %+v", got)
	}
}

func TestShadowUnderRequiresAMaintainerAndATightEnoughPolicy(t *testing.T) {
	old := config.Class{Shadow: true, AllowedFiles: []string{`^docs/`}, MaxModifiedLines: 40}
	h := config.ShortHash(config.ResolvedHash(old))
	l := Logins{Factory: "ogenki-agent-factory[bot]", Merger: "ogenki-agent-merger[bot]", Maintainers: []string{"Smana"}}
	var prs []PR
	for i := range 20 {
		prs = append(prs, decisionPR(i+1, "Smana", l.Factory, h, "shadow_would_arm", ""))
	}
	looser := config.Class{Shadow: true, AllowedFiles: []string{`^.+$`}, MaxModifiedLines: 300}
	known := map[string]config.Class{h: old}
	if got := ShadowUnder(prs, nil, "docs", repo, looser, known, l); got.MergedUnchanged != 0 {
		t.Fatalf("a loosened policy inherited old trust: %+v", got)
	}
	tighter := old
	tighter.MaxModifiedLines = 20
	if got := ShadowUnder(prs, nil, "docs", repo, tighter, known, l); got.MergedUnchanged != 20 {
		t.Fatalf("a tightening lost old trust: %+v", got)
	}
	if got := ShadowUnder(prs, nil, "docs", repo, tighter, nil, l); got.MergedUnchanged != 0 {
		t.Fatalf("an unknown old generation counted: %+v", got)
	}
	bot := decisionPR(100, "some-other-bot[bot]", l.Factory, h, "shadow_would_arm", "")
	if got := ShadowUnder([]PR{bot}, nil, "docs", repo, old, known, l); got.MergedUnchanged != 0 {
		t.Fatalf("a bot's merge is not clean evidence: %+v", got)
	}
	if got := ShadowUnder([]PR{prs[0], bot}, nil, "docs", repo, tighter, nil, l); got.UnknownVersion != 1 {
		t.Fatalf("%d under an unknown version, want the maintainer's merge only", got.UnknownVersion)
	}
}

func TestShadowOnTwoPoliciesInOneComment(t *testing.T) {
	prs := fixture[[]PR](t, "prs-two-policies.json")
	l := Logins{Factory: "ogenki-agent-factory[bot]", Merger: "ogenki-agent-merger[bot]", Maintainers: []string{"Smana"}}
	for _, class := range []string{"docs-links", "docs"} {
		if got := Shadow(prs, nil, class, repo, l); got.MergedUnchanged != 1 || len(got.Judged) != 1 {
			t.Fatalf("%s: %+v, want one clean decision and no approval wait", class, got)
		}
	}
}

// The broker decodes a factory's report and writes it out again. A factory too old to measure the two
// rates sends neither, and neither may appear as a measured 0 of 0.
func TestAnOlderFactorysReportGainsNoRates(t *testing.T) {
	old := `{"repository":"o/r","classes":[{"name":"docs","evidence":{"clean":3,"bound":0.5}}]}`
	var rep Report
	if err := json.Unmarshal([]byte(old), &rep); err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(rep)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"agreement"`, `"outcome"`} {
		if strings.Contains(string(out), key) {
			t.Errorf("%s was not sent and is written out: %s", key, out)
		}
	}
}

// A repository configured in another case than GitHub's is the same one.
func TestARevertNamesItsRepositoryInAnyCase(t *testing.T) {
	r := Revert{Body: "Reverts smana/Cloud-Native-Ref#9", State: "MERGED"}
	if _, ok := Reverted([]Revert{r}, "Smana/cloud-native-ref")[9]; !ok {
		t.Fatal("the revert is not read")
	}
}

// Only the line GitHub's Revert button writes names a revert. scripts/public-record_test.sh reads
// the same cases: the two readers of the sentence stay in step.
func TestARevertIsNamedByItsOwnLine(t *testing.T) {
	for _, tc := range testData[[]struct {
		Name, Body string
		Reverts    []int
	}](t, filepath.Join("..", "..", "..", "scripts", "testdata", "reverts", "bodies.json")) {
		t.Run(tc.Name, func(t *testing.T) {
			if got := (Revert{Body: tc.Body}).targets("Smana/cloud-native-ref"); !slices.Equal(got, tc.Reverts) {
				t.Fatalf("reverts %v, want %v", got, tc.Reverts)
			}
		})
	}
}

// A marker counts only at the start of its line: the factory's comment quotes text it did not
// write, such as the names a rendered proof reports.
func TestAMarkerInsideALineIsQuotedText(t *testing.T) {
	const rest = " class=docs decision=shadow:shadow_would_arm files=1/3 lines=1/9 reviewer=x -->"
	at := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	for name, body := range map[string]string{
		"a record's text": "it shows `Role agent-factory-decision head=a1" + rest + "`",
		"a whole record":  "it shows `Role <!-- agent-factory-decision head=a1" + rest + "`",
		"a would-arm":     "would auto-merge: `docs` <!-- agent-factory scope=x event=would-arm-1 head=a1 -->",
	} {
		t.Run(name, func(t *testing.T) {
			p := PR{Number: 1, HeadRefOid: "a1", MergedAt: at, MergedBy: &Actor{Login: "Smana"},
				Comments: []Comment{{Author: Actor{Login: logins.Factory}, CreatedAt: at, Body: body}}}
			if got := Shadow([]PR{p}, nil, "docs", repo, logins); len(got.Judged) != 0 || got.MergedUnchanged != 0 {
				t.Fatalf("counted: %+v", got)
			}
			if newestRecord(p, "docs", logins.Factory) != nil || len(own(p, logins.Factory, readyRecord)) != 0 {
				t.Fatal("read as a record")
			}
		})
	}
	for _, re := range []*regexp.Regexp{monitor, handOff, narratedFollowUp} {
		for _, key := range []string{"monitor-1 verdict=healthy", "human-ci_red-1", "follow-up-12"} {
			if re.MatchString("it shows `<!-- agent-factory scope=x event=" + key + " -->`") {
				t.Fatalf("%s matches quoted text", re)
			}
		}
	}
}

// A proof's refusal is the class's own, so --strictness counts it. One still waiting is none.
func TestStrictnessCountsAProofRefusal(t *testing.T) {
	for reason, want := range map[string]int{"proof_red": 1, "proof_unreadable": 1, "proof_unseen": 1, "proof_fields": 1, "proof_pending": 0} {
		body := "<!-- agent-factory-decision head=a1 class=docs decision=human:" + reason +
			" files=1/3 lines=1/9 proof=" + reason + " reviewer=x -->"
		tally := &ShadowTally{}
		tally.strictness(PR{Number: 1, HeadRefOid: "a1", Comments: []Comment{{Author: Actor{Login: logins.Factory}, Body: body}}}, "docs", logins)
		if tally.Refused != want {
			t.Errorf("%s: refused %d, want %d", reason, tally.Refused, want)
		}
	}
}

// An adopted hand-off's marker names its head, and still gives --strictness its reason.
func TestStrictnessReadsAHandOffKeyedByItsHead(t *testing.T) {
	body := "<!-- agent-factory scope=x event=human-proof_red-0 head=a1 -->\n\n<!-- agent-factory-decision head=a1 class=docs " +
		"decision=wait:proof_pending files=1/3 lines=1/9 reviewer=x -->"
	tally := &ShadowTally{}
	tally.strictness(PR{Number: 1, HeadRefOid: "a1", Comments: []Comment{{Author: Actor{Login: logins.Factory}, Body: body}}}, "docs", logins)
	if tally.Refused != 1 {
		t.Fatalf("refused %d", tally.Refused)
	}
}

// A pull request refused at two heads is one refusal, at the newer head: merging the older one's
// commit is no merge of what the gate refused.
func TestStrictnessCountsTwoHeadsOnce(t *testing.T) {
	for head, unchanged := range map[string]int{"a2": 1, "a1": 0} {
		p := PR{Number: 1, HeadRefOid: head, MergedBy: &Actor{Login: "Smana"}, Comments: []Comment{
			{Author: Actor{Login: people.Factory}, CreatedAt: at(1, 0), Body: marker("docs", "a1", "human:patch_too_large", "")},
			{Author: Actor{Login: people.Factory}, CreatedAt: at(1, 2), Body: marker("docs", "a2", "human:patch_too_large", "")}}}
		if got := Shadow([]PR{p}, nil, "docs", repo, people); got.Refused != 1 || got.RefusedMergedUnchanged != unchanged {
			t.Errorf("merged at %s: refused %d, merged unchanged %d, want 1 and %d", head, got.Refused, got.RefusedMergedUnchanged, unchanged)
		}
	}
}

// The reviewer is the one the last would-merge names, not an earlier decision's of the same comment.
func TestTheReviewerIsTheLastWouldMerges(t *testing.T) {
	record := func(verdict, reason, model, event string) string {
		return decision.Marker("a1", "docs", verdict, reason, decision.Rows{Reviewer: model}) + "\n<!-- agent-factory scope=task event=" + event + " -->\n"
	}
	p := PR{Number: 1, HeadRefOid: "a1", MergedBy: &Actor{Login: "Smana"}, Comments: []Comment{{Author: Actor{Login: people.Factory},
		Body: record("shadow", "shadow_would_arm", "glm-5.3", "would-arm-1 head=a1") + record("shadow", "shadow_would_arm", "kimi-k3", "would-arm-2 head=a1")}}}
	if got := Shadow([]PR{p}, nil, "docs", repo, people).Reviewers; !slices.Equal(got, []Reviewer{{Model: "kimi-k3", MergedUnchanged: 1}}) {
		t.Fatalf("%+v", got)
	}
}

// at is a moment of October 2026, in days and hours.
func at(day, hour int) time.Time { return time.Date(2026, 10, day, hour, 0, 0, 0, time.UTC) }

// marker is a decision record of class on head.
func marker(class, head, verdict, hash string, change ...string) string {
	v, reason, _ := strings.Cut(verdict, ":")
	return decision.Marker(head, class, v, reason, decision.Rows{Resolved: hash, Reviewer: "glm-5.3", Change: strings.Join(change, "")})
}

var people = Logins{Factory: "factory[bot]", Merger: "merger[bot]", Maintainers: []string{"Smana"}}

// The examples scripts/public-record_test.sh reads too: the promotion count and the public record
// say the same words of the same pull requests, with a comment per decision and with one comment kept
// up to date. toward is the count since the last wrong call.
func TestSharedExamples(t *testing.T) {
	for name, folded := range map[string]bool{"a comment each": false, "one comment": true} {
		t.Run(name, func(t *testing.T) { sharedExamples(t, folded) })
	}
}

func sharedExamples(t *testing.T, folded bool) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "examples.json"))
	if err != nil {
		t.Fatal(err)
	}
	type event struct {
		At                                           time.Time
		Head, Decision, Policy, By, Label, Dismissed string
		Of                                           int
		Removed, Gone                                bool
		// A record's: each edit of its comment, newest first, and whether that history cannot be read.
		Texts []struct {
			At                 time.Time
			By, Head, Decision string
		}
		Unreadable bool
		Change     string // the fingerprint a record holds
	}
	var examples []struct {
		Name  string
		Pulls []struct {
			Number                       int
			State, By, Head              string
			Merged                       time.Time
			Labels                       []string
			Records, Requests, Approvals []event
			Events                       []event
			FollowUps                    []int // the pull requests the factory's comments call one of it
			Cut                          bool
			// How an audited pull request ended: who closed it and when, and "same" or "other" for the
			// change that merged against the one asked about ("" is one GitHub does not show whole).
			Closer, Change string
			Closed         time.Time
		}
		Reverts []struct {
			Number, Of     int
			State, Editor  string
			Merged, Edited time.Time
			Drill          bool
			Labels         []string
			Events, Texts  []event // one text per edit
		}
		Want struct{ Agreed, Changed, Closed, Wrong, Toward, Unread int }
	}
	if err := json.Unmarshal(b, &examples); err != nil {
		t.Fatal(err)
	}
	who := map[string]string{"maintainer": "Smana", "lapsed": "Lapsed", "merger": people.Merger, "someone": "someone", "": people.Factory}
	rc := &config.Repository{Name: repo, Maintainers: []string{"Smana", "Lapsed"}, Merge: config.Merge{MergerLogin: people.Merger},
		Classes: map[string]config.Class{"docs": {}}}
	cl := config.Class{Shadow: true, MaxModifiedLines: 40}
	hash := config.ShortHash(config.ResolvedHash(cl))
	writes := func(_ context.Context, _, login string) (bool, error) { return login != "Lapsed", nil }
	// A label no event of the example added is the merger's.
	labelled := func(names []string, events []event, at time.Time) (ls []Label, evs []LabelEvent) {
		for _, n := range names {
			ls = append(ls, Label{Name: n})
			if !slices.ContainsFunc(events, func(e event) bool { return strings.EqualFold(e.Label, n) }) {
				evs = append(evs, LabelEvent{Actor: people.Merger, Label: n, At: at})
			}
		}
		for _, e := range events {
			evs = append(evs, LabelEvent{Actor: who[e.By], Label: e.Label, At: e.At, Removed: e.Removed})
		}
		return ls, evs
	}
	reverts := func(of int) string {
		if of == 0 {
			return "x"
		}
		return fmt.Sprintf("Reverts %s#%d", repo, of)
	}
	for _, ex := range examples {
		t.Run(ex.Name, func(t *testing.T) {
			var prs []PR
			posts := map[string][]BodyVersion{} // by comment
			src := &fakeSource{texts: posts, closedBy: map[int]string{}, closedAt: map[int]time.Time{}, changes: map[int]string{}}
			for _, p := range ex.Pulls {
				pr := PR{Number: p.Number, State: p.State, HeadRefOid: p.Head, MergedAt: p.Merged, EventsCut: p.Cut}
				if p.By != "" {
					pr.MergedBy = &Actor{Login: who[p.By]}
				}
				pr.Labels, pr.LabelEvents = labelled(p.Labels, p.Events, p.Merged)
				src.closedBy[p.Number], src.closedAt[p.Number] = who[p.Closer], p.Closed
				src.changes[p.Number] = map[string]string{"same": "aaaa", "other": "bbbb"}[p.Change]
				for _, r := range p.Records {
					c := Comment{Author: Actor{Login: who[r.By]}, CreatedAt: r.At, Body: marker(cmp.Or(r.Policy, "docs"), r.Head, r.Decision, hash, r.Change)}
					if len(r.Texts) > 0 { // somebody edited it: a comment of its own, which nothing is folded into
						c.Node = fmt.Sprintf("%d-%d", p.Number, len(pr.Comments))
						vs := []BodyVersion{{At: r.At, Editor: c.Author.Login, Text: c.Body, Gone: r.Gone}}
						for _, v := range slices.Backward(r.Texts) {
							c.Body = ""
							if v.Decision != "" {
								c.Body = marker("docs", v.Head, v.Decision, hash, r.Change)
							}
							c.EditedAt, c.Editor = v.At, cmp.Or(who[v.By], people.Factory)
							vs = append(vs, BodyVersion{At: v.At, Editor: c.Editor, Text: c.Body})
						}
						if !r.Unreadable {
							posts[c.Node] = vs
						}
						pr.Comments = append(pr.Comments, c)
						continue
					}
					if n := len(pr.Comments); n > 0 && pr.Comments[n-1].Node == "" {
						last := &pr.Comments[n-1]
						if last.CreatedAt.Equal(r.At) { // one comment
							last.Body += "\n\n" + c.Body
							continue
						}
						if folded && last.Author == c.Author {
							last.Body += "\n<!-- agent-factory scope=task event=decided-1 -->\n- next\n" + c.Body
							continue
						}
					}
					pr.Comments = append(pr.Comments, c)
				}
				for _, later := range p.FollowUps {
					pr.Comments = append(pr.Comments, Comment{Author: Actor{Login: people.Factory}, CreatedAt: p.Merged,
						Body: fmt.Sprintf("x\n\n<!-- agent-factory scope=x event=follow-up-%d -->", later)})
				}
				for _, r := range p.Approvals {
					pr.Approvals = append(pr.Approvals, Approval{Login: who[r.By], Commit: r.Head, SubmittedAt: r.At})
				}
				for _, r := range p.Requests {
					if r.Head == "" { // as forge.record reads a request on a commit GitHub does not name
						pr.EventsCut = true
						continue
					}
					pr.Requests = append(pr.Requests, Request{Login: who[r.By], Commit: r.Head, SubmittedAt: r.At, Dismissed: r.Dismissed != "", DismissedBy: who[r.Dismissed]})
				}
				prs = append(prs, pr)
			}
			var rs []Revert
			texts := map[int][]BodyVersion{}
			for _, r := range ex.Reverts {
				names := r.Labels
				if r.Drill {
					names = append(names, "factory/drill")
				}
				rv := Revert{Number: r.Number, Body: reverts(r.Of), State: r.State, MergedAt: r.Merged, EditedAt: r.Edited, Editor: who[r.Editor]}
				rv.Labels, rv.LabelEvents = labelled(names, r.Events, r.Merged)
				rs = append(rs, rv)
				for _, v := range r.Texts {
					texts[r.Number] = append(texts[r.Number], BodyVersion{At: v.At, Editor: who[v.By], Text: reverts(v.Of), Gone: v.Gone})
				}
			}
			versions := func(_ context.Context, n int) ([]BodyVersion, error) { return texts[n], nil }
			if err := SettleReverts(t.Context(), rc, rs, versions, writes); err != nil {
				t.Fatal(err)
			}
			prs, err := settled{Source: src, rc: rc, canWrite: writes, factory: people.Factory, now: at(30, 0)}.settle(t.Context(), prs)
			if err != nil {
				t.Fatal(err)
			}
			var merges []PR // the policy's, as the service lists them
			followed := map[int]time.Time{}
			for _, p := range prs {
				if p.labelled("factory/auto-merged:docs") || p.labelled("factory/merged:docs") {
					merges = append(merges, p)
				}
				for _, l := range p.Labels {
					var n int
					if _, err := fmt.Sscanf(l.Name, "factory/follow-up-of:#%d", &n); err == nil {
						followed[n] = p.MergedAt
					}
				}
			}
			sh := ShadowUnder(prs, rs, "docs", repo, cl, nil, people)
			for _, p := range merges {
				ns, err := hidden(p, "docs", people.Factory, func(n int) (PR, error) {
					return prs[slices.IndexFunc(prs, func(q PR) bool { return q.Number == n })], nil
				})
				if err != nil {
					t.Fatal(err)
				}
				sh.Unread = append(sh.Unread, ns...)
			}
			e := Evaluate(sh, Outcomes(merges, rs, followed, "docs", repo, people, at(30, 0), 168*time.Hour), rs, repo, 5, true, time.Time{})
			got := fmt.Sprintf("agreed %d changed %d closed %d wrong %d toward %d unread %d", sh.MergedUnchanged, sh.Changed, sh.Closed, e.Bad, e.Clean, len(e.Unread))
			want := fmt.Sprintf("agreed %d changed %d closed %d wrong %d toward %d unread %d", ex.Want.Agreed, ex.Want.Changed, ex.Want.Closed, ex.Want.Wrong, ex.Want.Toward, ex.Want.Unread)
			if got != want {
				t.Fatalf("got  %s\nwant %s", got, want)
			}
		})
	}
}

// The rule's two conditions: listed as a maintainer, and able to write now. The merger needs neither.
func TestTrusted(t *testing.T) {
	rc := &config.Repository{Name: repo, Maintainers: []string{"Smana"}, Merge: config.Merge{MergerLogin: "merger[bot]"}}
	unread := errors.New("github: 502")
	says := func(ok bool, err error) CanWrite {
		return func(context.Context, string, string) (bool, error) { return ok, err }
	}
	for name, tc := range map[string]struct {
		by       string
		canWrite CanWrite
		want     bool
		err      error
	}{
		"listed, with write access":           {"smana", says(true, nil), true, nil},
		"write access, not listed":            {"someone", says(true, nil), false, nil},
		"listed, no longer has write access":  {"Smana", says(false, nil), false, nil},
		"the merger App":                      {"merger[bot]", says(false, nil), true, nil},
		"an account that is gone":             {"", says(true, nil), false, nil},
		"listed, write access cannot be read": {"Smana", says(false, unread), false, unread},
		"listed, nothing to read access with": {"Smana", nil, false, nil},
	} {
		t.Run(name, func(t *testing.T) {
			if ok, err := Trusted(t.Context(), rc, tc.by, tc.canWrite); ok != tc.want || !errors.Is(err, tc.err) {
				t.Fatalf("%v %v, want %v %v", ok, err, tc.want, tc.err)
			}
		})
	}
}

// A body edited after its merge reads as the newest text the merger, a maintainer who can still write, or
// the merge itself left. When nobody can say, it is empty and unread.
func TestSettleReverts(t *testing.T) {
	rc := &config.Repository{Name: repo, Maintainers: []string{"Smana", "gone"}, Merge: config.Merge{MergerLogin: "merger[bot]"}}
	canWrite := func(_ context.Context, _, login string) (bool, error) { return login != "gone", nil }
	const now, was = 1, 2 // the pull request the last text reverts, and the merged one
	for name, tc := range map[string]struct {
		state, editor string
		edited        time.Time
		fail          error
		want          int
		reads         int
	}{
		"never edited":                       {state: "MERGED", want: now},
		"by its author before the merge":     {state: "MERGED", editor: "someone", edited: at(4, 0), want: now},
		"by an outsider after the merge":     {state: "MERGED", editor: "someone", edited: at(6, 0), want: was, reads: 1},
		"by a deleted account":               {state: "MERGED", edited: at(6, 0), want: was, reads: 1},
		"by a maintainer":                    {state: "MERGED", editor: "smana", edited: at(6, 0), want: now},
		"by the merger":                      {state: "MERGED", editor: "merger[bot]", edited: at(6, 0), want: now},
		"by a maintainer who lost the write": {state: "MERGED", editor: "gone", edited: at(6, 0), want: was, reads: 1},
		"not merged yet":                     {state: "OPEN", editor: "someone", edited: at(6, 0), want: now},
		"a history that cannot be read":      {state: "MERGED", editor: "someone", edited: at(6, 0), fail: errors.New("github: 502"), reads: 1},
	} {
		t.Run(name, func(t *testing.T) {
			r := Revert{Number: 9, Body: fmt.Sprintf("Reverts %s#%d", repo, now), State: tc.state, EditedAt: tc.edited, Editor: tc.editor}
			if tc.state == "MERGED" {
				r.MergedAt = at(5, 0)
			}
			reads := 0
			versions := func(context.Context, int) ([]BodyVersion, error) {
				reads++
				return []BodyVersion{{At: at(3, 0), Editor: "someone", Text: fmt.Sprintf("Reverts %s#%d", repo, was)}, {At: tc.edited, Editor: tc.editor, Text: r.Body}}, tc.fail
			}
			rs := []Revert{r}
			if err := SettleReverts(t.Context(), rc, rs, versions, canWrite); err != nil {
				t.Fatal(err)
			}
			var want []int
			if tc.want != 0 {
				want = []int{tc.want}
			}
			if got := rs[0].targets(repo); !slices.Equal(got, want) || rs[0].Unread != (tc.fail != nil) || reads != tc.reads {
				t.Fatalf("reverts %v unread %v after %d reads, want %v after %d", got, rs[0].Unread, reads, want, tc.reads)
			}
		})
	}
	unread := errors.New("github: 502")
	// A maintainer's text under somebody else's: whether it stands cannot be said, so it is no "no revert".
	under := []Revert{{State: "MERGED", MergedAt: at(5, 0), EditedAt: at(7, 0), Editor: "someone"}}
	texts := func(context.Context, int) ([]BodyVersion, error) {
		return []BodyVersion{{At: at(7, 0), Editor: "someone"}, {At: at(6, 0), Editor: "Smana"}, {At: at(3, 0)}}, nil
	}
	if err := SettleReverts(t.Context(), rc, under, texts, func(context.Context, string, string) (bool, error) { return false, unread }); !errors.Is(err, unread) {
		t.Fatalf("%v, want the permission's error", err)
	}
	rs := []Revert{{State: "MERGED", MergedAt: at(5, 0), EditedAt: at(6, 0), Editor: "Smana"}}
	if err := SettleReverts(t.Context(), rc, rs, nil, func(context.Context, string, string) (bool, error) { return false, unread }); !errors.Is(err, unread) {
		t.Fatalf("%v, want the permission's error", err)
	}
}

// Two author searches can return one pull request: a login adopted in two spellings.
func TestOnePullRequestReadTwiceCountsOnce(t *testing.T) {
	cl := config.Class{Shadow: true, MaxModifiedLines: 40}
	p := decisionPR(1, "Smana", people.Factory, config.ShortHash(config.ResolvedHash(cl)), "shadow_would_arm", "")
	if got := ShadowUnder([]PR{p, p}, nil, "docs", repo, cl, nil, people); len(got.Agreed) != 1 {
		t.Fatalf("%+v", got)
	}
}

// Five agreed, then a revert: none of five, naming it. Five more: eligible, with no exception.
func TestTheCountRestartsAfterAWrongCall(t *testing.T) {
	cl := config.Class{Shadow: true}
	hash := config.ShortHash(config.ResolvedHash(cl))
	reverts := []Revert{{Body: "Reverts " + repo + "#3", State: "MERGED", MergedAt: at(10, 0)}}
	count := func(days ...int) Evidence {
		var prs []PR
		for _, d := range days {
			head := fmt.Sprintf("a%d", d)
			prs = append(prs, PR{Number: d, HeadRefOid: head, MergedBy: &Actor{Login: "smana"}, MergedAt: at(d, 0), Comments: []Comment{{
				Author: Actor{Login: people.Factory}, Body: marker("docs", head, "shadow:shadow_would_arm", hash)}}})
		}
		return Evaluate(ShadowUnder(prs, reverts, "docs", repo, cl, nil, people), OutcomeTally{}, reverts, repo, 5, true, at(20, 0))
	}
	e := count(1, 2, 3, 4, 5)
	if e.Clean != 0 || e.Eligible || e.Bad != 1 || e.Wrong == nil || *e.Wrong != (WrongCall{PullRequest: 3, Kind: WrongReverted, At: at(10, 0)}) {
		t.Fatalf("after the revert: %+v", e)
	}
	e = count(1, 2, 3, 4, 5, 11, 12, 13, 14, 15)
	if e.Clean != 5 || !e.Eligible || e.Pace != 5 || !slices.Equal(e.Counted, []int{11, 12, 13, 14, 15}) {
		t.Fatalf("five more: %+v", e)
	}
}

// A revert counts whatever version of the policy judged the merge: a looser policy would have made
// the same call, and an unknown version hides no mistake.
func TestAWrongCallCountsUnderAnyVersion(t *testing.T) {
	old := config.Class{Shadow: true, MaxModifiedLines: 40}
	hash := config.ShortHash(config.ResolvedHash(old))
	pr := decisionPR(7, "Smana", people.Factory, hash, "shadow_would_arm", "")
	reverts := []Revert{{Body: "Reverts " + repo + "#7", State: "MERGED", MergedAt: at(9, 0)}}
	for name, known := range map[string]map[string]config.Class{"loosened since": {hash: old}, "unknown": nil} {
		sh := ShadowUnder([]PR{pr}, reverts, "docs", repo, config.Class{Shadow: true, MaxModifiedLines: 80}, known, people)
		if len(sh.Wrong) != 1 || sh.MergedUnchanged != 0 || sh.UnknownVersion != 0 {
			t.Fatalf("%s: %+v", name, sh)
		}
	}
}

// Under an unknown version, only the decisions that would have been agreed are said to be left out:
// an approved merge is one; what counts for nothing under a known version is not.
func TestAnUnknownVersionLeavesOutAgreedDecisionsOnly(t *testing.T) {
	merged := func(edit func(*PR)) PR {
		p := approvedByMaintainer(1, factoryComment(1, marker("docs", "a1", "shadow:shadow_would_arm", "0123456789ab")))
		edit(&p)
		return p
	}
	l := Logins{Factory: "f[bot]", Merger: "m[bot]", Maintainers: []string{"Smana"}, Bots: []string{"renovate[bot]"}}
	for name, tc := range map[string]struct {
		edit func(*PR)
		want int
	}{
		"approved, merged by maku":     {func(*PR) {}, 1},
		"merged by a maintainer":       {func(p *PR) { p.MergedBy, p.Labels, p.Approvals = &Actor{Login: "Smana"}, nil, nil }, 1},
		"approved, merged by a bot":    {func(p *PR) { p.MergedBy, p.Labels = &Actor{Login: "renovate[bot]"}, nil }, 1},
		"merged by maku alone":         {func(p *PR) { p.Labels, p.Approvals = nil, nil }, 0},
		"approved, but another commit": {func(p *PR) { p.HeadRefOid, p.Approvals[0].Commit = "b2", "b2" }, 0},
		"closed":                       {func(p *PR) { p.State, p.MergedBy = "CLOSED", nil }, 0},
	} {
		t.Run(name, func(t *testing.T) {
			got := ShadowUnder([]PR{merged(tc.edit)}, nil, "docs", repo, config.Class{Shadow: true}, nil, l)
			if got.UnknownVersion != tc.want || got.MergedUnchanged != 0 {
				t.Fatalf("%+v, want %d under an unknown version", got, tc.want)
			}
		})
	}
}

// A record may gain fields after the reviewer's.
func TestARecordMayEndWithOtherFields(t *testing.T) {
	cl := config.Class{Shadow: true}
	line := strings.Replace(marker("docs", "a1", "shadow:shadow_would_arm", config.ShortHash(config.ResolvedHash(cl))), " -->", " at=2026-10-05T09:00:00Z proof=passed -->", 1)
	p := PR{Number: 1, HeadRefOid: "a1", MergedBy: &Actor{Login: "Smana"}, Comments: []Comment{{Author: Actor{Login: people.Factory}, Body: line}}}
	if got := ShadowUnder([]PR{p}, nil, "docs", repo, cl, nil, people); got.MergedUnchanged != 1 || got.Reviewers[0].Model != "glm-5.3" {
		t.Fatalf("%+v", got)
	}
}

// ownMerges are the outcomes page's shape: 29 merges a monitor called healthy, one it never judged and one
// younger than the window.
func ownMerges(label string) []PR {
	var out []PR
	for i := range 31 {
		p := PR{Number: 100 + i, HeadRefOid: "a1", MergedAt: at(1, i%24), Labels: []Label{{Name: label}}}
		if i < 29 {
			p.Comments = []Comment{{Author: Actor{Login: people.Factory}, CreatedAt: at(3, 0), Body: "<!-- agent-factory scope=x event=monitor-1 verdict=healthy -->"}}
		}
		if i == 30 {
			p.MergedAt = at(20, 0)
		}
		out = append(out, p)
	}
	return out
}

// What became of a policy's merges: the window decides what is known, never when a wrong call
// counts. A merge is the policy's call when it merged alone, or would have merged that very commit.
func TestOutcomes(t *testing.T) {
	base := OutcomeTally{Merges: 31, Mature: 30, Conclusive: 29, Inconclusive: 1}
	revert := func(n int, labels ...Label) []Revert {
		return []Revert{{Labels: append(labels, Label{Name: fmt.Sprintf("factory/revert-of:#%d", n)}), State: "MERGED", MergedAt: at(21, 0)}}
	}
	for name, tc := range map[string]struct {
		label    string
		edit     func(prs []PR)
		reverts  []Revert
		followed map[int]time.Time
		want     func(*OutcomeTally)
		wrong    []WrongCall
	}{
		"quiet": {want: func(*OutcomeTally) {}},
		"regressed": {edit: func(prs []PR) {
			prs[0].Comments[0].Body = "<!-- agent-factory scope=x event=monitor-1 verdict=regression -->"
		},
			want: func(o *OutcomeTally) { o.Bad, o.Regression = 1, 1 }, wrong: []WrongCall{{100, WrongRegressed, at(3, 0)}}},
		"followed up": {followed: map[int]time.Time{101: at(4, 0)},
			want: func(o *OutcomeTally) { o.Bad, o.FollowUp = 1, 1 }, wrong: []WrongCall{{101, WrongFollowUp, at(4, 0)}}},
		"reverted inside the window": {reverts: revert(130), want: func(*OutcomeTally) {}, wrong: []WrongCall{{130, WrongReverted, at(21, 0)}}},
		"a drill":                    {reverts: revert(100, Label{Name: "factory/drill"}), want: func(o *OutcomeTally) { o.Drill = 1 }},
		"a merge it did not judge":   {label: "factory/merged:docs", reverts: revert(100), want: func(o *OutcomeTally) { o.Bad, o.Reverted = 1, 1 }},
		"a person's merge it would have made": {label: "factory/merged:docs", followed: map[int]time.Time{100: at(4, 0)}, edit: func(prs []PR) {
			prs[0].Comments = append(prs[0].Comments, Comment{Author: Actor{Login: people.Factory}, Body: marker("docs", "a1", "shadow:shadow_would_arm", "")})
		},
			want: func(o *OutcomeTally) { o.Bad, o.FollowUp = 1, 1 }}, // only a revert, or a request for changes, says it was wrong
	} {
		t.Run(name, func(t *testing.T) {
			prs := ownMerges(cmp.Or(tc.label, "factory/auto-merged:docs"))
			if tc.edit != nil {
				tc.edit(prs)
			}
			want := base
			tc.want(&want)
			got := Outcomes(append(prs, prs[0]), tc.reverts, tc.followed, "docs", repo, people, at(23, 0), 168*time.Hour)
			if !slices.Equal(got.Wrong, tc.wrong) {
				t.Fatalf("wrong calls %+v, want %+v", got.Wrong, tc.wrong)
			}
			got.Numbers, got.Drilled, got.Wrong, got.Silent, got.Alone = nil, nil, nil, nil, nil
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Fatalf("got  %+v\nwant %+v", got, want)
			}
		})
	}
}

// A comment kept up to date holds several decisions: the last record of a policy counts, and a
// hand-off's reason is that decision's own, not an earlier one's.
func TestTheLastDecisionOfACommentCounts(t *testing.T) {
	event := func(key string) string { return "\n<!-- agent-factory scope=task event=" + key + " -->\n" }
	handOff := marker("docs", "aaa", "arm:armed", "") + event("human-patch_too_large-1")
	would := marker("docs", "bbb", "shadow:shadow_would_arm", "") + event("would-arm-1 head=bbb paused=false capped=false")
	beside := marker("links", "bbb", "human:holdout_red", "") + "\n" + marker("docs", "bbb", "shadow:shadow_would_arm", "") + event("human-holdout_red-1")
	for name, tc := range map[string]struct {
		body            string
		agreed, refused int
	}{
		"held last":                       {handOff + would, 1, 0},
		"refused last":                    {would + handOff, 0, 1},
		"beside another policy's refusal": {handOff + beside, 1, 0},
	} {
		pr := PR{Number: 1, HeadRefOid: "bbb", MergedBy: &Actor{Login: "Smana"}, Comments: []Comment{{Author: Actor{Login: people.Factory}, Body: tc.body}}}
		if got := Shadow([]PR{pr}, nil, "docs", "o/r", people); got.MergedUnchanged != tc.agreed || got.Refused != tc.refused {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
