// SPDX-License-Identifier: Apache-2.0

package runrequest

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Smana/maku/internal/projectwire"
)

func TestStartPlanAnswersItsProject(t *testing.T) {
	var seen, answer string
	code := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		seen = r.Method + " " + r.URL.Path + " " + r.Header.Get("Authorization") + " " + string(body)
		w.WriteHeader(code)
		_, _ = io.WriteString(w, answer)
	}))
	defer srv.Close()
	f := Factory{URL: srv.URL, HC: srv.Client()}
	start := PlanStart{Umbrella: projectwire.StartIssue{Repository: "acme/app", Issue: 101},
		ProjectStart: ProjectStart{Issues: []projectwire.StartIssue{{Repository: "acme/web", Issue: 1}}, AmountMicroUSD: 5_100_000}}

	if _, err := f.StartPlan(t.Context(), "", start); !errors.Is(err, ErrForbidden) || seen != "" {
		t.Fatalf("no token: %v, sent %s", err, seen)
	}
	answer = `{"project":"n3w2pr7j"}`
	id, err := f.StartPlan(t.Context(), "tok", start)
	want := `POST /v1/projects Bearer tok {"umbrella":{"repository":"acme/app","issue":101},"issues":[{"repository":"acme/web","issue":1}],"amountMicroUSD":5100000}`
	if err != nil || id != "n3w2pr7j" || seen != want {
		t.Fatalf("%q, %v, sent %s\nwant %s", id, err, seen, want)
	}
	answer = `{"project":"../tasks"}`
	if id, err := f.StartPlan(t.Context(), "tok", start); err == nil {
		t.Fatalf("an id that is none: %q", id)
	}
	code, answer = http.StatusConflict, `{"error":"projects_full"}`
	var ref ErrRefused
	if _, err := f.StartPlan(t.Context(), "tok", start); !errors.As(err, &ref) || ref.Status != code || ref.Reason != "projects_full" {
		t.Fatalf("a refusal: %v", err)
	}
}
