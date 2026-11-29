// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/chat"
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
	view  json.RawMessage
	calls int
}

func (f *homeFakePub) PublishView(_ context.Context, u string, v json.RawMessage) error {
	f.user, f.view = u, v
	f.calls++
	return nil
}

// homeBlock is a decoded block: its type and every text it carries, with the text element's type.
type homeBlock struct {
	Type string `json:"type"`
	Text *struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"text"`
	Elements []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"elements"`
}

func (f *homeFakePub) blocks(t *testing.T) []homeBlock {
	t.Helper()
	var v struct {
		Type   string      `json:"type"`
		Blocks []homeBlock `json:"blocks"`
	}
	if err := json.Unmarshal(f.view, &v); err != nil || v.Type != "home" {
		t.Fatalf("view %s: %v", f.view, err)
	}
	return v.Blocks
}

// text is every text of the view joined by newlines.
func (f *homeFakePub) text(t *testing.T) string {
	var out []string
	for _, b := range f.blocks(t) {
		if b.Text != nil {
			out = append(out, b.Text.Text)
		}
		for _, e := range b.Elements {
			out = append(out, e.Text)
		}
	}
	return strings.Join(out, "\n")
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
	if got := pub.text(t); pub.user != "U1" || !strings.Contains(got, "no active GitHub link") || !strings.Contains(got, "`link`") {
		t.Fatalf("no link CTA: %s", got)
	}
}

func TestAppHome_RepoReadErrorIsDegradedNotFatal(t *testing.T) {
	pub := &homeFakePub{}
	h := Home{Repos: homeFakeRepos{err: errors.New("down")}, Publisher: pub, RoomsURL: "https://rooms.example"}
	if err := h.PublishHome(context.Background(), "T1", "U1"); err != nil {
		t.Fatal(err)
	}
	if got := pub.text(t); !strings.Contains(got, "could not read your link status") {
		t.Fatalf("no degraded note: %s", got)
	}
}

func TestAppHome_LinkedUserShowsNeedsAndActiveTasks(t *testing.T) {
	var rooms []HomeRoom
	for i := 0; i < 12; i++ {
		rooms = append(rooms, HomeRoom{Room: "room" + string(rune('a'+i)), Title: "Task " + string(rune('a'+i))})
	}
	rooms = append(rooms, HomeRoom{Room: "secretrm", Restricted: true, URL: "https://rooms.example/r/secretrm"})
	h, pub, _ := newHome(chat.Repos{Linked: true, Login: "octocat"}, HomeActivity{
		Needs: []HomeNeed{{What: "Answer <@U9> *now* & more", URL: "https://rooms.example/r/roomaaaa", Room: "roomaaaa", Channel: "C0123ABC", Thread: "1700000000.000100"}},
		Rooms: rooms,
	}, nil)
	if err := h.HandleOpened(context.Background(), "T1", "U1", "home"); err != nil {
		t.Fatal(err)
	}
	got := pub.text(t)
	for _, want := range []string{"Linked as octocat on GitHub.", "- Answer <@U9> *now* & more",
		"<https://rooms.example/r/roomaaaa|Room UI> | <https://slack.com/archives/C0123ABC/p1700000000000100|Slack thread>",
		"- Task j", "1 restricted room(s): open them in the Room UI.", "<https://rooms.example|Room UI>", "Send me a DM"} {
		if !strings.Contains(got, want) {
			t.Errorf("view lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Task k") || strings.Contains(got, "secretrm") {
		t.Errorf("more than 10 open rooms, or a restricted room itemised:\n%s", got)
	}
	// Untrusted text is plain_text: nothing in it renders.
	for _, b := range pub.blocks(t) {
		if b.Text != nil && strings.Contains(b.Text.Text, "<@U9>") && b.Text.Type != "plain_text" {
			t.Errorf("a need rendered as %s", b.Text.Type)
		}
	}
	if n := len(pub.blocks(t)); n > 100 {
		t.Errorf("%d blocks", n)
	}
}

func TestAppHome_MoreNeedsAndRuneCap(t *testing.T) {
	var needs []HomeNeed
	for i := 0; i < 13; i++ {
		needs = append(needs, HomeNeed{What: strings.Repeat("é", 400), Room: "roomaaaa"})
	}
	h, pub, _ := newHome(chat.Repos{Linked: true}, HomeActivity{Needs: needs}, nil)
	if err := h.PublishHome(context.Background(), "T1", "U1"); err != nil {
		t.Fatal(err)
	}
	got := pub.text(t)
	if !strings.Contains(got, "and 3 more in the Room UI.") {
		t.Errorf("no N more line:\n%s", got)
	}
	if strings.Contains(got, strings.Repeat("é", homeTextLimit+1)) || !strings.Contains(got, strings.Repeat("é", homeTextLimit)+"...") {
		t.Errorf("text not capped at %d runes", homeTextLimit)
	}
	if n := len(pub.blocks(t)); n > 100 {
		t.Errorf("%d blocks", n)
	}
}

func TestAppHome_UnsafeLinksFallBackOrAreOmitted(t *testing.T) {
	h, pub, _ := newHome(chat.Repos{Linked: true}, HomeActivity{Needs: []HomeNeed{
		{What: "a", URL: "https://evil.example/x>|<!channel", Room: "roomaaaa", Channel: "C1", Thread: "1.2"},
		{What: "b", URL: "http://plain.example", Room: "BAD/ROOM", Channel: "C0123ABC", Thread: "12ab"},
	}}, nil)
	if err := h.PublishHome(context.Background(), "T1", "U1"); err != nil {
		t.Fatal(err)
	}
	got := pub.text(t)
	if strings.Contains(got, "evil") || strings.Contains(got, "plain.example") || strings.Contains(got, "slack.com") || strings.Contains(got, "BAD") {
		t.Errorf("unsafe link kept:\n%s", got)
	}
	if !strings.Contains(got, "<https://rooms.example/r/roomaaaa|Room UI>") {
		t.Errorf("no fallback to the room page:\n%s", got)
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
	if got := pub.text(t); strings.Contains(got, "Linked as") || !strings.Contains(got, "Nothing waits on you") {
		t.Fatalf("view: %s", got)
	}
}

func TestAppHome_ReaderFailureAndNilReaderAreDegraded(t *testing.T) {
	h, pub, _ := newHome(chat.Repos{Linked: true}, HomeActivity{}, errors.New("down"))
	if err := h.PublishHome(context.Background(), "T1", "U1"); err != nil || pub.calls != 1 {
		t.Fatalf("%v %d", err, pub.calls)
	}
	if got := pub.text(t); !strings.Contains(got, "Activity unavailable") || strings.Contains(got, "Nothing waits") {
		t.Fatalf("no degraded note: %s", got)
	}
	h.Reader = nil
	if err := h.PublishHome(context.Background(), "T1", "U1"); err != nil {
		t.Fatal(err)
	}
	if got := pub.text(t); !strings.Contains(got, "Activity unavailable") || strings.Contains(got, "Nothing waits") {
		t.Fatalf("nil reader not degraded: %s", got)
	}
}

func TestClient_PublishViewPostsViewsPublish(t *testing.T) {
	var path, auth, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, auth = r.URL.Path, r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, Token: func() string { return "xoxb-t" }, HC: srv.Client()}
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
	c = &Client{BaseURL: bad.URL, Token: func() string { return "x" }, HC: bad.Client()}
	if err := c.PublishView(context.Background(), "U1", json.RawMessage(`{}`)); err == nil || !strings.Contains(err.Error(), "not_authed") {
		t.Fatalf("err = %v", err)
	}
}

func TestClient_PublishViewNilTokenAndNonJSON429(t *testing.T) {
	if err := (&Client{}).PublishView(context.Background(), "U1", json.RawMessage(`{}`)); err == nil {
		t.Fatal("nil token accepted")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte("slow down"))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, Token: func() string { return "x" }, HC: srv.Client()}
	if err := c.PublishView(context.Background(), "U1", json.RawMessage(`{}`)); err == nil || !strings.Contains(err.Error(), "429") || !strings.Contains(err.Error(), "retry after 30s") {
		t.Fatalf("err = %v", err)
	}
}
