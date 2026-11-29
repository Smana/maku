// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"encoding/json"
	"strings"
	"testing"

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
		})
	}
}
