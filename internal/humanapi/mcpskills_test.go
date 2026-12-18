// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/Smana/maku/internal/fanout"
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

// rpcModern sends one 2026-07-28 request: the revision, the client and its capabilities in _meta,
// mirrored in the headers the transport requires.
func rpcModern(t *testing.T, e env, h http.Header, method string, params, clientCaps map[string]any) (int, map[string]any) {
	t.Helper()
	if params == nil {
		params = map[string]any{}
	}
	if clientCaps == nil {
		clientCaps = map[string]any{}
	}
	meta := modernMeta("2026-07-28")
	meta[mcpwire.MetaClientCapabilities] = clientCaps
	params["_meta"] = meta
	h = h.Clone()
	h.Set("MCP-Protocol-Version", "2026-07-28")
	h.Set("Mcp-Method", method)
	if uri, ok := params["uri"].(string); ok && method == "resources/read" {
		h.Set("Mcp-Name", uri)
	}
	return rpc(t, e, h, method, params)
}

// readResult is a resources/read result.
type readResult struct {
	ResultType string `json:"resultType"`
	Contents   []struct {
		URI      string `json:"uri"`
		MimeType string `json:"mimeType"`
		Text     string `json:"text"`
	} `json:"contents"`
	TTL        int    `json:"ttlMs"`
	CacheScope string `json:"cacheScope"`
}

// What a host does before it loads a skill: every file of the manifest reads back with the size and
// the digest the manifest promised, on both generations.
func TestEverySkillFileReadsBackAsItsManifestSays(t *testing.T) {
	e := setup(t, mcpOn)
	h := viaRoomctl("dev")
	var list struct {
		Skills []skillWire `json:"skills"`
	}
	_, out := rpc(t, e, h, "skills/list", map[string]any{})
	resultInto(t, out, &list)
	for gen, read := range map[string]func(uri string) map[string]any{
		"2025-11-25": func(uri string) map[string]any {
			_, out := rpc(t, e, h, "resources/read", map[string]any{"uri": uri})
			return out
		},
		"2026-07-28": func(uri string) map[string]any {
			_, out := rpcModern(t, e, h, "resources/read", map[string]any{"uri": uri}, nil)
			return out
		},
	} {
		t.Run(gen, func(t *testing.T) {
			for _, r := range list.Skills[0].Resources {
				var res readResult
				resultInto(t, read(r.URI), &res)
				wantMime := "text/plain"
				if strings.HasSuffix(r.URI, ".md") {
					wantMime = "text/markdown"
				}
				if len(res.Contents) != 1 || res.Contents[0].URI != r.URI || res.Contents[0].MimeType != wantMime {
					t.Fatalf("%s: %+v", r.URI, res)
				}
				sum := sha256.Sum256([]byte(res.Contents[0].Text))
				if len(res.Contents[0].Text) != r.Size || "sha256:"+hex.EncodeToString(sum[:]) != r.Digest {
					t.Errorf("%s: the bytes read do not match the manifest", r.URI)
				}
				if res.ResultType != "complete" || res.TTL != mcpwire.ListTTLMs || res.CacheScope != "private" {
					t.Errorf("%s: %+v", r.URI, res)
				}
			}
		})
	}
	var first readResult
	_, out = rpc(t, e, h, "resources/read", map[string]any{"uri": skillMD})
	resultInto(t, out, &first)
	if !strings.HasPrefix(first.Contents[0].Text, "---\nname: maku-handoff\n") || strings.Contains(first.Contents[0].Text, "{{VERSION}}") {
		t.Errorf("SKILL.md as served:\n%.200s", first.Contents[0].Text)
	}
}

func TestResourcesReadRefusals(t *testing.T) {
	e := setup(t, mcpOn, withSponsored(sponsoredP))
	for name, c := range map[string]struct {
		h      http.Header
		params any
	}{
		"a file outside the manifest":           {viaRoomctl("dev"), map[string]any{"uri": "skill://maku-handoff/../../etc/passwd"}},
		"another scheme":                        {viaRoomctl("dev"), map[string]any{"uri": "file:///etc/passwd"}},
		"the slash command is not in the skill": {viaRoomctl("dev"), map[string]any{"uri": "skill://maku-handoff/commands/maku.md"}},
		"no uri":                                {viaRoomctl("dev"), map[string]any{}},
		"a sponsored principal":                 {bearer("slack-app"), map[string]any{"uri": skillMD}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, out := rpc(t, e, c.h, "resources/read", c.params); rpcCode(out) != -32602 {
				t.Fatalf("%v", out)
			}
		})
	}
	for name, c := range map[string]struct {
		h    http.Header
		want int
	}{
		"anonymous":     {header(""), http.StatusUnauthorized},
		"a web session": {header("dev"), http.StatusForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			if code, out := rpc(t, e, c.h, "resources/read", map[string]any{"uri": skillMD}); code != c.want || out["result"] != nil {
				t.Fatalf("%d %v", code, out)
			}
		})
	}
}

// A client that sees resources declared may list them: the skill's files, and no template.
func TestResourcesList(t *testing.T) {
	e := setup(t, mcpOn, withSponsored(sponsoredP))
	names := func(h http.Header) []string {
		var res struct {
			Resources []struct {
				URI, Name, MimeType string
			} `json:"resources"`
		}
		_, out := rpc(t, e, h, "resources/list", map[string]any{})
		resultInto(t, out, &res)
		got := []string{}
		for _, r := range res.Resources {
			wantMime := "text/plain"
			if strings.HasSuffix(r.URI, ".md") {
				wantMime = "text/markdown"
			}
			if r.Name == "" || r.MimeType != wantMime {
				t.Errorf("%+v", r)
			}
			got = append(got, r.URI)
		}
		return got
	}
	want := []string{skillMD, "skill://maku-handoff/agents/openai.yaml", "skill://maku-handoff/references/issue-template.md"}
	if got := names(viaRoomctl("dev")); !reflect.DeepEqual(got, want) {
		t.Fatalf("%v, want %v", got, want)
	}
	if got := names(bearer("slack-app")); len(got) != 0 {
		t.Fatalf("a sponsored principal lists %v", got)
	}
	var tpl struct {
		Templates []any `json:"resourceTemplates"`
	}
	_, out := rpc(t, e, viaRoomctl("dev"), "resources/templates/list", map[string]any{})
	resultInto(t, out, &tpl)
	if tpl.Templates == nil || len(tpl.Templates) != 0 {
		t.Fatalf("%v", out)
	}
}

// 2026-07-28 mirrors params.uri in Mcp-Name: a header that names another file is refused before
// anything is read.
func TestResourcesReadHeaderMustNameTheSameFile(t *testing.T) {
	e := setup(t, mcpOn)
	h := viaRoomctl("dev", "MCP-Protocol-Version", "2026-07-28", "Mcp-Method", "resources/read", "Mcp-Name", "skill://maku-handoff/references/issue-template.md")
	code, out := rpc(t, e, h, "resources/read", map[string]any{"uri": skillMD, "_meta": modernMeta("2026-07-28")})
	if code != http.StatusBadRequest || rpcCode(out) != -32020 {
		t.Fatalf("%d %v, want 400 and HeaderMismatch", code, out)
	}
}

// skillCaps reads a capabilities object: whether it declares resources, and the skills extension.
func skillCaps(t *testing.T, res map[string]any) (resources, extension bool) {
	t.Helper()
	caps, ok := res["capabilities"].(map[string]any)
	if !ok {
		t.Fatalf("no capabilities: %v", res)
	}
	_, resources = caps["resources"]
	ext, _ := caps["extensions"].(map[string]any)
	settings, extension := ext["io.modelcontextprotocol/skills"].(map[string]any)
	if extension && len(settings) != 0 {
		t.Errorf("the settings object declares %v, want it empty: no directoryRead", settings)
	}
	return resources, extension
}

// The initialize generations have no official extensions field: the broker answers it only to a
// client that sent it.
func TestInitializeDeclaresSkillsToAClientThatDoes(t *testing.T) {
	e := setup(t, mcpOn, withSponsored(sponsoredP))
	declared := map[string]any{"extensions": map[string]any{"io.modelcontextprotocol/skills": map[string]any{}}}
	for name, c := range map[string]struct {
		h    http.Header
		caps map[string]any
		want bool
	}{
		"a client that declares it":         {viaRoomctl("dev"), declared, true},
		"a client that declares nothing":    {viaRoomctl("dev"), map[string]any{}, false},
		"a client with another extension":   {viaRoomctl("dev"), map[string]any{"extensions": map[string]any{"io.modelcontextprotocol/ui": map[string]any{}}}, false},
		"a sponsored principal declares it": {bearer("slack-app"), declared, false},
	} {
		t.Run(name, func(t *testing.T) {
			_, out := rpc(t, e, c.h, "initialize", map[string]any{"protocolVersion": "2025-11-25", "capabilities": c.caps})
			res, _ := out["result"].(map[string]any)
			if resources, ext := skillCaps(t, res); resources != c.want || ext != c.want {
				t.Fatalf("resources %v, extension %v, want both %v", resources, ext, c.want)
			}
		})
	}
}

// 2026-07-28: the extension obliges the server to declare on server/discover, whatever the client
// sent, and the instructions are the ones initialize serves.
func TestDiscoverDeclaresSkillsAndCarriesTheInstructions(t *testing.T) {
	e := setup(t, mcpOn, withSponsored(sponsoredP))
	for name, c := range map[string]struct {
		h            http.Header
		want         bool
		instructions string
	}{
		"a developer":           {viaRoomctl("dev"), true, mcpwire.Instructions},
		"a sponsored principal": {bearer("slack-app"), false, sponsoredInstructions},
	} {
		t.Run(name, func(t *testing.T) {
			_, out := rpcModern(t, e, c.h, "server/discover", nil, nil)
			res, ok := out["result"].(map[string]any)
			if !ok {
				t.Fatalf("%v", out)
			}
			if resources, ext := skillCaps(t, res); resources != c.want || ext != c.want {
				t.Errorf("resources %v, extension %v, want both %v", resources, ext, c.want)
			}
			if res["instructions"] != c.instructions {
				t.Errorf("instructions = %v", res["instructions"])
			}
		})
	}
}

// Slice 1 traces the whole method switch (and counts tools/call only): skills/list, skills/get and
// resources/read each emit their own server span.
func TestSkillReadsAreTraced(t *testing.T) {
	spans := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(spans))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })
	e := setup(t, mcpOn, func(s *Server, _ *fanout.Hub, _ *hubView) { s.MCPObserver.Tracer = tp.Tracer("test") })
	h := viaRoomctl("dev")

	rpc(t, e, h, "skills/list", map[string]any{})
	rpc(t, e, h, "skills/get", map[string]any{"uri": skillMD})
	rpc(t, e, h, "resources/read", map[string]any{"uri": skillMD})

	var names []string
	for _, sp := range spans.GetSpans() {
		names = append(names, sp.Name)
	}
	want := []string{"mcp skills/list", "mcp skills/get", "mcp resources/read"}
	if !slices.Equal(names, want) {
		t.Fatalf("spans = %q, want %q", names, want)
	}
}
