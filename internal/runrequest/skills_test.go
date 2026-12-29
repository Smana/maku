// SPDX-License-Identifier: Apache-2.0

package runrequest

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSkillsClient(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.EscapedPath()+" "+r.Header.Get("Authorization"))
		switch r.URL.EscapedPath() {
		case "/v1/skills/Smana/maku":
			_, _ = w.Write([]byte(`{"commit":"abc","skills":[{"name":"chart-check","description":"d","roles":["implementer"],"skillMDSize":10,"files":[]}]}`))
		case "/v1/skills/Smana/maku/chart-check":
			_, _ = w.Write([]byte(`{"commit":"abc","skill":{"name":"chart-check","description":"d","roles":["implementer"],"skillMDSize":10,"files":[]},"text":"Run it."}`))
		case "/v1/skill-sources/Smana/maku":
			_, _ = w.Write([]byte(`{"entries":[{"repo":"anthropics/skills","commit":"0123456789abcdef0123456789abcdef01234567","path":"skills/pdf","name":"pdf","description":"Read PDFs"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not_found"}`))
		}
	}))
	defer srv.Close()
	f := Factory{URL: srv.URL, HC: srv.Client()}

	if _, err := f.Skills(t.Context(), "", "Smana/maku"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("no token: %v", err)
	}
	l, err := f.Skills(t.Context(), "tok", "Smana/maku")
	if err != nil || l.Commit != "abc" || len(l.Skills) != 1 || l.Skills[0].Name != "chart-check" || seen[0] != "GET /v1/skills/Smana/maku Bearer tok" {
		t.Fatalf("Skills = (%+v, %v) %q", l, err, seen)
	}
	one, err := f.Skill(t.Context(), "tok", "Smana/maku", "chart-check")
	if err != nil || one.Text != "Run it." || one.Skill.Name != "chart-check" {
		t.Fatalf("Skill = (%+v, %v)", one, err)
	}
	var ref ErrRefused
	if _, err := f.Skill(t.Context(), "tok", "Smana/maku", "nope"); !errors.As(err, &ref) || ref.Status != http.StatusNotFound {
		t.Fatalf("absent skill: %v", err)
	}
	ts, err := f.TrustedSkills(t.Context(), "tok", "Smana/maku")
	if err != nil || len(ts.Entries) != 1 || ts.Entries[0].Name != "pdf" || ts.Entries[0].Repo != "anthropics/skills" {
		t.Fatalf("TrustedSkills = (%+v, %v)", ts, err)
	}
}
