// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/summary"
)

type homeFakeRepos struct {
	r   chat.Repos
	err error
}

func (f homeFakeRepos) Repos(context.Context, string) (chat.Repos, error) { return f.r, f.err }

type homeFakeReader struct {
	a     HomeActivity
	err   error
	calls int
}

func (f *homeFakeReader) HomeActivity(context.Context, string, string) (HomeActivity, error) {
	f.calls++
	return f.a, f.err
}

type homeFakePub struct {
	user  string
	view  string
	calls int
}

func (f *homeFakePub) PublishView(_ context.Context, u string, v json.RawMessage) error {
	var any1 any
	if err := json.Unmarshal(v, &any1); err != nil {
		return err
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(any1); err != nil {
		return err
	}
	f.user, f.view = u, b.String()
	f.calls++
	return nil
}

func newHome(r chat.Repos, a HomeActivity, rerr error) (Home, *homeFakePub, *homeFakeReader) {
	pub, rd := &homeFakePub{}, &homeFakeReader{a: a, err: rerr}
	return Home{Repos: homeFakeRepos{r: r}, Reader: rd, Publisher: pub, RoomsURL: "https://rooms.example/"}, pub, rd
}

func TestAppHome_UnlinkedUserShowsLinkCTA(t *testing.T) {
	h, pub, rd := newHome(chat.Repos{}, HomeActivity{}, errors.New("boom"))
	if err := h.HandleOpened(context.Background(), "T1", "U1", "home"); err != nil {
		t.Fatal(err)
	}
	if rd.calls != 0 {
		t.Fatal("an unlinked user's needs were read")
	}
	if pub.user != "U1" || !strings.Contains(pub.view, "not linked") || !strings.Contains(pub.view, "`link`") {
		t.Fatalf("no link CTA: %s", pub.view)
	}
}

func TestAppHome_LinkedUserShowsNeedsAndActiveTasks(t *testing.T) {
	var rooms []HomeRoom
	for i := 0; i < 12; i++ {
		rooms = append(rooms, HomeRoom{Room: "room" + string(rune('a'+i)), Title: "Task " + string(rune('a'+i))})
	}
	rooms = append(rooms, HomeRoom{Room: "secretrm", Restricted: true, URL: "https://rooms.example/r/secretrm"})
	h, pub, _ := newHome(chat.Repos{Linked: true, Login: "octocat"}, HomeActivity{
		Needs: []summary.Need{{What: "Answer <@U9> & more", URL: "https://rooms.example/r/roomaaaa"}},
		Rooms: rooms,
	}, nil)
	if err := h.HandleOpened(context.Background(), "T1", "U1", "home"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"`octocat`", "Answer &lt;@U9&gt; &amp; more", "roomaaaa|open", "Task j", "1 restricted room", "rooms.example", "DM"} {
		if !strings.Contains(pub.view, want) {
			t.Errorf("view lacks %q: %s", want, pub.view)
		}
	}
	if strings.Contains(pub.view, "Task k") || strings.Contains(pub.view, "secretrm|") {
		t.Errorf("more than 10 open rooms, or a restricted room itemised: %s", pub.view)
	}
}

func TestAppHome_NoHandleWhenLoginEmptyAndMessagesTabIgnored(t *testing.T) {
	h, pub, _ := newHome(chat.Repos{Linked: true}, HomeActivity{}, nil)
	if err := h.HandleOpened(context.Background(), "T1", "U1", "messages"); err != nil || pub.calls != 0 {
		t.Fatalf("messages tab published: %v %d", err, pub.calls)
	}
	if err := h.HandleOpened(context.Background(), "T1", "U1", "home"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(pub.view, "Linked as") || !strings.Contains(pub.view, "Nothing waits on you") {
		t.Fatalf("view: %s", pub.view)
	}
}

func TestAppHome_ReaderFailureStillPublishes(t *testing.T) {
	h, pub, _ := newHome(chat.Repos{Linked: true}, HomeActivity{}, errors.New("down"))
	if err := h.PublishHome(context.Background(), "T1", "U1"); err != nil || pub.calls != 1 {
		t.Fatalf("%v %d", err, pub.calls)
	}
	if !strings.Contains(pub.view, "could not be read") {
		t.Fatalf("no degraded note: %s", pub.view)
	}
}

func TestHomeClient_PublishViewPostsViewsPublish(t *testing.T) {
	var path, auth, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, auth = r.URL.Path, r.Header.Get("Authorization")
		var b strings.Builder
		buf := make([]byte, 4096)
		n, _ := r.Body.Read(buf)
		b.Write(buf[:n])
		body = b.String()
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	c := HomeClient{BaseURL: srv.URL, Token: func() string { return "xoxb-t" }, HC: srv.Client()}
	if err := c.PublishView(context.Background(), "U1", json.RawMessage(`{"type":"home","blocks":[]}`)); err != nil {
		t.Fatal(err)
	}
	if path != "/views.publish" || auth != "Bearer xoxb-t" || !strings.Contains(body, `"user_id":"U1"`) {
		t.Fatalf("%s %s %s", path, auth, body)
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"ok":false,"error":"not_authed"}`))
	}))
	defer bad.Close()
	c = HomeClient{BaseURL: bad.URL, Token: func() string { return "x" }, HC: bad.Client()}
	if err := c.PublishView(context.Background(), "U1", json.RawMessage(`{}`)); err == nil || !strings.Contains(err.Error(), "not_authed") {
		t.Fatalf("err = %v", err)
	}
}
