// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/config"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/fanout"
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

// runTaskReads is tasks/get and tasks/result on a run_create task of bearerName's for roomID, as
// raw JSON: the MCP Task path a chat principal holds for a room it filed.
func runTaskReads(t *testing.T, e env, bearerName, principal string) (string, string) {
	t.Helper()
	id := runTask{V: 1, By: principal, Room: roomID, Created: time.Now().UnixMilli(), TTL: runWait.Milliseconds()}.id()
	_, got := rpc(t, e, bearer(bearerName), "tasks/get", map[string]any{"taskId": id})
	_, res := rpc(t, e, bearer(bearerName), "tasks/result", map[string]any{"taskId": id})
	g, _ := json.Marshal(got)
	r, _ := json.Marshal(res)
	return string(g), string(r)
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
