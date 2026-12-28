// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/rulebook"
)

type fakeRules struct {
	repos []string
	rules []rulebook.Rule
	err   error
}

func (f *fakeRules) Propose(_ context.Context, repository string, rule rulebook.Rule) (rulebook.Result, error) {
	f.repos, f.rules = append(f.repos, repository), append(f.rules, rule)
	return rulebook.Result{Status: rulebook.Proposed, File: "AGENTS.md", Text: rule.Text, Number: 57}, f.err
}

func doneTask(daysAgo time.Duration) *v1alpha1.Task {
	tk := issueTask("3buqdlot", 7, "fix it")
	since := metav1.NewTime(now.Add(-daysAgo))
	tk.Spec.PredictedClass = "docs"
	tk.Spec.DataClass = "public"
	tk.Status = v1alpha1.TaskStatus{
		Phase:        v1alpha1.PhaseDone,
		PhaseSince:   &since,
		RoomRef:      "3buqdlot",
		UsageSettled: true,
		PullRequest:  &v1alpha1.PullRequestRef{Number: 12, URL: "https://github.com/Smana/cloud-native-ref/pull/12"},
	}
	return tk
}

// ruleRig is an ended task, its issue holding one comment by author.
func ruleRig(t *testing.T, author, body string) (*rig, *v1alpha1.Task, *fakeRules) {
	t.Helper()
	tk := doneTask(48 * time.Hour)
	tk.Status.PullRequest = nil
	g, f := newRig(t, tk), &fakeRules{}
	g.r.Rules = f
	g.f.SetComments(7, forge.Comment{ID: 601, Author: author, Body: body, At: now.Add(-time.Hour)})
	return g, tk, f
}

func TestRememberProposesTheRule(t *testing.T) {
	g, tk, f := ruleRig(t, "Smana", "/factory remember Run x\nbefore handoff")
	requeue, err := g.r.ruleCommands(t.Context(), g.r.Cfg.Current(), tk)
	if err != nil || requeue != 10*time.Minute {
		t.Fatalf("requeue %v, err %v", requeue, err)
	}
	want := rulebook.Rule{Text: "Run x before handoff", Ref: 7, Source: "https://github.com/Smana/cloud-native-ref/issues/7#issuecomment-601"}
	if !slices.Equal(f.rules, []rulebook.Rule{want}) || f.repos[0] != "Smana/cloud-native-ref" {
		t.Fatalf("rules = %+v on %v", f.rules, f.repos)
	}
	if len(tk.Status.Outbox) != 1 || tk.Status.Outbox[0].Number != 7 || !strings.HasPrefix(tk.Status.Outbox[0].Body, "Proposed in #57") {
		t.Fatalf("outbox = %+v", tk.Status.Outbox)
	}
}

// A person outside the maintainers list who can write may teach; one who cannot write may not.
func TestRememberNeedsWriteAccessOnly(t *testing.T) {
	for author, want := range map[string]int{"writer": 1, "outsider": 0} {
		g, tk, f := ruleRig(t, author, "/factory remember Run x")
		g.r.CanWrite = func(_ context.Context, _, login string) (bool, error) { return login == "writer", nil }
		if _, err := g.r.ruleCommands(t.Context(), g.r.Cfg.Current(), tk); err != nil {
			t.Fatal(err)
		}
		if len(f.rules) != want || !slices.Contains(tk.Status.Handled, 601) {
			t.Errorf("%s: %d rules, handled %v", author, len(f.rules), tk.Status.Handled)
		}
	}
}

func TestRememberRefusalsAndRetries(t *testing.T) {
	for name, tc := range map[string]struct {
		err     error
		handled bool
		reply   string
	}{
		"a secret is answered":   {&rulebook.RefusedError{Code: rulebook.TextHasSecret}, true, "@Smana: The rule looks like it contains a secret"},
		"links are answered":     {rulebook.ErrLinked, true, "are links here"},
		"a busy file is retried": {rulebook.ErrBusy, false, ""},
		"an outage is retried":   {errors.New("boom"), false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			g, tk, f := ruleRig(t, "Smana", "/factory remember Run x")
			f.err = tc.err
			_, err := g.r.ruleCommands(t.Context(), g.r.Cfg.Current(), tk)
			if (err == nil) != tc.handled || slices.Contains(tk.Status.Handled, 601) != tc.handled {
				t.Fatalf("err %v, handled %v", err, tk.Status.Handled)
			}
			if tc.handled && (len(tk.Status.Outbox) != 1 || !strings.Contains(tk.Status.Outbox[0].Body, tc.reply)) {
				t.Fatalf("outbox = %+v", tk.Status.Outbox)
			}
		})
	}
}

func TestForgetSaysWhereRulesLive(t *testing.T) {
	g, tk, f := ruleRig(t, "Smana", "/factory forget L-3")
	if _, err := g.r.ruleCommands(t.Context(), g.r.Cfg.Current(), tk); err != nil {
		t.Fatal(err)
	}
	if len(f.rules) != 0 || len(tk.Status.Outbox) != 1 || !strings.Contains(tk.Status.Outbox[0].Body, "delete the line there") {
		t.Fatalf("rules %v, outbox %+v", f.rules, tk.Status.Outbox)
	}
}

func TestRememberIsAnsweredOnce(t *testing.T) {
	g, _, f := ruleRig(t, "Smana", "/factory remember Run x")
	req := ctrl.Request{NamespacedName: client.ObjectKey{Namespace: "agent-system", Name: "3buqdlot"}}
	for range 2 {
		if _, err := g.r.Reconcile(t.Context(), req); err != nil {
			t.Fatal(err)
		}
		g.r.ruleScans.forget("3buqdlot") // as a restarted factory
	}
	if len(f.rules) != 1 {
		t.Fatalf("%d proposals", len(f.rules))
	}
}

func TestTheWindowClosesAfter14Days(t *testing.T) {
	g, tk, f := ruleRig(t, "Smana", "/factory remember Run x")
	tk.Status.PhaseSince.Time = now.Add(-15 * 24 * time.Hour)
	if requeue, err := g.r.ruleCommands(t.Context(), g.r.Cfg.Current(), tk); err != nil || requeue != 0 || len(f.rules) != 0 || len(g.f.Calls()) != 0 {
		t.Fatalf("requeue %v, err %v, %d rules, calls %v", requeue, err, len(f.rules), g.f.Calls())
	}
}

func TestAStoppedTaskReadsNoCommand(t *testing.T) {
	g, tk, f := ruleRig(t, "Smana", "/factory remember Run x")
	tk.Status.Phase = v1alpha1.PhaseStopped
	if requeue, err := g.r.ruleCommands(t.Context(), g.r.Cfg.Current(), tk); err != nil || requeue != 0 || len(f.rules) != 0 || len(g.f.Calls()) != 0 {
		t.Fatalf("requeue %v, err %v, %d rules, calls %v", requeue, err, len(f.rules), g.f.Calls())
	}
}

func TestAStatusConflictReadsTheCommandsAgain(t *testing.T) {
	tk := doneTask(48 * time.Hour)
	tk.Status.PullRequest = nil
	fl := &fakeRules{}
	g := newRig(t, tk)
	g.r.Rules = fl
	g.f.SetComments(7, forge.Comment{ID: 701, Author: "Smana", Body: "/factory remember Run checks", At: now.Add(-time.Minute)})

	failOnce := true
	g.r.Client = &conflictStatusClient{
		Client: g.c,
		fail: func() bool {
			if failOnce {
				failOnce = false
				return true
			}
			return false
		},
	}

	// First Reconcile hits 409 Conflict on Status().Update: must clear ruleScans so immediate replay re-scans.
	res, err := g.r.Reconcile(t.Context(), ctrl.Request{NamespacedName: client.ObjectKey{Namespace: "agent-system", Name: "3buqdlot"}})
	if err != nil || res.RequeueAfter != conflictRequeue {
		t.Fatalf("conflict reconcile = (%+v, %v), want conflictRequeue", res, err)
	}
	if !g.r.ruleScans.due(tk.Name, now, rulePoll) {
		t.Fatal("ruleScans must be cleared after Status().Update failure")
	}

	// Immediate replay (same timestamp) re-scans and persists Handled + posts reply.
	if _, err := g.r.Reconcile(t.Context(), ctrl.Request{NamespacedName: client.ObjectKey{Namespace: "agent-system", Name: "3buqdlot"}}); err != nil {
		t.Fatalf("replay reconcile: %v", err)
	}
	if len(fl.rules) != 2 || len(eventCommentBodies(g.f, 7)) != 2 || !strings.Contains(eventCommentBodies(g.f, 7)[1], "Proposed in #57") {
		t.Fatalf("rules=%d comments=%q", len(fl.rules), eventCommentBodies(g.f, 7))
	}
}

type conflictStatusClient struct {
	client.Client
	fail func() bool
}

func (c *conflictStatusClient) Status() client.SubResourceWriter {
	return &conflictStatusWriter{SubResourceWriter: c.Client.Status(), fail: c.fail}
}

type conflictStatusWriter struct {
	client.SubResourceWriter
	fail func() bool
}

func (w *conflictStatusWriter) Update(ctx context.Context, obj client.Object, opts ...client.SubResourceUpdateOption) error {
	if w.fail != nil && w.fail() {
		return apierrors.NewConflict(schema.GroupResource{Group: "factory.maku.ogenki.io", Resource: "tasks"}, obj.GetName(), errors.New("conflict"))
	}
	return w.SubResourceWriter.Update(ctx, obj, opts...)
}

func TestParseRuleCommand(t *testing.T) {
	cases := []struct {
		name string
		body string
		want ruleCommand
		ok   bool
	}{
		{
			name: "remember single line",
			body: "/factory remember Run x",
			want: ruleCommand{Verb: "remember", Text: "Run x"},
			ok:   true,
		},
		{
			name: "remember multi-line up to blank line",
			body: "/factory remember Run x\nwhen charts change.\n\nThanks!",
			want: ruleCommand{Verb: "remember", Text: "Run x when charts change."},
			ok:   true,
		},
		{
			name: "remember CRLF multi-line",
			body: "/factory remember Run x\r\nwhen charts change.\r\n",
			want: ruleCommand{Verb: "remember", Text: "Run x when charts change."},
			ok:   true,
		},
		{
			name: "remember after prose",
			body: "Looks good.\n\n/factory remember Run x",
			want: ruleCommand{Verb: "remember", Text: "Run x"},
			ok:   true,
		},
		{
			name: "remember stops before code fence",
			body: "/factory remember Run x\n```\ncode\n```",
			want: ruleCommand{Verb: "remember", Text: "Run x"},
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
			want: ruleCommand{Verb: "remember", Text: ""},
			ok:   true,
		},
		{
			name: "bare remember with trailing spaces returns empty text",
			body: "/factory remember   \nfollowing text",
			want: ruleCommand{Verb: "remember", Text: ""},
			ok:   true,
		},
		{
			name: "forget, with the old lesson id",
			body: "/factory forget L-3",
			want: ruleCommand{Verb: "forget"},
			ok:   true,
		},
		{
			name: "bare forget",
			body: "/factory forget",
			want: ruleCommand{Verb: "forget"},
			ok:   true,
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
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := parseRuleCommand(tc.body)
			if ok != tc.ok || got != tc.want {
				t.Fatalf("parseRuleCommand(%q) = (%+v, %v), want (%+v, %v)", tc.body, got, ok, tc.want, tc.ok)
			}
		})
	}
}
