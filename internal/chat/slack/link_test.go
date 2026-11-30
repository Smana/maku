// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"strings"
	"testing"
)

// `@factory link` answers the user alone with the link page, names them for the page when Slack
// says, and drafts nothing; `@factory unlink` removes the link; with the broker's link off, both
// say so.
func TestLinkCommands(t *testing.T) {
	rig := newAppRig(t, Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2})
	rig.slack.names = map[string][2]string{"U02DEF": {"dana.h", "dana"}}
	rig.mention("C03", "1729.0001", "<@U0BOT>  Link ")
	// The code goes in a direct message (the user's id as channel); the thread gets a pointer only.
	dms := rig.slack.dms("U02DEF")
	if len(dms) != 1 || dms[0].thread != "" || !strings.HasPrefix(dms[0].text, "Open the link page: <https://rooms.example/link/slack?code=abcdefghijklmnopqrstuvwxyz|link your Slack user>\nhttps://rooms.example/link/slack?code=abcdefghijklmnopqrstuvwxyz\nIt works once") ||
		!strings.Contains(dms[0].text, "Keep it to yourself") {
		t.Fatalf("%+v", dms)
	}
	for _, p := range rig.posts() {
		if p.channel == "U02DEF" {
			continue
		}
		if p.channel != "C03" || p.thread != "1729.0001" || strings.Contains(p.text, "code=") || strings.Contains(p.text, "rooms.example") || !strings.Contains(p.text, "direct message") {
			t.Fatalf("channel post is not a bare pointer: %+v", p)
		}
	}
	if len(rig.slack.whispers()) != 0 || len(rig.broker.links) != 1 || rig.broker.links[0] != "T01ABC/U02DEF/dana.h/dana" {
		t.Fatalf("an ephemeral or a proposal: %v", rig.broker.links)
	}
	if rig.metrics.count("events", "link") != 1 {
		t.Fatal("uncounted")
	}
	rig.broker.unlinked["T01ABC/U02DEF"] = true
	rig.mention("C03", "1729.0002", "<@U0BOT> unlink")
	rig.mention("C03", "1729.0003", "<@U0BOT> unlink")
	w := rig.slack.dms("U02DEF")
	if len(w) != 3 || !strings.HasPrefix(w[1].text, "Unlinked:") || !strings.HasPrefix(w[2].text, "Nothing to unlink") {
		t.Fatalf("%+v", w)
	}
	rig.broker.linkErr = ErrUnknownTool
	rig.mention("C03", "1729.0004", "<@U0BOT> link")
	if w := rig.slack.dms("U02DEF"); !strings.Contains(w[len(w)-1].text, "not turned on here") {
		t.Fatalf("off: %+v", w[len(w)-1])
	}
	rig.broker.linkErr = Refused("too_many_codes: too many links are waiting")
	rig.mention("C03", "1729.0005", "<@U0BOT> link")
	if w := rig.slack.dms("U02DEF"); !strings.HasPrefix(w[len(w)-1].text, "Link refused: too_many_codes") {
		t.Fatalf("refused: %+v", w[len(w)-1])
	}
	// "link" inside a title is a proposal, never the command.
	rig.mention("C03", "1729.0006", "<@U0BOT> docs: link the runbook")
	if p := rig.lastPost(); p.meta == nil {
		t.Fatalf("a proposal with the word link: %+v", p)
	}
}

// A failed DM falls back to an ephemeral in the channel itself, without thread_ts, and no post
// in the channel carries the URL.
func TestLinkDMFailureFallsBackToChannelEphemeral(t *testing.T) {
	rig := newAppRig(t, Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2})
	rig.slack.failPosts = 1
	rig.mention("C03", "1729.0001", "<@U0BOT> link")
	w := rig.slack.whispers()
	if len(w) != 1 || w[0].channel != "C03" || w[0].thread != "" || w[0].user != "U02DEF" || !strings.Contains(w[0].text, "code=") {
		t.Fatalf("%+v", w)
	}
	for _, p := range rig.posts() {
		if strings.Contains(p.text, "code=") {
			t.Fatalf("the URL reached a post: %+v", p)
		}
	}
}
