// SPDX-License-Identifier: Apache-2.0

package intake

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/api"
	"github.com/Smana/maku/internal/factory/config"
)

// R14: RunLore reaches the factory through POST /v1/tasks as an internal principal, with
// Factory.spec.runlore unset and /intake/runlore not served. A finding there fires the
// repository's matching on: runlore routine through the same dispatcher as the intake: the same
// match (alert expressions, minConfidence defaulting to the path's own bar, here the principal's),
// the same dedup key, so a replay through either door is the same routine task.
func TestInternalPrincipalFindingFiresARunLoreRoutine(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	sc := triggerTestScheme(t)
	if err := corev1.AddToScheme(sc); err != nil { // the default path reads the principal's ledger
		t.Fatal(err)
	}
	k8s := fake.NewClientBuilder().WithScheme(sc).Build()
	ff := newFakeTriggerForge("", nil, nil)
	lowBar := 0.6
	upkeepUSD := 10.0
	triage := []config.RoutineTrigger{{RunLore: &config.RunLoreTrigger{Alerts: []string{`^KubePodCrashLooping$`}}}}
	lenient := []config.RoutineTrigger{{RunLore: &config.RunLoreTrigger{Alerts: []string{`^KubeJobFailed$`}, MinConfidence: &lowBar}}}
	const repo = "Smana/cloud-native-ref"
	cfg := &config.Config{
		RoomsURL: "https://rooms.priv.example",
		Defaults: config.Defaults{DataClass: "public"},
		Caps:     config.Caps{MaxTextBytes: 16384},
		Tiers:    map[string]config.Tier{"standard": {Model: "agent-default", RunUSD: 2.55, TaskUSD: 5.10}},
		Meter:    config.Meter{Prices: map[string]config.Price{"agent-default": {Input: 1.40, CacheRead: 0.26, Output: 4.40}}},
		Budgets:  config.Budgets{FactoryDailyUSD: 25, HumanDailyUSD: 5, UpkeepDailyUSD: &upkeepUSD},
		API: config.API{InternalPrincipals: []config.InternalPrincipal{{Sponsored: config.Sponsored{Name: "runlore", ClientIDFile: "/r",
			Sponsor: "Smana", Repositories: []string{repo}, DailyUSD: 10, MaxCostUSD: 2}, MinConfidence: 0.75, DailyTasks: 5}}},
		Repositories: []config.Repository{{
			Name: repo, Maintainers: []string{"Smana"},
			Routines: []config.RoutineBinding{
				{Name: "alert-triage", Mode: config.RoutineModePropose, On: triage},
				{Name: "job-triage", Mode: config.RoutineModePropose, On: lenient},
			},
			ResolvedRoutines: map[string]config.ResolvedRoutine{
				"alert-triage": {Name: "alert-triage", Mode: config.RoutineModePropose, DefaultPrompt: "Triage crashing pods.",
					MaxOpenPRs: 2, MaxCostUSD: 1.5, On: triage},
				"job-triage": {Name: "job-triage", Mode: config.RoutineModePropose, DefaultPrompt: "Triage failed jobs.",
					MaxOpenPRs: 2, MaxCostUSD: 1.5, On: lenient},
			},
		}},
	}
	sched := &Scheduler{Forge: ff, Merger: ff, Client: k8s, Namespace: "agent-system", Cfg: cfg,
		Owned: func(string) bool { return true }, Stopped: func(context.Context) bool { return false },
		Now: func() time.Time { return now }, Nonce: func() string { return "rl123456" }}
	srv := &api.Server{Auth: runloreAuth{}, Rooms: k8s, Namespace: "agent-system", Now: func() time.Time { return now },
		Stopped: func(context.Context) bool { return false }, Owned: func(string) bool { return true },
		Forges: func(string) api.IssueFiler { return ff }, Cfg: cfg, RunLoreRoutines: sched}
	h := srv.Handler()
	post := func(alert, resource string, conf float64, idem string) *httptest.ResponseRecorder {
		b, _ := json.Marshal(map[string]any{"repository": repo, "text": "OOMKilled", "dataClass": "internal", "maxCostUSD": 2,
			"incident": map[string]any{"alert": alert, "resource": resource, "severity": "critical", "cluster": "gcp-0",
				"verdict": "action_required", "confidence": conf}})
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/tasks", bytes.NewReader(b))
		r.Header.Set("Idempotency-Key", idem)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	routineTasks := func(name string) []v1alpha1.Task {
		var l v1alpha1.TaskList
		if err := k8s.List(t.Context(), &l); err != nil {
			t.Fatal(err)
		}
		var out []v1alpha1.Task
		for _, tk := range l.Items {
			if tk.Spec.Routine != nil && tk.Spec.Routine.Name == name {
				out = append(out, tk)
			}
		}
		return out
	}

	steps := []struct {
		name            string
		alert, resource string
		conf            float64
		code            int
		body            string
		issues          int
	}{
		{"a matching finding fires the routine, not the investigation", "KubePodCrashLooping", "apps/web", 0.9, http.StatusCreated, `"routine":"alert-triage"`, 0},
		{"a replay is the open routine task", "KubePodCrashLooping", "apps/web", 0.9, http.StatusOK, `"duplicate":true`, 0},
		{"no minConfidence: the principal's bar is the default", "KubePodCrashLooping", "apps/api", 0.7, http.StatusAccepted, `"below_threshold"`, 0},
		{"a routine's lower minConfidence wins over the principal's", "KubeJobFailed", "batch/nightly", 0.65, http.StatusCreated, `"routine":"job-triage"`, 0},
		{"a finding no routine matches takes the default investigation", "NodeNotReady", "node/1", 0.9, http.StatusCreated, `"issue"`, 1},
	}
	for i, s := range steps {
		w := post(s.alert, s.resource, s.conf, "k"+string(rune('a'+i)))
		if w.Code != s.code || !strings.Contains(w.Body.String(), s.body) || len(ff.createdIssues) != s.issues {
			t.Fatalf("%s: %d %s, %d issues", s.name, w.Code, w.Body, len(ff.createdIssues))
		}
	}
	got := routineTasks("alert-triage")
	if len(got) != 1 {
		t.Fatalf("%d alert-triage tasks, want 1", len(got))
	}
	tk := got[0]
	if tk.Spec.Source.Kind != v1alpha1.SourceKindRoutine || tk.Spec.Routine.Trigger != v1alpha1.RoutineTriggerRunLore ||
		tk.Spec.Source.Trust != "untrusted" || tk.Spec.DataClass != "internal" || !strings.Contains(tk.Spec.Text, "Triage crashing pods.") {
		t.Fatalf("routine task: %+v", tk.Spec)
	}
	if len(routineTasks("job-triage")) != 1 {
		t.Fatal("job-triage did not fire")
	}

	// The same finding through the retiring intake is the same routine task: one dedup key.
	rl := &RunLore{Forges: func(string) (RunLoreForge, bool) { return ff, true }, Owned: func(string) bool { return true },
		Client: k8s, Namespace: "agent-system", Cfg: withRunLore(cfg, repo), Token: func() string { return "secret" },
		Stopped: func(context.Context) bool { return false }, Now: func() time.Time { return now }, RoutineDispatcher: sched}
	b, _ := json.Marshal(Finding{Verdict: "action_required", Confidence: 0.9, AlertName: "KubePodCrashLooping", ResourceRef: "apps/web"})
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/intake/runlore", bytes.NewReader(b))
	r.Header.Set("Authorization", "Bearer secret")
	w := httptest.NewRecorder()
	rl.ServeHTTP(w, r)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"duplicate":true`) || len(routineTasks("alert-triage")) != 1 {
		t.Fatalf("intake replay: %d %s", w.Code, w.Body)
	}

	// #885: with that task gone (a rebuilt cluster), a later incident takes an id of its own.
	if err := k8s.Delete(t.Context(), &tk); err != nil {
		t.Fatal(err)
	}
	now = now.Add(9 * 24 * time.Hour)
	if w := post("KubePodCrashLooping", "apps/web", 0.9, "later"); w.Code != http.StatusCreated {
		t.Fatalf("a later incident: %d %s", w.Code, w.Body)
	}
	if got := routineTasks("alert-triage"); len(got) != 1 || got[0].Name == tk.Name {
		t.Fatalf("the later incident reuses the task and room id %s", tk.Name)
	}
}

func withRunLore(cfg *config.Config, repo string) *config.Config {
	c := *cfg
	c.RunLore = config.RunLore{Repository: repo, MinConfidence: 0.85, DailyCap: 5}
	return &c
}
