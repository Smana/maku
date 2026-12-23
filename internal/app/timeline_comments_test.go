// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"fmt"
	"testing"

	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/forge/forgetest"
	"github.com/Smana/maku/internal/factory/policyview"
)

// quick is a forge whose REST times show no edit: it was made in the second of the comment.
type quick struct{ *forgetest.Fake }

func (f quick) RecentComments(ctx context.Context, n int) ([]forge.Comment, error) {
	cs, err := f.Fake.RecentComments(ctx, n)
	for i := range cs {
		cs[i].Edited = false
	}
	return cs, err
}

// The decision timeline shows a comment of the factory as the factory last wrote it, and links one that
// cannot be read.
func TestTheTimelineReadsACommentAsTheFactoryWroteIt(t *testing.T) {
	const factory = "ogenki-agent-factory[bot]"
	says := func(reason string) string {
		return "<!-- agent-factory-decision head=a1 class=docs decision=shadow:" + reason + " files=1/0 -->"
	}
	for name, tc := range map[string]struct {
		edits  [][2]string // login, reason
		lose   bool
		quick  bool
		want   string
		unread int
	}{
		"never edited":                           {want: "posted"},
		"edited by the factory":                  {edits: [][2]string{{factory, "later"}}, want: "later"},
		"edited by an outsider":                  {edits: [][2]string{{"mallory", "forged"}}, want: "posted"},
		"by an outsider, then by the factory":    {edits: [][2]string{{"mallory", "forged"}, {factory, "later"}}, want: "later"},
		"by an outsider, its history unreadable": {edits: [][2]string{{"mallory", "forged"}}, lose: true, unread: 1},
		"by an outsider, within its second":      {edits: [][2]string{{"mallory", "forged"}}, quick: true, want: "posted"},
	} {
		t.Run(name, func(t *testing.T) {
			f := forgetest.NewFake()
			f.Author = factory
			f.SetPR(forge.PR{Number: 9})
			id, err := f.CommentWithID(t.Context(), 9, says("posted"))
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range tc.edits {
				if err := f.EditCommentAs(e[0], id, says(e[1])); err != nil {
					t.Fatal(err)
				}
			}
			if tc.lose {
				f.LoseCommentVersions(fmt.Sprintf("IC_%d", id))
			}
			var gh timelineForge = f
			if tc.quick {
				gh = quick{f}
			}
			cs, err := commentReader(gh, factory)(t.Context(), 9)
			if err != nil {
				t.Fatal(err)
			}
			tl, got := policyview.Decisions("o/r", 9, factory, cs), ""
			for _, d := range tl.Decisions {
				got += d.Reason
			}
			if got != tc.want || len(tl.Unread) != tc.unread {
				t.Fatalf("%q, unread %v", got, tl.Unread)
			}
		})
	}
}
