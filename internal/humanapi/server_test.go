// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/Smana/maku/internal/fanout"
)

func TestLearningPathIsNotServed(t *testing.T) {
	index := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!doctype html><html>rooms</html>")}}
	e := setup(t, func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.UI = index
	})
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/learning", nil)
	rec := httptest.NewRecorder()
	e.srv.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET /learning = %d, want 404", rec.Code)
	}
}
