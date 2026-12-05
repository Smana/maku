// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSkillClient(t *testing.T) {
	var seen []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		seen = append(seen, r.Method+" "+r.URL.EscapedPath()+"?"+r.URL.RawQuery+" "+string(raw))
		if strings.Contains(r.URL.Path, "/denied/") {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"code":"not_permitted","message":"You need write access to o/denied to stop a skill."}`))
			return
		}
		_, _ = w.Write([]byte(`{"enabled":true,"skills":[{"name":"chart-check","state":"offered","neverLoaded":true}],"skill":{"name":"chart-check","state":"stopped"}}`))
	}))
	defer srv.Close()
	c := Client{URL: srv.URL, HC: srv.Client(), Token: func(context.Context) (string, error) { return "tok", nil }}

	l, err := c.ListSkills(t.Context(), "o/n")
	if err != nil || len(l.Skills) != 1 || !l.Skills[0].NeverLoaded || seen[0] != "GET /api/skills?repo=o%2Fn " {
		t.Fatalf("ListSkills = (%+v, %v) %q", l, err, seen)
	}
	if _, err := c.GetSkill(t.Context(), "o/n", "chart-check"); err != nil || seen[1] != "GET /api/skills/o/n/chart-check? " {
		t.Fatalf("GetSkill: %v %q", err, seen)
	}
	if _, err := c.ActOnSkill(t.Context(), "o/n", "chart-check", "stop", "wrong"); err != nil ||
		seen[2] != `POST /api/skills/o/n/chart-check/actions? {"action":"stop","reason":"wrong"}` {
		t.Fatalf("ActOnSkill: %v %q", err, seen)
	}
	var le *LessonError
	if _, err := c.ActOnSkill(t.Context(), "o/denied", "chart-check", "stop", "r"); !errors.As(err, &le) || le.Message != "You need write access to o/denied to stop a skill." {
		t.Fatalf("403: %v", err)
	}
	if _, err := c.GetSkill(t.Context(), "o/n", "Bad_Name"); err == nil || len(seen) != 4 {
		t.Fatalf("a bad name reached the broker: %v %q", err, seen)
	}
}
