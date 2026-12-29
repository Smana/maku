// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

// DefaultAdviceDigestCron is adviceDigest's schedule when a channel names none: Monday, 09:00 UTC.
const DefaultAdviceDigestCron = "0 9 * * 1"

// AdviceDigestConfig is a channel's weekly line for each of its repositories that has open suggestions. Off
// unless Enabled.
type AdviceDigestConfig struct {
	Enabled      bool     `json:"enabled,omitempty" yaml:"enabled,omitempty"`
	Cron         string   `json:"cron,omitempty" yaml:"cron,omitempty"`
	Repositories []string `json:"repositories,omitempty" yaml:"repositories,omitempty"`
}

func adviceDigestRepos(ch Channel) []string {
	if len(ch.AdviceDigest.Repositories) > 0 {
		return ch.AdviceDigest.Repositories
	}
	return ch.Repositories
}

// runAdviceDigestTick posts the line in every channel whose schedule is due this UTC minute, once per
// minute. With nothing open, it posts nothing.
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
		sched, err := cron.ParseStandard(ch.AdviceDigest.Cron) // LoadConfig sets the default
		if err != nil || !sched.Next(slotMinute.Add(-time.Minute)).UTC().Equal(slotMinute) {
			continue
		}
		dedupKey := "advice\x00" + chID + "\x00" + slotMinute.Format(time.RFC3339)
		if !a.digestSent.add(dedupKey) {
			continue
		}
		var lines []string
		failed := false
		for _, repo := range adviceDigestRepos(ch) {
			switch open, err := a.Broker.OpenSuggestions(ctx, repo); {
			case err != nil:
				a.log().Warn("open suggestions unread", "channel", chID, "repository", repo, "err", err)
				failed = true
			case open:
				lines = append(lines, fmt.Sprintf("*%s* has open suggestions for its maintainers. <%s/policies/%s?tab=suggestions|See them>",
					slackText(repo), strings.TrimSuffix(a.RoomsURL, "/"), repo))
			}
		}
		if len(lines) > 0 {
			_, err := a.Slack.Post(ctx, chID, "", capLines(lines), nil)
			if err != nil {
				a.log().Warn("advice digest post failed", "channel", chID, "err", err)
			}
			failed = err != nil // a repository that was not read costs its own line only
		}
		if failed { // nothing was posted: the next tick of this minute tries again
			a.digestSent.forget(dedupKey)
		}
	}
}
