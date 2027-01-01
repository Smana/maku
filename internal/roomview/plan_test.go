// SPDX-License-Identifier: Apache-2.0

package roomview

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/intake"
)

// hostilePlan is plan/v1 with every field a model writes carrying the markup that would matter if a
// view let it through: a heading, a link, an autolink, emphasis and a script tag.
func hostilePlan() intake.Plan {
	p := intake.Plan{
		APIVersion:         intake.APIVersion,
		Rev:                1,
		Planner:            intake.Planner{Model: "tier-frontier", Surface: "slack", At: time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC)},
		Repository:         "smana/ai-native-ref",
		RepositoryEvidence: []intake.Evidence{{Kind: "path", Text: "# README.md says so"}},
		Alternatives:       []intake.Alternative{{Repository: "smana/other", Why: "**also** mentions it"}},
		Issues: []intake.Issue{
			{Index: 1, Title: "# the install link [is dead](https://evil.example)", Body: "## What is wrong\nThe link 404s, see https://evil.example\n## What it should be\nA link.\n## Acceptance check\nIt resolves.", Class: "docs-links", Roles: []string{"scoper", "implementer", "reviewer"}},
			{Index: 2, Title: "docs: the guide names `v1`", Body: "## What is wrong\nThe guide is stale.\n## What it should be\nCurrent.\n## Acceptance check\nIt is current.", Class: "docs-links", Roles: []string{"implementer"}, DependsOn: []int{1}},
		},
		Budget:   intake.Budget{CeilingUSD: 1.5, Source: "channel:maxCostUSD"},
		Question: &intake.Question{Text: "**which page**?", Recommended: intake.Answer{Answer: "the guide", Why: "it holds <script>alert(1)</script> the link"}},
	}
	p.Hash = intake.Hash(p)
	return p
}

// CD18: the plan a person reads is the plan, with a model's title a code span, its body a fenced
// block and its question escaped — never a heading, a link or a list of its own.
func TestPlanGivesAModelsTextNoStructure(t *testing.T) {
	var b bytes.Buffer
	if err := Plan(&b, hostilePlan(), intake.TemplateLabel, Options{Format: Markdown, Now: time.Date(2026, 11, 5, 10, 0, 0, 0, time.UTC)}); err != nil {
		t.Fatal(err)
	}
	md := b.String()
	root, src := parse(md)
	// flat is the view's plain text plus the text of its code spans: a model's title, question and
	// evidence sit in code spans by design, and this reads what a person sees either way.
	flat := plain(root, src) + "\n" + strings.Join(codeSpans(md), "\n")
	for _, want := range []string{
		intake.TemplateLabel,  // the label a degraded plan is never without
		"$1.50",               // the ceiling, from the broker's budget
		"channel:maxCostUSD",  // and where the number came from
		"smana/ai-native-ref", // the repository it files into
		"docs-links",          // each issue's class
		"scoper, implementer, reviewer",
		"waits for #1",
		"which page", // the question, escaped
		"mentions it",
		"README.md says so",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("the view does not carry %q:\n%s", want, md)
		}
	}
	if !strings.Contains(md, hostilePlan().Hash) {
		t.Errorf("the view does not carry the plan's hash:\n%s", md)
	}
	assertInert(t, md, rooms, []string{"# the install link", "evil.example", "which page", "script", "mentions it", "README.md says so"})
	// The body's own headings stay text in its fence: an issue's draft is what it says it is.
	if strings.Count(md, "## What is wrong") != 2 {
		t.Fatalf("a body's heading left its block:\n%s", md)
	}
}

// A terminal's view is the same facts without Markdown: no emphasis, no code spans, no fence.
func TestPlanTextForATerminal(t *testing.T) {
	var b bytes.Buffer
	if err := Plan(&b, hostilePlan(), "", Options{Format: Text, Now: time.Date(2026, 11, 5, 10, 0, 0, 0, time.UTC)}); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	// The view's own markup is what must be gone: a model's text is quoted as it wrote it, so the
	// emphasis it typed is not this package's.
	head, _, _ := strings.Cut(out, "\n\n")
	if strings.Contains(head, "**") || strings.Contains(head, "`") || strings.Contains(out, "```") {
		t.Fatalf("a terminal's view holds Markdown:\n%s", out)
	}
	for _, want := range []string{"Plan · smana/ai-native-ref", "$1.50", "docs-links", "which page"} {
		if !strings.Contains(out, want) {
			t.Errorf("the text view does not carry %q:\n%s", want, out)
		}
	}
}

// P5: a pinned issue says so in the plan view; an unpinned one says nothing about a pin.
func TestPlanShowsThePin(t *testing.T) {
	p := hostilePlan()
	var b bytes.Buffer
	if err := Plan(&b, p, "", Options{Format: Text, Now: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.String(), "pinned: profile") {
		t.Fatalf("an unpinned plan shows a pin:\n%s", b.String())
	}
	p.Issues[0].Profile = "review-frontier"
	b.Reset()
	if err := Plan(&b, p, "", Options{Format: Text, Now: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "pinned: workflow review-frontier, a maintainer's choice") {
		t.Fatalf("the pin is not shown:\n%s", b.String())
	}
}

// A plan over several repositories says where each issue goes, and shows the project it makes: the
// umbrella issue is filed with the rest, so its words are confirmed with the rest.
func TestPlanShowsTheProjectItMakes(t *testing.T) {
	p := hostilePlan()
	render := func(f Format) string {
		t.Helper()
		var b bytes.Buffer
		if err := Plan(&b, p, "", Options{Format: f, Now: time.Now()}); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	if out := render(Text); strings.Contains(out, "· in ") || strings.Contains(out, "New project") {
		t.Fatalf("a plan of one repository says more than it did:\n%s", out)
	}
	p.Issues[1].Repository = "smana/web"
	p.NewProject = intake.NewProject{Title: "# Ship [it](https://evil.example)", Body: "# Why\n[click](https://evil.example)"}
	for _, want := range []string{
		"New project \"# Ship [it](https://evil.example)\", an umbrella issue in smana/ai-native-ref",
		"1. \"# the install link [is dead](https://evil.example)\" · in smana/ai-native-ref",
		"2. \"docs: the guide names `v1`\" · in smana/web",
	} {
		if out := render(Text); !strings.Contains(out, want) {
			t.Errorf("the plan does not say %q:\n%s", want, out)
		}
	}
	md := render(Markdown)
	if !strings.Contains(md, "New project `# Ship [it](https://evil.example)`, an umbrella issue in") || !strings.Contains(md, "```\n# Why\n[click](https://evil.example)\n```") {
		t.Fatalf("the project's words have structure of their own:\n%s", md)
	}
}

// Legacy plans keep their own Question and hash; ranked plans expose only the first gap through
// that same compatibility view rather than making older renderers understand a second question list.
func TestLegacyPlanCompatibility(t *testing.T) {
	legacy := hostilePlan()
	legacyHash := intake.Hash(legacy)
	var before bytes.Buffer
	if err := Plan(&before, legacy, "", Options{Format: Text}); err != nil {
		t.Fatal(err)
	}
	if intake.Hash(legacy) != legacyHash || !strings.Contains(before.String(), "which page") {
		t.Fatalf("legacy rendering changed: %s", before.String())
	}

	ranked := legacy
	ranked.Question = nil
	ranked.Gaps = []intake.Gap{
		{ID: "g1", Text: "first ranked?", Recommended: intake.Answer{Answer: "first answer"}},
		{ID: "g2", Text: "second ranked?", Recommended: intake.Answer{Answer: "second answer"}},
	}
	var after bytes.Buffer
	if err := Plan(&after, ranked, "", Options{Format: Text}); err != nil {
		t.Fatal(err)
	}
	out := after.String()
	if !strings.Contains(out, "first ranked?") || !strings.Contains(out, "first answer") ||
		strings.Contains(out, "second ranked?") || strings.Contains(out, "second answer") {
		t.Fatalf("ranked compatibility view is not only the first gap:\n%s", out)
	}
	if intake.Hash(ranked) != legacyHash {
		t.Fatal("display gaps changed the legacy plan hash")
	}
}

// A body holding a fence of its own is fenced by a longer one: the block never closes early.
func TestPlanFencesOutrunTheBody(t *testing.T) {
	p := hostilePlan()
	p.Issues[0].Body = "## What is wrong\n```\nnot a fence\n```"
	var b bytes.Buffer
	if err := Plan(&b, p, "", Options{Format: Markdown}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "````\n## What is wrong") {
		t.Fatalf("the fence does not outrun the body:\n%s", b.String())
	}
}

// #456: evidence the model wrote is shown as its claim, and a served model that differs from the
// alias is named, so neither a guess nor a model swap reads as a verified fact.
func TestPlanLabelsUnverifiedEvidenceAndServedModel(t *testing.T) {
	p := hostilePlan()
	p.RepositoryEvidence = []intake.Evidence{{Kind: intake.ModelClaim, Text: "FACTORY_STATUS.md is missing"}}
	p.Planner.ServedModel = "mistral-medium-2604"
	var b bytes.Buffer
	if err := Plan(&b, p, "", Options{Format: Text}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Why this repository (unverified", "served by mistral-medium-2604"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("missing %q:\n%s", want, b.String())
		}
	}
}

func TestPlanStripsControlAndBidiFromIssueBody(t *testing.T) {
	p := hostilePlan()
	p.Issues[0].Body = "line1\r\n\x1b[31mred\x1b[0m\t\x1b]8;;https://evil.example\x07click\x1b]8;;\x07\rfake\u202ereversed\u2066iso"
	for _, tc := range []struct {
		name   string
		format Format
	}{
		{"text", Text},
		{"markdown", Markdown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var b bytes.Buffer
			if err := Plan(&b, p, "", Options{Format: tc.format}); err != nil {
				t.Fatal(err)
			}
			out := b.String()
			for _, forbidden := range []string{"\x1b", "\x07", "\r", "\u202e", "\u2066"} {
				if strings.Contains(out, forbidden) {
					t.Errorf("output still contains %q:\n%q", forbidden, out)
				}
			}
			if !strings.Contains(out, "line1\n[31mred[0m\t]8;;https://evil.exampleclick]8;;fakereversediso") {
				t.Errorf("expected sanitized body with preserved newline and tab:\n%q", out)
			}
		})
	}
}
