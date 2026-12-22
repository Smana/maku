// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// The three events the Codex CLI reads, and what each input gets: one command, then a last message; for
// ever a command under endlessMarker. Every answer reports the usage the USD proof prices.
func TestResponses(t *testing.T) {
	const output = `{"type":"function_call_output","call_id":"call_resp_1","output":"ok"}`
	for name, c := range map[string]struct{ input, item, args string }{
		"a first request":           {`[{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}]`, "function_call", `{"cmd":"true"}`},
		"after its command":         {`[` + output + `]`, "message", ""},
		"the endless marker":        {`[{"type":"message","role":"user","content":[{"type":"input_text","text":"` + endlessMarker + `"}]},` + output + `]`, "function_call", `{"cmd":"sleep 1"}`},
		"a string input is a start": {`"hi"`, "function_call", `{"cmd":"true"}`},
	} {
		t.Run(name, func(t *testing.T) {
			stub, ts := newStubServer(t)
			status, raw := request(t, ts, http.MethodPost, "/v1/responses", []byte(`{"model":"m","stream":true,"input":`+c.input+`}`))
			if status != http.StatusOK {
				t.Fatalf("status %d: %s", status, raw)
			}
			var types []string
			var last struct {
				Response struct {
					Output []struct{ Type, Name, Arguments string }
					Usage  struct {
						InputTokens        int `json:"input_tokens"`
						OutputTokens       int `json:"output_tokens"`
						InputTokensDetails struct {
							CachedTokens int `json:"cached_tokens"`
						} `json:"input_tokens_details"`
					}
				}
			}
			for _, line := range strings.Split(string(raw), "\n") {
				if name, ok := strings.CutPrefix(line, "event: "); ok {
					types = append(types, name)
				}
				if data, ok := strings.CutPrefix(line, "data: "); ok {
					if err := json.Unmarshal([]byte(data), &last); err != nil {
						t.Fatal(err)
					}
				}
			}
			if got, want := strings.Join(types, " "), "response.created response.output_item.done response.completed"; got != want {
				t.Fatalf("events %q, want %q", got, want)
			}
			if o := last.Response.Output; len(o) != 1 || o[0].Type != c.item || o[0].Arguments != c.args {
				t.Fatalf("output %+v, want %s %s", o, c.item, c.args)
			}
			if u := last.Response.Usage; u.InputTokens != stubPromptTokens || u.OutputTokens != stubCompletionTokens || u.InputTokensDetails.CachedTokens != cachedTokens {
				t.Fatalf("usage %+v", u)
			}
			if got := stub.Received(); len(got) != 1 || got[0].Path != "/v1/responses" || got[0].Model != "m" {
				t.Fatalf("received %+v", got)
			}
		})
	}
	_, ts := newStubServer(t)
	if status, _ := request(t, ts, http.MethodPost, "/v1/responses", []byte(`{}`)); status != http.StatusBadRequest {
		t.Fatalf("a request with no input: status %d", status)
	}
}
