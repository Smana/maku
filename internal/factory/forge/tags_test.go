// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// An annotated tag is a tag of its own that ends on a commit and has its own date; a lightweight one is a name
// for the commit. A tag of anything else releases nothing.
func TestTags(t *testing.T) {
	var body string
	mux := http.NewServeMux()
	mux.HandleFunc("POST /graphql", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		_, _ = io.WriteString(w, `{"data": {"repository": {"refs": {"nodes": [
 {"name": "v0.68.0-rc.1", "target": {"tagger": {"date": "2027-01-02T12:00:30+01:00"}, "target": {"oid": "c2", "committedDate": "2027-01-02T10:59:00Z"}}},
 {"name": "v0.67.0", "target": {"oid": "c1", "committedDate": "2026-12-29T15:54:22Z"}},
 {"name": "no-tagger", "target": {"tagger": null, "target": {"oid": "c1", "committedDate": "2026-12-29T15:54:22Z"}}},
 {"name": "of-a-tag", "target": {"tagger": {"date": "2026-12-29T15:54:22Z"}, "target": {}}},
 {"name": "of-a-tree", "target": {}}
]}}}}`)
	})
	at := func(s string) time.Time {
		t.Helper()
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	got, err := connectToMux(t, mux).Tags(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := []Tag{
		{Name: "v0.68.0-rc.1", Commit: "c2", Made: at("2027-01-02T11:00:30Z"), Committed: at("2027-01-02T10:59:00Z")},
		{Name: "v0.67.0", Commit: "c1", Committed: at("2026-12-29T15:54:22Z")},
		{Name: "no-tagger", Commit: "c1", Committed: at("2026-12-29T15:54:22Z")},
	}
	if !slices.EqualFunc(got, want, func(a, b Tag) bool {
		return a.Name == b.Name && a.Commit == b.Commit && a.Made.Equal(b.Made) && a.Committed.Equal(b.Committed)
	}) {
		t.Fatalf("tags\n got %+v\nwant %+v", got, want)
	}
	if !strings.Contains(body, `refs(refPrefix: \"refs/tags/\", first: 100, orderBy: {field: TAG_COMMIT_DATE, direction: DESC})`) {
		t.Fatalf("query %s", body)
	}
}

func TestTagsThatCannotBeRead(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /graphql", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) })
	if got, err := connectToMux(t, mux).Tags(t.Context()); err == nil {
		t.Fatalf("a failed read is an error, not %+v", got)
	}
}

// suite is a check suite as GitHub lists it, and the runs it answers for it.
type suite struct {
	branch, status, conclusion, app string
	runs                            []string // "name status conclusion completed_at"
}

// suites answers c1's check suites, and the runs of each.
func suites(t *testing.T, ss ...suite) *GitHub {
	t.Helper()
	mux := http.NewServeMux()
	list := []map[string]any{}
	for i, s := range ss {
		app := s.app
		if app == "" {
			app = "github-actions"
		}
		list = append(list, map[string]any{"id": i + 1, "head_branch": s.branch, "status": s.status, "conclusion": s.conclusion,
			"latest_check_runs_count": len(s.runs), "created_at": fmt.Sprintf("2027-01-02T11:0%d:00Z", i), "app": map[string]any{"slug": app, "name": "The App"}})
		runs := []map[string]any{}
		for _, r := range s.runs {
			f := strings.Fields(r)
			runs = append(runs, map[string]any{"name": f[0], "status": f[1], "conclusion": f[2], "completed_at": f[3]})
		}
		mux.HandleFunc(fmt.Sprintf("GET /repos/owner/repo/check-suites/%d/check-runs", i+1), func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{"total_count": len(runs), "check_runs": runs})
		})
	}
	mux.HandleFunc("GET /repos/owner/repo/commits/c1/check-suites", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("per_page") != "100" {
			t.Errorf("per_page = %q", r.URL.Query().Get("per_page"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"total_count": len(list), "check_suites": list})
	})
	return connectToMux(t, mux)
}

func TestTagChecks(t *testing.T) {
	const ok, bad = "completed success 2027-01-02T11:30:00Z", "completed failure 2027-01-02T11:20:00Z"
	main := suite{branch: "main", status: "completed", conclusion: "success", runs: []string{"check " + ok}}
	nightly := suite{branch: "main", status: "completed", conclusion: "failure", runs: []string{"links " + bad}}
	release := suite{branch: "v1", status: "completed", conclusion: "success", runs: []string{"cli " + ok}}
	for name, tc := range map[string]struct {
		suites       []suite
		state, check string
		queued       int // the suite whose date it is, from 1
	}{
		"no check at all":                             {nil, "SUCCESS", "", 0},
		"the tag's own passed":                        {[]suite{main, release}, "SUCCESS", "", 2},
		"what runs on the commit later is not it":     {[]suite{main, release, nightly}, "SUCCESS", "", 2},
		"nor is another tag's on the same commit":     {[]suite{release, {branch: "v1-rc.1", status: "completed", conclusion: "failure"}}, "SUCCESS", "", 1},
		"without its own, the commit's":               {[]suite{main}, "SUCCESS", "", 0},
		"without its own, one that failed":            {[]suite{main, nightly}, "FAILURE", "links", 0},
		"without its own, one that never began":       {[]suite{main, {branch: "main", status: "completed", conclusion: "cancelled"}}, "SUCCESS", "", 0},
		"without its own, one that will begin":        {[]suite{main, {branch: "main", status: "queued"}}, "PENDING", "", 0},
		"one still runs":                              {[]suite{release, {branch: "v1", status: "in_progress", runs: []string{"gate " + ok}}}, "PENDING", "", 1},
		"one waits for another release to end":        {[]suite{release, {branch: "v1", status: "pending"}}, "PENDING", "", 1},
		"one waits for an approval":                   {[]suite{{branch: "v1", status: "waiting", runs: []string{"deploy waiting - -"}}}, "PENDING", "", 1},
		"an App that will never answer for the tag":   {[]suite{nightly, {branch: "v1", status: "queued", app: "renovate"}}, "FAILURE", "links", 0},
		"an App that will never answer":               {[]suite{main, {branch: "main", status: "queued", app: "renovate"}}, "SUCCESS", "", 0},
		"an App that answered":                        {[]suite{main, {branch: "main", status: "completed", conclusion: "failure", app: "ci", runs: []string{"build " + bad}}}, "FAILURE", "build", 0},
		"one failed: the first that did is named":     {[]suite{{branch: "v1", status: "completed", conclusion: "failure", runs: []string{"gate completed failure 2027-01-02T11:25:00Z", "test " + bad, "cli completed skipped 2027-01-02T11:10:00Z"}}}, "FAILURE", "test", 1},
		"one failed while another runs":               {[]suite{{branch: "v1", status: "in_progress"}, {branch: "v1", status: "completed", conclusion: "failure", runs: []string{"cli " + bad}}}, "FAILURE", "cli", 1},
		"one was cancelled":                           {[]suite{{branch: "v1", status: "completed", conclusion: "cancelled", runs: []string{"test " + ok, "cli completed cancelled 2027-01-02T11:30:00Z"}}}, "CANCELLED", "cli", 1},
		"one was cancelled before it began":           {[]suite{{branch: "v1", status: "completed", conclusion: "cancelled"}}, "CANCELLED", "The App", 1},
		"one never started: no check carries a name":  {[]suite{{branch: "v1", status: "completed", conclusion: "startup_failure"}}, "FAILURE", "The App", 1},
		"a job may fail when its workflow allows it":  {[]suite{{branch: "v1", status: "completed", conclusion: "success", runs: []string{"optional " + bad}}}, "SUCCESS", "", 1},
		"every job was skipped, as GitHub reports it": {[]suite{{branch: "v1", status: "completed", conclusion: "skipped", runs: []string{"cli completed skipped 2027-01-02T11:10:00Z"}}}, "SUCCESS", "", 1},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := suites(t, tc.suites...).TagChecks(t.Context(), "v1", "c1")
			if err != nil {
				t.Fatal(err)
			}
			var queued time.Time
			if tc.queued > 0 {
				queued = time.Date(2027, 1, 2, 11, tc.queued-1, 0, 0, time.UTC)
			}
			if got.State != tc.state || got.Check != tc.check || !got.Queued.Equal(queued) {
				t.Fatalf("%+v, want %s %q queued at %v", got, tc.state, tc.check, queued)
			}
		})
	}
}

// A list that goes on past the last page read says nothing good of the version; a read that fails is an error.
func TestTagChecksThatCannotBeReadWhole(t *testing.T) {
	mux := http.NewServeMux()
	pages := 0
	mux.HandleFunc("GET /repos/owner/repo/commits/c1/check-suites", func(w http.ResponseWriter, r *http.Request) {
		pages++
		w.Header().Set("Link", fmt.Sprintf(`<https://%s%s?per_page=100&page=%d>; rel="next"`, r.Host, r.URL.Path, pages+1))
		_, _ = io.WriteString(w, `{"total_count": 5000, "check_suites": [{"id": 1, "head_branch": "v1", "status": "completed", "conclusion": "success"}]}`)
	})
	got, err := connectToMux(t, mux).TagChecks(t.Context(), "v1", "c1")
	if err != nil || got.State != "PENDING" || pages != maxCheckPages {
		t.Fatalf("%+v, %v after %d pages", got, err, pages)
	}
	mux = http.NewServeMux()
	mux.HandleFunc("GET /repos/owner/repo/commits/c1/check-suites", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) })
	if got, err := connectToMux(t, mux).TagChecks(t.Context(), "v1", "c1"); err == nil {
		t.Fatalf("a refused read is an error, not %+v", got)
	}
}
