// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/intake"
)

const featureDraftBody = "## Goal\nAdd default spec validation in internal/intake/floor.go.\n" +
	"## Requirements\n- The broker MUST accept feature headings.\n" +
	"## Scope\nTouches: internal/intake/floor.go\nLeave alone: internal/store/\n" +
	"## Checklist\n- [ ] Add feature headings\n" +
	"## Acceptance check\n- `go test ./internal/intake/...` exits 0"

func TestHandoffDraftSubmitDeterministic(t *testing.T) {
	t.Run("five-slice DAG works with zero LLM calls and nil Intake", func(t *testing.T) {
		st := newMemHandoffStore()
		w := world(nil)
		w.set(func() { w.writes = map[string][]string{"smana/ai-native-ref": {"dev"}} })
		// Intake is intentionally nil: no broker LLM planner, no Public check, no InternalModel.
		e := setup(t, mcpOn, actorOn(&actLog{}), withCatalogue(carefulCatalogue{}), withHandoffs(st), w.option(),
			func(s *Server, _ *fanout.Hub, _ *hubView) { s.StartDefault = true })

		slicesIn := make([]map[string]any, 5)
		for i := range slicesIn {
			item := map[string]any{
				"title": "intake: slice " + string(rune('1'+i)),
				"body":  featureDraftBody,
			}
			if i > 0 {
				item["dependsOn"] = []int{i}
			}
			slicesIn[i] = item
		}
		res := call(t, e, viaRoomctl("dev"), "handoff", map[string]any{
			"repository": "Smana/ai-native-ref",
			"issues":     slicesIn,
		})
		if res.isError {
			t.Fatalf("unexpected refusal: %s", res.text)
		}
		var out handoffResult
		if err := json.Unmarshal(res.structured, &out); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if !out.Ready || out.Question != nil || out.ID == "" {
			t.Fatalf("handoffResult = %+v, want ready with id", out)
		}
		if out.Budget <= 0 {
			t.Fatalf("budget = %v, want summed ceiling > 0", out.Budget)
		}
		// handoffCheck validates the stored draft with nil Intake and exposes all 5 slices under wholePlans (default true).
		checked, draft, err := e.srv.handoffCheck(t.Context(), authn.Principal{ID: "human:dev", Sub: "dev", Groups: []string{"members"}}, out.ID, "")
		if err != nil {
			t.Fatalf("handoffCheck: %v", err)
		}
		if !draft.WholePlans || len(draft.Issues) != 5 || !checked.CanStart {
			t.Fatalf("wholePlans=%v issues=%d canStart=%v why=%q", draft.WholePlans, len(draft.Issues), checked.CanStart, checked.CanStartWhy)
		}
		if !slices.Equal(draft.Issues[4].DependsOn, []int{4}) {
			t.Fatalf("issue 5 dependsOn = %v, want [4]", draft.Issues[4].DependsOn)
		}
	})

	t.Run("ApplyFloor gap resolves deterministically via answer and acceptRest without LLM", func(t *testing.T) {
		st := newMemHandoffStore()
		w := world(nil)
		w.set(func() { w.writes = map[string][]string{"smana/ai-native-ref": {"dev"}} })
		e := setup(t, mcpOn, actorOn(&actLog{}), withCatalogue(carefulCatalogue{}), withHandoffs(st), w.option(),
			func(s *Server, _ *fanout.Hub, _ *hubView) { s.StartDefault = true })

		// No file, path, or component named -> ApplyFloor adds a blocking scope gap kept by OneQuestion.
		unscopedBody := "## Goal\nMake the status line clearer.\n## Requirements\nThe status line MUST show the phase.\n## Acceptance check\nThe output MUST show the phase."
		res := call(t, e, viaRoomctl("dev"), "handoff", map[string]any{
			"repository": "smana/ai-native-ref",
			"issues":     []map[string]any{{"title": "status: make output clearer", "body": unscopedBody}},
		})
		if res.isError {
			t.Fatalf("unexpected error: %s", res.text)
		}
		var first handoffResult
		if err := json.Unmarshal(res.structured, &first); err != nil {
			t.Fatal(err)
		}
		if first.Ready || first.Question == nil {
			t.Fatalf("want floor scope gap question, got %+v", first)
		}

		// Answer deterministically (zero LLM call).
		ans := call(t, e, viaRoomctl("dev"), "handoff", map[string]any{
			"id":     first.ID,
			"answer": "Touch internal/humanapi/status.go only.",
		})
		if ans.isError {
			t.Fatalf("answer error: %s", ans.text)
		}
		var done handoffResult
		if err := json.Unmarshal(ans.structured, &done); err != nil {
			t.Fatal(err)
		}
		if !done.Ready || done.Question != nil {
			t.Fatalf("after answer: %+v", done)
		}

		// Second flow: acceptRest resolves deterministically too.
		res2 := call(t, e, viaRoomctl("dev"), "handoff", map[string]any{
			"repository": "smana/ai-native-ref",
			"issues":     []map[string]any{{"title": "status: make output clearer", "body": unscopedBody}},
		})
		var second handoffResult
		_ = json.Unmarshal(res2.structured, &second)
		acc := call(t, e, viaRoomctl("dev"), "handoff", map[string]any{"id": second.ID, "acceptRest": true})
		if acc.isError {
			t.Fatalf("acceptRest error: %s", acc.text)
		}
		var done2 handoffResult
		_ = json.Unmarshal(acc.structured, &done2)
		if !done2.Ready {
			t.Fatalf("after acceptRest: %+v", done2)
		}

		// Template-only acceptance gap is auto-assumed by OneQuestion with an A1 record (no extra round-trip).
		vagueCheck := "## Goal\nImprove internal/intake/floor.go.\n## Requirements\nThe broker MUST accept feature headings.\n## Acceptance check\nIt works."
		res3 := call(t, e, viaRoomctl("dev"), "handoff", map[string]any{
			"repository": "smana/ai-native-ref",
			"issues":     []map[string]any{{"title": "intake: improve floor", "body": vagueCheck}},
		})
		if res3.isError {
			t.Fatalf("vagueCheck error: %s", res3.text)
		}
		var autoAssumed handoffResult
		_ = json.Unmarshal(res3.structured, &autoAssumed)
		if !autoAssumed.Ready || !strings.Contains(autoAssumed.Text, "A1 [g1]:") {
			t.Fatalf("want auto-assumed acceptance check with A1 record, got %+v", autoAssumed)
		}
	})

	t.Run("structural refusals and mutual exclusion", func(t *testing.T) {
		st := newMemHandoffStore()
		w := world(nil)
		w.set(func() { w.writes = map[string][]string{"smana/ai-native-ref": {"dev"}} })
		e := setup(t, mcpOn, actorOn(&actLog{}), withCatalogue(carefulCatalogue{}), withHandoffs(st), w.option())

		for name, tc := range map[string]struct {
			args map[string]any
			want string
		}{
			"mutual exclusion text+issues": {
				args: map[string]any{"text": "hi", "issues": []map[string]any{{"title": "docs: a", "body": featureDraftBody}}},
				want: "invalid_arguments:",
			},
			"six slices refused": {
				args: map[string]any{
					"repository": "smana/ai-native-ref",
					"issues": []map[string]any{
						{"title": "docs: a", "body": featureDraftBody},
						{"title": "docs: b", "body": featureDraftBody},
						{"title": "docs: c", "body": featureDraftBody},
						{"title": "docs: d", "body": featureDraftBody},
						{"title": "docs: e", "body": featureDraftBody},
						{"title": "docs: f", "body": featureDraftBody},
					},
				},
				want: "invalid_arguments:",
			},
			"bad heading names issue index": {
				args: map[string]any{
					"repository": "smana/ai-native-ref",
					"issues": []map[string]any{
						{"title": "docs: a", "body": featureDraftBody},
						{"title": "docs: b", "body": "no headings at all"},
					},
				},
				want: "invalid_draft: issue 2:",
			},
			"forward dependsOn refused": {
				args: map[string]any{
					"repository": "smana/ai-native-ref",
					"issues": []map[string]any{
						{"title": "docs: a", "body": featureDraftBody, "dependsOn": []int{2}},
						{"title": "docs: b", "body": featureDraftBody},
					},
				},
				want: "invalid_draft: issue 1: dependsOn 2",
			},
			"unresolved marker refused": {
				args: map[string]any{
					"repository": "smana/ai-native-ref",
					"issues": []map[string]any{
						{"title": "docs: a", "body": "## Goal\n[NEEDS CLARIFICATION: g1 which?]\n## Requirements\nMUST work.\n## Acceptance check\n`go test ./...` passes"},
					},
				},
				want: "unresolved_marker:",
			},
			"malformed decisions refused": {
				args: map[string]any{
					"repository": "smana/ai-native-ref",
					"issues": []map[string]any{
						{"title": "docs: a", "body": featureDraftBody + "\n## Decisions\nD2: b\nD1: a"},
					},
				},
				want: "invalid_decisions:",
			},
			"secret rejected before storing": {
				args: map[string]any{
					"repository": "smana/ai-native-ref",
					"issues": []map[string]any{
						{"title": "docs: a", "body": featureDraftBody + "\ntoken SECRET"},
					},
				},
				want: "secret_in_request",
			},
		} {
			t.Run(name, func(t *testing.T) {
				res := call(t, e, viaRoomctl("dev"), "handoff", tc.args)
				// The block is the catalogue's; the refusal's own words reach the agent as its detail.
				if !res.isError || (res.code != tc.want && !strings.Contains(res.agent, tc.want)) {
					t.Fatalf("isError=%v code=%q agent=%q, want %q", res.isError, res.code, res.agent, tc.want)
				}
			})
		}
		if got := len(st.all()); got != 0 {
			t.Fatalf("refused drafts stored %d rows, want 0", got)
		}
	})
}

func TestHandoffStartRouteFilesWholePlanInOrder(t *testing.T) {
	st := newMemHandoffStore()
	starter := &fakeIssueStarter{}
	starts := &fakeHandoffStarts{}
	w := world(nil)
	w.set(func() { w.writes = map[string][]string{"smana/ai-native-ref": {"dev"}} })
	e := setup(t, mcpOn, actorOn(&actLog{}), withCatalogue(carefulCatalogue{}), withHandoffs(st),
		w.option(), func(s *Server, _ *fanout.Hub, _ *hubView) {
			s.StartDefault = true
			s.IssueStarter = starter
			s.HandoffStarts = starts
		})

	post := func(path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(body))
		req.Header = header("dev").Clone()
		rec := httptest.NewRecorder()
		e.srv.Routes().ServeHTTP(rec, req)
		return rec
	}

	payload, _ := json.Marshal(map[string]any{
		"repository": "smana/ai-native-ref",
		"issues": []map[string]any{
			{"title": "intake: slice 1", "body": featureDraftBody},
			{"title": "intake: slice 2", "body": featureDraftBody, "dependsOn": []int{1}},
			{"title": "intake: slice 3", "body": featureDraftBody, "dependsOn": []int{1, 2}, "outcome": intake.OutcomePlanFirst},
		},
	})
	cRec := post("/api/handoffs", string(payload))
	if cRec.Code != http.StatusOK {
		t.Fatalf("create = %d %s", cRec.Code, cRec.Body.String())
	}
	var created handoffCreateResponse
	if err := json.Unmarshal(cRec.Body.Bytes(), &created); err != nil || !created.Ready || created.ID == "" {
		t.Fatalf("created = %+v (err=%v)", created, err)
	}

	stRec := post("/api/handoffs/"+created.ID+"/start", `{}`)
	if stRec.Code != http.StatusCreated {
		t.Fatalf("start = %d %s", stRec.Code, stRec.Body.String())
	}
	var started handoffStartResponse
	if err := json.Unmarshal(stRec.Body.Bytes(), &started); err != nil {
		t.Fatalf("decode start: %v", err)
	}
	if started.Issue != 101 || len(started.Issues) != 3 {
		t.Fatalf("started = %+v, want 3 issues starting at 101", started)
	}
	if len(starter.reqs) != 3 || len(starts.recs) != 3 {
		t.Fatalf("filed=%d recorded=%d, want 3 each", len(starter.reqs), len(starts.recs))
	}
	if strings.Contains(starter.reqs[0].Body, "maku depends-on:") {
		t.Fatalf("issue 1 must not carry depends-on: %s", starter.reqs[0].Body)
	}
	if !strings.Contains(starter.reqs[1].Body, "<!-- maku depends-on: #101 -->") {
		t.Fatalf("issue 2 missing depends-on #101:\n%s", starter.reqs[1].Body)
	}
	if !strings.Contains(starter.reqs[2].Body, "<!-- maku depends-on: #101, #102 -->") {
		t.Fatalf("issue 3 missing depends-on #101, #102:\n%s", starter.reqs[2].Body)
	}
	if !slices.Contains(starter.reqs[2].Labels, "plan-first") || !slices.Contains(starter.reqs[2].Labels, "factory/ready") {
		t.Fatalf("issue 3 labels = %v", starter.reqs[2].Labels)
	}

	// With WholePlans explicitly false, only issue #1 is filed.
	off := false
	e.srv.WholePlans = &off
	starter.reqs, starts.recs = nil, nil
	if cRec = post("/api/handoffs", string(payload)); json.Unmarshal(cRec.Body.Bytes(), &created) != nil || !created.Ready {
		t.Fatalf("second create = %d %s", cRec.Code, cRec.Body.String())
	}
	stOff := post("/api/handoffs/"+created.ID+"/start", `{}`)
	if stOff.Code != http.StatusCreated {
		t.Fatalf("start (wholePlans off) = %d %s", stOff.Code, stOff.Body.String())
	}
	var startedOff handoffStartResponse
	_ = json.Unmarshal(stOff.Body.Bytes(), &startedOff)
	if len(starter.reqs) != 1 || len(starts.recs) != 1 || len(startedOff.Issues) != 0 {
		t.Fatalf("wholePlans=false filed=%d recorded=%d issues=%+v", len(starter.reqs), len(starts.recs), startedOff.Issues)
	}
}
