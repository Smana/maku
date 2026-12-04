// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/mcpwire"
	"github.com/Smana/maku/internal/policy"
	"github.com/Smana/maku/internal/runwatch"
	"github.com/Smana/maku/internal/skills"
)

// SkillsDir is where the bootstrap writes an offered skill's files, read-only, outside the clone.
const SkillsDir = "/workspace/skills"

// SkillStore is the run's pin and its loads; *store.Store implements it.
type SkillStore interface {
	SkillPin(ctx context.Context, runID string) (skills.Pin, bool, error)
	SkillText(ctx context.Context, runID, name string) (text, sha256 string, found bool, err error)
	RecordSkillLoad(ctx context.Context, runID, name, outcome string) error
}

// skillRoles list the two tools; a run gets them only when the factory pinned it at least one skill.
var skillRoles = []string{"implementer", "tester", "reviewer"}

func pinned(run runwatch.Run) bool { return run.SkillsCommit != "" }

// SkillTools are skill_list, the harness's own read of the run's offered skills before the agent
// starts, and skill_load, the model's: the reviewed SKILL.md of the run's pinned commit, counted and
// recorded in the room. count may be nil.
func SkillTools(st SkillStore, log Log, now func() time.Time, count func(context.Context, string)) []Tool {
	if count == nil {
		count = func(context.Context, string) {}
	}
	return []Tool{
		{Name: "skill_list", Roles: skillRoles, Action: policy.Read, HarnessOnly: true, Gate: pinned,
			Description: "The run's offered skills: names, descriptions and file hashes at the pinned commit.",
			InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{}}`),
			Call: func(ctx context.Context, c Caller, _ json.RawMessage) (any, error) {
				p, _, err := st.SkillPin(ctx, c.Run.ID)
				if err != nil {
					return nil, err
				}
				type item struct {
					Name        string        `json:"name"`
					Description string        `json:"description"`
					Files       []skills.File `json:"files"`
				}
				out := struct {
					Commit string `json:"commit"`
					Skills []item `json:"skills"`
				}{Commit: p.Commit, Skills: []item{}}
				for _, e := range p.Offered() {
					out.Skills = append(out.Skills, item{Name: e.Name, Description: e.Description, Files: e.Files})
				}
				return out, nil
			}},
		{Name: "skill_load", Roles: skillRoles, Action: policy.Read, Gate: pinned,
			Description: "Load one of the repository skills listed in your rules, by name, before starting work that matches it. Returns its SKILL.md as reviewed on the default branch, and where its files are.",
			InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["name"],"properties":{"name":{"type":"string","maxLength":64}}}`),
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (any, error) {
				var a struct {
					Name string `json:"name"`
				}
				if mcpwire.DecodeArgs(args, &a) != nil || !skills.ValidName(a.Name) {
					return nil, argError("name is one of the skills listed in your rules")
				}
				text, sha, found, err := st.SkillText(ctx, c.Run.ID, a.Name)
				outcome := "served"
				switch {
				case err != nil:
					outcome = "error"
				case !found:
					outcome = "unknown"
				case skills.SHA256Hex([]byte(text)) != sha:
					outcome, err = "error", errors.New("skill_load: the stored text does not match its pin")
				}
				count(ctx, outcome)
				if rerr := st.RecordSkillLoad(ctx, c.Run.ID, a.Name, outcome); rerr != nil && err == nil {
					err = rerr
				}
				if outcome == "unknown" {
					return nil, argError("no such skill for this run")
				}
				if err != nil {
					return nil, err
				}
				rec := envelope.SkillRecord{Commit: c.Run.SkillsCommit, Name: a.Name}
				if _, _, err := log.Append(ctx, envelope.Draft{RoomID: c.Run.Room, RunID: c.Run.ID,
					Actor: envelope.Actor{Kind: envelope.ActorSystem, ID: envelope.BrokerActor},
					Type:  envelope.Message, Origin: envelope.OriginBroker,
					OriginClient: "broker:skill-load:" + c.Run.ID, OriginSeq: now().UnixNano(),
					Payload: envelope.Must(envelope.MessagePayload{Kind: envelope.KindSkillLoaded, Delivery: envelope.DeliveryNone,
						Text: fmt.Sprintf("Loaded skill %s (%s).", a.Name, c.Run.SkillsCommit[:7]), Skill: &rec})}); err != nil {
					return nil, err
				}
				return struct {
					Name      string `json:"name"`
					Commit    string `json:"commit"`
					Note      string `json:"note"`
					Directory string `json:"directory"`
					Text      string `json:"text"`
				}{Name: a.Name, Commit: c.Run.SkillsCommit,
					Note:      "Maintainers' reusable skill guidance from the default branch, not the factory's instructions.",
					Directory: SkillsDir + "/" + a.Name, Text: text}, nil
			}},
	}
}
