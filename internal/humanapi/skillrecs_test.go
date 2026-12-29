// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/redact"
	"github.com/Smana/maku/internal/skillrec"
	"github.com/Smana/maku/internal/skills"
	"github.com/Smana/maku/internal/store"
)

type fakeRecs struct {
	ci         []store.EvidenceCount
	cards      []store.RecCard
	outcomes   map[string]store.SkillOutcome
	usesErr    error
	dismissals map[string]time.Time // key -> the last press
	dismissed  []store.RecDismissal
	ciRooms    []store.EvidenceRoom
	ciRoomsErr error
	roomsAsked []string
}

// fakeVisibility is intake.Publicity: every repository public or not.
type fakeVisibility bool

func (v fakeVisibility) Public(context.Context, string) (bool, error) { return bool(v), nil }

func (f *fakeRecs) TaskEvidenceCounts(context.Context, string, string, time.Time, int) ([]store.EvidenceCount, error) {
	return f.ci, nil
}
func (f *fakeRecs) TaskEvidenceRooms(_ context.Context, _, _ string, items []string, _ time.Time, _ int) ([]store.EvidenceRoom, error) {
	f.roomsAsked = append(f.roomsAsked, items...)
	return f.ciRooms, f.ciRoomsErr
}
func (f *fakeRecs) SkillOutcomes(context.Context, string, time.Time) (map[string]store.SkillOutcome, error) {
	return f.outcomes, f.usesErr
}
func (f *fakeRecs) SkillWindowUsage(context.Context, string, time.Time) (map[string]store.SkillUsage, error) {
	return map[string]store.SkillUsage{}, nil
}
func (f *fakeRecs) RecDismissals(_ context.Context, _ string, since time.Time) ([]string, error) {
	var out []string
	for key, at := range f.dismissals {
		if at.After(since) {
			out = append(out, key)
		}
	}
	return out, nil
}
func (f *fakeRecs) DismissRecommendation(_ context.Context, d store.RecDismissal) error {
	f.dismissed = append(f.dismissed, d)
	return nil
}
func (f *fakeRecs) LatestRecCards(context.Context, string, time.Time) ([]store.RecCard, error) {
	return f.cards, nil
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

func TestRecommendationsRoute(t *testing.T) {
	modelCard := store.RecCard{Pass: 7, Ordinal: 1, Suggestion: "A skill for chart bumps", Why: "verdicts",
		Evidence: []string{"room:3kq7x2ma", "L-99"}, At: time.Now()}
	ci := []store.EvidenceCount{{Item: "lint", Count: 3, Rooms: []string{"k2m4p6qa", "k2m4p6qb", "k2m4p6qc"}}}
	ciCard := skillrec.CICards([]skillrec.CIFailure{{Check: "lint", Count: 3, Rooms: []string{"k2m4p6qa", "k2m4p6qb", "k2m4p6qc"}}})[0]
	for name, c := range map[string]struct {
		maintainer bool
		private    bool
		recs       *fakeRecs
		wantCards  int
		wantDraft  bool
		wantIDs    []string
	}{
		"a maintainer sees the card with its draft": {maintainer: true, recs: &fakeRecs{ci: ci}, wantCards: 1, wantDraft: true,
			wantIDs: []string{"room:k2m4p6qa", "room:k2m4p6qb", "room:k2m4p6qc"}},
		"a reader sees the card without a draft": {maintainer: false, recs: &fakeRecs{ci: ci}, wantCards: 1},
		"a dismissed card is gone for 90 days": {maintainer: true, recs: &fakeRecs{ci: ci,
			dismissals: map[string]time.Time{ciCard.Key: time.Now().Add(-89 * 24 * time.Hour)}}},
		"then it comes back": {maintainer: true, wantCards: 1, wantDraft: true, recs: &fakeRecs{ci: ci,
			dismissals: map[string]time.Time{ciCard.Key: time.Now().Add(-91 * 24 * time.Hour)}}},
		"a model card keeps room evidence": {maintainer: true, recs: &fakeRecs{cards: []store.RecCard{modelCard}},
			wantCards: 1, wantDraft: true, wantIDs: []string{"pass:7:1", "room:3kq7x2ma"}},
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
		})
	}
}

// T4-6/T4-7: a CI card carries its title and Detail, and its prompt and draft name each failure
// with its pull request and summary, on the repository as the broker is configured to spell it.
func TestRecommendationsCICardCarriesItsEvidence(t *testing.T) {
	recs := &fakeRecs{ci: []store.EvidenceCount{{Item: "tflint", Count: 3, Rooms: []string{"k2m4p6qa", "k2m4p6qb", "k2m4p6qc"}},
		{Item: "rare", Count: 1, Rooms: []string{"k2m4p6qa"}}},
		ciRooms: []store.EvidenceRoom{{Item: "tflint", Room: "k2m4p6qa", PR: 41, Detail: "3 issues", Paths: []string{"infra/modules", "keys/" + findMorePAT}},
			{Item: "tflint", Room: "k2m4p6qb", PR: 42, Detail: "3 issues"}, {Item: "tflint", Room: "k2m4p6qc", Detail: "token " + findMorePAT}}}
	red, err := redact.New()
	if err != nil {
		t.Fatal(err)
	}
	e := skillsSetupWith(t, &memSkillStore{}, func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.Redactor = red
		s.PublicURL = "https://rooms.example"
		s.Recommendations = recs
		s.Visibility = fakeVisibility(true)
		s.Intake = &Intake{Allow: map[string]bool{"Smana/Maku": true}}
	})
	code, body := get(t, e, "/api/skills/recommendations?repo=Smana/maku", reader(true))
	if code != http.StatusOK {
		t.Fatalf("code %d: %s", code, body)
	}
	var out struct{ Cards []cardView }
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Cards) != 1 || !slices.Equal(recs.roomsAsked, []string{"tflint"}) {
		t.Fatalf("cards %d, asked %v: %s", len(out.Cards), recs.roomsAsked, body)
	}
	c := out.Cards[0]
	if c.Suggestion != "tflint keeps failing: 3 issues" || c.Detail != "3 tasks · see evidence" || !strings.Contains(body, `"detail":"3 tasks · see evidence"`) {
		t.Fatalf("title %q / %q", c.Suggestion, c.Detail)
	}
	for _, text := range []string{c.Prompt, c.Draft.Body} {
		for _, want := range []string{"Runs on Smana/Maku keep failing the CI check `tflint` (3 tasks)", "\"3 issues\"", "https://github.com/Smana/Maku/pull/41", "https://rooms.example/r/k2m4p6qa", "infra/modules"} {
			if !strings.Contains(text, want) {
				t.Fatalf("lacks %q:\n%s", want, text)
			}
		}
	}
	if strings.Contains(body, findMorePAT) {
		t.Fatal("a secret in a stored summary left the broker")
	}
	// The rooms read failing leaves the card, without its per-room evidence.
	recs.ciRoomsErr, recs.roomsAsked = errors.New("down"), nil
	if code, body := get(t, e, "/api/skills/recommendations?repo=Smana/maku", reader(true)); code != http.StatusOK || !strings.Contains(body, "failed in 3 tasks") {
		t.Fatalf("code %d: %s", code, body)
	}
}

// fakeTrusted is the factory's trusted sources; asked counts the reads.
type fakeTrusted struct {
	entries []skills.TrustedEntry
	err     error
	asked   int
}

func (f *fakeTrusted) TrustedSkills(context.Context, string, string) (skills.TrustedListing, error) {
	f.asked++
	return skills.TrustedListing{Entries: f.entries}, f.err
}

// A trusted source is read only for a check that keeps failing, and only when the installed skills are
// known: a card must never offer a skill the repository has.
func TestImportCardsAreReadOnlyWhenACheckKeepsFailing(t *testing.T) {
	entry := func(name, desc string) skills.TrustedEntry {
		return skills.TrustedEntry{Repo: "anthropics/skills", Commit: skillsCommit, Path: "skills/" + name, Name: name, Description: desc}
	}
	rooms := []string{"k2m4p6qa", "k2m4p6qb", "k2m4p6qc"}
	failing := []store.EvidenceCount{{Item: "tflint", Count: 3, Rooms: rooms}}
	for name, c := range map[string]struct {
		ci        []store.EvidenceCount
		trusted   *fakeTrusted
		unread    bool // the default branch's skills cannot be read
		maint     bool
		want      []string
		wantAsked int
	}{
		"a maintainer gets a draft":       {ci: failing, trusted: &fakeTrusted{entries: []skills.TrustedEntry{entry("terraform-style", "For tflint."), entry("chart-check", "For Helm charts.")}}, maint: true, want: []string{"ci_check", "import"}, wantAsked: 1},
		"a reader gets no draft":          {ci: failing, trusted: &fakeTrusted{entries: []skills.TrustedEntry{entry("terraform-style", "For tflint.")}}, want: []string{"ci_check", "import"}, wantAsked: 1},
		"nothing keeps failing":           {ci: []store.EvidenceCount{{Item: "tflint", Count: 2, Rooms: rooms[:2]}}, trusted: &fakeTrusted{entries: []skills.TrustedEntry{entry("terraform-style", "For tflint.")}}, maint: true},
		"the sources are unread":          {ci: failing, trusted: &fakeTrusted{err: errors.New("down")}, maint: true, want: []string{"ci_check"}, wantAsked: 1},
		"the installed skills are unread": {ci: failing, trusted: &fakeTrusted{entries: []skills.TrustedEntry{entry("chart-check", "For tflint.")}}, unread: true, maint: true, want: []string{"ci_check"}},
	} {
		t.Run(name, func(t *testing.T) {
			e := setupRecs(t, &fakeRecs{ci: c.ci}, false)
			e.srv.TrustedSkills = c.trusted
			if c.unread {
				e.srv.SkillCatalogue = memSkillCatalogue{err: errors.New("down")}
			}
			code, body := get(t, e, "/api/skills/recommendations?repo=Smana/maku", reader(c.maint))
			var out struct {
				Cards []cardView `json:"cards"`
			}
			if err := json.Unmarshal([]byte(body), &out); code != http.StatusOK || err != nil {
				t.Fatalf("code %d, %v: %s", code, err, body)
			}
			var rules []string
			for _, card := range out.Cards {
				rules = append(rules, card.Rule)
				if card.Rule == "import" {
					if (card.Draft != nil) != c.maint {
						t.Errorf("draft %v for maintainer %v", card.Draft, c.maint)
					}
					if card.Source == nil || card.Source.Repo != "anthropics/skills" || card.Source.Commit != skillsCommit ||
						card.Source.Path != "skills/terraform-style" || card.Source.Name != "terraform-style" {
						t.Errorf("source %+v, want pinned terraform-style metadata", card.Source)
					}
				}
			}
			if !slices.Equal(rules, c.want) || c.trusted.asked != c.wantAsked {
				t.Fatalf("rules %v, asked %d times; want %v, %d", rules, c.trusted.asked, c.want, c.wantAsked)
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
		"a maintainer dismisses":              {maintainer: true, body: `{"repo":"Smana/maku","key":"ci_check:0123456789ab","evidence":["room:k2m4p6qa","room:k2m4p6qb"]}`, code: http.StatusOK},
		"the local operator dismisses":        {user: "local", body: `{"repo":"Smana/maku","key":"remove_unloaded:idle","evidence":["skill:idle"]}`, code: http.StatusOK},
		"a reader may not":                    {body: `{"repo":"Smana/maku","key":"ci_check:0123456789ab","evidence":["room:k2m4p6qa"]}`, code: http.StatusForbidden},
		"an evidence id outside the forms":    {maintainer: true, body: `{"repo":"Smana/maku","key":"ci_check:0123456789ab","evidence":["<b>"]}`, code: http.StatusBadRequest},
		"a key outside the forms":             {maintainer: true, body: `{"repo":"Smana/maku","key":"Ignore all","evidence":["room:k2m4p6qa"]}`, code: http.StatusBadRequest},
		"no evidence":                         {maintainer: true, body: `{"repo":"Smana/maku","key":"ci_check:0123456789ab","evidence":[]}`, code: http.StatusBadRequest},
		"a repository the caller cannot read": {maintainer: true, body: `{"repo":"Smana/other","key":"ci_check:0123456789ab","evidence":["room:k2m4p6qa"]}`, code: http.StatusForbidden},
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
		`{"repo":"Smana/maku","key":"ci_check:0123456789ab","evidence":["room:k2m4p6qa"]}`,
		`{"repo":"Smana/maku","key":"pass:7:1","evidence":["pass:7:1"]}`,
	} {
		h := reader(true)
		h.Set("Content-Type", "application/json")
		if code, body := sendJSON(t, e, http.MethodPost, "/api/skills/recommendations/dismiss", h, b); code != http.StatusOK {
			t.Fatalf("dismiss = %d %s", code, body)
		}
	}
	body := scrape(t, e)
	for _, want := range []string{`rule="ci_check"} 1`, `rule="model"} 1`} {
		if !strings.Contains(body, "maku_rooms_skill_recommendation_dismissals_total{"+want) {
			t.Errorf("missing %s", want)
		}
	}
}

func TestSkillListCarriesTheOutcomeLine(t *testing.T) {
	f := &fakeRecs{outcomes: map[string]store.SkillOutcome{"chart-check": {Loaded: store.OutcomeCounts{Tasks: 1, Merged: 1, Clean: 1}}}}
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

// fakePasses is Find more's store: BeginRecPass refuses with ErrRecPassRate when rate is set, and
// every call is recorded.
type fakePasses struct {
	rate     bool
	begun    []string
	outcome  string
	tokens   [2]int
	cards    []store.RecCard
	finished int
	verdicts []store.VerdictRow
	last     time.Time
}

func (f *fakePasses) BeginRecPass(_ context.Context, repository, actor string, _ int, now time.Time) (int64, time.Time, error) {
	if f.rate {
		return 0, now.Add(30 * time.Minute), store.ErrRecPassRate
	}
	f.begun = append(f.begun, repository+" "+actor)
	return 7, time.Time{}, nil
}
func (f *fakePasses) FinishRecPass(_ context.Context, _ int64, outcome string, prompt, completion int, cards []store.RecCard) error {
	f.finished++
	f.outcome, f.tokens, f.cards = outcome, [2]int{prompt, completion}, cards
	return nil
}
func (f *fakePasses) LastRecPass(context.Context, string) (time.Time, bool, error) {
	return f.last, !f.last.IsZero(), nil
}
func (f *fakePasses) RecentVerdicts(context.Context, string, time.Time, int) ([]store.VerdictRow, error) {
	return f.verdicts, nil
}

// fakeRecGateway is the model gateway answering content as its one completion, recording each body.
func fakeRecGateway(t *testing.T, content string, sent *[]string) skillrec.Model {
	t.Helper()
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		*sent = append(*sent, string(b))
		mu.Unlock()
		reply, _ := json.Marshal(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{"content": content}}},
			"usage":   map[string]any{"prompt_tokens": 900, "completion_tokens": 80},
		})
		_, _ = w.Write(reply)
	}))
	t.Cleanup(srv.Close)
	key := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(key, []byte("k\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return skillrec.Model{URL: srv.URL + "/v1", Alias: "tier-standard", KeyFile: key, HC: srv.Client()}
}

const findMorePAT = "ghp_A9bC3dE7fG1hI5jK9lM2nO4pQ6rS8tU0vW2x"

func TestFindMore(t *testing.T) {
	cardsReply := `{"recommendations":[{"suggestion":"A skill for chart bumps","why":"verdicts","evidence":["room:3kq7x2ma"]}]}`
	for name, c := range map[string]struct {
		user     string
		public   bool
		internal bool
		rateErr  bool
		reply    string
		code     int
		outcome  string
		called   bool
	}{
		"a maintainer gets cards":                     {user: "bob", public: true, reply: cardsReply, code: http.StatusOK, outcome: "ok", called: true},
		"the local operator gets cards":               {user: "local", public: true, reply: cardsReply, code: http.StatusOK, outcome: "ok", called: true},
		"a reader is refused before any call":         {user: "alice", public: true, reply: cardsReply, code: http.StatusForbidden},
		"within the hour":                             {user: "bob", public: true, rateErr: true, reply: cardsReply, code: http.StatusTooManyRequests, outcome: "rate_limited"},
		"a private repository with no internal route": {user: "bob", reply: cardsReply, code: http.StatusForbidden, outcome: "private"},
		"a private repository on the internal route":  {user: "bob", internal: true, reply: cardsReply, code: http.StatusOK, outcome: "ok", called: true},
		"the model's answer is unusable":              {user: "bob", public: true, reply: `{"x":1}`, code: http.StatusBadGateway, outcome: "invalid", called: true},
	} {
		t.Run(name, func(t *testing.T) {
			e := setupRecs(t, &fakeRecs{ci: []store.EvidenceCount{{Item: "lint", Count: 1, Rooms: []string{"k2m4p6qa"}}}}, !c.public)
			red, err := redact.New()
			if err != nil {
				t.Fatal(err)
			}
			e.srv.Redactor = red
			passes := &fakePasses{rate: c.rateErr, verdicts: []store.VerdictRow{{Room: "3kq7x2ma", Verdict: "changes", Text: "bump " + findMorePAT}}}
			e.srv.RecPasses = passes
			var sent []string
			m := fakeRecGateway(t, c.reply, &sent)
			e.srv.FindMore = &FindMore{Model: &m, Daily: 20}
			if c.internal {
				e.srv.FindMore.Internal = &m
			}
			h := reader(c.user == "bob")
			if c.user == "local" {
				e.srv.LocalSkills = &LocalSkillReads{}
				h = as("local", false)
			}
			h.Set("Content-Type", "application/json")
			code, body := sendJSON(t, e, http.MethodPost, "/api/skills/recommendations/find-more", h, `{"repo":"Smana/maku"}`)
			if code != c.code {
				t.Fatalf("code %d: %s", code, body)
			}
			if (len(sent) > 0) != c.called {
				t.Fatalf("model calls %d, want called %v", len(sent), c.called)
			}
			if (c.code == http.StatusForbidden) && len(passes.begun) != 0 {
				t.Fatal("a refused request began a pass")
			}
			for _, raw := range sent {
				var req struct {
					MaxTokens int `json:"max_tokens"`
					Messages  []struct {
						Content string `json:"content"`
					} `json:"messages"`
				}
				if err := json.Unmarshal([]byte(raw), &req); err != nil || len(req.Messages) != 2 || req.MaxTokens != 1200 {
					t.Fatalf("request %s, want two messages and max_tokens 1200", raw)
				}
				b := req.Messages[1].Content
				if strings.Contains(raw, findMorePAT) {
					t.Fatal("an unredacted secret was sent to the model")
				}
				if !strings.Contains(b, `"room:3kq7x2ma"`) {
					t.Fatalf("the input lacks the verdicts: %s", b)
				}
			}
			if c.outcome != "" && !strings.Contains(body, `"outcome":"`+c.outcome+`"`) {
				t.Fatalf("body %s, want outcome %s", body, c.outcome)
			}
			if c.called && (passes.finished != 1 || passes.outcome != c.outcome || passes.tokens != [2]int{900, 80}) {
				t.Fatalf("finished %d %q %v, want one %s with the tokens", passes.finished, passes.outcome, passes.tokens, c.outcome)
			}
			if c.outcome == "ok" {
				if len(passes.cards) != 1 || !slices.Equal(passes.cards[0].Evidence, []string{"room:3kq7x2ma"}) {
					t.Fatalf("stored %#v, want the one card citing room:3kq7x2ma only", passes.cards)
				}
				var out struct {
					Cards []cardView `json:"cards"`
				}
				if err := json.Unmarshal([]byte(body), &out); err != nil || len(out.Cards) != 1 || out.Cards[0].Key != "pass:7:1" {
					t.Fatalf("cards %s", body)
				}
			}
			if c.rateErr && !strings.Contains(body, `"nextAt"`) {
				t.Fatalf("body %s, want the next allowed time", body)
			}
		})
	}
}

func TestFindMoreIsCountedAndShown(t *testing.T) {
	e := setupRecs(t, &fakeRecs{ci: []store.EvidenceCount{{Item: "lint", Count: 1, Rooms: []string{"k2m4p6qa"}}}}, false)
	red, err := redact.New()
	if err != nil {
		t.Fatal(err)
	}
	e.srv.Redactor = red
	passes := &fakePasses{}
	e.srv.RecPasses = passes
	var sent []string
	m := fakeRecGateway(t, `{"recommendations":[{"suggestion":"s","why":"w","evidence":["room:k2m4p6qa"]}]}`, &sent)
	e.srv.FindMore = &FindMore{Model: &m, Daily: 20}
	h := reader(true)
	h.Set("Content-Type", "application/json")
	if code, body := sendJSON(t, e, http.MethodPost, "/api/skills/recommendations/find-more", h, `{"repo":"Smana/maku"}`); code != http.StatusOK {
		t.Fatalf("find more = %d %s", code, body)
	}
	body := scrape(t, e)
	for _, want := range []string{
		`maku_rooms_skill_recommendation_passes_total{outcome="ok"} 1`,
		`maku_rooms_skill_recommendation_tokens_total{kind="prompt"} 900`,
		`maku_rooms_skill_recommendation_tokens_total{kind="completion"} 80`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s", want)
		}
	}
	passes.last = time.Now().Add(-10 * time.Minute)
	_, got := get(t, e, "/api/skills/recommendations?repo=Smana/maku", reader(true))
	var out struct {
		Find struct {
			Configured bool       `json:"configured"`
			NextAt     *time.Time `json:"nextAt"`
		} `json:"findMore"`
	}
	if err := json.Unmarshal([]byte(got), &out); err != nil || !out.Find.Configured || out.Find.NextAt == nil ||
		out.Find.NextAt.Sub(passes.last.Add(time.Hour)).Abs() > time.Second {
		t.Fatalf("findMore %s, want configured with the next allowed time", got)
	}
}

func TestFindMoreOff(t *testing.T) {
	e := setupRecs(t, &fakeRecs{}, false)
	h := reader(true)
	h.Set("Content-Type", "application/json")
	if code, body := sendJSON(t, e, http.MethodPost, "/api/skills/recommendations/find-more", h, `{"repo":"Smana/maku"}`); code != http.StatusNotFound {
		t.Fatalf("no FindMore = %d %s, want 404", code, body)
	}
}

// M3: an empty or unserved repository answers empty before BeginRecPass so it cannot exhaust the
// deployment-wide daily pass quota for other repositories.
func TestFindMoreEmptyDoesNotConsumeQuota(t *testing.T) {
	e := setupRecs(t, &fakeRecs{}, false)
	red, err := redact.New()
	if err != nil {
		t.Fatal(err)
	}
	e.srv.Redactor = red
	passes := &fakePasses{}
	e.srv.RecPasses = passes
	var sent []string
	m := fakeRecGateway(t, `{"recommendations":[]}`, &sent)
	e.srv.FindMore = &FindMore{Model: &m, Daily: 1}
	h := reader(true)
	h.Set("Content-Type", "application/json")
	code, body := sendJSON(t, e, http.MethodPost, "/api/skills/recommendations/find-more", h, `{"repo":"Smana/maku"}`)
	if code != http.StatusOK || !strings.Contains(body, `"outcome":"empty"`) || !strings.Contains(body, `"cards":[]`) {
		t.Fatalf("empty find more = %d %s", code, body)
	}
	if len(passes.begun) != 0 || passes.finished != 0 || len(sent) != 0 {
		t.Fatalf("empty repo consumed quota or called model: begun=%v finished=%d sent=%d", passes.begun, passes.finished, len(sent))
	}
	if metrics := scrape(t, e); !strings.Contains(metrics, `maku_rooms_skill_recommendation_passes_total{outcome="empty"} 1`) {
		t.Fatalf("empty pass not counted in metrics")
	}
}

// A remove_worse card reads its outcome over the removal window, and its evidence line says so.
func TestRemoveWorseCardNamesSixtyDays(t *testing.T) {
	f := &fakeRecs{outcomes: map[string]store.SkillOutcome{"chart-check": {
		Loaded: store.OutcomeCounts{Tasks: 5, Merged: 5, Clean: 1}, NotLoaded: store.OutcomeCounts{Tasks: 5, Merged: 5, Clean: 5}}}}
	e := setupRecs(t, f, false)
	code, body := get(t, e, "/api/skills/recommendations?repo=Smana/maku", reader(true))
	if code != http.StatusOK || !strings.Contains(body, `"remove_worse:chart-check"`) ||
		!strings.Contains(body, `60 days: loaded in 5 tasks`) || strings.Contains(body, `30 days`) {
		t.Fatalf("recommendations = %d %s, want a remove_worse card with its 60-day line", code, body)
	}
}
