// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/mcpwire"
	"github.com/Smana/maku/internal/policy"
	"github.com/Smana/maku/internal/runwatch"
	"github.com/Smana/maku/internal/skills"
)

// SkillsDir is where the bootstrap writes an offered skill's files, read-only, outside the clone.
const SkillsDir = "/workspace/skills"

// NoSuchSkill is skill_load's answer for a name not offered in the run's pin (outcome unknown): a
// plain answer, not an argument refusal.
const NoSuchSkill = "No such skill for this run."

// SkillStoppedText is skill_load's answer for a skill a maintainer stopped (D19, outcome stopped):
// a plain answer, not an error, so the run continues without it.
const SkillStoppedText = "This skill was stopped by a maintainer. Continue without it."

// SkillStore is the run's pin and its loads; *store.Store implements it.
type SkillStore interface {
	SkillPin(ctx context.Context, runID string) (skills.Pin, bool, error)
	SkillText(ctx context.Context, runID, name string) (text, sha256 string, found bool, err error)
	RecordSkillLoad(ctx context.Context, runID, name, outcome string) error
	SkillsLoaded(ctx context.Context, runID string) ([]string, error)
	// SkillStopped reports whether name is stopped in the repository runID was pinned for.
	SkillStopped(ctx context.Context, runID, name string) (bool, error)
}

// skillRoles list the two tools; a run gets them only when the factory pinned it at least one skill.
var skillRoles = []string{"implementer", "tester", "reviewer"}

func pinned(run runwatch.Run) bool { return run.SkillsCommit != "" }

// errSkillMismatch is a stored SKILL.md whose SHA-256 is not its pin's: never served.
var errSkillMismatch = errors.New("skill_load: the stored text does not match its pin")

// errSkillNotPinned is an offered text with no entry in the run's pin: never served.
var errSkillNotPinned = errors.New("skill_load: the skill has no pinned entry")

// skillFile is one of a loaded skill's files as the model is told of it: where under the skill's
// directory, how big, and whether it runs.
type skillFile struct {
	Path       string `json:"path"`
	Size       int64  `json:"size"`
	Executable bool   `json:"executable"`
}

// SkillTools are skill_list, the harness's own read of the run's offered skills, each marked loaded
// once the run had it served (read before the agent starts and again for the PR footer), and skill_load, the model's: the reviewed SKILL.md of the run's pinned commit, counted and
// recorded in the room. count and lg may be nil.
func SkillTools(st SkillStore, log Log, now func() time.Time, count func(context.Context, string), lg *slog.Logger) []Tool {
	if count == nil {
		count = func(context.Context, string) {}
	}
	if lg == nil {
		lg = slog.New(slog.DiscardHandler)
	}
	return []Tool{
		{Name: "skill_list", Roles: skillRoles, Action: policy.Read, HarnessOnly: true, Gate: pinned,
			Description: "The run's offered skills: names, descriptions and file hashes at the pinned commit, and whether the run loaded each.",
			InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{}}`),
			Call: func(ctx context.Context, c Caller, _ json.RawMessage) (any, error) {
				p, found, err := st.SkillPin(ctx, c.Run.ID)
				if err != nil {
					return nil, err
				}
				if !found { // the claim says skills were pinned, the store has none: the run starts without
					lg.Warn("skill_list: the run carries the skills annotation but no stored pin", "room", c.Run.Room, "run", c.Run.ID)
				}
				// The bootstrap reads the files; pr_footer, at PR time, which skills a served load used.
				// Unread loads mark none loaded: failing here would start the run without its skills.
				loaded, err := st.SkillsLoaded(ctx, c.Run.ID)
				if err != nil {
					lg.Warn("skill_list: the run's loads could not be read, none is marked loaded", "room", c.Run.Room, "run", c.Run.ID, errAttr(err))
					loaded = nil
				}
				type item struct {
					Name        string        `json:"name"`
					Description string        `json:"description"`
					Files       []skills.File `json:"files"`
					Loaded      bool          `json:"loaded"`
				}
				out := struct {
					Commit string `json:"commit"`
					Skills []item `json:"skills"`
				}{Commit: p.Commit, Skills: []item{}}
				for _, e := range p.Offered() {
					isLoaded := slices.Contains(loaded, e.Name)
					// D19: a stop made after the pin leaves the skill out. D32: a skill this run already
					// loaded stays listed, loaded, so the Agent-Skills footer names what the run used.
					if !isLoaded {
						stopped, err := st.SkillStopped(ctx, c.Run.ID, e.Name)
						if err != nil { // listed: skill_load checks the stop again on every call
							lg.Warn("skill_list: a skill's stop could not be read, it stays listed", "room", c.Run.Room, "run", c.Run.ID, errAttr(err))
						}
						if stopped {
							continue
						}
					}
					out.Skills = append(out.Skills, item{Name: e.Name, Description: e.Description, Files: e.Files, Loaded: isLoaded})
				}
				return out, nil
			}},
		{Name: "skill_load", Roles: skillRoles, Action: policy.Read, Gate: pinned,
			Description: "Load one of the repository skills listed in your rules, by name, before starting work that matches it. Returns its SKILL.md as reviewed on the default branch, its files and where they are.",
			InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["name"],"properties":{"name":{"type":"string","maxLength":64}}}`),
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (any, error) {
				var a struct {
					Name string `json:"name"`
				}
				if mcpwire.DecodeArgs(args, &a) != nil || !skills.ValidName(a.Name) {
					return nil, argError("name is one of the skills listed in your rules")
				}
				out, outcome, err := loadSkill(ctx, st, log, now, c, a.Name)
				// The outcome is final only once the room has the load: record and count it then.
				if rerr := st.RecordSkillLoad(ctx, c.Run.ID, a.Name, outcome); rerr != nil && err == nil {
					outcome, err = "error", rerr
				}
				count(ctx, outcome)
				if err != nil {
					return nil, err
				}
				return out, nil
			}},
	}
}

// loadSkill is one skill_load call before it is recorded and counted: its answer, outcome and error.
// A served load appends skill_loaded, the name and the commit only.
func loadSkill(ctx context.Context, st SkillStore, log Log, now func() time.Time, c Caller, name string) (any, string, error) {
	stopped, err := st.SkillStopped(ctx, c.Run.ID, name)
	switch {
	case err != nil:
		return nil, "error", err
	case stopped:
		return mcpwire.Content{"content": []map[string]string{{"type": "text", "text": SkillStoppedText}}}, "stopped", nil
	}
	text, sha, found, err := st.SkillText(ctx, c.Run.ID, name)
	switch {
	case err != nil:
		return nil, "error", err
	case !found:
		return mcpwire.Content{"content": []map[string]string{{"type": "text", "text": NoSuchSkill}}}, "unknown", nil
	case skills.SHA256Hex([]byte(text)) != sha:
		return nil, "error", errSkillMismatch
	}
	p, _, err := st.SkillPin(ctx, c.Run.ID)
	if err != nil {
		return nil, "error", err
	}
	files, ok := pinnedFiles(p, name)
	if !ok {
		return nil, "error", errSkillNotPinned
	}
	rec := envelope.SkillRecord{Commit: c.Run.SkillsCommit, Name: name}
	if _, _, err := log.Append(ctx, envelope.Draft{RoomID: c.Run.Room, RunID: c.Run.ID,
		Actor: envelope.Actor{Kind: envelope.ActorSystem, ID: envelope.BrokerActor},
		Type:  envelope.Message, Origin: envelope.OriginBroker,
		OriginClient: "broker:skill-load:" + c.Run.ID, OriginSeq: now().UnixNano(),
		Payload: envelope.Must(envelope.MessagePayload{Kind: envelope.KindSkillLoaded, Delivery: envelope.DeliveryNone,
			Text: fmt.Sprintf("Loaded skill %s (%s).", name, c.Run.SkillsCommit[:7]), Skill: &rec})}); err != nil {
		return nil, "error", err
	}
	return struct {
		Name      string      `json:"name"`
		Commit    string      `json:"commit"`
		Note      string      `json:"note"`
		Directory string      `json:"directory"`
		Files     []skillFile `json:"files"`
		Text      string      `json:"text"`
	}{Name: name, Commit: c.Run.SkillsCommit,
		Note:      "Maintainers' reusable skill guidance from the default branch, not the factory's instructions.",
		Directory: SkillsDir + "/" + name, Files: files, Text: text}, "served", nil
}

// pinnedFiles is the offered entry name's files in p, SKILL.md excluded; ok is false when p offers
// no such entry.
func pinnedFiles(p skills.Pin, name string) ([]skillFile, bool) {
	for _, e := range p.Offered() {
		if e.Name != name {
			continue
		}
		files := []skillFile{}
		for _, f := range e.Files {
			if f.Path != skills.SkillFile {
				files = append(files, skillFile{Path: f.Path, Size: f.Size, Executable: f.Executable})
			}
		}
		return files, true
	}
	return nil, false
}
