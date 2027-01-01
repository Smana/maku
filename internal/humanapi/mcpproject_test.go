// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/projectwire"
)

func TestProjectToolList(t *testing.T) {
	e, _ := ssoEnv(t, ssoProjects(), mcpOn)

	t.Run("lists open visible projects for admin", func(t *testing.T) {
		got := call(t, e, viaRoomctl("boss", "X-Test-Admin", "1"), "project", map[string]any{})
		if got.isError {
			t.Fatalf("unexpected error: %+v", got)
		}
		if !slices.Equal(got.audience, []string{"user"}) {
			t.Errorf("audience = %v, want [user]", got.audience)
		}
		var sc struct {
			Projects  []projectwire.Row `json:"projects"`
			Access    string            `json:"access"`
			Untrusted bool              `json:"untrusted"`
		}
		if err := json.Unmarshal(got.structured, &sc); err != nil {
			t.Fatalf("unmarshal structuredContent: %v\n%s", err, got.structured)
		}
		if !sc.Untrusted {
			t.Errorf("structuredContent.untrusted = false, want true")
		}
		if len(sc.Projects) != 1 || sc.Projects[0].ID != projectSSO || sc.Projects[0].Repositories != 2 {
			t.Fatalf("projects = %+v, want only open %s", sc.Projects, projectSSO)
		}
		for _, want := range []string{"**Projects** · 1 open", "Project 412", projectSSO} {
			if !strings.Contains(got.text, want) {
				t.Errorf("text missing %q:\n%s", want, got.text)
			}
		}
	})

	t.Run("closed true includes closed projects", func(t *testing.T) {
		got := call(t, e, viaRoomctl("boss", "X-Test-Admin", "1"), "project", map[string]any{"closed": true})
		if got.isError {
			t.Fatalf("unexpected error: %+v", got)
		}
		var sc struct {
			Projects  []projectwire.Row `json:"projects"`
			Untrusted bool              `json:"untrusted"`
		}
		if err := json.Unmarshal(got.structured, &sc); err != nil {
			t.Fatal(err)
		}
		if !sc.Untrusted || len(sc.Projects) != 2 || sc.Projects[0].ID != projectSSO || sc.Projects[1].ID != projectOld {
			t.Fatalf("projects = %+v, want [%s, %s]", sc.Projects, projectSSO, projectOld)
		}
		if !strings.Contains(got.text, "Project 300 (closed)") {
			t.Errorf("text missing closed project:\n%s", got.text)
		}
	})

	t.Run("filters per viewer", func(t *testing.T) {
		got1 := call(t, e, viaRoomctl("dev1"), "project", map[string]any{})
		var sc1 struct {
			Projects []projectwire.Row `json:"projects"`
		}
		if got1.isError || json.Unmarshal(got1.structured, &sc1) != nil || len(sc1.Projects) != 1 || sc1.Projects[0].Progress.Total != 1 {
			t.Fatalf("dev1: %+v %+v", got1, sc1)
		}
		got2 := call(t, e, viaRoomctl("dev2"), "project", map[string]any{})
		var sc2 struct {
			Projects []projectwire.Row `json:"projects"`
		}
		if got2.isError || json.Unmarshal(got2.structured, &sc2) != nil || len(sc2.Projects) != 0 {
			t.Fatalf("dev2 should see no project: %+v %+v", got2, sc2)
		}
	})

	t.Run("projects off returns empty list", func(t *testing.T) {
		off := setup(t, mcpOn)
		got := call(t, off, viaRoomctl("dev"), "project", map[string]any{})
		var sc struct {
			Projects  []projectwire.Row `json:"projects"`
			Untrusted bool              `json:"untrusted"`
		}
		if got.isError || json.Unmarshal(got.structured, &sc) != nil || len(sc.Projects) != 0 || !sc.Untrusted {
			t.Fatalf("off: %+v %+v", got, sc)
		}
		if !strings.Contains(got.text, "**Projects** · 0 open") {
			t.Errorf("text = %q", got.text)
		}
	})

	t.Run("unavailable store returns project_unavailable", func(t *testing.T) {
		down, _ := ssoEnv(t, &fakeProjects{err: errors.New("apiserver down")}, mcpOn)
		got := call(t, down, viaRoomctl("boss", "X-Test-Admin", "1"), "project", map[string]any{})
		if !got.isError || got.code != "project_unavailable" {
			t.Fatalf("got %+v, want project_unavailable", got)
		}
	})
}

func TestProjectToolDetail(t *testing.T) {
	e, _ := ssoEnv(t, ssoProjects(), mcpOn)

	for name, selector := range map[string]string{
		"by id":           projectSSO,
		"by owner/repo#N": "smana/A#412",
		"by umbrella URL": "https://github.com/Smana/a/issues/412",
	} {
		t.Run(name, func(t *testing.T) {
			got := call(t, e, viaRoomctl("boss", "X-Test-Admin", "1"), "project", map[string]any{"project": selector})
			if got.isError {
				t.Fatalf("unexpected error: %+v", got)
			}
			if !slices.Equal(got.audience, []string{"user"}) {
				t.Errorf("audience = %v, want [user]", got.audience)
			}
			var sc struct {
				projectwire.View
				Untrusted bool `json:"untrusted"`
			}
			if err := json.Unmarshal(got.structured, &sc); err != nil {
				t.Fatalf("unmarshal: %v\n%s", err, got.structured)
			}
			if sc.Schema != projectwire.Schema || sc.ID != projectSSO || !sc.Untrusted {
				t.Fatalf("structured = %+v", sc)
			}
			if sc.Progress != (projectwire.Progress{Done: 1, Total: 2}) || len(sc.Steps) != 1 || len(sc.Steps[0].Members) != 2 || sc.Groups != nil {
				t.Fatalf("progress %+v, steps %+v, groups %+v: the members are said once, by step", sc.Progress, sc.Steps, sc.Groups)
			}
			for _, want := range []string{"**Project 412** · 1 of 2", "$3.00", "**Step 1 · now**", "b#7 member 7", "a#413 member 413"} {
				if !strings.Contains(got.text, want) {
					t.Errorf("text missing %q:\n%s", want, got.text)
				}
			}
		})
	}

	t.Run("member with restricted repo omits cost and shows restricted footer", func(t *testing.T) {
		got := call(t, e, viaRoomctl("dev1"), "project", map[string]any{"project": projectSSO})
		if got.isError {
			t.Fatalf("dev1 detail: %+v", got)
		}
		var sc struct {
			projectwire.View
			Untrusted bool `json:"untrusted"`
		}
		if err := json.Unmarshal(got.structured, &sc); err != nil {
			t.Fatal(err)
		}
		if sc.Restricted != 1 || sc.CostMicroUSD != nil || !sc.Untrusted {
			t.Fatalf("dev1 restricted view = %+v", sc)
		}
		if strings.Contains(got.text, "Smana/b") || strings.Contains(got.text, "$") {
			t.Errorf("leaked restricted repo or cost:\n%s", got.text)
		}
		if !strings.Contains(got.text, "1 restricted") {
			t.Errorf("missing restricted footer:\n%s", got.text)
		}
	})

	t.Run("invalid selector returns invalid_arguments", func(t *testing.T) {
		got := call(t, e, viaRoomctl("dev1"), "project", map[string]any{"project": "not a selector"})
		if !got.isError || got.code != "invalid_arguments" {
			t.Fatalf("got %+v, want invalid_arguments", got)
		}
	})

	t.Run("unknown field returns invalid_arguments", func(t *testing.T) {
		got := call(t, e, viaRoomctl("dev1"), "project", map[string]any{"bogus": true})
		if !got.isError || got.code != "invalid_arguments" {
			t.Fatalf("got %+v, want invalid_arguments", got)
		}
	})
}

func TestProjectToolRefusesUnknownAndUnreadableAlike(t *testing.T) {
	e, _ := ssoEnv(t, ssoProjects(), mcpOn)
	off := setup(t, mcpOn)

	unknown := call(t, e, viaRoomctl("dev2"), "project", map[string]any{"project": "aaaaaaaa"})
	if !unknown.isError || unknown.code != "project_unknown" {
		t.Fatalf("unknown = %+v, want project_unknown", unknown)
	}
	for name, got := range map[string]toolCall{
		"unreadable by id":       call(t, e, viaRoomctl("dev2"), "project", map[string]any{"project": projectSSO}),
		"unreadable by umbrella": call(t, e, viaRoomctl("dev2"), "project", map[string]any{"project": "Smana/a#412"}),
		"unreadable closed":      call(t, e, viaRoomctl("dev2"), "project", map[string]any{"project": projectOld}),
		"missing umbrella":       call(t, e, viaRoomctl("dev1"), "project", map[string]any{"project": "Smana/a#999"}),
		"projects switched off":  call(t, off, viaRoomctl("dev1"), "project", map[string]any{"project": projectSSO}),
	} {
		t.Run(name, func(t *testing.T) {
			if !got.isError || got.code != "project_unknown" || got.text != unknown.text || got.agent != unknown.agent {
				t.Fatalf("got (%q, %q, %q), want identical (%q, %q, %q)", got.code, got.text, got.agent, unknown.code, unknown.text, unknown.agent)
			}
		})
	}
}

func TestProjectToolRefusesSponsoredPrincipal(t *testing.T) {
	f := &fakeProjects{items: []factoryv1.Project{testProject(projectSSO, "Smana/a", 412, factoryv1.ProjectOpen)}}
	var srv *Server
	e := setup(t, mcpOn, withSponsored(sponsoredP), projectsOn(f), func(s *Server, _ *fanout.Hub, _ *hubView) { srv = s })

	// Sponsored principal does not see project in tools/list and RPC refuses tools/call.
	if names := toolNames(t, e, bearer("slack-app")); strings.Contains(names, "project") {
		t.Fatalf("sponsored tools/list leaked project: %s", names)
	}
	_, out := rpc(t, e, bearer("slack-app"), "tools/call", map[string]any{"name": "project", "arguments": map[string]any{}})
	if rpcCode(out) != -32602 || !strings.Contains(fmt.Sprint(out["error"]), "unknown tool: project") {
		t.Fatalf("sponsored call = %v, want -32602 unknown tool", out)
	}

	// Direct invocation also refuses sponsored principals with project_unknown.
	sp := authn.Principal{ID: sponsoredP.ID, Sponsored: true}
	for name, raw := range map[string]string{"list": `{}`, "detail": `{"project":"` + projectSSO + `"}`} {
		t.Run("direct/"+name, func(t *testing.T) {
			if _, err := srv.projectTool(t.Context(), sp, json.RawMessage(raw)); !errors.Is(err, errProjectUnknown) {
				t.Fatalf("err = %v, want errProjectUnknown", err)
			}
		})
	}
}

func TestProjectToolRejectsUnauthenticated(t *testing.T) {
	e, _ := ssoEnv(t, ssoProjects(), mcpOn)
	if code, _ := rpc(t, e, header(""), "tools/call", map[string]any{"name": "project", "arguments": map[string]any{}}); code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", code)
	}
}
