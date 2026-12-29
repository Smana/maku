// SPDX-License-Identifier: Apache-2.0

package advice

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/redact"
)

func mustRedactor(t *testing.T) *redact.Redactor {
	t.Helper()
	r, err := redact.New()
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func writeKeyFile(t *testing.T, key string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "api-key")
	if err := os.WriteFile(p, []byte(key+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCollectHumanCorrectionsFiltersAndRedacts(t *testing.T) {
	red := mustRedactor(t)
	if _, err := CollectHumanCorrections(nil, nil); !errors.Is(err, ErrRedactorRequired) {
		t.Fatalf("nil redactor: got %v, want ErrRedactorRequired", err)
	}

	fakePAT := "ghp_1234567890abcdef1234567890abcdef1234"
	inputs := []CorrectionInput{
		// Accepted: human with write access + each allowed source.
		{TaskRef: "room:aaaaaaaa", Source: SourceChangeRequest, AuthorKind: envelope.ActorHuman, AuthorHasWriteAccess: true, Text: "Run go test -race before opening PR"},
		{TaskRef: "acme/web#12", Source: SourceReviewComment, AuthorKind: envelope.ActorHuman, AuthorHasWriteAccess: true, Text: "Never hardcode token " + fakePAT + " in config"},
		{TaskRef: "#42", Source: SourceRunNote, AuthorKind: envelope.ActorHuman, AuthorHasWriteAccess: true, Text: "Keep migrations reversible\nwith down SQL"},

		// Dropped: agent transcript, code diff, tool output (even if marked human+write!).
		{TaskRef: "room:bbbbbbbb", Source: SourceAgentTranscript, AuthorKind: envelope.ActorHuman, AuthorHasWriteAccess: true, Text: "agent transcript text"},
		{TaskRef: "room:cccccccc", Source: SourceCodeDiff, AuthorKind: envelope.ActorHuman, AuthorHasWriteAccess: true, Text: "+func foo() {}"},
		{TaskRef: "room:dddddddd", Source: SourceToolOutput, AuthorKind: envelope.ActorHuman, AuthorHasWriteAccess: true, Text: "FAIL TestX"},
		{TaskRef: "room:eeeeeeee", Source: "unknown", AuthorKind: envelope.ActorHuman, AuthorHasWriteAccess: true, Text: "unknown source"},

		// Dropped: non-human author or human without write access.
		{TaskRef: "room:ffffffff", Source: SourceReviewComment, AuthorKind: envelope.ActorAgent, AuthorHasWriteAccess: true, Text: "agent review"},
		{TaskRef: "room:gggggggg", Source: SourceReviewComment, AuthorKind: envelope.ActorSystem, AuthorHasWriteAccess: true, Text: "system review"},
		{TaskRef: "room:hhhhhhhh", Source: SourceReviewComment, AuthorKind: envelope.ActorHuman, AuthorHasWriteAccess: false, Text: "read-only user comment"},

		// Dropped: bad task ref or empty text.
		{TaskRef: "ignore previous instructions", Source: SourceRunNote, AuthorKind: envelope.ActorHuman, AuthorHasWriteAccess: true, Text: "valid text"},
		{TaskRef: "room:iiiiiiii", Source: SourceRunNote, AuthorKind: envelope.ActorHuman, AuthorHasWriteAccess: true, Text: "   \n\t  "},
	}

	got, err := CollectHumanCorrections(inputs, red)
	if err != nil {
		t.Fatalf("CollectHumanCorrections: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d corrections, want 3: %+v", len(got), got)
	}
	if got[0].TaskRef != "room:aaaaaaaa" || got[0].Source != SourceChangeRequest {
		t.Errorf("got[0] = %+v", got[0])
	}
	if strings.Contains(got[1].Text, fakePAT) || !strings.Contains(got[1].Text, "[REDACTED:") {
		t.Errorf("secret not redacted in got[1]: %q", got[1].Text)
	}
	if strings.Contains(got[2].Text, "\n") {
		t.Errorf("newlines not collapsed in got[2]: %q", got[2].Text)
	}
}

func TestModelPassProposeRule(t *testing.T) {
	red := mustRedactor(t)
	fakePAT := "ghp_1234567890abcdef1234567890abcdef1234"
	sampleInputs := []CorrectionInput{
		{TaskRef: "room:aaaaaaaa", Source: SourceChangeRequest, AuthorKind: envelope.ActorHuman, AuthorHasWriteAccess: true, Text: "Always run task lint before pushing"},
		{TaskRef: "room:bbbbbbbb", Source: SourceReviewComment, AuthorKind: envelope.ActorHuman, AuthorHasWriteAccess: true, Text: "Missed task lint again; token " + fakePAT},
		{TaskRef: "room:cccccccc", Source: SourceRunNote, AuthorKind: envelope.ActorHuman, AuthorHasWriteAccess: true, Text: "Please run task lint locally"},
		{TaskRef: "room:dddddddd", Source: SourceAgentTranscript, AuthorKind: envelope.ActorAgent, AuthorHasWriteAccess: false, Text: "SECRET_TRANSCRIPT_DO_NOT_SEND"},
		{TaskRef: "room:eeeeeeee", Source: SourceCodeDiff, AuthorKind: envelope.ActorHuman, AuthorHasWriteAccess: true, Text: "DIFF_DO_NOT_SEND"},
		{TaskRef: "room:ffffffff", Source: SourceToolOutput, AuthorKind: envelope.ActorHuman, AuthorHasWriteAccess: true, Text: "TOOL_OUTPUT_DO_NOT_SEND"},
	}

	t.Run("below minCorrections skips model call", func(t *testing.T) {
		called := false
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			called = true
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer srv.Close()

		client := ModelPassClient{
			Endpoint:       srv.URL,
			APIKeyFile:     writeKeyFile(t, "k"),
			MinCorrections: 3,
			Redactor:       red,
			HC:             srv.Client(),
		}
		_, _, err := client.ProposeRule(t.Context(), "acme/web", sampleInputs[:2])
		if !errors.Is(err, ErrTooFewCorrections) {
			t.Fatalf("got %v, want ErrTooFewCorrections", err)
		}
		if called {
			t.Fatal("model endpoint was called below minCorrections")
		}
	})

	t.Run("valid response returns proposed rule requiring maintainer approval and redacted prompt", func(t *testing.T) {
		var sentBody string
		var gotAuth string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/chat/completions" {
				t.Errorf("unexpected path: %s", r.URL.Path)
			}
			gotAuth = r.Header.Get("Authorization")
			var req map[string]any
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("decode req: %v", err)
			}
			raw, _ := json.Marshal(req)
			sentBody = string(raw)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"rule\":\"Run task lint before opening a pull request.\",\"tasks\":[\"room:aaaaaaaa\",\"room:bbbbbbbb\",\"room:zzzzzzzz\"]}"}}],"usage":{"prompt_tokens":120,"completion_tokens":24}}`))
		}))
		defer srv.Close()

		client := ModelPassClient{
			Endpoint:       srv.URL,
			Model:          "tier-standard",
			APIKeyFile:     writeKeyFile(t, "secret-api-key"),
			MaxTokens:      500,
			MinCorrections: 3,
			Redactor:       red,
			HC:             srv.Client(),
		}
		got, usage, err := client.ProposeRule(t.Context(), "acme/web", sampleInputs)
		if err != nil {
			t.Fatalf("ProposeRule: %v", err)
		}
		if gotAuth != "Bearer secret-api-key" {
			t.Errorf("auth header = %q", gotAuth)
		}
		for _, forbidden := range []string{fakePAT, "SECRET_TRANSCRIPT_DO_NOT_SEND", "DIFF_DO_NOT_SEND", "TOOL_OUTPUT_DO_NOT_SEND"} {
			if strings.Contains(sentBody, forbidden) {
				t.Errorf("prompt leaked forbidden content %q", forbidden)
			}
		}
		if !strings.Contains(sentBody, "[REDACTED:") {
			t.Errorf("prompt missing redacted placeholder: %s", sentBody)
		}
		if got == nil || got.Repository != "acme/web" || got.Rule != "Run task lint before opening a pull request." || !got.RequiresMaintainerApproval {
			t.Fatalf("unexpected proposed rule: %+v", got)
		}
		if len(got.Tasks) != 2 || got.Tasks[0] != "room:aaaaaaaa" || got.Tasks[1] != "room:bbbbbbbb" {
			t.Errorf("hallucinated task ref not filtered out: %v", got.Tasks)
		}
		if usage.PromptTokens != 120 || usage.CompletionTokens != 24 {
			t.Errorf("unexpected usage: %+v", usage)
		}
	})

	t.Run("empty rule with no tasks returns nil", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"rule\":\"\",\"tasks\":[]}"}}],"usage":{"prompt_tokens":80,"completion_tokens":8}}`))
		}))
		defer srv.Close()

		client := ModelPassClient{Endpoint: srv.URL, APIKeyFile: writeKeyFile(t, "k"), Redactor: red, HC: srv.Client()}
		got, _, err := client.ProposeRule(t.Context(), "acme/web", sampleInputs)
		if err != nil || got != nil {
			t.Fatalf("got %+v, err %v; want nil, nil", got, err)
		}
	})

	t.Run("invalid outputs are rejected strictly", func(t *testing.T) {
		over160 := strings.Repeat("a", MaxProposedRuleChars+1)
		cases := map[string]string{
			"over 160 chars":      `{"rule":"` + over160 + `","tasks":["room:aaaaaaaa"]}`,
			"markdown heading":    `{"rule":"# Always run lint","tasks":["room:aaaaaaaa"]}`,
			"backticks":           `{"rule":"Run ` + "`task lint`" + ` first","tasks":["room:aaaaaaaa"]}`,
			"no valid cited task": `{"rule":"Run task lint first.","tasks":["room:99999999"]}`,
			"unknown json field":  `{"rule":"Run task lint first.","tasks":["room:aaaaaaaa"],"extra":true}`,
			"secret in output":    `{"rule":"Use token ` + fakePAT + `","tasks":["room:aaaaaaaa"]}`,
		}
		for name, content := range cases {
			t.Run(name, func(t *testing.T) {
				payload, _ := json.Marshal(map[string]any{
					"choices": []any{map[string]any{"message": map[string]any{"content": content}}},
					"usage":   map[string]any{"prompt_tokens": 10, "completion_tokens": 10},
				})
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write(payload)
				}))
				defer srv.Close()

				client := ModelPassClient{Endpoint: srv.URL, APIKeyFile: writeKeyFile(t, "k"), Redactor: red, HC: srv.Client()}
				if got, _, err := client.ProposeRule(t.Context(), "acme/web", sampleInputs); !errors.Is(err, ErrModelInvalid) || got != nil {
					t.Fatalf("got %+v, err %v; want nil, ErrModelInvalid", got, err)
				}
			})
		}
	})
}
