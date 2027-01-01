// SPDX-License-Identifier: Apache-2.0

package roomview

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/projectwire"
)

func projectRows() []projectwire.Row {
	return []projectwire.Row{
		{ID: "k3f7a2qz", Title: "SSO for tenants", URL: "https://github.com/acme/platform/issues/412", Repository: "acme/platform", Issue: 412,
			State: "open", Repositories: 2, Progress: projectwire.Progress{Done: 3, Total: 7}, NeedsYou: 2, Open: 4},
		{ID: "n5h7c4sb", Title: "Billing export", URL: "https://github.com/acme/billing/issues/9", Repository: "acme/billing", Issue: 9,
			State: "open", Repositories: 1, Progress: projectwire.Progress{Done: 0, Total: 0}},
		{ID: "m4g7b3ra", Title: "Audit log", URL: "https://github.com/acme/platform/issues/300", Repository: "acme/platform", Issue: 300,
			State: "closed", Repositories: 1, Progress: projectwire.Progress{Done: 5, Total: 5}},
	}
}

func projects1(t *testing.T, rows []projectwire.Row, o Options) string {
	t.Helper()
	var b bytes.Buffer
	if err := Projects(&b, rows, o); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestProjectsGolden(t *testing.T) {
	md := projects1(t, projectRows(), Options{Format: Markdown, Now: now, Rooms: rooms})
	golden(t, "projects.md", md)
	golden(t, "projects.txt", projects1(t, projectRows(), textOpts(now)))
	assertInert(t, md, rooms, nil)
}

func TestProjectsView(t *testing.T) {
	text := projects1(t, projectRows(), textOpts(now))
	for _, want := range []string{
		"Projects · 2 open · 2 need you\n",
		"PROJECT", "REPOSITORIES", "PROGRESS", "NEEDS YOU", "OPEN", "ID",
		"SSO for tenants", "3/7", "k3f7a2qz",
		"Audit log (closed)", "5/5",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the text view lacks %q:\n%s", want, text)
		}
	}
	if got := projects1(t, nil, textOpts(now)); got != "Projects · 0 open\n" {
		t.Fatalf("no project: %q", got)
	}
}

// A title is GitHub's text: it cannot break the table, start a link or carry a control sequence.
func TestProjectsViewKeepsATitleInert(t *testing.T) {
	rows := []projectwire.Row{{ID: "k3f7a2qz", Title: "a | b [x](https://evil.example) \x1b[2J<b>", State: "open"}}
	md := projects1(t, rows, Options{Format: Markdown, Now: now, Rooms: rooms})
	assertInert(t, md, rooms, nil)
	if text := projects1(t, rows, textOpts(now)); strings.ContainsRune(text, '\x1b') {
		t.Fatalf("the text view carries an escape sequence: %q", text)
	}
	if lines := strings.Split(strings.TrimRight(md, "\n"), "\n"); len(lines) != 5 {
		t.Fatalf("a hostile title changed the table's shape: %d lines\n%s", len(lines), md)
	}
}

func projectDetailView() projectwire.View {
	cost := int64(3_400_000)
	return projectwire.View{
		Schema: projectwire.Schema, ID: "k3f7a2qz", Title: "SSO for tenants", URL: "https://github.com/acme/platform/issues/412",
		Repository: "acme/platform", Issue: 412, State: "open", Progress: projectwire.Progress{Done: 3, Total: 8}, NeedsYou: 2, CostMicroUSD: &cost,
		Amount: &projectwire.Amount{ApprovedMicroUSD: 35_700_000, SpentMicroUSD: 3_400_000, LeftMicroUSD: 22_100_000}, Pending: 1, MayControl: true,
		Start: &projectwire.Start{Issues: []projectwire.StartIssue{{Repository: "acme/platform", Issue: 416}}, AmountMicroUSD: 5_100_000,
			Others: []projectwire.StartOthers{{Repository: "octo/lib", Issues: 1}}},
		Steps: []projectwire.Step{
			{Number: 1, State: projectwire.StepDone, Members: []projectwire.Member{
				{Repository: "acme/platform", Issue: 413, Title: "OAuth callback", URL: "https://github.com/acme/platform/issues/413", State: "closed",
					Room: "huwttc64", Author: "alice", Reason: projectwire.ReasonDone, Status: &projectwire.Status{Kind: "done", Icon: "✓", Text: "Merged in #58"},
					PullRequests: []projectwire.PullRequest{{Repository: "acme/platform", Number: 58, State: "merged", URL: "https://github.com/acme/platform/pull/58"}}},
			}},
			{Number: 2, State: projectwire.StepNow, Releases: []projectwire.Release{
				{Repository: "acme/platform", State: "done", Title: "platform v1.4.0-rc.1", Text: "is out"},
			}, Members: []projectwire.Member{
				{Repository: "acme/platform", Issue: 414, Title: "Session cookie", URL: "https://github.com/acme/platform/issues/414", State: "open",
					Room: "26zfnuxm", Author: "bob", Reason: projectwire.ReasonNeedsYou, NeedsYou: true, WaitedBy: 2,
					Status: &projectwire.Status{Kind: "waiting-you", Icon: "⏳", Text: "Waiting for you — approve a pending action"},
					Need:   &projectwire.Need{Room: "26zfnuxm", Kind: "approval", ID: "a7", Label: "Review", Text: "Approve a pending action"}},
				{Repository: "acme/web", Issue: 19, Title: "Login button", URL: "https://github.com/acme/web/issues/19", State: "open", Room: "k3vlmkwq",
					Author: "alice", Reason: projectwire.ReasonRunning, Status: &projectwire.Status{Kind: "running", Icon: "●", Text: "Running — implementer, 12 min"}},
			}},
			{Number: 3, State: projectwire.StepLater, Releases: []projectwire.Release{
				{Repository: "octo/lib", State: "waiting", Title: "You release octo/lib", Text: "now that #2 is merged. Maku sees the new version by itself.", WaitedBy: 1, Need: "Release octo/lib"},
				{Repository: "acme/web", State: "waiting", Title: "web needs a release", Text: "once #19 is merged.", WaitedBy: 1},
			}, Members: []projectwire.Member{
				{Repository: "acme/platform", Issue: 415, Title: "Audit events", URL: "https://github.com/acme/platform/issues/415", State: "open",
					Reason: projectwire.ReasonBlocked, Status: &projectwire.Status{Kind: "waiting", Icon: "⏳", Text: "Waits for #414, an octo/lib release and a web release"}},
			}},
			{Number: 4, State: projectwire.StepDone, Members: []projectwire.Member{
				{Repository: "acme/web", Issue: 20, Title: "Logout button", State: "closed", Reason: projectwire.ReasonDone},
				{Repository: "octo/lib", Issue: 3, Title: "A flag", State: "closed", Reason: projectwire.ReasonDropped},
			}},
		},
		NotStarted: []projectwire.Member{
			{Repository: "acme/platform", Issue: 416, Title: "A page for the docs", State: "open", Reason: projectwire.ReasonNotStarted,
				Status: &projectwire.Status{Kind: "not-started", Icon: "○", Text: "Not started"}},
			{Repository: "octo/lib", Issue: 4, Title: "Another flag", State: "open", Room: "d2k9x4mf", Author: "alice", Reason: projectwire.ReasonStopped,
				Status: &projectwire.Status{Kind: "stopped", Icon: "■", Text: "Stopped — cancelled"}},
		},
	}
}

func projectDetail1(t *testing.T, v projectwire.View, o Options) string {
	t.Helper()
	var b bytes.Buffer
	if err := ProjectDetail(&b, v, o); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestProjectDetailGolden(t *testing.T) {
	v := projectDetailView()
	md := projectDetail1(t, v, Options{Format: Markdown, Now: now, Rooms: rooms})
	golden(t, "project-detail.md", md)
	golden(t, "project-detail.txt", projectDetail1(t, v, textOpts(now)))
	assertInert(t, md, rooms, nil)
}

func TestProjectDetailView(t *testing.T) {
	t.Run("a viewer who reads less is told how many issues of a step they cannot see", func(t *testing.T) {
		v := projectDetailView()
		v.Steps[0].Restricted, v.Steps[2].Restricted = 1, 2
		v.Steps[3] = projectwire.Step{Number: 4, State: projectwire.StepDone, Restricted: 1}
		v.Steps = append(v.Steps, projectwire.Step{Number: 5, State: projectwire.StepLater}) // a kind of step from a later broker
		out := projectDetail1(t, v, textOpts(now))
		for _, want := range []string{"\nStep 1 · done · platform#413 and 1 issue you can't see\n", "\nStep 4 · done · 1 issue you can't see\n",
			"\nStep 3\n- platform#415 Audit events · Waits for #414, an octo/lib release and a web release\n- 2 issues you can't see\n"} {
			if !strings.Contains(out, want) {
				t.Errorf("missing %q in:\n%s", want, out)
			}
		}
		if strings.Contains(out, "Step 5") {
			t.Errorf("a step with nothing to show has a heading:\n%s", out)
		}
	})

	t.Run("an older broker's answer, by repository", func(t *testing.T) {
		v := projectwire.View{ID: "k3f7a2qz", Title: "SSO for tenants", Progress: projectwire.Progress{Total: 2}, Groups: []projectwire.Group{
			{Repository: "acme/platform", Members: []projectwire.Member{{Issue: 415, Title: "Audit events", State: "open"}}},
			{Repository: "acme/web", Members: []projectwire.Member{{Issue: 20, Title: "Logout button", State: "closed"}}}}}
		want := "SSO for tenants · 0 of 2\nk3f7a2qz\n\nacme/platform\n- #415 Audit events · not started\n\nacme/web\n- #20 Logout button · closed\n"
		if out := projectDetail1(t, v, textOpts(now)); out != want {
			t.Errorf("got:\n%s\nwant:\n%s", out, want)
		}
	})

	t.Run("cost omitted when restricted is non-zero and footer joins counts", func(t *testing.T) {
		cost := int64(5_000_000)
		v := projectDetailView()
		v.CostMicroUSD = &cost
		v.Restricted = 2
		v.Unserved = 1
		v.Truncated = 3

		for name, o := range map[string]Options{
			"markdown": {Format: Markdown, Now: now, Rooms: rooms},
			"text":     textOpts(now),
		} {
			t.Run(name, func(t *testing.T) {
				out := projectDetail1(t, v, o)
				if strings.Contains(out, "$5.00") {
					t.Errorf("cost must be omitted while restricted > 0:\n%s", out)
				}
				if !strings.HasSuffix(out, "\n\n2 restricted · 1 unserved · 3 truncated\n") {
					t.Errorf("footer missing or malformed:\n%s", out)
				}
			})
		}
	})

	t.Run("closed project and partial footer", func(t *testing.T) {
		v := projectwire.View{
			ID:         "m4g7b3ra",
			Title:      "Audit log",
			Repository: "acme/platform",
			Issue:      300,
			State:      "closed",
			Progress:   projectwire.Progress{Done: 5, Total: 5},
			Unserved:   2,
		}
		out := projectDetail1(t, v, textOpts(now))
		for _, want := range []string{"Audit log (closed) · 5 of 5", "\n\n2 unserved\n"} {
			if !strings.Contains(out, want) {
				t.Errorf("missing %q in:\n%s", want, out)
			}
		}
		for _, unwanted := range []string{"restricted", "truncated", "need"} {
			if strings.Contains(out, unwanted) {
				t.Errorf("unexpected %q in:\n%s", unwanted, out)
			}
		}
	})
}

func TestProjectDetailKeepsTextInert(t *testing.T) {
	v := projectwire.View{
		ID:         "k3f7a2qz",
		Title:      "a | b [x](https://evil.example) *bold* \x1b[2J<b>",
		URL:        "https://evil.example/acme/platform/issues/412",
		Repository: "acme/platform",
		Issue:      412,
		State:      "open",
		Progress:   projectwire.Progress{Done: 0, Total: 1},
		Steps: []projectwire.Step{
			{
				Number: 1,
				State:  "[now](https://evil.example)",
				Releases: []projectwire.Release{{
					Title: "maku v1[x](https://evil.example)<b>", Text: "[cli](https://evil.example) <b>\x1b[31m", Need: "maku [v1](https://evil.example)<b>\x1b[31m",
				}},
				Members: []projectwire.Member{
					{
						Repository: "acme/[x](https://evil.example)",
						Need:       &projectwire.Need{Room: "bad)[x](https://evil.example", Text: "[press](https://evil.example)<b>"},

						Issue:  10,
						Title:  "fix [click](https://evil.example) <script>alert(1)</script> \x1b[31m",
						URL:    "https://evil.example/issue/10",
						State:  "open",
						Room:   "bad)[x](https://evil.example",
						Author: "[eve](https://evil.example)<b>",
						Status: &projectwire.Status{Text: "see https://evil.example <i>"},
						PullRequests: []projectwire.PullRequest{
							{Number: 12, URL: "https://evil.example/pull/12"},
						},
					},
				},
			},
		},
	}
	md := projectDetail1(t, v, Options{Format: Markdown, Now: now, Rooms: rooms})
	assertInert(t, md, rooms, nil)
	if text := projectDetail1(t, v, textOpts(now)); strings.ContainsRune(text, '\x1b') {
		t.Fatalf("text view carries an escape sequence: %q", text)
	}
	slack := projectDetail1(t, v, Options{Format: Slack, Now: now, Rooms: rooms})
	if strings.Contains(slack, "<b>") || strings.Contains(slack, "<script>") {
		t.Fatalf("slack view carries unescaped angle brackets:\n%s", slack)
	}
	// Hidden-only room ID must not emit an empty room token.
	hidden := projectwire.View{
		ID:       "k3f7a2qz",
		Title:    "Hidden room",
		Progress: projectwire.Progress{Done: 0, Total: 1},
		Steps:    []projectwire.Step{{Number: 1, State: projectwire.StepNow, Members: []projectwire.Member{{Issue: 1, Title: "x", State: "open", Room: "\u200b"}}}},
	}
	if out := projectDetail1(t, hidden, Options{Format: Markdown, Now: now, Rooms: rooms}); strings.Contains(out, "`  `") {
		t.Fatalf("hidden-only room emitted empty code span:\n%s", out)
	}
}
