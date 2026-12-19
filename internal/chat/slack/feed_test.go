// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/projectwire"
	"github.com/Smana/maku/internal/roomview"
	"github.com/Smana/maku/internal/summary"
)

type feedTestBroker struct {
	BrokerAPI
	task     TaskResult
	taskErr  error
	projects map[string]chat.ChatProject
	projErr  error
}

func (b *feedTestBroker) Task(context.Context, string) (TaskResult, error) {
	if b.taskErr != nil {
		return TaskResult{}, b.taskErr
	}
	return b.task, nil
}

func (b *feedTestBroker) Project(_ context.Context, id string) (chat.ChatProject, error) {
	if b.projErr != nil {
		return chat.ChatProject{}, b.projErr
	}
	if p, ok := b.projects[id]; ok {
		return p, nil
	}
	return chat.ChatProject{}, &chat.RouteError{Status: 404, Code: "not_found"}
}

func sampleFeedSummary() summary.Summary {
	var s summary.Summary
	s.APIVersion = summary.APIVersion
	s.Room = "aaaaaaaa"
	s.URL = "https://rooms.example/r/aaaaaaaa"
	s.Status.Repository = "Smana/ai-native-ref"
	s.Status.Phase = "Implementing"
	s.Status.State = summary.StateRunning
	s.Status.Issue = &envelope.IssueFact{
		Number:     42,
		URL:        "https://github.com/Smana/ai-native-ref/issues/42",
		Title:      "Fix <!channel> <https://evil.example|click> login timeout",
		Author:     "issue-author",
		LabelledBy: "alice",
	}
	s.Status.Project = &projectwire.Ref{
		ID:    "pppppppp",
		Title: "Auth rollout",
	}
	return s
}

func summaryChangeSet() roomview.ChangeSet { return roomview.ChangeSet{} }

func boolPtr(v bool) *bool { return &v }

func TestUniversalFeed_AllModeOpensAndUpdatesRootInPlace(t *testing.T) {
	rig := newAppRig(t, Channel{
		Repositories: []string{"Smana/ai-native-ref"},
		MaxCostUSD:   2,
		FeedMode:     FeedModeAll,
	})
	sum := sampleFeedSummary()
	fb := &feedTestBroker{
		BrokerAPI: rig.broker,
		task:      taskFromSummary(sum, summaryChangeSet()),
		projects: map[string]chat.ChatProject{
			"pppppppp": {
				View: projectwire.View{
					Schema:   projectwire.Schema,
					ID:       "pppppppp",
					Title:    "Auth rollout <!here>",
					URL:      "https://rooms.example/projects/pppppppp",
					Progress: projectwire.Progress{Done: 2, Total: 5},
				},
			},
		},
	}
	rig.app.Broker = fb

	// 1. room.task_triaged on an unbound room (origin: MCP/Web/CLI/GitHub) opens ONE root message.
	rig.webhook(`{"type":"room.task_triaged","room":"aaaaaaaa","repo":"Smana/ai-native-ref"}`)
	posts := rig.posts()
	if len(posts) != 1 {
		t.Fatalf("posts = %d, want 1 root message: %+v", len(posts), posts)
	}
	root := posts[0]
	if root.channel != "C03" || root.thread != "" {
		t.Fatalf("root post = %+v, want top-level in C03", root)
	}
	if root.meta == nil || root.meta.EventType != filedEventType {
		t.Fatalf("root metadata = %+v, want %s", root.meta, filedEventType)
	}
	mark, ok := root.meta.markerPayload()
	if !ok || mark.Room != "aaaaaaaa" || mark.Repo != "Smana/ai-native-ref" {
		t.Fatalf("root marker = %+v (ok=%v)", mark, ok)
	}
	for _, want := range []string{
		"Smana/ai-native-ref#42",
		"Fix &lt;!channel&gt; &lt;https://evil.example|click&gt; login timeout",
		"By @alice",
		"Project: Auth rollout &lt;!here&gt; (2/5)",
		"<https://rooms.example/r/aaaaaaaa|Open Room>",
		"Replies mirror to Maku Team · mention `@maku` to command",
	} {
		if !strings.Contains(root.text, want) {
			t.Errorf("root text %q missing %q", root.text, want)
		}
	}
	for _, forbidden := range []string{"<!channel>", "<!here>", "<https://evil.example|"} {
		if strings.Contains(root.text, forbidden) {
			t.Errorf("root text %q leaked active markup %q", root.text, forbidden)
		}
	}
	th, found, err := rig.threads.Get(t.Context(), "aaaaaaaa")
	if err != nil || !found {
		t.Fatalf("thread not bound: found=%v err=%v", found, err)
	}
	if th.Channel != "C03" || th.TS != root.ts || th.RootMessageID != root.ts || th.ProjectID != "pppppppp" {
		t.Fatalf("bound thread = %+v, want root=%s project=pppppppp", th, root.ts)
	}
	if c := rig.metrics.counted("feed"); c["all/opened"] != 1 {
		t.Fatalf("feed metrics = %v, want all/opened=1", c)
	}

	// 2. Subsequent meaningful events update the root message in place and post compact thread lines.
	sum.Status.PR = &envelope.PRFact{Number: 12, URL: "https://github.com/Smana/ai-native-ref/pull/12"}
	fb.task = taskFromSummary(sum, summaryChangeSet())
	rig.webhook(`{"type":"room.pr_opened","room":"aaaaaaaa","repo":"Smana/ai-native-ref","pr":12}`)

	sum.Status.Phase = "AwaitingHuman"
	sum.Status.State = summary.StateWaiting
	sum.Status.ReasonCode = "approval"
	fb.task = taskFromSummary(sum, summaryChangeSet())
	rig.webhook(`{"type":"room.waiting_for_human","room":"aaaaaaaa","repo":"Smana/ai-native-ref","reason":"approval"}`)

	rig.webhook(`{"type":"room.verdict_posted","room":"aaaaaaaa","repo":"Smana/ai-native-ref","pr":12}`)

	sum.Status.Phase = "Done"
	sum.Status.State = summary.StateDone
	fb.task = taskFromSummary(sum, summaryChangeSet())
	rig.webhook(`{"type":"room.ended","room":"aaaaaaaa","repo":"Smana/ai-native-ref","state":"done"}`)

	sum.Status.Phase = "Merged"
	fb.task = taskFromSummary(sum, summaryChangeSet())
	rig.webhook(`{"type":"room.merged","room":"aaaaaaaa","repo":"Smana/ai-native-ref","pr":12}`)

	sum.Status.Phase = "Reverted"
	fb.task = taskFromSummary(sum, summaryChangeSet())
	rig.webhook(`{"type":"room.reverted","room":"aaaaaaaa","repo":"Smana/ai-native-ref","pr":12}`)

	// Verify root message was updated in place for all 6 events.
	var rootUpdates []post
	for _, u := range rig.slack.updatesMade() {
		if u.ts == root.ts {
			rootUpdates = append(rootUpdates, u)
		}
	}
	if len(rootUpdates) != 6 {
		t.Fatalf("root updates = %d, want 6: %+v", len(rootUpdates), rootUpdates)
	}
	if !strings.Contains(rootUpdates[0].text, "#12") {
		t.Errorf("pr_opened root update = %q, want PR #12", rootUpdates[0].text)
	}
	if !strings.Contains(rootUpdates[4].text, "Merged #12") {
		t.Errorf("merged root update = %q, want Merged #12", rootUpdates[4].text)
	}
	if !strings.Contains(rootUpdates[5].text, "Reverted #12") {
		t.Errorf("reverted root update = %q, want Reverted #12", rootUpdates[5].text)
	}
	// Thread entries (excluding root): PR opened, waiting, ended (merged/reverted edited end line).
	for _, p := range rig.posts()[1:] {
		if p.thread != root.ts {
			t.Errorf("subsequent post %+v is not in thread %s", p, root.ts)
		}
	}
	if c := rig.metrics.counted("feed"); c["all/updated"] != 6 {
		t.Fatalf("feed metrics = %v, want all/updated=6", c)
	}
}

func TestUniversalFeed_MissedTriageOpensOnLaterMeaningfulEvent(t *testing.T) {
	rig := newAppRig(t, Channel{
		Repositories: []string{"Smana/ai-native-ref"},
		MaxCostUSD:   2,
		FeedMode:     FeedModeAll,
	})
	sum := sampleFeedSummary()
	sum.Status.PR = &envelope.PRFact{Number: 9, URL: "https://github.com/Smana/ai-native-ref/pull/9"}
	rig.app.Broker = &feedTestBroker{BrokerAPI: rig.broker, task: taskFromSummary(sum, summaryChangeSet())}

	rig.webhook(`{"type":"room.pr_opened","room":"aaaaaaaa","repo":"Smana/ai-native-ref","pr":9}`)
	if len(rig.posts()) != 1 || rig.posts()[0].thread != "" {
		t.Fatalf("posts = %+v, want 1 root post", rig.posts())
	}
	if c := rig.metrics.counted("feed"); c["all/opened"] != 1 {
		t.Fatalf("feed metrics = %v", c)
	}
}

func TestUniversalFeed_QuietMode(t *testing.T) {
	cases := []struct {
		name     string
		event    string
		wantOpen bool
	}{
		{"triaged ignored", `{"type":"room.task_triaged","room":"aaaaaaaa","repo":"Smana/ai-native-ref"}`, false},
		{"done end ignored", `{"type":"room.ended","room":"aaaaaaaa","repo":"Smana/ai-native-ref","state":"done"}`, false},
		{"stopped end ignored", `{"type":"room.ended","room":"aaaaaaaa","repo":"Smana/ai-native-ref","state":"stopped"}`, false},
		{"pr opened opens", `{"type":"room.pr_opened","room":"aaaaaaaa","repo":"Smana/ai-native-ref","pr":7}`, true},
		{"pr opened without repo field resolves from summary", `{"type":"room.pr_opened","room":"aaaaaaaa","pr":7}`, true},
		{"waiting for human opens", `{"type":"room.waiting_for_human","room":"aaaaaaaa","repo":"Smana/ai-native-ref","reason":"approval"}`, true},
		{"escalated end opens", `{"type":"room.ended","room":"aaaaaaaa","repo":"Smana/ai-native-ref","state":"failed","reason":"ci_red"}`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rig := newAppRig(t, Channel{
				Repositories: []string{"Smana/ai-native-ref"},
				MaxCostUSD:   2,
				FeedMode:     FeedModeQuiet,
			})
			sum := sampleFeedSummary()
			rig.app.Broker = &feedTestBroker{BrokerAPI: rig.broker, task: taskFromSummary(sum, summaryChangeSet())}
			rig.webhook(tc.event)
			if tc.wantOpen {
				if len(rig.posts()) != 1 || rig.posts()[0].thread != "" {
					t.Fatalf("posts = %+v, want 1 root post", rig.posts())
				}
				if c := rig.metrics.counted("feed"); c["quiet/opened"] != 1 {
					t.Fatalf("feed metrics = %v, want quiet/opened=1", c)
				}
			} else {
				if len(rig.posts()) != 0 {
					t.Fatalf("posts = %+v, want none under quiet mode", rig.posts())
				}
				if c := rig.metrics.counted("feed"); len(c) != 0 {
					t.Fatalf("feed metrics = %v, want empty", c)
				}
			}
		})
	}
}

func TestUniversalFeed_OffModeStaysIgnored(t *testing.T) {
	rig := newAppRig(t, Channel{
		Repositories: []string{"Smana/ai-native-ref"},
		MaxCostUSD:   2,
		FeedMode:     FeedModeOff,
	})
	sum := sampleFeedSummary()
	rig.app.Broker = &feedTestBroker{BrokerAPI: rig.broker, task: taskFromSummary(sum, summaryChangeSet())}
	for _, ev := range []string{
		`{"type":"room.task_triaged","room":"aaaaaaaa","repo":"Smana/ai-native-ref"}`,
		`{"type":"room.pr_opened","room":"aaaaaaaa","repo":"Smana/ai-native-ref","pr":7}`,
		`{"type":"room.waiting_for_human","room":"aaaaaaaa","repo":"Smana/ai-native-ref","reason":"approval"}`,
		`{"type":"room.ended","room":"aaaaaaaa","repo":"Smana/ai-native-ref","state":"failed"}`,
	} {
		rig.webhook(ev)
	}
	if len(rig.posts()) != 0 {
		t.Fatalf("feedMode off posted %+v, want none", rig.posts())
	}
}

func TestUniversalFeed_DMTaskNeverOpensChannelThread(t *testing.T) {
	rig := newAppRig(t, Channel{
		Repositories: []string{"Smana/ai-native-ref"},
		MaxCostUSD:   2,
		FeedMode:     FeedModeAll,
	})
	rig.threads.put("aaaaaaaa", Thread{
		Channel:    "D0123ABC",
		TS:         "1729.0001",
		Repository: "Smana/ai-native-ref",
		Author:     "U02DEF",
		IsDM:       true,
	})
	rig.webhook(`{"type":"room.task_triaged","room":"aaaaaaaa","repo":"Smana/ai-native-ref"}`)
	for _, p := range rig.posts() {
		if p.channel == "C03" {
			t.Fatalf("DM task leaked into channel C03: %+v", p)
		}
	}
	if c := rig.metrics.counted("feed"); len(c) != 0 {
		t.Fatalf("DM task counted feed metrics: %v", c)
	}
}

func TestUniversalFeed_RestrictedPrivateRoomLeaksNothing(t *testing.T) {
	rig := newAppRig(t, Channel{
		Repositories: []string{"Smana/secret-repo"},
		MaxCostUSD:   2,
		FeedMode:     FeedModeAll,
	})
	fb := &feedTestBroker{
		BrokerAPI: rig.broker,
		task: TaskResult{
			Room:       "aaaaaaaa",
			URL:        "https://rooms.example/r/aaaaaaaa",
			Restricted: true,
		},
	}
	rig.app.Broker = fb

	rig.webhook(`{"type":"room.task_triaged","room":"aaaaaaaa","repo":"Smana/secret-repo"}`)
	posts := rig.posts()
	if len(posts) != 1 {
		t.Fatalf("posts = %+v, want 1 restricted stub", posts)
	}
	root := posts[0]
	if !strings.Contains(root.text, "Private task") || !strings.Contains(root.text, "<https://rooms.example/r/aaaaaaaa|Open in Maku>") {
		t.Fatalf("restricted root = %q", root.text)
	}
	for _, leak := range []string{"secret-repo", "Replies mirror to Maku Team"} {
		if strings.Contains(root.text, leak) {
			t.Errorf("restricted root %q leaked %q", root.text, leak)
		}
	}
	mark, ok := root.meta.markerPayload()
	if !ok || mark.Room != "aaaaaaaa" || mark.Repo != "" {
		t.Fatalf("restricted root metadata leaked repo or missed room: %+v", mark)
	}
	if c := rig.metrics.counted("feed"); c["all/restricted"] != 1 {
		t.Fatalf("feed metrics = %v, want all/restricted=1", c)
	}

	// Subsequent event updates restricted stub in place without leaking private repo in thread.
	rig.webhook(`{"type":"room.pr_opened","room":"aaaaaaaa","repo":"Smana/secret-repo","pr":99}`)
	if len(rig.posts()) != 1 {
		t.Fatalf("restricted pr_opened posted extra thread message: %+v", rig.posts())
	}
	updates := rig.slack.updatesMade()
	if len(updates) != 1 || !strings.Contains(updates[0].text, "Private task") || strings.Contains(updates[0].text, "secret-repo") {
		t.Fatalf("restricted update = %+v", updates)
	}
}

func TestUniversalFeed_SyncOffOmitsMirrorFooterAndPrivateProjectHidden(t *testing.T) {
	rig := newAppRig(t, Channel{
		Repositories:     []string{"Smana/ai-native-ref"},
		MaxCostUSD:       2,
		FeedMode:         FeedModeAll,
		SyncTeamComments: boolPtr(false),
	})
	sum := sampleFeedSummary()
	rig.app.Broker = &feedTestBroker{
		BrokerAPI: rig.broker,
		task:      taskFromSummary(sum, summaryChangeSet()),
		projects: map[string]chat.ChatProject{
			"pppppppp": {
				View:    projectwire.View{ID: "pppppppp", Title: "Secret Project"},
				Private: true,
			},
		},
	}
	rig.webhook(`{"type":"room.task_triaged","room":"aaaaaaaa","repo":"Smana/ai-native-ref"}`)
	root := rig.lastPost()
	for _, forbidden := range []string{"Replies mirror to Maku Team", "Secret Project", "Project:"} {
		if strings.Contains(root.text, forbidden) {
			t.Errorf("root text %q must not include %q", root.text, forbidden)
		}
	}
	th, found, _ := rig.threads.Get(t.Context(), "aaaaaaaa")
	if !found || th.ProjectID != "" {
		t.Fatalf("private project id persisted in thread: %+v", th)
	}
}

func TestUniversalFeed_ErrorCountsMetricAndFailsWebhook(t *testing.T) {
	rig := newAppRig(t, Channel{
		Repositories: []string{"Smana/ai-native-ref"},
		MaxCostUSD:   2,
		FeedMode:     FeedModeAll,
	})
	rig.app.Broker = &feedTestBroker{
		BrokerAPI: rig.broker,
		taskErr:   errors.New("broker down"),
	}
	if st := rig.webhookStatus(`{"type":"room.task_triaged","room":"aaaaaaaa","repo":"Smana/ai-native-ref"}`, "signed"); st != 502 {
		t.Fatalf("status = %d, want 502 on task error", st)
	}
	if c := rig.metrics.counted("feed"); c["all/error"] != 1 {
		t.Fatalf("feed metrics = %v, want all/error=1", c)
	}
}
