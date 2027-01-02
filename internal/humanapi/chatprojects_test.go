// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/config"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/store"
)

type memProjectCards struct {
	mu   sync.Mutex
	rows map[string]store.ChatProjectCard
}

func cardKey(provider, workspace, projectID, channelID string) string {
	return provider + "/" + workspace + "/" + projectID + "/" + channelID
}

func (m *memProjectCards) UpsertChatProjectCard(_ context.Context, c store.ChatProjectCard, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.rows == nil {
		m.rows = map[string]store.ChatProjectCard{}
	}
	c.UpdatedAt = now
	c.ExpiresAt = now.Add(store.ChatProjectCardTTL)
	m.rows[cardKey(c.Provider, c.Workspace, c.ProjectID, c.ChannelID)] = c
	return nil
}

func (m *memProjectCards) GetChatProjectCard(_ context.Context, provider, workspace, projectID, channelID string, now time.Time) (store.ChatProjectCard, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.rows[cardKey(provider, workspace, projectID, channelID)]
	if !ok || !c.ExpiresAt.After(now) {
		return store.ChatProjectCard{}, false, nil
	}
	return c, true, nil
}

func (m *memProjectCards) ListChatProjectCards(_ context.Context, provider, workspace, projectID string, now time.Time) ([]store.ChatProjectCard, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []store.ChatProjectCard{}
	for _, c := range m.rows {
		if c.Provider == provider && c.Workspace == workspace && c.ProjectID == projectID && c.ExpiresAt.After(now) {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b store.ChatProjectCard) int { return strings.Compare(a.ChannelID, b.ChannelID) })
	return out, nil
}

func TestChatProjectGet(t *testing.T) {
	pubRoom := &v1alpha1.Room{
		ObjectMeta: metav1.ObjectMeta{Name: roomID, Namespace: namespace},
		Spec:       v1alpha1.RoomSpec{Owner: "system:factory", Repository: "Smana/pub", DataClass: "public"},
		Status: v1alpha1.RoomStatus{
			Phase: "Active",
			Task:  &v1alpha1.TaskStatus{Phase: "Running", Issue: 413, LabelledBy: "alice"},
		},
	}
	internalRoomInPubRepo := &v1alpha1.Room{
		ObjectMeta: metav1.ObjectMeta{Name: roomC, Namespace: namespace},
		Spec:       v1alpha1.RoomSpec{Owner: "system:factory", Repository: "Smana/pub", DataClass: "internal"},
		Status:     v1alpha1.RoomStatus{Phase: "Active", Task: &v1alpha1.TaskStatus{Phase: "Running", Issue: 414, LabelledBy: "bob"}},
	}
	privRoom := &v1alpha1.Room{
		ObjectMeta: metav1.ObjectMeta{Name: roomB, Namespace: namespace},
		Spec:       v1alpha1.RoomSpec{Owner: "system:factory", Repository: "Smana/priv", DataClass: "internal"},
		Status:     v1alpha1.RoomStatus{Phase: "Active", Task: &v1alpha1.TaskStatus{Phase: "Running", Issue: 7, LabelledBy: "secretuser"}},
	}

	mixedProject := testProject(projectSSO, "Smana/pub", 412, factoryv1.ProjectOpen,
		testMember("Smana/pub", 413, "open", roomID),
		testMember("Smana/priv", 7, "open", roomB),
	)
	mixedProject.Status.Members[1].Title = "SECRET PRIVATE TITLE"

	waits := testMember("Smana/pub", 415, "open")
	waits.BlockedBy = []factoryv1.ProjectBlocker{{Repository: "smana/pub", Issue: 414}, {Repository: "Smana/priv", Issue: 8}}
	waits.Tasks = []factoryv1.ProjectTask{{Name: "d2k9x4mf", Waiting: true}}
	internalRoomProject := testProject("p234567c", "Smana/pub", 420, factoryv1.ProjectOpen,
		testMember("Smana/pub", 413, "open", roomID),
		testMember("Smana/pub", 414, "open", roomC),
		waits,
	)
	internalRoomProject.Status.Members[1].Title = "INTERNAL ROOM SECRET"

	privProject := testProject(projectOld, "Smana/priv", 300, factoryv1.ProjectOpen,
		testMember("Smana/priv", 301, "open", roomB),
	)
	privProject.Status.Title = "SECRET PRIVATE UMBRELLA"
	privProject.Status.Members[0].Title = "SECRET PRIVATE CHILD"

	unscopedProject := testProject("u234567z", "Smana/other", 10, factoryv1.ProjectOpen,
		testMember("Smana/other", 11, "open"),
	)

	crossRepoPRMember := testMember("Smana/pub", 430, "open", roomID)
	crossRepoPRMember.PullRequests = []factoryv1.ProjectPullRequest{
		{Repository: "Smana/pub", Number: 50, State: "open", URL: "https://github.com/Smana/pub/pull/50"},
		{Repository: "Smana/priv", Number: 99, State: "open", URL: "https://github.com/Smana/priv/pull/99"},
		{Repository: "Smana/other", Number: 77, State: "open", URL: "https://github.com/Smana/other/pull/77"},
	}
	crossRepoPRProject := testProject("c234567a", "Smana/pub", 429, factoryv1.ProjectOpen, crossRepoPRMember)

	multiTaskMember := testMember("Smana/pub", 440, "open", roomID, roomC) // Tasks[0]=public, Tasks[1]=internal!
	multiTaskMember.Title = "MULTI TASK SECRET TITLE"
	multiTaskProject := testProject("m234567a", "Smana/pub", 439, factoryv1.ProjectOpen, multiTaskMember)

	projStore := &fakeProjects{items: []factoryv1.Project{
		mixedProject, internalRoomProject, privProject, unscopedProject, crossRepoPRProject, multiTaskProject,
	}}
	public := publicRepos{"smana/pub": true, "smana/other": true}

	makeEnv := func(allowPrivate bool) env {
		sc := runtime.NewScheme()
		if err := v1alpha1.AddToScheme(sc); err != nil {
			t.Fatal(err)
		}
		cl := fake.NewClientBuilder().WithScheme(sc).WithObjects(pubRoom, privRoom, internalRoomInPubRepo).Build()
		return setup(t,
			withSponsored(sponsoredP, otherBot),
			projectsOn(projStore),
			func(s *Server, _ *fanout.Hub, _ *hubView) {
				s.Rooms = cl
				s.PublicURL = "https://maku.example"
				s.Visibility = public
				s.SponsoredRepositories = map[string]map[string]bool{
					"system:slack-app": {"Smana/pub": true, "Smana/priv": true},
				}
				s.ChatProof = &ChatProof{
					Providers: []ProviderConfig{{
						Name: "slack", Principal: "system:slack-app", WorkspaceID: slackTeam,
						Transport: config.ChatTransportSocket, AllowPrivateRepos: allowPrivate,
					}},
					Verifiers: map[string]ProofVerifier{"slack": SlackVerifier{}},
				}
			},
		)
	}

	t.Run("auth, validation, and scope checks", func(t *testing.T) {
		e := makeEnv(false)
		if code, _ := chatDo(t, e, http.MethodGet, "/api/chat/projects/"+projectSSO, "other-bot", ""); code != http.StatusForbidden {
			t.Fatalf("other-bot = %d, want 403", code)
		}
		if code, _ := get(t, e, "/api/chat/projects/"+projectSSO, admin("boss")); code != http.StatusForbidden {
			t.Fatalf("human = %d, want 403", code)
		}
		if code, _ := chatDo(t, e, http.MethodGet, "/api/chat/projects/bad-id", "slack-app", ""); code != http.StatusBadRequest {
			t.Fatalf("bad id = %d, want 400", code)
		}
		if code, _ := chatDo(t, e, http.MethodGet, "/api/chat/projects/7zzzzzzz", "slack-app", ""); code != http.StatusNotFound {
			t.Fatalf("missing project = %d, want 404", code)
		}
		// Umbrella repo outside SponsoredRepositories -> 404.
		if code, _ := chatDo(t, e, http.MethodGet, "/api/chat/projects/u234567z", "slack-app", ""); code != http.StatusNotFound {
			t.Fatalf("unscoped project = %d, want 404", code)
		}
		// Wildcard "*" SponsoredRepositories covers any served repository.
		e.srv.SponsoredRepositories = map[string]map[string]bool{"system:slack-app": {"*": true}}
		if code, _ := chatDo(t, e, http.MethodGet, "/api/chat/projects/u234567z", "slack-app", ""); code != http.StatusOK {
			t.Fatalf("wildcard project = %d, want 200", code)
		}
		// Nil SponsoredRepositories fails closed -> 404.
		e.srv.SponsoredRepositories = nil
		if code, _ := chatDo(t, e, http.MethodGet, "/api/chat/projects/"+projectSSO, "slack-app", ""); code != http.StatusNotFound {
			t.Fatalf("nil SponsoredRepositories = %d, want 404", code)
		}
	})

	t.Run("Lock 3 hides private members while exposing public members with author and status", func(t *testing.T) {
		e := makeEnv(false)
		code, out := chatDo(t, e, http.MethodGet, "/api/chat/projects/"+projectSSO, "slack-app", "")
		if code != http.StatusOK {
			t.Fatalf("status = %d, out = %v", code, out)
		}
		raw, _ := json.Marshal(out)
		body := string(raw)
		if strings.Contains(body, "SECRET PRIVATE TITLE") || strings.Contains(body, "Smana/priv") {
			t.Fatalf("private member leaked in response: %s", body)
		}
		if out["restricted"] != float64(1) {
			t.Fatalf("restricted = %v, want 1", out["restricted"])
		}
		if _, hasCost := out["costMicroUSD"]; hasCost {
			t.Fatalf("costMicroUSD must be withheld when restricted > 0: %v", out)
		}
		groups := out["groups"].([]any)
		if len(groups) != 1 {
			t.Fatalf("groups = %v, want 1 group", groups)
		}
		members := groups[0].(map[string]any)["members"].([]any)
		if len(members) != 1 {
			t.Fatalf("members = %v, want 1", members)
		}
		m0 := members[0].(map[string]any)
		if m0["author"] != "alice" || m0["status"] == nil {
			t.Fatalf("expected live author and status on public member, got %v", m0)
		}
	})

	t.Run("Lock 3 hides member whose Room CR has non-public dataClass", func(t *testing.T) {
		e := makeEnv(false)
		code, out := chatDo(t, e, http.MethodGet, "/api/chat/projects/p234567c", "slack-app", "")
		if code != http.StatusOK {
			t.Fatalf("status = %d, out = %v", code, out)
		}
		raw, _ := json.Marshal(out)
		for _, leak := range []string{"INTERNAL ROOM SECRET", "#414", "Smana/priv", "priv#8"} {
			if strings.Contains(string(raw), leak) {
				t.Fatalf("internal room member or private blocker leaked %q: %s", leak, raw)
			}
		}
		if !strings.Contains(string(raw), "Waits for 2 issues you can't see") {
			t.Fatalf("the member that waits for them must say so: %s", raw)
		}
		if out["restricted"] != float64(1) {
			t.Fatalf("restricted = %v, want 1", out["restricted"])
		}
	})

	t.Run("Lock 3 collapses private umbrella into restricted stub with zero private text", func(t *testing.T) {
		e := makeEnv(false)
		code, out := chatDo(t, e, http.MethodGet, "/api/chat/projects/"+projectOld, "slack-app", "")
		if code != http.StatusOK {
			t.Fatalf("status = %d, out = %v", code, out)
		}
		raw, _ := json.Marshal(out)
		body := string(raw)
		for _, forbidden := range []string{"SECRET PRIVATE UMBRELLA", "SECRET PRIVATE CHILD", "Smana/priv"} {
			if strings.Contains(body, forbidden) {
				t.Fatalf("private umbrella leaked %q in %s", forbidden, body)
			}
		}
		if out["id"] != projectOld || out["private"] != true || out["restricted"] != float64(1) ||
			out["url"] != "https://maku.example/projects/"+projectOld || out["title"] != "" || out["repository"] != "" {
			t.Fatalf("unexpected restricted umbrella stub: %v", out)
		}
		if steps, ok := out["steps"].([]any); !ok || len(steps) != 0 || out["groups"] != nil {
			t.Fatalf("restricted umbrella must have no step and no group, got %v and %v", out["steps"], out["groups"])
		}
	})

	t.Run("allowPrivateRepos exposes private umbrella and private members", func(t *testing.T) {
		e := makeEnv(true)
		code, out := chatDo(t, e, http.MethodGet, "/api/chat/projects/"+projectOld, "slack-app", "")
		if code != http.StatusOK {
			t.Fatalf("status = %d, out = %v", code, out)
		}
		if out["title"] != "SECRET PRIVATE UMBRELLA" || out["repository"] != "Smana/priv" || out["restricted"] != float64(0) {
			t.Fatalf("allowPrivateRepos umbrella = %v", out)
		}
		code, out = chatDo(t, e, http.MethodGet, "/api/chat/projects/"+projectSSO, "slack-app", "")
		if code != http.StatusOK || out["restricted"] != float64(0) {
			t.Fatalf("allowPrivateRepos mixed = %d %v", code, out)
		}
		if groups := out["groups"].([]any); len(groups) != 2 {
			t.Fatalf("groups = %v, want 2", groups)
		}
	})

	t.Run("strips private and out-of-scope cross-repo linked PRs", func(t *testing.T) {
		e := makeEnv(false)
		code, out := chatDo(t, e, http.MethodGet, "/api/chat/projects/c234567a", "slack-app", "")
		if code != http.StatusOK {
			t.Fatalf("status = %d, out = %v", code, out)
		}
		raw, _ := json.Marshal(out)
		body := string(raw)
		for _, forbidden := range []string{"Smana/priv", "/pull/99", "Smana/other", "/pull/77"} {
			if strings.Contains(body, forbidden) {
				t.Fatalf("non-visible cross-repo PR leaked %q in %s", forbidden, body)
			}
		}
		if !strings.Contains(body, "https://github.com/Smana/pub/pull/50") {
			t.Fatalf("visible PR stripped unexpectedly: %s", body)
		}

		// With allowPrivateRepos: true, in-scope private PR is shown while out-of-scope Smana/other stays stripped.
		ePriv := makeEnv(true)
		code, out = chatDo(t, ePriv, http.MethodGet, "/api/chat/projects/c234567a", "slack-app", "")
		if code != http.StatusOK {
			t.Fatalf("allowPrivateRepos status = %d, out = %v", code, out)
		}
		raw, _ = json.Marshal(out)
		body = string(raw)
		if !strings.Contains(body, "https://github.com/Smana/priv/pull/99") {
			t.Fatalf("allowPrivateRepos should include in-scope private PR: %s", body)
		}
		if strings.Contains(body, "Smana/other") || strings.Contains(body, "/pull/77") {
			t.Fatalf("out-of-scope PR leaked under allowPrivateRepos: %s", body)
		}
	})

	t.Run("inspects every task in multi-task member and fails closed when s.Rooms is nil", func(t *testing.T) {
		e := makeEnv(false)
		code, out := chatDo(t, e, http.MethodGet, "/api/chat/projects/m234567a", "slack-app", "")
		if code != http.StatusOK {
			t.Fatalf("multi-task status = %d, out = %v", code, out)
		}
		raw, _ := json.Marshal(out)
		if strings.Contains(string(raw), "MULTI TASK SECRET TITLE") {
			t.Fatalf("member with non-public Tasks[1] leaked: %s", raw)
		}
		if out["restricted"] != float64(1) {
			t.Fatalf("multi-task restricted = %v, want 1", out["restricted"])
		}
		if _, hasCost := out["costMicroUSD"]; hasCost {
			t.Fatalf("costMicroUSD must be withheld when restricted > 0: %v", out)
		}

		// When s.Rooms is nil and !allowPrivateRepos, members with tasks fail closed.
		e.srv.Rooms = nil
		code, out = chatDo(t, e, http.MethodGet, "/api/chat/projects/c234567a", "slack-app", "")
		if code != http.StatusOK || out["restricted"] != float64(1) {
			t.Fatalf("nil Rooms fail-closed = %d %v, want restricted=1", code, out)
		}
		if _, hasCost := out["costMicroUSD"]; hasCost {
			t.Fatalf("nil Rooms must withhold costMicroUSD: %v", out)
		}
	})
}

// The Slack project card says of a waiting member what the web page says.
func TestTheChatProjectCardSaysWhatAMemberWaitsFor(t *testing.T) {
	var room *v1alpha1.Room
	e := setup(t, func(_ *Server, _ *fanout.Hub, v *hubView) { room = waitingRoom(v, roomID, "Smana/a") })
	if live := e.srv.chatProjectRoomLive(t.Context(), room); live.Status == nil || live.Status.Text != "Waits for #12" {
		t.Fatalf("%+v", live.Status)
	}
	e = setup(t, func(_ *Server, _ *fanout.Hub, v *hubView) { room = pausedRoom(v, roomID, "Smana/a") })
	if live := e.srv.chatProjectRoomLive(t.Context(), room); live.Status == nil || live.Status.Text != "Waiting — its project is paused" {
		t.Fatalf("%+v", live.Status)
	}
}

func TestChatProjectCards(t *testing.T) {
	cards := &memProjectCards{}
	e := setup(t, withSponsored(sponsoredP, peerApp, otherBot), func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.ChatProof = &ChatProof{
			Providers: []ProviderConfig{
				{Name: "slack", Principal: "system:slack-app", WorkspaceID: slackTeam, Transport: config.ChatTransportSocket},
				{Name: "slack", Principal: "system:peer-app", WorkspaceID: peerTeam, Transport: config.ChatTransportSocket},
			},
			Verifiers: map[string]ProofVerifier{"slack": SlackVerifier{}},
		}
		s.ChatProjectCards = cards
	})

	// Auth and validation.
	if code, _ := chatDo(t, e, http.MethodGet, "/api/chat/project-cards?project="+projectSSO, "other-bot", ""); code != http.StatusForbidden {
		t.Fatalf("other-bot get = %d, want 403", code)
	}
	if code, _ := chatDo(t, e, http.MethodPut, "/api/chat/project-cards", "other-bot",
		`{"project":"`+projectSSO+`","channel":"C01TEAM","message":"1764419000.000100"}`); code != http.StatusForbidden {
		t.Fatalf("other-bot put = %d, want 403", code)
	}
	for name, body := range map[string]string{
		"names workspace": `{"workspace":"` + peerTeam + `","project":"` + projectSSO + `","channel":"C01TEAM","message":"1764419000.000100"}`,
		"bad project":     `{"project":"bad","channel":"C01TEAM","message":"1764419000.000100"}`,
		"bad channel":     `{"project":"` + projectSSO + `","channel":"X01TEAM","message":"1764419000.000100"}`,
		"bad message":     `{"project":"` + projectSSO + `","channel":"C01TEAM","message":"not-ts"}`,
	} {
		if code, _ := chatDo(t, e, http.MethodPut, "/api/chat/project-cards", "slack-app", body); code != http.StatusBadRequest {
			t.Errorf("put %s = %d, want 400", name, code)
		}
	}
	if code, _ := chatDo(t, e, http.MethodGet, "/api/chat/project-cards?project=bad", "slack-app", ""); code != http.StatusBadRequest {
		t.Fatalf("get bad project = %d, want 400", code)
	}
	if code, _ := chatDo(t, e, http.MethodGet, "/api/chat/project-cards?project="+projectSSO+"&workspace="+peerTeam, "slack-app", ""); code != http.StatusForbidden {
		t.Fatalf("get foreign workspace = %d, want 403", code)
	}

	// PUT and GET scoped strictly to caller's (provider, workspace).
	if code, out := chatDo(t, e, http.MethodPut, "/api/chat/project-cards", "slack-app",
		`{"project":"`+projectSSO+`","channel":"C01TEAM","message":"1764419000.000100"}`); code != http.StatusOK || out["result"] != "ok" {
		t.Fatalf("put = %d %v", code, out)
	}
	if code, out := chatDo(t, e, http.MethodPut, "/api/chat/project-cards", "slack-app",
		`{"project":"`+projectSSO+`","channel":"C02TEAM","message":"1764419001.000100"}`); code != http.StatusOK || out["result"] != "ok" {
		t.Fatalf("put 2 = %d %v", code, out)
	}
	code, out := chatDo(t, e, http.MethodGet, "/api/chat/project-cards?project="+projectSSO, "slack-app", "")
	if code != http.StatusOK {
		t.Fatalf("get = %d %v", code, out)
	}
	list := out["cards"].([]any)
	if len(list) != 2 {
		t.Fatalf("cards = %v, want 2", list)
	}
	if list[0].(map[string]any)["channel"] != "C01TEAM" || list[0].(map[string]any)["message"] != "1764419000.000100" {
		t.Fatalf("card 0 = %v", list[0])
	}

	// Channel filter narrows to one card.
	code, out = chatDo(t, e, http.MethodGet, "/api/chat/project-cards?project="+projectSSO+"&channel=C02TEAM", "slack-app", "")
	if code != http.StatusOK || len(out["cards"].([]any)) != 1 || out["cards"].([]any)[0].(map[string]any)["channel"] != "C02TEAM" {
		t.Fatalf("filtered get = %d %v", code, out)
	}

	// Peer workspace sees none of slack-app's cards and writes independently to its own workspace.
	code, out = chatDo(t, e, http.MethodGet, "/api/chat/project-cards?project="+projectSSO, "peer-app", "")
	if code != http.StatusOK || len(out["cards"].([]any)) != 0 {
		t.Fatalf("peer get = %d %v, want empty", code, out)
	}
	if code, _ := chatDo(t, e, http.MethodPut, "/api/chat/project-cards", "peer-app",
		`{"project":"`+projectSSO+`","channel":"C01TEAM","message":"1764499999.000100"}`); code != http.StatusOK {
		t.Fatalf("peer put = %d", code)
	}
	code, out = chatDo(t, e, http.MethodGet, "/api/chat/project-cards?project="+projectSSO+"&channel=C01TEAM", "slack-app", "")
	if code != http.StatusOK || out["cards"].([]any)[0].(map[string]any)["message"] != "1764419000.000100" {
		t.Fatalf("peer write affected slack-app card: %v", out)
	}
}

func TestChatProjectQuery(t *testing.T) {
	pubRoom := &v1alpha1.Room{
		ObjectMeta: metav1.ObjectMeta{Name: roomID, Namespace: namespace},
		Spec:       v1alpha1.RoomSpec{Owner: "system:factory", Repository: "Smana/pub", DataClass: "public"},
		Status:     v1alpha1.RoomStatus{Phase: "Active", Task: &v1alpha1.TaskStatus{Phase: "Running", Issue: 413, LabelledBy: "alice"}},
	}
	privRoom := &v1alpha1.Room{
		ObjectMeta: metav1.ObjectMeta{Name: roomB, Namespace: namespace},
		Spec:       v1alpha1.RoomSpec{Owner: "system:factory", Repository: "Smana/priv", DataClass: "internal"},
		Status:     v1alpha1.RoomStatus{Phase: "Active", Task: &v1alpha1.TaskStatus{Phase: "Running", Issue: 7, LabelledBy: "secretuser"}},
	}

	mixedProject := testProject(projectSSO, "Smana/pub", 412, factoryv1.ProjectOpen,
		testMember("Smana/pub", 413, "open", roomID),
		testMember("Smana/priv", 7, "open", roomB),
	)
	mixedProject.Status.Members[1].Title = "SECRET PRIVATE TITLE"

	privProject := testProject(projectOld, "Smana/priv", 300, factoryv1.ProjectOpen,
		testMember("Smana/priv", 301, "open", roomB),
	)
	privProject.Status.Title = "SECRET PRIVATE UMBRELLA"
	privProject.Status.Members[0].Title = "SECRET PRIVATE CHILD"

	projStore := &fakeProjects{items: []factoryv1.Project{mixedProject, privProject}}
	public := publicRepos{"smana/pub": true}

	makeEnv := func(allowPrivate bool) env {
		sc := runtime.NewScheme()
		if err := v1alpha1.AddToScheme(sc); err != nil {
			t.Fatal(err)
		}
		cl := fake.NewClientBuilder().WithScheme(sc).WithObjects(pubRoom, privRoom).Build()
		w := world(map[string][]string{
			"Smana/pub":  {"dev", "eve"},
			"Smana/priv": {"dev"},
		}, "nogh")
		w.inactive["inactive"] = true
		return setup(t,
			withSponsored(sponsoredP, otherBot),
			projectsOn(projStore),
			func(s *Server, _ *fanout.Hub, _ *hubView) {
				s.Rooms = cl
				s.PublicURL = "https://maku.example"
				s.Visibility = public
				s.SponsoredRepositories = map[string]map[string]bool{
					"system:slack-app": {"Smana/pub": true, "Smana/priv": true},
				}
				s.ChatLinks = chatLinkTable{
					"slack/" + slackTeam + "/U02DEV":   "dev",
					"slack/" + slackTeam + "/U03EVE":   "eve",
					"slack/" + slackTeam + "/U04INACT": "inactive",
					"slack/" + slackTeam + "/U05NOGH":  "nogh",
				}
				w.gate(s)
				s.ChatProof = &ChatProof{
					Providers: []ProviderConfig{{
						Name: "slack", Principal: "system:slack-app", WorkspaceID: slackTeam,
						Transport: config.ChatTransportSocket, AllowPrivateRepos: allowPrivate,
					}},
					Verifiers: map[string]ProofVerifier{"slack": SlackVerifier{}},
				}
			},
		)
	}

	t.Run("selector resolution supports id, case-insensitive owner/name#N, and umbrella URL", func(t *testing.T) {
		e := makeEnv(false)
		for _, sel := range []string{
			projectSSO,
			"smana/PUB#412",
			"https://github.com/smana/PUB/issues/412",
		} {
			q := url.Values{"selector": {sel}, "repo": {"Smana/pub"}}.Encode()
			code, out := chatDo(t, e, http.MethodGet, "/api/chat/projects?"+q, "slack-app", "")
			if code != http.StatusOK || out["id"] != projectSSO {
				t.Fatalf("selector %q = %d %v, want 200 id=%s", sel, code, out, projectSSO)
			}
		}
	})

	t.Run("validation and repo scope refuse probing unserved repos", func(t *testing.T) {
		e := makeEnv(false)
		for _, q := range []string{
			"",
			"selector=not-a-selector",
			"selector=" + projectSSO + "&user=bad!",
			"selector=" + projectSSO + "&repo=not-a-repo",
		} {
			if code, _ := chatDo(t, e, http.MethodGet, "/api/chat/projects?"+q, "slack-app", ""); code != http.StatusBadRequest {
				t.Errorf("query %q = %d, want 400", q, code)
			}
		}
		if code, _ := chatDo(t, e, http.MethodGet, "/api/chat/projects?selector="+projectSSO+"&workspace="+peerTeam, "slack-app", ""); code != http.StatusForbidden {
			t.Fatalf("foreign workspace = %d, want 403", code)
		}
		// Channel serving only Smana/pub cannot probe Smana/priv by ID (no private stub leak).
		q := url.Values{"selector": {projectOld}, "repo": {"Smana/pub"}}.Encode()
		if code, out := chatDo(t, e, http.MethodGet, "/api/chat/projects?"+q, "slack-app", ""); code != http.StatusNotFound {
			t.Fatalf("cross-channel private id probe = %d %v, want 404", code, out)
		}
	})

	t.Run("user param enforces chat_links, active identity, and GitHub CanRead", func(t *testing.T) {
		eAllow := makeEnv(true)
		eLock3 := makeEnv(false)

		// Unlinked Slack user, inactive ZITADEL user, and user without GitHub link -> 403 not_linked.
		for _, u := range []string{"U99UNLINKED", "U04INACT", "U05NOGH"} {
			q := url.Values{"selector": {projectOld}, "user": {u}}.Encode()
			code, out := chatDo(t, eAllow, http.MethodGet, "/api/chat/projects?"+q, "slack-app", "")
			if code != http.StatusForbidden || out["result"] != "not_linked" {
				t.Errorf("user %s = %d %v, want 403 not_linked", u, code, out)
			}
		}

		// Eve cannot read Smana/priv on GitHub: 404 under BOTH allowPrivateRepos=true and false (no private stub leak).
		for _, tc := range []struct {
			name string
			e    env
		}{{"allowPrivate=true", eAllow}, {"allowPrivate=false", eLock3}} {
			q := url.Values{"selector": {"smana/priv#300"}, "user": {"U03EVE"}}.Encode()
			if code, out := chatDo(t, tc.e, http.MethodGet, "/api/chat/projects?"+q, "slack-app", ""); code != http.StatusNotFound {
				t.Fatalf("eve private umbrella (%s) = %d %v, want 404", tc.name, code, out)
			}
		}

		// Eve can read Smana/pub, not Smana/priv: on mixedProject even with allowPrivateRepos=true,
		// Smana/priv member collapses into restricted and costMicroUSD is omitted.
		q := url.Values{"selector": {"smana/pub#412"}, "user": {"U03EVE"}}.Encode()
		code, out := chatDo(t, eAllow, http.MethodGet, "/api/chat/projects?"+q, "slack-app", "")
		if code != http.StatusOK {
			t.Fatalf("eve mixedProject = %d %v", code, out)
		}
		raw, _ := json.Marshal(out)
		if strings.Contains(string(raw), "SECRET PRIVATE TITLE") || strings.Contains(string(raw), "Smana/priv") {
			t.Fatalf("eve mixedProject leaked private member: %s", raw)
		}
		if out["restricted"] != float64(1) {
			t.Fatalf("eve mixedProject restricted = %v, want 1", out["restricted"])
		}
		if _, hasCost := out["costMicroUSD"]; hasCost {
			t.Fatalf("eve mixedProject must omit costMicroUSD when restricted > 0")
		}

		// Dev can read both Smana/pub and Smana/priv: sees full private project when allowPrivateRepos=true,
		// and Lock-3 stub when allowPrivateRepos=false.
		qDev := url.Values{"selector": {"smana/priv#300"}, "user": {"U02DEV"}}.Encode()
		code, out = chatDo(t, eAllow, http.MethodGet, "/api/chat/projects?"+qDev, "slack-app", "")
		if code != http.StatusOK || out["title"] != "SECRET PRIVATE UMBRELLA" || out["restricted"] != float64(0) {
			t.Fatalf("dev private (allowPrivate=true) = %d %v", code, out)
		}
		code, out = chatDo(t, eLock3, http.MethodGet, "/api/chat/projects?"+qDev, "slack-app", "")
		if code != http.StatusOK || out["private"] != true || out["title"] != "" {
			t.Fatalf("dev private (allowPrivate=false) = %d %v, want Lock-3 stub", code, out)
		}
	})
}
