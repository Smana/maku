// SPDX-License-Identifier: Apache-2.0

package narrate

import (
	"fmt"
	"strings"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/rooms"
	"github.com/Smana/maku/internal/lessons"
)

func lessonID(l rooms.Lesson) string {
	if l.ID != "" {
		return l.ID
	}
	return lessons.ID(l.Number)
}

// LessonLearned acknowledges a newly taught repository lesson in the issue or pull request thread
// where the `/factory remember` command was posted.
func LessonLearned(_ *v1alpha1.Task, commentID int64, l rooms.Lesson) Event {
	id := lessonID(l)
	scope := "for all tasks"
	if l.Class != "" {
		scope = fmt.Sprintf("for `%s` tasks", l.Class)
	}
	return Event{
		Key:   fmt.Sprintf("lesson-learned-%d", commentID),
		Class: ClassChanged,
		Body:  fmt.Sprintf("Learned **%s** %s: \"%s\". Used from the next run. Undo: `/factory forget %s`.", id, scope, l.Text, id),
	}
}

// LessonForgotten acknowledges stopping a repository lesson via `/factory forget L-<n>`.
func LessonForgotten(_ *v1alpha1.Task, commentID int64, l rooms.Lesson) Event {
	id := lessonID(l)
	body := fmt.Sprintf("Stopped **%s**. It will no longer be used in runs.", id)
	if l.Text != "" {
		body = fmt.Sprintf("Stopped **%s**: \"%s\". It will no longer be used in runs.", id, l.Text)
	}
	return Event{
		Key:   fmt.Sprintf("lesson-forgotten-%d", commentID),
		Class: ClassChanged,
		Body:  body,
	}
}

// LessonRefused explains to the commenter why a lesson command could not be applied.
func LessonRefused(_ *v1alpha1.Task, commentID int64, author, why string) Event {
	body := why
	if login := strings.TrimPrefix(strings.TrimSpace(author), "@"); login != "" {
		body = fmt.Sprintf("@%s: %s", login, why)
	}
	return Event{
		Key:   fmt.Sprintf("lesson-refused-%d", commentID),
		Class: ClassNeedsYou,
		Body:  body,
	}
}

// LessonRefusalReason maps a lesson refusal code and optional detail to the reply sentence shown
// on GitHub.
func LessonRefusalReason(code lessons.Refusal, detail string) string {
	switch code {
	case lessons.TextEmpty:
		return "Write the lesson text after `/factory remember`."
	case lessons.TextTooLong:
		if detail == "" {
			detail = "too long"
		}
		return fmt.Sprintf("The lesson is %s. Shorten it and post the command again.", detail)
	case lessons.TextHasSecret:
		return "The lesson looks like it contains a secret, so it was not stored."
	case lessons.TextHasMarkup:
		return "Write the lesson as one plain paragraph: no headings, HTML comments or code fences."
	case lessons.LimitReached:
		return "This repository has 200 open lessons. Stop or codify some on /learning first."
	case lessons.NotPermitted:
		return "Only maintainers with write access can teach lessons."
	case lessons.Disabled:
		return "Learning is off for this Maku install."
	case lessons.NoSuchLesson:
		return "There is no lesson with that id in this repository."
	case lessons.BadTransition:
		return "That lesson is not active and cannot be stopped."
	default:
		return "The lesson command could not be applied."
	}
}
