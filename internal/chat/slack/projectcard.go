// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/projectwire"
	"github.com/Smana/maku/internal/webhook"
)

// Live Project cards in Slack (Slack v6, D11):
//   - project.updated ID-only webhooks schedule a 5-second debounced refresh per (channel, project)
//     across configured channels serving the umbrella repository with projectCards enabled.
//   - Each refresh reads GET /api/chat/projects/{id} (respecting Lock 3), checks
//     GET /api/chat/project-cards for the single existing card message, and posts or edits it in
//     place (chat.update), persisting the message id via PUT /api/chat/project-cards.
//   - @maku project <id|owner/name#N> in any served channel or DM posts the current Project card on
//     demand without creating a channel card binding.

const (
	projectCardEventType     = "maku_project_card"
	defaultProjectCardWait   = 5 * time.Second
	projectCardRefreshBound  = 30 * time.Second
	maxProjectCardPending    = 256
	maxProjectCardConcurrent = 4
	projectCardMaxMembers    = 15
	maxProjectSectionChars   = 2900

	projectUsageLine       = "Usage: `@maku project <8-char-id | owner/name#N>`."
	projectNotFoundLine    = "No visible project found for that reference."
	projectUnavailableLine = "The project could not be read just now; try again in a minute."
)

// ProjectCardRecorder counts slack_project_cards_total{outcome}; a Recorder that does not
// implement it skips this family.
type ProjectCardRecorder interface {
	ProjectCard(ctx context.Context, outcome string)
}

func (a *App) projectCardCount(ctx context.Context, outcome string) {
	if r, ok := a.Metrics.(ProjectCardRecorder); ok {
		r.ProjectCard(ctx, outcome)
	}
}

type projectCardMeta struct {
	Project string `json:"project"`
}

// projectCardDebouncer coalesces project.updated refreshes per (channel, project) with a bounded
// concurrency semaphore and deterministic shutdown in App.Wait.
type projectCardDebouncer struct {
	mu      sync.Mutex
	stopped bool
	stopCh  chan struct{}
	pending map[string]*projectDebounceSlot
	cancels map[*context.CancelFunc]struct{}
	sem     chan struct{}
	wg      sync.WaitGroup
}

type projectDebounceSlot struct {
	reset chan struct{}
	dirty bool
}

func (d *projectCardDebouncer) initLocked() {
	if d.stopCh == nil {
		d.stopCh = make(chan struct{})
	}
	if d.pending == nil {
		d.pending = make(map[string]*projectDebounceSlot)
	}
	if d.cancels == nil {
		d.cancels = make(map[*context.CancelFunc]struct{})
	}
	if d.sem == nil {
		d.sem = make(chan struct{}, maxProjectCardConcurrent)
	}
}

func (d *projectCardDebouncer) stop() {
	d.mu.Lock()
	var toCancel []context.CancelFunc
	if !d.stopped {
		d.stopped = true
		if d.stopCh == nil {
			d.stopCh = make(chan struct{})
		}
		close(d.stopCh)
		for fn := range d.cancels {
			toCancel = append(toCancel, *fn)
		}
		clear(d.cancels)
	}
	d.mu.Unlock()
	for _, cancel := range toCancel {
		cancel()
	}
}

func (d *projectCardDebouncer) deleteSlot(key string, slot *projectDebounceSlot) {
	d.mu.Lock()
	if d.pending[key] == slot {
		delete(d.pending, key)
	}
	d.mu.Unlock()
}

// schedule coalesces refreshes for key over delay and runs fn under a bounded semaphore.
func (d *projectCardDebouncer) schedule(ctx context.Context, key string, delay time.Duration, after func(time.Duration) <-chan time.Time, fn func(context.Context)) {
	d.mu.Lock()
	if d.stopped {
		d.mu.Unlock()
		return
	}
	d.initLocked()
	if slot, ok := d.pending[key]; ok {
		slot.dirty = true
		select {
		case slot.reset <- struct{}{}:
		default:
		}
		d.mu.Unlock()
		return
	}
	if len(d.pending) >= maxProjectCardPending {
		d.mu.Unlock()
		return
	}
	slot := &projectDebounceSlot{reset: make(chan struct{}, 1)}
	d.pending[key] = slot
	stopCh := d.stopCh
	sem := d.sem
	bctx := context.WithoutCancel(ctx)
	d.wg.Add(1)
	d.mu.Unlock()

	go func() {
		defer d.wg.Done()
		for {
			if !waitDebounce(stopCh, slot.reset, delay, after) {
				d.deleteSlot(key, slot)
				return
			}
			d.mu.Lock()
			if d.stopped {
				delete(d.pending, key)
				d.mu.Unlock()
				return
			}
			slot.dirty = false
			d.mu.Unlock()

			select {
			case <-stopCh:
				d.deleteSlot(key, slot)
				return
			case sem <- struct{}{}:
			}

			rctx, cancel := context.WithTimeout(bctx, projectCardRefreshBound)
			d.mu.Lock()
			if d.stopped {
				delete(d.pending, key)
				d.mu.Unlock()
				cancel()
				<-sem
				return
			}
			d.cancels[&cancel] = struct{}{}
			d.mu.Unlock()

			fn(rctx)

			d.mu.Lock()
			delete(d.cancels, &cancel)
			done := d.stopped || !slot.dirty
			if done {
				delete(d.pending, key)
			} else {
				// Drain any reset queued while fn ran so the follow-up waitDebounce starts cleanly.
				select {
				case <-slot.reset:
				default:
				}
			}
			d.mu.Unlock()
			cancel()
			<-sem

			if done {
				return
			}
		}
	}()
}

// waitDebounce waits for delay after the most recent reset signal, returning false if stopCh closes.
func waitDebounce(stopCh <-chan struct{}, reset <-chan struct{}, delay time.Duration, after func(time.Duration) <-chan time.Time) bool {
	if after != nil {
		ch := after(delay)
		for {
			select {
			case <-stopCh:
				return false
			case <-reset:
				ch = after(delay)
			case <-ch:
				return true
			}
		}
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	for {
		select {
		case <-stopCh:
			return false
		case <-reset:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(delay)
		case <-timer.C:
			return true
		}
	}
}

func (a *App) projectCardDelay() time.Duration {
	if a.ProjectCardDebounce > 0 {
		return a.ProjectCardDebounce
	}
	return defaultProjectCardWait
}

// projectCardChannels returns configured channels serving umbrellaRepo with projectCards enabled,
// in deterministic sorted channel-id order.
func (a *App) projectCardChannels(umbrellaRepo string) []string {
	if !repoRE.MatchString(umbrellaRepo) {
		return nil
	}
	var out []string
	for _, chID := range slices.Sorted(maps.Keys(a.Channels)) {
		ch := a.Channels[chID]
		if len(ch.Repositories) == 0 || !ch.projectCards() || !servesRepo(ch.Repositories, umbrellaRepo) {
			continue
		}
		out = append(out, chID)
	}
	return out
}

// deliverProjectUpdated handles a project.updated ID-only webhook by scheduling a debounced card
// refresh per matching umbrella channel.
func (a *App) deliverProjectUpdated(ctx context.Context, e webhook.Event) string {
	if !roomRE.MatchString(e.Project) || !repoRE.MatchString(e.Repo) {
		return "ignored"
	}
	channels := a.projectCardChannels(e.Repo)
	if len(channels) == 0 {
		return "ignored"
	}
	delay := a.projectCardDelay()
	for _, chID := range channels {
		ch, projID := chID, e.Project
		key := ch + "\x00" + projID
		a.projectCards.schedule(ctx, key, delay, a.ProjectCardAfter, func(rctx context.Context) {
			a.refreshProjectCard(rctx, ch, projID)
		})
	}
	return "scheduled"
}

// refreshProjectCard reads GET /api/chat/projects/{id}, looks up or upserts the single card binding
// in /api/chat/project-cards, and posts or edits one live Project card in channel.
func (a *App) refreshProjectCard(ctx context.Context, channel, projectID string) {
	if a.Broker == nil {
		return
	}
	proj, err := a.Broker.Project(ctx, projectID)
	if err != nil {
		var re *chat.RouteError
		if errors.As(err, &re) && re.Status == http.StatusNotFound {
			return
		}
		a.log().Warn("project card read failed", "channel", channel, "project", projectID, "err", err)
		a.projectCardCount(ctx, "error")
		return
	}
	existing, found, err := a.Broker.GetProjectCard(ctx, projectID, channel)
	if err != nil {
		a.log().Warn("project card lookup failed", "channel", channel, "project", projectID, "err", err)
		a.projectCardCount(ctx, "error")
		return
	}
	text, blocks := a.renderProjectCard(ctx, proj)

	if found && tsRE.MatchString(existing.Message) {
		err := a.Slack.Update(ctx, channel, existing.Message, text, blocks)
		switch {
		case err == nil:
			if perr := a.Broker.PutProjectCard(ctx, projectID, channel, existing.Message); perr != nil {
				a.log().Warn("project card expiry refresh failed", "channel", channel, "project", projectID, "err", perr)
			}
			outcome := "updated"
			if proj.Private {
				outcome = "restricted"
			}
			a.projectCardCount(ctx, outcome)
			return
		case isSlackMessageNotFound(err):
			// Self-heal a card that was manually deleted in Slack by posting a fresh replacement.
			a.log().Info("project card missing in Slack, posting replacement", "channel", channel, "project", projectID, "ts", existing.Message)
		default:
			a.log().Warn("project card update failed", "channel", channel, "project", projectID, "ts", existing.Message, "err", err)
			a.projectCardCount(ctx, "error")
			return
		}
	}

	var meta *Metadata
	if payload, perr := metaPayload(projectCardMeta{Project: projectID}); perr == nil {
		meta = &Metadata{EventType: projectCardEventType, EventPayload: payload}
	}
	ts, err := a.Slack.PostCard(ctx, channel, "", text, blocks, meta)
	if err != nil {
		a.log().Warn("project card post failed", "channel", channel, "project", projectID, "err", err)
		a.projectCardCount(ctx, "error")
		return
	}
	if err := a.Broker.PutProjectCard(ctx, projectID, channel, ts); err != nil {
		a.log().Warn("project card binding put failed", "channel", channel, "project", projectID, "err", err)
	}
	outcome := "opened"
	if proj.Private {
		outcome = "restricted"
	}
	a.projectCardCount(ctx, outcome)
}

// renderProjectCard builds the fallback text and Block Kit blocks for a Lock-3 filtered Project.
func (a *App) renderProjectCard(ctx context.Context, proj chat.Project) (string, json.RawMessage) {
	projURL := a.projectPageURL(proj)
	openLink := brokerLink(projURL, "Open Project")

	if proj.Private {
		state := "open"
		if proj.State == "closed" {
			state = "closed"
		}
		parts := []string{"*Private project*", state}
		if proj.Restricted > 0 {
			parts = append(parts, fmt.Sprintf("%d restricted", proj.Restricted))
		}
		if openLink != "" {
			parts = append(parts, openLink)
		}
		line := strings.Join(parts, " · ")
		raw, _ := cardJSON([]cardBlock{{Type: "section", Text: &cardText{Type: cardMrkdwn, Text: line}}})
		return line, raw
	}

	title := answerText(strings.TrimSpace(proj.Title))
	if title == "" {
		title = "Project " + proj.ID
	}
	var headParts []string
	headParts = append(headParts, "*"+title+"*")
	if repoRE.MatchString(proj.Repository) && proj.Issue > 0 {
		ref := fmt.Sprintf("%s#%d", proj.Repository, proj.Issue)
		umbURL := fmt.Sprintf("https://github.com/%s/issues/%d", proj.Repository, proj.Issue)
		if link := brokerLink(umbURL, ref); link != "" {
			headParts = append(headParts, link)
		} else {
			headParts = append(headParts, slackText(ref))
		}
	}
	if proj.State == "closed" {
		headParts = append(headParts, "Closed")
	}

	metaParts := []string{
		fmt.Sprintf("%d/%d done", proj.Progress.Done, proj.Progress.Total),
		fmt.Sprintf("Needs attention: %d", proj.NeedsYou),
	}
	if proj.Restricted == 0 && proj.CostMicroUSD != nil {
		metaParts = append(metaParts, slackDollars(*proj.CostMicroUSD))
	}
	if proj.Restricted > 0 {
		metaParts = append(metaParts, fmt.Sprintf("%d restricted", proj.Restricted))
	}
	if openLink != "" {
		metaParts = append(metaParts, openLink)
	}

	headerText := strings.Join(headParts, " · ") + "\n" + strings.Join(metaParts, " · ")
	blocks := []cardBlock{{Type: "section", Text: &cardText{Type: cardMrkdwn, Text: headerText}}}

	memberLines, remaining := a.renderProjectMemberLines(ctx, proj)
	if body := joinProjectMemberLines(memberLines, remaining, projURL, maxProjectSectionChars); body != "" {
		blocks = append(blocks, cardBlock{Type: "section", Text: &cardText{Type: cardMrkdwn, Text: body}})
	}

	raw, err := cardJSON(blocks)
	if err != nil {
		return headerText, nil
	}
	return headerText, raw
}

func isSlackMessageNotFound(err error) bool {
	return err != nil && strings.Contains(err.Error(), "message_not_found")
}

func projectMoreLine(projURL string, count int) string {
	label := fmt.Sprintf("+%d more", count)
	if link := brokerLink(projURL, label); link != "" {
		return link
	}
	return label
}

// joinProjectMemberLines joins member lines up to maxChars on whole-line boundaries so mrkdwn links
// are never split mid-token, folding any omitted lines into the "+N more" trailer.
func joinProjectMemberLines(lines []string, remaining int, projURL string, maxChars int) string {
	if len(lines) == 0 && remaining <= 0 {
		return ""
	}
	var kept []string
	used := 0
	for i, line := range lines {
		lineLen := len([]rune(line))
		sep := 0
		if len(kept) > 0 {
			sep = 1 // newline
		}
		after := len(lines) - (i + 1) + remaining
		reserve := 0
		if after > 0 {
			reserve = 1 + len([]rune(projectMoreLine(projURL, after)))
		}
		if used+sep+lineLen+reserve > maxChars {
			remaining += len(lines) - i
			break
		}
		kept = append(kept, line)
		used += sep + lineLen
	}
	if remaining > 0 {
		kept = append(kept, projectMoreLine(projURL, remaining))
	}
	return strings.Join(kept, "\n")
}

func (a *App) renderProjectMemberLines(ctx context.Context, proj chat.Project) (lines []string, remaining int) {
	total := 0
	for _, g := range proj.Groups {
		for _, m := range g.Members {
			total++
			if len(lines) >= projectCardMaxMembers {
				continue
			}
			lines = append(lines, a.formatProjectMemberLine(ctx, g.Repository, m))
		}
	}
	if total > len(lines) {
		remaining = total - len(lines)
	}
	return lines, remaining
}

func (a *App) formatProjectMemberLine(ctx context.Context, repo string, m projectwire.Member) string {
	var parts []string
	ref := fmt.Sprintf("%s#%d", repo, m.Issue)
	if link := brokerLink(m.URL, ref); link != "" {
		parts = append(parts, link)
	} else {
		parts = append(parts, slackText(ref))
	}
	switch {
	case m.Status != nil && m.Status.Icon != "":
		st := answerText(m.Status.Icon)
		if t := strings.TrimSpace(m.Status.Text); t != "" {
			st += " " + answerText(t)
		}
		parts = append(parts, st)
	case m.State == "closed":
		parts = append(parts, "✓ closed")
	default:
		parts = append(parts, "○ open")
	}
	if envelope.ValidLogin(m.Author) {
		parts = append(parts, "@"+m.Author)
	}
	if len(m.PullRequests) > 0 {
		pr := m.PullRequests[0]
		label := fmt.Sprintf("PR #%d", pr.Number)
		if link := brokerLink(pr.URL, label); link != "" {
			parts = append(parts, link)
		} else {
			parts = append(parts, label)
		}
	}
	if roomRE.MatchString(m.Room) && a.Threads != nil {
		if th, ok, err := a.Threads.Get(ctx, m.Room); err == nil && ok && !th.IsDM && !isDM(th.Channel) {
			if tu := homeThreadURL(th.Channel, cmp.Or(th.RootMessageID, th.TS)); tu != "" {
				parts = append(parts, "<"+tu+"|thread>")
			}
		}
	}
	return "• " + strings.Join(parts, " · ")
}

func (a *App) projectPageURL(proj chat.Project) string {
	if u := brokerLink(proj.URL, "x"); u != "" {
		return proj.URL
	}
	if a.RoomsURL != "" && roomRE.MatchString(proj.ID) {
		return strings.TrimSuffix(a.RoomsURL, "/") + "/projects/" + proj.ID
	}
	return ""
}

// parseProjectCommand recognizes "@maku project <selector>" (with bot mention already stripped).
func parseProjectCommand(text string) (arg string, ok bool) {
	trimmed := strings.TrimSpace(text)
	lower := strings.ToLower(trimmed)
	if lower == "project" {
		return "", true
	}
	if strings.HasPrefix(lower, "project ") || strings.HasPrefix(lower, "project\t") {
		return strings.TrimSpace(trimmed[len("project"):]), true
	}
	return "", false
}

// cleanProjectArg strips Slack auto-link brackets (<url|label> or <url>) and decodes HTML entities.
func cleanProjectArg(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "<") && strings.HasSuffix(s, ">") {
		inner := s[1 : len(s)-1]
		if target, _, hasPipe := strings.Cut(inner, "|"); hasPipe {
			inner = target
		}
		s = inner
	}
	return strings.TrimSpace(slackDecode(s))
}

func projectNotLinkedLine(user string, isDM bool) string {
	if isDM {
		return "<@" + user + "> is not linked to a GitHub account here; send `link` to link it, then try again."
	}
	return "<@" + user + "> is not linked to a GitHub account here; mention me with `link` to link it, then try again."
}

// answerProject posts the current Project card on demand in response to "@maku project <selector>".
// In channels it enforces the channel's configured repository list (both via broker query scope and
// defense-in-depth response checks); in DMs it passes the requesting Slack user to the broker so
// active chat_links and GitHub CanRead standing are enforced.
func (a *App) answerProject(ctx context.Context, ev slackEvent, ch Channel, isDM bool, thread, rawArg string) string {
	th := Thread{Channel: ev.Channel, TS: thread}
	arg := cleanProjectArg(rawArg)
	sel, err := projectwire.ParseSelector(arg)
	if err != nil {
		if _, perr := a.Slack.Post(ctx, th.Channel, th.TS, projectUsageLine, nil); perr != nil {
			a.log().Warn("slack project usage post failed", "channel", th.Channel, "err", perr)
			return "error"
		}
		return "refused"
	}
	if a.Broker == nil {
		return a.threadLine(ctx, th, projectUnavailableLine)
	}
	var user string
	var repos []string
	if isDM {
		user = ev.User
	} else {
		if len(ch.Repositories) == 0 || (sel.Repository != "" && !servesRepo(ch.Repositories, sel.Repository)) {
			if _, perr := a.Slack.Post(ctx, th.Channel, th.TS, projectNotFoundLine, nil); perr != nil {
				a.log().Warn("slack project not-found post failed", "channel", th.Channel, "err", perr)
				return "error"
			}
			return "refused"
		}
		repos = ch.Repositories
	}
	proj, err := a.Broker.LookupProject(ctx, arg, user, repos)
	if err != nil {
		var re *chat.RouteError
		if errors.As(err, &re) {
			switch {
			case re.Status == http.StatusForbidden && re.Code == "not_linked":
				if _, perr := a.Slack.Post(ctx, th.Channel, th.TS, projectNotLinkedLine(ev.User, isDM), nil); perr != nil {
					a.log().Warn("slack project not-linked post failed", "channel", th.Channel, "err", perr)
					return "error"
				}
				return "refused"
			case re.Status == http.StatusNotFound:
				if _, perr := a.Slack.Post(ctx, th.Channel, th.TS, projectNotFoundLine, nil); perr != nil {
					a.log().Warn("slack project not-found post failed", "channel", th.Channel, "err", perr)
					return "error"
				}
				return "refused"
			}
		}
		a.log().Warn("project on-demand read failed", "selector", arg, "err", err)
		if _, perr := a.Slack.Post(ctx, th.Channel, th.TS, projectUnavailableLine, nil); perr != nil {
			a.log().Warn("slack project error post failed", "channel", th.Channel, "err", perr)
		}
		return "error"
	}
	// Defense in depth in channels: never post a card or private stub for an umbrella repository
	// this channel does not serve.
	if !isDM {
		if proj.Private {
			if sel.Repository == "" || !servesRepo(ch.Repositories, sel.Repository) {
				if _, perr := a.Slack.Post(ctx, th.Channel, th.TS, projectNotFoundLine, nil); perr != nil {
					a.log().Warn("slack project private-stub refusal post failed", "channel", th.Channel, "err", perr)
					return "error"
				}
				return "refused"
			}
		} else if !servesRepo(ch.Repositories, proj.Repository) {
			if _, perr := a.Slack.Post(ctx, th.Channel, th.TS, projectNotFoundLine, nil); perr != nil {
				a.log().Warn("slack project unserved-repo post failed", "channel", th.Channel, "err", perr)
				return "error"
			}
			return "refused"
		}
	}
	text, blocks := a.renderProjectCard(ctx, proj)
	if _, err := a.Slack.PostCard(ctx, th.Channel, th.TS, text, blocks, nil); err != nil {
		a.log().Warn("slack project card post failed", "channel", th.Channel, "project", proj.ID, "err", err)
		return "error"
	}
	return "answered"
}
