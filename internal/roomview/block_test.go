// SPDX-License-Identifier: Apache-2.0

package roomview

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Smana/maku/internal/summary"
)

var updateBlockGolden = flag.Bool("update-block-golden", false, "rewrite roomview block golden files")

func TestBlockGoldens(t *testing.T) {
	cases := map[string]BlockIn{
		"started": {
			State:   BlockStarted,
			Status:  "Planning",
			Title:   "Add retry to the uploader",
			Issue:   412,
			Elapsed: 10 * time.Second,
			Next:    "Maku plans, writes and reviews it. You are asked only if it needs you.",
			PageURL: "https://maku.example/r/acme-api-412",
			Waiting: 2,
		},
		"needs_you": {
			State:    BlockNeedsYou,
			Status:   "Waiting on your answer",
			Title:    "Add retry to the uploader",
			Issue:    412,
			Elapsed:  9 * time.Minute,
			MicroUSD: 310_000,
			Need:     &summary.Need{Kind: "question", What: "how many retries before giving up?"},
			Next:     "answer here, or on the task page.",
			PageURL:  "https://maku.example/r/acme-api-412#q-3",
		},
		"finished_merged": {
			State:    BlockFinished,
			Outcome:  "merged",
			Status:   "Merged",
			Title:    "Add retry to the uploader",
			Issue:    412,
			Elapsed:  41 * time.Minute,
			MicroUSD: 1_940_000,
			PRURL:    "https://github.com/acme/api/pull/431",
			PageURL:  "https://maku.example/r/acme-api-412",
		},
		"unchanged_no_forms": {
			State:   BlockUnchanged,
			Outcome: "not_started",
			Title:   "Add retry to the uploader",
			Lines:   []string{"This agent cannot show Maku's confirmation, so nothing was filed. The plan is kept."},
			Next:    "run this in a terminal to confirm and start it:",
			Command: "maku start --plan p_8f3a",
		},
		"refused": {
			State: BlockRefused,
			Lines: []string{
				"Maku cannot plan this yet.",
				"Planning is turned off on this deployment.",
			},
			Next: "ask whoever runs Maku to turn it on (setting: `human.intake.plan.internal`).",
		},
		"mixed_repo_markdown_and_long_title": {
			State:    BlockRunning,
			Title:    "Fix [click](https://evil.example) **bold** " + strings.Repeat("a", 90),
			Issue:    99,
			Repo:     "acme/api",
			Mixed:    true,
			Elapsed:  14 * time.Minute,
			MicroUSD: 820_000,
			PageURL:  "https://maku.example/r/acme-api-99",
			Waiting:  1,
		},
	}

	dir := filepath.Join("testdata", "block")
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			got := Block(in)
			if utf8.RuneCountInString(got) > maxBlockRunes {
				t.Fatalf("block exceeds %d runes: %d", maxBlockRunes, utf8.RuneCountInString(got))
			}
			lower := strings.ToLower(got)
			for _, bad := range []string{"room", "factory"} {
				if strings.Contains(lower, bad) {
					t.Errorf("block contains forbidden word %q:\n%s", bad, got)
				}
			}
			path := filepath.Join(dir, name+".md")
			if *updateBlockGolden {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(got+"\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read golden %s: %v (run with -update-block-golden)", path, err)
			}
			if got+"\n" != string(want) {
				t.Fatalf("golden mismatch for %s:\ngot:\n%s\nwant:\n%s", name, got, string(want))
			}
		})
	}
}

func TestBlockStatesHasTenEntries(t *testing.T) {
	if len(BlockStates) != 10 {
		t.Fatalf("len(BlockStates) = %d, want 10", len(BlockStates))
	}
}

func TestInboxBlock(t *testing.T) {
	if got := InboxBlock(nil); got != "**Nothing is waiting on you.**" {
		t.Fatalf("empty inbox = %q", got)
	}
	got := InboxBlock([]InboxItem{
		{Issue: 412, Title: "Add retry", Need: "a question", Elapsed: 9 * time.Minute},
	})
	want := "**Waiting on you**\n- #412 Add retry · a question · 9 min"
	if got != want {
		t.Fatalf("inbox =\n%s\nwant:\n%s", got, want)
	}
}

func TestInboxBlockWithTeam(t *testing.T) {
	if got := InboxBlockWithTeam(nil, nil); got != "**Nothing is waiting on you.**" {
		t.Fatalf("empty = %q", got)
	}
	mine := []InboxItem{
		{
			ID:      "3kq7x2ma",
			Issue:   77,
			Need:    "@alice mentioned you in Team",
			URL:     "https://rooms.test/r/3kq7x2ma#team",
			Elapsed: 5 * time.Minute,
		},
	}
	team := []InboxItem{
		{
			ID:      "26zfnuxm",
			Issue:   412,
			Author:  "alice",
			Need:    "approve push to agent/26zfnuxm",
			Elapsed: 3 * time.Minute,
		},
	}
	got := InboxBlockWithTeam(mine, team)
	for _, want := range []string{
		"**Waiting on you**",
		"#77",
		"`@alice` mentioned you in Team",
		"[Team](https://rooms.test/r/3kq7x2ma#team)",
		"**Team needs you can unblock**",
		"#412 · by @alice · approve push to agent/26zfnuxm · 3 min",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("InboxBlockWithTeam lacks %q:\n%s", want, got)
		}
	}
	lower := strings.ToLower(got)
	for _, bad := range []string{"room", "factory"} {
		if strings.Contains(lower, bad) && !strings.Contains(got, "https://rooms.test") {
			t.Errorf("InboxBlockWithTeam contains forbidden word %q:\n%s", bad, got)
		}
	}

	onlyTeam := InboxBlockWithTeam(nil, team)
	if !strings.HasPrefix(onlyTeam, "**Nothing is waiting on you.**\n\n**Team needs you can unblock**\n") {
		t.Fatalf("only team =\n%s", onlyTeam)
	}
}

func TestBlockAuthorAndTeamComments(t *testing.T) {
	t.Run("renders By and compact Team (recent) section", func(t *testing.T) {
		longBody := strings.Repeat("a", 220)
		got := Block(BlockIn{
			State:  BlockRunning,
			Status: "Implementing",
			Issue:  412,
			Title:  "Add retry",
			Author: "alice",
			TeamComments: []TeamComment{
				{Seq: 10, Author: "alice", Via: "web", Text: "Should we bump timeout?"},
				{Seq: 11, Author: "bob", Via: "slack", Text: "Yes [click](https://evil.test) @channel **bold**"},
				{Seq: 12, Author: "carol", Via: "cli", Text: longBody},
			},
			PageURL: "https://maku.example/r/k3f7q2ab",
		})
		for _, want := range []string{
			"By: @alice",
			"Team (recent):",
			"- @alice: Should we bump timeout?",
			"- @bob (via Slack):",
			"`@channel`",
			"- @carol (via CLI): " + strings.Repeat("a", 199) + "…",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("block missing %q:\n%s", want, got)
			}
		}
		if strings.Contains(got, strings.Repeat("a", 200)) {
			t.Errorf("comment body was not truncated to 200 runes:\n%s", got)
		}
		assertInert(t, got, "https://maku.example", nil)
		lower := strings.ToLower(got)
		for _, bad := range []string{"room", "factory"} {
			if strings.Contains(lower, bad) {
				t.Errorf("block contains forbidden word %q:\n%s", bad, got)
			}
		}
	})

	t.Run("omits By and Team section when empty", func(t *testing.T) {
		got := Block(BlockIn{
			State:   BlockRunning,
			Status:  "Implementing",
			Issue:   412,
			Title:   "Add retry",
			PageURL: "https://maku.example/r/k3f7q2ab",
		})
		if strings.Contains(got, "By:") || strings.Contains(got, "Team (recent):") {
			t.Fatalf("unexpected By or Team section:\n%s", got)
		}
	})

	t.Run("truncates multi-byte UTF-8 CJK and emoji comments cleanly at 200 runes", func(t *testing.T) {
		mb := strings.Repeat("日本語🎉", 60) // 240 runes
		got := Block(BlockIn{
			State:   BlockRunning,
			Status:  "Implementing",
			Issue:   412,
			Title:   "UTF-8 test",
			PageURL: "https://maku.example/r/k3f7q2ab",
			TeamComments: []TeamComment{
				{Seq: 1, Author: "alice", Via: "web", Text: mb},
			},
		})
		if !utf8.ValidString(got) {
			t.Fatalf("block is not valid UTF-8: %q", got)
		}
		wantPrefix := "- @alice: " + string([]rune(mb)[:199]) + "…"
		if !strings.Contains(got, wantPrefix) {
			t.Fatalf("missing clean 200-rune multi-byte truncation:\n%s", got)
		}
		if strings.Contains(got, string([]rune(mb)[:200])) {
			t.Fatalf("multi-byte comment exceeded 200 runes:\n%s", got)
		}
	})
}

func TestBlockTeamCommentsBudgetPreservesTrustedLines(t *testing.T) {
	// 3 punctuation-heavy 200-rune comments whose backslash escaping would exceed maxBlockRunes
	// if unbudgeted.
	noisy := strings.Repeat("*_[a](https://evil.test)_* ", 10)
	pageURL := "https://maku.example/r/k3f7q2ab#01APPROVAL"
	prURL := "https://github.com/acme/api/pull/431"
	got := Block(BlockIn{
		State:    BlockNeedsYou,
		Status:   "Waiting on you",
		Issue:    412,
		Title:    "Add retry to the uploader",
		Author:   "alice",
		Elapsed:  9 * time.Minute,
		MicroUSD: 310_000,
		Need:     &summary.Need{Kind: "approval", What: "push to agent/k3f7q2ab"},
		Next:     "decide this approval on the task page.",
		PageURL:  pageURL,
		PRURL:    prURL,
		Waiting:  2,
		TeamComments: []TeamComment{
			{Seq: 1, Author: "alice", Via: "web", Text: noisy},
			{Seq: 2, Author: "bob", Via: "slack", Text: noisy},
			{Seq: 3, Author: "carol", Via: "cli", Text: noisy},
		},
	})
	if n := utf8.RuneCountInString(got); n > maxBlockRunes {
		t.Fatalf("block length = %d runes, want <= %d:\n%s", n, maxBlockRunes, got)
	}
	if !utf8.ValidString(got) {
		t.Fatalf("block is invalid UTF-8")
	}
	for _, want := range []string{
		"Next: decide this approval on the task page.",
		"[Task page](" + pageURL + ")",
		"[Pull request](" + prURL + ")",
		"Also waiting on you: 2 tasks",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("trusted line truncated away (missing %q):\n%s", want, got)
		}
	}
	assertInert(t, got, "https://maku.example", nil)

	// When trusted structural lines leave almost no room, Team (recent) is dropped cleanly rather
	// than cutting Next: or links.
	tight := Block(BlockIn{
		State:   BlockNeedsYou,
		Status:  "Waiting on you",
		Issue:   412,
		Title:   "Tight budget",
		Lines:   []string{strings.Repeat("word ", 210)},
		Next:    "decide this approval on the task page.",
		PageURL: pageURL,
		TeamComments: []TeamComment{
			{Seq: 1, Author: "alice", Via: "web", Text: "Should be dropped to preserve Next and links"},
		},
	})
	if n := utf8.RuneCountInString(tight); n > maxBlockRunes {
		t.Fatalf("tight block length = %d, want <= %d", n, maxBlockRunes)
	}
	for _, want := range []string{"Next: decide this approval on the task page.", "[Task page](" + pageURL + ")"} {
		if !strings.Contains(tight, want) {
			t.Errorf("tight block missing %q:\n%s", want, tight)
		}
	}
	if strings.Contains(tight, "Team (recent):") {
		t.Errorf("tight block kept Team header despite exhausted budget:\n%s", tight)
	}
}

// A refusal's candidate line names a task the developer can pick: the issue, its title made inert,
// the repository and the id to pass back.
func TestCandidateLine(t *testing.T) {
	for _, c := range []struct {
		name                  string
		id, title, repo, want string
		issue                 int
	}{
		{"issue and title", "aaaaaaaa", "Fix the dead link", "Smana/maku", "- #42 Fix the dead link (Smana/maku) · `aaaaaaaa`", 42},
		{"markdown in the title is inert", "bbbbbbbb", "[click](http://x) **now**", "Smana/maku", "- #7 `[click](http://x)` \\*\\*now\\*\\* (Smana/maku) · `bbbbbbbb`", 7},
		{"no issue yet", "cccccccc", "", "Smana/maku", "- (Smana/maku) · `cccccccc`", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := CandidateLine(c.id, c.issue, c.title, c.repo); got != c.want {
				t.Fatalf("got  %q\nwant %q", got, c.want)
			}
		})
	}
}
