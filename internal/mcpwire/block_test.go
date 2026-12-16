// SPDX-License-Identifier: Apache-2.0

package mcpwire

import (
	"encoding/json"
	"testing"
)

func TestBlockResultAudiencesAndError(t *testing.T) {
	res := BlockResult("**Started: #42 Fix**", "Follow with wait if your client can.", map[string]any{"state": "started"}, false)
	b, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		IsError bool `json:"isError"`
		Content []struct {
			Type        string `json:"type"`
			Text        string `json:"text"`
			Annotations struct {
				Audience []string `json:"audience"`
			} `json:"annotations"`
		} `json:"content"`
		Structured map[string]any `json:"structuredContent"`
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got.IsError || len(got.Content) != 2 {
		t.Fatalf("unexpected result: %+v", got)
	}
	if got.Content[0].Text != "**Started: #42 Fix**" || len(got.Content[0].Annotations.Audience) != 1 || got.Content[0].Annotations.Audience[0] != "user" {
		t.Fatalf("user part = %+v", got.Content[0])
	}
	if got.Content[1].Text != "Follow with wait if your client can." || len(got.Content[1].Annotations.Audience) != 1 || got.Content[1].Annotations.Audience[0] != "assistant" {
		t.Fatalf("assistant part = %+v", got.Content[1])
	}
	if got.Structured["state"] != "started" {
		t.Fatalf("structuredContent = %+v", got.Structured)
	}

	errRes := BlockResult("**Maku is busy.**", "", map[string]any{"state": "refused", "code": "rate_limited"}, true)
	if errRes["isError"] != true {
		t.Fatalf("expected isError=true: %+v", errRes)
	}
}
