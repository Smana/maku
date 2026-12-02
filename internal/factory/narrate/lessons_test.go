// SPDX-License-Identifier: Apache-2.0

package narrate

import (
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/rooms"
	"github.com/Smana/maku/internal/lessons"
)

func TestLessonReplies(t *testing.T) {
	tk := task()

	got := LessonLearned(tk, 42, rooms.Lesson{ID: "L-12", Number: 12, Class: "docs", Text: "Run x"})
	wantBody := "Learned **L-12** for `docs` tasks: \"Run x\". Used from the next run. Undo: `/factory forget L-12`."
	if got.Key != "lesson-learned-42" || got.Class != ClassChanged || got.Body != wantBody {
		t.Fatalf("LessonLearned(classed) = %+v, want key=lesson-learned-42 body=%q", got, wantBody)
	}

	gotAll := LessonLearned(tk, 43, rooms.Lesson{ID: "L-5", Number: 5, Text: "Run x"})
	wantAll := "Learned **L-5** for all tasks: \"Run x\". Used from the next run. Undo: `/factory forget L-5`."
	if gotAll.Key != "lesson-learned-43" || gotAll.Body != wantAll {
		t.Fatalf("LessonLearned(all) = %+v, want body=%q", gotAll, wantAll)
	}

	forgot := LessonForgotten(tk, 44, rooms.Lesson{ID: "L-12", Number: 12, Text: "Run x"})
	if forgot.Key != "lesson-forgotten-44" || forgot.Class != ClassChanged || !strings.Contains(forgot.Body, "**L-12**") || !strings.Contains(forgot.Body, "Run x") {
		t.Fatalf("LessonForgotten = %+v", forgot)
	}

	refused := LessonRefused(tk, 45, "alice", LessonRefusalReason(lessons.TextTooLong, "600 bytes, at most 500"))
	if refused.Key != "lesson-refused-45" || refused.Class != ClassNeedsYou ||
		!strings.Contains(refused.Body, "@alice") ||
		!strings.Contains(refused.Body, "The lesson is 600 bytes, at most 500. Shorten it and post the command again.") {
		t.Fatalf("LessonRefused = %+v", refused)
	}

	refusals := map[lessons.Refusal]string{
		lessons.TextEmpty:     "Write the lesson text after `/factory remember`.",
		lessons.TextTooLong:   "The lesson is 600 bytes, at most 500. Shorten it and post the command again.",
		lessons.TextHasSecret: "The lesson looks like it contains a secret, so it was not stored.",
		lessons.TextHasMarkup: "Write the lesson as one plain paragraph: no headings, HTML comments or code fences.",
		lessons.LimitReached:  "This repository has 200 open lessons. Stop or codify some on /learning first.",
		lessons.NotPermitted:  "Only maintainers with write access can teach lessons.",
		lessons.Disabled:      "Learning is off for this Maku install.",
	}
	for code, want := range refusals {
		detail := ""
		if code == lessons.TextTooLong {
			detail = "600 bytes, at most 500"
		}
		if got := LessonRefusalReason(code, detail); got != want {
			t.Errorf("LessonRefusalReason(%q) = %q, want %q", code, got, want)
		}
	}
	for _, code := range []lessons.Refusal{lessons.NoSuchLesson, lessons.BadTransition} {
		if got := LessonRefusalReason(code, ""); got == "" {
			t.Errorf("LessonRefusalReason(%q) is empty", code)
		}
	}
}
