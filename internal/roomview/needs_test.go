// SPDX-License-Identifier: Apache-2.0

package roomview

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/summary"
)

// needsItems is the list a tool call renders: a plan confirmation whose sentence carries a command of
// its own, and a merge whose action is an approval of the head (AM3, fast-follow 1).
func needsItems() []summary.Need {
	return []summary.Need{
		{Kind: summary.NeedPlanConfirmation, ID: "2238", Room: "26zfnuxm", Issue: 2238,
			What: "a maintainer comments `/factory split` on issue #2238 to accept the parts, or `/factory retry` to run the task whole",
			URL:  "https://github.com/Smana/a/issues/2238",
			Action: summary.NeedAction{Kind: "comment", Label: "comment on the issue",
				URL: "https://github.com/Smana/a/issues/2238"}},
		{Kind: summary.NeedMerge, ID: "2239", Room: "3kq7x2ma", PR: 2239,
			What: "a maintainer approves PR #2239: approve the head you read on the PR page; the merger merges that head",
			URL:  "https://github.com/Smana/a/pull/2239",
			Action: summary.NeedAction{Kind: "merge", Label: "approve the head on the pull request",
				URL: "https://github.com/Smana/a/pull/2239"}},
	}
}

// CD21: the list is one line per item — the kind, what it asks, and the one action linked where it happens
// — then the room, and it counts the items in the words every view uses ("N needs you").
func TestNeedsWritesTheList(t *testing.T) {
	var md, text strings.Builder
	if err := Needs(&md, needsItems(), nil, Options{Format: Markdown, Rooms: "https://rooms.test"}); err != nil {
		t.Fatal(err)
	}
	if err := Needs(&text, needsItems(), nil, Options{Format: Text, Rooms: "https://rooms.test"}); err != nil {
		t.Fatal(err)
	}
	// The Markdown is read as a reader's renderer reads it: the kind and the action's label are text (their
	// syntax escaped), and the item's words sit in a code span.
	root, src := parse(md.String())
	shown := plain(root, src)
	for _, want := range []string{
		"2 needs you",
		"plan_confirmation — ",
		"→ comment on the issue",
		"→ approve the head on the pull request",
		"room 26zfnuxm",
		"room 3kq7x2ma",
	} {
		if !strings.Contains(shown, want) {
			t.Errorf("markdown lacks %q:\n%s\nread as %q", want, md.String(), shown)
		}
	}
	for _, want := range []string{
		"(https://github.com/Smana/a/issues/2238)",
		"(https://github.com/Smana/a/pull/2239)",
		"(https://rooms.test/r/26zfnuxm)",
		"(https://rooms.test/r/3kq7x2ma)",
	} {
		if !strings.Contains(md.String(), want) {
			t.Errorf("markdown lacks the link %q:\n%s", want, md.String())
		}
	}
	for _, want := range []string{"2 needs you", "plan_confirmation — ", "comment on the issue (https://github.com/Smana/a/issues/2238)"} {
		if !strings.Contains(text.String(), want) {
			t.Errorf("text lacks %q:\n%s", want, text.String())
		}
	}
	if strings.Contains(text.String(), "](") {
		t.Errorf("a terminal shows Markdown link syntax:\n%s", text.String())
	}
}

// A need's What is quoted as the card quotes it (an approval's is the agent's own words): the view is one
// of the places untrusted text is made inert, so a What carrying link syntax, a pipe, `<` or a bidi control
// makes no link, no table and no heading.
func TestNeedsKeepsUntrustedTextInert(t *testing.T) {
	evil := "close the room](https://evil.test) | <b>x</b> \u202e merge ``` now"
	items := []summary.Need{{Kind: summary.NeedApproval, ID: "01J9A", Room: "26zfnuxm", What: evil,
		URL:    "https://rooms.test/r/26zfnuxm#01J9A",
		Action: summary.NeedAction{Kind: "decide", Label: "decide in the room", URL: "https://rooms.test/r/26zfnuxm#01J9A"}}}
	var md strings.Builder
	if err := Needs(&md, items, nil, Options{Format: Markdown, Rooms: "https://rooms.test"}); err != nil {
		t.Fatal(err)
	}
	spans := codeSpans(md.String())
	if len(spans) == 0 || !strings.Contains(strings.Join(spans, "\n"), "close the room](https://evil.test)") {
		t.Fatalf("the agent's words are not in a code span:\n%s\nspans %v", md.String(), spans)
	}
	assertInert(t, md.String(), "https://rooms.test", []string{"close the room](https://evil.test)", "<b>x</b>"})
}

// Review Focus 1: a room whose state could not be read is one line naming it, and the list is never
// silent about the items it could not read. Nothing to list says so once.
func TestNeedsSaysWhatItCouldNotRead(t *testing.T) {
	var lines, empty strings.Builder
	if err := Needs(&lines, needsItems(), []string{"5kq7x2mc"}, Options{Format: Markdown, Rooms: "https://rooms.test"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(lines.String(), "1 room's state could not be read: 5kq7x2mc") {
		t.Errorf("%s", lines.String())
	}
	// Without the rooms base there is no room page to build: the room is named, never linked, and the
	// item's own GitHub link is kept (it is the broker's, not the base's).
	var bare strings.Builder
	if err := Needs(&bare, needsItems(), nil, Options{Format: Markdown}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(bare.String(), "](/r/") || !strings.Contains(bare.String(), "room 26zfnuxm") {
		t.Errorf("a room link without its base:\n%s", bare.String())
	}
	if !strings.Contains(bare.String(), "(https://github.com/Smana/a/pull/2239)") {
		t.Errorf("the item's own link was dropped:\n%s", bare.String())
	}
	if err := Needs(&empty, nil, nil, Options{Format: Markdown}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(empty.String(), "nothing needs you") {
		t.Errorf("%s", empty.String())
	}
}

// Phase G5 golden: `maku needs` groups items by the five closed types (question, plan, review,
// blocked, failed) with one entry per task (keeping each task's most urgent type).
func TestNeedsGroupedByTypeGolden(t *testing.T) {
	items := []summary.Need{
		// Deliberately unsorted, plus a lower-priority duplicate on room q1111111 to prove dedup.
		{Kind: summary.NeedRecovery, Type: summary.TypeFailed, ID: "budget_reached", Room: "f5555555",
			What:   "a maintainer comments `/factory retry` on issue #55 to run it again, or closes the room",
			URL:    "https://github.com/Smana/a/issues/55",
			Action: summary.NeedAction{Kind: "retry", Label: "retry the task or close the room", URL: "https://rooms.test/r/f5555555"}},
		{Kind: summary.NeedApproval, Type: summary.TypeBlocked, ID: "01J9A", Room: "q1111111",
			What:   "push to agent/q1111111",
			URL:    "https://rooms.test/r/q1111111#01J9A",
			Action: summary.NeedAction{Kind: "decide", Label: "open the room page to decide", URL: "https://rooms.test/r/q1111111#01J9A"}},
		{Kind: summary.NeedHold, Type: summary.TypeBlocked, ID: "waiting_human_driver", Room: "b4444444",
			What:   "the factory's task waits while a person drives this room: hand the driver back to start its next run",
			URL:    "https://rooms.test/r/b4444444",
			Action: summary.NeedAction{Kind: "release", Label: "hand the driver back to the factory", URL: "https://rooms.test/r/b4444444"}},
		{Kind: summary.NeedMerge, Type: summary.TypeReview, ID: "33", Room: "r3333333",
			What:   "a maintainer approves PR #33: approve the head you read on the PR page; the merger merges that head",
			URL:    "https://github.com/Smana/a/pull/33",
			Action: summary.NeedAction{Kind: "merge", Label: "approve the head on the pull request", URL: "https://github.com/Smana/a/pull/33"}},
		{Kind: summary.NeedPlanReview, Type: summary.TypePlan, ID: "22", Room: "p2222222",
			What:   "the author or a maintainer reviews the proposed plan on issue #22, then approves, revises, or splits it",
			URL:    "https://github.com/Smana/a/issues/22",
			Action: summary.NeedAction{Kind: "plan", Label: "review the plan on the issue", URL: "https://github.com/Smana/a/issues/22"}},
		{Kind: summary.NeedQuestion, Type: summary.TypeQuestion, ID: "11", Room: "q1111111",
			What:   "@alice answers the scoper's question by editing issue #11",
			URL:    "https://github.com/Smana/a/issues/11",
			Action: summary.NeedAction{Kind: "answer", Label: "answer on issue #11", URL: "https://github.com/Smana/a/issues/11"}},
	}
	var got strings.Builder
	if err := Needs(&got, items, nil, Options{Format: Text, Rooms: "https://rooms.test"}); err != nil {
		t.Fatal(err)
	}
	wantBytes, err := os.ReadFile("testdata/needs_grouped.txt")
	if err != nil {
		t.Fatal(err)
	}
	if got.String() != string(wantBytes) {
		t.Fatalf("maku needs grouped output mismatch:\ngot:\n%s\nwant:\n%s", got.String(), string(wantBytes))
	}
}

// An empty list cut by a `since` says nothing new moved since then, never that nothing needs you: an
// older need is still open, and the header says how to list everything. Without a `since`, the empty
// list is the whole list and "nothing needs you" holds.
func TestNeedsEmptyHeaderNamesTheSince(t *testing.T) {
	now := time.Date(2026, 12, 2, 20, 0, 0, 0, time.UTC)
	since := time.Date(2026, 12, 2, 19, 49, 12, 0, time.UTC)
	for _, tc := range []struct {
		name   string
		items  []summary.Need
		since  time.Time
		want   string
		absent string
	}{
		{"no since: nothing needs you", nil, time.Time{}, "Needs across rooms · nothing needs you", "nothing new"},
		{"since: nothing new since that instant, and how to list everything", nil, since,
			"Needs across rooms · nothing new since 2026-12-02 19:49 UTC (maku needs --since 1970-01-01T00:00:00Z lists everything)",
			"nothing needs you"},
		{"since with items: the count as ever", needsItems(), since, "2 needs you", "nothing new"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var b strings.Builder
			if err := Needs(&b, tc.items, nil, Options{Format: Text, Now: now, Since: tc.since}); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(b.String(), tc.want) {
				t.Errorf("lacks %q:\n%s", tc.want, b.String())
			}
			if strings.Contains(b.String(), tc.absent) {
				t.Errorf("says %q:\n%s", tc.absent, b.String())
			}
		})
	}
}

func TestNeedsWithTeamSection(t *testing.T) {
	mine := []summary.Need{
		{
			Kind:   summary.NeedMention,
			Type:   summary.TypeQuestion,
			ID:     "12",
			Room:   "3kq7x2ma",
			Author: "alice",
			What:   "@alice mentioned you in Team",
			URL:    "https://rooms.test/r/3kq7x2ma#team",
			Action: summary.NeedAction{
				Kind:  "comment",
				Label: "open Team discussion",
				URL:   "https://rooms.test/r/3kq7x2ma#team",
			},
		},
	}
	team := []summary.Need{
		{
			Kind:   summary.NeedApproval,
			Type:   summary.TypeBlocked,
			ID:     "01J9A",
			Room:   "26zfnuxm",
			Author: "alice",
			What:   "push to agent/26zfnuxm",
			URL:    "https://rooms.test/r/26zfnuxm#01J9A",
			Action: summary.NeedAction{
				Kind:  "decide",
				Label: "decide in the room",
				URL:   "https://rooms.test/r/26zfnuxm#01J9A",
			},
		},
		{
			Kind:   summary.NeedReview,
			Type:   summary.TypeReview,
			ID:     "55",
			Room:   "4kq7x2mb",
			PR:     55,
			Author: "carol",
			What:   "a maintainer reviews PR #55: the head is yours to read and the merge follows your review",
			URL:    "https://github.com/Smana/a/pull/55",
			Action: summary.NeedAction{
				Kind:  "review",
				Label: "review PR #55",
				URL:   "https://github.com/Smana/a/pull/55",
			},
		},
	}

	t.Run("mine and team renders both sections in order", func(t *testing.T) {
		var md, text strings.Builder
		if err := NeedsWithTeam(&md, mine, team, nil, Options{Format: Markdown, Rooms: "https://rooms.test"}); err != nil {
			t.Fatal(err)
		}
		if err := NeedsWithTeam(&text, mine, team, nil, Options{Format: Text, Rooms: "https://rooms.test"}); err != nil {
			t.Fatal(err)
		}
		root, src := parse(md.String())
		shown := plain(root, src)
		for _, want := range []string{
			"1 needs you",
			"2 team",
			"open Team discussion",
			"Team needs you can unblock",
			"by @carol",
			"by @alice",
			"review PR #55",
			"decide in the room",
		} {
			if !strings.Contains(shown, want) {
				t.Errorf("markdown plain text lacks %q:\n%s", want, shown)
			}
		}
		for _, want := range []string{
			"https://rooms.test/r/3kq7x2ma#team",
			"**Team needs you can unblock**",
			"https://github.com/Smana/a/pull/55",
			"https://rooms.test/r/26zfnuxm#01J9A",
		} {
			if !strings.Contains(md.String(), want) {
				t.Errorf("markdown lacks %q:\n%s", want, md.String())
			}
		}
		// Team section comes after direct items and keeps inbox urgency order (review before blocked).
		teamIdx := strings.Index(shown, "Team needs you can unblock")
		revIdx := strings.Index(shown, "review PR #55")
		apprIdx := strings.Index(shown, "decide in the room")
		if teamIdx < 0 || revIdx < teamIdx || apprIdx < revIdx {
			t.Errorf("unexpected ordering in markdown:\n%s", md.String())
		}
		for _, want := range []string{
			"1 needs you · 2 team",
			"Team needs you can unblock",
			"by @carol",
			"by @alice",
		} {
			if !strings.Contains(text.String(), want) {
				t.Errorf("text lacks %q:\n%s", want, text.String())
			}
		}
		if strings.Contains(text.String(), "](") {
			t.Errorf("text has markdown link syntax:\n%s", text.String())
		}
	})

	t.Run("empty mine with team still renders team section", func(t *testing.T) {
		var b strings.Builder
		if err := NeedsWithTeam(&b, nil, team, nil, Options{Format: Markdown, Rooms: "https://rooms.test"}); err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"nothing needs you · 2 team", "**Team needs you can unblock**", "by @alice"} {
			if !strings.Contains(b.String(), want) {
				t.Errorf("lacks %q:\n%s", want, b.String())
			}
		}
	})

	t.Run("empty team omits team heading", func(t *testing.T) {
		var b strings.Builder
		if err := NeedsWithTeam(&b, mine, nil, nil, Options{Format: Markdown, Rooms: "https://rooms.test"}); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(b.String(), "Team needs you can unblock") {
			t.Errorf("unexpected team heading:\n%s", b.String())
		}
	})

	t.Run("hostile team item text and author stay inert", func(t *testing.T) {
		hostile := []summary.Need{{
			Kind:   summary.NeedApproval,
			ID:     "01BAD",
			Room:   "26zfnuxm",
			Author: "[bad](https://evil.test)",
			What:   "run](https://evil.test) | <b>x</b> \u202e now",
			URL:    "https://rooms.test/r/26zfnuxm#01BAD",
			Action: summary.NeedAction{Kind: "decide", Label: "decide in the room", URL: "https://rooms.test/r/26zfnuxm#01BAD"},
		}}
		var md strings.Builder
		if err := NeedsWithTeam(&md, nil, hostile, nil, Options{Format: Markdown, Rooms: "https://rooms.test"}); err != nil {
			t.Fatal(err)
		}
		assertInert(t, md.String(), "https://rooms.test", []string{"run](https://evil.test)", "<b>x</b>"})
	})
}
