// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// startAgain is a broker that keeps which slices of plan h1 are filed, a developer's gh that files and
// labels issues from #101, and what each of them saw.
type startAgain struct {
	slices  int            // the plan's
	filed   map[int]int    // the broker's record: slice to issue
	refuse  bool           // the broker cannot keep a record
	labels  map[int]string // GitHub's: an issue's labels, joined
	started map[int]bool   // GitHub's history: an issue that has had factory/ready
	titles  []string       // what gh filed
	bodies  []string
	asked   []string
	failAt  string // the title gh fails to file
	noLabel int    // the issue gh fails to label factory/ready
	noStart bool   // the developer may file, not start
}

func (s *startAgain) handoff(path string, raw []byte) (int, string) {
	filed := []map[string]any{}
	for i := 1; i <= s.slices; i++ {
		if n := s.filed[i]; n > 0 {
			filed = append(filed, map[string]any{"index": i, "issue": n, "url": fmt.Sprintf("https://github.com/acme/web/issues/%d", n)})
		}
	}
	switch path {
	case "/api/handoffs/h1/check":
		issues := []map[string]any{}
		for i := 1; i <= s.slices; i++ {
			is := map[string]any{"index": i, "title": fmt.Sprintf("slice %d", i), "body": "## Goal", "profile": "standard"}
			if i > 1 {
				is["dependsOn"] = []int{i - 1}
			}
			issues = append(issues, is)
		}
		out, _ := json.Marshal(map[string]any{"id": "h1", "hash": "sha256:1", "canStart": !s.noStart, "canStartWhy": "not_enabled", "workflow": "standard",
			"repository": "acme/web", "title": "slice 1", "body": "## Goal", "wholePlans": true, "filed": filed,
			"plan": map[string]any{"repository": "acme/web", "issues": issues}})
		return http.StatusOK, string(out)
	case "/api/handoffs/h1/filed":
		var in struct{ Slice, Issue int }
		if s.refuse || json.Unmarshal(raw, &in) != nil {
			return http.StatusServiceUnavailable, `{"error":"unavailable","message":"the database is down"}`
		}
		s.filed[in.Slice] = in.Issue
		return http.StatusOK, `{"filed":[]}`
	}
	return http.StatusNotFound, `{"error":"not_found"}`
}

// run is `maku start --plan h1`, answering yes.
func (s *startAgain) run(t *testing.T) (string, error) {
	t.Helper()
	b := newMakuBroker(t)
	b.handoff = s.handoff
	r, out := configured(t, b)
	r.Ask = func(q string) (bool, error) { s.asked = append(s.asked, q); return true, nil }
	r.FileIssue = func(_ context.Context, repo, title, body string) (string, error) {
		if title == s.failAt {
			return "", errors.New("gh issue create: connection reset")
		}
		s.titles, s.bodies = append(s.titles, title), append(s.bodies, body)
		return fmt.Sprintf("https://github.com/%s/issues/%d", repo, 100+len(s.titles)), nil
	}
	r.AddLabel = func(_ context.Context, _ string, n int, label string) error {
		s.labels[n] += label + " "
		return nil
	}
	r.LabelIssue = func(_ context.Context, _ string, n int, label string) error {
		if n == s.noLabel {
			return errors.New("gh issue edit: connection reset")
		}
		s.labels[n] += label + " "
		s.started[n] = true
		return nil
	}
	r.IssueStarted = func(_ context.Context, _ string, n int) (bool, error) { return s.started[n], nil }
	err := r.Run(t.Context(), []string{"start", "--plan", "h1"})
	return out.String(), err
}

func newStartAgain(n int) *startAgain {
	return &startAgain{slices: n, filed: map[int]int{}, labels: map[int]string{}, started: map[int]bool{}}
}

func (s *startAgain) want(t *testing.T, issues int) {
	t.Helper()
	var titles []string
	for i := 1; i <= issues; i++ {
		titles = append(titles, fmt.Sprintf("slice %d", i))
		if got := s.labels[100+i]; got != "workflow:standard factory/ready " {
			t.Errorf("#%d is labelled %q", 100+i, got)
		}
	}
	if !slices.Equal(s.titles, titles) {
		t.Errorf("gh filed %q, want %q", s.titles, titles)
	}
}

func contains(t *testing.T, got string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

func TestTheSameStartCommandFilesOnlyTheRest(t *testing.T) {
	s := newStartAgain(3)
	s.failAt = "slice 3"
	_, err := s.run(t)
	if err == nil {
		t.Fatal("a filing that failed is no error")
	}
	contains(t, err.Error(), "filed 2 of 3 issues", "connection reset", "maku start --plan h1")

	s.failAt = ""
	out, err := s.run(t)
	if err != nil {
		t.Fatalf("the second start: %v\n%s", err, out)
	}
	s.want(t, 3)
	contains(t, out, "Filed already: https://github.com/acme/web/issues/101, https://github.com/acme/web/issues/102", "Filed https://github.com/acme/web/issues/103", "Started 3 issues")
	contains(t, s.bodies[2], "<!-- maku depends-on: #102 -->")
	if want := []string{"File and start? [y/N] ", "File the rest and start? [y/N] "}; !slices.Equal(s.asked, want) {
		t.Fatalf("asked %q, want %q", s.asked, want)
	}

	// The factory takes factory/ready off an issue as soon as it has its task: started all the same.
	for n := range s.labels {
		s.labels[n] = "workflow:standard "
	}
	out, err = s.run(t)
	if err != nil {
		t.Fatal(err)
	}
	contains(t, out, "This plan is filed and started already.")
	if len(s.titles) != 3 || s.labels[101] != "workflow:standard " {
		t.Fatalf("started again: filed %q, #101 is labelled %q", s.titles, s.labels[101])
	}
	if len(s.asked) != 2 {
		t.Fatalf("asked again about a plan with nothing left to do: %q", s.asked)
	}
}

func TestTheSameStartCommandLabelsWhatWasLeftUnlabelled(t *testing.T) {
	for _, n := range []int{1, 2} {
		t.Run(fmt.Sprintf("%d issues", n), func(t *testing.T) {
			s := newStartAgain(n)
			s.noLabel = 100 + n
			_, err := s.run(t)
			if err == nil {
				t.Fatal("a label that failed is no error")
			}
			contains(t, err.Error(), fmt.Sprintf("filed https://github.com/acme/web/issues/%d without factory/ready", 100+n), "maku start --plan h1")

			s.noLabel = 0
			s.labels[100+n] = "" // the first run's workflow label: put again below, as GitHub would keep one
			out, err := s.run(t)
			if err != nil {
				t.Fatal(err)
			}
			s.want(t, n)
			contains(t, out, "Started")
			if last := s.asked[len(s.asked)-1]; last != "Start what is not started yet? [y/N] " {
				t.Fatalf("asked %q", last)
			}
		})
	}
}

// Someone who may not start tasks files the plan once too, and is asked nothing they cannot do.
func TestAFiledPlanWaitsForSomeoneWhoMayStartIt(t *testing.T) {
	for _, tc := range []struct {
		slices int
		first  string
		second string
	}{
		{slices: 1, first: "Filed https://github.com/acme/web/issues/101 (not started: ", second: "Already filed https://github.com/acme/web/issues/101 (not started: "},
		{slices: 2, first: "Not started: ", second: "Not started: "},
	} {
		t.Run(fmt.Sprintf("%d issues", tc.slices), func(t *testing.T) {
			s := newStartAgain(tc.slices)
			s.noStart = true
			if out, err := s.run(t); err != nil || !strings.Contains(out, tc.first) {
				t.Fatalf("the first start: %v\n%s", err, out)
			}
			out, err := s.run(t)
			if err != nil {
				t.Fatal(err)
			}
			contains(t, out, tc.second)
			if len(s.titles) != tc.slices || len(s.asked) != 1 {
				t.Fatalf("filed %q, asked %q", s.titles, s.asked)
			}
		})
	}
}

func TestAnIssueTheBrokerCouldNotRecordIsSaid(t *testing.T) {
	s := newStartAgain(2)
	s.refuse = true
	out, err := s.run(t)
	if err != nil {
		t.Fatal(err)
	}
	contains(t, out, "Started 2 issues", "Maku could not record #101 (the database is down): do not start this plan again, it would be filed twice.")
	if strings.Count(out, "could not record") != 1 {
		t.Fatalf("the same warning more than once:\n%s", out)
	}
}

// Another start would file again what the broker could not record: an error must not ask for one.
func TestAStartThatMustNotBeRunAgainSaysSo(t *testing.T) {
	for name, stop := range map[string]func(*startAgain){
		"gh cannot file":  func(s *startAgain) { s.failAt = "slice 3" },
		"gh cannot label": func(s *startAgain) { s.noLabel = 102 },
	} {
		t.Run(name, func(t *testing.T) {
			s := newStartAgain(3)
			s.refuse = true
			stop(s)
			out, err := s.run(t)
			if err == nil || strings.Contains(err.Error(), "maku start --plan") {
				t.Fatalf("the error asks to start again: %v", err)
			}
			contains(t, out, "do not start this plan again")
		})
	}
}
