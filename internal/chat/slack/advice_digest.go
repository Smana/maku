// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/robfig/cron/v3"

	"github.com/Smana/maku/internal/chat"
)

// DefaultAdviceDigestCron is the default weekly UTC schedule (Monday 09:00 UTC) when a channel
// enables adviceDigest without specifying a cron expression.
const DefaultAdviceDigestCron = "0 9 * * 1"

const adviceDigestDays = 7

// AdviceDigestConfig configures an optional weekly recommendations digest for maintainers in a
// Slack channel. Off by default until Enabled is true.
type AdviceDigestConfig struct {
	Enabled      bool     `json:"enabled,omitempty" yaml:"enabled,omitempty"`
	Cron         string   `json:"cron,omitempty" yaml:"cron,omitempty"`
	Repositories []string `json:"repositories,omitempty" yaml:"repositories,omitempty"`
}

func adviceDigestRepos(ch Channel) []string {
	if ch.AdviceDigest != nil && len(ch.AdviceDigest.Repositories) > 0 {
		return ch.AdviceDigest.Repositories
	}
	return ch.Repositories
}

func adviceDigestActive(d chat.AdviceDigest) bool {
	if d.TipsOffered > 0 || d.TipsUsed > 0 || d.TipsKept > 0 || d.TipsDismissed > 0 || d.FixesSent > 0 {
		return true
	}
	for _, n := range d.Answers {
		if n > 0 {
			return true
		}
	}
	return false
}

var advicePainDisplayOrder = []struct {
	key   string
	label string
}{
	{key: "off_course", label: "off course"},
	{key: "not_done", label: "not really done"},
	{key: "hard_to_review", label: "hard to review"},
	{key: "stopped", label: "stopped"},
	{key: "other", label: "other"},
	{key: "fine", label: "nothing wrong"},
	{key: "closed", label: "closed"},
}

// formatAdviceDigestBlocks builds a concise aggregate-only Block Kit summary for repositories that
// had activity in the window, skipping quiet weeks (ok == false). Never includes individual names.
func formatAdviceDigestBlocks(digests []chat.AdviceDigest) (string, json.RawMessage, bool) {
	var active []chat.AdviceDigest
	for _, d := range digests {
		if adviceDigestActive(d) {
			active = append(active, d)
		}
	}
	if len(active) == 0 {
		return "", nil, false
	}
	days := cmp.Or(active[0].Days, adviceDigestDays)
	header := fmt.Sprintf("Weekly recommendations digest (%dd)", days)
	blocks := []kitBlock{
		{Type: "section", Text: &kitText{Type: "mrkdwn", Text: "*" + header + "*"}},
	}
	lines := []string{header + ":"}
	for _, d := range active {
		var painParts []string
		for _, p := range advicePainDisplayOrder {
			if n := d.Answers[p.key]; n > 0 {
				painParts = append(painParts, fmt.Sprintf("%s: %d", p.label, n))
			}
		}
		summaryParts := []string{}
		if len(painParts) > 0 {
			summaryParts = append(summaryParts, "answers ("+strings.Join(painParts, ", ")+")")
		}
		summaryParts = append(summaryParts, fmt.Sprintf("tips %d offered / %d used", d.TipsOffered, d.TipsUsed))
		if d.FixesSent > 0 {
			summaryParts = append(summaryParts, fmt.Sprintf("%d fixes sent", d.FixesSent))
		}
		line := fmt.Sprintf("• *%s*: %s", slackText(d.Repository), strings.Join(summaryParts, "; "))
		lines = append(lines, line)
		blocks = append(blocks, kitBlock{
			Type: "section",
			Text: &kitText{Type: "mrkdwn", Text: line},
		})
	}
	raw, _ := json.Marshal(blocks)
	return capLines(lines), raw, true
}

// runAdviceDigestTick checks every channel with adviceDigest.enabled == true against the current
// UTC minute, deduplicating per (channel, UTC minute) in a.digestSent. Quiet weeks post nothing.
func (a *App) runAdviceDigestTick(ctx context.Context) {
	if a.Broker == nil || a.Slack == nil {
		return
	}
	slotMinute := a.now().UTC().Truncate(time.Minute)
	for _, chID := range slices.Sorted(maps.Keys(a.Channels)) {
		ch := a.Channels[chID]
		if ch.AdviceDigest == nil || !ch.AdviceDigest.Enabled {
			continue
		}
		expr := strings.TrimSpace(ch.AdviceDigest.Cron)
		if expr == "" {
			expr = DefaultAdviceDigestCron
		}
		sched, err := cron.ParseStandard(expr)
		if err != nil {
			continue
		}
		if !sched.Next(slotMinute.Add(-time.Minute)).UTC().Equal(slotMinute) {
			continue
		}
		dedupKey := "advice\x00" + chID + "\x00" + slotMinute.Format(time.RFC3339)
		if !a.digestSent.add(dedupKey) {
			continue
		}
		repos := adviceDigestRepos(ch)
		var digests []chat.AdviceDigest
		failed := false
		for _, repo := range repos {
			d, err := a.Broker.AdviceDigest(ctx, repo, adviceDigestDays)
			if err != nil {
				a.log().Warn("advice digest fetch failed", "channel", chID, "repository", repo, "err", err)
				failed = true
				break
			}
			digests = append(digests, d)
		}
		if failed {
			a.digestSent.forget(dedupKey)
			continue
		}
		fallback, blocks, ok := formatAdviceDigestBlocks(digests)
		if !ok {
			continue
		}
		if _, err := a.Slack.PostCard(ctx, chID, "", fallback, blocks, nil); err != nil {
			a.digestSent.forget(dedupKey)
			a.log().Warn("advice digest post failed", "channel", chID, "err", err)
		}
	}
}
