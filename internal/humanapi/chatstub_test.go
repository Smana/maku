// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/config"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/policy"
)

// internalMergeRoom is sponsoredMergeRoom on a private repository: an internal room the App is a
// watcher of, with a pull request waiting for a merge, a title and a log.
func internalMergeRoom(t *testing.T, dataClass string) option {
	t.Helper()
	return func(s *Server, _ *fanout.Hub, v *hubView) {
		mine := repoRoom(roomID, "Smana/secret-repo")
		mine.Spec.DataClass = dataClass
		mine.Spec.Members = []v1alpha1.Member{{Principal: sponsoredP.ID, Role: "watcher"}, {Principal: otherBot.ID, Role: "watcher"}}
		mine.Status.Task = &v1alpha1.TaskStatus{Phase: "AwaitingHuman", PR: 2239, IssueTitle: "Rotate the secret-repo signing key"}
		s.Rooms = roomClient(t, mine)
		s.PublicURL = "https://rooms.test"
		v.evs = append(v.evs, needsFacts(roomID, 11, envelope.TaskFacts{Phase: "AwaitingHuman",
			Issue: &envelope.IssueFact{Number: 41, URL: "https://github.com/Smana/secret-repo/issues/41", Title: "Rotate the secret-repo signing key"},
			PR:    &envelope.PRFact{Number: 2239, URL: "https://github.com/Smana/secret-repo/pull/2239"}}))
	}
}

// chatProvider makes system:slack-app a chat provider's principal, Lock 3 set to allowPrivate.
func chatProvider(allowPrivate bool) option {
	return func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.ChatProof = &ChatProof{Providers: []ProviderConfig{{Name: "slack", Principal: sponsoredP.ID, WorkspaceID: slackTeam,
			Transport: config.ChatTransportSocket, AllowPrivateRepos: allowPrivate}}}
	}
}

// timestampRE is an RFC 3339 instant as a JSON answer writes one: the date and the time whole, so
// that nothing shaped less exactly is taken for one.
var timestampRE = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})`)

// scrubbed is answer without what changes from run to run and can hold any digits by chance: its
// timestamps, and the task id the caller sent, echoed back. A leak check reads the rest.
func scrubbed(answer, taskID string) string {
	return timestampRE.ReplaceAllString(strings.ReplaceAll(answer, taskID, ""), "")
}

func TestScrubbedKeepsEverythingButTimestampsAndTheEchoedTaskID(t *testing.T) {
	for name, c := range map[string]struct{ in, want string }{
		"nanoseconds":          {`{"lastUpdatedAt":"2026-12-23T10:00:00.122390001Z"}`, `{"lastUpdatedAt":""}`},
		"an offset":            {`{"createdAt":"2026-12-23T10:00:00+01:00"}`, `{"createdAt":""}`},
		"the echoed task id":   {`{"taskId":"run_x2239"}`, `{"taskId":""}`},
		"a number":             {`{"pr":2239}`, `{"pr":2239}`},
		"a link":               {`/pull/2239`, `/pull/2239`},
		"beside a timestamp":   {`PR #2239 at 2026-12-23T10:00:00Z`, `PR #2239 at `},
		"inside a non-instant": {`{"at":"2026-12-23T2239"}`, `{"at":"2026-12-23T2239"}`},
	} {
		t.Run(name, func(t *testing.T) {
			if got := scrubbed(c.in, "run_x2239"); got != c.want {
				t.Fatalf("scrubbed(%s) = %s, want %s", c.in, got, c.want)
			}
		})
	}
}

// runTaskReads is tasks/get and tasks/result on a run_create task of bearerName's for roomID, as
// JSON, scrubbed: the MCP Task path a chat principal holds for a room it filed.
func runTaskReads(t *testing.T, e env, bearerName, principal string) (string, string) {
	t.Helper()
	id := runTask{V: 1, By: principal, Room: roomID, Created: time.Now().UnixMilli(), TTL: runWait.Milliseconds()}.id()
	_, got := rpc(t, e, bearer(bearerName), "tasks/get", map[string]any{"taskId": id})
	_, res := rpc(t, e, bearer(bearerName), "tasks/result", map[string]any{"taskId": id})
	g, _ := json.Marshal(got)
	r, _ := json.Marshal(res)
	return scrubbed(string(g), id), scrubbed(string(r), id)
}

// v5 §2.2 item 5: Lock 3 covers what is read. While the provider's allowPrivateRepos is false, every
// read its principal makes answers an internal room as {room, restricted: true, url}: no title,
// repository, summary or diff. With it true, or for a principal that is no chat provider's (RunLore),
// or for a public room, the answer is unchanged.
func TestChatReads_InternalRoomIsAStubWithoutLock3(t *testing.T) {
	leaks := []string{"secret-repo", "Rotate", "2239"}
	reads := map[string]map[string]any{
		"task":      {"task": roomID},
		"room_tail": {"room": roomID},
		"inbox":     {},
	}

	t.Run("restricted", func(t *testing.T) {
		e := setup(t, mcpOn, needsOn, withSponsored(sponsoredP, otherBot), internalMergeRoom(t, "internal"), chatProvider(false))
		for tool, args := range reads {
			got := call(t, e, bearer("slack-app"), tool, args)
			if got.isError {
				t.Fatalf("%s: %s", tool, got.text)
			}
			for _, leak := range leaks {
				if strings.Contains(got.text, leak) || strings.Contains(string(got.structured), leak) {
					t.Fatalf("%s leaks %q:\n%s\n%s", tool, leak, got.text, got.structured)
				}
			}
			var stub struct {
				Room       string
				Restricted bool
				URL        string
			}
			if tool == "inbox" {
				var data struct {
					Items      []json.RawMessage
					Restricted []chatStub
				}
				if json.Unmarshal(got.structured, &data) != nil || len(data.Items) != 0 || len(data.Restricted) != 1 {
					t.Fatalf("inbox: %s", got.structured)
				}
				stub.Room, stub.Restricted, stub.URL = data.Restricted[0].Room, data.Restricted[0].Restricted, data.Restricted[0].URL
			} else if err := json.Unmarshal(got.structured, &stub); err != nil {
				t.Fatalf("%s: %v %s", tool, err, got.structured)
			}
			if stub.Room != roomID || !stub.Restricted || stub.URL != "https://rooms.test/r/"+roomID {
				t.Fatalf("%s: stub %+v from %s", tool, stub, got.structured)
			}
			if !strings.Contains(got.text, "private repository") || !strings.Contains(got.text, "https://rooms.test/r/"+roomID) {
				t.Fatalf("%s: text %q", tool, got.text)
			}
		}
		// run_create's MCP Task reads the room too: its status and result are the stub.
		get, res := runTaskReads(t, e, "slack-app", sponsoredP.ID)
		for _, leak := range leaks {
			if strings.Contains(get, leak) || strings.Contains(res, leak) {
				t.Fatalf("run task leaks %q:\n%s\n%s", leak, get, res)
			}
		}
		if !strings.Contains(get, `"status":"completed"`) || !strings.Contains(res, `\"restricted\":true`) ||
			!strings.Contains(res, "https://rooms.test/r/"+roomID) {
			t.Fatalf("run task:\n%s\n%s", get, res)
		}
	})

	for name, c := range map[string]struct {
		bearer, dataClass string
		allowPrivate      bool
	}{
		"allowPrivateRepos true":         {"slack-app", "internal", true},
		"a principal no chat provider's": {"other-bot", "internal", false},
		"a public room":                  {"slack-app", "public", false},
	} {
		t.Run(name, func(t *testing.T) {
			e := setup(t, mcpOn, needsOn, withSponsored(sponsoredP, otherBot), internalMergeRoom(t, c.dataClass), chatProvider(c.allowPrivate))
			for tool, args := range reads {
				got := call(t, e, bearer(c.bearer), tool, args)
				if got.isError || strings.Contains(string(got.structured), `"restricted"`) {
					t.Fatalf("%s: %s %s", tool, got.text, got.structured)
				}
			}
			if got := call(t, e, bearer(c.bearer), "task", reads["task"]); !strings.Contains(string(got.structured), "secret-repo") {
				t.Fatalf("task: the unrestricted answer lost the room: %s", got.structured)
			}
			principal := sponsoredP.ID
			if c.bearer == "other-bot" {
				principal = otherBot.ID
			}
			if _, res := runTaskReads(t, e, c.bearer, principal); strings.Contains(res, `\"restricted\"`) || !strings.Contains(res, "secret-repo") {
				t.Fatalf("run task: the unrestricted result changed: %s", res)
			}
		})
	}
}

// task's outputSchema keeps the full contract for a full answer and admits the Lock 3 stub as its
// own branch: either every field of task/v1, or restricted true with the room page's url.
func TestTaskOutputSchemaAdmitsTheStubAsItsOwnBranch(t *testing.T) {
	var schema struct {
		Required []string `json:"required"`
		AnyOf    []struct {
			Required   []string `json:"required"`
			Properties map[string]struct {
				Const *bool `json:"const"`
			} `json:"properties"`
		} `json:"anyOf"`
	}
	if err := json.Unmarshal(taskOutputSchema, &schema); err != nil {
		t.Fatal(err)
	}
	if strings.Join(schema.Required, ",") != "apiVersion,room" || len(schema.AnyOf) != 2 {
		t.Fatalf("%s", taskOutputSchema)
	}
	full, stub := schema.AnyOf[0], schema.AnyOf[1]
	if strings.Join(full.Required, ",") != "text,cursor,status,canStart,untrusted" ||
		strings.Join(stub.Required, ",") != "restricted,url" || stub.Properties["restricted"].Const == nil || !*stub.Properties["restricted"].Const {
		t.Fatalf("%s", taskOutputSchema)
	}
}

// D8, D11: a configured chat provider's sponsored principal reads non-Slack factory rooms (where
// the sponsored principal is NOT in Room.Spec.Members) for repositories in its SponsoredRepositories:
// public rooms return full task/v1 including Status.Repository and visible Status.Project; private
// rooms return the Lock-3 restricted stub when allowPrivateRepos is false; out-of-scope, empty-repo,
// and non-chat sponsored reads remain refused; and standing grants Read only (never writes).
func TestChatSponsored_NonSlackFactoryRoomTaskAndProject(t *testing.T) {
	pubRoom := repoRoom(roomID, "Smana/pub")
	pubRoom.Spec.Owner = "system:factory"
	pubRoom.Spec.DataClass = "public"
	pubRoom.Spec.Members = nil // non-Slack origin: no sponsored member
	pubRoom.Status.Task = &v1alpha1.TaskStatus{Phase: "Implementing", Issue: 413, IssueTitle: "Public feature", LabelledBy: "alice"}

	privRoom := repoRoom(roomB, "Smana/priv")
	privRoom.Spec.Owner = "system:factory"
	privRoom.Spec.DataClass = "internal"
	privRoom.Spec.Members = nil
	privRoom.Status.Task = &v1alpha1.TaskStatus{Phase: "Implementing", Issue: 7, IssueTitle: "Secret private task"}

	outOfScopeRoom := repoRoom(roomC, "Smana/other")
	outOfScopeRoom.Spec.Owner = "system:factory"
	outOfScopeRoom.Spec.DataClass = "public"
	outOfScopeRoom.Spec.Members = nil

	emptyRepoRoom := repoRoom("eeeeeeee", "")
	emptyRepoRoom.Spec.Owner = "system:factory"
	emptyRepoRoom.Spec.DataClass = "public"
	emptyRepoRoom.Spec.Members = nil

	pubInPrivProjRoom := repoRoom("ffffffff", "Smana/pub")
	pubInPrivProjRoom.Spec.Owner = "system:factory"
	pubInPrivProjRoom.Spec.DataClass = "public"
	pubInPrivProjRoom.Spec.Members = nil

	pubProj := testProject(projectSSO, "Smana/pub", 412, factoryv1.ProjectOpen,
		testMember("Smana/pub", 413, "open", roomID),
	)
	pubProj.Status.Title = "Auth rollout"

	privProj := testProject(projectOld, "Smana/priv", 300, factoryv1.ProjectOpen,
		testMember("Smana/pub", 500, "open", pubInPrivProjRoom.Name),
	)
	privProj.Status.Title = "Secret roadmap"

	makeEnv := func(allowPrivate bool, facts ...envelope.Event) env {
		return setup(t,
			mcpOn,
			needsOn,
			withSponsored(sponsoredP, otherBot),
			chatProvider(allowPrivate),
			projectsOn(&fakeProjects{items: []factoryv1.Project{pubProj, privProj}}),
			func(s *Server, _ *fanout.Hub, v *hubView) {
				s.Rooms = roomClient(t, pubRoom, privRoom, outOfScopeRoom, emptyRepoRoom, pubInPrivProjRoom)
				s.PublicURL = "https://rooms.test"
				s.Visibility = publicRepos{"smana/pub": true, "smana/other": true}
				s.SponsoredRepositories = map[string]map[string]bool{
					sponsoredP.ID: {"Smana/pub": true, "Smana/priv": true},
					otherBot.ID:   {"Smana/pub": true},
				}
				v.evs = append(v.evs, facts...)
			},
		)
	}

	pubFacts := needsFacts(roomID, 11, envelope.TaskFacts{
		Phase: "Implementing",
		Issue: &envelope.IssueFact{Number: 413, URL: "https://github.com/Smana/pub/issues/413", Title: "Public feature", LabelledBy: "alice"},
	})
	privFacts := needsFacts(roomB, 11, envelope.TaskFacts{
		Phase: "Implementing",
		Issue: &envelope.IssueFact{Number: 7, URL: "https://github.com/Smana/priv/issues/7", Title: "Secret private task"},
	})
	childFacts := needsFacts(pubInPrivProjRoom.Name, 11, envelope.TaskFacts{
		Phase: "Implementing",
		Issue: &envelope.IssueFact{Number: 500, URL: "https://github.com/Smana/pub/issues/500", Title: "Public child"},
	})

	t.Run("public non-Slack room returns full task with Status.Project and Read-only standing", func(t *testing.T) {
		e := makeEnv(false, pubFacts)
		got := call(t, e, bearer("slack-app"), "task", map[string]any{"task": roomID})
		if got.isError {
			t.Fatalf("task on public non-Slack room failed: %s", got.text)
		}
		var out struct {
			Room   string `json:"room"`
			Status struct {
				Repository string `json:"repository"`
				Project    *struct {
					ID    string `json:"id"`
					Title string `json:"title"`
				} `json:"project"`
			} `json:"status"`
		}
		if err := json.Unmarshal(got.structured, &out); err != nil {
			t.Fatalf("decode task: %v (%s)", err, got.structured)
		}
		if out.Room != roomID || out.Status.Repository != "Smana/pub" {
			t.Fatalf("task status = %+v", out)
		}
		if out.Status.Project == nil || out.Status.Project.ID != projectSSO || out.Status.Project.Title != "Auth rollout" {
			t.Fatalf("Status.Project = %+v, want %s / Auth rollout", out.Status.Project, projectSSO)
		}
		// Standing stays Read-only: zero writes, acts, or team_comment granted to sponsored principal.
		sub, _ := e.srv.you(t.Context(), pubRoom, sponsoredP, "system:factory")
		if !policy.Allowed(sub, policy.Read) {
			t.Fatalf("expected Read allowed for chat sponsored principal, got %+v", sub)
		}
		for _, deniedAct := range []policy.Action{policy.Chat, policy.TeamComment, policy.Queue, policy.Steer, policy.SteerNow, policy.Decide, policy.Close} {
			if policy.Allowed(sub, deniedAct) {
				t.Fatalf("sponsored principal must not be allowed %s: %+v", deniedAct, sub)
			}
		}
	})

	t.Run("public room in private project hides Status.Project when allowPrivateRepos is false", func(t *testing.T) {
		e := makeEnv(false, childFacts)
		got := call(t, e, bearer("slack-app"), "task", map[string]any{"task": pubInPrivProjRoom.Name})
		if got.isError {
			t.Fatalf("task failed: %s", got.text)
		}
		if strings.Contains(string(got.structured), "Secret roadmap") || strings.Contains(string(got.structured), projectOld) {
			t.Fatalf("private project leaked into public room task: %s", got.structured)
		}
	})

	t.Run("private non-Slack room returns Lock-3 stub when allowPrivateRepos is false", func(t *testing.T) {
		e := makeEnv(false, privFacts)
		got := call(t, e, bearer("slack-app"), "task", map[string]any{"task": roomB})
		if got.isError {
			t.Fatalf("task on private non-Slack room failed: %s", got.text)
		}
		var stub struct {
			Room       string `json:"room"`
			Restricted bool   `json:"restricted"`
			URL        string `json:"url"`
		}
		if err := json.Unmarshal(got.structured, &stub); err != nil || !stub.Restricted || stub.Room != roomB {
			t.Fatalf("expected restricted stub, got %s", got.structured)
		}
		for _, leak := range []string{"Smana/priv", "Secret private task", "Secret roadmap"} {
			if strings.Contains(string(got.structured), leak) || strings.Contains(got.text, leak) {
				t.Fatalf("restricted private room leaked %q:\n%s\n%s", leak, got.text, got.structured)
			}
		}
	})

	t.Run("private non-Slack room returns full task when allowPrivateRepos is true", func(t *testing.T) {
		e := makeEnv(true, privFacts)
		got := call(t, e, bearer("slack-app"), "task", map[string]any{"task": roomB})
		if got.isError || strings.Contains(string(got.structured), `"restricted"`) || !strings.Contains(string(got.structured), "Secret private task") {
			t.Fatalf("allowPrivateRepos=true got %s (err=%v)", got.structured, got.isError)
		}
	})

	t.Run("out-of-scope repo, empty-repo room, and non-chat sponsored principal stay refused", func(t *testing.T) {
		e := makeEnv(false)
		for name, tc := range map[string]struct {
			who, room string
		}{
			"out of scope repo":      {"slack-app", roomC},
			"empty repo room":        {"slack-app", emptyRepoRoom.Name},
			"non-chat sponsored bot": {"other-bot", roomID},
		} {
			t.Run(name, func(t *testing.T) {
				got := call(t, e, bearer(tc.who), "task", map[string]any{"task": tc.room})
				if !got.isError || !strings.Contains(got.text, noSuchRoom) {
					t.Fatalf("%s: got %+v, want %s", name, got, noSuchRoom)
				}
			})
		}
	})
}
