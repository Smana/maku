// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"unicode"

	"github.com/Smana/maku/internal/chat"
)

// The App Home dashboard is read-only: it publishes what the viewer's link, needs, open projects
// and open rooms say, links to the Room UI for anything to act on, and never files, decides or
// links anything.
const (
	homeTab         = "home"
	homeMaxNeeds    = 10
	homeMaxProjects = 5
	homeMaxRooms    = 10
	homeMaxBlocks   = 100
	homeTextLimit   = 150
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
	Repository string
	Title      string
	Phase      string
	URL        string
	Restricted bool
}

// HomeNeed is one item waiting on the viewer: the need, its room's repository, plus the Slack
// thread (channel and thread ts) its room is narrated in, when the broker knows one.
type HomeNeed struct {
	Kind       string
	What       string
	URL        string
	Room       string
	Repository string
	PR         int
	Issue      int
	Approve    bool
	Action     string
	Channel    string
	Thread     string
}

// HomeProject is one open project visible to the viewer. A Restricted project carries only its id
// and URL (Lock 3).
type HomeProject struct {
	ID               string
	Title            string
	Repository       string
	Done             int
	Total            int
	NeedsYou         int
	SpentMicroUSD    int64
	ApprovedMicroUSD int64
	URL              string
	Restricted       bool
}

// HomeActivity is what the viewer has open: the needs waiting on them (restricted rooms excluded),
// their open projects, and their open rooms, restricted stubs included. NeedsMore counts the needs
// the reader left off its list and RestrictedCount every restricted room, listed or not. Unlinked
// is a viewer the broker no longer reads as linked (a deactivated person), whatever the link status
// said.
type HomeActivity struct {
	Needs           []HomeNeed
	Projects        []HomeProject
	Rooms           []HomeRoom
	NeedsMore       int
	RestrictedCount int
	Unlinked        bool
}

// homeBroker is the broker's App Home read (GET /api/chat/home); chat.Broker has it.
type homeBroker interface {
	Home(ctx context.Context, team, user string) (chat.Home, error)
}

// BrokerHome is HomeReader over the broker's /api/chat/home: one delegated read of the linked
// viewer's needs, open projects and open rooms, Lock 3's stubs included.
type BrokerHome struct {
	Broker homeBroker
}

// HomeActivity reads the viewer's activity. A person the broker answers linked:false (deactivated
// since the link) is Unlinked: the view then shows the unlinked words, and lists nothing.
func (b BrokerHome) HomeActivity(ctx context.Context, team, user string) (HomeActivity, error) {
	h, err := b.Broker.Home(ctx, team, user)
	if err != nil {
		return HomeActivity{}, err
	}
	if !h.Linked {
		return HomeActivity{Unlinked: true}, nil
	}
	out := HomeActivity{NeedsMore: h.NeedsMore, RestrictedCount: h.RestrictedCount}
	for _, n := range h.Needs {
		out.Needs = append(out.Needs, HomeNeed{
			Kind:       n.Kind,
			What:       n.What,
			URL:        n.URL,
			Room:       n.Room,
			Repository: n.Repository,
			PR:         n.PR,
			Issue:      n.Issue,
			Approve:    n.Approve,
			Action:     n.Action.Label,
			Channel:    n.Channel,
			Thread:     n.Thread,
		})
	}
	for _, p := range h.Projects {
		out.Projects = append(out.Projects, HomeProject{
			ID:               p.ID,
			Title:            p.Title,
			Repository:       p.Repository,
			Done:             p.Done,
			Total:            p.Total,
			NeedsYou:         p.NeedsYou,
			SpentMicroUSD:    p.SpentMicroUSD,
			ApprovedMicroUSD: p.ApprovedMicroUSD,
			URL:              p.URL,
			Restricted:       p.Restricted,
		})
	}
	for _, r := range h.Rooms {
		out.Rooms = append(out.Rooms, HomeRoom{
			Room:       r.Room,
			Repository: r.Repository,
			Title:      r.Title,
			Phase:      r.Phase,
			URL:        r.URL,
			Restricted: r.Restricted,
		})
	}
	return out, nil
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
	if act.Unlinked {
		repos, act = chat.Repos{}, HomeActivity{}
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
	homeCLITailRE = regexp.MustCompile(`,?\s*or run ` + "`[^`]*`?")
)

var homeMrkdwnReplacer = strings.NewReplacer(
	"&", "&amp;",
	"<", "&lt;",
	">", "&gt;",
	"*", "∗",
	"_", "＿",
	"~", "∼",
	"`", "'",
)

func homeSection(text string) map[string]any {
	return map[string]any{"type": "section", "text": map[string]any{"type": "mrkdwn", "text": text}}
}

func homeSectionWithAccessory(text string, accessory map[string]any) map[string]any {
	b := map[string]any{"type": "section", "text": map[string]any{"type": "mrkdwn", "text": text}}
	if accessory != nil {
		b["accessory"] = accessory
	}
	return b
}

// homePlain is untrusted text: plain_text renders no formatting, link or mention.
func homePlain(text string) map[string]any {
	return map[string]any{"type": "section", "text": map[string]any{"type": "plain_text", "text": text}}
}

func homePlainWithAccessory(text string, accessory map[string]any) map[string]any {
	b := map[string]any{"type": "section", "text": map[string]any{"type": "plain_text", "text": text}}
	if accessory != nil {
		b["accessory"] = accessory
	}
	return b
}

func homeLinkButton(actionID, label, u string) map[string]any {
	return map[string]any{
		"type":      "button",
		"action_id": actionID,
		"text":      map[string]any{"type": "plain_text", "text": label},
		"url":       u,
	}
}

func homeDivider() map[string]any {
	return map[string]any{"type": "divider"}
}

func homeLinks(text string) map[string]any {
	return map[string]any{"type": "context", "elements": []map[string]any{{"type": "mrkdwn", "text": text}}}
}

func homeContextPlain(text string) map[string]any {
	return map[string]any{"type": "context", "elements": []map[string]any{{"type": "plain_text", "text": text}}}
}

func homeHeader(text string) map[string]any {
	return map[string]any{"type": "header", "text": map[string]any{"type": "plain_text", "text": text}}
}

// homeBound strips control and format runes, collapses whitespace and caps the text at
// homeTextLimit runes.
func homeBound(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			return ' '
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > homeTextLimit {
		s = string(r[:homeTextLimit]) + "..."
	}
	return s
}

// homeMrkdwn neutralizes untrusted text for safe inclusion inside Slack mrkdwn: bounded to one
// line, with &, <, >, *, _, ~ and ` escaped so untrusted titles, repo names or descriptions can
// never inject mentions, links or broken formatting.
func homeMrkdwn(s string) string {
	return homeMrkdwnReplacer.Replace(homeBound(s))
}

// homeCleanNeed turns a needs/v1 item into a concise, human-readable line with no raw or
// half-truncated CLI command tails (such as ", or run `gh api ...").
func homeCleanNeed(n HomeNeed) string {
	what := strings.TrimSpace(n.What)
	if n.PR > 0 && !strings.HasPrefix(what, "first ") {
		switch {
		case n.Approve || strings.Contains(what, "gh api"):
			return fmt.Sprintf("PR #%d · approve the head you read on the PR page", n.PR)
		case n.Kind == "merge" && strings.Contains(what, "gh pr merge"):
			return fmt.Sprintf("PR #%d · merge with bypass rules on the PR page", n.PR)
		case n.Kind == "review" && (what == "" || strings.HasPrefix(what, "a maintainer reviews PR #")):
			return fmt.Sprintf("PR #%d · review requested", n.PR)
		}
	}
	cleaned := strings.TrimSpace(homeCLITailRE.ReplaceAllString(what, ""))
	cleaned = strings.TrimSpace(strings.TrimRight(cleaned, ",;:"))
	if cleaned != "" {
		return cleaned
	}
	if action := strings.TrimSpace(n.Action); action != "" {
		return action
	}
	if n.PR > 0 {
		return fmt.Sprintf("PR #%d", n.PR)
	}
	if n.Issue > 0 {
		return fmt.Sprintf("Issue #%d", n.Issue)
	}
	return "Action needed"
}

func homeRepoShort(repo string) string {
	if _, name, ok := strings.Cut(repo, "/"); ok && name != "" {
		return name
	}
	return repo
}

// homeURL is u when it is safe inside <url|label> or a button url: https, a host, and none of < > | or whitespace.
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

// projectURL is the Room UI project page of a well-formed project id, "" otherwise.
func (h Home) projectURL(id string) string {
	if b := h.base(); b != "" && homeRoomRE.MatchString(id) {
		return b + "/projects/" + id
	}
	return ""
}

// projectLink is the Room UI link of a project: its own URL when safe, else its project page.
func (h Home) projectLink(u, id string) string {
	if v := homeURL(u); v != "" {
		return v
	}
	return h.projectURL(id)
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
		// Linking may not work for this person (a deactivated account reads as unlinked): the words say
		// how to start, never that it will succeed.
		msg := "Maku has no active GitHub link for your Slack account. To start linking, send me `link` in a DM. " +
			"If you linked it before, it may no longer be active: ask your Maku admin."
		if degraded {
			msg = "Maku could not read your link status just now. Reload this tab in a moment, or send me `link` in a DM."
		}
		return append(out, homeSection(msg))
	}
	base := h.base()
	var openMakuBtn map[string]any
	if base != "" {
		openMakuBtn = homeLinkButton("home_open_maku", "Open Maku", base)
	}
	identity := "Linked."
	if repos.Login != "" {
		identity = "Linked as " + homeBound(repos.Login) + " on GitHub."
	}
	out = append(out, homePlainWithAccessory(identity, openMakuBtn))
	if degraded {
		return append(out, homeDivider(), homePlain("Activity unavailable just now; reload this tab in a moment."))
	}
	out = append(out, homeDivider())

	needs := act.Needs
	more := max(act.NeedsMore, 0)
	if len(needs) > homeMaxNeeds {
		needs, more = needs[:homeMaxNeeds], more+len(needs)-homeMaxNeeds
	}
	if len(needs) > 0 {
		out = append(out, homeSection(fmt.Sprintf("*Needs you (%d)*", len(needs)+more)))
	} else {
		out = append(out, homeSection("*Needs you*"), homeContextPlain("Nothing waits on you."))
	}
	for i, n := range needs {
		text := "*" + homeMrkdwn(homeCleanNeed(n)) + "*"
		var sub []string
		if n.Repository != "" {
			sub = append(sub, homeMrkdwn(n.Repository))
		}
		if homeRoomRE.MatchString(n.Room) {
			sub = append(sub, n.Room)
		}
		if len(sub) > 0 {
			text += "\n" + strings.Join(sub, " · ")
		}
		var btn map[string]any
		if u := h.link(n.URL, n.Room); u != "" {
			btn = homeLinkButton(fmt.Sprintf("home_open_need_%d", i), "Open room", u)
		}
		out = append(out, homeSectionWithAccessory(text, btn))
		if tu := homeThreadURL(n.Channel, n.Thread); tu != "" {
			out = append(out, homeLinks("<"+tu+"|Slack thread>"))
		}
	}
	if more > 0 {
		line := fmt.Sprintf("and %d more in the Room UI.", more)
		if base != "" {
			out = append(out, homeLinks(line+" · <"+base+"|Room UI>"))
		} else {
			out = append(out, homeContextPlain(line))
		}
	}

	if len(act.Projects) > 0 {
		var openProjects []HomeProject
		restrictedProjects := 0
		for _, p := range act.Projects {
			if p.Restricted {
				restrictedProjects++
			} else if len(openProjects) < homeMaxProjects {
				openProjects = append(openProjects, p)
			}
		}
		out = append(out, homeDivider(), homeSection("*Open projects*"))
		for i, p := range openProjects {
			title := p.Title
			if title == "" {
				title = p.ID
			}
			meta := []string{fmt.Sprintf("%d/%d done", p.Done, p.Total)}
			switch {
			case p.ApprovedMicroUSD > 0:
				meta = append(meta, fmt.Sprintf("%s of %s", slackDollars(p.SpentMicroUSD), slackDollars(p.ApprovedMicroUSD)))
			case p.SpentMicroUSD > 0:
				meta = append(meta, slackDollars(p.SpentMicroUSD))
			}
			if p.NeedsYou > 0 {
				meta = append(meta, fmt.Sprintf("%d needs you", p.NeedsYou))
			}
			if p.Repository != "" {
				meta = append(meta, homeMrkdwn(homeRepoShort(p.Repository)))
			}
			text := "*" + homeMrkdwn(title) + "*\n" + strings.Join(meta, " · ")
			var btn map[string]any
			if u := h.projectLink(p.URL, p.ID); u != "" {
				btn = homeLinkButton(fmt.Sprintf("home_open_project_%d", i), "Open", u)
			}
			out = append(out, homeSectionWithAccessory(text, btn))
		}
		if restrictedProjects > 0 {
			line := fmt.Sprintf("%d restricted project(s): open them in the Room UI.", restrictedProjects)
			if base != "" {
				out = append(out, homeLinks(line+" · <"+base+"|Room UI>"))
			} else {
				out = append(out, homeContextPlain(line))
			}
		}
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
	restricted = max(restricted, act.RestrictedCount)
	out = append(out, homeDivider())
	if len(open) > 0 {
		out = append(out, homeSection(fmt.Sprintf("*Open rooms (%d)*", len(open))))
	} else {
		out = append(out, homeSection("*Open rooms*"))
	}
	if len(open) == 0 && restricted == 0 {
		out = append(out, homeContextPlain("No open rooms."))
	}
	for i, r := range open {
		name := r.Title
		if name == "" {
			name = r.Room
		}
		text := "*" + homeMrkdwn(name) + "*"
		var meta []string
		if r.Repository != "" {
			meta = append(meta, homeMrkdwn(r.Repository))
		}
		if r.Phase != "" {
			meta = append(meta, homeMrkdwn(r.Phase))
		}
		if len(meta) > 0 {
			text += "\n" + strings.Join(meta, " · ")
		}
		var btn map[string]any
		if u := h.link(r.URL, r.Room); u != "" {
			btn = homeLinkButton(fmt.Sprintf("home_open_room_%d", i), "Open", u)
		}
		out = append(out, homeSectionWithAccessory(text, btn))
	}
	if restricted > 0 {
		line := fmt.Sprintf("%d restricted room(s): open them in the Room UI.", restricted)
		if base != "" {
			out = append(out, homeLinks(line+" · <"+base+"|Room UI>"))
		} else {
			out = append(out, homeContextPlain(line))
		}
	}

	footer := []map[string]any{
		homeDivider(),
		homeContextPlain("Send me a DM to start a task or ask where one stands."),
	}
	return capHomeBlocks(out, footer)
}

// capHomeBlocks ensures the published App Home stays within Slack's 100-block maximum while
// keeping the footer intact and avoiding a trailing duplicate divider.
func capHomeBlocks(body, footer []map[string]any) []map[string]any {
	maxBody := homeMaxBlocks - len(footer)
	if len(body) > maxBody {
		body = body[:maxBody]
		for len(body) > 0 && body[len(body)-1]["type"] == "divider" {
			body = body[:len(body)-1]
		}
	}
	return append(body, footer...)
}
