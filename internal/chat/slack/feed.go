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
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/summary"
	"github.com/Smana/maku/internal/webhook"
)

// Universal repository channel feed (Slack v6, D8, D11):
// When a non-routine task enters Maku from any surface (MCP, Web UI, CLI, GitHub) and has no
// chat_threads binding yet, the configured repository channel whose feedMode qualifies opens one
// live-edited root message + thread. Subsequent meaningful events update that root message in place
// via chat.update while keeping thread replies compact. DM-filed tasks are already bound with
// is_dm: true and never open a channel feed thread; private repos under Lock 3 render a restricted
// stub with zero title, repo or Team sync footer and fail closed on every event.

const (
	feedMirrorFooter  = "Replies mirror to Maku Team · mention `@maku` to command"
	feedCommandFooter = "Mention `@maku` to command"
)

// FeedRecorder counts slack_feed_threads_total{mode, outcome}; a Recorder that is not one simply
// skips this family, so tests with a small fake do not need it.
type FeedRecorder interface {
	FeedThread(ctx context.Context, mode, outcome string)
}

func (a *App) feedCount(ctx context.Context, mode, outcome string) {
	if r, ok := a.Metrics.(FeedRecorder); ok {
		r.FeedThread(ctx, mode, outcome)
	}
}

// isPermanentTaskErr reports whether err is a broker refusal that retrying the webhook will never
// cure (not_found, no such room, not_permitted, bad_request), so one inaccessible room never
// exhausts retries and disables the Slack webhook subscriber.
func isPermanentTaskErr(err error) bool {
	var refused Refused
	if errors.As(err, &refused) {
		return true
	}
	var re *chat.RouteError
	return errors.As(err, &re) && (re.Status == http.StatusBadRequest || re.Status == http.StatusForbidden || re.Status == http.StatusNotFound)
}

// feedQualifies reports whether an unbound non-routine room event opens a channel feed thread
// under mode ("all", "quiet", "off").
func feedQualifies(mode string, e webhook.Event) bool {
	switch mode {
	case FeedModeAll:
		switch e.Type {
		case "room.task_triaged", "room.pr_opened", "room.waiting_for_human",
			"room.verdict_posted", "room.stepped_up", "room.ended", "room.merged", "room.reverted":
			return true
		}
	case FeedModeQuiet:
		switch e.Type {
		case "room.pr_opened", "room.waiting_for_human":
			return true
		case "room.ended":
			return isEscalatedEnd(e.State)
		}
	}
	return false
}

// feedUpdateEvent reports whether eventType updates an existing feed thread's live-edited root message.
func feedUpdateEvent(eventType string) bool {
	switch eventType {
	case "room.pr_opened", "room.waiting_for_human", "room.verdict_posted",
		"room.ended", "room.merged", "room.reverted":
		return true
	}
	return false
}

// feedChannels returns configured channels serving repo whose feedMode qualifies for e, in sorted
// channel-id order.
func (a *App) feedChannels(repo string, e webhook.Event) []string {
	if !repoRE.MatchString(repo) {
		return nil
	}
	var out []string
	for _, chID := range slices.Sorted(maps.Keys(a.Channels)) {
		ch := a.Channels[chID]
		if len(ch.Repositories) == 0 || !servesRepo(ch.Repositories, repo) {
			continue
		}
		if !feedQualifies(ch.feedMode(), e) {
			continue
		}
		out = append(out, chID)
	}
	return out
}

// firstQualifyingFeedMode returns the feedMode of the first configured channel (sorted by id) that
// qualifies for e, or "" when no channel qualifies.
func (a *App) firstQualifyingFeedMode(e webhook.Event) string {
	for _, chID := range slices.Sorted(maps.Keys(a.Channels)) {
		ch := a.Channels[chID]
		if len(ch.Repositories) > 0 && feedQualifies(ch.feedMode(), e) {
			return ch.feedMode()
		}
	}
	return ""
}

// deliverFeedOpen opens one live-edited root message in the primary qualifying repository channel
// for an unbound non-routine task and binds it in broker chat_threads.
//
// Return values:
//   - outcome == "ignored" | "error": caller returns outcome immediately.
//   - opened == true: a new root message was posted and bound in th; caller decides whether to fall
//     through and post the opening event's thread card/line (skipped for room.task_triaged or when
//     restricted is true).
//   - opened == false && outcome == "": Threads.Put hit ErrThreadConflict (cross-replica / Slack
//     filing race) and re-read the winning binding into th; caller continues delivering e on th.
func (a *App) deliverFeedOpen(ctx context.Context, e webhook.Event) (th Thread, opened, restricted bool, outcome string) {
	// Fail closed if Broker is unwired: we cannot verify Lock 3 visibility without it.
	if a.Broker == nil {
		return Thread{}, false, false, "ignored"
	}
	fallbackMode := a.firstQualifyingFeedMode(e)
	if fallbackMode == "" {
		return Thread{}, false, false, "ignored"
	}

	repo := e.Repo
	var (
		channels []string
		tv       TaskResult
	)
	if repoRE.MatchString(repo) {
		channels = a.feedChannels(repo, e)
		if len(channels) == 0 {
			return Thread{}, false, false, "ignored"
		}
		var err error
		tv, err = a.Broker.Task(ctx, e.Room)
		if err != nil {
			if isPermanentTaskErr(err) {
				a.log().Info("feed task inaccessible, skipping", "room", e.Room, "err", err)
				return Thread{}, false, false, "ignored"
			}
			a.log().Warn("feed task read failed", "room", e.Room, "err", err)
			a.feedCount(ctx, a.Channels[channels[0]].feedMode(), "error")
			return Thread{}, false, false, "error"
		}
	} else {
		// Some non-routine webhook events omit repo; read task once to resolve it from summary.
		var err error
		tv, err = a.Broker.Task(ctx, e.Room)
		if err != nil {
			if isPermanentTaskErr(err) {
				a.log().Info("feed task inaccessible while resolving repo, skipping", "room", e.Room, "err", err)
				return Thread{}, false, false, "ignored"
			}
			a.log().Warn("feed task read failed while resolving repo", "room", e.Room, "err", err)
			a.feedCount(ctx, fallbackMode, "error")
			return Thread{}, false, false, "error"
		}
		if tv.Restricted {
			return Thread{}, false, true, "ignored"
		}
		repo = repoFromSummary(tv.Summary())
		channels = a.feedChannels(repo, e)
		if len(channels) == 0 {
			return Thread{}, false, false, "ignored"
		}
	}

	// Bind and post to one deterministic primary channel so a room never spawns orphaned secondary roots.
	chID := channels[0]
	ch := a.Channels[chID]
	canonRepo, _ := canonicalRepo(ch.Repositories, repo)
	if canonRepo == "" {
		canonRepo = repo
	}

	sum := tv.Summary()
	var projBadge, projectID string
	if !tv.Restricted {
		projBadge, projectID = a.feedProjectBadge(ctx, sum, "")
	}

	markerRepo := canonRepo
	if tv.Restricted {
		markerRepo = "" // Lock 3: never leak private repository name into Slack metadata.
	}
	var meta *Metadata
	if payload, err := metaPayload(MarkerPayload{Repo: markerRepo, Room: e.Room}); err == nil {
		meta = &Metadata{EventType: filedEventType, EventPayload: payload}
	}
	text := a.feedRootText(e, ch, canonRepo, tv, sum, projBadge)
	blocks := feedRootBlocks(e, ch, text, sum, tv.Restricted)
	var (
		ts  string
		err error
	)
	if len(blocks) > 0 {
		ts, err = a.Slack.PostCard(ctx, chID, "", text, blocks, meta)
	} else {
		ts, err = a.Slack.Post(ctx, chID, "", text, meta)
	}
	if err != nil {
		a.log().Warn("feed root post failed", "channel", chID, "room", e.Room, "err", err)
		a.feedCount(ctx, ch.feedMode(), "error")
		return Thread{}, false, tv.Restricted, "error"
	}

	bound := Thread{
		Channel:       chID,
		TS:            ts,
		Repository:    canonRepo,
		RootMessageID: ts,
		ProjectID:     projectID,
	}
	if err := a.Threads.Put(ctx, e.Room, bound); err != nil {
		if errors.Is(err, chat.ErrThreadConflict) {
			a.log().Info("feed thread already bound concurrently, adopting existing binding", "room", e.Room, "channel", chID)
			existing, found, gerr := a.Threads.Get(ctx, e.Room)
			if gerr != nil {
				a.log().Warn("feed thread re-read after conflict failed", "room", e.Room, "err", gerr)
				a.feedCount(ctx, ch.feedMode(), "error")
				return Thread{}, false, false, "error"
			}
			if found {
				return existing, false, tv.Restricted, ""
			}
			a.feedCount(ctx, ch.feedMode(), "error")
			return Thread{}, false, false, "error"
		}
		a.log().Warn("feed thread map put failed", "room", e.Room, "err", err)
		a.feedCount(ctx, ch.feedMode(), "error")
		return Thread{}, false, tv.Restricted, "error"
	}

	metricOutcome := "opened"
	if tv.Restricted {
		metricOutcome = "restricted"
	}
	a.feedCount(ctx, ch.feedMode(), metricOutcome)
	return bound, true, tv.Restricted, "posted"
}

// updateFeedRoot edits a universal feed thread's root message in place on subsequent meaningful
// events. Returns restricted=true when Lock 3 collapsed the room (or the room became inaccessible)
// so the caller never posts repo-bearing details in the thread.
func (a *App) updateFeedRoot(ctx context.Context, e webhook.Event, th Thread, ch Channel) (restricted bool, err error) {
	if a.Broker == nil {
		return true, nil
	}
	tv, err := a.Broker.Task(ctx, e.Room)
	if err != nil {
		if isPermanentTaskErr(err) {
			a.log().Info("feed task inaccessible for root update, skipping", "room", e.Room, "err", err)
			return true, nil
		}
		a.log().Warn("feed task read for root update failed", "room", e.Room, "err", err)
		a.feedCount(ctx, ch.feedMode(), "error")
		return false, err
	}
	sum := tv.Summary()
	var projBadge, projectID string
	if !tv.Restricted {
		projBadge, projectID = a.feedProjectBadge(ctx, sum, th.ProjectID)
		if projectID != "" && projectID != th.ProjectID {
			if perr := a.Threads.Patch(ctx, e.Room, chat.ThreadPatch{ProjectID: &projectID}); perr != nil {
				a.log().Warn("feed thread project patch failed", "room", e.Room, "err", perr)
			}
		}
	}
	repo := cmp.Or(th.Repository, e.Repo, sum.Status.Repository)
	text := a.feedRootText(e, ch, repo, tv, sum, projBadge)
	blocks := feedRootBlocks(e, ch, text, sum, tv.Restricted)
	if len(blocks) == 0 && ch.actsOn(actSteer) {
		blocks = json.RawMessage("[]")
	}
	if err = a.Slack.Update(ctx, th.Channel, th.RootMessageID, text, blocks); err != nil {
		a.log().Warn("feed root update failed", "channel", th.Channel, "room", e.Room, "err", err)
		a.feedCount(ctx, ch.feedMode(), "error")
		return tv.Restricted, err
	}
	outcome := "updated"
	if tv.Restricted {
		outcome = "restricted"
	}
	a.feedCount(ctx, ch.feedMode(), outcome)
	return tv.Restricted, nil
}

// feedThreadRestricted checks Lock 3 restriction for non-update events on a universal feed thread so
// events like room.stepped_up, room.approval_closed or room.budget_reached never post unredacted
// replies under a private stub. Fails closed when Broker is nil or returns a permanent error.
func (a *App) feedThreadRestricted(ctx context.Context, e webhook.Event) (restricted, retryableErr bool) {
	if a.Broker == nil {
		return true, false
	}
	tv, err := a.Broker.Task(ctx, e.Room)
	if err != nil {
		if isPermanentTaskErr(err) {
			a.log().Info("feed task inaccessible for non-update event, skipping", "room", e.Room, "err", err)
			return true, false
		}
		a.log().Warn("feed task read failed for non-update event", "room", e.Room, "err", err)
		return false, true
	}
	return tv.Restricted, false
}

// feedProjectBadge resolves the optional "Project: <title> (done/total)" badge for a visible
// project under Lock 3. Fails closed (returns empty strings) whenever Broker is nil, the lookup
// fails, or Lock 3 marks the project private — never falling back to unverified titles or ids.
func (a *App) feedProjectBadge(ctx context.Context, sum summary.Summary, existingProjectID string) (badge, projectID string) {
	var refTitle string
	if sum.Status.Project != nil && roomRE.MatchString(sum.Status.Project.ID) {
		projectID = sum.Status.Project.ID
		refTitle = strings.TrimSpace(sum.Status.Project.Title)
	} else if roomRE.MatchString(existingProjectID) {
		projectID = existingProjectID
	}
	if projectID == "" || a.Broker == nil {
		return "", ""
	}
	proj, err := a.Broker.Project(ctx, projectID)
	if err != nil {
		a.log().Warn("feed project read failed, failing closed", "project", projectID, "err", err)
		return "", ""
	}
	if proj.Private {
		return "", ""
	}
	title := strings.TrimSpace(cmp.Or(proj.Title, refTitle))
	if title != "" {
		return fmt.Sprintf("Project: %s (%d/%d)", answerText(title), proj.Progress.Done, proj.Progress.Total), projectID
	}
	return "", projectID
}

// feedRootText builds the live-edited root message text. Restricted rooms return a stub with zero
// title, repo or Team sync footer.
func (a *App) feedRootText(e webhook.Event, ch Channel, repo string, tv TaskResult, sum summary.Summary, projBadge string) string {
	roomURL := strings.TrimSuffix(a.RoomsURL, "/") + "/r/" + e.Room
	if tv.Restricted {
		return fmt.Sprintf("Private task · %s · <%s|Open in Maku>", feedRestrictedPhase(e), roomURL)
	}

	var head []string
	head = append(head, "*"+feedStatusLabel(e, sum, a.now())+"*")

	target := slackText(repo)
	if sum.Status.Issue != nil && sum.Status.Issue.Number > 0 {
		rawRef := fmt.Sprintf("%s#%d", repo, sum.Status.Issue.Number)
		if link := brokerLink(sum.Status.Issue.URL, rawRef); link != "" {
			target = link
		} else {
			target = slackText(rawRef)
		}
	}
	if target != "" {
		if sum.Status.Issue != nil {
			if title := strings.TrimSpace(sum.Status.Issue.Title); title != "" {
				target += " — " + answerText(title)
			}
		}
		head = append(head, target)
	}
	if author := feedAuthor(sum); author != "" {
		head = append(head, "By @"+author)
	}

	var meta []string
	if pr := feedPRPart(e, sum); pr != "" {
		meta = append(meta, pr)
	}
	if projBadge != "" {
		meta = append(meta, projBadge)
	}
	meta = append(meta, "<"+roomURL+"|Open Room>")

	footer := feedCommandFooter
	if ch.syncTeamComments() {
		footer = feedMirrorFooter
	}

	return strings.Join(head, " · ") + "\n" + strings.Join(meta, " · ") + "\n_" + footer + "_"
}

// feedRootBlocks renders the task card's blocks with a Queue note modal trigger (D10) while the
// task is open and steer is enabled on ch. Restricted or terminal tasks carry no actions block.
func feedRootBlocks(e webhook.Event, ch Channel, text string, sum summary.Summary, restricted bool) json.RawMessage {
	if restricted || !ch.actsOn(actSteer) || isTerminalFeedEvent(e, sum) {
		return nil
	}
	blocks := []slackBlock{
		sectionBlock(text),
		{
			Type: "actions",
			Elements: []slackButton{{
				Type:     "button",
				Text:     &slackBlockText{Type: "plain_text", Text: modalQueueLabel},
				ActionID: actionModalQueue,
				Value:    modalValue(modalActionQueue, e.Room),
			}},
		},
	}
	raw, err := json.Marshal(blocks)
	if err != nil {
		return nil
	}
	return raw
}

func isTerminalFeedEvent(e webhook.Event, sum summary.Summary) bool {
	switch e.Type {
	case "room.ended", "room.merged", "room.reverted":
		return true
	}
	switch sum.Status.Phase {
	case "Done", "Merged", "Stopped", "Reverted", "Closed", "Sealed":
		return true
	}
	return false
}

func feedStatusLabel(e webhook.Event, sum summary.Summary, now time.Time) string {
	switch e.Type {
	case "room.merged", "room.reverted", "room.ended":
		return endOutcome(e, sum)
	case "room.waiting_for_human":
		if r := webhook.Clip("reason", e.Reason); r != "" && r != "other" {
			return fmt.Sprintf("Waiting (%s)", strings.ReplaceAll(r, "_", " "))
		}
		return "Waiting on human"
	case "room.pr_opened":
		pr := e.PR
		if pr <= 0 && sum.Status.PR != nil {
			pr = sum.Status.PR.Number
		}
		if pr > 0 {
			return fmt.Sprintf("PR #%d opened", pr)
		}
		return "PR opened"
	case "room.verdict_posted":
		if e.PR > 0 {
			return fmt.Sprintf("Review verdict on #%d", e.PR)
		}
		return "Review verdict posted"
	}
	if st := summary.StatusOf(sum, now); st.Words != "" {
		return st.String()
	}
	if phase := strings.TrimSpace(sum.Status.Phase); phase != "" {
		return answerText(phase)
	}
	return "Triaged"
}

func feedRestrictedPhase(e webhook.Event) string {
	switch e.Type {
	case "room.task_triaged":
		return "Triaged"
	case "room.pr_opened":
		return "PR opened"
	case "room.waiting_for_human":
		return "Waiting"
	case "room.verdict_posted":
		return "Reviewed"
	case "room.merged":
		return "Merged"
	case "room.reverted":
		return "Reverted"
	case "room.ended":
		switch webhook.Clip("state", e.State) {
		case summary.StateDone:
			return "Done"
		case summary.StateFailed:
			return "Escalated"
		case summary.StateStopped:
			return "Stopped"
		default:
			return "Ended"
		}
	}
	return "Active"
}

func feedAuthor(sum summary.Summary) string {
	if sum.Status.Issue == nil {
		return ""
	}
	for _, cand := range []string{sum.Status.Issue.LabelledBy, sum.Status.Issue.Author} {
		cand = strings.TrimSpace(cand)
		if envelope.ValidLogin(cand) {
			return cand
		}
	}
	return ""
}

func feedPRPart(e webhook.Event, sum summary.Summary) string {
	pr := e.PR
	var prURL string
	if sum.Status.PR != nil {
		if pr <= 0 {
			pr = sum.Status.PR.Number
		}
		prURL = sum.Status.PR.URL
	}
	if pr <= 0 {
		return ""
	}
	label := fmt.Sprintf("PR #%d", pr)
	if link := brokerLink(prURL, label); link != "" {
		return link
	}
	return label
}

func repoFromSummary(sum summary.Summary) string {
	if repoRE.MatchString(sum.Status.Repository) {
		return sum.Status.Repository
	}
	for _, raw := range []string{
		func() string {
			if sum.Status.Issue != nil {
				return sum.Status.Issue.URL
			}
			return ""
		}(),
		func() string {
			if sum.Status.PR != nil {
				return sum.Status.PR.URL
			}
			return ""
		}(),
	} {
		if r := repoFromGitHubURL(raw); repoRE.MatchString(r) {
			return r
		}
	}
	return ""
}

func repoFromGitHubURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != "github.com" {
		return ""
	}
	parts := strings.Split(strings.TrimPrefix(u.Path, "/"), "/")
	if len(parts) < 2 {
		return ""
	}
	return parts[0] + "/" + parts[1]
}
