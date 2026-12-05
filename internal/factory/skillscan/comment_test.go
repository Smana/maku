// SPDX-License-Identifier: Apache-2.0

package skillscan

import (
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/skilllint"
)

func TestComment(t *testing.T) {
	const head = "1a2b3c4d5e6f7a8b9c0d1a2b3c4d5e6f7a8b9c0d"
	rep := &Report{Version: "2.13.9", Complete: false, Incomplete: "osv offline", Max: "HIGH", Findings: []Finding{
		{Severity: "HIGH", Category: "remote_code", File: "chart-bump/scripts/x.sh", Line: 3, Title: "pipes `curl` to sh | <img src=x> @someone [x](https://evil)"},
	}}
	lint := map[string][]skilllint.Note{"chart-bump": {{Rule: "network_call", Path: "scripts/x.sh", Msg: "m"}}}
	lint["evil"] = []skilllint.Note{{Rule: "network_call", Path: "scripts/`a`|<b>.sh", Msg: "m"}}
	got := Comment(head, rep, nil, lint, RequiredPinned, "main")
	for _, want := range []string{Marker(head), "skill_security", "`/factory skill-override " + head + " <reason>`", "chart-bump/scripts/x.sh:3", "network_call", "osv offline"} {
		if !strings.Contains(got, want) {
			t.Errorf("comment lacks %q:\n%s", want, got)
		}
	}
	for _, inert := range []string{"<img", "`curl`", "<b>", "`a`", "@someone", "[x](", "| <"} {
		if strings.Contains(got, inert) {
			t.Fatalf("scanner text %q not made inert:\n%s", inert, got)
		}
	}
	if strings.Contains(got, "advisory") {
		t.Fatal("a pinned required check is not advisory")
	}
	for req, want := range map[Required]string{
		RequiredNo:      "this hold is advisory: no ruleset on `main` requires `maku/skill-scan` from the merger App",
		RequiredUnknown: "the hold binds only where branch protection requires `maku/skill-scan` from the merger App",
	} {
		if c := Comment(head, rep, nil, nil, req, "main"); !strings.Contains(c, want) {
			t.Errorf("Required %d: comment lacks %q", req, want)
		}
	}
	failed := Comment(head, nil, &Failure{Code: "timeout"}, nil, RequiredPinned, "main")
	if !strings.Contains(failed, "scan failed: `timeout`") || !strings.Contains(failed, "skill_security") {
		t.Fatalf("failure comment:\n%s", failed)
	}
	if low := Comment(head, &Report{Max: "LOW", Complete: true}, nil, nil, RequiredPinned, "main"); strings.Contains(low, "skill_security") {
		t.Fatalf("a low report is not held:\n%s", low)
	}
}

func TestCommentIsBounded(t *testing.T) {
	const head = "1a2b3c4d5e6f7a8b9c0d1a2b3c4d5e6f7a8b9c0d"
	long := strings.Repeat("x", 10_000)
	fs := make([]Finding, 50)
	for i := range fs {
		fs[i] = Finding{Severity: "LOW", File: long, Category: long, Title: long}
	}
	lint := map[string][]skilllint.Note{}
	for _, d := range []string{"a", "b", "c", "d", "e"} {
		for range skilllint.MaxNotes {
			lint[d] = append(lint[d], skilllint.Note{Rule: long, Path: long, Msg: long})
		}
	}
	got := Comment(head, &Report{Max: "LOW", Complete: true, Findings: fs}, nil, lint, RequiredPinned, "main")
	if len(got) > 60000 {
		t.Fatalf("comment is %d bytes", len(got))
	}
	if !strings.Contains(got, "30 more findings not shown") || !strings.Contains(got, "more lint notes not shown") {
		t.Fatalf("the cut is not stated:\n%s", got[len(got)-500:])
	}
}

func TestCellIsInert(t *testing.T) {
	for name, tc := range map[string]struct{ in, absent string }{
		"an entity cannot make a mention": {in: "&#64;user", absent: "&#64;"},
		"a hash makes no cross-reference": {in: "owner/repo#12", absent: "#"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := cell(tc.in); strings.Contains(got, tc.absent) {
				t.Fatalf("cell(%q) = %q, holds %q", tc.in, got, tc.absent)
			}
		})
	}
	if got := cell(`\[a\](x)`); got != `\\'a\\'(x)` {
		t.Fatalf("backslashes and brackets not made inert: %q", got)
	}
	if got := cell("<b> & c"); got != "'b' &amp; c" {
		t.Fatalf("cell = %q", got)
	}
	if got := cell("a|b\nc"); got != "a/b c" {
		t.Fatalf("cell = %q, want one cell on one line", got)
	}
}

func TestCommentWithNoAnswerIsFailed(t *testing.T) {
	const head = "1a2b3c4d5e6f7a8b9c0d1a2b3c4d5e6f7a8b9c0d"
	for name, rep := range map[string]*Report{"no report": nil, "an unbuilt report": {}} {
		t.Run(name, func(t *testing.T) {
			got := Comment(head, rep, nil, nil, RequiredPinned, "main")
			if !strings.Contains(got, "scan failed") || !strings.Contains(got, HoldReason) {
				t.Fatalf("comment:\n%s", got)
			}
		})
	}
}

func TestCellMakesNoBareLink(t *testing.T) {
	for _, in := range []string{"https://evil.example", "see www.evil.example", "HTTP://X", "WwW.evil.example"} {
		got := strings.ToLower(cell(in))
		if strings.Contains(got, "://") || strings.Contains(got, "www.") {
			t.Fatalf("cell(%q) = %q still links", in, got)
		}
	}
}

func TestCommentSaysWhenTheLintFoundNothing(t *testing.T) {
	got := Comment("abc", &Report{Max: "LOW", Complete: true}, nil, map[string][]skilllint.Note{"chart-bump": nil}, RequiredPinned, "main")
	if !strings.Contains(got, "### Lint (informs only)\n\nNo lint notes.") {
		t.Fatalf("comment %q", got)
	}
}
