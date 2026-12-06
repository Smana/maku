// SPDX-License-Identifier: Apache-2.0

package rooms

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestTaskEvidence(t *testing.T) {
	const room = "3buqdlot"
	t.Run("posts the fields", func(t *testing.T) {
		var got struct {
			RoomID, Repository, Kind string
			PR                       int
			Items                    []string
			Details                  map[string]string
		}
		mux := http.NewServeMux()
		mux.HandleFunc("POST /v1/skills/evidence", func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &got)
			_, _ = io.WriteString(w, `{"stored":2}`)
		})
		if err := newLessonTestClient(t, mux).TaskEvidence(t.Context(), room, "Smana/maku",
			Evidence{Kind: "ci_failure", PR: 41, Items: []string{"lint", "test"}, Details: map[string]string{"lint": "2 issues"}}); err != nil {
			t.Fatal(err)
		}
		if got.RoomID != room || got.Repository != "Smana/maku" || got.Kind != "ci_failure" || got.PR != 41 ||
			!slices.Equal(got.Items, []string{"lint", "test"}) || got.Details["lint"] != "2 issues" {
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
			err := newLessonTestClient(t, h).TaskEvidence(t.Context(), c.room, c.repo, Evidence{Kind: "ci_failure", Items: c.items})
			if (err != nil) != c.wantErr {
				t.Fatalf("err %v", err)
			}
		})
	}
	t.Run("a 400 answer is an error", func(t *testing.T) {
		c := newLessonTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadRequest) }))
		if err := c.TaskEvidence(t.Context(), room, "Smana/maku", Evidence{Kind: "ci_failure", Items: []string{"x"}}); err == nil {
			t.Fatal("want an error")
		}
	})
}

// M2: JSON escapes '<' to six bytes, so hostile text could push a post past the broker's 32 KiB:
// the client drops the details, then trailing items, until the post fits.
func TestTaskEvidenceFitsTheBrokersBound(t *testing.T) {
	var size int
	var got struct{ Items []string }
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/skills/evidence", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		size = len(b)
		_ = json.Unmarshal(b, &got)
		_, _ = io.WriteString(w, `{"stored":1}`)
	})
	var items []string
	details := map[string]string{}
	for i := range 50 {
		it := fmt.Sprintf("%02d", i) + strings.Repeat("<", 198)
		items = append(items, it)
		details[it] = strings.Repeat("&", 200)
	}
	if err := newLessonTestClient(t, mux).TaskEvidence(t.Context(), "3buqdlot", "Smana/maku",
		Evidence{Kind: "ci_failure", PR: 4, Items: items, Details: details}); err != nil {
		t.Fatal(err)
	}
	if size == 0 || size > MaxEvidencePost || len(got.Items) == 0 || len(got.Items) == 50 || got.Items[0] != items[0] {
		t.Fatalf("posted %d bytes, %d items", size, len(got.Items))
	}
}
