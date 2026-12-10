// SPDX-License-Identifier: Apache-2.0

package roomview_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/roomview"
	"github.com/Smana/maku/internal/summary"
)

func TestCardEvidenceLine(t *testing.T) {
	head := "a1b2c3d4" + strings.Repeat("0", 32)
	comment := "https://github.com/acme/api/pull/42#issuecomment-555"

	var s summary.Summary
	s.APIVersion = summary.APIVersion
	s.Room = "26zfnuxm"
	s.URL = "https://rooms.example/r/26zfnuxm"
	s.Status.Phase = "AwaitingHuman"
	s.Status.PR = &envelope.PRFact{Number: 42, URL: "https://github.com/acme/api/pull/42", Head: head, EvidenceComment: comment}
	s.Status.Evidence = &summary.Evidence{
		Head: head,
		Checks: &summary.EvidenceChecks{
			Round:   1,
			Seconds: 41.2,
			Steps: []summary.EvidenceCheckStep{
				{Name: "kustomize-build", Result: "pass", Seconds: 41, CI: "validate / kustomize"},
				{Name: "docs-links", Result: "skip", CI: "validate / docs"},
			},
		},
		Shots:   []summary.EvidenceShot{{Run: "k3m5q7ra", Count: 4}},
		Comment: comment,
	}

	t.Run("text format", func(t *testing.T) {
		var buf bytes.Buffer
		if err := roomview.Card(&buf, s, roomview.Options{Format: roomview.Text, Now: time.Now(), Rooms: "https://rooms.example"}); err != nil {
			t.Fatalf("Card: %v", err)
		}
		got := buf.String()
		want := "Evidence   checks 1 pass, 1 skip on a1b2c3d · 4 screenshots · PR comment (" + comment + ")"
		if !strings.Contains(got, want) {
			t.Fatalf("Card text missing evidence line:\nwant substring: %q\ngot:\n%s", want, got)
		}
	})

	t.Run("markdown format", func(t *testing.T) {
		var buf bytes.Buffer
		if err := roomview.Card(&buf, s, roomview.Options{Format: roomview.Markdown, Now: time.Now(), Rooms: "https://rooms.example"}); err != nil {
			t.Fatalf("Card: %v", err)
		}
		got := buf.String()
		want := "| Evidence | checks 1 pass, 1 skip on a1b2c3d · 4 screenshots · [PR comment](" + comment + ") |"
		if !strings.Contains(got, want) {
			t.Fatalf("Card markdown missing evidence row:\nwant substring: %q\ngot:\n%s", want, got)
		}
	})

	t.Run("non-github comment url dropped", func(t *testing.T) {
		bad := s
		evCopy := *s.Status.Evidence
		evCopy.Comment = "https://evil.example/pull/42#issuecomment-1"
		bad.Status.Evidence = &evCopy
		var buf bytes.Buffer
		if err := roomview.Card(&buf, bad, roomview.Options{Format: roomview.Text, Now: time.Now(), Rooms: "https://rooms.example"}); err != nil {
			t.Fatalf("Card: %v", err)
		}
		if strings.Contains(buf.String(), "evil.example") {
			t.Fatalf("untrusted comment url leaked: %s", buf.String())
		}
	})
}
