// SPDX-License-Identifier: Apache-2.0

package skillrequest

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	for name, c := range map[string]struct {
		body    string
		want    Request
		request bool
		invalid bool
		kind    Kind // the kind a refusal still carries (R13)
	}{
		"an ordinary issue is no request": {body: "Fix the link in docs/a.md", request: false},
		"an empty body is no request":     {body: "\n\n", request: false},
		"generate with a sentence": {body: "skill: generate How we cut a release notes entry\n\nmore words",
			want: Request{Kind: Generate, Sentence: "How we cut a release notes entry"}, request: true},
		"leading blank lines and CRLF are tolerated": {body: "\r\n\r\nskill: generate  Run the chart checks \r\nrest",
			want: Request{Kind: Generate, Sentence: "Run the chart checks"}, request: true},
		"a lessons line is ordinary text now": {body: "skill: generate Chart changes\nlessons: L-3 L-7",
			want: Request{Kind: Generate, Sentence: "Chart changes"}, request: true},
		"generate without a sentence": {body: "skill: generate", request: true, invalid: true, kind: Generate},
		"a sentence over 1024 bytes":  {body: "skill: generate " + strings.Repeat("a", 1025), request: true, invalid: true, kind: Generate},
		"no kind":                     {body: "skill:", request: true, invalid: true},
		"an unknown kind":             {body: "skill: rewrite x", request: true, invalid: true},
		"import with a ref and roles": {body: "skill: import anthropics/skills skills/pdf v1.2\nroles: implementer tester",
			want: Request{Kind: Import, Source: Source{Repository: "anthropics/skills", Path: "skills/pdf", Ref: "v1.2"},
				Roles: []string{"implementer", "tester"}}, request: true},
		"import with path@ref and roles": {body: "skill: import anthropics/skills skills/pdf@v1.2\nroles: implementer",
			want: Request{Kind: Import, Source: Source{Repository: "anthropics/skills", Path: "skills/pdf", Ref: "v1.2"},
				Roles: []string{"implementer"}}, request: true},
		"import without a ref": {body: "skill: import anthropics/skills skills/pdf\nroles: implementer",
			want: Request{Kind: Import, Source: Source{Repository: "anthropics/skills", Path: "skills/pdf"},
				Roles: []string{"implementer"}}, request: true},
		"import with empty @ref":        {body: "skill: import anthropics/skills skills/pdf@\nroles: implementer", request: true, invalid: true, kind: Import},
		"import with both @ref and arg": {body: "skill: import anthropics/skills skills/pdf@v1 v2\nroles: implementer", request: true, invalid: true, kind: Import},
		"import with traversal ref":     {body: "skill: import anthropics/skills skills/pdf a..b\nroles: implementer", request: true, invalid: true, kind: Import},
		"import without roles":          {body: "skill: import a/b skills/x", request: true, invalid: true, kind: Import},
		"import with a judge role":      {body: "skill: import a/b skills/x\nroles: judge", request: true, invalid: true, kind: Import},
		"import with a parent path":     {body: "skill: import a/b ../x\nroles: implementer", request: true, invalid: true, kind: Import},
		"import with an absolute path":  {body: "skill: import a/b /x\nroles: implementer", request: true, invalid: true, kind: Import},
		"remove":                        {body: "skill: remove release-notes", want: Request{Kind: Remove, Name: "release-notes"}, request: true},
		"remove with a bad name":        {body: "skill: remove Release_Notes", request: true, invalid: true, kind: Remove},
		"remove with two names":         {body: "skill: remove a b", request: true, invalid: true, kind: Remove},
	} {
		t.Run(name, func(t *testing.T) {
			got, request, err := Parse(c.body)
			if request != c.request {
				t.Fatalf("isRequest = %v, want %v", request, c.request)
			}
			if c.invalid {
				if !errors.Is(err, ErrInvalid) {
					t.Fatalf("err = %v, want ErrInvalid", err)
				}
				if got.Kind != c.kind {
					t.Fatalf("Kind on refusal = %q, want %q", got.Kind, c.kind)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(got, c.want) {
				t.Fatalf("Parse = %+v, %v; want %+v", got, err, c.want)
			}
		})
	}
}
