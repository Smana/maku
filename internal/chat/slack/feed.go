// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"cmp"
	"context"
	"fmt"
	"maps"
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
// chat_threads binding yet, configured repository channels whose feedMode qualifies open one
// live-edited root message + thread. Subsequent meaningful events update that root message in place
// via chat.update while keeping thread replies compact. DM-filed tasks are already bound with
// is_dm: true and never open a channel feed thread; private repos under Lock 3 render a restricted
// stub with zero title, repo or Team sync footer.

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

// feedUpdateEvent reports whether eType updates an existing feed thread's live-edited root message.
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

// anyFeedChannelQualifies reports whether at least one configured channel could open a feed thread
// for e (used to avoid broker calls when e cannot match any channel).
func (a *App) anyFeedChannelQualifies(e webhook.Event) bool {
	for _, ch := range a.Channels {
		if len(ch.Repositories) > 0 && feedQualifies(ch.feedMode(), e) {
			return true
		}
	}
	return false
}

// deliverFeedOpen opens one live-edited root message in qualifying repository channel(s) for an
// unbound non-routine task and binds the primary channel thread in broker chat_threads.
func (a *App) deliverFeedOpen(ctx context.Context, e webhook.Event) string {
	if !a.anyFeedChannelQualifies(e) {
		return "ignored"
	}
	repo := e.Repo
	var (
		channels []string
		tv       TaskResult
		taskRead bool
	)
	if repoRE.MatchString(repo) {
		channels = a.feedChannels(repo, e)
		if len(channels) == 0 {
			return "ignored"
		}
		if a.Broker != nil {
			var err error
			tv, err = a.Broker.Task(ctx, e.Room)
			if err != nil {
				a.log().Warn("feed task read failed", "room", e.Room, "err", err)
				a.feedCount(ctx, a.Channels[channels[0]].feedMode(), "error")
				return "error"
			}
			taskRead = true
		}
	} else {
		// Some non-routine webhook events omit repo; read task once to resolve it from summary.
		if a.Broker == nil {
			return "ignored"
		}
		var err error
		tv, err = a.Broker.Task(ctx, e.Room)
		if err != nil {
			a.log().Warn("feed task read failed while resolving repo", "room", e.Room, "err", err)
			return "ignored"
		}
		taskRead = true
		if tv.Restricted {
			return "ignored"
		}
		repo = repoFromSummary(tv.Summary())
		channels = a.feedChannels(repo, e)
		if len(channels) == 0 {
			return "ignored"
		}
	}

	sum := tv.Summary()
	var projBadge, projectID string
	if taskRead && !tv.Restricted {
		projBadge, projectID = a.feedProjectBadge(ctx, sum, "")
	}

	var firstCh, firstTS, firstRepo string
	for _, chID := range channels {
		ch := a.Channels[chID]
		canonRepo, _ := canonicalRepo(ch.Repositories, repo)
		if canonRepo == "" {
			canonRepo = repo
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
		ts, err := a.Slack.Post(ctx, chID, "", text, meta)
		if err != nil {
			a.log().Warn("feed root post failed", "channel", chID, "room", e.Room, "err", err)
			a.feedCount(ctx, ch.feedMode(), "error")
			if firstTS == "" {
				return "error"
			}
			continue
		}
		outcome := "opened"
		if tv.Restricted {
			outcome = "restricted"
		}
		a.feedCount(ctx, ch.feedMode(), outcome)
		if firstTS == "" {
			firstCh, firstTS, firstRepo = chID, ts, canonRepo
		}
	}
	if firstTS == "" {
		return "error"
	}
	if err := a.Threads.Put(ctx, e.Room, Thread{
		Channel:       firstCh,
		TS:            firstTS,
		Repository:    firstRepo,
		RootMessageID: firstTS,
		ProjectID:     projectID,
	}); err != nil {
		a.log().Warn("feed thread map put failed", "room", e.Room, "err", err)
	}
	return "posted"
}

// updateFeedRoot edits a universal feed thread's root message in place on subsequent meaningful
// events. Returns restricted=true when Lock 3 collapsed the room so the caller never posts
// repo-bearing details in the thread.
func (a *App) updateFeedRoot(ctx context.Context, e webhook.Event, th Thread, ch Channel) (restricted bool, err error) {
	var tv TaskResult
	if a.Broker != nil {
		tv, err = a.Broker.Task(ctx, e.Room)
		if err != nil {
			a.log().Warn("feed task read for root update failed", "room", e.Room, "err", err)
			a.feedCount(ctx, ch.feedMode(), "error")
			return false, err
		}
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
	if err = a.Slack.Update(ctx, th.Channel, th.RootMessageID, text, nil); err != nil {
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

// feedProjectBadge resolves the optional "Project: <title> (done/total)" badge for a visible
// project under Lock 3. Private projects return empty strings so nothing private leaks.
func (a *App) feedProjectBadge(ctx context.Context, sum summary.Summary, existingProjectID string) (badge, projectID string) {
	var refTitle string
	if sum.Status.Project != nil && roomRE.MatchString(sum.Status.Project.ID) {
		projectID = sum.Status.Project.ID
		refTitle = strings.TrimSpace(sum.Status.Project.Title)
	} else if roomRE.MatchString(existingProjectID) {
		projectID = existingProjectID
	}
	if projectID == "" {
		return "", ""
	}
	if a.Broker != nil {
		proj, err := a.Broker.Project(ctx, projectID)
		if err == nil {
			if proj.Private {
				return "", ""
			}
			title := strings.TrimSpace(cmp.Or(proj.Title, refTitle))
			if title != "" {
				return fmt.Sprintf("Project: %s (%d/%d)", answerText(title), proj.Progress.Done, proj.Progress.Total), projectID
			}
			return "", projectID
		}
		a.log().Warn("feed project read failed", "project", projectID, "err", err)
	}
	if refTitle != "" {
		return "Project: " + answerText(refTitle), projectID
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
		ref := fmt.Sprintf("%s#%d", slackText(repo), sum.Status.Issue.Number)
		if link := brokerLink(sum.Status.Issue.URL, ref); link != "" {
			target = link
		} else {
			target = ref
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
