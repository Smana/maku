// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/policy"
	"github.com/Smana/maku/internal/skills"
)

type fakeSkillStore struct {
	pin   skills.Pin
	texts map[string]string
	loads []string
}

func (f *fakeSkillStore) SkillPin(_ context.Context, _ string) (skills.Pin, bool, error) {
	return f.pin, f.pin.Outcome != "", nil
}

func (f *fakeSkillStore) SkillText(_ context.Context, _, name string) (string, string, bool, error) {
	t, ok := f.texts[name]
	return t, skills.SHA256Hex([]byte(t)), ok, nil
}

func (f *fakeSkillStore) RecordSkillLoad(_ context.Context, _, name, outcome string) error {
	f.loads = append(f.loads, name+" "+outcome)
	return nil
}

func skillsCaller() Caller {
	c := impl
	c.Run.SkillsCommit = strings.Repeat("a", 40)
	return c
}

func TestSkillToolsAreServedToAPinnedRunOnly(t *testing.T) {
	tools := SkillTools(&fakeSkillStore{}, &memLog{}, time.Now, nil)
	list, load := tool(tools, "skill_list"), tool(tools, "skill_load")
	if !list.HarnessOnly || list.Action != policy.Read || load.HarnessOnly || load.Action != policy.Read {
		t.Fatalf("list %+v load %+v", list, load)
	}
	if load.servedTo(impl.Run, false) || list.servedTo(impl.Run, true) {
		t.Fatal("served to a run with no pinned skill")
	}
	if !load.servedTo(skillsCaller().Run, false) || !list.servedTo(skillsCaller().Run, true) || list.servedTo(skillsCaller().Run, false) {
		t.Fatal("skill_load is the model's, skill_list the harness's")
	}
	triager := skillsCaller()
	triager.Run.Role = "triager"
	if load.servedTo(triager.Run, false) {
		t.Fatal("served to a triager")
	}
}

func TestSkillListAnswersTheOfferedSkills(t *testing.T) {
	text := "---\nname: a\ndescription: d\nmetadata:\n  maku-roles: implementer\n---\n"
	st := &fakeSkillStore{pin: skills.Pin{Commit: strings.Repeat("a", 40), Outcome: "pinned", Entries: []skills.Entry{
		{Name: "a", Description: "Use for a.", Offered: true, SHA256: skills.SHA256Hex([]byte(text)), Files: []skills.File{{Path: "run.sh", Size: 3, SHA256: strings.Repeat("b", 64)}}},
		{Name: "big", Refusal: "file_too_large"},
	}}}
	out, err := tool(SkillTools(st, &memLog{}, time.Now, nil), "skill_list").Call(t.Context(), skillsCaller(), json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(out)
	if !strings.Contains(string(got), `"name":"a"`) || strings.Contains(string(got), "big") || !strings.Contains(string(got), `"commit":"`+strings.Repeat("a", 40)) {
		t.Fatalf("%s", got)
	}
}

func TestSkillLoad(t *testing.T) {
	text := "---\nname: a\ndescription: d\nmetadata:\n  maku-roles: implementer\n---\nRun scripts/check.sh.\n"
	for _, tc := range []struct {
		name, args, wantLoad string
		wantErr              bool
		wantEvent            bool
	}{
		{"served", `{"name":"a"}`, "a served", false, true},
		{"not in the pin", `{"name":"b"}`, "b unknown", true, false},
		{"a name that is not one", `{"name":"../a"}`, "", true, false},
		{"an extra argument", `{"name":"a","run":"x"}`, "", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := &fakeSkillStore{pin: skills.Pin{Commit: strings.Repeat("a", 40), Outcome: "pinned"}, texts: map[string]string{"a": text}}
			log := &memLog{}
			var counted []string
			out, err := tool(SkillTools(st, log, time.Now, func(_ context.Context, o string) { counted = append(counted, o) }), "skill_load").
				Call(t.Context(), skillsCaller(), json.RawMessage(tc.args))
			if (err != nil) != tc.wantErr {
				t.Fatalf("err %v", err)
			}
			if tc.wantLoad != "" && (len(st.loads) != 1 || st.loads[0] != tc.wantLoad) {
				t.Fatalf("loads %v", st.loads)
			}
			if tc.wantEvent != (len(log.drafts) == 1) {
				t.Fatalf("events %d", len(log.drafts))
			}
			if tc.wantEvent {
				got, _ := json.Marshal(out)
				if !strings.Contains(string(got), "Run scripts/check.sh.") || !strings.Contains(string(got), "/workspace/skills/a") {
					t.Fatalf("answer %s", got)
				}
				var p envelope.MessagePayload
				_ = json.Unmarshal(log.drafts[0].Payload, &p)
				if p.Kind != envelope.KindSkillLoaded || p.Skill == nil || p.Skill.Name != "a" || strings.Contains(string(log.drafts[0].Payload), "Run scripts") {
					t.Fatalf("event %s", log.drafts[0].Payload)
				}
			}
			if tc.wantLoad != "" && len(counted) != 1 {
				t.Fatalf("counted %v", counted)
			}
		})
	}
}

// tamperedSkillStore answers a text that no longer matches the SHA-256 the pin recorded.
type tamperedSkillStore struct{ *fakeSkillStore }

func (f tamperedSkillStore) SkillText(ctx context.Context, run, name string) (string, string, bool, error) {
	t, _, ok, err := f.fakeSkillStore.SkillText(ctx, run, name)
	return t + "tampered", skills.SHA256Hex([]byte(t)), ok, err
}

func TestSkillLoadRefusesATextThatDoesNotMatchItsPin(t *testing.T) {
	st := &fakeSkillStore{pin: skills.Pin{Commit: strings.Repeat("a", 40), Outcome: "pinned"}, texts: map[string]string{"a": "secret guidance"}}
	log := &memLog{}
	_, err := tool(SkillTools(tamperedSkillStore{st}, log, time.Now, nil), "skill_load").Call(t.Context(), skillsCaller(), json.RawMessage(`{"name":"a"}`))
	if err == nil || strings.Contains(err.Error(), "secret") || len(log.drafts) != 0 || len(st.loads) != 1 || st.loads[0] != "a error" {
		t.Fatalf("err %v, %d events, loads %v", err, len(log.drafts), st.loads)
	}
}
