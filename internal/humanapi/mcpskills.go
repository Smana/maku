// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/maku/skill"
	"github.com/Smana/maku/internal/mcpwire"
	"github.com/Smana/maku/internal/version"
)

// Skills over MCP (the io.modelcontextprotocol/skills extension, beta): /mcp serves the maku-handoff
// skill embedded in this binary, so a client that connected with no maku installed reads the same
// guidance maku setup writes, and one that matches this broker. The manifest is built per request
// from the embedded files: nothing is cached, and nothing a caller sends chooses a file.

// skillsExtension is the extension's identifier in a capabilities object.
const skillsExtension = "io.modelcontextprotocol/skills"

// skillResource is one file of a skill's manifest: the digest and the size are of the bytes
// resources/read serves.
type skillResource struct {
	URI    string `json:"uri"`
	Digest string `json:"digest"`
	Size   int    `json:"size"`
}

// skillEntry is a skill as skills/list and skills/get answer it.
type skillEntry struct {
	URI         string          `json:"uri"`
	FrontMatter map[string]any  `json:"frontmatter"`
	Resources   []skillResource `json:"resources"`
}

// servedSkill is a skill as one request serves it: its entry, and its files by URI.
type servedSkill struct {
	entry skillEntry
	data  map[string][]byte
}

// skillURI is the resource URI of the skill's file at path.
func skillURI(path string) string { return "skill://" + skill.Name + "/" + path }

// loadSkill is the embedded skill, stamped with this broker's version.
func loadSkill() (servedSkill, error) {
	files, err := skill.Files(version.Version)
	if err != nil {
		return servedSkill{}, err
	}
	out := servedSkill{entry: skillEntry{URI: skillURI("SKILL.md"), Resources: []skillResource{}}, data: map[string][]byte{}}
	for _, f := range files {
		sum := sha256.Sum256(f.Data)
		uri := skillURI(f.Path)
		out.entry.Resources = append(out.entry.Resources, skillResource{URI: uri, Digest: "sha256:" + hex.EncodeToString(sum[:]), Size: len(f.Data)})
		out.data[uri] = f.Data
	}
	md, ok := out.data[out.entry.URI]
	if !ok {
		return servedSkill{}, errors.New("the embedded skill has no SKILL.md")
	}
	if out.entry.FrontMatter, err = skill.FrontMatter(md); err != nil {
		return servedSkill{}, err
	}
	return out, nil
}

// skills is what p is served: the one skill for a human, none for a sponsored principal, which has
// no developer to guide (as it has no prompt). false means the request was answered with an error.
func (s *Server) skills(w http.ResponseWriter, req mcpwire.Request, p authn.Principal) ([]servedSkill, bool) {
	if p.Sponsored {
		return nil, true
	}
	sk, err := loadSkill()
	if err != nil {
		s.log().Error("mcp skill unreadable", "err", err)
		mcpwire.Write(w, req.ID, nil, &mcpwire.Error{Code: mcpwire.InternalError, Message: "unavailable: try again later"})
		return nil, false
	}
	return []servedSkill{sk}, true
}

// cacheable marks res as a complete result a client may keep as long as any list of /mcp, for this
// caller only: what is listed depends on who asks. The extension requires the three fields, so they
// are written on both generations, here and not by mcpwire.WriteList.
func cacheable(res map[string]any) map[string]any {
	res["resultType"], res["ttlMs"], res["cacheScope"] = "complete", mcpwire.ListTTLMs, "private"
	return res
}

// uriParam is a request's params.uri; false means it was missing and the request was refused.
func uriParam(w http.ResponseWriter, req mcpwire.Request, method string) (string, bool) {
	var g struct {
		URI string `json:"uri"`
	}
	if len(req.Params) == 0 || json.Unmarshal(req.Params, &g) != nil || g.URI == "" {
		mcpwire.Write(w, req.ID, nil, &mcpwire.Error{Code: mcpwire.InvalidParams, Message: method + " takes {uri}"})
		return "", false
	}
	return g.URI, true
}

// firstPage refuses a cursor: every list here fits one page, so no cursor was ever handed out.
func firstPage(w http.ResponseWriter, req mcpwire.Request) bool {
	var g struct {
		Cursor string `json:"cursor"`
	}
	if (len(req.Params) > 0 && json.Unmarshal(req.Params, &g) != nil) || g.Cursor != "" {
		mcpwire.Write(w, req.ID, nil, &mcpwire.Error{Code: mcpwire.InvalidParams, Message: "invalid cursor"})
		return false
	}
	return true
}

// mcpSkillsList is skills/list: every skill the caller is served, each with its whole manifest.
func (s *Server) mcpSkillsList(w http.ResponseWriter, req mcpwire.Request, p authn.Principal) {
	if !firstPage(w, req) {
		return
	}
	served, ok := s.skills(w, req, p)
	if !ok {
		return
	}
	entries := []skillEntry{}
	for _, sk := range served {
		entries = append(entries, sk.entry)
	}
	mcpwire.Write(w, req.ID, cacheable(map[string]any{"skills": entries}), nil)
}

// mcpSkillsGet is skills/get: the entry of the skill whose SKILL.md is params.uri. A URI the caller
// is not served is invalid params, whatever the reason: the answer never says a skill exists.
func (s *Server) mcpSkillsGet(w http.ResponseWriter, req mcpwire.Request, p authn.Principal) {
	uri, ok := uriParam(w, req, "skills/get")
	if !ok {
		return
	}
	served, ok := s.skills(w, req, p)
	if !ok {
		return
	}
	for _, sk := range served {
		if sk.entry.URI == uri {
			mcpwire.Write(w, req.ID, cacheable(map[string]any{"skill": sk.entry}), nil)
			return
		}
	}
	mcpwire.Write(w, req.ID, nil, &mcpwire.Error{Code: mcpwire.InvalidParams, Message: "no such skill"})
}

// resourceContent is one resources/read content: text when the bytes are UTF-8, which every file of
// the skill is today, else a base64 blob, so a binary file added later is still served as its
// manifest says.
func resourceContent(uri string, b []byte) map[string]any {
	c := map[string]any{"uri": uri, "mimeType": "application/octet-stream"}
	switch {
	case !utf8.Valid(b):
		c["blob"] = base64.StdEncoding.EncodeToString(b)
		return c
	case strings.HasSuffix(uri, ".md"):
		c["mimeType"] = "text/markdown"
	default:
		c["mimeType"] = "text/plain"
	}
	c["text"] = string(b)
	return c
}

// mcpResourcesRead is resources/read: one file of a skill the caller is served, looked up by its
// exact URI in the manifest. Nothing is resolved from the URI, so no path in it can leave the skill.
func (s *Server) mcpResourcesRead(w http.ResponseWriter, req mcpwire.Request, p authn.Principal) {
	uri, ok := uriParam(w, req, "resources/read")
	if !ok {
		return
	}
	served, ok := s.skills(w, req, p)
	if !ok {
		return
	}
	for _, sk := range served {
		if b, found := sk.data[uri]; found {
			mcpwire.Write(w, req.ID, cacheable(map[string]any{"contents": []map[string]any{resourceContent(uri, b)}}), nil)
			return
		}
	}
	mcpwire.Write(w, req.ID, nil, &mcpwire.Error{Code: mcpwire.InvalidParams, Message: "no such resource"})
}

// mcpResourcesList is resources/list: the files of the skills the caller is served, in manifest
// order. To a client without the skills extension they are ordinary resources.
func (s *Server) mcpResourcesList(w http.ResponseWriter, req mcpwire.Request, p authn.Principal) {
	if !firstPage(w, req) {
		return
	}
	served, ok := s.skills(w, req, p)
	if !ok {
		return
	}
	list := []map[string]any{}
	for _, sk := range served {
		for _, r := range sk.entry.Resources {
			c := resourceContent(r.URI, sk.data[r.URI])
			list = append(list, map[string]any{"uri": r.URI, "name": strings.TrimPrefix(r.URI, "skill://"), "mimeType": c["mimeType"], "size": r.Size})
		}
	}
	mcpwire.Write(w, req.ID, cacheable(map[string]any{"resources": list}), nil)
}

// declaresSkills is whether a client's capabilities name the extension: initialize's
// params.capabilities, or a request's _meta["io.modelcontextprotocol/clientCapabilities"].
func declaresSkills(caps json.RawMessage) bool {
	var c struct {
		Extensions map[string]json.RawMessage `json:"extensions"`
	}
	if json.Unmarshal(caps, &c) != nil {
		return false
	}
	_, ok := c.Extensions[skillsExtension]
	return ok
}

// addSkillCaps declares on caps what serving the skill takes: the resources capability and the
// extension, its settings empty (no directoryRead). A sponsored principal is served no skill, so
// nothing is declared to it. An extensions object another slice already put on caps is kept.
func addSkillCaps(caps map[string]any, p authn.Principal) {
	if p.Sponsored {
		return
	}
	caps["resources"] = map[string]any{}
	ext, _ := caps["extensions"].(map[string]any)
	if ext == nil {
		ext = map[string]any{}
	}
	ext[skillsExtension] = map[string]any{}
	caps["extensions"] = ext
}
