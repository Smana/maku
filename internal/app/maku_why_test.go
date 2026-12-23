// SPDX-License-Identifier: Apache-2.0

package app

import (
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/reasons"
)

// Developer review gap 8: maku why says why a task stopped, in words, what to do next, how its last
// run ended and where to look, without kubectl.
func TestWhySaysWhyAndWhatToDo(t *testing.T) {
	r, out := makuRig(t)
	r.broker.summary = `{"apiVersion":"summary/v1","room":"26zfnuxm","url":"https://rooms.example/r/26zfnuxm",` +
		`"status":{"phase":"Escalated","task":"3buqdlot","reason":"CI stayed red after the fix runs","reasonCode":"ci_red",` +
		`"lastJudge":{"verdict":"not_yet","reason":"the store test fails","evidence":["expected 200, got 404","line 2","line 3","line 4","line 5","line 6"],"at":"2026-11-26T10:00:00Z"},` +
		`"pr":{"number":12,"url":"https://github.com/acme/api/pull/12"}},` +
		`"runs":[{"id":"r1","role":"implementer","outcome":"succeeded"},{"id":"r2","role":"implementer","outcome":"failed"}],` +
		`"needsYou":[],"actions":[],"notes":{"untrusted":true,"items":[]},"cursor":"seq:9"}`
	if err := r.Run(t.Context(), []string{"why", "26zfnuxm"}); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{"Escalated: CI stayed red after the fix runs (ci_red)", "What to do:", "/factory retry",
		"Last run: r2, implementer, failed", "The judge: not_yet, the store test fails", "expected 200, got 404", "https://rooms.example/r/26zfnuxm",
		"https://github.com/acme/api/pull/12"} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "line 6") || strings.Contains(got, "kubectl") {
		t.Errorf("at most five evidence lines, and no kubectl:\n%s", got)
	}
}

func TestWhyOfATaskThatWaitsForNothing(t *testing.T) {
	r, out := makuRig(t)
	if err := r.Run(t.Context(), []string{"why", "26zfnuxm"}); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.Contains(got, "Implementing") || !strings.Contains(got, "nothing is stuck") {
		t.Errorf("%s", got)
	}
}

// #942: a merged task's why carries no stale next step.
func TestWhyOfAMergedTaskHasNothingToDo(t *testing.T) {
	r, out := makuRig(t)
	r.broker.summary = `{"apiVersion":"summary/v1","room":"26zfnuxm","url":"https://rooms.example/r/26zfnuxm",` +
		`"status":{"phase":"Done","task":"3buqdlot","reason":"merged","reasonCode":"merged"},` +
		`"runs":[],"needsYou":[],"actions":[],"notes":{"untrusted":true,"items":[]},"cursor":"seq:9"}`
	if err := r.Run(t.Context(), []string{"why", "26zfnuxm"}); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); strings.Contains(got, "What to do") {
		t.Fatalf("a closed room still says what to do:\n%s", got)
	}
}

// The room's step is worded for its pull request; the reference's sentence for the same reason is not.
func TestWhySaysTheRoomsOwnStep(t *testing.T) {
	r, out := makuRig(t)
	r.broker.summary = `{"apiVersion":"summary/v1","room":"26zfnuxm","url":"https://rooms.example/r/26zfnuxm",` +
		`"status":{"phase":"AwaitingHuman","task":"3buqdlot","reason":"no merge policy holds","reasonCode":"no_policy_matched","next":"approve the current commit"},` +
		`"runs":[],"needsYou":[],"actions":[],"notes":{"untrusted":true,"items":[]},"cursor":"seq:9"}`
	if err := r.Run(t.Context(), []string{"why", "26zfnuxm"}); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.Contains(got, "What to do: approve the current commit\n") {
		t.Fatalf("not the room's step:\n%s", got)
	}
}

// A room that carries no step falls back on the reference's sentence for the reason.
func TestWhyWithoutARoomsStepSaysTheReferences(t *testing.T) {
	r, out := makuRig(t)
	r.broker.summary = `{"apiVersion":"summary/v1","room":"26zfnuxm","url":"https://rooms.example/r/26zfnuxm",` +
		`"status":{"phase":"AwaitingHuman","task":"3buqdlot","reason":"it changes a file its policy protects","reasonCode":"file_protected"},` +
		`"runs":[],"needsYou":[],"actions":[],"notes":{"untrusted":true,"items":[]},"cursor":"seq:9"}`
	if err := r.Run(t.Context(), []string{"why", "26zfnuxm"}); err != nil {
		t.Fatal(err)
	}
	if want := "What to do: " + reasons.For("file_protected").Next + "\n"; !strings.Contains(out.String(), want) {
		t.Fatalf("want %q:\n%s", want, out)
	}
}
