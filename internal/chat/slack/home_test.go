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

// homeBlock is a decoded block: its type, text, accessory button, and context elements.
type homeBlock struct {
	Type string `json:"type"`
	Text *struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"text"`
	Accessory *struct {
		Type     string `json:"type"`
		ActionID string `json:"action_id"`
		URL      string `json:"url"`
		Text     *struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"text"`
	} `json:"accessory"`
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

// buttonURLs returns every accessory URL button label->url in the view.
func (f *homeFakePub) buttonURLs(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, b := range f.blocks(t) {
		if b.Accessory != nil && b.Accessory.Type == "button" {
			if b.Accessory.ActionID == "" || b.Accessory.Text == nil || b.Accessory.Text.Type != "plain_text" {
				t.Errorf("malformed URL button accessory: %+v", b.Accessory)
			}
			out[b.Accessory.ActionID] = b.Accessory.URL
		}
	}
	return out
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

func TestAppHome_LinkedUserShowsNeedsProjectsAndRooms(t *testing.T) {
	var rooms []HomeRoom
	for i := 0; i < 12; i++ {
		id := "roomaaa" + string(rune('a'+i))
		rooms = append(rooms, HomeRoom{Room: id, Repository: "Smana/maku", Title: "Task " + string(rune('a'+i)), Phase: "Running"})
	}
	rooms = append(rooms, HomeRoom{Room: "secretrm", Restricted: true, URL: "https://rooms.example/r/secretrm"})
	h, pub, _ := newHome(chat.Repos{Linked: true, Login: "octocat"}, HomeActivity{
		Needs: []HomeNeed{{
			What:       "Answer <@U9> *now* _soon_ ~later~ `cmd` & more",
			URL:        "https://rooms.example/r/roomaaaa",
			Room:       "roomaaaa",
			Repository: "Smana/maku",
			Channel:    "C0123ABC",
			Thread:     "1700000000.000100",
		}},
		Projects: []HomeProject{
			{
				ID:               "k3f7a2qz",
				Title:            "Auth <!channel> *rollout*",
				Repository:       "Smana/maku",
				Done:             3,
				Total:            5,
				NeedsYou:         2,
				SpentMicroUSD:    4_250_000,
				ApprovedMicroUSD: 10_000_000,
				URL:              "https://rooms.example/projects/k3f7a2qz",
			},
			{ID: "m4g7b3ra", Restricted: true, URL: "https://rooms.example/projects/m4g7b3ra"},
		},
		Rooms: rooms,
	}, nil)
	if err := h.HandleOpened(context.Background(), "T1", "U1", "home"); err != nil {
		t.Fatal(err)
	}
	blocks := pub.blocks(t)
	got := pub.text(t)
	for _, want := range []string{
		"Linked as octocat on GitHub.",
		"*Needs you (1)*",
		"*Answer &lt;@U9&gt; ∗now∗ ＿soon＿ ∼later∼ 'cmd' &amp; more*\nSmana/maku · roomaaaa",
		"<https://slack.com/archives/C0123ABC/p1700000000000100|Slack thread>",
		"*Open projects*",
		"*Auth &lt;!channel&gt; ∗rollout∗*\n3/5 done · $4.25 of $10.00 · 2 needs you · maku",
		"1 restricted project(s): open them in the Room UI.",
		"*Open rooms (10)*",
		"*Task j*\nSmana/maku · Running",
		"1 restricted room(s): open them in the Room UI.",
		"<https://rooms.example|Room UI>",
		"Send me a DM to start a task or ask where one stands.",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("view lacks %q:\n%s", want, got)
		}
	}
	for _, leak := range []string{"Task k", "secretrm", "m4g7b3ra", "<@U9>", "<!channel>"} {
		if strings.Contains(got, leak) {
			t.Errorf("unexpected leak or raw mention %q:\n%s", leak, got)
		}
	}
	// Identity row is plain_text with Open Maku button accessory.
	if blocks[0].Type != "header" || blocks[1].Type != "section" || blocks[1].Text == nil || blocks[1].Text.Type != "plain_text" {
		t.Fatalf("unexpected top blocks: %+v %+v", blocks[0], blocks[1])
	}
	btns := pub.buttonURLs(t)
	for id, wantURL := range map[string]string{
		"home_open_maku":      "https://rooms.example",
		"home_open_need_0":    "https://rooms.example/r/roomaaaa",
		"home_open_project_0": "https://rooms.example/projects/k3f7a2qz",
		"home_open_room_0":    "https://rooms.example/r/roomaaaa",
	} {
		if btns[id] != wantURL {
			t.Errorf("button %s url = %q, want %q", id, btns[id], wantURL)
		}
	}
	if n := len(blocks); n > homeMaxBlocks {
		t.Errorf("%d blocks, want <= %d", n, homeMaxBlocks)
	}
}

func TestAppHome_CleansRawCLICommandsInNeeds(t *testing.T) {
	h, pub, _ := newHome(chat.Repos{Linked: true, Login: "dev"}, HomeActivity{
		Needs: []HomeNeed{
			{
				Kind:       "merge",
				PR:         48,
				Approve:    true,
				What:       "a maintainer approves PR #48: approve the head you read on the PR page, or run `gh api repos/Smana/maku/pulls/48/reviews -f commit_id=abc1234 -f event=APPROVE`; the merger merges that head",
				Room:       "3kq7x2ma",
				Repository: "Smana/maku",
				URL:        "https://github.com/Smana/maku/pull/48",
			},
			{
				Kind:       "merge",
				PR:         49,
				What:       "a maintainer with admin on Smana/maku merges PR #49: the ruleset blocks a plain merge, so tick \"bypass rules\" on the PR page, or run `gh pr merge 49 --squash --admin --repo Smana/maku`",
				Room:       "3kq7x2mb",
				Repository: "Smana/maku",
			},
			{
				Kind: "review",
				PR:   50,
				What: "a maintainer reviews PR #50: the head is yours to read and the merge follows your review",
				Room: "3kq7x2mc",
			},
			{
				// Pre-truncated mid-backtick CLI tail with no PR number set.
				What: "approve the head you read on the PR page, or run `gh api repos/Smana/maku/pulls/51/reviews -f commit_id=ab...",
				Room: "3kq7x2md",
			},
		},
	}, nil)
	if err := h.PublishHome(context.Background(), "T1", "U1"); err != nil {
		t.Fatal(err)
	}
	got := pub.text(t)
	for _, forbidden := range []string{"gh api", "gh pr merge", "commit_id=", "`"} {
		if strings.Contains(got, forbidden) {
			t.Errorf("raw CLI text %q leaked into App Home:\n%s", forbidden, got)
		}
	}
	for _, want := range []string{
		"*PR #48 · approve the head you read on the PR page*",
		"*PR #49 · merge with bypass rules on the PR page*",
		"*PR #50 · review requested*",
		"*approve the head you read on the PR page*",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing cleaned need %q:\n%s", want, got)
		}
	}
}

func TestAppHome_OmitsProjectsSectionWhenEmpty(t *testing.T) {
	h, pub, _ := newHome(chat.Repos{Linked: true, Login: "dev"}, HomeActivity{}, nil)
	if err := h.PublishHome(context.Background(), "T1", "U1"); err != nil {
		t.Fatal(err)
	}
	got := pub.text(t)
	if strings.Contains(got, "Open projects") {
		t.Errorf("projects section should be omitted when empty:\n%s", got)
	}
	if !strings.Contains(got, "Nothing waits on you.") || !strings.Contains(got, "No open rooms.") {
		t.Errorf("missing empty states:\n%s", got)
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
	if !strings.Contains(got, "*Needs you (13)*") || !strings.Contains(got, "and 3 more in the Room UI.") {
		t.Errorf("no N more line:\n%s", got)
	}
	if strings.Contains(got, strings.Repeat("é", homeTextLimit+1)) || !strings.Contains(got, strings.Repeat("é", homeTextLimit)+"...") {
		t.Errorf("text not capped at %d runes", homeTextLimit)
	}
	if n := len(pub.blocks(t)); n > homeMaxBlocks {
		t.Errorf("%d blocks", n)
	}
}

func TestAppHome_UnsafeLinksFallBackOrAreOmitted(t *testing.T) {
	h, pub, _ := newHome(chat.Repos{Linked: true}, HomeActivity{
		Needs: []HomeNeed{
			{What: "a", URL: "https://evil.example/x>|<!channel", Room: "roomaaaa", Channel: "C1", Thread: "1.2"},
			{What: "b", URL: "http://plain.example", Room: "BAD/ROOM", Channel: "C0123ABC", Thread: "12ab"},
		},
		Projects: []HomeProject{
			{ID: "k3f7a2qz", Title: "Proj", URL: "javascript:alert(1)", Done: 1, Total: 2},
		},
	}, nil)
	if err := h.PublishHome(context.Background(), "T1", "U1"); err != nil {
		t.Fatal(err)
	}
	got := pub.text(t)
	if strings.Contains(got, "evil") || strings.Contains(got, "plain.example") || strings.Contains(got, "slack.com") || strings.Contains(got, "BAD") || strings.Contains(got, "javascript:") {
		t.Errorf("unsafe link kept:\n%s", got)
	}
	btns := pub.buttonURLs(t)
	if btns["home_open_need_0"] != "https://rooms.example/r/roomaaaa" {
		t.Errorf("no fallback to the room page: %+v", btns)
	}
	if _, ok := btns["home_open_need_1"]; ok {
		t.Errorf("invalid room should have no button: %+v", btns)
	}
	if btns["home_open_project_0"] != "https://rooms.example/projects/k3f7a2qz" {
		t.Errorf("no fallback to the project page: %+v", btns)
	}
}

func TestCapHomeBlocksEnforcesSlack100BlockLimit(t *testing.T) {
	var body []map[string]any
	for i := 0; i < 120; i++ {
		body = append(body, homeSection("item"))
	}
	body[97] = homeDivider()
	footer := []map[string]any{homeDivider(), homeContextPlain("footer")}
	got := capHomeBlocks(body, footer)
	if len(got) > homeMaxBlocks {
		t.Fatalf("len = %d, want <= %d", len(got), homeMaxBlocks)
	}
	if got[len(got)-1]["type"] != "context" || got[len(got)-2]["type"] != "divider" {
		t.Fatalf("footer lost: %+v", got[len(got)-2:])
	}
	if got[len(got)-3]["type"] == "divider" {
		t.Fatalf("duplicate divider before footer")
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
