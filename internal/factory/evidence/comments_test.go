// SPDX-License-Identifier: Apache-2.0

package evidence

import (
	"context"
	"errors"
	"testing"
)

// A comment of the factory counts as the factory last wrote it, whoever else edited it since, and its
// history is read only when the last editor is somebody else. testdata/examples.json holds what the count
// makes of each.
func TestSettleComments(t *testing.T) {
	v := func(by, text string, minute int) BodyVersion {
		return BodyVersion{At: at(1, minute), Editor: by, Text: text}
	}
	f, posted := people.Factory, v(people.Factory, "posted", 0)
	for name, tc := range map[string]struct {
		author, editor, want string // editor "-": nobody edited it
		versions             []BodyVersion
		read, unread         bool
	}{
		"never edited":                    {author: f, editor: "-", want: "now"},
		"edited by the factory":           {author: f, editor: f, want: "now"},
		"edited by an outsider":           {author: f, editor: "mallory", versions: []BodyVersion{v("mallory", "now", 9), posted}, read: true, want: "posted"},
		"edited by a maintainer":          {author: f, editor: "Smana", versions: []BodyVersion{v("Smana", "now", 9), posted}, read: true, want: "posted"},
		"edited by an account now gone":   {author: f, editor: "", versions: []BodyVersion{v("", "now", 9), posted}, read: true, want: "posted"},
		"by the factory, then by another": {author: f, editor: "mallory", versions: []BodyVersion{v("mallory", "now", 9), v(f, "later", 5), posted}, read: true, want: "later"},
		"by another, then by the factory": {author: f, editor: f, want: "now"},
		"its history unreadable":          {author: f, editor: "mallory", read: true, unread: true},
		"its history without the factory": {author: f, editor: "mallory", versions: []BodyVersion{v("mallory", "now", 9)}, read: true, unread: true},
		"the factory's text gone":         {author: f, editor: "mallory", versions: []BodyVersion{v("mallory", "now", 9), {At: at(1, 0), Editor: f, Gone: true}}, read: true, unread: true},
		"somebody else's comment":         {author: "Smana", editor: "mallory", want: "now"},
	} {
		t.Run(name, func(t *testing.T) {
			c := Comment{Node: "IC_1", Author: Actor{Login: tc.author}, Body: "now"}
			if tc.editor != "-" {
				c.EditedAt, c.Editor = at(1, 9), tc.editor
			}
			read := false
			p, err := SettleComments(t.Context(), PR{Comments: []Comment{c}}, f, func(_ context.Context, node string) ([]BodyVersion, error) {
				read = node == "IC_1"
				if tc.versions == nil {
					return nil, errors.New("github: 502")
				}
				return tc.versions, nil
			})
			if got := p.Comments[0]; err != nil || got.Body != tc.want || got.Unread != tc.unread || p.CommentsCut != tc.unread || read != tc.read {
				t.Fatalf("%q unread %v, cut %v, history read %v, %v", got.Body, got.Unread, p.CommentsCut, read, err)
			}
		})
	}
}
