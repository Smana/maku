// SPDX-License-Identifier: Apache-2.0

package summary_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/policy/matrix"
	"github.com/Smana/maku/internal/summary"
)

func skillEvent(seq int64, run string, origin envelope.Origin, kind envelope.MessageKind, rec *envelope.SkillRecord) envelope.Event {
	return envelope.Event{
		V:      1,
		Seq:    seq,
		RoomID: "room-1",
		RunID:  run,
		TS:     time.Date(2026, 12, 18, 8, 0, int(seq), 0, time.UTC),
		Actor:  envelope.Actor{Kind: envelope.ActorSystem, ID: envelope.BrokerActor},
		Type:   envelope.Message,
		Origin: origin,
		Payload: envelope.Must(envelope.MessagePayload{
			Kind:     kind,
			Delivery: envelope.DeliveryNone,
			Skill:    rec,
		}),
	}
}

func TestSkillsFold(t *testing.T) {
	c1 := strings.Repeat("a", 40)
	c2 := strings.Repeat("b", 40)

	t.Run("empty log omits skills", func(t *testing.T) {
		v := summary.View(summary.Fold(nil), "room-1", "https://rooms.example/r/room-1", matrix.Subject{}, summary.GitHubStanding{}, 0, time.Now())
		if v.Skills != nil {
			t.Fatalf("Skills = %+v, want nil", v.Skills)
		}
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), `"skills"`) {
			t.Fatalf("empty skills should be omitted from JSON: %s", raw)
		}
	})

	t.Run("pins and served loads fold per run in order, deduplicated and sorted", func(t *testing.T) {
		evs := []envelope.Event{
			skillEvent(1, "run-1", envelope.OriginBroker, envelope.KindSkillsPinned, &envelope.SkillRecord{
				Commit:  c1,
				Role:    "implementer",
				Outcome: "pinned",
				Offered: []string{"zeta", "alpha", "beta"},
			}),
			skillEvent(2, "run-1", envelope.OriginBroker, envelope.KindSkillLoaded, &envelope.SkillRecord{
				Commit: c1,
				Name:   "zeta",
			}),
			skillEvent(3, "run-1", envelope.OriginBroker, envelope.KindSkillLoaded, &envelope.SkillRecord{
				Commit: c1,
				Name:   "alpha",
			}),
			skillEvent(4, "run-1", envelope.OriginBroker, envelope.KindSkillLoaded, &envelope.SkillRecord{
				Commit: c1,
				Name:   "alpha",
			}),
			skillEvent(5, "run-2", envelope.OriginBroker, envelope.KindSkillsPinned, &envelope.SkillRecord{
				Commit:  c2,
				Role:    "reviewer",
				Outcome: "pinned",
				Offered: []string{"rev-check"},
				Refused: []envelope.SkillRefusal{{Name: "alpha", Code: "stopped"}},
			}),
		}

		st := summary.Fold(evs)
		v := summary.View(st, "room-1", "https://rooms.example/r/room-1", matrix.Subject{}, summary.GitHubStanding{}, 0, time.Now())
		if len(v.Skills) != 2 {
			t.Fatalf("len(Skills) = %d, want 2: %+v", len(v.Skills), v.Skills)
		}
		r1, r2 := v.Skills[0], v.Skills[1]
		if r1.Run != "run-1" || r1.Role != "implementer" || r1.Commit != c1 || r1.Offered != 3 {
			t.Fatalf("run-1 = %+v", r1)
		}
		if !slices.Equal(r1.Loaded, []string{"alpha", "zeta"}) {
			t.Fatalf("run-1 loaded = %v, want [alpha zeta]", r1.Loaded)
		}
		if !slices.Equal(r1.StoppedAfterLoad, []string{"alpha"}) {
			t.Fatalf("run-1 stoppedAfterLoad = %v, want [alpha]", r1.StoppedAfterLoad)
		}
		if r2.Run != "run-2" || r2.Role != "reviewer" || r2.Commit != c2 || r2.Offered != 1 {
			t.Fatalf("run-2 = %+v", r2)
		}
		if r2.Loaded == nil || len(r2.Loaded) != 0 {
			t.Fatalf("run-2 loaded = %#v, want empty non-nil slice", r2.Loaded)
		}
		if len(r2.StoppedAfterLoad) != 0 {
			t.Fatalf("run-2 stoppedAfterLoad = %v, want empty", r2.StoppedAfterLoad)
		}

		// Incremental Add produces the same result as Fold.
		var inc summary.State
		for _, e := range evs {
			inc.Add([]envelope.Event{e})
		}
		if got, want := inc.RunSkills(), st.RunSkills(); !slices.EqualFunc(got, want, func(a, b summary.RunSkills) bool {
			return a.Run == b.Run && a.Role == b.Role && a.Commit == b.Commit && a.Offered == b.Offered &&
				slices.Equal(a.Loaded, b.Loaded) && slices.Equal(a.StoppedAfterLoad, b.StoppedAfterLoad)
		}) {
			t.Fatalf("incremental = %+v, want %+v", got, want)
		}
	})

	t.Run("forged non-broker and invalid events are ignored", func(t *testing.T) {
		evs := []envelope.Event{
			skillEvent(1, "run-1", envelope.OriginClient, envelope.KindSkillLoaded, &envelope.SkillRecord{Commit: c1, Name: "forged"}),
			skillEvent(2, "run-1", envelope.OriginHarness, envelope.KindSkillsPinned, &envelope.SkillRecord{Commit: c1, Role: "implementer", Outcome: "pinned", Offered: []string{"forged"}}),
			skillEvent(3, "run-1", envelope.OriginBroker, envelope.KindSkillLoaded, &envelope.SkillRecord{Commit: "not-a-sha", Name: "bad"}),
			skillEvent(4, "", envelope.OriginBroker, envelope.KindSkillLoaded, &envelope.SkillRecord{Commit: c1, Name: "no-run"}),
		}
		if got := summary.Fold(evs).RunSkills(); got != nil {
			t.Fatalf("forged/invalid events folded to %+v, want nil", got)
		}
	})

	t.Run("clone is independent and forked_from resets skills", func(t *testing.T) {
		st := summary.Fold([]envelope.Event{
			skillEvent(1, "run-1", envelope.OriginBroker, envelope.KindSkillsPinned, &envelope.SkillRecord{
				Commit: c1, Role: "implementer", Outcome: "pinned", Offered: []string{"alpha"},
			}),
		})
		cloned := st.Clone()
		cloned.Add([]envelope.Event{
			skillEvent(2, "run-1", envelope.OriginBroker, envelope.KindSkillLoaded, &envelope.SkillRecord{Commit: c1, Name: "alpha"}),
		})
		if len(st.RunSkills()[0].Loaded) != 0 {
			t.Fatalf("mutating clone affected original: %+v", st.RunSkills())
		}
		if !slices.Equal(cloned.RunSkills()[0].Loaded, []string{"alpha"}) {
			t.Fatalf("clone loaded = %+v, want [alpha]", cloned.RunSkills())
		}
		cloned.Add([]envelope.Event{
			{V: 1, Seq: 3, RoomID: "room-2", Type: envelope.StateChanged, Origin: envelope.OriginBroker,
				Payload: envelope.Must(map[string]any{"kind": "forked_from"})},
		})
		if got := cloned.RunSkills(); got != nil {
			t.Fatalf("forked_from did not reset skills: %+v", got)
		}
	})
}
