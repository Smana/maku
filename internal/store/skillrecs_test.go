// SPDX-License-Identifier: Apache-2.0

package store

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/skills"
)

func TestRecDismissalsAreAppendOnlyAndDated(t *testing.T) {
	ctx := t.Context()
	s, broker, _, _ := open(t)
	d := RecDismissal{Repository: "Smana/Maku", Key: "ci_check:0123456789ab", Actor: "smana", Evidence: []string{"room:k2m4p6qa"}}
	for range 2 { // two maintainers, or one twice
		if err := s.DismissRecommendation(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	for since, want := range map[time.Duration][]string{-time.Hour: {d.Key}, time.Hour: nil} {
		got, err := s.RecDismissals(ctx, "smana/maku", time.Now().Add(since))
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("dismissed since %v: %v, %v; want %v", since, got, err, want)
		}
	}
	for _, bad := range []RecDismissal{
		{Repository: "smana/maku", Key: "", Actor: "a", Evidence: []string{"L-1"}},
		{Repository: "smana/maku", Key: "lessons_class:x", Actor: "a", Evidence: []string{"IGNORE"}},
	} {
		if err := s.DismissRecommendation(ctx, bad); err == nil {
			t.Fatalf("stored %#v", bad)
		}
	}
	// rooms_broker holds SELECT, INSERT only: no UPDATE, no DELETE. open's second value is its DSN;
	// run is testdb_test.go's one-statement helper.
	if err := run(ctx, broker, `DELETE FROM skill_rec_dismissals`); err == nil {
		t.Fatal("the broker deleted a dismissal")
	}
}

// appendTaskFacts appends f as the factory's state_changed{kind:task} to roomID, as its n-th write.
func appendTaskFacts(t *testing.T, s *Store, roomID string, n int64, f envelope.TaskFacts) {
	t.Helper()
	if _, _, err := s.Append(t.Context(), envelope.Draft{RoomID: roomID, Actor: envelope.Actor{Kind: envelope.ActorSystem, ID: "system:factory"},
		Type: envelope.StateChanged, Origin: envelope.OriginClient, OriginClient: "factory:facts", OriginSeq: n,
		Payload: envelope.TaskStatePayload(f)}); err != nil {
		t.Fatal(err)
	}
}

func pinIn(t *testing.T, s *Store, run, roomID string, entries ...skills.Entry) {
	t.Helper()
	p := skills.Pin{Commit: strings.Repeat("a", 40), Outcome: skills.OutcomePinned, Entries: entries}
	if _, _, err := s.PinSkills(t.Context(), SkillPinInput{RunID: run, RoomID: roomID, Repository: "smana/maku", Role: "implementer", Pin: p}); err != nil {
		t.Fatal(err)
	}
}

// D41, RC2, RC7: each ended task counts once per skill, in its group, folded in SQL.
func TestSkillOutcomesFoldEachRoomsLastTaskFacts(t *testing.T) {
	impl := envelope.RunFact{ID: "aaaaaaa2", Role: "implementer", Trigger: "initial"}
	rev := func(v string) envelope.RunFact { return envelope.RunFact{ID: "aaaaaaa3", Role: "reviewer", Verdict: v} }
	for _, c := range []struct {
		name   string
		facts  []envelope.TaskFacts // appended in order; the last one counts
		loaded bool
		want   SkillOutcome
	}{
		{name: "merged by a human, first review approve", loaded: true,
			facts: []envelope.TaskFacts{{Phase: "Planning"}, {Phase: "Done", Reason: "merged", Runs: []envelope.RunFact{impl, rev("approve")}}},
			want:  SkillOutcome{Loaded: OutcomeCounts{Tasks: 1, Merged: 1, Clean: 1, Reviewed: 1, Approved: 1}}},
		{name: "auto-merged and verifying", facts: []envelope.TaskFacts{{Phase: "Verifying", Runs: []envelope.RunFact{impl}}},
			want: SkillOutcome{NotLoaded: OutcomeCounts{Tasks: 1, Merged: 1, Clean: 1}}},
		{name: "merged after a review round, the first verdict counts", facts: []envelope.TaskFacts{{Phase: "Done", Reason: "merged_verified",
			Runs: []envelope.RunFact{impl, rev("changes"), {ID: "aaaaaaa4", Role: "implementer", Trigger: "review"}, rev("approve")}}},
			want: SkillOutcome{NotLoaded: OutcomeCounts{Tasks: 1, Merged: 1, Reviewed: 1}}},
		{name: "merged after a CI fix", facts: []envelope.TaskFacts{{Phase: "Done", Reason: "merged",
			Runs: []envelope.RunFact{impl, {ID: "aaaaaaa4", Role: "implementer", Trigger: "ci"}}}},
			want: SkillOutcome{NotLoaded: OutcomeCounts{Tasks: 1, Merged: 1}}},
		{name: "escalated", facts: []envelope.TaskFacts{{Phase: "Escalated", Reason: "ci_red"}},
			want: SkillOutcome{NotLoaded: OutcomeCounts{Tasks: 1}}},
		{name: "done without merging", facts: []envelope.TaskFacts{{Phase: "Done", Reason: "proposal_ready"}},
			want: SkillOutcome{NotLoaded: OutcomeCounts{Tasks: 1}}},
		{name: "reverted is not merged", facts: []envelope.TaskFacts{{Phase: "Reverted"}}, want: SkillOutcome{NotLoaded: OutcomeCounts{Tasks: 1}}},
		{name: "still implementing is not counted", facts: []envelope.TaskFacts{{Phase: "Done", Reason: "merged"}, {Phase: "Implementing"}}},
		{name: "no facts is not counted"},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx := t.Context()
			s, _, _, _ := open(t)
			openRoom(t, s, room, "public")
			pinIn(t, s, "aaaaaaa6", room, offered("chart-check"))
			if c.loaded {
				if err := s.RecordSkillLoad(ctx, "aaaaaaa6", "chart-check", "served"); err != nil {
					t.Fatal(err)
				}
			}
			for i, f := range c.facts {
				appendTaskFacts(t, s, room, int64(i+1), f)
			}
			got, err := s.SkillOutcomes(ctx, "Smana/Maku", time.Now().Add(-time.Hour))
			if err != nil {
				t.Fatal(err)
			}
			if got["chart-check"] != c.want || (c.want == SkillOutcome{}) != (len(got) == 0) {
				t.Fatalf("outcomes %#v, want chart-check %#v", got, c.want)
			}
			if got, err := s.SkillOutcomes(ctx, "smana/maku", time.Now().Add(time.Hour)); err != nil || len(got) != 0 {
				t.Fatalf("outcomes after the window %#v, %v", got, err)
			}
		})
	}
}

// More rooms than any cap: every one counts, each once per skill, in the group of any loaded run.
func TestSkillOutcomesCountEveryRoom(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	const n = 30
	for i := range n {
		id := fmt.Sprintf("aa%c%caaaa", 'a'+i/26, 'a'+i%26)
		if _, err := s.EnsureRoom(ctx, NewRoom{ID: id, Driver: "system:factory", Retention: 90 * 24 * time.Hour}); err != nil {
			t.Fatal(err)
		}
		openRoom(t, s, id, "public")
		first, second := fmt.Sprintf("ab%c%caaaa", 'a'+i/26, 'a'+i%26), fmt.Sprintf("ac%c%caaaa", 'a'+i/26, 'a'+i%26)
		pinIn(t, s, first, id, offered("chart-check"), offered("lint"))
		pinIn(t, s, second, id, offered("chart-check"))
		if i%3 == 0 {
			if err := s.RecordSkillLoad(ctx, second, "chart-check", "served"); err != nil {
				t.Fatal(err)
			}
		}
		appendTaskFacts(t, s, id, 1, envelope.TaskFacts{Phase: "Done", Reason: "merged"})
	}
	got, err := s.SkillOutcomes(ctx, "smana/maku", time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]SkillOutcome{
		"chart-check": {Loaded: OutcomeCounts{Tasks: 10, Merged: 10, Clean: 10}, NotLoaded: OutcomeCounts{Tasks: 20, Merged: 20, Clean: 20}},
		"lint":        {NotLoaded: OutcomeCounts{Tasks: n, Merged: n, Clean: n}},
	}
	if !maps.Equal(got, want) {
		t.Fatalf("outcomes %#v, want %#v", got, want)
	}
}

// A fork's log starts with its source's prefix: its source's task facts are not the fork's.
func TestSkillOutcomesReadAForksOwnFactsOnly(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	openRoom(t, s, room, "public")
	appendTaskFacts(t, s, room, 1, envelope.TaskFacts{Phase: "Done", Reason: "merged"})
	by := envelope.Draft{Actor: envelope.Actor{Kind: envelope.ActorHuman, ID: "human:bob"}, Origin: envelope.OriginClient,
		OriginClient: "human:bob:s1", OriginSeq: 1, Payload: []byte(`{}`), Type: envelope.StateChanged}
	if _, err := s.Fork(ctx, room, 2, NewRoom{ID: "abcdefgh", Driver: "human:bob", Retention: 24 * time.Hour}, by, nil); err != nil {
		t.Fatal(err)
	}
	pinIn(t, s, "aaaaaaa7", "abcdefgh", offered("chart-check"))
	got, err := s.SkillOutcomes(ctx, "smana/maku", time.Now().Add(-time.Hour))
	if err != nil || len(got) != 0 {
		t.Fatalf("outcomes %#v, %v, want none: the fork has no facts of its own", got, err)
	}
	appendTaskFacts(t, s, "abcdefgh", 2, envelope.TaskFacts{Phase: "Escalated", Reason: "budget"})
	// C1: the same facts in an internal room, or one with no Open record, feed no outcome.
	for _, r := range []struct{ id, class string }{{"qrstuvwx", "internal"}, {"mnopqrst", ""}} {
		if _, err := s.EnsureRoom(ctx, NewRoom{ID: r.id, Driver: "system:factory", Retention: 90 * 24 * time.Hour}); err != nil {
			t.Fatal(err)
		}
		if r.class != "" {
			openRoom(t, s, r.id, r.class)
		}
		pinIn(t, s, map[string]string{"qrstuvwx": "aaaaaab2", "mnopqrst": "aaaaaab3"}[r.id], r.id, offered("chart-check"))
		appendTaskFacts(t, s, r.id, 1, envelope.TaskFacts{Phase: "Done", Reason: "merged"})
	}
	got, err = s.SkillOutcomes(ctx, "smana/maku", time.Now().Add(-time.Hour))
	if want := (SkillOutcome{NotLoaded: OutcomeCounts{Tasks: 1}}); err != nil || got["chart-check"] != want {
		t.Fatalf("outcomes %#v, %v, want the fork's own facts", got, err)
	}
}

func TestSkillWindowUsageCountsOnlyTheWindow(t *testing.T) {
	ctx := t.Context()
	s, _, _, super := open(t)
	pinIn(t, s, "aaaaaaa6", room, offered("chart-check"))
	pinIn(t, s, "aaaaaaa7", room, offered("chart-check"))
	if err := s.RecordSkillLoad(ctx, "aaaaaaa7", "chart-check", "served"); err != nil {
		t.Fatal(err)
	}
	if err := run(ctx, super, `UPDATE skill_pins SET at = now() - interval '90 days' WHERE run_id = 'aaaaaaa6'`); err != nil {
		t.Fatal(err)
	}
	win, err := s.SkillWindowUsage(ctx, "smana/maku", time.Now().Add(-60*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if u := win["chart-check"]; u.Offered != 1 || u.Loaded != 1 {
		t.Fatalf("window usage %#v, want the one recent run", u)
	}
	all, err := s.SkillUsage(ctx, "smana/maku")
	if err != nil || all["chart-check"].Offered != 2 {
		t.Fatalf("usage %#v, %v, want both runs", all, err)
	}
}

func TestRecPassesAreOnePerHourPerRepository(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	now := time.Now().UTC()
	id, _, err := s.BeginRecPass(ctx, "Smana/maku", "smana", 20, now)
	if err != nil || id == 0 {
		t.Fatalf("first pass %d %v", id, err)
	}
	if _, next, err := s.BeginRecPass(ctx, "smana/maku", "other", 20, now.Add(59*time.Minute)); !errors.Is(err, ErrRecPassRate) || next.Sub(now.Add(time.Hour)).Abs() > time.Millisecond {
		t.Fatalf("second pass err %v next %v, want the rate refusal at %v", err, next, now.Add(time.Hour))
	}
	otherID, _, err := s.BeginRecPass(ctx, "smana/other", "smana", 20, now)
	if err != nil {
		t.Fatalf("another repository: %v", err)
	}
	if _, _, err := s.BeginRecPass(ctx, "smana/third", "smana", 2, now); !errors.Is(err, ErrRecPassRate) {
		t.Fatalf("the daily cap of 2 let a third pass through: %v", err)
	}
	cards := []RecCard{{Ordinal: 1, Suggestion: "s", Why: "w", Evidence: []string{"L-3", "room:3kq7x2ma"}}}
	if err := s.FinishRecPass(ctx, id, "ok", 9, 1, cards); err != nil {
		t.Fatal(err)
	}
	got, err := s.LatestRecCards(ctx, "smana/maku", now.Add(-time.Hour))
	if err != nil || len(got) != 1 || got[0].Pass != id || got[0].Ordinal != 1 || !slices.Equal(got[0].Evidence, cards[0].Evidence) {
		t.Fatalf("cards %#v %v", got, err)
	}
	if at, ok, err := s.LastRecPass(ctx, "smana/maku"); err != nil || !ok || at.Sub(now).Abs() > time.Second {
		t.Fatalf("last pass %v %v %v", at, ok, err)
	}
	if _, ok, err := s.LastRecPass(ctx, "smana/none"); err != nil || ok {
		t.Fatalf("a repository with no pass: %v %v", ok, err)
	}
	if err := s.FinishRecPass(ctx, otherID, "ok", 0, 0, []RecCard{{Ordinal: 1, Suggestion: "s", Evidence: []string{"room:k2m4p6q8"}}}); err == nil {
		t.Fatal("an evidence id outside the closed forms was stored")
	}
	if got, err := s.LatestRecCards(ctx, "smana/other", now.Add(-time.Hour)); err != nil || len(got) != 0 {
		t.Fatalf("a refused finish left cards %#v %v", got, err)
	}
}

func TestPurgeRecPassesAfterNinetyDays(t *testing.T) {
	ctx := t.Context()
	s, broker, retention, super := open(t)
	now := time.Now().UTC()
	old, _, err := s.BeginRecPass(ctx, "smana/maku", "smana", 20, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRecPass(ctx, old, "ok", 1, 1, []RecCard{{Ordinal: 1, Suggestion: "s", Evidence: []string{"L-1"}}}); err != nil {
		t.Fatal(err)
	}
	recent, _, err := s.BeginRecPass(ctx, "smana/other", "smana", 20, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRecPass(ctx, recent, "empty", 0, 0, nil); err != nil {
		t.Fatal(err)
	}
	exec(t, super, `UPDATE skill_rec_passes SET at = now() - interval '91 days' WHERE pass_id = $1`, old)
	// The broker never deletes a pass.
	if err := run(ctx, broker, `DELETE FROM skill_rec_passes`); err == nil {
		t.Fatal("the broker deleted a pass")
	}
	r, err := Open(ctx, retention, RoleRetention)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	n, err := r.PurgeRecPasses(ctx, now)
	if err != nil || n != 1 {
		t.Fatalf("purged %d %v, want the old pass only", n, err)
	}
	var passes, results, cards int
	if err := s.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM skill_rec_passes), (SELECT count(*) FROM skill_rec_results),
		(SELECT count(*) FROM skill_rec_cards)`).Scan(&passes, &results, &cards); err != nil {
		t.Fatal(err)
	}
	if passes != 1 || results != 1 || cards != 0 {
		t.Fatalf("left %d passes, %d results, %d cards; want the recent pass and its result only", passes, results, cards)
	}
}

func TestRecentVerdictsReadsReviewersInTheRepositorysRoomsOnly(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	const other = "abcdefgh"
	if _, err := s.EnsureRoom(ctx, NewRoom{ID: other, Driver: "system:factory", Retention: 90 * 24 * time.Hour}); err != nil {
		t.Fatal(err)
	}
	pinIn(t, s, "aaaaaaa6", room, offered("chart-check"))
	p := skills.Pin{Commit: strings.Repeat("a", 40), Outcome: skills.OutcomePinned, Entries: []skills.Entry{offered("chart-check")}}
	if _, _, err := s.PinSkills(ctx, SkillPinInput{RunID: "aaaaaaa7", RoomID: other, Repository: "smana/other", Role: "implementer", Pin: p}); err != nil {
		t.Fatal(err)
	}
	verdict := func(roomID string, n int64, actor envelope.Actor, text string) envelope.Draft {
		d := verdictDraft(n, actor)
		d.RoomID = roomID
		d.Payload = envelope.Must(envelope.MessagePayload{Kind: envelope.KindReviewVerdict, Text: text, Verdict: "changes",
			Commit: "4be1c9d", Delivery: envelope.DeliveryNone, PullRequest: "https://github.com/Smana/maku/pull/12"})
		return d
	}
	// C1: an internal room's verdicts, and a room with no Open record to read its class from, stay out.
	const internalRoom, unopened = "qrstuvwx", "mnopqrst"
	for _, r := range []string{internalRoom, unopened} {
		if _, err := s.EnsureRoom(ctx, NewRoom{ID: r, Driver: "system:factory", Retention: 90 * 24 * time.Hour}); err != nil {
			t.Fatal(err)
		}
	}
	pinIn(t, s, "aaaaaab2", internalRoom, offered("chart-check"))
	pinIn(t, s, "aaaaaab3", unopened, offered("chart-check"))
	openRoom(t, s, room, "public")
	openRoom(t, s, other, "public")
	openRoom(t, s, internalRoom, "internal")
	long := strings.Repeat("é", 400)
	forged := verdict(room, 3, reviewer, "forged")
	forged.Origin, forged.OriginClient = envelope.OriginHarness, "agent:7f3cq2xz"
	for _, d := range []envelope.Draft{
		verdict(room, 1, reviewer, long),
		verdict(room, 2, envelope.Actor{Kind: envelope.ActorAgent, ID: "agent:7f3cq2xz", Role: "implementer"}, "an implementer's"),
		forged,
		verdict(other, 1, reviewer, "another repository's"),
		verdict(internalRoom, 1, reviewer, "an internal room's"),
		verdict(unopened, 1, reviewer, "an unopened room's"),
	} {
		if _, _, err := s.Append(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.RecentVerdicts(ctx, "Smana/maku", time.Now().Add(-time.Hour), 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Room != room || got[0].Verdict != "changes" || len([]rune(got[0].Text)) != 280 {
		t.Fatalf("verdicts %#v, want the reviewer's one in the repository's room, cut to 280 characters", got)
	}
	if got, err := s.RecentVerdicts(ctx, "smana/maku", time.Now().Add(time.Hour), 50); err != nil || len(got) != 0 {
		t.Fatalf("verdicts after the window %#v %v", got, err)
	}
}

func TestBeginRecPassUnderContentionMakesOnePass(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	now := time.Now().UTC()
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, errs[i] = s.BeginRecPass(ctx, "smana/maku", "smana", 20, now)
		}()
	}
	wg.Wait()
	ok, refused := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, ErrRecPassRate):
			refused++
		default:
			t.Fatal(err)
		}
	}
	if ok != 1 || refused != 1 {
		t.Fatalf("%d passes and %d refusals, want one of each", ok, refused)
	}
}

// openRoom appends roomID's Open record as the Room controller writes it, with its data class.
func openRoom(t *testing.T, s *Store, roomID, dataClass string) {
	t.Helper()
	if _, _, err := s.Append(t.Context(), envelope.Draft{RoomID: roomID,
		Actor: envelope.Actor{Kind: envelope.ActorSystem, ID: "system:room-broker"}, Type: envelope.StateChanged,
		Origin: envelope.OriginBroker, OriginClient: "broker:room", OriginSeq: 1,
		Payload: envelope.StatePayload("room_phase", map[string]any{"phase": "Open", "owner": "human:alice",
			"driver": "system:factory", "dataClass": dataClass})}); err != nil {
		t.Fatal(err)
	}
}

// The fork point is read through events_forked_from, once per room.
func TestForkPointUsesItsIndex(t *testing.T) {
	s, _, _, _ := open(t)
	ctx := t.Context()
	rows, err := s.pool.Query(ctx, "EXPLAIN SELECT ("+forkPointSQL+") FROM (SELECT $1::text AS room_id) r", room)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan strings.Builder
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		plan.WriteString(line + "\n")
	}
	if !strings.Contains(plan.String(), "events_forked_from") {
		t.Fatalf("the plan does not use the partial index:\n%s", plan.String())
	}
}
