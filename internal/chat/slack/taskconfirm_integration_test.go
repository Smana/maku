// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/config"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/catalogue"
	"github.com/Smana/maku/internal/ghidentity"
	"github.com/Smana/maku/internal/humanapi"
	"github.com/Smana/maku/internal/intake"
	"github.com/Smana/maku/internal/intent"
	"github.com/Smana/maku/internal/repoaccess"
	"github.com/Smana/maku/internal/runrequest"
	"github.com/Smana/maku/internal/store"
)

// Bug #9 regression test: builds a REAL Confirm card via chat.TaskConfirm + taskConfirmBlocks,
// signs a real Slack block_actions form payload with HMAC-SHA256, and verifies it end-to-end
// through real humanapi.ChatProof (SlackVerifier.VerifyAction + checkTextHash) and real
// humanapi.Server POST /api/chat/tasks.
func TestTaskConfirmEndToEndWithHumanAPI(t *testing.T) {
	const (
		teamID     = "T01ABC"
		userID     = "U02DEF"
		channelID  = "C03ABC"
		threadTS   = "1764419000.000100"
		msgTS      = "1764419990.000200"
		secret     = "integration-slack-signing-secret"
		filedRoom  = "26zfnuxm"
		principal  = "system:slack-app"
		bearerTok  = "slack-app-token"
	)
	now := time.Unix(1_764_420_000, 0).UTC()
	clock := func() time.Time { return now }

	secretFile := filepath.Join(t.TempDir(), "signing-secret")
	if err := os.WriteFile(secretFile, []byte(secret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Include &, <, > in the title to exercise Slack entity escaping round-trip too.
	plan := planFixture(t, "slack-one-issue")
	plan.Alternatives = nil
	plan.Issues[0].Title = "docs: fix <install> & quickstart > link"
	plan.Hash = intake.Hash(plan)
	planRaw, err := plan.JSON()
	if err != nil {
		t.Fatal(err)
	}
	argsRaw, err := json.Marshal(map[string]any{
		"text":         "the install link is dead",
		"on_behalf_of": "slack:" + teamID + "/" + userID,
		"candidates":   []string{plan.Repository},
		"ceiling":      plan.Budget.CeilingUSD,
	})
	if err != nil {
		t.Fatal(err)
	}

	handoffs := &itHandoffStore{
		rows: map[string]store.Handoff{
			defaultHandoffID: {
				ID:        defaultHandoffID,
				Principal: principal,
				Args:      argsRaw,
				Plan:      planRaw,
				Hash:      plan.Hash,
				CreatedAt: now.Add(-time.Minute),
				ExpiresAt: now.Add(24 * time.Hour),
			},
		},
	}
	links := itLinks{teamID + "/" + userID: "sub-u02"}
	threads := &itThreadStore{}
	tasks := &itTaskCreator{answer: runrequest.TaskResult{Task: filedRoom, Room: filedRoom, Issue: 42}}
	replay := &itReplayStore{}

	proof := &humanapi.ChatProof{
		Providers: []humanapi.ProviderConfig{{
			Name:              "slack",
			Principal:         principal,
			WorkspaceID:       teamID,
			Transport:         config.ChatTransportEvents,
			SigningSecretFile: secretFile,
		}},
		Verifiers: map[string]humanapi.ProofVerifier{"slack": humanapi.SlackVerifier{Now: clock}},
		Replay:    replay,
		Now:       clock,
	}

	srv := &humanapi.Server{
		Sponsored: itSponsored{
			bearerTok: authn.Principal{
				Kind:        envelope.ActorSystem,
				ID:          principal,
				Sponsored:   true,
				AccessToken: "factory-tok",
				Expiry:      now.Add(time.Hour),
			},
		},
		ChatProof:   proof,
		ChatLinks:   links,
		ChatThreads: threads,
		Handoffs:    handoffs,
		Tasks:       tasks,
		Visibility:  itPublicity(true),
		Catalogue:   humanapi.NewCatalogueCache(&itCatalogue{repo: plan.Repository}, nil, clock),
		Actor:       &humanapi.Actor{Redactor: itNoopRedactor{}},
		Identity: &ghidentity.Resolver{
			IDPID: "github",
			Links: func(context.Context, string) ([]ghidentity.Link, error) {
				return []ghidentity.Link{{IDPID: "github", UserID: "42"}}, nil
			},
			LoginOf: func(context.Context, string, int64) (string, error) { return "alice", nil },
			TTL:     time.Minute,
			Now:     clock,
		},
		Access: &repoaccess.Checker{
			Perm: func(context.Context, string, string, string) (string, error) { return "write", nil },
			TTL:  time.Minute,
			Now:  clock,
		},
		Intake: &humanapi.Intake{
			Classes: map[string]intake.Class{
				"docs-links": {
					Roles:      []string{"scoper", "implementer", "reviewer"},
					CeilingUSD: 2,
					Source:     "class:docs-links.taskUSD",
				},
			},
			Allow:  map[string]bool{strings.ToLower(plan.Repository): true},
			Public: itPublicity(true),
			Links:  links,
			Daily:  10,
			Now:    clock,
		},
		PublicURL: "https://rooms.example",
		Now:       clock,
	}

	ts := httptest.NewServer(srv.Routes())
	t.Cleanup(ts.Close)

	// 1. Build the REAL Confirm card using chat.TaskConfirm + taskConfirmBlocks.
	card, err := chat.TaskConfirm(chat.Proposal{
		Handoff:    defaultHandoffID,
		Hash:       plan.Hash,
		Author:     userID,
		Repository: plan.Repository,
		Title:      plan.Issues[0].Title,
		CeilingUSD: plan.Budget.CeilingUSD,
	})
	if err != nil {
		t.Fatalf("chat.TaskConfirm: %v", err)
	}
	wantLine := intent.TaskLine(plan.Repository, plan.Issues[0].Title)
	if card.BoundText != wantLine {
		t.Fatalf("card.BoundText = %q, want %q", card.BoundText, wantLine)
	}
	if strings.Contains(card.Buttons[0].Value, `"th"`) {
		t.Fatalf("confirm:task button value must omit th, got %s", card.Buttons[0].Value)
	}
	blocksRaw, err := taskConfirmBlocks(card, proposalValue(plan.Hash, 1))
	if err != nil {
		t.Fatalf("taskConfirmBlocks: %v", err)
	}

	// Build a signed Slack block_actions form payload echoing blocksRaw (with Slack's entity escaping).
	signClick := func(t *testing.T, renderedBlocks json.RawMessage, actionTS string) *chat.RawProof {
		t.Helper()
		var echoed []map[string]any
		if err := json.Unmarshal(renderedBlocks, &echoed); err != nil {
			t.Fatalf("unmarshal blocks: %v", err)
		}
		esc := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
		for _, b := range echoed {
			if txt, ok := b["text"].(map[string]any); ok {
				if s, ok := txt["text"].(string); ok {
					txt["text"] = esc.Replace(s)
				}
			}
		}
		payload := map[string]any{
			"type": "block_actions",
			"team": map[string]string{"id": teamID},
			"user": map[string]string{"id": userID, "team_id": teamID},
			"channel": map[string]string{
				"id": channelID,
			},
			"container": map[string]string{
				"type":       "message",
				"channel_id": channelID,
				"message_ts": msgTS,
				"thread_ts":  threadTS,
			},
			"message": map[string]any{
				"ts":        msgTS,
				"thread_ts": threadTS,
				"blocks":    echoed,
			},
			"trigger_id": "1337.42.abcdef",
			"actions": []map[string]string{{
				"action_id": card.Buttons[0].ActionID,
				"value":     card.Buttons[0].Value,
				"action_ts": actionTS,
			}},
		}
		rawJSON, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		body := []byte(url.Values{"payload": {string(rawJSON)}}.Encode())
		reqTS := strconv.FormatInt(now.Unix(), 10)
		return &chat.RawProof{
			Headers: map[string]string{
				"X-Slack-Signature":         slackSign(secret, reqTS, string(body)),
				"X-Slack-Request-Timestamp": reqTS,
			},
			Body: body,
		}
	}

	// 2. Direct verification through humanapi.SlackVerifier.VerifyAction (separate proof check).
	directProof := signClick(t, blocksRaw, "1764419999.100001")
	directHdr := http.Header{}
	for k, v := range directProof.Headers {
		directHdr.Set(k, v)
	}
	va, err := (humanapi.SlackVerifier{Now: clock}).VerifyAction(t.Context(), proof.Providers[0], humanapi.RawProof{
		Header: directHdr,
		Body:   directProof.Body,
	})
	if err != nil {
		t.Fatalf("SlackVerifier.VerifyAction: %v", err)
	}
	if !va.Signed || !va.Bound || va.BoundText != wantLine || va.ActionID != chat.ActionConfirmTask {
		t.Fatalf("VerifiedAction = %+v, want Signed=true Bound=true BoundText=%q", va, wantLine)
	}

	// 3. Full HTTP round-trip via chat.Broker.FileTask -> humanapi.Server POST /api/chat/tasks.
	broker := chat.Broker{
		URL: ts.URL,
		HC:  ts.Client(),
		Tokens: &chat.Tokens{Fetch: func(context.Context) (*oauth2.Token, error) {
			return &oauth2.Token{AccessToken: bearerTok, Expiry: now.Add(time.Hour)}, nil
		}},
	}
	httpProof := signClick(t, blocksRaw, "1764419999.200002")
	req := chat.ActionRequest{
		Provider:  "slack",
		Transport: chat.TransportEvents,
		Action:    chat.ActionConfirmTask,
		Handoff:   defaultHandoffID,
		PlanHash:  plan.Hash,
		Proof:     httpProof,
	}
	res, err := broker.FileTask(t.Context(), req)
	if err != nil {
		t.Fatalf("broker.FileTask: %v", err)
	}
	if res.Status != http.StatusOK || res.Result != "filed" || res.Room != filedRoom || res.Issue != 42 {
		t.Fatalf("POST /api/chat/tasks = %+v, want 200 filed room %s #42", res, filedRoom)
	}
	if len(tasks.got) != 1 || tasks.got[0].Title != plan.Issues[0].Title ||
		tasks.got[0].OnBehalfOf != "chat:slack:"+teamID+"/"+userID {
		t.Fatalf("CreateTask calls = %+v", tasks.got)
	}
	row, found, err := threads.ChatThreadByRoom(t.Context(), "slack", teamID, filedRoom, now)
	if err != nil || !found || row.Channel != channelID || row.Thread != threadTS ||
		row.AuthorUser != userID || row.FilerUser != userID {
		t.Fatalf("bound thread row = %+v (found=%v err=%v)", row, found, err)
	}

	// 4. Replaying the exact same signed click is fenced as replay_detected.
	replayRes, err := broker.FileTask(t.Context(), req)
	if err != nil {
		t.Fatalf("replay FileTask: %v", err)
	}
	if replayRes.Result != "replay_detected" || len(tasks.got) != 1 {
		t.Fatalf("replay = %+v, tasks=%d, want replay_detected", replayRes, len(tasks.got))
	}

	// 5. A tampered maku_text block is refused as text_hash_mismatch.
	tampered := card
	tampered.BoundText = intent.TaskLine(plan.Repository, "Delete the repository")
	tamperedBlocks, err := taskConfirmBlocks(tampered, proposalValue(plan.Hash, 1))
	if err != nil {
		t.Fatal(err)
	}
	tamperedReq := req
	tamperedReq.Proof = signClick(t, tamperedBlocks, "1764419999.300003")
	tamperedRes, err := broker.FileTask(t.Context(), tamperedReq)
	if err != nil {
		t.Fatalf("tampered FileTask: %v", err)
	}
	if tamperedRes.Result != "text_hash_mismatch" || len(tasks.got) != 1 {
		t.Fatalf("tampered maku_text = %+v, tasks=%d, want text_hash_mismatch", tamperedRes, len(tasks.got))
	}
}

type itSponsored map[string]authn.Principal

func (m itSponsored) Authenticate(_ context.Context, raw string) (authn.Principal, error) {
	if p, ok := m[raw]; ok {
		return p, nil
	}
	return authn.Principal{}, authn.ErrUnauthenticated
}

type itLinks map[string]string

func (l itLinks) ChatLink(_ context.Context, _, workspace, user string) (string, bool, error) {
	sub, ok := l[workspace+"/"+user]
	return sub, ok, nil
}

func (l itLinks) SlackLink(_ context.Context, team, user string) (string, bool, error) {
	sub, ok := l[team+"/"+user]
	return sub, ok, nil
}

type itHandoffStore struct {
	mu   sync.Mutex
	rows map[string]store.Handoff
}

func (s *itHandoffStore) PutHandoff(_ context.Context, h store.Handoff) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rows == nil {
		s.rows = map[string]store.Handoff{}
	}
	s.rows[h.ID] = h
	return nil
}

func (s *itHandoffStore) GetHandoff(_ context.Context, id string, now time.Time) (store.Handoff, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, ok := s.rows[id]
	if !ok || (!h.ExpiresAt.IsZero() && now.After(h.ExpiresAt)) {
		return store.Handoff{}, store.ErrNoHandoff
	}
	return h, nil
}

type itReplayStore struct {
	mu   sync.Mutex
	seen map[string]bool
}

func (r *itReplayStore) RecordChatReplay(_ context.Context, provider, workspace, key string, _, _ time.Time) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.seen == nil {
		r.seen = map[string]bool{}
	}
	k := provider + "/" + workspace + "/" + key
	if r.seen[k] {
		return false, nil
	}
	r.seen[k] = true
	return true, nil
}

type itThreadStore struct {
	mu   sync.Mutex
	rows map[string]store.ChatThread
}

func (s *itThreadStore) UpsertChatThread(_ context.Context, t store.ChatThread, _ time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rows == nil {
		s.rows = map[string]store.ChatThread{}
	}
	if _, exists := s.rows[t.RoomID]; !exists {
		s.rows[t.RoomID] = t
	}
	return nil
}

func (s *itThreadStore) ChatThreads(_ context.Context, provider, workspace, channel, thread string, _ time.Time) ([]store.ChatThread, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []store.ChatThread
	for _, row := range s.rows {
		if row.Provider == provider && row.Workspace == workspace && row.Channel == channel && row.Thread == thread {
			out = append(out, row)
		}
	}
	return out, nil
}

func (s *itThreadStore) ChatThreadByRoom(_ context.Context, provider, workspace, roomID string, _ time.Time) (store.ChatThread, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row, ok := s.rows[roomID]
	if !ok || row.Provider != provider || row.Workspace != workspace {
		return store.ChatThread{}, false, nil
	}
	return row, true, nil
}

func (s *itThreadStore) PatchChatThread(_ context.Context, _, _, _ string, _ store.ChatThreadPatch, _ time.Time) (bool, error) {
	return false, nil
}

type itTaskCreator struct {
	mu     sync.Mutex
	answer runrequest.TaskResult
	got    []runrequest.TaskRequest
}

func (c *itTaskCreator) CreateTask(_ context.Context, r runrequest.TaskRequest) (runrequest.TaskResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.got = append(c.got, r)
	return c.answer, nil
}

type itPublicity bool

func (p itPublicity) Public(context.Context, string) (bool, error) { return bool(p), nil }

type itCatalogue struct{ repo string }

func (c *itCatalogue) Catalogue(context.Context, string, string, string) (catalogue.Catalogue, error) {
	return catalogue.Catalogue{
		Repository:      c.repo,
		Maintainer:      true,
		Starter:         true,
		DefaultWorkflow: "standard",
		Classes:         []catalogue.Class{{Name: "docs-links", CeilingUSD: 2}},
		Profiles: map[string]catalogue.Profile{
			"standard": {
				Roles:      []string{"scoper", "implementer", "reviewer"},
				Offered:    true,
				CeilingUSD: 2,
			},
		},
	}, nil
}

func (c *itCatalogue) Repositories(context.Context, string) ([]string, error) {
	return []string{c.repo}, nil
}

type itNoopRedactor struct{}

func (itNoopRedactor) Payload(_ context.Context, raw json.RawMessage) (json.RawMessage, []string, error) {
	return raw, nil, nil
}
