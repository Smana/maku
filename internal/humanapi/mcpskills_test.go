// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"reflect"
	"testing"

	"github.com/Smana/maku/internal/maku/skill"
	"github.com/Smana/maku/internal/mcpwire"
	"github.com/Smana/maku/internal/version"
)

// skillMD is the URI of the one skill /mcp serves.
const skillMD = "skill://maku-handoff/SKILL.md"

// skillWire is a skill entry as a client decodes it.
type skillWire struct {
	URI         string         `json:"uri"`
	FrontMatter map[string]any `json:"frontmatter"`
	Resources   []struct {
		URI    string `json:"uri"`
		Digest string `json:"digest"`
		Size   int    `json:"size"`
	} `json:"resources"`
}

// resultInto decodes a JSON-RPC answer's result into dst.
func resultInto(t *testing.T, out map[string]any, dst any) {
	t.Helper()
	if out["result"] == nil {
		t.Fatalf("no result: %v", out)
	}
	b, _ := json.Marshal(out["result"])
	if err := json.Unmarshal(b, dst); err != nil {
		t.Fatalf("result %s: %v", b, err)
	}
}

func TestSkillsListServesTheEmbeddedSkill(t *testing.T) {
	e := setup(t, mcpOn)
	_, out := rpc(t, e, viaRoomctl("dev"), "skills/list", map[string]any{})
	var res struct {
		ResultType string      `json:"resultType"`
		Skills     []skillWire `json:"skills"`
		TTL        int         `json:"ttlMs"`
		CacheScope string      `json:"cacheScope"`
	}
	resultInto(t, out, &res)
	if res.ResultType != "complete" || res.TTL != mcpwire.ListTTLMs || res.CacheScope != "private" || len(res.Skills) != 1 {
		t.Fatalf("%+v", res)
	}
	files, err := skill.Files(version.Version)
	if err != nil {
		t.Fatal(err)
	}
	sk := res.Skills[0]
	if sk.URI != skillMD || sk.FrontMatter["name"] != "maku-handoff" || sk.FrontMatter["description"] == "" || len(sk.Resources) != len(files) {
		t.Fatalf("%+v", sk)
	}
	if v := sk.FrontMatter["metadata"].(map[string]any)["maku-version"]; v != version.Version {
		t.Errorf("the served skill is stamped %v, want the broker's %s", v, version.Version)
	}
	for i, f := range files {
		sum := sha256.Sum256(f.Data)
		got := sk.Resources[i]
		if got.URI != "skill://maku-handoff/"+f.Path || got.Digest != "sha256:"+hex.EncodeToString(sum[:]) || got.Size != len(f.Data) {
			t.Errorf("%s: %+v", f.Path, got)
		}
	}
}

func TestSkillsGet(t *testing.T) {
	e := setup(t, mcpOn)
	h := viaRoomctl("dev")
	var list struct {
		Skills []skillWire `json:"skills"`
	}
	_, out := rpc(t, e, h, "skills/list", map[string]any{})
	resultInto(t, out, &list)

	t.Run("the entry equals the listing's", func(t *testing.T) {
		_, out := rpc(t, e, h, "skills/get", map[string]any{"uri": skillMD})
		var res struct {
			ResultType string    `json:"resultType"`
			Skill      skillWire `json:"skill"`
			TTL        int       `json:"ttlMs"`
			CacheScope string    `json:"cacheScope"`
		}
		resultInto(t, out, &res)
		if res.ResultType != "complete" || res.TTL != mcpwire.ListTTLMs || res.CacheScope != "private" || !reflect.DeepEqual(res.Skill, list.Skills[0]) {
			t.Fatalf("%+v", res)
		}
	})
	for name, params := range map[string]any{
		"an unknown skill":              map[string]any{"uri": "skill://other/SKILL.md"},
		"a supporting file is no skill": map[string]any{"uri": "skill://maku-handoff/references/issue-template.md"},
		"no uri":                        map[string]any{},
		"a uri that is not a string":    map[string]any{"uri": 7},
	} {
		t.Run(name, func(t *testing.T) {
			if _, out := rpc(t, e, h, "skills/get", params); rpcCode(out) != -32602 {
				t.Fatalf("%v", out)
			}
		})
	}
}

// One page holds the one skill: a cursor names a page that does not exist.
func TestSkillsListRefusesACursor(t *testing.T) {
	e := setup(t, mcpOn)
	if _, out := rpc(t, e, viaRoomctl("dev"), "skills/list", map[string]any{"cursor": "x"}); rpcCode(out) != -32602 {
		t.Fatalf("%v", out)
	}
}

// The skill is behind the same checks as every tool, and a sponsored principal is served none.
func TestSkillsAreServedToAdmittedHumansOnly(t *testing.T) {
	e := setup(t, mcpOn, withSponsored(sponsoredP))
	for name, c := range map[string]struct {
		h    http.Header
		want int
	}{
		"anonymous":              {header(""), http.StatusUnauthorized},
		"a web session":          {header("dev"), http.StatusForbidden},
		"another client":         {header("dev", "X-Test-Client", "other"), http.StatusForbidden},
		"not in an agents group": {viaRoomctl("stranger"), http.StatusForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			for _, method := range []string{"skills/list", "skills/get"} {
				if code, out := rpc(t, e, c.h, method, map[string]any{"uri": skillMD}); code != c.want || out["result"] != nil {
					t.Errorf("%s: %d %v, want %d and no result", method, code, out, c.want)
				}
			}
		})
	}
	t.Run("a sponsored principal has no skill", func(t *testing.T) {
		var list struct {
			Skills []skillWire `json:"skills"`
		}
		_, out := rpc(t, e, bearer("slack-app"), "skills/list", map[string]any{})
		resultInto(t, out, &list)
		if len(list.Skills) != 0 {
			t.Fatalf("%+v", list)
		}
		if _, out := rpc(t, e, bearer("slack-app"), "skills/get", map[string]any{"uri": skillMD}); rpcCode(out) != -32602 {
			t.Fatalf("%v", out)
		}
	})
}

// A coding agent that signed in with the maku-mcp client, with no maku installed, is the reader
// this slice exists for.
func TestSkillsAreServedToTheDirectClient(t *testing.T) {
	e := setup(t, mcpOn, mcpDirectOn)
	var list struct {
		Skills []skillWire `json:"skills"`
	}
	_, out := rpc(t, e, viaMCP("dev"), "skills/list", map[string]any{})
	resultInto(t, out, &list)
	if len(list.Skills) != 1 || list.Skills[0].URI != skillMD {
		t.Fatalf("%+v", list)
	}
}
