// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/httpx"
	"github.com/Smana/maku/internal/summary"
)

// The App Home dashboard is read-only: it publishes what the viewer's link, needs and open rooms
// say, links to the Room UI for anything to act on, and never files, decides or links anything.
const (
	homeTab       = "home"
	homeMaxNeeds  = 10
	homeMaxRooms  = 10
	homeTextLimit = 150
)

// homePublisher is views.publish, the one Slack call the Home makes.
type homePublisher interface {
	PublishView(ctx context.Context, userID string, view json.RawMessage) error
}

// homeRepos is the broker's link status read; chat.Broker has it.
type homeRepos interface {
	Repos(ctx context.Context, user string) (chat.Repos, error)
}

// HomeRoom is one open room of the viewer's. A Restricted room carries only its id and the Room UI
// link: the broker answers an internal room as {room, restricted, url} and nothing else (CD26).
type HomeRoom struct {
	Room       string
	Title      string
	URL        string
	Restricted bool
}

// HomeActivity is what the viewer has open: the needs waiting on them (restricted rooms excluded)
// and their open rooms, restricted stubs included.
type HomeActivity struct {
	Needs []summary.Need
	Rooms []HomeRoom
}

// HomeReader reads one linked viewer's activity from the broker. The App's sponsored principal
// reads needs per room, never per login, so the broker call behind this is the wiring's to supply.
type HomeReader interface {
	HomeActivity(ctx context.Context, team, user string) (HomeActivity, error)
}

// Home publishes the App Home tab.
type Home struct {
	Repos     homeRepos
	Reader    HomeReader
	Publisher homePublisher
	RoomsURL  string
	Logger    *slog.Logger
}

// HandleOpened is the app_home_opened event: only the home tab is published, the messages tab is
// ignored.
func (h Home) HandleOpened(ctx context.Context, team, user, tab string) error {
	if tab != homeTab {
		return nil
	}
	return h.PublishHome(ctx, team, user)
}

// PublishHome builds the viewer's Home and publishes it. A broker that cannot answer degrades the
// view to what it did learn; only a failed views.publish is an error.
func (h Home) PublishHome(ctx context.Context, team, user string) error {
	repos, err := h.Repos.Repos(ctx, user)
	if err != nil {
		h.log().WarnContext(ctx, "app home: link status unreadable", "err", err)
		repos = chat.Repos{}
	}
	var (
		act      HomeActivity
		degraded = err != nil
	)
	if repos.Linked && h.Reader != nil {
		if act, err = h.Reader.HomeActivity(ctx, team, user); err != nil {
			h.log().WarnContext(ctx, "app home: activity unreadable", "err", err)
			act, degraded = HomeActivity{}, true
		}
	}
	view, err := json.Marshal(map[string]any{"type": "home", "blocks": h.blocks(repos, act, degraded)})
	if err != nil {
		return fmt.Errorf("app home: %w", err)
	}
	return h.Publisher.PublishView(ctx, user, view)
}

func (h Home) log() *slog.Logger {
	if h.Logger != nil {
		return h.Logger
	}
	return slog.New(slog.DiscardHandler)
}

func homeSection(text string) map[string]any {
	return map[string]any{"type": "section", "text": map[string]any{"type": "mrkdwn", "text": text}}
}

func homeHeader(text string) map[string]any {
	return map[string]any{"type": "header", "text": map[string]any{"type": "plain_text", "text": text}}
}

// homeInert escapes Slack's three control characters and bounds the text: needs and titles are
// untrusted.
func homeInert(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > homeTextLimit {
		s = string(r[:homeTextLimit]) + "..."
	}
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

func (h Home) roomURL(room string) string {
	return strings.TrimSuffix(h.RoomsURL, "/") + "/r/" + room
}

func (h Home) blocks(repos chat.Repos, act HomeActivity, degraded bool) []map[string]any {
	out := []map[string]any{homeHeader("Maku")}
	if !repos.Linked {
		msg := "Your Slack account is not linked to GitHub yet. Send me the message `link` in a DM and open the page it answers to link it."
		if degraded {
			msg = "Maku could not read your link status just now. Reload this tab in a moment, or send me `link` in a DM."
		}
		return append(out, homeSection(msg))
	}
	who := "Linked."
	if repos.Login != "" {
		who = "Linked as `" + homeInert(repos.Login) + "` on GitHub."
	}
	out = append(out, homeSection(who))
	if degraded {
		out = append(out, homeSection("_Your tasks could not be read just now; reload this tab in a moment._"))
	}

	needs := act.Needs
	more := 0
	if len(needs) > homeMaxNeeds {
		needs, more = needs[:homeMaxNeeds], len(needs)-homeMaxNeeds
	}
	out = append(out, homeSection("*Needs you*"))
	if len(needs) == 0 {
		out = append(out, homeSection("Nothing waits on you."))
	}
	for _, n := range needs {
		line := "- " + homeInert(n.What)
		if n.URL != "" {
			line += " (<" + n.URL + "|open>)"
		} else if n.Room != "" {
			line += " (<" + h.roomURL(n.Room) + "|room>)"
		}
		out = append(out, homeSection(line))
	}
	if more > 0 {
		out = append(out, homeSection(fmt.Sprintf("_and %d more in the <%s|Room UI>._", more, strings.TrimSuffix(h.RoomsURL, "/"))))
	}

	var open []HomeRoom
	restricted := 0
	for _, r := range act.Rooms {
		if r.Restricted {
			restricted++
		} else if len(open) < homeMaxRooms {
			open = append(open, r)
		}
	}
	out = append(out, homeSection("*Open rooms*"))
	if len(open) == 0 && restricted == 0 {
		out = append(out, homeSection("No open rooms."))
	}
	for _, r := range open {
		name := r.Room
		if r.Title != "" {
			name = homeInert(r.Title)
		}
		url := r.URL
		if url == "" {
			url = h.roomURL(r.Room)
		}
		out = append(out, homeSection("- <"+url+"|"+name+">"))
	}
	if restricted > 0 {
		out = append(out, homeSection(fmt.Sprintf("%d restricted room(s): open them in the <%s|Room UI>.", restricted, strings.TrimSuffix(h.RoomsURL, "/"))))
	}
	return append(out, homeSection("_Send me a DM to start a task or ask where one stands._"))
}

// HomeClient is views.publish over httpx; Token is read at use, so a rotated Secret applies.
type HomeClient struct {
	BaseURL string // https://slack.com/api/ when empty
	Token   func() string
	HC      *http.Client // httpx.New in production
}

// PublishView publishes view as userID's Home tab.
func (c HomeClient) PublishView(ctx context.Context, userID string, view json.RawMessage) error {
	body, err := json.Marshal(map[string]any{"user_id": userID, "view": view})
	if err != nil {
		return err
	}
	base := c.BaseURL
	if base == "" {
		base = slackAPI
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(base, "/")+"/views.publish", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("Authorization", "Bearer "+c.Token())
	hc := c.HC
	if hc == nil {
		hc = httpx.New(10*time.Second, nil)
	}
	resp, err := hc.Do(req) //nolint:gosec // G704: the URL is the configured base plus a constant method
	if err != nil {
		return fmt.Errorf("app home: views.publish: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := httpx.ReadBody(resp.Body, maxSlackReply)
	if err != nil {
		return fmt.Errorf("app home: views.publish reply: %w", err)
	}
	var a struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return fmt.Errorf("app home: views.publish answered %d: %w", resp.StatusCode, err)
	}
	if !a.OK {
		return errors.New("app home: views.publish: " + a.Error)
	}
	return nil
}
