// SPDX-License-Identifier: Apache-2.0

package chat

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

// fileTokens reads the bearer from a file at every fetch, as a mounted token is read at use.
func fileTokens(t *testing.T, tok string) (*Tokens, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte(tok), 0o600); err != nil {
		t.Fatal(err)
	}
	return &Tokens{Fetch: func(context.Context) (*oauth2.Token, error) {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		return &oauth2.Token{AccessToken: strings.TrimSpace(string(b)), Expiry: time.Now().Add(time.Hour)}, nil
	}}, path
}

type threadReq struct {
	method, path, query, auth, ctype string
	body                             map[string]any
}

// TestBrokerThreadStore_UpsertLookupPatch: the four thread routes in R-B2's shape — PUT one room's
// binding, GET by thread (every room it hosts, {"threads":[…]}) and by room ({"thread":…}), PATCH by
// room —
// each with the bearer read at use, and the closed codes read back as sentinels.
func TestBrokerThreadStore_UpsertLookupPatch(t *testing.T) {
	expires := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	row := `{"channel":"D0123ABC","thread":"1729.0001","room":"26zfnuxm","repository":"Smana/x","author":"U02DEF",` +
		`"filer":"U02DEF","feedChannel":"C0FEED","feedMessage":"1729.0002","taskID":"t-26zfnuxm","rootMessageId":"1729.0001",` +
		`"projectId":"pppppppp","endMessage":"1729.0009","doneMentioned":true,"coordination":"p-1","isDM":true,"expiresAt":"2026-12-29T12:00:00Z"}`
	upkeep := `{"channel":"D0123ABC","thread":"1729.0001","room":"bbbbbbbb","repository":"Smana/x"}`
	stored := `{"thread":` + row + `}`
	var mu sync.Mutex
	var reqs []threadReq
	answer := map[string]struct {
		status int
		body   string
	}{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		mu.Lock()
		reqs = append(reqs, threadReq{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"), r.Header.Get("Content-Type"), body})
		a, ok := answer[r.Method+" "+r.URL.Path]
		mu.Unlock()
		if !ok {
			a.status, a.body = http.StatusOK, stored
			if r.URL.Path == "/api/chat/threads" {
				a.body = `{"threads":[` + row + `,` + upkeep + `]}`
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(a.status)
		_, _ = io.WriteString(w, a.body)
	}))
	t.Cleanup(srv.Close)
	tokens, tokenFile := fileTokens(t, "tok-1")
	s := BrokerThreadStore{Broker: Broker{URL: srv.URL, Tokens: tokens, HC: srv.Client()}}
	ctx := context.Background()
	last := func() threadReq { mu.Lock(); defer mu.Unlock(); return reqs[len(reqs)-1] }

	in := Thread{Channel: "D0123ABC", Thread: "1729.0001", Room: "26zfnuxm", Repository: "Smana/x", Author: "U02DEF", Filer: "U02DEF",
		RootMessageID: "1729.0001", ProjectID: "pppppppp"}
	answer["PUT /api/chat/threads"] = struct {
		status int
		body   string
	}{http.StatusOK, `{"result":"ok"}`}
	if err := s.Put(ctx, in); err != nil {
		t.Fatalf("put: %v", err)
	}
	put := last()
	wantPut := map[string]any{"channel": "D0123ABC", "thread": "1729.0001", "room": "26zfnuxm", "repository": "Smana/x",
		"author": "U02DEF", "filer": "U02DEF", "rootMessageId": "1729.0001", "projectId": "pppppppp"}
	if put.method != http.MethodPut || put.path != "/api/chat/threads" || put.auth != "Bearer tok-1" ||
		put.ctype != "application/json" || !reflect.DeepEqual(put.body, wantPut) {
		t.Fatalf("put sent %+v, want body exactly %v", put, wantPut)
	}

	want := Thread{Channel: "D0123ABC", Thread: "1729.0001", Room: "26zfnuxm", Repository: "Smana/x", Author: "U02DEF", Filer: "U02DEF",
		FeedChannel: "C0FEED", FeedMessage: "1729.0002", TaskID: "t-26zfnuxm", RootMessageID: "1729.0001", ProjectID: "pppppppp",
		EndMessage: "1729.0009", DoneMentioned: true, Coordination: "p-1", IsDM: true, ExpiresAt: expires}
	// R-B2: a thread hosts many rooms, an upkeep row with no author or filer among them.
	rows, err := s.ByThread(ctx, "D0123ABC", "1729.0001")
	wantRows := []Thread{want, {Channel: "D0123ABC", Thread: "1729.0001", Room: "bbbbbbbb", Repository: "Smana/x"}}
	if err != nil || !reflect.DeepEqual(rows, wantRows) {
		t.Fatalf("by thread: %+v %v", rows, err)
	}
	if r := last(); r.method != http.MethodGet || r.path != "/api/chat/threads" || r.query != "channel=D0123ABC&thread=1729.0001" {
		t.Fatalf("by thread sent %+v", r)
	}

	// The token is read at use: a rotated file is the next request's bearer, with no restart.
	if err := os.WriteFile(tokenFile, []byte("tok-2"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.Broker.Tokens.Invalidate()
	got, found, err := s.ByRoom(ctx, "26zfnuxm")
	if err != nil || !found || !reflect.DeepEqual(got, want) {
		t.Fatalf("by room: %+v %v %v", got, found, err)
	}
	if r := last(); r.method != http.MethodGet || r.path != "/api/chat/threads/26zfnuxm" || r.auth != "Bearer tok-2" {
		t.Fatalf("by room sent %+v", r)
	}

	pinned, empty, done := "1729.0003", "", true
	answer["PATCH /api/chat/threads/26zfnuxm"] = struct {
		status int
		body   string
	}{http.StatusOK, `{"result":"ok"}`}
	if found, err := s.Patch(ctx, "26zfnuxm", ThreadPatch{PinnedMessage: &pinned, FeedMessage: &empty, DoneMentioned: &done}); err != nil || !found {
		t.Fatalf("patch: %v %v", found, err)
	}
	if r := last(); r.method != http.MethodPatch || r.path != "/api/chat/threads/26zfnuxm" ||
		!reflect.DeepEqual(r.body, map[string]any{"pinnedMessage": "1729.0003", "feedMessage": "", "doneMentioned": true}) {
		t.Fatalf("patch sent %+v: absent fields are kept, an empty one clears", r)
	}

	// The closed codes: 404 is not found (false, no error), 409 a conflict, 503 an error.
	answer["GET /api/chat/threads/aaaaaaaa"] = struct {
		status int
		body   string
	}{http.StatusNotFound, `{"result":"not_found"}`}
	if _, found, err := s.ByRoom(ctx, "aaaaaaaa"); err != nil || found {
		t.Fatalf("unbound room: %v %v", found, err)
	}
	answer["PATCH /api/chat/threads/aaaaaaaa"] = answer["GET /api/chat/threads/aaaaaaaa"]
	if found, err := s.Patch(ctx, "aaaaaaaa", ThreadPatch{PinnedMessage: &pinned}); err != nil || found {
		t.Fatalf("patch unbound: %v %v", found, err)
	}
	answer["PUT /api/chat/threads"] = struct {
		status int
		body   string
	}{http.StatusConflict, `{"result":"thread_conflict"}`}
	if err := s.Put(ctx, in); !errors.Is(err, ErrThreadConflict) {
		t.Fatalf("conflict: %v", err)
	}
	answer["PUT /api/chat/threads"] = struct {
		status int
		body   string
	}{http.StatusNotFound, `{"result":"not_found"}`}
	if err := s.Put(ctx, in); !errors.Is(err, ErrNoRoom) {
		t.Fatalf("no room: %v", err)
	}
	answer["GET /api/chat/threads"] = struct {
		status int
		body   string
	}{http.StatusOK, `{"threads":[]}`}
	if rows, err := s.ByThread(ctx, "D0123ABC", "1729.0002"); err != nil || len(rows) != 0 {
		t.Fatalf("a thread with no room: %+v %v", rows, err)
	}
	answer["GET /api/chat/threads"] = struct {
		status int
		body   string
	}{http.StatusServiceUnavailable, `{"result":"unavailable"}`}
	if _, err := s.ByThread(ctx, "D0123ABC", "1729.0001"); err == nil {
		t.Fatal("an unavailable broker read as no binding")
	}
	// I1: a full row read back puts only the PUT fields; the PATCH-only state and the broker's own
	// fields stay out, so the strict decoder takes it.
	answer["PUT /api/chat/threads"] = struct {
		status int
		body   string
	}{http.StatusOK, `{"result":"ok"}`}
	if err := s.Put(ctx, want); err != nil {
		t.Fatalf("re-put a read-back row: %v", err)
	}
	if r := last(); !reflect.DeepEqual(r.body, map[string]any{"channel": "D0123ABC", "thread": "1729.0001", "room": "26zfnuxm",
		"repository": "Smana/x", "author": "U02DEF", "filer": "U02DEF", "feedChannel": "C0FEED", "feedMessage": "1729.0002",
		"taskID": "t-26zfnuxm", "rootMessageId": "1729.0001", "projectId": "pppppppp"}) {
		t.Fatalf("re-put sent %v", r.body)
	}
	// An upkeep row is put with no author or filer: neither key is sent.
	answer["PUT /api/chat/threads"] = struct {
		status int
		body   string
	}{http.StatusOK, `{"result":"ok"}`}
	if err := s.Put(ctx, Thread{Channel: "C0UP", Thread: "1729.0001", Room: "bbbbbbbb", Repository: "Smana/x"}); err != nil {
		t.Fatal(err)
	}
	if r := last(); !reflect.DeepEqual(r.body, map[string]any{"channel": "C0UP", "thread": "1729.0001", "room": "bbbbbbbb", "repository": "Smana/x"}) {
		t.Fatalf("upkeep put sent %v", r.body)
	}
}

// The store is the interface the adapter's flows take.
var _ ThreadStore = BrokerThreadStore{}
