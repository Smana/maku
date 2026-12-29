// SPDX-License-Identifier: Apache-2.0

package store

import (
	"slices"
	"testing"
	"time"

	"github.com/Smana/maku/internal/envelope"
)

func TestRecurringPainsAndPrivacy(t *testing.T) {
	ctx := t.Context()
	s, _, _, super := open(t)
	now := time.Now().UTC()

	// Three distinct rooms in acme/web with off_course: two from alice, one from bob.
	for _, row := range []struct {
		principal, roomID, answer string
	}{
		{"human:alice", "a2b3c4d5", "off_course"},
		{"human:alice", "b2c3d4e5", "off_course"},
		{"human:bob", "c2d3e4f5", "off_course"},
		// Older than 30 days on another repo (must not count).
		{"human:carol", "d2e3f4a5", "not_done"},
		{"human:carol", "e2f3a4b5", "not_done"},
		{"human:carol", "f2a3b4c5", "not_done"},
	} {
		if err := s.AnswerAdvice(ctx, row.principal, row.roomID, row.answer); err != nil {
			t.Fatal(err)
		}
		repo := "Acme/Web"
		if row.principal == "human:carol" {
			repo = "acme/old"
		}
		if err := s.RecordAdviceRepository(ctx, row.principal, row.roomID, repo); err != nil {
			t.Fatal(err)
		}
	}
	forge(t, super, `UPDATE advice_answers SET asked_at = now() - interval '35 days' WHERE repository = 'acme/old'`)
	forge(t, super, `UPDATE advice_answers SET asked_at = now() - interval '5 days' WHERE room_id = 'a2b3c4d5'`)
	forge(t, super, `UPDATE advice_answers SET asked_at = now() - interval '9 days' WHERE room_id = 'c2d3e4f5'`)

	since := now.Add(-30 * 24 * time.Hour)
	alicePains, err := s.RecurringPains(ctx, "human:alice", "", since, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(alicePains) != 1 || alicePains[0].Repository != "acme/web" || alicePains[0].Pain != "off_course" || alicePains[0].Count != 3 {
		t.Fatalf("alice recurring = %+v", alicePains)
	}
	if !slices.Equal(alicePains[0].RoomIDs, []string{"b2c3d4e5", "a2b3c4d5", "c2d3e4f5"}) {
		t.Fatalf("alice rooms = %v, want the latest first", alicePains[0].RoomIDs)
	}
	if other, err := s.RecurringPains(ctx, "human:alice", "acme/api", since, 3); err != nil || len(other) != 0 {
		t.Fatalf("another repository = %+v, %v", other, err)
	}

	bobPains, err := s.RecurringPains(ctx, "human:bob", "Acme/Web", since, 3)
	if err != nil || len(bobPains) != 1 || bobPains[0].Count != 3 {
		t.Fatalf("bob recurring = %+v, %v", bobPains, err)
	}

	// Carol had none of the three acme/web tasks and her acme/old tasks are outside the 30-day window.
	carolPains, err := s.RecurringPains(ctx, "human:carol", "", since, 3)
	if err != nil || len(carolPains) != 0 {
		t.Fatalf("carol recurring = %+v, %v", carolPains, err)
	}
}

func TestAdviceFixLifecycle(t *testing.T) {
	ctx := t.Context()
	s, _, retention, super := open(t)
	now := time.Now().UTC().Truncate(time.Second)
	fix := func(id string) AdviceFix {
		t.Helper()
		f, ok, err := s.AdviceFixByKey(ctx, "Acme/Web", id)
		if err != nil || !ok {
			t.Fatalf("%s: found %v, %v", id, ok, err)
		}
		return f
	}

	if err := s.DismissAdviceFix(ctx, "acme/web", "declared-checks", "not_done", "issue", now); err != nil {
		t.Fatal(err)
	}
	if got := fix("declared-checks"); got.State != "dismissed" {
		t.Fatalf("dismissed = %+v", got)
	}

	for _, id := range []string{"agents-scope", "agents-small-diffs"} {
		if err := s.RecordAdviceFixSent(ctx, AdviceFix{Repository: "Acme/Web", FixID: id, Pain: "off_course", Kind: "rule",
			URL: "https://github.com/acme/web/pull/57", BeforePain: 3, BeforeTotal: 10}, now); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DismissAdviceFix(ctx, "acme/web", "agents-scope", "off_course", "rule", now); err != nil {
		t.Fatal(err)
	}
	if got := fix("agents-scope"); got.State != "sent" || got.SentAt == nil || got.BeforePain != 3 || got.BeforeTotal != 10 {
		t.Fatalf("a sent fix is never dismissed: %+v", got)
	}

	// Merged: dated, and its counts after are kept once.
	mergedAt := now.Add(-31 * 24 * time.Hour)
	if first, err := s.SettleAdviceFix(ctx, "acme/web", "agents-scope", "merged", mergedAt); err != nil || !first {
		t.Fatalf("settle = %v %v, want the first", first, err)
	}
	for _, after := range []PainCounts{{1, 20}, {0, 4}} {
		if err := s.RecordAdviceFixAfter(ctx, "acme/web", "agents-scope", after); err != nil {
			t.Fatal(err)
		}
	}
	if got := fix("agents-scope"); got.State != "merged" || got.MergedAt == nil || !got.MergedAt.Equal(mergedAt) || got.AfterPain != 1 || got.AfterTotal != 20 {
		t.Fatalf("merged = %+v", got)
	}
	if again, err := s.SettleAdviceFix(ctx, "acme/web", "agents-scope", "dismissed", now); err != nil || again || fix("agents-scope").State != "merged" {
		t.Fatalf("only a sent fix settles: %v %v %+v", again, err, fix("agents-scope"))
	}

	// Closed without merging: hidden, its URL kept, until the purge lets it come back.
	if _, err := s.SettleAdviceFix(ctx, "acme/web", "agents-small-diffs", "dismissed", now); err != nil {
		t.Fatal(err)
	}
	if got := fix("agents-small-diffs"); got.State != "dismissed" || got.URL == "" || got.MergedAt != nil {
		t.Fatalf("closed = %+v", got)
	}

	if empty, err := s.AdviceFixes(ctx, nil); err != nil || len(empty) != 0 {
		t.Fatalf("no repository = %+v %v", empty, err)
	}
	forge(t, super, `UPDATE advice_fixes SET updated_at = now() - interval '91 days' WHERE fix_id <> 'declared-checks'`)
	ret, err := Open(ctx, retention, RoleRetention)
	if err != nil {
		t.Fatal(err)
	}
	defer ret.Close()
	if n, err := ret.PurgeAdviceFixes(ctx, now); err != nil || n != 1 {
		t.Fatalf("purged = %d %v, want the closed one only", n, err)
	}
	if left, err := s.AdviceFixes(ctx, []string{"acme/web"}); err != nil || len(left) != 2 {
		t.Fatalf("left = %+v %v", left, err)
	}
}

// R12: the total is every finished task a person asked for, not only the ones somebody answered about.
func TestPainWindowCountsFinishedTasks(t *testing.T) {
	ctx := t.Context()
	s, _, _, super := open(t)
	web := &envelope.PRFact{Number: 2, URL: "https://github.com/Acme/Web/pull/2"}
	for id, f := range map[string]envelope.TaskFacts{
		"a2b3c4d5": {Phase: "Done", PR: web}, // off course
		"b2c3d4e5": {Phase: "Done", PR: web}, // nobody answered
		"c2d3e4f5": {Phase: "Escalated", Issue: &envelope.IssueFact{Number: 3, URL: "https://github.com/acme/web/issues/3"}},
		"d2e3f4a5": {Phase: "Implementing", PR: web},                                                       // not over
		"e2f3a4b5": {Phase: "Done", PR: web, Source: "routine", Routine: "tidy"},                           // nobody asked for it
		"f2a3b4c5": {Phase: "Done", PR: &envelope.PRFact{Number: 4, URL: "https://github.com/a/b/pull/4"}}, // elsewhere
		"g2a3b4c5": {Phase: "Done", PR: web},                                                               // too old
	} {
		if _, err := s.EnsureRoom(ctx, NewRoom{ID: id, Driver: "system:factory", Retention: 90 * 24 * time.Hour}); err != nil {
			t.Fatal(err)
		}
		appendTaskFacts(t, s, id, 1, f)
	}
	forge(t, super, `UPDATE events SET ts = now() - interval '40 days' WHERE room_id = 'g2a3b4c5'`)
	// A fork's copy of its source's task is not another task.
	if _, err := s.Fork(ctx, "b2c3d4e5", 1, NewRoom{ID: "h2a3b4c5", Driver: "system:factory", Retention: 90 * 24 * time.Hour},
		envelope.Draft{Actor: envelope.Actor{Kind: envelope.ActorSystem, ID: "system:broker"}, Origin: envelope.OriginBroker, OriginClient: "fork", OriginSeq: 1}, nil); err != nil {
		t.Fatal(err)
	}
	// Off course; the second one's log is already gone.
	for _, id := range []string{"a2b3c4d5", "j2a3b4c5"} {
		if err := s.AnswerAdvice(ctx, "human:alice", id, "off_course"); err != nil {
			t.Fatal(err)
		}
		if err := s.RecordAdviceRepository(ctx, "human:alice", id, "acme/web"); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	got, err := s.PainWindowCounts(ctx, PainWindow{Repository: "Acme/Web", Pain: "off_course", Start: now.Add(-30 * 24 * time.Hour), End: now.Add(time.Hour),
		Ended: []string{"Done", "Escalated"}, Nobody: []string{"routine"}})
	if err != nil || got != (PainCounts{Pain: 2, Total: 4}) {
		t.Fatalf("counts = %+v %v, want 2 of 4", got, err)
	}
}

func TestAdviceDigestCountsFixesSent(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	now := time.Now().UTC().Truncate(time.Second)

	// In-window sent fix on acme/web (should count).
	if err := s.RecordAdviceFixSent(ctx, AdviceFix{
		Repository: "Acme/Web",
		FixID:      "agents-scope",
		Pain:       "off_course",
		Kind:       "rule",
		URL:        "https://github.com/acme/web/pull/57",
	}, now.Add(-2*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	// Out-of-window sent fix on acme/web (should not count).
	if err := s.RecordAdviceFixSent(ctx, AdviceFix{
		Repository: "acme/web",
		FixID:      "agents-small-diffs",
		Pain:       "hard_to_review",
		Kind:       "rule",
		URL:        "https://github.com/acme/web/pull/41",
	}, now.Add(-14*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	// Dismissed fix on acme/web (sent_at is NULL -> should not count).
	if err := s.DismissAdviceFix(ctx, "acme/web", "declared-checks", "not_done", "issue", now.Add(-1*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	// In-window sent fix on another repo (should not count for acme/web).
	if err := s.RecordAdviceFixSent(ctx, AdviceFix{
		Repository: "acme/other",
		FixID:      "agents-scope",
		Pain:       "off_course",
		Kind:       "rule",
		URL:        "https://github.com/acme/other/pull/9",
	}, now.Add(-1*24*time.Hour)); err != nil {
		t.Fatal(err)
	}

	got, err := s.AdviceDigest(ctx, "Acme/Web", nil, now.Add(-7*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if got.FixesSent != 1 {
		t.Fatalf("FixesSent = %d, want 1", got.FixesSent)
	}
}
