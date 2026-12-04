// SPDX-License-Identifier: Apache-2.0

package app

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type skillBroker struct {
	srv    *httptest.Server
	mu     sync.Mutex
	paths  []string
	bodies []string
}

func newSkillBroker(t *testing.T) *skillBroker {
	t.Helper()
	b := &skillBroker{}
	b.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		b.mu.Lock()
		b.paths = append(b.paths, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		b.bodies = append(b.bodies, string(raw))
		b.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/skills":
			_, _ = w.Write([]byte(`{"enabled":true,"repository":"o/n","commit":"0123456789","skills":[
				{"name":"chart-check","description":"Check charts.","roles":["implementer"],"state":"offered","offered":12,"loaded":7,"lastLoad":"2026-12-20T10:00:00Z","neverLoaded":false},
				{"name":"idle","description":"Unused.","roles":["tester"],"state":"stopped","stoppedBy":"bob","stopReason":"stale","offered":25,"loaded":0,"lastLoad":null,"neverLoaded":true}]}`))
		case strings.HasSuffix(r.URL.Path, "/actions"):
			_, _ = w.Write([]byte(`{"skill":{"name":"chart-check","state":"stopped","by":"bob","reason":"wrong target"}}`))
		case strings.HasPrefix(r.URL.Path, "/api/skills/"):
			_, _ = w.Write([]byte(`{"enabled":true,"skill":{"name":"chart-check","description":"Check charts.","state":"offered","offered":12,"loaded":7},"text":"Run it.","runs":[],"history":[],"links":{"file":"https://github.com/o/n/blob/0123456/.agents/skills/chart-check/SKILL.md"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(b.srv.Close)
	return b
}

func TestLearningSkills(t *testing.T) {
	cases := []struct {
		name     string
		args     []string
		wantPath string
		wantOut  []string
		wantBody string
	}{
		{"list shows offered, loaded, last load, the state and the flag", []string{"learning", "skills", "--repo", "o/n"},
			"GET /api/skills?repo=o%2Fn", []string{"chart-check", "offered 12", "loaded 7", "idle", "stopped by bob: stale", "never loaded"}, ""},
		{"show prints the detail", []string{"learning", "skill", "chart-check", "--repo", "o/n"},
			"GET /api/skills/o/n/chart-check?", []string{"chart-check", "Run it."}, ""},
		{"stop sends the reason", []string{"learning", "skill", "chart-check", "stop", "--reason", "wrong target", "--repo", "o/n"},
			"POST /api/skills/o/n/chart-check/actions?", []string{"chart-check stopped"}, `"reason":"wrong target"`},
		{"resume sends no reason", []string{"learning", "skill", "chart-check", "resume", "--repo", "o/n"},
			"POST /api/skills/o/n/chart-check/actions?", []string{"chart-check"}, `"action":"resume"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := newSkillBroker(t)
			m, out, _ := lessonApp(t, &fakeLessonBroker{srv: b.srv})
			if err := m.Run(t.Context(), tc.args); err != nil {
				t.Fatalf("%v: %v", tc.args, err)
			}
			if len(b.paths) != 1 || b.paths[0] != tc.wantPath {
				t.Fatalf("calls = %v, want [%s]", b.paths, tc.wantPath)
			}
			for _, w := range tc.wantOut {
				if !strings.Contains(out.String(), w) {
					t.Fatalf("output missing %q:\n%s", w, out.String())
				}
			}
			if tc.wantBody != "" && !strings.Contains(b.bodies[0], tc.wantBody) {
				t.Fatalf("body = %s, want %s", b.bodies[0], tc.wantBody)
			}
		})
	}
}

func TestLearningSkillStopNeedsReason(t *testing.T) {
	b := newSkillBroker(t)
	m, _, _ := lessonApp(t, &fakeLessonBroker{srv: b.srv})
	err := m.Run(t.Context(), []string{"learning", "skill", "chart-check", "stop", "--repo", "o/n"})
	if err == nil || !strings.Contains(err.Error(), "--reason") || len(b.paths) != 0 {
		t.Fatalf("stop without reason = %v, calls %v; want a usage error naming --reason and no call", err, b.paths)
	}
}
