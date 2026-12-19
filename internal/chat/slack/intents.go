// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"regexp"
	"strings"

	"github.com/Smana/maku/internal/intent"
)

// Slack text decoding and PR-review mention parsing. Tier-1 LLM intent classification was retired
// in Slack v6 (D7): filed threads stay silent unless @maku is mentioned, and explicit mentions use
// Tier-0 phrase routing only.

var slackURLMarkupRE = regexp.MustCompile(`<((?:https?)://[^|>\s]+)(?:\|[^>]*)?>`)

// slackDecode undoes the three entities Slack puts in a message's text, so Tier-0 phrases and team
// comments see what the person typed, not the transport's spelling of it.
func slackDecode(s string) string {
	return strings.NewReplacer("&lt;", "<", "&gt;", ">", "&amp;", "&").Replace(s)
}

// unwrapSlackLinks strips Slack's <url|label> link formatting into bare URLs while preserving the
// surrounding text, so the planner and outcome inference read pull request URLs directly.
func unwrapSlackLinks(s string) string {
	return slackURLMarkupRE.ReplaceAllString(slackDecode(s), "$1")
}

// reviewMention reports whether a mention text carries a GitHub pull request URL and asks for a
// review, returning the repository and pull request number (phase F4/F6).
func reviewMention(text string) (repo string, pr int, ok bool) {
	return intent.MentionReview(unwrapSlackLinks(text))
}
