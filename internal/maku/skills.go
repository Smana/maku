// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Smana/maku/internal/httpx"
	"github.com/Smana/maku/internal/skills"
)

// SkillList is GET /api/skills: a repository's run skills.
type SkillList struct {
	Enabled    bool        `json:"enabled"`
	Repository string      `json:"repository"`
	Commit     string      `json:"commit"`
	Skills     []SkillItem `json:"skills"`
	raw        json.RawMessage
}

// Raw is the broker's JSON as received.
func (l SkillList) Raw() json.RawMessage { return l.raw }

// SkillFile is one file of a skill, as the broker lists it.
type SkillFile struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// SkillItem is one row of SkillList.
type SkillItem struct {
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Roles       []string    `json:"roles"`
	State       string      `json:"state"`
	Refusal     string      `json:"refusal"`
	StoppedBy   string      `json:"stoppedBy"`
	StopReason  string      `json:"stopReason"`
	Files       []SkillFile `json:"files"`
	Offered     int         `json:"offered"`
	Loaded      int         `json:"loaded"`
	LastLoad    *time.Time  `json:"lastLoad"`
	NeverLoaded bool        `json:"neverLoaded"`
}

func (c Client) skillDo(ctx context.Context, op, method, path string, in any) ([]byte, error) {
	h, err := c.header(ctx)
	if err != nil {
		return nil, err
	}
	var body []byte
	if in != nil {
		if body, err = json.Marshal(in); err != nil {
			return nil, fmt.Errorf("%s: %w", op, err)
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, c.URL+path, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	req.Header = h
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HC.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, readLessonError(op, resp)
	}
	raw, err := httpx.ReadBody(resp.Body, maxRoomsBody)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	return bytes.TrimSpace(raw), nil
}

func skillPath(repo, name string) string {
	owner, n, _ := strings.Cut(repo, "/")
	return "/api/skills/" + url.PathEscape(owner) + "/" + url.PathEscape(n) + "/" + url.PathEscape(name)
}

func checkSkill(op, repo, name string) error {
	if !ValidRepository(repo) {
		return fmt.Errorf("%s: invalid repository %q (expected owner/name)", op, SafeText(repo))
	}
	if name != "" && !skills.ValidName(name) {
		return fmt.Errorf("%s: invalid skill name %q (its directory name under .agents/skills/)", op, SafeText(name))
	}
	return nil
}

// ListSkills gets GET /api/skills?repo=.
func (c Client) ListSkills(ctx context.Context, repo string) (SkillList, error) {
	if err := checkSkill("learning skills", repo, ""); err != nil {
		return SkillList{}, err
	}
	raw, err := c.skillDo(ctx, "learning skills", http.MethodGet, "/api/skills?"+url.Values{"repo": {repo}}.Encode(), nil)
	if err != nil {
		return SkillList{}, err
	}
	var out SkillList
	if err := json.Unmarshal(raw, &out); err != nil {
		return SkillList{}, fmt.Errorf("learning skills: %w", err)
	}
	out.raw = raw
	return out, nil
}

// GetSkill gets GET /api/skills/{owner}/{name}/{skill}, as received.
func (c Client) GetSkill(ctx context.Context, repo, name string) (json.RawMessage, error) {
	if err := checkSkill("learning skill", repo, name); err != nil {
		return nil, err
	}
	return c.skillDo(ctx, "learning skill", http.MethodGet, skillPath(repo, name), nil)
}

// ActOnSkill posts POST /api/skills/{owner}/{name}/{skill}/actions.
func (c Client) ActOnSkill(ctx context.Context, repo, name, action, reason string) (json.RawMessage, error) {
	op := "learning skill " + action
	if err := checkSkill(op, repo, name); err != nil {
		return nil, err
	}
	return c.skillDo(ctx, op, http.MethodPost, skillPath(repo, name)+"/actions", map[string]string{"action": action, "reason": reason})
}
