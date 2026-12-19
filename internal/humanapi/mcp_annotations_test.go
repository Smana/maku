// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/mcpwire"
)

func TestEverydayToolTitlesAndAnnotations(t *testing.T) {
	e := setup(t, mcpOn, needsOn)
	_, out := rpc(t, e, viaRoomctl("dev"), "tools/list", nil)
	raw, err := json.Marshal(out["result"])
	if err != nil {
		t.Fatal(err)
	}
	var list struct {
		Tools []struct {
			Name        string                   `json:"name"`
			Title       string                   `json:"title"`
			Annotations *mcpwire.ToolAnnotations `json:"annotations"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	byName := map[string]struct {
		title string
		ann   *mcpwire.ToolAnnotations
	}{}
	for _, tl := range list.Tools {
		byName[tl.Name] = struct {
			title string
			ann   *mcpwire.ToolAnnotations
		}{tl.Title, tl.Annotations}
	}
	for name, want := range everydayToolMeta {
		got, ok := byName[name]
		if !ok {
			t.Fatalf("missing everyday tool %q in tools/list", name)
		}
		if got.title != want.title {
			t.Errorf("%s title = %q, want %q", name, got.title, want.title)
		}
		if got.ann == nil {
			t.Errorf("%s missing annotations", name)
			continue
		}
		eq := func(a, b *bool) bool {
			if a == nil && b == nil {
				return true
			}
			return a != nil && b != nil && *a == *b
		}
		if !eq(got.ann.ReadOnlyHint, want.annotations.ReadOnlyHint) ||
			!eq(got.ann.DestructiveHint, want.annotations.DestructiveHint) ||
			!eq(got.ann.OpenWorldHint, want.annotations.OpenWorldHint) {
			t.Errorf("%s annotations = %+v, want %+v", name, got.ann, want.annotations)
		}
	}

	// D14: project is strictly read-only and non-destructive.
	proj, ok := byName[mcpwire.Project]
	if !ok || proj.ann == nil {
		t.Fatalf("project tool missing or lacks annotations: %+v", proj)
	}
	if proj.ann.ReadOnlyHint == nil || !*proj.ann.ReadOnlyHint {
		t.Errorf("project ReadOnlyHint = %v, want true", proj.ann.ReadOnlyHint)
	}
	if proj.ann.DestructiveHint == nil || *proj.ann.DestructiveHint {
		t.Errorf("project DestructiveHint = %v, want false", proj.ann.DestructiveHint)
	}
}

// D15: no MCP tool writes team_comment — Team discussion stays human-only (Web UI, Slack, CLI).
func TestMCPHasNoTeamWriteTool(t *testing.T) {
	e := setup(t, mcpOn, needsOn, withSponsored(sponsoredP), withIntake(t, "session"), withCatalogue(&fakeFactoryCatalogue{}))
	for caller, h := range map[string]http.Header{
		"human":     viaRoomctl("dev"),
		"sponsored": bearer("slack-app"),
	} {
		t.Run(caller, func(t *testing.T) {
			for _, tl := range tools(t, e, h) {
				name := strings.ToLower(fmt.Sprint(tl["name"]))
				for _, forbidden := range []string{"team_comment", "comment", "team_post", "chat_comment"} {
					if strings.Contains(name, forbidden) {
						t.Errorf("MCP exposes team-write tool %q", name)
					}
				}
				if rawSchema, err := json.Marshal(tl["inputSchema"]); err == nil {
					if strings.Contains(strings.ToLower(string(rawSchema)), "team_comment") {
						t.Errorf("MCP tool %q inputSchema accepts team_comment: %s", name, rawSchema)
					}
				}
			}
			for _, bad := range []string{"team_comment", "comment", "room_comment"} {
				_, out := rpc(t, e, h, "tools/call", map[string]any{"name": bad, "arguments": map[string]any{"room": roomID, "text": "hi"}})
				if rpcCode(out) != -32602 || !strings.Contains(fmt.Sprint(out["error"]), "unknown tool") {
					t.Errorf("%s calling %s: got %v, want -32602 unknown tool", caller, bad, out)
				}
			}
		})
	}
}
