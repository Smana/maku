// SPDX-License-Identifier: Apache-2.0

package reconciler

import "testing"

func TestParseLessonCommand(t *testing.T) {
	cases := []struct {
		name string
		body string
		want lessonCommand
		ok   bool
	}{
		{
			name: "remember single line",
			body: "/factory remember Run x",
			want: lessonCommand{Verb: "remember", Text: "Run x"},
			ok:   true,
		},
		{
			name: "remember multi-line up to blank line",
			body: "/factory remember Run x\nwhen charts change.\n\nThanks!",
			want: lessonCommand{Verb: "remember", Text: "Run x when charts change."},
			ok:   true,
		},
		{
			name: "remember CRLF multi-line",
			body: "/factory remember Run x\r\nwhen charts change.\r\n",
			want: lessonCommand{Verb: "remember", Text: "Run x when charts change."},
			ok:   true,
		},
		{
			name: "remember after prose",
			body: "Looks good.\n\n/factory remember Run x",
			want: lessonCommand{Verb: "remember", Text: "Run x"},
			ok:   true,
		},
		{
			name: "remember stops before code fence",
			body: "/factory remember Run x\n```\ncode\n```",
			want: lessonCommand{Verb: "remember", Text: "Run x"},
			ok:   true,
		},
		{
			name: "quoted remember ignored",
			body: "> /factory remember x",
			ok:   false,
		},
		{
			name: "fenced backticks remember ignored",
			body: "```\n/factory remember x\n```",
			ok:   false,
		},
		{
			name: "fenced tildes remember ignored",
			body: "~~~\n/factory remember x\n~~~",
			ok:   false,
		},
		{
			name: "indented remember ignored",
			body: " /factory remember x",
			ok:   false,
		},
		{
			name: "longer verb ignored",
			body: "/factory rememberx",
			ok:   false,
		},
		{
			name: "bare remember returns empty text",
			body: "/factory remember",
			want: lessonCommand{Verb: "remember", Text: ""},
			ok:   true,
		},
		{
			name: "bare remember with trailing spaces returns empty text",
			body: "/factory remember   \nfollowing text",
			want: lessonCommand{Verb: "remember", Text: ""},
			ok:   true,
		},
		{
			name: "forget valid id",
			body: "/factory forget L-3",
			want: lessonCommand{Verb: "forget", Number: 3},
			ok:   true,
		},
		{
			name: "forget with trailing spaces",
			body: "/factory forget L-12   ",
			want: lessonCommand{Verb: "forget", Number: 12},
			ok:   true,
		},
		{
			name: "forget without L- prefix ignored",
			body: "/factory forget 3",
			ok:   false,
		},
		{
			name: "forget L-0 ignored",
			body: "/factory forget L-0",
			ok:   false,
		},
		{
			name: "forget with extra tokens ignored",
			body: "/factory forget L-3 extra",
			ok:   false,
		},
		{
			name: "quoted forget ignored",
			body: "> /factory forget L-3",
			ok:   false,
		},
		{
			name: "fenced forget ignored",
			body: "```\n/factory forget L-3\n```",
			ok:   false,
		},
		{
			name: "bare forget ignored",
			body: "/factory forget",
			ok:   false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := parseLessonCommand(tc.body)
			if ok != tc.ok || got != tc.want {
				t.Fatalf("parseLessonCommand(%q) = (%+v, %v), want (%+v, %v)", tc.body, got, ok, tc.want, tc.ok)
			}
		})
	}
}
