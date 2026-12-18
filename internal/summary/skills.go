// SPDX-License-Identifier: Apache-2.0

package summary

import (
	"encoding/json"
	"maps"
	"slices"

	"github.com/Smana/maku/internal/envelope"
)

// RunSkills is one run's folded skill summary in summary/v1 (skills feedback D13): what the run
// was offered and which skills it loaded. Folded from the broker's skills_pinned and skill_loaded
// messages; skill text never enters the room log or the summary.
type RunSkills struct {
	Run              string   `json:"run"`
	Role             string   `json:"role,omitempty"`
	Commit           string   `json:"commit,omitempty"`
	Loaded           []string `json:"loaded"`
	Offered          int      `json:"offered"`
	StoppedAfterLoad []string `json:"stoppedAfterLoad,omitempty"`
}

type runSkillEntry struct {
	run     string
	role    string
	commit  string
	offered int
	loaded  []string
}

type skillsState struct {
	order   []string
	byRun   map[string]*runSkillEntry
	stopped map[string]bool // skills currently stopped according to the latest skills_pinned in the room
}

func (s skillsState) clone() skillsState {
	if len(s.order) == 0 && len(s.stopped) == 0 {
		return skillsState{}
	}
	c := skillsState{
		order:   slices.Clone(s.order),
		byRun:   make(map[string]*runSkillEntry, len(s.byRun)),
		stopped: maps.Clone(s.stopped),
	}
	for k, v := range s.byRun {
		cp := *v
		cp.loaded = slices.Clone(v.loaded)
		c.byRun[k] = &cp
	}
	return c
}

func (s *skillsState) entry(run string) *runSkillEntry {
	if s.byRun == nil {
		s.byRun = map[string]*runSkillEntry{}
	}
	if e, ok := s.byRun[run]; ok {
		return e
	}
	e := &runSkillEntry{run: run}
	s.byRun[run] = e
	s.order = append(s.order, run)
	return e
}

func foldSkills(st *State, ev envelope.Event) {
	if ev.Type != envelope.Message || ev.Origin != envelope.OriginBroker || ev.RunID == "" {
		return
	}
	var m envelope.MessagePayload
	if json.Unmarshal(ev.Payload, &m) != nil || m.Skill == nil {
		return
	}
	switch m.Kind {
	case envelope.KindSkillsPinned:
		if m.Skill.Validate(envelope.KindSkillsPinned) != nil {
			return
		}
		e := st.skills.entry(ev.RunID)
		e.role = m.Skill.Role
		e.commit = m.Skill.Commit
		e.offered = len(m.Skill.Offered)
		if st.skills.stopped == nil {
			st.skills.stopped = map[string]bool{}
		}
		for _, n := range m.Skill.Offered {
			delete(st.skills.stopped, n)
		}
		for _, r := range m.Skill.Refused {
			if r.Code == "stopped" {
				st.skills.stopped[r.Name] = true
			}
		}
	case envelope.KindSkillLoaded:
		if m.Skill.Validate(envelope.KindSkillLoaded) != nil {
			return
		}
		e := st.skills.entry(ev.RunID)
		if e.commit == "" {
			e.commit = m.Skill.Commit
		}
		if !slices.Contains(e.loaded, m.Skill.Name) {
			e.loaded = append(e.loaded, m.Skill.Name)
		}
	}
}

// RunSkills returns the folded per-run skill summaries, oldest first, or nil when no run recorded
// skill events.
func (st State) RunSkills() []RunSkills {
	return skillsView(st)
}

func skillsView(st State) []RunSkills {
	if len(st.skills.order) == 0 {
		return nil
	}
	out := make([]RunSkills, 0, len(st.skills.order))
	for _, run := range st.skills.order {
		e := st.skills.byRun[run]
		loaded := make([]string, len(e.loaded))
		copy(loaded, e.loaded)
		slices.Sort(loaded)
		var stopped []string
		for _, n := range loaded {
			if st.skills.stopped[n] {
				stopped = append(stopped, n)
			}
		}
		out = append(out, RunSkills{
			Run:              e.run,
			Role:             e.role,
			Commit:           e.commit,
			Loaded:           loaded,
			Offered:          e.offered,
			StoppedAfterLoad: stopped,
		})
	}
	return out
}
