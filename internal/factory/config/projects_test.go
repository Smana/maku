// SPDX-License-Identifier: Apache-2.0

package config

import (
	"strings"
	"testing"
	"time"
)

// Projects are off unless projects.label is set, and the poller's period defaults to a minute.
func TestProjectsAreOffByDefault(t *testing.T) {
	c, err := Parse([]byte(good))
	if err != nil {
		t.Fatalf("Parse(good): %v", err)
	}
	if c.Projects.Enabled() || c.Projects.Label != "" {
		t.Errorf("projects = %+v, want off", c.Projects)
	}
	if got := c.Poll.ProjectsInterval(); got != 60*time.Second {
		t.Errorf("default poll.projects = %v, want 60s", got)
	}
	if got := (Poll{}).ProjectsInterval(); got != 60*time.Second {
		t.Errorf("a Poll built without defaults = %v, want 60s", got)
	}
}

func TestProjectsConfig(t *testing.T) {
	on := func(block string) string { return good + "\nprojects:\n" + block }
	for name, tc := range map[string]struct {
		raw  string
		want string // an error's text; "" parses
	}{
		"a label turns projects on":       {on("  label: maku/project\n"), ""},
		"an unknown key is a typo":        {on("  labels: maku/project\n"), `unknown field "labels"`},
		"a comma would list two labels":   {on("  label: \"a,b\"\n"), "projects.label"},
		"a padded label never matches":    {on("  label: \" maku/project\"\n"), "projects.label"},
		"a label longer than GitHub's 50": {on("  label: " + strings.Repeat("p", 51) + "\n"), "at most 50 characters"},
		"a trigger label, whatever its case": {on("  label: Factory/Ready\n"),
			"is Smana/cloud-native-ref's triggerLabel"},
		"a custom period": {strings.Replace(good, "meter: 30s}", "meter: 30s, projects: 5m}", 1) + "\nprojects:\n  label: maku/project\n", ""},
		"a zero period":   {strings.Replace(good, "meter: 30s}", "meter: 30s, projects: 0s}", 1), "poll.projects must be positive"},
	} {
		t.Run(name, func(t *testing.T) {
			c, err := Parse([]byte(tc.raw))
			if tc.want != "" {
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("err = %v, want %q", err, tc.want)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !c.Projects.Enabled() || c.Projects.Label != "maku/project" {
				t.Fatalf("projects = %+v", c.Projects)
			}
			if name == "a custom period" && c.Poll.ProjectsInterval() != 5*time.Minute {
				t.Fatalf("poll.projects = %v, want 5m", c.Poll.ProjectsInterval())
			}
		})
	}
}
