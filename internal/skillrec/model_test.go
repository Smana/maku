// SPDX-License-Identifier: Apache-2.0

package skillrec

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func gateway(t *testing.T, reply string, status int, delay time.Duration) (Model, *[]byte) {
	t.Helper()
	var seen []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen, _ = io.ReadAll(r.Body)
		if r.Header.Get("Authorization") != "Bearer k" || r.URL.Path != "/v1/chat/completions" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if delay > 0 {
			select {
			case <-r.Context().Done():
			case <-time.After(delay):
			}
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)
	key := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(key, []byte("k\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return Model{URL: srv.URL + "/v1", Alias: "tier-standard", KeyFile: key, Deadline: 200 * time.Millisecond, HC: srv.Client()}, &seen
}

func completion(content string) string {
	b, _ := json.Marshal(map[string]any{
		"choices": []any{map[string]any{"message": map[string]any{"content": content}}},
		"usage":   map[string]any{"prompt_tokens": 900, "completion_tokens": 80},
	})
	return string(b)
}

func TestSuggest(t *testing.T) {
	ids := map[string]bool{"room:k2m4p6qa": true, "room:3kq7x2ma": true}
	ok := `{"recommendations":[{"suggestion":"Write a skill for chart bumps","why":"verdicts and a failing check","evidence":["room:k2m4p6qa","room:3kq7x2ma","room:zzzzzzzz"]},` +
		`{"suggestion":"Cites nothing it was given","why":"x","evidence":["room:zzzzzzzz"]}]}`
	for name, c := range map[string]struct {
		reply   string
		status  int
		delay   time.Duration
		cards   int
		wantErr error
	}{
		"a valid card keeps only the ids it was given; a card with none is dropped": {reply: completion(ok), status: 200, cards: 1},
		"not the schema":       {reply: completion(`{"recs":[]}`), status: 200, wantErr: ErrModelInvalid},
		"no card left":         {reply: completion(`{"recommendations":[{"suggestion":"x","why":"y","evidence":["room:zzzzzzzz"]}]}`), status: 200, wantErr: ErrModelInvalid},
		"a reply over the cap": {reply: completion(strings.Repeat("x", MaxModelReply)), status: 200, wantErr: ErrModelInvalid},
		"the gateway refuses":  {reply: `{}`, status: 503, wantErr: ErrModelUnavailable},
		"the deadline passes":  {reply: completion(ok), status: 200, delay: time.Second, wantErr: ErrModelTimeout},
	} {
		t.Run(name, func(t *testing.T) {
			m, seen := gateway(t, c.reply, c.status, c.delay)
			cards, use, err := m.Suggest(t.Context(), []byte(`{"verdicts":[]}`), ids, func(s string) string { return s })
			if c.wantErr != nil {
				if !errors.Is(err, c.wantErr) {
					t.Fatalf("err %v, want %v", err, c.wantErr)
				}
				if err != nil && strings.Contains(err.Error(), "chart bumps") {
					t.Fatal("an error quotes the reply")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(cards) != c.cards || cards[0].Rule != RuleModel || cards[0].Ordinal != 1 || len(cards[0].ModelIDs) != 2 {
				t.Fatalf("cards %#v", cards)
			}
			if use.PromptTokens != 900 || use.CompletionTokens != 80 {
				t.Fatalf("usage %#v", use)
			}
			var req map[string]any
			_ = json.Unmarshal(*seen, &req)
			// Trial 4 row 5: Anthropic's endpoint refuses temperature on current models, and maxItems or
			// maxLength in a strict schema; the bounds are the code's, after the decode.
			_, temp := req["temperature"]
			if req["model"] != "tier-standard" || temp || req["max_tokens"].(float64) != MaxCompletion {
				t.Fatalf("request %v", req)
			}
			if raw := string(*seen); strings.Contains(raw, "maxItems") || strings.Contains(raw, "maxLength") {
				t.Fatalf("the schema carries a length keyword: %s", raw)
			}
		})
	}
}

// A reply keeps its first MaxModelCards cited cards: the schema cannot say maxItems to every provider, so
// the bound is the code's, and it counts cards that survive the evidence filter.
func TestSuggestKeepsTheFirstCards(t *testing.T) {
	ids := map[string]bool{"room:3kq7x2ma": true}
	cited := `{"suggestion":"x","why":"y","evidence":["room:3kq7x2ma"]}`
	uncited := `{"suggestion":"u","why":"y","evidence":["room:zzzzzzzz"]}`
	for _, c := range []struct {
		name  string
		reply []string
		want  int
	}{
		{name: "more cited cards than the cap keep the first five", reply: slices.Repeat([]string{cited}, MaxModelCards+1), want: MaxModelCards},
		{name: "a cited card behind five uncited ones is kept", reply: append(slices.Repeat([]string{uncited}, MaxModelCards), cited), want: 1},
		{name: "uncited cards do not count toward the cap", reply: append([]string{uncited, uncited}, slices.Repeat([]string{cited}, MaxModelCards)...), want: MaxModelCards},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, _ := gateway(t, completion(`{"recommendations":[`+strings.Join(c.reply, ",")+`]}`), 200, 0)
			cards, _, err := m.Suggest(t.Context(), []byte(`{}`), ids, func(s string) string { return s })
			if err != nil {
				t.Fatal(err)
			}
			if len(cards) != c.want {
				t.Fatalf("%d cards, want %d", len(cards), c.want)
			}
			for i, card := range cards {
				if card.Ordinal != i+1 || card.Suggestion != "x" {
					t.Fatalf("card %d: %+v, want ordinal %d and a cited card", i, card, i+1)
				}
			}
		})
	}
}

// A card keeps at most 32 cited ids, the store's bound on a card (skill_rec_cards).
func TestSuggestCapsACardsEvidence(t *testing.T) {
	ids := map[string]bool{}
	var cited []string
	for a := range 8 {
		for b := range 5 {
			id := fmt.Sprintf("room:k2m4p6%c%c", 'a'+a, 'a'+b)
			ids[id] = true
			cited = append(cited, id)
		}
	}
	ev, _ := json.Marshal(cited)
	m, _ := gateway(t, completion(`{"recommendations":[{"suggestion":"A skill","why":"many","evidence":`+string(ev)+`}]}`), 200, 0)
	cards, _, err := m.Suggest(t.Context(), []byte(`{}`), ids, func(s string) string { return s })
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 1 || len(cards[0].ModelIDs) != maxModelEvidence || len(cards[0].Rooms) != maxModelEvidence {
		t.Fatalf("cards %#v, want one with %d ids", cards, maxModelEvidence)
	}
}

func TestSuggestRefusesWhatIsNotStrictlyTheReply(t *testing.T) {
	ids := map[string]bool{"room:3kq7x2ma": true}
	one := `{"recommendations":[{"suggestion":"A skill","why":"y","evidence":["room:3kq7x2ma"]}]}`
	for _, c := range []struct {
		name, reply string
		wantErr     error
	}{
		{name: "trailing data after the object", reply: completion(one + ` {"recommendations":[]}`), wantErr: ErrModelInvalid},
		{name: "negative usage", reply: `{"choices":[{"message":{"content":` + strconv.Quote(one) + `}}],"usage":{"prompt_tokens":-1,"completion_tokens":5}}`,
			wantErr: ErrModelInvalid},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, _ := gateway(t, c.reply, 200, 0)
			if _, _, err := m.Suggest(t.Context(), []byte(`{}`), ids, func(s string) string { return s }); !errors.Is(err, c.wantErr) {
				t.Fatalf("err %v, want %v", err, c.wantErr)
			}
		})
	}
}

// An empty key file is no key: the call is not made, never with a bare "Bearer ".
func TestSuggestWithAnEmptyKeyIsUnavailable(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	t.Cleanup(srv.Close)
	key := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(key, []byte(" \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := Model{URL: srv.URL + "/v1", Alias: "tier-standard", KeyFile: key, HC: srv.Client()}
	if _, _, err := m.Suggest(t.Context(), []byte(`{}`), map[string]bool{}, func(s string) string { return s }); !errors.Is(err, ErrModelUnavailable) || called {
		t.Fatalf("err %v, called %v: want unavailable and no call", err, called)
	}
}

// Normalisation and invisible-character stripping run before redaction, so a secret split by
// invisible Unicode or compatibility forms cannot reassemble after redaction.
func TestSuggestNormalisesBeforeRedacting(t *testing.T) {
	const secret = "ghp_SecretToken1234567890"
	ids := map[string]bool{"room:3kq7x2ma": true}
	reply := `{"recommendations":[{"suggestion":"Check ghp_\u200bSecretToken1234567890 in CI","why":"Leaked \uff47\uff48\uff50_\u200bSecretToken1234567890 once","evidence":["room:3kq7x2ma"]}]}`
	m, _ := gateway(t, completion(reply), 200, 0)
	red := func(s string) string { return strings.ReplaceAll(s, secret, "[REDACTED]") }
	cards, _, err := m.Suggest(t.Context(), []byte(`{}`), ids, red)
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 1 {
		t.Fatalf("cards %#v, want 1", cards)
	}
	if cards[0].Suggestion != "Check [REDACTED] in CI" || cards[0].Why != "Leaked [REDACTED] once" {
		t.Fatalf("got suggestion=%q why=%q", cards[0].Suggestion, cards[0].Why)
	}
	if strings.Contains(cards[0].Suggestion+cards[0].Why, secret) || strings.Contains(cards[0].Suggestion+cards[0].Why, "\u200b") {
		t.Fatalf("secret or zero-width survived: %+v", cards[0])
	}
}
