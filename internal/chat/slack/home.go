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
	"regexp"
	"strings"
	"time"

	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/httpx"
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

// HomeNeed is one item waiting on the viewer: the need, plus the Slack thread (channel and thread ts)
// its room is narrated in, when the broker knows one.
type HomeNeed struct {
	What    string
	URL     string
	Room    string
	Channel string
	Thread  string
}

// HomeActivity is what the viewer has open: the needs waiting on them (restricted rooms excluded)
// and their open rooms, restricted stubs included.
type HomeActivity struct {
	Needs []HomeNeed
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
	if repos.Linked && h.Reader == nil {
		degraded = true
	} else if repos.Linked {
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

var (
	homeRoomRE    = regexp.MustCompile(`^[a-z2-7]{8}$`)
	homeChannelRE = regexp.MustCompile(`^[CGD][A-Z0-9]{2,20}$`)
	homeTSRE      = regexp.MustCompile(`^\d+\.\d+$`)
)

func homeSection(text string) map[string]any {
	return map[string]any{"type": "section", "text": map[string]any{"type": "mrkdwn", "text": text}}
}

// homePlain is untrusted text: plain_text renders no formatting, link or mention.
func homePlain(text string) map[string]any {
	return map[string]any{"type": "section", "text": map[string]any{"type": "plain_text", "text": text}}
}

func homeLinks(text string) map[string]any {
	return map[string]any{"type": "context", "elements": []map[string]any{{"type": "mrkdwn", "text": text}}}
}

func homeHeader(text string) map[string]any {
	return map[string]any{"type": "header", "text": map[string]any{"type": "plain_text", "text": text}}
}

// homeBound collapses whitespace and caps the text at homeTextLimit runes.
func homeBound(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > homeTextLimit {
		s = string(r[:homeTextLimit]) + "..."
	}
	return s
}

// homeURL is u when it is safe inside <url|label>: https, a host, and none of < > | or whitespace.
func homeURL(u string) string {
	if !strings.HasPrefix(u, "https://") || len(u) == len("https://") || strings.ContainsAny(u, "<>| \t\r\n") {
		return ""
	}
	return u
}

func (h Home) base() string { return homeURL(strings.TrimSuffix(h.RoomsURL, "/")) }

// roomURL is the Room UI page of a well-formed room id, "" otherwise.
func (h Home) roomURL(room string) string {
	if b := h.base(); b != "" && homeRoomRE.MatchString(room) {
		return b + "/r/" + room
	}
	return ""
}

// link is the Room UI link of an item: its own URL when safe, else the room's page.
func (h Home) link(u, room string) string {
	if v := homeURL(u); v != "" {
		return v
	}
	return h.roomURL(room)
}

// threadURL is the Slack permalink of a well-formed channel and thread ts, "" otherwise.
func homeThreadURL(channel, ts string) string {
	if !homeChannelRE.MatchString(channel) || !homeTSRE.MatchString(ts) {
		return ""
	}
	return "https://slack.com/archives/" + channel + "/p" + strings.Replace(ts, ".", "", 1)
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
	if repos.Login != "" {
		out = append(out, homePlain("Linked as "+homeBound(repos.Login)+" on GitHub."))
	} else {
		out = append(out, homePlain("Linked."))
	}
	if degraded {
		return append(out, homePlain("Activity unavailable just now; reload this tab in a moment."))
	}
	uiLink := ""
	if b := h.base(); b != "" {
		uiLink = "<" + b + "|Room UI>"
	}

	needs := act.Needs
	more := 0
	if len(needs) > homeMaxNeeds {
		needs, more = needs[:homeMaxNeeds], len(needs)-homeMaxNeeds
	}
	out = append(out, homeSection("*Needs you*"))
	if len(needs) == 0 {
		out = append(out, homePlain("Nothing waits on you."))
	}
	for _, n := range needs {
		out = append(out, homePlain("- "+homeBound(n.What)))
		var links []string
		if u := h.link(n.URL, n.Room); u != "" {
			links = append(links, "<"+u+"|Room UI>")
		}
		if u := homeThreadURL(n.Channel, n.Thread); u != "" {
			links = append(links, "<"+u+"|Slack thread>")
		}
		if len(links) > 0 {
			out = append(out, homeLinks(strings.Join(links, " | ")))
		}
	}
	if more > 0 {
		out = append(out, homePlain(fmt.Sprintf("and %d more in the Room UI.", more)))
		if uiLink != "" {
			out = append(out, homeLinks(uiLink))
		}
	}

	var open []HomeRoom
	restricted := 0
	restrictedURL := ""
	for _, r := range act.Rooms {
		if r.Restricted {
			restricted++
			if restrictedURL == "" {
				restrictedURL = h.link(r.URL, r.Room)
			}
		} else if len(open) < homeMaxRooms {
			open = append(open, r)
		}
	}
	out = append(out, homeSection("*Open rooms*"))
	if len(open) == 0 && restricted == 0 {
		out = append(out, homePlain("No open rooms."))
	}
	for _, r := range open {
		name := r.Room
		if r.Title != "" {
			name = r.Title
		}
		out = append(out, homePlain("- "+homeBound(name)))
		if u := h.link(r.URL, r.Room); u != "" {
			out = append(out, homeLinks("<"+u+"|Room UI>"))
		}
	}
	if restricted > 0 {
		out = append(out, homePlain(fmt.Sprintf("%d restricted room(s): open them in the Room UI.", restricted)))
		if u := h.base(); u != "" {
			out = append(out, homeLinks("<"+u+"|Room UI>"))
		}
	}
	return append(out, homePlain("Send me a DM to start a task or ask where one stands."))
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
	if c.Token == nil {
		return errors.New("app home: views.publish: no token source")
	}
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
		if ra := resp.Header.Get("Retry-After"); ra != "" {
			return fmt.Errorf("app home: views.publish answered %d (retry after %ss): %w", resp.StatusCode, ra, err)
		}
		return fmt.Errorf("app home: views.publish answered %d: %w", resp.StatusCode, err)
	}
	if !a.OK {
		return errors.New("app home: views.publish: " + a.Error)
	}
	return nil
}
