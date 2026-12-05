// SPDX-License-Identifier: Apache-2.0

package rooms

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"testing"
)

func TestTaskEvidence(t *testing.T) {
	const room = "3buqdlot"
	t.Run("posts the four fields", func(t *testing.T) {
		var got struct {
			RoomID, Repository, Kind string
			Items                    []string
		}
		mux := http.NewServeMux()
		mux.HandleFunc("POST /v1/skills/evidence", func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &got)
			_, _ = io.WriteString(w, `{"stored":2}`)
		})
		if err := newLessonTestClient(t, mux).TaskEvidence(t.Context(), room, "Smana/maku", "ci_failure", []string{"lint", "test"}); err != nil {
			t.Fatal(err)
		}
		if got.RoomID != room || got.Repository != "Smana/maku" || got.Kind != "ci_failure" || !slices.Equal(got.Items, []string{"lint", "test"}) {
			t.Fatalf("got %+v", got)
		}
	})
	for name, c := range map[string]struct {
		room, repo string
		items      []string
		wantErr    bool
	}{
		"an empty list makes no call":    {room, "Smana/maku", nil, false},
		"a bad room makes no call":       {"no good", "Smana/maku", []string{"x"}, true},
		"a bad repository makes no call": {room, "nope", []string{"x"}, true},
	} {
		t.Run(name, func(t *testing.T) {
			h := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("a call was made") })
			err := newLessonTestClient(t, h).TaskEvidence(t.Context(), c.room, c.repo, "ci_failure", c.items)
			if (err != nil) != c.wantErr {
				t.Fatalf("err %v", err)
			}
		})
	}
	t.Run("a 400 answer is an error", func(t *testing.T) {
		c := newLessonTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadRequest) }))
		if err := c.TaskEvidence(t.Context(), room, "Smana/maku", "ci_failure", []string{"x"}); err == nil {
			t.Fatal("want an error")
		}
	})
}
