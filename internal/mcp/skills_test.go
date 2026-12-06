// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/mcpwire"
	"github.com/Smana/maku/internal/policy"
	"github.com/Smana/maku/internal/skills"
)

type fakeSkillStore struct {
	pin       skills.Pin
	texts     map[string]string
	textErr   error
	loads     []string
	stopped   map[string]bool
	stopErr   error
	textCalls int
}

func (f *fakeSkillStore) SkillPin(_ context.Context, _ string) (skills.Pin, bool, error) {
	return f.pin, f.pin.Outcome != "", nil
}

func (f *fakeSkillStore) SkillStopped(_ context.Context, _, name string) (bool, error) {
	return f.stopped[name], f.stopErr
}

func (f *fakeSkillStore) SkillText(_ context.Context, _, name string) (string, string, bool, error) {
	f.textCalls++
	if f.textErr != nil {
		return "", "", false, f.textErr
	}
	t, ok := f.texts[name]
	return t, skills.SHA256Hex([]byte(t)), ok, nil
}

func (f *fakeSkillStore) SkillsLoaded(_ context.Context, _ string) ([]string, error) {
	var names []string
	for _, l := range f.loads {
		if name, ok := strings.CutSuffix(l, " served"); ok && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names, nil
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
	tools := SkillTools(&fakeSkillStore{}, &memLog{}, time.Now, nil, nil)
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
	out, err := tool(SkillTools(st, &memLog{}, time.Now, nil, nil), "skill_list").Call(t.Context(), skillsCaller(), json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(out)
	if !strings.Contains(string(got), `"name":"a"`) || strings.Contains(string(got), "big") || !strings.Contains(string(got), `"commit":"`+strings.Repeat("a", 40)) {
		t.Fatalf("%s", got)
	}
}

func TestSkillListMarksTheSkillsTheRunLoaded(t *testing.T) {
	st := loadStore()
	st.pin.Entries = append(st.pin.Entries, skills.Entry{Name: "b", Description: "Use for b.", Offered: true})
	st.loads = []string{"b unknown", "b error", "a served"}
	out, err := tool(SkillTools(st, &memLog{}, time.Now, nil, nil), "skill_list").Call(t.Context(), skillsCaller(), json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(out)
	var answer struct {
		Skills []struct {
			Name   string `json:"name"`
			Loaded *bool  `json:"loaded"`
		} `json:"skills"`
	}
	if err := json.Unmarshal(got, &answer); err != nil || len(answer.Skills) != 2 {
		t.Fatalf("%s %v", got, err)
	}
	for _, s := range answer.Skills {
		if s.Loaded == nil || *s.Loaded != (s.Name == "a") {
			t.Fatalf("%s: only a served load marks a skill loaded", got)
		}
	}
}

// loadsDownStore cannot read the run's loads.
type loadsDownStore struct{ *fakeSkillStore }

func (loadsDownStore) SkillsLoaded(context.Context, string) ([]string, error) {
	return nil, errors.New("db down")
}

func TestSkillListAnswersWhenLoadsCannotBeRead(t *testing.T) {
	st := loadStore()
	st.loads = []string{"a served"}
	var buf bytes.Buffer
	out, err := tool(SkillTools(loadsDownStore{st}, &memLog{}, time.Now, nil, slog.New(slog.NewTextHandler(&buf, nil))), "skill_list").
		Call(t.Context(), skillsCaller(), json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("the bootstrap would start without skills: %v", err)
	}
	got, _ := json.Marshal(out)
	if !strings.Contains(string(got), `"name":"a"`) || !strings.Contains(string(got), `"loaded":false`) || strings.Contains(string(got), `"loaded":true`) {
		t.Fatalf("answer %s", got)
	}
	if !strings.Contains(buf.String(), "level=WARN") || !strings.Contains(buf.String(), "run=") || !strings.Contains(buf.String(), `err="db down"`) {
		t.Fatalf("log %q: a warning with ids and the failure", buf.String())
	}
}

const loadText = "---\nname: a\ndescription: d\nmetadata:\n  maku-roles: implementer\n---\nRun scripts/check.sh.\n"

// loadStore is a run pinned skill a, with one script, and its SKILL.md.
func loadStore() *fakeSkillStore {
	return &fakeSkillStore{pin: skills.Pin{Commit: strings.Repeat("a", 40), Outcome: "pinned", Entries: []skills.Entry{
		{Name: "a", Description: "Use for a.", Offered: true, SHA256: skills.SHA256Hex([]byte(loadText)),
			Files: []skills.File{{Path: "scripts/check.sh", Size: 42, SHA256: strings.Repeat("b", 64), Executable: true}}},
	}}, texts: map[string]string{"a": loadText}}
}

// failingLog refuses every append: the room is unavailable.
type failingLog struct{ memLog }

func (*failingLog) Append(context.Context, envelope.Draft) (envelope.Event, bool, error) {
	return envelope.Event{}, false, errors.New("log_unavailable")
}

func TestSkillLoad(t *testing.T) {
	for _, tc := range []struct {
		name, args string
		store      func() SkillStore
		log        Log
		wantLoad   string // the recorded load, "" for none
		wantErr    bool
		wantEvent  bool
	}{
		{name: "served", args: `{"name":"a"}`, wantLoad: "a served", wantEvent: true},
		{name: "not in the pin", args: `{"name":"b"}`, wantLoad: "b unknown"},
		{name: "a store error", args: `{"name":"a"}`, wantLoad: "a error", wantErr: true,
			store: func() SkillStore { st := loadStore(); st.textErr = errors.New("db down"); return st }},
		{name: "the room refuses the event", args: `{"name":"a"}`, log: &failingLog{}, wantLoad: "a error", wantErr: true},
		{name: "a name that is not one", args: `{"name":"../a"}`, wantErr: true},
		{name: "an extra argument", args: `{"name":"a","run":"x"}`, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := loadStore()
			var store SkillStore = st
			if tc.store != nil {
				store = tc.store()
				st = store.(*fakeSkillStore)
			}
			log := &memLog{}
			var l Log = log
			if tc.log != nil {
				l = tc.log
			}
			var counted []string
			out, err := tool(SkillTools(store, l, time.Now, func(_ context.Context, o string) { counted = append(counted, o) }, nil), "skill_load").
				Call(t.Context(), skillsCaller(), json.RawMessage(tc.args))
			if (err != nil) != tc.wantErr {
				t.Fatalf("err %v", err)
			}
			if tc.wantLoad == "" {
				if len(st.loads) != 0 || len(counted) != 0 {
					t.Fatalf("loads %v counted %v", st.loads, counted)
				}
			} else if len(st.loads) != 1 || st.loads[0] != tc.wantLoad || len(counted) != 1 || counted[0] != strings.Fields(tc.wantLoad)[1] {
				t.Fatalf("loads %v counted %v", st.loads, counted)
			}
			if tc.wantEvent != (len(log.drafts) == 1) {
				t.Fatalf("events %d", len(log.drafts))
			}
			if err != nil && strings.Contains(err.Error(), "Run scripts") {
				t.Fatalf("the error carries the text: %v", err)
			}
			if tc.wantEvent {
				got, _ := json.Marshal(out)
				for _, want := range []string{`"text":"` + strings.ReplaceAll(loadText, "\n", `\n`) + `"`, `"directory":"/workspace/skills/a"`,
					`"files":[{"path":"scripts/check.sh","size":42,"executable":true}]`} {
					if !strings.Contains(string(got), want) {
						t.Fatalf("answer %s lacks %s", got, want)
					}
				}
				var p envelope.MessagePayload
				_ = json.Unmarshal(log.drafts[0].Payload, &p)
				if p.Kind != envelope.KindSkillLoaded || p.Skill == nil || p.Skill.Name != "a" || strings.Contains(string(log.drafts[0].Payload), "Run scripts") {
					t.Fatalf("event %s", log.drafts[0].Payload)
				}
			}
		})
	}
}

func TestSkillLoadAnswersAnUnknownSkillInPlainWords(t *testing.T) {
	out, err := tool(SkillTools(loadStore(), &memLog{}, time.Now, nil, nil), "skill_load").
		Call(t.Context(), skillsCaller(), json.RawMessage(`{"name":"b"}`))
	if err != nil {
		t.Fatal(err)
	}
	c, ok := out.(mcpwire.Content)
	if !ok {
		t.Fatalf("answer %#v", out)
	}
	parts, _ := c["content"].([]map[string]string)
	if len(parts) != 1 || parts[0]["type"] != "text" || parts[0]["text"] != "No such skill for this run." || c["isError"] != nil {
		t.Fatalf("answer %#v", c)
	}
}

func TestSkillLoadedTwiceIsServedTwiceWithoutDuplicateRoomEvent(t *testing.T) {
	st, log := loadStore(), &memLog{}
	var counted []string
	load := tool(SkillTools(st, log, time.Now, func(_ context.Context, o string) { counted = append(counted, o) }, nil), "skill_load")
	for range 2 {
		out, err := load.Call(t.Context(), skillsCaller(), json.RawMessage(`{"name":"a"}`))
		if err != nil {
			t.Fatal(err)
		}
		got, _ := json.Marshal(out)
		if !strings.Contains(string(got), `"name":"a"`) || !strings.Contains(string(got), "Run scripts/check.sh.") {
			t.Fatalf("repeat call did not return SKILL.md: %s", got)
		}
	}
	if strings.Join(st.loads, ",") != "a served,a served" || strings.Join(counted, ",") != "served,served" || len(log.drafts) != 1 {
		t.Fatalf("loads %v counted %v events %d (want 1 room event)", st.loads, counted, len(log.drafts))
	}
	if d := log.drafts[0]; d.OriginClient != "broker:skill-load:"+skillsCaller().Run.ID+":a" || d.OriginSeq != 1 {
		t.Fatalf("idempotency key = %s/%d, want broker:skill-load:%s:a/1", d.OriginClient, d.OriginSeq, skillsCaller().Run.ID)
	}
}

func TestSkillLoadCapsRecordWritesPerRun(t *testing.T) {
	st, log := loadStore(), &memLog{}
	var counted int
	load := tool(SkillTools(st, log, time.Now, func(_ context.Context, _ string) { counted++ }, nil), "skill_load")
	run1 := skillsCaller()
	for i := range maxSkillLoadRecords + 10 {
		args := `{"name":"a"}`
		if i%2 == 1 {
			args = `{"name":"unknown"}`
		}
		out, err := load.Call(t.Context(), run1, json.RawMessage(args))
		if err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
		if i%2 == 0 {
			got, _ := json.Marshal(out)
			if !strings.Contains(string(got), "Run scripts/check.sh.") {
				t.Fatalf("call %d did not return SKILL.md: %s", i, got)
			}
		}
	}
	if len(st.loads) != maxSkillLoadRecords {
		t.Fatalf("recorded loads = %d, want cap %d", len(st.loads), maxSkillLoadRecords)
	}
	if len(log.drafts) != 1 {
		t.Fatalf("room events = %d, want 1", len(log.drafts))
	}
	if counted != maxSkillLoadRecords+10 {
		t.Fatalf("metrics counted = %d, want %d", counted, maxSkillLoadRecords+10)
	}
	// A different run has its own independent cap and room event.
	run2 := skillsCaller()
	run2.Run.ID = "other999"
	if _, err := load.Call(t.Context(), run2, json.RawMessage(`{"name":"a"}`)); err != nil {
		t.Fatal(err)
	}
	if len(st.loads) != maxSkillLoadRecords+1 || len(log.drafts) != 2 {
		t.Fatalf("second run loads = %d, events = %d; want %d, 2", len(st.loads), len(log.drafts), maxSkillLoadRecords+1)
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
	_, err := tool(SkillTools(tamperedSkillStore{st}, log, time.Now, nil, nil), "skill_load").Call(t.Context(), skillsCaller(), json.RawMessage(`{"name":"a"}`))
	if err == nil || strings.Contains(err.Error(), "secret") || len(log.drafts) != 0 || len(st.loads) != 1 || st.loads[0] != "a error" {
		t.Fatalf("err %v, %d events, loads %v", err, len(log.drafts), st.loads)
	}
}

func TestSkillListWarnsWhenAnAnnotatedRunHasNoPin(t *testing.T) {
	var buf bytes.Buffer
	out, err := tool(SkillTools(&fakeSkillStore{}, &memLog{}, time.Now, nil, slog.New(slog.NewTextHandler(&buf, nil))), "skill_list").
		Call(t.Context(), skillsCaller(), json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(out)
	if string(got) != `{"commit":"","skills":[]}` || !strings.Contains(buf.String(), "level=WARN") || !strings.Contains(buf.String(), "run=") {
		t.Fatalf("answer %s, log %q", got, buf.String())
	}
}

func TestSkillLoadAnswersAStoppedSkill(t *testing.T) {
	for _, tc := range []struct {
		name        string
		stopErr     error
		wantLoad    string
		wantErr     bool
		wantStopped bool
	}{
		{name: "stopped", wantLoad: "a stopped", wantStopped: true},
		{name: "the stop cannot be read", stopErr: errors.New("db down"), wantLoad: "a error", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := loadStore()
			st.stopped, st.stopErr = map[string]bool{"a": true}, tc.stopErr
			log := &memLog{}
			var counted []string
			out, err := tool(SkillTools(st, log, time.Now, func(_ context.Context, o string) { counted = append(counted, o) }, nil), "skill_load").
				Call(t.Context(), skillsCaller(), json.RawMessage(`{"name":"a"}`))
			if (err != nil) != tc.wantErr {
				t.Fatalf("err %v", err)
			}
			if !slices.Equal(st.loads, []string{tc.wantLoad}) || !slices.Equal(counted, []string{strings.Fields(tc.wantLoad)[1]}) {
				t.Fatalf("loads %v counted %v: recorded and counted once", st.loads, counted)
			}
			if st.textCalls != 0 || len(log.drafts) != 0 {
				t.Fatalf("text reads %d, events %d: a stopped skill is neither read nor announced", st.textCalls, len(log.drafts))
			}
			got, _ := json.Marshal(out)
			if tc.wantStopped && (!strings.Contains(string(got), SkillStoppedText) || strings.Contains(string(got), "Run scripts")) {
				t.Fatalf("answer %s", got)
			}
		})
	}
}

func TestSkillListLeavesOutAStoppedSkillUnlessLoaded(t *testing.T) {
	for _, tc := range []struct {
		name  string
		loads []string
		want  []string
	}{
		{"a stopped skill the run did not load is left out (D19)", nil, []string{"a"}},
		{"a stopped skill the run loaded stays listed, loaded (D32)", []string{"b served"}, []string{"a", "b"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := loadStore()
			st.pin.Entries = append(st.pin.Entries, skills.Entry{Name: "b", Description: "Use for b.", Offered: true})
			st.stopped, st.loads = map[string]bool{"b": true}, tc.loads
			out, err := tool(SkillTools(st, &memLog{}, time.Now, nil, nil), "skill_list").Call(t.Context(), skillsCaller(), json.RawMessage(`{}`))
			if err != nil {
				t.Fatal(err)
			}
			got, _ := json.Marshal(out)
			var answer struct {
				Skills []struct {
					Name   string `json:"name"`
					Loaded bool   `json:"loaded"`
				} `json:"skills"`
			}
			if err := json.Unmarshal(got, &answer); err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, s := range answer.Skills {
				names = append(names, s.Name)
				if s.Name == "b" && !s.Loaded {
					t.Fatalf("%s: a kept stopped skill is marked loaded", got)
				}
			}
			if !slices.Equal(names, tc.want) {
				t.Fatalf("listed %v, want %v", names, tc.want)
			}
		})
	}
}
