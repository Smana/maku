// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/skillrequest"
	"github.com/Smana/maku/internal/fanout"
)

// webSkillRequests are web/src/skill-request.ts skillRequestIssue's exact output, produced by the TS
// function (a request without lessons, and one codifying L-3 and L-7). Regenerate them when it changes.
var webSkillRequests = []struct{ title, body string }{
	{"skills: How to change a Helm chart safely",
		"skill: generate How to change a Helm chart safely\n\n## Goal\n\n> How to change a Helm chart safely\n\n## Requirements\n\n- Add one directory, `.agents/skills/<name>/`, whose `SKILL.md` frontmatter sets `name`, `description` and `maku-roles`.\n- The pull request body has four sections: Request, Lessons used, Already documented, Should load / should not load.\n\n## Scope\n\nTouches: `.agents/skills/<name>/` only.\n\n## Acceptance check\n\n- `.agents/skills/<name>/SKILL.md` exists.\n- Its frontmatter parses.\n- Nothing outside `.agents/skills/` changes."},
	{"skills: How to change a Helm chart safely",
		"skill: generate How to change a Helm chart safely\nlessons: L-3 L-7\n\n## Goal\n\n> How to change a Helm chart safely\n\n## Requirements\n\n- Add one directory, `.agents/skills/<name>/`, whose `SKILL.md` frontmatter sets `name`, `description` and `maku-roles`.\n- The pull request body has four sections: Request, Lessons used, Already documented, Should load / should not load.\n- Codify the lessons L-3, L-7.\n\n## Scope\n\nTouches: `.agents/skills/<name>/` only.\n\n## Acceptance check\n\n- `.agents/skills/<name>/SKILL.md` exists.\n- Its frontmatter parses.\n- Nothing outside `.agents/skills/` changes."},
}

// Skills design D15, D36, final review C1: the web's skill request goes through the real draft
// hand-off (create, check, start) ready at once, with no floor question, and the filed issue still
// opens with the grammar lines skillrequest.Parse reads.
func TestTheWebSkillRequestFilesThroughTheDraftHandoff(t *testing.T) {
	for i, sr := range webSkillRequests {
		t.Run(sr.title+string(rune('0'+i)), func(t *testing.T) {
			st := newMemHandoffStore()
			starter := &fakeIssueStarter{}
			w := world(nil)
			w.set(func() { w.writes = map[string][]string{"smana/ai-native-ref": {"dev"}} })
			e := setup(t, mcpOn, actorOn(&actLog{}), withCatalogue(carefulCatalogue{}), withHandoffs(st), w.option(),
				func(s *Server, _ *fanout.Hub, _ *hubView) {
					s.StartDefault = true
					s.IssueStarter = starter
					s.HandoffStarts = &fakeHandoffStarts{}
				})
			post := func(path string, body any) *httptest.ResponseRecorder {
				b, _ := json.Marshal(body)
				req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(string(b)))
				req.Header = header("dev").Clone()
				rec := httptest.NewRecorder()
				e.srv.Routes().ServeHTTP(rec, req)
				return rec
			}
			// The web's exact calls: fileSkillRequest in web/src/skill-request.ts.
			cRec := post("/api/handoffs", map[string]any{"repository": "smana/ai-native-ref",
				"issues": []map[string]any{{"title": sr.title, "body": sr.body, "outcome": "change"}}})
			var created handoffCreateResponse
			if err := json.Unmarshal(cRec.Body.Bytes(), &created); cRec.Code != http.StatusOK || err != nil || !created.Ready || created.ID == "" {
				t.Fatalf("create = %d %s, want ready", cRec.Code, cRec.Body.String())
			}
			chRec := post("/api/handoffs/"+created.ID+"/check", map[string]any{})
			var checked handoffCheckResponse
			if err := json.Unmarshal(chRec.Body.Bytes(), &checked); chRec.Code != http.StatusOK || err != nil || !checked.CanStart {
				t.Fatalf("check = %d %s, want canStart", chRec.Code, chRec.Body.String())
			}
			stRec := post("/api/handoffs/"+created.ID+"/start", map[string]any{"hash": checked.Hash})
			if stRec.Code != http.StatusCreated || len(starter.reqs) != 1 {
				t.Fatalf("start = %d %s, filed %d", stRec.Code, stRec.Body.String(), len(starter.reqs))
			}
			filed := starter.reqs[0].Body
			if strings.Contains(filed, "NEEDS CLARIFICATION") {
				t.Fatalf("filed with a marker:\n%s", filed)
			}
			req, isRequest, err := skillrequest.Parse(filed)
			if err != nil || !isRequest || req.Kind != skillrequest.Generate || req.Sentence != "How to change a Helm chart safely" {
				t.Fatalf("Parse(filed) = %+v %v %v:\n%s", req, isRequest, err, filed)
			}
		})
	}
}

// Final review C1, the MCP and CLI path: a skill request drafted without a Scope section gets the
// floor's scope question, and accepting the recommendation never moves the grammar lines off the top
// of the body, so the filed issue is still a skill request.
func TestAnAcceptedScopeAnswerKeepsTheSkillRequestFirst(t *testing.T) {
	st := newMemHandoffStore()
	starter := &fakeIssueStarter{}
	w := world(nil)
	w.set(func() { w.writes = map[string][]string{"smana/ai-native-ref": {"dev"}} })
	e := setup(t, mcpOn, actorOn(&actLog{}), withCatalogue(carefulCatalogue{}), withHandoffs(st), w.option(),
		func(s *Server, _ *fanout.Hub, _ *hubView) {
			s.StartDefault = true
			s.IssueStarter = starter
			s.HandoffStarts = &fakeHandoffStarts{}
		})
	unscoped := strings.Replace(webSkillRequests[1].body, "## Scope\n\nTouches: `.agents/skills/<name>/` only.\n\n", "", 1)
	res := call(t, e, viaRoomctl("dev"), "handoff", map[string]any{"repository": "smana/ai-native-ref",
		"issues": []map[string]any{{"title": webSkillRequests[1].title, "body": unscoped}}})
	var first handoffResult
	if err := json.Unmarshal(res.structured, &first); res.isError || err != nil || first.Ready || first.Question == nil {
		t.Fatalf("want the floor's scope question, got %s", res.text)
	}
	acc := call(t, e, viaRoomctl("dev"), "handoff", map[string]any{"id": first.ID, "acceptRest": true})
	var done handoffResult
	if err := json.Unmarshal(acc.structured, &done); acc.isError || err != nil || !done.Ready {
		t.Fatalf("acceptRest: %s", acc.text)
	}
	b, _ := json.Marshal(map[string]any{})
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/handoffs/"+done.ID+"/start", strings.NewReader(string(b)))
	req.Header = header("dev").Clone()
	rec := httptest.NewRecorder()
	e.srv.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated || len(starter.reqs) != 1 {
		t.Fatalf("start = %d %s", rec.Code, rec.Body.String())
	}
	filed := starter.reqs[0].Body
	r, isRequest, err := skillrequest.Parse(filed)
	if err != nil || !isRequest || len(r.Lessons) != 2 || !strings.HasPrefix(strings.TrimSpace(filed), "skill: generate ") {
		t.Fatalf("Parse(filed) = %+v %v %v:\n%s", r, isRequest, err, filed)
	}
}

// Final review C2: under local sign-in the draft hand-off refuses before any check answers
// canStartWhy. These are the shapes web/src/skill-request.ts falls back to GitHub on: 403
// {"error":"not_linked"} for a viewer with no GitHub link, 503 {"error":"repository_unverified"}
// when access is not wired.
func TestTheSkillRequestRefusalsTheWebFallsBackOn(t *testing.T) {
	for name, c := range map[string]struct {
		viewer string
		unwire bool
		status int
		code   string
	}{
		"no GitHub link": {viewer: "unlinked", status: http.StatusForbidden, code: "not_linked"},
		"access unwired": {viewer: "dev", unwire: true, status: http.StatusServiceUnavailable, code: "repository_unverified"},
	} {
		t.Run(name, func(t *testing.T) {
			w := world(nil, "unlinked")
			w.set(func() { w.writes = map[string][]string{"smana/ai-native-ref": {"dev", "unlinked"}} })
			e := setup(t, mcpOn, actorOn(&actLog{}), withCatalogue(carefulCatalogue{}), withHandoffs(newMemHandoffStore()), w.option(),
				func(s *Server, _ *fanout.Hub, _ *hubView) {
					s.StartDefault = true
					if c.unwire {
						s.Access = nil
					}
				})
			b, _ := json.Marshal(map[string]any{"repository": "smana/ai-native-ref",
				"issues": []map[string]any{{"title": webSkillRequests[0].title, "body": webSkillRequests[0].body, "outcome": "change"}}})
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/handoffs", strings.NewReader(string(b)))
			req.Header = header(c.viewer).Clone()
			rec := httptest.NewRecorder()
			e.srv.Routes().ServeHTTP(rec, req)
			var got struct {
				Error string `json:"error"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != c.status || got.Error != c.code {
				t.Fatalf("create = %d %s, want %d error %q", rec.Code, rec.Body.String(), c.status, c.code)
			}
		})
	}
}
