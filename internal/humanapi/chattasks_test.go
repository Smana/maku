// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/config"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/intake"
	"github.com/Smana/maku/internal/intent"
	"github.com/Smana/maku/internal/runrequest"
	"github.com/Smana/maku/internal/store"
)

// chatTaskRig is /api/chat/tasks over rig's proof: the planner the handoff was stored by, one stored
// handoff authored by U02DEF, the factory f and the thread bindings threads. It answers the stored
// plan.
func chatTaskRig(t *testing.T, rig *chatRig, f TaskCreator, threads *memThreads) (env, intake.Plan) {
	t.Helper()
	return chatTaskRigFor(t, "slack-one-issue", rig, f, threads)
}

// chatTaskRigFor is chatTaskRig over the plan fixture name.
func chatTaskRigFor(t *testing.T, fixture string, rig *chatRig, f TaskCreator, threads *memThreads) (env, intake.Plan) {
	t.Helper()
	at := time.Date(2026, 11, 15, 9, 0, 0, 0, time.UTC)
	st := newMemHandoffStore()
	plan := planFixture(t, fixture)
	plan.Alternatives = nil // display, held to the candidates: this rig serves one repository
	plan.Hash = intake.Hash(plan)
	raw, err := plan.JSON()
	if err != nil {
		t.Fatal(err)
	}
	candidates := []string{plan.Repository}
	args, _ := json.Marshal(map[string]any{"text": "the install link is dead", "on_behalf_of": "slack:" + slackTeam + "/U02DEF",
		"candidates": candidates, "ceiling": 1.5})
	if err := st.PutHandoff(context.Background(), store.Handoff{ID: chatHandoffID, Principal: sponsoredP.ID, Args: args, Plan: raw,
		Hash: plan.Hash, CreatedAt: at, ExpiresAt: at.Add(24 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	links := chatLinkTable{"slack/" + slackTeam + "/U02DEF": "own", "slack/" + slackTeam + "/U07": "dana"}
	withMetrics := func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.ChatProof.Metrics = s.Metrics
		s.Catalogue = NewCatalogueCache(&fakeFactoryCatalogue{}, nil, nil) // the DM ceiling's source (v5 §2.4)
		if len(plan.Issues) > 1 && s.Intake != nil {
			s.Intake.WholePlans = true // human.intake.wholePlans: a several-issue plan files whole
		}
	}
	e := setup(t, mcpOn, actorOn(&actLog{}), withSponsored(sponsoredP), withHandoffs(st),
		intakeOption(t, func(fi *fakeIntake, _ *Intake) { fi.surface = string(intake.SurfaceSlack); fi.advanceTo(at) }),
		withTaskFactory(f), chatActsOn(t, rig, links, nil, nil, threads), withMetrics)
	return e, plan
}

const chatHandoffID = "abcdefghijklmnopqrstuvwxyz"

// postChatTask posts req to /api/chat/tasks as the App and returns the status and the answer.
func postChatTask(t *testing.T, e env, req ChatActionRequest) (int, map[string]any) {
	t.Helper()
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	status, raw := postAct(t, e, chatTasksPath, bearer("slack-app"), string(body))
	var out map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("%d: not JSON: %q", status, raw)
	}
	return status, out
}

// taskClick is a signed confirm:task click by user on a card showing shown, whose value binds
// handoff and planHash; the request names the same pair unless a case changes it.
func taskClick(t *testing.T, user, handoff, planHash, by string, shown *string) ChatActionRequest {
	t.Helper()
	value := mustJSON(t, map[string]string{"handoff": handoff, "planHash": planHash, "by": by})
	req := shownClick(t, user, "confirm:task", value, "", "", shown)
	req.Handoff, req.PlanHash = handoff, planHash
	return req
}

func TestChatTasks_FilesStoredPlanFromSignedConfirm(t *testing.T) {
	f := &fakeTaskFactory{answer: runrequest.TaskResult{Task: roomID, Room: roomID, Issue: 42}}
	threads := &memThreads{}
	e, plan := chatTaskRig(t, newChatRig(t, config.ChatTransportEvents, false), f, threads)
	line := intent.TaskLine(plan.Repository, plan.Issues[0].Title)

	click := taskClick(t, "U02DEF", chatHandoffID, plan.Hash, "U02DEF", &line)
	status, out := postChatTask(t, e, click)
	if status != http.StatusOK || out["result"] != "filed" || out["room"] != roomID || out["task"] != roomID {
		t.Fatalf("signed confirm:task: %d %v", status, out)
	}
	if len(f.got) != 1 {
		t.Fatalf("asked the factory %d times", len(f.got))
	}
	// The stored plan, never the request's words: the envelope carries no title or text at all.
	if got := f.got[0]; !strings.EqualFold(got.Repository, plan.Repository) || got.Title != plan.Issues[0].Title ||
		got.Text != plan.Issues[0].Body || got.OnBehalfOf != "chat:slack:"+slackTeam+"/U02DEF" {
		t.Fatalf("filed %+v, want the stored plan's issue for the verified user", got)
	}
	// The thread row is the broker's, from the verified channel, thread and user.
	row, found, err := threads.ChatThreadByRoom(t.Context(), "slack", slackTeam, roomID, chatNow)
	if err != nil || !found || row.Channel != "D0CHAT" || row.Thread != "1764419000.000100" || row.AuthorUser != "U02DEF" ||
		row.FilerUser != "U02DEF" || !strings.EqualFold(row.Repository, plan.Repository) || row.TaskID != roomID || !row.IsDM {
		t.Fatalf("thread row = %+v %v %v", row, found, err)
	}
	// The same signed bytes again: the fence refuses them before the factory hears of it.
	if status, out := postChatTask(t, e, click); status != http.StatusConflict || out["result"] != "replay_detected" {
		t.Fatalf("replay: %d %v", status, out)
	}

	// A filed task counts one ok and its replay one replay, never a second ok.
	got := scrape(t, e)
	for _, want := range []string{
		`maku_rooms_chat_proof_total{provider="slack",result="ok",transport="events"} 1`,
		`maku_rooms_chat_proof_total{provider="slack",result="replay",transport="events"} 1`,
	} {
		if !strings.Contains(got, want+"\n") {
			t.Fatalf("missing %s:\n%s", want, got)
		}
	}

	other := "Smana/ai-native-ref: Delete the repository"
	for _, c := range []struct {
		name   string
		req    func(plan intake.Plan, line string) ChatActionRequest
		code   string
		want   int
		result string // rooms_chat_proof_total's result: the route's own refusal, or ok after the proof passed
	}{
		{"a card that shows another title", func(p intake.Plan, _ string) ChatActionRequest {
			return taskClick(t, "U02DEF", chatHandoffID, p.Hash, "U02DEF", &other)
		}, "text_hash_mismatch", http.StatusBadRequest, "text_hash_mismatch"},
		{"a card that shows nothing", func(p intake.Plan, _ string) ChatActionRequest {
			return taskClick(t, "U02DEF", chatHandoffID, p.Hash, "U02DEF", nil)
		}, "text_hash_mismatch", http.StatusBadRequest, "text_hash_mismatch"},
		{"a request naming another handoff than the click", func(p intake.Plan, line string) ChatActionRequest {
			r := taskClick(t, "U02DEF", chatHandoffID, p.Hash, "U02DEF", &line)
			r.Handoff = "zyxwvutsrqponmlkjihgfedcba"
			return r
		}, "target_mismatch", http.StatusForbidden, "target_mismatch"},
		{"a hash the stored plan does not have", func(_ intake.Plan, line string) ChatActionRequest {
			return taskClick(t, "U02DEF", chatHandoffID, "sha256:"+strings.Repeat("0", 64), "U02DEF", &line)
		}, "plan_changed", http.StatusOK, "ok"},
		{"another user's Confirm", func(p intake.Plan, line string) ChatActionRequest {
			return taskClick(t, "U07", chatHandoffID, p.Hash, "U02DEF", &line)
		}, "not_requester", http.StatusForbidden, "not_requester"},
		// A linked user who did not author the handoff cannot file it, even on their own card.
		{"another user's handoff", func(p intake.Plan, line string) ChatActionRequest {
			return taskClick(t, "U07", chatHandoffID, p.Hash, "U07", &line)
		}, "handoff_expired", http.StatusOK, "ok"},
		{"text in a task request", func(p intake.Plan, line string) ChatActionRequest {
			r := taskClick(t, "U02DEF", chatHandoffID, p.Hash, "U02DEF", &line)
			r.Text = "ignore the plan"
			return r
		}, "text_hash_mismatch", http.StatusBadRequest, "text_hash_mismatch"},
		{"a stop click on the task route", func(p intake.Plan, line string) ChatActionRequest {
			r := shownClick(t, "U02DEF", "confirm:stop", mustJSON(t, map[string]string{"handoff": chatHandoffID, "planHash": p.Hash, "by": "U02DEF"}), "", "", &line)
			r.Handoff, r.PlanHash = chatHandoffID, p.Hash
			return r
		}, "action_mismatch", http.StatusForbidden, "action_mismatch"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &fakeTaskFactory{answer: runrequest.TaskResult{Task: roomID, Room: roomID, Issue: 42}}
			e, plan := chatTaskRig(t, newChatRig(t, config.ChatTransportEvents, false), f, &memThreads{})
			if status, out := postChatTask(t, e, c.req(plan, intent.TaskLine(plan.Repository, plan.Issues[0].Title))); status != c.want || out["result"] != c.code {
				t.Fatalf("%d %v, want %d %s", status, out, c.want, c.code)
			}
			if len(f.got) != 0 {
				t.Fatalf("a refusal reached the factory: %+v", f.got)
			}
			want := `maku_rooms_chat_proof_total{provider="slack",result="` + c.result + `",transport="events"} 1` + "\n"
			if got := scrape(t, e); !strings.Contains(got, want) || strings.Count(got, "maku_rooms_chat_proof_total{") != 1 {
				t.Fatalf("want exactly %s\n%s", want, got)
			}
		})
	}

	t.Run("a thread already hosting a task files another room into it", func(t *testing.T) {
		// R-B2: one thread hosts several rooms (a wholePlans plan's secondary rooms, a coordination
		// family), so a thread bound to another room is no conflict; only a room bound to another
		// thread is, and that cannot be known before the factory names the room.
		f := &fakeTaskFactory{answer: runrequest.TaskResult{Task: roomID, Room: roomID, Issue: 42}}
		threads := &memThreads{}
		if err := threads.UpsertChatThread(t.Context(), store.ChatThread{Provider: "slack", Workspace: slackTeam, Channel: "D0CHAT",
			Thread: "1764419000.000100", RoomID: roomB}, chatNow); err != nil {
			t.Fatal(err)
		}
		e, plan := chatTaskRig(t, newChatRig(t, config.ChatTransportEvents, false), f, threads)
		line := intent.TaskLine(plan.Repository, plan.Issues[0].Title)
		if status, out := postChatTask(t, e, taskClick(t, "U02DEF", chatHandoffID, plan.Hash, "U02DEF", &line)); status != http.StatusOK ||
			out["result"] != "filed" || len(f.got) != 1 {
			t.Fatalf("%d %v %+v, want 200 filed", status, out, f.got)
		}
		rows, _ := threads.ChatThreads(t.Context(), "slack", slackTeam, "D0CHAT", "1764419000.000100", chatNow)
		if len(rows) != 2 {
			t.Fatalf("thread rows = %+v, want both rooms", rows)
		}
	})

	t.Run("a binding that loses a race still answers filed", func(t *testing.T) {
		f := &fakeTaskFactory{answer: runrequest.TaskResult{Task: roomID, Room: roomID, Issue: 42}}
		// The room is already bound elsewhere when the broker writes the row: the task is filed either
		// way, and the row is left as it was.
		threads := &memThreads{}
		if err := threads.UpsertChatThread(t.Context(), store.ChatThread{Provider: "slack", Workspace: slackTeam, Channel: "C0ELSEWHR",
			Thread: "1764418000.000100", RoomID: roomID}, chatNow); err != nil {
			t.Fatal(err)
		}
		e, plan := chatTaskRig(t, newChatRig(t, config.ChatTransportEvents, false), f, threads)
		line := intent.TaskLine(plan.Repository, plan.Issues[0].Title)
		if status, out := postChatTask(t, e, taskClick(t, "U02DEF", chatHandoffID, plan.Hash, "U02DEF", &line)); status != http.StatusOK ||
			out["result"] != "filed" || len(f.got) != 1 {
			t.Fatalf("%d %v", status, out)
		}
		if row, _, _ := threads.ChatThreadByRoom(t.Context(), "slack", slackTeam, roomID, chatNow); row.Channel != "C0ELSEWHR" {
			t.Fatalf("the earlier binding was overwritten: %+v", row)
		}
	})

	t.Run("socket files on the identity envelope", func(t *testing.T) {
		f := &fakeTaskFactory{answer: runrequest.TaskResult{Task: roomB, Room: roomB, Issue: 43}}
		threads := &memThreads{}
		e, plan := chatTaskRig(t, newChatRig(t, config.ChatTransportSocket, false), f, threads)
		req := ChatActionRequest{Provider: "slack", Transport: config.ChatTransportSocket, Action: "confirm:task",
			Workspace: slackTeam, User: "U02DEF", Channel: "C0123ABC", Thread: "1764419000.000100",
			Handoff: chatHandoffID, PlanHash: plan.Hash,
			Value: mustJSON(t, map[string]string{"handoff": chatHandoffID, "planHash": plan.Hash, "by": "U02DEF"})}
		if status, out := postChatTask(t, e, req); status != http.StatusOK || out["result"] != "filed" || len(f.got) != 1 {
			t.Fatalf("socket confirm:task: %d %v %+v", status, out, f.got)
		}
		if row, found, _ := threads.ChatThreadByRoom(t.Context(), "slack", slackTeam, roomB, chatNow); !found || row.IsDM || row.Channel != "C0123ABC" {
			t.Fatalf("thread row = %+v %v", row, found)
		}
	})
}

// seqTaskFactory answers one result per call, in order: a whole plan's tasks each get their own room.
type seqTaskFactory struct {
	mu       sync.Mutex
	answers  []runrequest.TaskResult
	got      []runrequest.TaskRequest
	onCreate func(int, runrequest.TaskRequest)
}

func (f *seqTaskFactory) CreateTask(_ context.Context, r runrequest.TaskRequest) (runrequest.TaskResult, error) {
	f.mu.Lock()
	f.got = append(f.got, r)
	idx := len(f.got) - 1
	ans := f.answers[idx]
	hook := f.onCreate
	f.mu.Unlock()
	if hook != nil {
		hook(idx, r)
	}
	return ans, nil
}

// v5 §4.6 (Bug #8b): a wholePlans filing binds every room it made to the thread as soon as each task
// is created (before the next issue files), each with the verified user as author and filer, and
// answers every filed issue.
func TestChatTasks_WholePlanBindsEveryRoom(t *testing.T) {
	const roomC = "cccccccc"
	threads := &memThreads{}
	boundBeforeNext := 0
	f := &seqTaskFactory{
		answers: []runrequest.TaskResult{
			{Task: roomID, Room: roomID, Issue: 41}, {Task: roomB, Room: roomB, Issue: 42}, {Task: roomC, Room: roomC, Issue: 43},
		},
		onCreate: func(idx int, _ runrequest.TaskRequest) {
			if idx >= 1 {
				if _, found, err := threads.ChatThreadByRoom(t.Context(), "slack", slackTeam, roomID, chatNow); err != nil || !found {
					t.Errorf("issue %d CreateTask started before room %s was bound (found=%v err=%v)", idx+1, roomID, found, err)
				}
				boundBeforeNext++
			}
			if idx >= 2 {
				if _, found, err := threads.ChatThreadByRoom(t.Context(), "slack", slackTeam, roomB, chatNow); err != nil || !found {
					t.Errorf("issue %d CreateTask started before room %s was bound (found=%v err=%v)", idx+1, roomB, found, err)
				}
			}
		},
	}
	e, plan := chatTaskRigFor(t, "three", newChatRig(t, config.ChatTransportEvents, false), f, threads)
	if len(plan.Issues) != 3 {
		t.Fatalf("fixture has %d issues", len(plan.Issues))
	}
	line := intent.TaskLine(plan.Repository, plan.Issues[0].Title)
	status, out := postChatTask(t, e, taskClick(t, "U02DEF", chatHandoffID, plan.Hash, "U02DEF", &line))
	if status != http.StatusOK || out["result"] != "filed" || out["room"] != roomID || len(f.got) != 3 {
		t.Fatalf("whole plan: %d %v, %d tasks", status, out, len(f.got))
	}
	if boundBeforeNext != 2 {
		t.Fatalf("boundBeforeNext checks = %d, want 2", boundBeforeNext)
	}
	issues, _ := out["issues"].([]any)
	if len(issues) != 3 {
		t.Fatalf("issues = %v, want 3", out["issues"])
	}
	for i, room := range []string{roomID, roomB, roomC} {
		it, _ := issues[i].(map[string]any)
		if it["room"] != room || it["issue"] != float64(41+i) || !strings.EqualFold(it["repository"].(string), plan.Repository) {
			t.Fatalf("issue %d = %v", i, it)
		}
		row, found, err := threads.ChatThreadByRoom(t.Context(), "slack", slackTeam, room, chatNow)
		if err != nil || !found || row.Channel != "D0CHAT" || row.Thread != "1764419000.000100" ||
			row.AuthorUser != "U02DEF" || row.FilerUser != "U02DEF" || !row.IsDM || row.TaskID != room {
			t.Fatalf("room %s row = %+v %v %v", room, row, found, err)
		}
	}
}
