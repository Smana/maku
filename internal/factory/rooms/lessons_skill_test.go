// SPDX-License-Identifier: Apache-2.0

package rooms

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"
)

func TestLessonAndMarkCodifying(t *testing.T) {
	var marked int
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/lessons/{owner}/{name}/{number}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("owner") != "Smana" || r.PathValue("name") != "maku" || r.PathValue("number") != "3" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = io.WriteString(w, `{"lesson":{"id":"L-3","number":3,"version":2,"text":"Run task chart:check","state":"active","codifyPR":7,"dataClass":"internal"}}`)
	})
	mux.HandleFunc("POST /v1/lessons/{owner}/{name}/{number}/codifying", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			PR int `json:"pr"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		marked = in.PR
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	c := newLessonTestClient(t, mux)

	l, err := c.Lesson(t.Context(), "Smana/maku", 3)
	if err != nil || l.Number != 3 || l.State != "active" || l.DataClass != "internal" || l.CodifyPR == nil || *l.CodifyPR != 7 {
		t.Fatalf("Lesson = %+v, %v", l, err)
	}
	if err := c.MarkCodifying(t.Context(), "Smana/maku", 3, 42); err != nil || marked != 42 {
		t.Fatalf("MarkCodifying: %v, marked %d", err, marked)
	}
	if _, err := c.Lesson(t.Context(), "not a repo", 3); err == nil {
		t.Fatal("a malformed repository is refused before the call")
	}
	if err := c.MarkCodifying(t.Context(), "Smana/maku", 3, 0); err == nil {
		t.Fatal("pr 0 is refused before the call")
	}
}
