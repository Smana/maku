// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/evidence"
)

// The records come back in the shape the tally reads from gh: a Bot's login with [bot], the
// newest comments, the labels, across pages.
func TestMergedRecordsReadEveryPageInTheTallysShape(t *testing.T) {
	r := newRig(t)
	var queries []string
	r.gh.records = func(q string, after any) string {
		queries = append(queries, q)
		if after == nil {
			return `{"data":{"search":{"pageInfo":{"hasNextPage":true,"endCursor":"c1"},"nodes":[{"number":21,"headRefOid":"a21",` +
				`"mergedAt":"2026-10-01T00:00:00Z","mergedBy":{"__typename":"User","login":"Smana"},` +
				`"labels":{"nodes":[{"name":"factory/merged:docs-links"}],"pageInfo":{"hasNextPage":false}},` +
				`"reviews":{"nodes":[{"author":{"__typename":"User","login":"Smana"},"commit":{"oid":"a21"},"submittedAt":"2026-09-30T23:00:00Z"},{"author":null,"commit":null}]},` +
				`"comments":{"nodes":[{"author":{"__typename":"Bot","login":"ogenki-agent-factory"},"createdAt":"2026-10-01T00:00:00Z","body":"x"}]}}]}}}`
		}
		return `{"data":{"search":{"pageInfo":{"hasNextPage":false},"nodes":[{"number":22,"headRefOid":"a22"}]}}}`
	}
	prs, err := r.g.MergedRecords(t.Context(), `author:app/ogenki-agents merged:>=2026-05-01`)
	if err != nil {
		t.Fatal(err)
	}
	if len(prs) != 2 || prs[0].Number != 21 || prs[0].MergedBy.Login != "Smana" || prs[0].Comments[0].Author.Login != "ogenki-agent-factory[bot]" ||
		!prs[0].MergedAt.Equal(time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)) || prs[0].Labels[0] != (evidence.Label{Name: "factory/merged:docs-links"}) ||
		prs[1].MergedBy != nil {
		t.Fatalf("%+v", prs)
	}
	if want := []evidence.Approval{{Login: "Smana", Commit: "a21", SubmittedAt: time.Date(2026, 9, 30, 23, 0, 0, 0, time.UTC)}}; !slices.Equal(prs[0].Approvals, want) {
		t.Fatalf("approvals %+v, want %+v", prs[0].Approvals, want)
	}
	if queries[0] != "repo:Smana/demo is:pr is:merged author:app/ogenki-agents merged:>=2026-05-01" {
		t.Fatalf("%q", queries)
	}
	if b := r.gh.graphqlBodies(); !strings.Contains(b[len(b)-1], "comments(last: 50)") {
		t.Fatalf("the query: %s", b[len(b)-1])
	}
	// APPROVED only, so a dismissed approval can never count.
	if b := r.gh.graphqlBodies(); !strings.Contains(b[len(b)-1], "reviews(last: 20, states: [APPROVED])") {
		t.Fatalf("the query: %s", b[len(b)-1])
	}
}

// A short read is refused, never counted: a pull request with unread labels, or more pages than
// the bound.
func TestRecordsPastTheirBoundAreRefused(t *testing.T) {
	r := newRig(t)
	r.gh.records = func(string, any) string {
		return `{"data":{"search":{"pageInfo":{"hasNextPage":false},"nodes":[{"number":1,"labels":{"nodes":[],"pageInfo":{"hasNextPage":true}}}]}}}`
	}
	if _, err := r.g.MergedRecords(t.Context(), ""); !errors.Is(err, ErrLabelsTruncated) || errors.Is(err, ErrRecordsTruncated) {
		t.Fatalf("unread labels: %v", err)
	}
	r.gh.records = func(string, any) string {
		return `{"data":{"search":{"pageInfo":{"hasNextPage":true,"endCursor":"c"},"nodes":[]}}}`
	}
	if _, err := r.g.RevertRecords(t.Context()); !errors.Is(err, ErrRecordsTruncated) {
		t.Fatalf("endless pages: %v", err)
	}
}

// A search whose count is past the bound is refused on its first page, never read for ten pages
// only to be refused; the refusal is the evidence's ErrTruncated, which it splits on.
func TestASearchPastTheBoundIsRefusedOnItsFirstPage(t *testing.T) {
	r := newRig(t)
	pages := 0
	r.gh.records = func(string, any) string {
		pages++
		return `{"data":{"search":{"issueCount":502,"pageInfo":{"hasNextPage":true,"endCursor":"c"},"nodes":[]}}}`
	}
	_, err := r.g.MergedRecords(t.Context(), "author:app/renovate merged:>=2026-05-29")
	if !errors.Is(err, evidence.ErrTruncated) || pages != 1 {
		t.Fatalf("%v after %d pages", err, pages)
	}
}

func TestRevertRecords(t *testing.T) {
	r := newRig(t)
	r.gh.records = func(string, any) string {
		return `{"data":{"search":{"pageInfo":{"hasNextPage":false},"nodes":[{"number":30,"state":"MERGED","body":"Reverts Smana/demo#21",` +
			`"labels":{"nodes":[{"name":"factory/drill"}],"pageInfo":{"hasNextPage":false}}}]}}}`
	}
	rs, err := r.g.RevertRecords(t.Context())
	if err != nil || len(rs) != 1 || rs[0].Number != 30 || rs[0].State != "MERGED" || rs[0].Body != "Reverts Smana/demo#21" || rs[0].Labels[0].Name != "factory/drill" {
		t.Fatalf("%+v %v", rs, err)
	}
}

// The breaker reads merged reverts only, whoever opened them, a maintainer or the merger alike: open
// and closed ones, which anyone can add, never fill its bound. Each says who edited its body last.
func TestMergedReverts(t *testing.T) {
	r := newRig(t)
	var query string
	r.gh.records = func(q string, _ any) string {
		query = q
		return `{"data":{"search":{"pageInfo":{"hasNextPage":false},"nodes":[` +
			`{"number":30,"state":"MERGED","body":"Reverts Smana/demo#21","mergedAt":"2026-10-02T00:00:00Z","lastEditedAt":"2026-10-03T00:00:00Z","editor":{"__typename":"Bot","login":"ogenki-agent-merger"}},` +
			`{"number":31,"state":"MERGED","body":"Reverts Smana/demo#22","mergedAt":"2026-10-02T00:00:00Z","lastEditedAt":null,"editor":null}]}}}`
	}
	rs, err := r.g.MergedReverts(t.Context(), time.Date(2026, 4, 5, 23, 0, 0, 0, time.UTC))
	if err != nil || len(rs) != 2 {
		t.Fatalf("%+v %v", rs, err)
	}
	// Anyone can change a title or a text after the merge. Nobody can change the branch, which GitHub's
	// Revert button names, so any one of the three finds it.
	if want := `repo:Smana/demo is:pr is:merged merged:>=2026-04-05 ((Revert in:title) OR head:revert OR ("Reverts Smana/demo" in:body))`; query != want {
		t.Fatalf("query %q, want %q", query, want)
	}
	if b := r.gh.graphqlBodies(); !strings.Contains(b[len(b)-1], `"ISSUE_ADVANCED"`) { // the only search that knows OR
		t.Fatalf("the query: %s", b[len(b)-1])
	}
	at := time.Date(2026, 10, 2, 0, 0, 0, 0, time.UTC)
	if rs[0].Number != 30 || !rs[0].MergedAt.Equal(at) || !rs[0].EditedAt.Equal(at.Add(24*time.Hour)) || rs[0].Editor != "ogenki-agent-merger[bot]" {
		t.Fatalf("edited: %+v", rs[0])
	}
	if !rs[1].EditedAt.IsZero() || rs[1].Editor != "" {
		t.Fatalf("never edited: %+v", rs[1])
	}
}

// An open or closed pull request is read for its requests for changes, each with its commit.
func TestUnmergedRecords(t *testing.T) {
	r := newRig(t)
	var query string
	r.gh.records = func(q string, _ any) string {
		query = q
		return `{"data":{"search":{"pageInfo":{"hasNextPage":false},"nodes":[{"number":31,"state":"CLOSED","headRefOid":"b31",` +
			`"reviews":{"nodes":[{"author":{"__typename":"User","login":"Smana"},"commit":{"oid":"b31"},"submittedAt":"2026-10-04T00:00:00Z"}]},` +
			`"requests":{"nodes":[{"author":{"__typename":"User","login":"Smana"},"commit":{"oid":"a31"},"submittedAt":"2026-10-03T00:00:00Z"}]}}]}}}`
	}
	prs, err := r.g.UnmergedRecords(t.Context(), "author:app/ogenki-agents updated:>=2026-05-01")
	if err != nil || len(prs) != 1 || prs[0].State != "CLOSED" || len(prs[0].Requests) != 1 || len(prs[0].Approvals) != 1 {
		t.Fatalf("%+v %v", prs, err)
	}
	if q := prs[0].Requests[0]; q.Login != "Smana" || q.Commit != "a31" || q.SubmittedAt.Day() != 3 {
		t.Fatalf("%+v", q)
	}
	if query != "repo:Smana/demo is:pr is:unmerged author:app/ogenki-agents updated:>=2026-05-01" {
		t.Fatalf("%q", query)
	}
	if b := r.gh.graphqlBodies(); !strings.Contains(b[len(b)-1], "requests: reviews(last: 50, states: [CHANGES_REQUESTED])") {
		t.Fatalf("the query: %s", b[len(b)-1])
	}
}

// Who labelled a pull request and who dismissed a request for changes come with the record itself. What
// is past the page, or is a review GitHub no longer names, is said to be unread.
func TestRecordsSayWhoChangedThem(t *testing.T) {
	const labelled = `{"__typename":"LabeledEvent","createdAt":"2026-10-02T00:00:00Z","actor":{"__typename":"Bot","login":"ogenki-agent-merger"},"label":{"name":"factory/drill"}}`
	const removed = `{"__typename":"UnlabeledEvent","createdAt":"2026-10-03T00:00:00Z","actor":null,"label":{"name":"factory/drill"}}`
	const dismissed = `{"__typename":"ReviewDismissedEvent","actor":{"__typename":"User","login":"someone"},"previousReviewState":"CHANGES_REQUESTED",` +
		`"review":{"author":{"__typename":"User","login":"Smana"},"commit":{"oid":"a31"},"submittedAt":"2026-10-01T00:00:00Z"}}`
	const approval = `{"__typename":"ReviewDismissedEvent","actor":{"__typename":"User","login":"someone"},"previousReviewState":"APPROVED","review":null}`
	const gone = `{"__typename":"ReviewDismissedEvent","actor":null,"previousReviewState":"CHANGES_REQUESTED","review":null}`
	for name, tc := range map[string]struct {
		nodes, more, requests string
		cut                   bool
		standing              string // a request for changes nobody dismissed
	}{
		"all read":                  {labelled + "," + removed + "," + dismissed + "," + approval, "false", "false", false, ""},
		"older events unread":       {labelled + "," + removed + "," + dismissed, "true", "false", true, ""},
		"older requests unread":     {labelled + "," + removed + "," + dismissed, "false", "true", true, ""},
		"a dismissed review unread": {labelled + "," + removed + "," + dismissed + "," + gone, "false", "false", true, ""},
		"a standing request on an unread commit": {labelled + "," + removed + "," + dismissed, "false", "false", true,
			`{"author":{"__typename":"User","login":"Smana"},"commit":null,"submittedAt":"2026-10-01T00:00:00Z"}`},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.gh.records = func(string, any) string {
				return `{"data":{"search":{"pageInfo":{"hasNextPage":false},"nodes":[{"number":31,"state":"MERGED",` +
					`"requests":{"nodes":[` + tc.standing + `],"pageInfo":{"hasPreviousPage":` + tc.requests + `}},` +
					`"timeline":{"nodes":[` + tc.nodes + `],"pageInfo":{"hasPreviousPage":` + tc.more + `}}}]}}}`
			}
			prs, err := r.g.MergedRecords(t.Context(), "")
			if err != nil || len(prs) != 1 {
				t.Fatalf("%+v %v", prs, err)
			}
			day := func(d int) time.Time { return time.Date(2026, 10, d, 0, 0, 0, 0, time.UTC) }
			evs := []LabelEvent{{Actor: "ogenki-agent-merger[bot]", Label: "factory/drill", At: day(2)}, {Label: "factory/drill", At: day(3), Removed: true}}
			reqs := []evidence.Request{{Login: "Smana", Commit: "a31", SubmittedAt: day(1), Dismissed: true, DismissedBy: "someone"}}
			if p := prs[0]; !slices.Equal(p.LabelEvents, evs) || !slices.Equal(p.Requests, reqs) || p.EventsCut != tc.cut {
				t.Fatalf("%+v", p)
			}
		})
	}
}

// A pull request with more comments than a search returns has the rest read, in order; one past that read's
// bound keeps the newest and says so.
func TestRecordsReadEveryComment(t *testing.T) {
	for name, tc := range map[string]struct {
		number, comments int
		more             string
		cut              bool
	}{
		"all in the search":  {9, 1, "false", false},
		"the rest is read":   {9, 130, "true", false},
		"more than are read": {19, 1, "true", true},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.gh.older = tc.comments - 1
			if tc.cut {
				r.gh.older = 100*maxCommentPages + 1
			}
			r.gh.records = func(string, any) string {
				return fmt.Sprintf(`{"data":{"search":{"pageInfo":{"hasNextPage":false},"nodes":[{"number":%d,"state":"MERGED",`+
					`"comments":{"nodes":[{"author":{"__typename":"User","login":"Smana"},"createdAt":"2026-10-02T00:00:00Z","body":"new"}],"pageInfo":{"hasPreviousPage":%s,"startCursor":"%d"}}}]}}}`, tc.number, tc.more, r.gh.older)
			}
			prs, err := r.g.MergedRecords(t.Context(), "")
			if err != nil || len(prs) != 1 || len(prs[0].Comments) != tc.comments || prs[0].CommentsCut != tc.cut {
				t.Fatalf("%+v %v", prs, err)
			}
			if cs := prs[0].Comments; tc.comments > 1 && (cs[0].Body != "c1" || cs[128].Body != "c129" || cs[129].Body != "new" || cs[0].Node != "IC_1" || cs[0].Editor != "Smana" || cs[0].EditedAt.IsZero()) {
				t.Fatalf("first %q, last %q", cs[0].Body, cs[129].Body)
			}
		})
	}
}

// A comment's texts are read as a pull request's, and its last editor by its id.
func TestCommentVersionsAndEditor(t *testing.T) {
	r := newRig(t)
	day := func(d int) time.Time { return time.Date(2026, 10, d, 0, 0, 0, 0, time.UTC) }
	vs, err := r.g.CommentVersions(t.Context(), "IC_forged")
	want := []evidence.BodyVersion{{At: day(2), Editor: "mallory", Text: "forged"}, {At: day(1), Editor: "ogenki-agent-factory[bot]", Text: "posted"}}
	if err != nil || !slices.Equal(vs, want) {
		t.Fatalf("%+v %v", vs, err)
	}
	if by, at, err := r.g.CommentEditor(t.Context(), "IC_forged"); err != nil || by != "mallory" || !at.Equal(day(2)) {
		t.Fatalf("%s %s %v", by, at, err)
	}
	if by, at, err := r.g.CommentEditor(t.Context(), "IC_never"); err != nil || by != "" || !at.IsZero() {
		t.Fatalf("%s %s %v", by, at, err)
	}
	if _, err := r.g.CommentVersions(t.Context(), "IC_unknown"); err == nil {
		t.Fatal("an unknown comment has no history")
	}
}

// One pull request read by its number has the shape of a search's.
func TestRecord(t *testing.T) {
	r := newRig(t)
	p, err := r.g.Record(t.Context(), 40)
	if err != nil || p.Number != 40 || p.State != "MERGED" || p.MergedAt.IsZero() || len(p.LabelEvents) != 2 || !p.LabelEvents[1].Removed {
		t.Fatalf("%+v %v", p, err)
	}
}

// Each edit comes with the whole text it left; an empty text is one, a deleted edit's is gone.
func TestBodyVersions(t *testing.T) {
	r := newRig(t)
	got, err := r.g.BodyVersions(t.Context(), 30)
	day := func(d int) time.Time { return time.Date(2026, 10, d, 0, 0, 0, 0, time.UTC) }
	want := []evidence.BodyVersion{{At: day(3), Editor: "ogenki-agents[bot]"}, {At: day(2), Gone: true}, {At: day(1), Editor: "Smana", Text: "Reverts Smana/demo#21"}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("%+v %v, want %+v", got, err, want)
	}
}
