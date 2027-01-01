// SPDX-License-Identifier: Apache-2.0

package config

import (
	"os"
	"regexp"
	"testing"
)

// B13, plan PR11: a grant binds to the resolved class, its mode excluded.
func TestResolvedHash(t *testing.T) {
	cl := Class{AllowedFiles: []string{"^docs/.+$"}, HoldoutChecks: []string{"a", "b"}}
	live, shadow := cl, cl
	live.Live, shadow.Shadow = true, true
	h := ResolvedHash(live)
	if h != ResolvedHash(shadow) || h != ResolvedHash(cl) {
		t.Fatal("the mode changed the hash")
	}
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(h) {
		t.Fatalf("hash %q is not 64 lowercase hex digits", h)
	}
	if ShortHash(h) != h[:12] {
		t.Fatalf("short hash %q", ShortHash(h))
	}
	swapped := cl
	swapped.HoldoutChecks = []string{"b", "a"}
	if ResolvedHash(swapped) == h {
		t.Fatal("holdoutChecks are hashed as written, as Structural compares them")
	}
	if ResolvedHash(cl, cl) == h {
		t.Fatal("two variants hash as one")
	}
	if ShortHash("abc") != "abc" {
		t.Fatal("a short input is its own short hash")
	}
}

// WS13: two files that run the same workflow give the same hash, and each setting that changes gives another.
func TestWorkflowHash(t *testing.T) {
	long, err := os.ReadFile("testdata/platform-workflows.yaml")
	if err != nil {
		t.Fatal(err)
	}
	const short = `workflows:
  standard: {models: {reviewer: gemini-standard}, effort: {reviewer: medium}}
  careful: {models: {scoper: gemini-standard, reviewer: gemini-standard}, effort: {scoper: low, reviewer: medium}}
`
	whole, tuned := mustParse(t, metered+string(long)), mustParse(t, metered+short)
	for _, name := range []string{WorkflowStandard, WorkflowCareful} {
		if a, b := whole.WorkflowHash(name), tuned.WorkflowHash(name); a != b || !regexp.MustCompile(`^[0-9a-f]{12}$`).MatchString(a) {
			t.Errorf("%s: %q written whole, %q written short", name, a, b)
		}
	}

	was := mustParse(t, metered).WorkflowHash(WorkflowCareful)
	for name, tc := range map[string]struct {
		file string
		same bool
	}{
		"a description":        {"workflows: {careful: {description: Ours.}}", true},
		"what it already runs": {"workflows: {careful: {budget: frontier, overrides: {implementer: {judge: evidence}}}}\nloops: {default: {stallSteps: 80}}", true},
		"another workflow":     {"workflows: {quick: {budget: light, stepUp: none}}", true},
		"a model":              {"workflows: {careful: {models: {scoper: gemini-standard}}}", false},
		"an effort":            {"workflows: {careful: {effort: {scoper: low}}}", false},
		"a stage's setting":    {"workflows: {careful: {overrides: {implementer: {judge: none}}}}", false},
		"a budget":             {"workflows: {careful: {budget: standard}}", false},
		"the stall steps":      {"loops: {default: {stallSteps: 90}}", false},
		"a row's model":        {"loops: {careful: {models: {reviewer: {standard: gemini-standard}}}}", false},
		"its scoper's model, from a triager's row": {"loops: {default: {models: {triager: {standard: gemini-standard}}}}", false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := mustParse(t, metered+tc.file+"\n").WorkflowHash(WorkflowCareful); (got == was) != tc.same {
				t.Fatalf("it was %s, it is %s", was, got)
			}
		})
	}
	t.Run("a triager's row, but its scoper has a model", func(t *testing.T) {
		withScoper := mustParse(t, metered+"workflows: {careful: {models: {scoper: gemini-standard}}}\n").WorkflowHash(WorkflowCareful)
		withBoth := mustParse(t, metered+"workflows: {careful: {models: {scoper: gemini-standard}}}\nloops: {default: {models: {triager: {standard: gemini-standard}}}}\n").WorkflowHash(WorkflowCareful)
		if withBoth != withScoper {
			t.Fatalf("it was %s, it is %s", withScoper, withBoth)
		}
	})
	if got := tuned.WorkflowHash("nope"); got != "" {
		t.Errorf("an unknown workflow has a hash: %s", got)
	}
}

// WP2: tasks of two releases are compared by this hash, so it must read the same workflow the same way for ever.
func TestAWorkflowKeepsItsHashInALaterRelease(t *testing.T) {
	releases, err := shippedReleases()
	if err != nil {
		t.Fatal(err)
	}
	first := mustParse(t, metered).under(releases[0])
	for name, want := range map[string]string{WorkflowQuick: "000a7e641769", WorkflowStandard: "1ac3906fad71", WorkflowCareful: "0442e0031885"} {
		if got := first.WorkflowHash(name); got != want {
			t.Errorf(`%s, as %s shipped it, has the hash %s, and its tasks recorded %s: the page would show a change nobody made.
Leave a new setting out of WorkflowHash while it has the value that changes nothing.`, name, releases[0].Version, got, want)
		}
	}
}
