// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/config"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/store"
)

type memDMThreads struct {
	mu         sync.Mutex
	threads    map[string]store.ChatDMThread // provider|workspace|room|user
	deliveries map[string]time.Time          // provider|workspace|room|seq|user -> expiresAt
	err        error
}

func newMemDMThreads() *memDMThreads {
	return &memDMThreads{
		threads:    map[string]store.ChatDMThread{},
		deliveries: map[string]time.Time{},
	}
}

func dmThreadKey(provider, workspace, roomID, userID string) string {
	return provider + "|" + workspace + "|" + roomID + "|" + userID
}

func dmDeliveryKey(provider, workspace, roomID string, seq int64, userID string) string {
	return provider + "|" + workspace + "|" + roomID + "|" + strconv.FormatInt(seq, 10) + "|" + userID
}

func (m *memDMThreads) UpsertChatDMThread(_ context.Context, t store.ChatDMThread, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return m.err
	}
	k := dmThreadKey(t.Provider, t.Workspace, t.RoomID, t.UserID)
	if prev, ok := m.threads[k]; ok {
		if prev.LastSeq > t.LastSeq {
			t.LastSeq = prev.LastSeq
		}
		t.CreatedAt = prev.CreatedAt
	} else {
		t.CreatedAt = now
	}
	t.UpdatedAt = now
	if t.ExpiresAt.IsZero() {
		t.ExpiresAt = now.Add(store.ChatDMThreadTTL)
	}
	m.threads[k] = t
	return nil
}

func (m *memDMThreads) ChatDMThreadsByRoom(_ context.Context, provider, workspace, roomID string, now time.Time) ([]store.ChatDMThread, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	out := []store.ChatDMThread{}
	for _, t := range m.threads {
		if t.Provider == provider && t.Workspace == workspace && t.RoomID == roomID && t.ExpiresAt.After(now) {
			out = append(out, t)
		}
	}
	return out, nil
}

func (m *memDMThreads) ChatDMThreadByChannel(_ context.Context, provider, workspace, channelID, threadID string, now time.Time) (store.ChatDMThread, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return store.ChatDMThread{}, false, m.err
	}
	for _, t := range m.threads {
		if t.Provider == provider && t.Workspace == workspace && t.Channel == channelID && t.Thread == threadID && t.ExpiresAt.After(now) {
			return t, true, nil
		}
	}
	return store.ChatDMThread{}, false, nil
}

func (m *memDMThreads) ChatMentionDeliveredUsers(_ context.Context, provider, workspace, roomID string, seq int64, now time.Time) (map[string]bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	prefix := provider + "|" + workspace + "|" + roomID + "|" + strconv.FormatInt(seq, 10) + "|"
	out := map[string]bool{}
	for k, exp := range m.deliveries {
		if strings.HasPrefix(k, prefix) && exp.After(now) {
			out[strings.TrimPrefix(k, prefix)] = true
		}
	}
	return out, nil
}

func (m *memDMThreads) RecordChatMentionDelivery(_ context.Context, provider, workspace, roomID string, seq int64, userID string, now time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return false, m.err
	}
	k := dmDeliveryKey(provider, workspace, roomID, seq, userID)
	if _, exists := m.deliveries[k]; exists {
		return true, nil
	}
	m.deliveries[k] = now.Add(store.ChatMentionDeliveryTTL)
	return false, nil
}

// memChatLinkDirectory implements both ChatLinkFinder and chatLinkLister with ordered links per sub.
type memChatLinkDirectory struct {
	byUser map[string]string           // provider/workspace/user -> sub
	bySub  map[string][]store.ChatLink // sub -> oldest-first links
	err    error
}

func (m *memChatLinkDirectory) ChatLink(_ context.Context, provider, workspace, user string) (string, bool, error) {
	if m == nil {
		return "", false, nil
	}
	if m.err != nil {
		return "", false, m.err
	}
	sub, ok := m.byUser[provider+"/"+workspace+"/"+user]
	return sub, ok, nil
}

func (m *memChatLinkDirectory) ChatLinksOf(_ context.Context, sub string) ([]store.ChatLink, error) {
	if m == nil {
		return nil, nil
	}
	if m.err != nil {
		return nil, m.err
	}
	return m.bySub[sub], nil
}

func dmThreadsEnv(t *testing.T, w *gitHubWorld, links ChatLinkFinder, dms *memDMThreads, subs *fakeSubStore) env {
	t.Helper()
	r := &v1alpha1.Room{
		ObjectMeta: metav1.ObjectMeta{Name: roomID, Namespace: namespace},
		Spec: v1alpha1.RoomSpec{
			Owner:      "system:factory",
			Repository: "Smana/a",
			DataClass:  "public",
		},
		Status: v1alpha1.RoomStatus{Phase: "Active"},
	}
	sc := runtime.NewScheme()
	if err := v1alpha1.AddToScheme(sc); err != nil {
		t.Fatal(err)
	}
	cl := fake.NewClientBuilder().WithScheme(sc).WithObjects(r).Build()
	return setup(t,
		withSponsored(sponsoredP, otherBot),
		w.option(),
		func(s *Server, _ *fanout.Hub, _ *hubView) {
			s.Rooms = cl
			s.ChatProof = &ChatProof{
				Providers: []ProviderConfig{{
					Name: "slack", Principal: "system:slack-app", WorkspaceID: slackTeam,
					Transport: config.ChatTransportSocket,
				}},
				Verifiers: map[string]ProofVerifier{"slack": SlackVerifier{}},
			}
			s.ChatLinks = links
			s.ChatDMThreads = dms
			s.Subscriptions = subs
			s.SponsoredRepositories = map[string]map[string]bool{
				"system:slack-app": {"Smana/a": true},
			}
		},
	)
}

func TestChatDMThreadPut(t *testing.T) {
	t.Run("auth and input validation", func(t *testing.T) {
		w := world(map[string][]string{"Smana/a": {"dev1"}})
		dms := newMemDMThreads()
		e := dmThreadsEnv(t, w, chatLinkTable{}, dms, newFakeSubStore())
		valid := `{"room":"` + roomID + `","userId":"U02","channel":"D01234567","thread":"1764419000.000100","lastSeq":5,"deliveredSeq":5}`

		if code, _ := chatDo(t, e, http.MethodPut, "/api/chat/dm-threads", "other-bot", valid); code != http.StatusForbidden {
			t.Fatalf("other-bot = %d, want 403", code)
		}
		for name, body := range map[string]string{
			"unknown field":    `{"room":"` + roomID + `","userId":"U02","channel":"D01234567","thread":"1.1","workspace":"T01"}`,
			"bad room":         `{"room":"bad","userId":"U02","channel":"D01234567","thread":"1.1"}`,
			"bad user":         `{"room":"` + roomID + `","userId":"bob","channel":"D01234567","thread":"1.1"}`,
			"non-DM channel":   `{"room":"` + roomID + `","userId":"U02","channel":"C01TEAM","thread":"1.1"}`,
			"bad channel":      `{"room":"` + roomID + `","userId":"U02","channel":"X01234","thread":"1.1"}`,
			"bad thread":       `{"room":"` + roomID + `","userId":"U02","channel":"D01234567","thread":"not-a-ts"}`,
			"negative lastSeq": `{"room":"` + roomID + `","userId":"U02","channel":"D01234567","thread":"1.1","lastSeq":-1}`,
			"negative deliv":   `{"room":"` + roomID + `","userId":"U02","channel":"D01234567","thread":"1.1","deliveredSeq":-1}`,
		} {
			if code, _ := chatDo(t, e, http.MethodPut, "/api/chat/dm-threads", "slack-app", body); code != http.StatusBadRequest {
				t.Errorf("%s: status = %d, want 400", name, code)
			}
		}
		if len(dms.threads) != 0 {
			t.Fatalf("invalid requests stored %d threads", len(dms.threads))
		}
	})

	t.Run("missing or out-of-scope room returns 404", func(t *testing.T) {
		w := world(map[string][]string{"Smana/a": {"dev1"}})
		e := dmThreadsEnv(t, w, chatLinkTable{}, newMemDMThreads(), newFakeSubStore())
		missing := `{"room":"7zzzzzzz","userId":"U02","channel":"D01234567","thread":"1764419000.000100"}`
		if code, out := chatDo(t, e, http.MethodPut, "/api/chat/dm-threads", "slack-app", missing); code != http.StatusNotFound || out["result"] != "not_found" {
			t.Fatalf("missing room = %d %v, want 404 not_found", code, out)
		}
		e.srv.SponsoredRepositories = map[string]map[string]bool{"system:slack-app": {"Smana/other": true}}
		valid := `{"room":"` + roomID + `","userId":"U02","channel":"D01234567","thread":"1764419000.000100"}`
		if code, out := chatDo(t, e, http.MethodPut, "/api/chat/dm-threads", "slack-app", valid); code != http.StatusNotFound || out["result"] != "not_found" {
			t.Fatalf("out-of-scope room = %d %v, want 404 not_found", code, out)
		}
	})

	t.Run("upserts thread, preserves greatest lastSeq, and records deliveredSeq", func(t *testing.T) {
		w := world(map[string][]string{"Smana/a": {"dev1"}})
		dms := newMemDMThreads()
		e := dmThreadsEnv(t, w, chatLinkTable{}, dms, newFakeSubStore())
		e.srv.SponsoredRepositories = map[string]map[string]bool{"system:slack-app": {"*": true}}

		first := `{"room":"` + roomID + `","userId":"U02","channel":"D01234567","thread":"1764419000.000100","lastSeq":7,"deliveredSeq":7}`
		code, out := chatDo(t, e, http.MethodPut, "/api/chat/dm-threads", "slack-app", first)
		if code != http.StatusOK || out["ok"] != true {
			t.Fatalf("first put = %d %v, want 200 ok", code, out)
		}
		// Lower lastSeq must not regress stored lastSeq.
		second := `{"room":"` + roomID + `","userId":"U02","channel":"D01234567","thread":"1764419000.000100","lastSeq":3}`
		code, out = chatDo(t, e, http.MethodPut, "/api/chat/dm-threads", "slack-app", second)
		if code != http.StatusOK || out["ok"] != true {
			t.Fatalf("second put = %d %v, want 200 ok", code, out)
		}
		got := dms.threads[dmThreadKey("slack", slackTeam, roomID, "U02")]
		if got.Channel != "D01234567" || got.Thread != "1764419000.000100" || got.LastSeq != 7 {
			t.Fatalf("stored thread = %+v, want lastSeq=7", got)
		}
		delivered, err := dms.ChatMentionDeliveredUsers(t.Context(), "slack", slackTeam, roomID, 7, time.Now())
		if err != nil || !delivered["U02"] {
			t.Fatalf("delivered = %v err=%v, want U02 delivered", delivered, err)
		}
	})

	t.Run("store error returns 503", func(t *testing.T) {
		w := world(map[string][]string{"Smana/a": {"dev1"}})
		dms := newMemDMThreads()
		dms.err = errors.New("db down")
		e := dmThreadsEnv(t, w, chatLinkTable{}, dms, newFakeSubStore())
		valid := `{"room":"` + roomID + `","userId":"U02","channel":"D01234567","thread":"1764419000.000100"}`
		if code, out := chatDo(t, e, http.MethodPut, "/api/chat/dm-threads", "slack-app", valid); code != http.StatusServiceUnavailable || out["result"] != "unavailable" {
			t.Fatalf("store error = %d %v, want 503 unavailable", code, out)
		}
	})
}

func TestChatDMThreadDelivered(t *testing.T) {
	w := world(map[string][]string{"Smana/a": {"dev1"}})
	dms := newMemDMThreads()
	e := dmThreadsEnv(t, w, chatLinkTable{}, dms, newFakeSubStore())
	valid := `{"room":"` + roomID + `","seq":4,"userId":"U02"}`

	if code, _ := chatDo(t, e, http.MethodPost, "/api/chat/dm-threads/delivered", "other-bot", valid); code != http.StatusForbidden {
		t.Fatalf("other-bot = %d, want 403", code)
	}
	for name, body := range map[string]string{
		"bad room":      `{"room":"bad","seq":4,"userId":"U02"}`,
		"zero seq":      `{"room":"` + roomID + `","seq":0,"userId":"U02"}`,
		"bad user":      `{"room":"` + roomID + `","seq":4,"userId":"bob"}`,
		"unknown field": `{"room":"` + roomID + `","seq":4,"userId":"U02","extra":1}`,
	} {
		if code, _ := chatDo(t, e, http.MethodPost, "/api/chat/dm-threads/delivered", "slack-app", body); code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", name, code)
		}
	}
	missing := `{"room":"7zzzzzzz","seq":4,"userId":"U02"}`
	if code, _ := chatDo(t, e, http.MethodPost, "/api/chat/dm-threads/delivered", "slack-app", missing); code != http.StatusNotFound {
		t.Fatalf("missing room = %d, want 404", code)
	}

	// First delivery -> alreadyDelivered: false.
	code, out := chatDo(t, e, http.MethodPost, "/api/chat/dm-threads/delivered", "slack-app", valid)
	if code != http.StatusOK || out["alreadyDelivered"] != false {
		t.Fatalf("first delivery = %d %v, want 200 alreadyDelivered=false", code, out)
	}
	// Repeat delivery -> alreadyDelivered: true (idempotent).
	code, out = chatDo(t, e, http.MethodPost, "/api/chat/dm-threads/delivered", "slack-app", valid)
	if code != http.StatusOK || out["alreadyDelivered"] != true {
		t.Fatalf("second delivery = %d %v, want 200 alreadyDelivered=true", code, out)
	}
}

func TestChatDMThreadMute(t *testing.T) {
	t.Run("auth, validation, and room scope", func(t *testing.T) {
		w := world(map[string][]string{"Smana/a": {"dev1"}})
		links := chatLinkTable{"slack/" + slackTeam + "/U02": "dev1"}
		e := dmThreadsEnv(t, w, links, newMemDMThreads(), newFakeSubStore())

		if code, _ := chatDo(t, e, http.MethodPost, "/api/chat/dm-threads/"+roomID+"/mute", "other-bot", `{"userId":"U02"}`); code != http.StatusForbidden {
			t.Fatalf("other-bot = %d, want 403", code)
		}
		if code, _ := chatDo(t, e, http.MethodPost, "/api/chat/dm-threads/bad/mute", "slack-app", `{"userId":"U02"}`); code != http.StatusBadRequest {
			t.Fatalf("bad room = %d, want 400", code)
		}
		if code, _ := chatDo(t, e, http.MethodPost, "/api/chat/dm-threads/"+roomID+"/mute", "slack-app", `{"userId":"bob"}`); code != http.StatusBadRequest {
			t.Fatalf("bad user = %d, want 400", code)
		}
		if code, _ := chatDo(t, e, http.MethodPost, "/api/chat/dm-threads/"+roomID+"/mute", "slack-app", `{"userId":"U02","extra":true}`); code != http.StatusBadRequest {
			t.Fatalf("unknown field = %d, want 400", code)
		}
		if code, out := chatDo(t, e, http.MethodPost, "/api/chat/dm-threads/7zzzzzzz/mute", "slack-app", `{"userId":"U02"}`); code != http.StatusNotFound || out["result"] != "not_found" {
			t.Fatalf("missing room = %d %v, want 404 not_found", code, out)
		}
	})

	t.Run("fail-closed checks refuse unlinked, inactive, denied, and outage", func(t *testing.T) {
		for _, tc := range []struct {
			name       string
			links      chatLinkTable
			reads      []string
			unlinked   []string
			inactive   bool
			down       bool
			wantStatus int
			wantCode   string
		}{
			{"no chat link", chatLinkTable{}, []string{"dev1"}, nil, false, false, http.StatusForbidden, "not_linked"},
			{"inactive ZITADEL user", chatLinkTable{"slack/" + slackTeam + "/U02": "dev1"}, []string{"dev1"}, nil, true, false, http.StatusForbidden, "not_linked"},
			{"no GitHub link", chatLinkTable{"slack/" + slackTeam + "/U02": "dev1"}, []string{"dev1"}, []string{"dev1"}, false, false, http.StatusForbidden, "not_linked"},
			{"GitHub CanRead denied", chatLinkTable{"slack/" + slackTeam + "/U02": "dev1"}, []string{"dev2"}, nil, false, false, http.StatusForbidden, "not_permitted"},
			{"GitHub outage", chatLinkTable{"slack/" + slackTeam + "/U02": "dev1"}, []string{"dev1"}, nil, false, true, http.StatusServiceUnavailable, "access_unverified"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				w := world(map[string][]string{"Smana/a": tc.reads}, tc.unlinked...)
				w.inactive["dev1"] = tc.inactive
				w.down = tc.down
				subs := newFakeSubStore()
				e := dmThreadsEnv(t, w, tc.links, newMemDMThreads(), subs)
				code, out := chatDo(t, e, http.MethodPost, "/api/chat/dm-threads/"+roomID+"/mute", "slack-app", `{"userId":"U02"}`)
				if code != tc.wantStatus || out["result"] != tc.wantCode {
					t.Fatalf("got %d %v, want %d %s", code, out, tc.wantStatus, tc.wantCode)
				}
				if len(subs.rows) != 0 {
					t.Fatalf("refused mute wrote %d subscriptions", len(subs.rows))
				}
			})
		}
	})

	t.Run("verified user mutes room subscription", func(t *testing.T) {
		w := world(map[string][]string{"Smana/a": {"dev1"}})
		links := chatLinkTable{"slack/" + slackTeam + "/U02": "dev1"}
		subs := newFakeSubStore()
		e := dmThreadsEnv(t, w, links, newMemDMThreads(), subs)

		code, out := chatDo(t, e, http.MethodPost, "/api/chat/dm-threads/"+roomID+"/mute", "slack-app", `{"userId":"U02"}`)
		if code != http.StatusOK || out["ok"] != true {
			t.Fatalf("mute = %d %v, want 200 ok", code, out)
		}
		got, ok := subs.rows[subKey("human:dev1", store.TargetRoom, roomID)]
		if !ok || got.Mode != store.SubMute {
			t.Fatalf("subscription = %+v found=%v, want mute", got, ok)
		}
	})
}
