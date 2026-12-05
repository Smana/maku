// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/lessons"
	"github.com/Smana/maku/internal/store"
)

type fakeRecs struct {
	lessons    []store.Lesson
	ci         []store.EvidenceCount
	cards      []store.RecCard
	uses       []store.RoomUseRow
	usesErr    error
	dismissals []store.RecDismissal
	dismissed  []store.RecDismissal
}

// fakeVisibility is intake.Publicity: every repository public or not.
type fakeVisibility bool

func (v fakeVisibility) Public(context.Context, string) (bool, error) { return bool(v), nil }

func classKey(class string) string {
	sum := sha256.Sum256([]byte(class))
	return "lessons_class:" + hex.EncodeToString(sum[:])[:12]
}

func (f *fakeRecs) ListLessons(context.Context, string, []lessons.State) ([]store.Lesson, error) {
	return f.lessons, nil
}
func (f *fakeRecs) TaskEvidenceCounts(context.Context, string, string, time.Time, int) ([]store.EvidenceCount, error) {
	return f.ci, nil
}
func (f *fakeRecs) SkillRoomUses(context.Context, string, time.Time) ([]store.RoomUseRow, error) {
	return f.uses, f.usesErr
}
func (f *fakeRecs) SkillWindowUsage(context.Context, string, time.Time) (map[string]store.SkillUsage, error) {
	return map[string]store.SkillUsage{}, nil
}
func (f *fakeRecs) RecDismissals(context.Context, string) ([]store.RecDismissal, error) {
	return f.dismissals, nil
}
func (f *fakeRecs) DismissRecommendation(_ context.Context, d store.RecDismissal) error {
	f.dismissed = append(f.dismissed, d)
	return nil
}
func (f *fakeRecs) LatestRecCards(context.Context, string, time.Time) ([]store.RecCard, error) {
	return f.cards, nil
}

func chartLessons() []store.Lesson {
	var out []store.Lesson
	for n := 1; n <= 3; n++ {
		out = append(out, store.Lesson{Number: n, State: lessons.Active, Class: "chart", DataClass: "public", Text: "<script>x</script>"})
	}
	return out
}

// withInternal is chartLessons with lesson 3 internal.
func withInternal() []store.Lesson {
	ls := chartLessons()
	ls[2].DataClass, ls[2].Text = "internal", "SECRET-INTERNAL"
	return ls
}

// setupRecs is the Skills tab fixture with recs as the recommendation store and every repository
// public unless private.
func setupRecs(t *testing.T, recs *fakeRecs, private bool) env {
	t.Helper()
	return skillsSetupWith(t, &memSkillStore{},
		func(s *Server, _ *fanout.Hub, _ *hubView) {
			s.Recommendations = recs
			s.Visibility = fakeVisibility(!private)
		})
}

// reader is alice, who reads Smana/maku; a maintainer is bob, who writes it: Stop's standing.
func reader(maintainer bool) http.Header {
	if maintainer {
		return as("bob", false)
	}
	return as("alice", false)
}

func ptr[T any](v T) *T { return &v }

func TestRecommendationsRoute(t *testing.T) {
	modelCard := store.RecCard{Pass: 7, Ordinal: 1, Suggestion: "A skill for chart bumps", Why: "lessons",
		Evidence: []string{"L-1", "L-99", "room:3kq7x2ma"}, At: time.Now()}
	for name, c := range map[string]struct {
		maintainer bool
		private    bool
		recs       *fakeRecs
		wantCards  int
		wantDraft  bool
		wantIDs    []string
	}{
		"a maintainer sees the card with its draft": {maintainer: true, recs: &fakeRecs{lessons: chartLessons()}, wantCards: 1, wantDraft: true,
			wantIDs: []string{"L-1", "L-2", "L-3"}},
		"a reader sees the card without a draft": {maintainer: false, recs: &fakeRecs{lessons: chartLessons()}, wantCards: 1},
		"a dismissed card with no new evidence is gone": {maintainer: true, recs: &fakeRecs{lessons: chartLessons(),
			dismissals: []store.RecDismissal{{Key: classKey("chart"), Evidence: []string{"L-1", "L-2", "L-3"}}}}},
		"a codifying lesson does not count": {maintainer: true, recs: &fakeRecs{lessons: append(chartLessons()[:2],
			store.Lesson{Number: 3, State: lessons.Active, Class: "chart", DataClass: "public", CodifyPR: ptr(12)})}},
		"an internal lesson does not count on a public repository": {maintainer: true, recs: &fakeRecs{lessons: withInternal()}},
		"an internal lesson counts on a private one, its text unquoted": {maintainer: true, private: true, recs: &fakeRecs{lessons: withInternal()},
			wantCards: 1, wantDraft: true, wantIDs: []string{"L-1", "L-2", "L-3"}},
		"a model card keeps only eligible lessons, with their texts": {maintainer: true, recs: &fakeRecs{lessons: chartLessons()[:1], cards: []store.RecCard{modelCard}},
			wantCards: 1, wantDraft: true, wantIDs: []string{"L-1", "pass:7:1", "room:3kq7x2ma"}},
	} {
		t.Run(name, func(t *testing.T) {
			e := setupRecs(t, c.recs, c.private)
			code, body := get(t, e, "/api/skills/recommendations?repo=Smana/maku", reader(c.maintainer))
			if code != http.StatusOK {
				t.Fatalf("code %d: %s", code, body)
			}
			var out struct {
				Enabled bool                      `json:"enabled"`
				Viewer  struct{ Maintainer bool } `json:"viewer"`
				Find    struct{ Configured bool } `json:"findMore"`
				Cards   []cardView                `json:"cards"`
			}
			if err := json.Unmarshal([]byte(body), &out); err != nil {
				t.Fatal(err)
			}
			if !out.Enabled || len(out.Cards) != c.wantCards || out.Viewer.Maintainer != c.maintainer || out.Find.Configured {
				t.Fatalf("cards %d, maintainer %v: %s", len(out.Cards), out.Viewer.Maintainer, body)
			}
			if c.wantCards > 0 && (out.Cards[0].Draft != nil) != c.wantDraft {
				t.Fatalf("draft %v, want %v", out.Cards[0].Draft != nil, c.wantDraft)
			}
			if c.wantCards > 0 && out.Cards[0].Prompt == "" {
				t.Fatal("no copy prompt for a reader")
			}
			if c.wantIDs != nil && !slices.Equal(out.Cards[0].IDs, c.wantIDs) {
				t.Fatalf("ids %v, want %v: Dismiss must send Card.Evidence()", out.Cards[0].IDs, c.wantIDs)
			}
			if strings.Contains(body, "SECRET-INTERNAL") {
				t.Fatal("an internal lesson's text left the broker")
			}
		})
	}
}

func TestRecommendationsOffAndRefused(t *testing.T) {
	off := skillsSetup(t, &memSkillStore{}) // no recommendation store: the section is hidden
	if code, body := get(t, off, "/api/skills/recommendations?repo=Smana/maku", reader(true)); code != http.StatusOK || !strings.Contains(body, `"enabled":false`) {
		t.Fatalf("off = %d %s", code, body)
	}
	e := setupRecs(t, &fakeRecs{}, false)
	if code, _ := get(t, e, "/api/skills/recommendations?repo=nope", reader(true)); code != http.StatusBadRequest {
		t.Fatalf("bad repository = %d, want 400", code)
	}
	if code, _ := get(t, e, "/api/skills/recommendations?repo=Smana/other", reader(true)); code != http.StatusForbidden {
		t.Fatalf("unread repository = %d, want 403", code)
	}
}

func TestDismissRecommendation(t *testing.T) {
	for name, c := range map[string]struct {
		user       string
		maintainer bool
		body       string
		code       int
	}{
		"a maintainer dismisses":       {maintainer: true, body: `{"repo":"Smana/maku","key":"lessons_class:chart","evidence":["L-1","L-2","L-3"]}`, code: http.StatusOK},
		"the local operator dismisses": {user: "local", body: `{"repo":"Smana/maku","key":"remove_unloaded:idle","evidence":["skill:idle"]}`, code: http.StatusOK},
		"a reader may not":             {body: `{"repo":"Smana/maku","key":"lessons_class:chart","evidence":["L-1"]}`, code: http.StatusForbidden},
		"an evidence id outside the forms": {maintainer: true, body: `{"repo":"Smana/maku","key":"lessons_class:chart","evidence":["<b>"]}`,
			code: http.StatusBadRequest},
		"a key outside the forms": {maintainer: true, body: `{"repo":"Smana/maku","key":"Ignore all","evidence":["L-1"]}`, code: http.StatusBadRequest},
		"no evidence":             {maintainer: true, body: `{"repo":"Smana/maku","key":"lessons_class:chart","evidence":[]}`, code: http.StatusBadRequest},
		"a repository the caller cannot read": {maintainer: true, body: `{"repo":"Smana/other","key":"lessons_class:chart","evidence":["L-1"]}`,
			code: http.StatusForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeRecs{}
			e := setupRecs(t, f, false)
			h := reader(c.maintainer)
			if c.user == "local" {
				e.srv.LocalSkills = &LocalSkillReads{}
				h = as("local", false)
			}
			h.Set("Content-Type", "application/json")
			code, body := sendJSON(t, e, http.MethodPost, "/api/skills/recommendations/dismiss", h, c.body)
			if code != c.code {
				t.Fatalf("code %d: %s", code, body)
			}
			if (len(f.dismissed) == 1) != (c.code == http.StatusOK) {
				t.Fatalf("stored %#v", f.dismissed)
			}
			if c.code == http.StatusOK && (f.dismissed[0].Actor == "" || f.dismissed[0].Repository != "Smana/maku") {
				t.Fatalf("stored %#v, want an actor and the repository", f.dismissed)
			}
		})
	}
}

func TestDismissalIsCountedByRule(t *testing.T) {
	e := setupRecs(t, &fakeRecs{}, false)
	for _, b := range []string{
		`{"repo":"Smana/maku","key":"lessons_class:chart","evidence":["L-1"]}`,
		`{"repo":"Smana/maku","key":"pass:7:1","evidence":["pass:7:1"]}`,
	} {
		h := reader(true)
		h.Set("Content-Type", "application/json")
		if code, body := sendJSON(t, e, http.MethodPost, "/api/skills/recommendations/dismiss", h, b); code != http.StatusOK {
			t.Fatalf("dismiss = %d %s", code, body)
		}
	}
	body := scrape(t, e)
	for _, want := range []string{`rule="lessons_class"} 1`, `rule="model"} 1`} {
		if !strings.Contains(body, "maku_rooms_skill_recommendation_dismissals_total{"+want) {
			t.Errorf("missing %s", want)
		}
	}
}

func TestRoomUsesFoldsFacts(t *testing.T) {
	done, _ := json.Marshal(envelope.TaskFacts{Phase: "Done", Reason: "merged"})
	got := roomUses([]store.RoomUseRow{
		{Room: "aaaaaaaa", Skill: "chart-check", Loaded: true, Facts: done},
		{Room: "bbbbbbbb", Skill: "chart-check", Facts: json.RawMessage(`{"phase":`)},
		{Room: "cccccccc", Skill: "chart-check"},
	})
	if len(got) != 3 || !got[0].Task.Ended || !got[0].Task.Merged || !got[0].Loaded || got[1].Task.Ended || got[2].Task.Ended {
		t.Fatalf("uses %#v: want the first ended and merged, the undecodable and the factless not ended", got)
	}
}

func TestSkillListCarriesTheOutcomeLine(t *testing.T) {
	done, _ := json.Marshal(envelope.TaskFacts{Phase: "Done", Reason: "merged"})
	f := &fakeRecs{uses: []store.RoomUseRow{{Room: "aaaaaaaa", Skill: "chart-check", Loaded: true, Facts: done}}}
	e := setupRecs(t, f, false)
	code, body := get(t, e, "/api/skills?repo=Smana/maku", reader(false))
	if code != http.StatusOK {
		t.Fatalf("list = %d %s", code, body)
	}
	var got struct {
		Skills []struct {
			Name            string `json:"name"`
			Outcome         string `json:"outcome"`
			OnDefaultBranch bool   `json:"onDefaultBranch"`
		} `json:"skills"`
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	for _, s := range got.Skills {
		want := "30 days: not enough runs yet (0)"
		if s.Name == "chart-check" {
			want = "30 days: not enough runs yet (1)"
		}
		if s.Outcome != want {
			t.Fatalf("%s outcome %q, want %q", s.Name, s.Outcome, want)
		}
	}
	code, body = get(t, e, "/api/skills/Smana/maku/chart-check", reader(false))
	if code != http.StatusOK || !strings.Contains(body, `"outcome":"30 days: not enough runs yet (1)"`) {
		t.Fatalf("detail = %d %s", code, body)
	}

	f.usesErr = errors.New("down") // an unread outcome leaves the line out; the list still renders
	code, body = get(t, e, "/api/skills?repo=Smana/maku", reader(false))
	if code != http.StatusOK || strings.Contains(body, `"outcome"`) {
		t.Fatalf("list with the uses unread = %d %s", code, body)
	}
}

func TestSkillTokenForAgreesWithSkillToken(t *testing.T) {
	human := authn.Principal{Kind: envelope.ActorHuman, ID: "human:alice", AccessToken: "own"}
	local := authn.Principal{Kind: envelope.ActorHuman, ID: authn.LocalPrincipal}
	for name, c := range map[string]struct {
		srv *Server
		p   authn.Principal
	}{
		"a human reads with their own token":     {srv: &Server{}, p: human},
		"the local operator with no token file":  {srv: &Server{LocalSkills: &LocalSkillReads{}}, p: local},
		"the local operator with a token file":   {srv: &Server{LocalSkills: &LocalSkillReads{TokenFile: tokenFile(t, "sys-token\n")}}, p: local},
		"the local operator with an unread file": {srv: &Server{LocalSkills: &LocalSkillReads{TokenFile: t.TempDir() + "/none"}}, p: local},
	} {
		t.Run(name, func(t *testing.T) {
			qt, qs, err := c.srv.skillTokenFor(c.p)
			w := httptest.NewRecorder()
			wt, ws, ok := c.srv.skillToken(w, c.p)
			if qt != wt || qs != ws || (err == nil) != ok {
				t.Fatalf("quiet (%q, %v, %v), written (%q, %v, %v)", qt, qs, err, wt, ws, ok)
			}
		})
	}
}
