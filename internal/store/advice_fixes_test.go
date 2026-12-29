// SPDX-License-Identifier: Apache-2.0

package store

import (
	"fmt"
	"slices"
	"testing"
	"time"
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

	since := now.Add(-30 * 24 * time.Hour)
	alicePains, err := s.RecurringPains(ctx, "human:alice", since, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(alicePains) != 1 || alicePains[0].Repository != "acme/web" || alicePains[0].Pain != "off_course" || alicePains[0].Count != 3 {
		t.Fatalf("alice recurring = %+v", alicePains)
	}
	if !slices.Equal(alicePains[0].RoomIDs, []string{"a2b3c4d5", "b2c3d4e5", "c2d3e4f5"}) {
		t.Fatalf("alice rooms = %v", alicePains[0].RoomIDs)
	}

	bobPains, err := s.RecurringPains(ctx, "human:bob", since, 3)
	if err != nil || len(bobPains) != 1 || bobPains[0].Count != 3 {
		t.Fatalf("bob recurring = %+v, %v", bobPains, err)
	}

	// Carol had none of the three acme/web tasks and her acme/old tasks are outside the 30-day window.
	carolPains, err := s.RecurringPains(ctx, "human:carol", since, 3)
	if err != nil || len(carolPains) != 0 {
		t.Fatalf("carol recurring = %+v, %v", carolPains, err)
	}
}

func TestAdviceFixesLifecycleAndImpactCounts(t *testing.T) {
	ctx := t.Context()
	s, _, retention, super := open(t)
	now := time.Now().UTC().Truncate(time.Second)

	// Dismissing an open fix records dismissed; sending transitions open/dismissed to sent.
	if err := s.DismissAdviceFix(ctx, "acme/web", "declared-checks", "not_done", "issue", now); err != nil {
		t.Fatal(err)
	}
	got, ok, err := s.AdviceFixByKey(ctx, "Acme/Web", "declared-checks")
	if err != nil || !ok || got.State != "dismissed" {
		t.Fatalf("dismissed = %+v %v %v", got, ok, err)
	}

	sent := AdviceFix{
		Repository: "Acme/Web",
		FixID:      "agents-scope",
		Pain:       "off_course",
		Kind:       "rule",
		URL:        "https://github.com/acme/web/pull/57",
		TaskRooms:  []string{"a2b3c4d5", "b2c3d4e5", "c2d3e4f5"},
	}
	if err := s.RecordAdviceFixSent(ctx, sent, now); err != nil {
		t.Fatal(err)
	}
	// Dismiss must not overwrite a sent fix.
	if err := s.DismissAdviceFix(ctx, "acme/web", "agents-scope", "off_course", "rule", now); err != nil {
		t.Fatal(err)
	}
	got, ok, err = s.AdviceFixByKey(ctx, "acme/web", "agents-scope")
	if err != nil || !ok || got.State != "sent" || got.URL != sent.URL || got.SentAt == nil {
		t.Fatalf("sent = %+v %v %v", got, ok, err)
	}

	// PainWindowCounts before and after merge.
	for _, r := range []struct {
		id, ans string
		ageDays int
	}{
		{"a2b3c4d5", "off_course", 40},
		{"b2c3d4e5", "off_course", 38},
		{"c2d3e4f5", "fine", 36},
		{"d2e3f4a5", "off_course", 10},
		{"e2f3a4b5", "fine", 8},
		{"f2a3b4c5", "closed", 7}, // closed is excluded from total
	} {
		if err := s.AnswerAdvice(ctx, "human:alice", r.id, r.ans); err != nil {
			t.Fatal(err)
		}
		if err := s.RecordAdviceRepository(ctx, "human:alice", r.id, "acme/web"); err != nil {
			t.Fatal(err)
		}
		forge(t, super, fmt.Sprintf(`UPDATE advice_answers SET asked_at = now() - interval '%d days' WHERE room_id = '%s'`, r.ageDays, r.id))
	}
	mergedAt := now.Add(-31 * 24 * time.Hour)
	before, err := s.PainWindowCounts(ctx, "acme/web", "off_course", mergedAt.Add(-30*24*time.Hour), mergedAt)
	if err != nil || before.Pain != 2 || before.Total != 3 {
		t.Fatalf("before = %+v %v, want {2 3}", before, err)
	}
	after, err := s.PainWindowCounts(ctx, "acme/web", "off_course", mergedAt, mergedAt.Add(30*24*time.Hour))
	if err != nil || after.Pain != 1 || after.Total != 2 {
		t.Fatalf("after = %+v %v, want {1 2}", after, err)
	}

	if err := s.RecordAdviceFixMerged(ctx, "acme/web", "agents-scope", mergedAt, before, after, now); err != nil {
		t.Fatal(err)
	}
	merged, err := s.MergedAdviceFixes(ctx)
	if err != nil || len(merged) != 1 || merged[0].BeforePain != 2 || merged[0].AfterPain != 1 {
		t.Fatalf("merged = %+v %v", merged, err)
	}

	// Empty repository filter fails closed.
	if empty, err := s.AdviceFixes(ctx, nil); err != nil || len(empty) != 0 {
		t.Fatalf("empty repos = %+v %v", empty, err)
	}

	// Retention purges dismissed fixes older than 90 days only.
	forge(t, super, `UPDATE advice_fixes SET updated_at = now() - interval '91 days' WHERE fix_id = 'declared-checks'`)
	ret, err := Open(ctx, retention, RoleRetention)
	if err != nil {
		t.Fatal(err)
	}
	defer ret.Close()
	if n, err := ret.PurgeAdviceFixes(ctx, now); err != nil || n != 1 {
		t.Fatalf("purged = %d %v, want 1", n, err)
	}
	if _, ok, err := s.AdviceFixByKey(ctx, "acme/web", "declared-checks"); err != nil || ok {
		t.Fatalf("old dismissed fix survived purge: ok=%v err=%v", ok, err)
	}
	if _, ok, err := s.AdviceFixByKey(ctx, "acme/web", "agents-scope"); err != nil || !ok {
		t.Fatalf("merged fix was purged: ok=%v err=%v", ok, err)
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
