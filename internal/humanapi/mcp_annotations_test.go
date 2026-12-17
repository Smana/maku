// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"encoding/json"
	"testing"

	"github.com/Smana/maku/internal/mcpwire"
)

func TestEverydayToolTitlesAndAnnotations(t *testing.T) {
	e := setup(t, mcpOn, needsOn)
	_, out := rpc(t, e, viaRoomctl("dev"), "tools/list", nil)
	raw, err := json.Marshal(out["result"])
	if err != nil {
		t.Fatal(err)
	}
	var list struct {
		Tools []struct {
			Name        string                   `json:"name"`
			Title       string                   `json:"title"`
			Annotations *mcpwire.ToolAnnotations `json:"annotations"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	byName := map[string]struct {
		title string
		ann   *mcpwire.ToolAnnotations
	}{}
	for _, tl := range list.Tools {
		byName[tl.Name] = struct {
			title string
			ann   *mcpwire.ToolAnnotations
		}{tl.Title, tl.Annotations}
	}
	for name, want := range everydayToolMeta {
		got, ok := byName[name]
		if !ok {
			t.Fatalf("missing everyday tool %q in tools/list", name)
		}
		if got.title != want.title {
			t.Errorf("%s title = %q, want %q", name, got.title, want.title)
		}
		if got.ann == nil {
			t.Errorf("%s missing annotations", name)
			continue
		}
		eq := func(a, b *bool) bool {
			if a == nil && b == nil {
				return true
			}
			return a != nil && b != nil && *a == *b
		}
		if !eq(got.ann.ReadOnlyHint, want.annotations.ReadOnlyHint) ||
			!eq(got.ann.DestructiveHint, want.annotations.DestructiveHint) ||
			!eq(got.ann.OpenWorldHint, want.annotations.OpenWorldHint) {
			t.Errorf("%s annotations = %+v, want %+v", name, got.ann, want.annotations)
		}
	}
}
