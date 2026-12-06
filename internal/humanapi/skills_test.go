// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/runrequest"
	"github.com/Smana/maku/internal/skills"
	"github.com/Smana/maku/internal/store"
)

type memSkillStore struct {
	mu      sync.Mutex
	stops   map[string]store.SkillStop
	history []store.SkillStopHistoryEntry
	usage   map[string]store.SkillUsage
	runs    []store.SkillLoadRun
	room    []store.RoomSkillRun
	limit   int   // the last SkillLoadRuns limit
	err     error // StoppedSkills fails with it when set
}

func (m *memSkillStore) ActOnSkill(_ context.Context, a store.SkillStopAction) (store.SkillStop, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur := m.stops[a.Name]
	if a.Action == "stop" && strings.TrimSpace(a.Reason) == "" {
		return store.SkillStop{}, store.ErrSkillReasonRequired
	}
	if (a.Action == "stop" && cur.State == "stopped") || (a.Action == "resume" && cur.State != "stopped") {
		return store.SkillStop{}, store.ErrSkillBadTransition
	}
	st := store.SkillStop{Repository: strings.ToLower(a.Repository), Name: a.Name, State: map[string]string{"stop": "stopped", "resume": "active"}[a.Action], By: a.Actor, Reason: a.Reason, UpdatedAt: time.Unix(1, 0)}
	m.stops[a.Name] = st
	m.history = append([]store.SkillStopHistoryEntry{{Action: a.Action, Actor: a.Actor, Reason: a.Reason}}, m.history...)
	return st, nil
}

func (m *memSkillStore) StoppedSkills(context.Context, string) (map[string]store.SkillStop, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	out := map[string]store.SkillStop{}
	for k, v := range m.stops {
		if v.State == "stopped" {
			out[k] = v
		}
	}
	return out, nil
}

func (m *memSkillStore) SkillStopHistory(context.Context, string, string) ([]store.SkillStopHistoryEntry, error) {
	return m.history, nil
}
func (m *memSkillStore) SkillUsage(context.Context, string) (map[string]store.SkillUsage, error) {
	return m.usage, nil
}
func (m *memSkillStore) SkillLoadRuns(_ context.Context, _, _ string, limit int) ([]store.SkillLoadRun, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.limit = limit
	return m.runs, nil
}
func (m *memSkillStore) RoomSkills(context.Context, string) ([]store.RoomSkillRun, error) {
	return m.room, nil
}

const skillsCommit = "0123456789abcdef0123456789abcdef01234567"

// memSkillCatalogue answers as the factory does: a name not on the default branch is a 404.
type memSkillCatalogue struct {
	list skills.Listing
	err  error // every read fails with it when set
}

func (m memSkillCatalogue) Skills(context.Context, string, string) (skills.Listing, error) {
	return m.list, m.err
}

func (m memSkillCatalogue) Skill(_ context.Context, _, _, name string) (skills.ListedSkill, error) {
	if m.err != nil {
		return skills.ListedSkill{}, m.err
	}
	for _, e := range m.list.Skills {
		if e.Name == name {
			return skills.ListedSkill{Commit: m.list.Commit, Skill: e, Text: "---\nname: chart-check\n---\nRun task chart:check."}, nil
		}
	}
	return skills.ListedSkill{}, runrequest.ErrRefused{Status: http.StatusNotFound, Reason: "not_found"}
}

func skillsSetup(t *testing.T, st *memSkillStore) env { return skillsSetupWith(t, st) }

func skillsSetupWith(t *testing.T, st *memSkillStore, opts ...option) env {
	t.Helper()
	old := time.Now().Add(-30 * 24 * time.Hour) // the principal's expiry is the real clock's, so s.Now stays real
	return setup(t, append(opts, func(s *Server, _ *fanout.Hub, _ *hubView) {
		w := world(map[string][]string{"Smana/maku": {"alice", "bob"}})
		w.writes = map[string][]string{"Smana/maku": {"bob"}}
		w.unlinked["carol"] = true
		w.gate(s)
		s.UI = fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!doctype html><html>rooms</html>")}}
		if st == nil {
			return
		}
		if st.stops == nil {
			st.stops = map[string]store.SkillStop{}
		}
		if st.usage == nil {
			st.usage = map[string]store.SkillUsage{
				"idle":  {Name: "idle", Offered: 25, FirstOffered: &old},
				"leaky": {Name: "leaky", LastRefusal: skills.RefusedSecret},
			}
		}
		s.Skills = st
		s.SkillCatalogue = memSkillCatalogue{list: skills.Listing{Commit: skillsCommit, Skills: []skills.Listed{
			{Name: "chart-check", Description: "Check charts.", Roles: []string{"implementer"}, SkillMDSize: 120, Files: []skills.File{}},
			{Name: "idle", Description: "Never used.", Roles: []string{"tester"}, SkillMDSize: 80, Files: []skills.File{}},
			{Name: "big", Description: "Too large.", Roles: []string{"implementer"}, Refusal: skills.RefusedSkillMD, Files: []skills.File{}},
			{Name: "leaky", Description: "Holds a key.", Roles: []string{"implementer"}, SkillMDSize: 60, Files: []skills.File{}},
		}}}
	})...)
}

type skillRow struct {
	Name            string `json:"name"`
	State           string `json:"state"`
	Refusal         string `json:"refusal"`
	Offered         int    `json:"offered"`
	NeverLoaded     bool   `json:"neverLoaded"`
	OnDefaultBranch bool   `json:"onDefaultBranch"`
}

func TestSkillsListJoinsGitAndBookkeeping(t *testing.T) {
	st := &memSkillStore{stops: map[string]store.SkillStop{"gone": {Name: "gone", State: "stopped", By: "bob", Reason: "removed"}}}
	e := skillsSetup(t, st)
	code, body := get(t, e, "/api/skills?repo=Smana/maku", as("alice", false))
	if code != http.StatusOK {
		t.Fatalf("list = %d %s", code, body)
	}
	var got struct {
		Enabled bool `json:"enabled"`
		Viewer  struct {
			CanStop bool `json:"canStop"`
		} `json:"viewer"`
		Skills []skillRow `json:"skills"`
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if !got.Enabled || got.Viewer.CanStop || len(got.Skills) != 5 {
		t.Fatalf("list = %+v, want enabled, a reader cannot stop, five skills", got)
	}
	rows := map[string]skillRow{}
	for _, s := range got.Skills {
		rows[s.Name] = s
	}
	if rows["chart-check"].State != "offered" || rows["big"].State != "refused" || !rows["chart-check"].OnDefaultBranch {
		t.Fatalf("rows = %+v", rows)
	}
	if r := rows["idle"]; !r.NeverLoaded || r.Offered != 25 {
		t.Fatalf("idle = %+v, want neverLoaded and 25 offers", r)
	}
	if r := rows["leaky"]; r.State != "refused" || r.Refusal != skills.RefusedSecret {
		t.Fatalf("leaky = %+v, want refused secret_found from the broker's last pin", r)
	}
	if r := rows["gone"]; r.State != "stopped" || r.OnDefaultBranch {
		t.Fatalf("gone = %+v, want a stopped name off the default branch, listed", r)
	}
	if strings.Contains(body, "outcome") || strings.Contains(body, "cost") {
		t.Fatal("the list carries an outcome or a cost (D13)")
	}
}

func TestSkillStopNeedsWriteAndReason(t *testing.T) {
	st := &memSkillStore{}
	e := skillsSetup(t, st)
	path := "/api/skills/Smana/maku/chart-check/actions"
	cases := []struct {
		name     string
		user     string
		body     map[string]any
		wantCode int
		wantErr  string
	}{
		{"a reader cannot stop", "alice", map[string]any{"action": "stop", "reason": "r"}, http.StatusForbidden, "You need write access to this repository to stop or resume its skills."},
		{"an admin without write cannot stop", "alice+admin", map[string]any{"action": "stop", "reason": "r"}, http.StatusForbidden, "You need write access to this repository to stop or resume its skills."},
		{"a stop needs a reason", "bob", map[string]any{"action": "stop"}, http.StatusBadRequest, "Give a reason for stopping the skill; it is shown to everyone who sees it stopped."},
		{"an unknown action is refused", "bob", map[string]any{"action": "delete"}, http.StatusBadRequest, "Choose stop or resume as the skill action."},
		{"a reason over 500 bytes is refused before the store", "bob", map[string]any{"action": "stop", "reason": strings.Repeat("x", 501)}, http.StatusBadRequest, "Keep the reason to 500 bytes or fewer."},
		{"a writer stops with a reason", "bob", map[string]any{"action": "stop", "reason": "Runs the wrong target."}, http.StatusOK, ""},
		{"a second stop conflicts", "bob", map[string]any{"action": "stop", "reason": "again"}, http.StatusConflict, "The skill chart-check is already stopped; reload the page to see its state."},
		{"a writer resumes", "bob", map[string]any{"action": "resume"}, http.StatusOK, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			user, admin := strings.CutSuffix(tc.user, "+admin")
			code, body := sendJSON(t, e, http.MethodPost, path, as(user, admin), tc.body)
			if code != tc.wantCode {
				t.Fatalf("code = %d %s, want %d", code, body, tc.wantCode)
			}
			if tc.wantErr != "" {
				var out lessonError
				if json.Unmarshal([]byte(body), &out) != nil || out.Message != tc.wantErr {
					t.Fatalf("message = %s, want %q", body, tc.wantErr)
				}
			}
		})
	}
	if len(st.history) != 2 || st.history[1].Actor == "" {
		t.Fatalf("history = %+v, want the stop then the resume, with an actor", st.history)
	}
}

func TestSkillStopRefusesASponsoredPrincipal(t *testing.T) {
	st := &memSkillStore{}
	e := skillsSetupWith(t, st, withSponsored(sponsoredP))
	code, body := sendJSON(t, e, http.MethodPost, "/api/skills/Smana/maku/chart-check/actions", bearer("slack-app"), map[string]any{"action": "stop", "reason": "r"})
	if code != http.StatusUnauthorized || len(st.history) != 0 { // refused at the principal, before the standing check
		t.Fatalf("sponsored stop = %d %s, history %+v; want 401 and no write", code, body, st.history)
	}
}

func TestSkillReasonIsOneLine(t *testing.T) {
	st := &memSkillStore{}
	e := skillsSetup(t, st)
	path := "/api/skills/Smana/maku/chart-check/actions"
	if code, body := sendJSON(t, e, http.MethodPost, path, as("bob", false), map[string]any{"action": "stop", "reason": "wrong\n  target\r\n\there"}); code != http.StatusOK {
		t.Fatalf("stop = %d %s", code, body)
	}
	if code, body := sendJSON(t, e, http.MethodPost, path, as("bob", false), map[string]any{"action": "resume", "reason": "fixed\nnow"}); code != http.StatusOK {
		t.Fatalf("resume = %d %s", code, body)
	}
	if len(st.history) != 2 || st.history[1].Reason != "wrong target here" || st.history[0].Reason != "fixed now" {
		t.Fatalf("history = %+v, want one-line reasons", st.history)
	}
}

func TestSkillStopUnknownSkillAndDisabled(t *testing.T) {
	e := skillsSetup(t, &memSkillStore{})
	code, body := sendJSON(t, e, http.MethodPost, "/api/skills/Smana/maku/nope/actions", as("bob", false), map[string]any{"action": "stop", "reason": "r"})
	if code != http.StatusOK {
		// A stop is keyed by name (spec: it also holds if the skill is removed and re-added),
		// so a name absent from the default branch may still be stopped.
		t.Fatalf("stop of an absent name = %d %s, want 200", code, body)
	}
	off := skillsSetup(t, nil)
	code, body = get(t, off, "/api/skills?repo=Smana/maku", as("alice", false))
	if code != http.StatusOK || !strings.Contains(body, `"enabled":false`) {
		t.Fatalf("disabled list = %d %s", code, body)
	}
	code, _ = sendJSON(t, off, http.MethodPost, "/api/skills/Smana/maku/x/actions", as("bob", false), map[string]any{"action": "stop", "reason": "r"})
	if code != http.StatusNotFound {
		t.Fatalf("disabled stop = %d, want 404", code)
	}
}

func TestSkillDetailAndRoomSkills(t *testing.T) {
	st := &memSkillStore{
		stops: map[string]store.SkillStop{
			"chart-check": {Name: "chart-check", State: "stopped", By: "bob", Reason: "wrong target"},
			"gone":        {Name: "gone", State: "stopped", By: "bob", Reason: "removed"},
		},
		history: []store.SkillStopHistoryEntry{{Action: "stop", Actor: "bob", Reason: "removed"}},
		runs:    []store.SkillLoadRun{{RunID: "aaaaaaaa", RoomID: "bbbbbbbb", Role: "implementer", Commit: "0123456"}},
		room: []store.RoomSkillRun{{RunID: "aaaaaaaa", Role: "implementer", Outcome: "pinned", Offered: []string{"chart-check"},
			Refused: map[string]string{}, Loaded: []string{"chart-check"}, StoppedAfterLoad: []string{"chart-check"}}},
	}
	e := skillsSetup(t, st)
	code, body := get(t, e, "/api/skills/Smana/maku/chart-check", as("alice", false))
	if code != http.StatusOK || !strings.Contains(body, "Run task chart:check.") || !strings.Contains(body, `"roomID":"bbbbbbbb"`) ||
		!strings.Contains(body, "/blob/"+skillsCommit+"/.agents/skills/chart-check/SKILL.md") {
		t.Fatalf("detail = %d %s", code, body)
	}
	if st.limit != maxSkillLoadRuns {
		t.Fatalf("SkillLoadRuns limit = %d, want %d", st.limit, maxSkillLoadRuns)
	}
	code, _ = get(t, e, "/api/skills/Smana/maku/not-there", as("alice", false))
	if code != http.StatusNotFound {
		t.Fatalf("absent detail = %d, want 404", code)
	}
	code, body = get(t, e, "/api/skills/Smana/maku/gone", as("alice", false))
	if code != http.StatusOK || !strings.Contains(body, `"onDefaultBranch":false`) || !strings.Contains(body, `"state":"stopped"`) ||
		strings.Contains(body, `"file"`) {
		t.Fatalf("stopped, off the branch = %d %s", code, body)
	}
	code, body = get(t, e, "/api/rooms/"+roomID+"/skills", as("alice", false))
	if code != http.StatusOK || !strings.Contains(body, `"stoppedAfterLoad":["chart-check"]`) || !strings.Contains(body, `"stopped":["chart-check","gone"]`) {
		t.Fatalf("room skills = %d %s", code, body)
	}
}

func TestSkillErrorsAreSentences(t *testing.T) {
	e := skillsSetup(t, &memSkillStore{})
	cases := []struct {
		name, method, path, user string
		body                     any
	}{
		{"a bad repository", http.MethodGet, "/api/skills?repo=nope", "bob", nil},
		{"a reader of nothing", http.MethodGet, "/api/skills?repo=Smana/maku", "carol", nil},
		{"a bad skill name", http.MethodGet, "/api/skills/Smana/maku/Bad_Name", "bob", nil},
		{"an absent skill", http.MethodGet, "/api/skills/Smana/maku/not-there", "bob", nil},
		{"a reader stops", http.MethodPost, "/api/skills/Smana/maku/chart-check/actions", "alice", map[string]any{"action": "stop", "reason": "r"}},
		{"no reason", http.MethodPost, "/api/skills/Smana/maku/chart-check/actions", "bob", map[string]any{"action": "stop"}},
		{"an unknown action", http.MethodPost, "/api/skills/Smana/maku/chart-check/actions", "bob", map[string]any{"action": "teleport"}},
		{"an unknown room", http.MethodGet, "/api/rooms/missing1/skills", "alice", nil},
		{"a bad skill name on an action", http.MethodPost, "/api/skills/Smana/maku/Bad_Name/actions", "bob", map[string]any{"action": "stop", "reason": "r"}},
		{"a reason over 500 bytes", http.MethodPost, "/api/skills/Smana/maku/chart-check/actions", "bob", map[string]any{"action": "stop", "reason": strings.Repeat("x", 501)}},
		{"a resume of a skill not stopped", http.MethodPost, "/api/skills/Smana/maku/chart-check/actions", "bob", map[string]any{"action": "resume"}},
		{"an unknown body field", http.MethodPost, "/api/skills/Smana/maku/chart-check/actions", "bob", map[string]any{"action": "stop", "why": "r"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var code int
			var body string
			if tc.method == http.MethodGet {
				code, body = get(t, e, tc.path, as(tc.user, false))
			} else {
				code, body = sendJSON(t, e, tc.method, tc.path, as(tc.user, false), tc.body)
			}
			var out lessonError
			if code < 400 || json.Unmarshal([]byte(body), &out) != nil || out.Code == "" || !strings.HasSuffix(out.Message, ".") {
				t.Fatalf("error = %d %s (want {code, message} sentence ending with '.')", code, body)
			}
		})
	}

	sentence := func(t *testing.T, code int, body string) {
		t.Helper()
		var out lessonError
		if code < 400 || json.Unmarshal([]byte(body), &out) != nil || out.Code == "" || !strings.HasSuffix(out.Message, ".") {
			t.Fatalf("error = %d %s (want {code, message} sentence ending with '.')", code, body)
		}
	}
	for _, action := range []string{"", "teleport"} { // a reader's refusal names no action
		code, body := sendJSON(t, e, http.MethodPost, "/api/skills/Smana/maku/chart-check/actions", as("alice", false), map[string]any{"action": action, "reason": "r"})
		var out lessonError
		if code != http.StatusForbidden || json.Unmarshal([]byte(body), &out) != nil || out.Message != "You need write access to this repository to stop or resume its skills." {
			t.Fatalf("a reader's action %q = %d %s", action, code, body)
		}
	}
	off := skillsSetup(t, nil)
	code, body := get(t, off, "/api/skills/Smana/maku/chart-check", as("alice", false))
	sentence(t, code, body)
	for _, ferr := range []error{runrequest.ErrForbidden, runrequest.ErrRefused{Status: http.StatusForbidden, Reason: "human_only"}} {
		refused := skillsSetup(t, &memSkillStore{})
		refused.srv.SkillCatalogue = memSkillCatalogue{err: ferr}
		for _, path := range []string{"/api/skills?repo=Smana/maku", "/api/skills/Smana/maku/chart-check"} {
			code, body = get(t, refused, path, as("bob", false))
			if code != http.StatusForbidden {
				t.Fatalf("%s refused by the factory (%v) = %d %s, want 403", path, ferr, code, body)
			}
			sentence(t, code, body)
		}
	}
	down := skillsSetup(t, &memSkillStore{err: errors.New("db down")})
	for _, path := range []string{"/api/skills?repo=Smana/maku", "/api/skills/Smana/maku/chart-check", "/api/rooms/" + roomID + "/skills"} {
		code, body = get(t, down, path, as("bob", false))
		if code != http.StatusServiceUnavailable {
			t.Fatalf("%s with the store down = %d %s, want 503", path, code, body)
		}
		sentence(t, code, body)
	}
}

func TestSkillActorBounds(t *testing.T) {
	for _, tc := range []struct {
		actor string
		want  bool
	}{
		{"", false},
		{"bob", true},
		{strings.Repeat("é", 128), true},
		{strings.Repeat("a", 129), false},
	} {
		if got := validSkillActor(tc.actor); got != tc.want {
			t.Errorf("validSkillActor(%d runes) = %v, want %v", len([]rune(tc.actor)), got, tc.want)
		}
	}
}

func TestRoomSkillsRejectsInvalidRoomIDBeforeReadOrLog(t *testing.T) {
	var logs bytes.Buffer
	e := skillsSetupWith(t, &memSkillStore{err: errors.New("should not run")}, func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.Logger = slog.New(slog.NewTextHandler(&logs, nil))
	})
	for _, bad := range []string{"NOT-AN-ID", "bad%0Aid", "bad%0Did", "short"} {
		t.Run(bad, func(t *testing.T) {
			logs.Reset()
			code, body := get(t, e, "/api/rooms/"+bad+"/skills", as("alice", false))
			var out lessonError
			if code != http.StatusNotFound || json.Unmarshal([]byte(body), &out) != nil || out.Code != "no_room" || !strings.HasSuffix(out.Message, ".") {
				t.Fatalf("invalid room %q = %d %s, want 404 no_room", bad, code, body)
			}
			if logs.Len() != 0 {
				t.Fatalf("invalid room %q logged %q, want nothing logged", bad, logs.String())
			}
		})
	}
}

func TestSkillLogRedactsPgErrorAndStripsLineBreaks(t *testing.T) {
	var logs bytes.Buffer
	st := &memSkillStore{err: &pgconn.PgError{Code: "23514", Message: "secret payload detail"}}
	e := skillsSetupWith(t, st, func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.Logger = slog.New(slog.NewTextHandler(&logs, nil))
	})
	code, _ := get(t, e, "/api/skills?repo=Smana/maku", as("bob", false))
	if code != http.StatusServiceUnavailable {
		t.Fatalf("code = %d, want 503", code)
	}
	if !strings.Contains(logs.String(), "sqlstate=23514") || strings.Contains(logs.String(), "secret payload") {
		t.Fatalf("log = %q, want sqlstate only and no PgError detail", logs.String())
	}
	if got := logSafe("a\r\nb\nc\rd"); got != "abcd" {
		t.Fatalf("logSafe = %q, want abcd", got)
	}
}
