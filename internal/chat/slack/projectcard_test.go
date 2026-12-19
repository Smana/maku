// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/projectwire"
)

type lookupCall struct {
	selector string
	user     string
	repos    []string
}

type projectCardBroker struct {
	BrokerAPI
	mu          sync.Mutex
	projects    map[string]chat.Project
	projErr     error
	lookupErr   error
	projCalls   []string
	lookupCalls []lookupCall
	cards       map[string]chat.ProjectCard // project+"/"+channel -> card
	cardErr     error
}

func (b *projectCardBroker) Project(_ context.Context, id string) (chat.Project, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.projCalls = append(b.projCalls, id)
	if b.projErr != nil {
		return chat.Project{}, b.projErr
	}
	if p, ok := b.projects[id]; ok {
		return p, nil
	}
	return chat.Project{}, &chat.RouteError{Status: http.StatusNotFound, Code: "not_found"}
}

func (b *projectCardBroker) LookupProject(_ context.Context, selector, user string, repos []string) (chat.Project, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.lookupCalls = append(b.lookupCalls, lookupCall{selector: selector, user: user, repos: slices.Clone(repos)})
	if b.lookupErr != nil {
		return chat.Project{}, b.lookupErr
	}
	if b.projErr != nil {
		return chat.Project{}, b.projErr
	}
	sel, err := projectwire.ParseSelector(selector)
	if err != nil {
		return chat.Project{}, &chat.RouteError{Status: http.StatusBadRequest, Code: "bad_request"}
	}
	for _, p := range b.projects {
		if sel.Matches(p.ID, p.Repository, p.Issue) {
			return p, nil
		}
	}
	return chat.Project{}, &chat.RouteError{Status: http.StatusNotFound, Code: "not_found"}
}

func (b *projectCardBroker) GetProjectCard(_ context.Context, project, channel string) (chat.ProjectCard, bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.cardErr != nil {
		return chat.ProjectCard{}, false, b.cardErr
	}
	c, ok := b.cards[project+"/"+channel]
	return c, ok, nil
}

func (b *projectCardBroker) PutProjectCard(_ context.Context, project, channel, message string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.cardErr != nil {
		return b.cardErr
	}
	if b.cards == nil {
		b.cards = map[string]chat.ProjectCard{}
	}
	b.cards[project+"/"+channel] = chat.ProjectCard{Project: project, Channel: channel, Message: message}
	return nil
}

func (b *projectCardBroker) projectCallCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.projCalls)
}

func sampleProjectView(id string, restricted int, memberCount int) chat.Project {
	cost := int64(4250000) // $4.25
	var costPtr *int64
	if restricted == 0 {
		costPtr = &cost
	}
	members := make([]projectwire.Member, 0, memberCount)
	for i := 1; i <= memberCount; i++ {
		state := "open"
		if i <= 4 {
			state = "closed"
		}
		m := projectwire.Member{
			Issue:  100 + i,
			Title:  fmt.Sprintf("Task %d", i),
			URL:    fmt.Sprintf("https://github.com/Smana/ai-native-ref/issues/%d", 100+i),
			State:  state,
			Author: "alice",
			Status: &projectwire.Status{Kind: "running", Icon: "●", Text: "Running"},
		}
		if i == 1 {
			m.Room = "aaaaaaaa"
			m.PullRequests = []projectwire.PullRequest{{
				Repository: "Smana/ai-native-ref",
				Number:     55,
				State:      "open",
				URL:        "https://github.com/Smana/ai-native-ref/pull/55",
			}}
		}
		if i == 2 {
			m.Room = "bbbbbbbb" // DM-bound thread — must never leak a DM link into a public card
		}
		members = append(members, m)
	}
	return chat.Project{
		View: projectwire.View{
			Schema:       projectwire.Schema,
			ID:           id,
			Title:        "Auth <!channel> rollout <https://evil.example|click>",
			URL:          "https://rooms.example/projects/" + id,
			Repository:   "Smana/ai-native-ref",
			Issue:        412,
			State:        "open",
			Progress:     projectwire.Progress{Done: 4, Total: 6},
			NeedsYou:     2,
			CostMicroUSD: costPtr,
			Restricted:   restricted,
			Groups:       []projectwire.Group{{Repository: "Smana/ai-native-ref", Members: members}},
		},
	}
}

// controlledTimer drives ProjectCardAfter deterministically with zero time.Sleep.
type controlledTimer struct {
	mu     sync.Mutex
	delays []time.Duration
	chans  []chan time.Time
	notify chan struct{}
}

func newControlledTimer() *controlledTimer {
	return &controlledTimer{notify: make(chan struct{}, 32)}
}

func (c *controlledTimer) after(d time.Duration) <-chan time.Time {
	ch := make(chan time.Time, 1)
	c.mu.Lock()
	c.delays = append(c.delays, d)
	c.chans = append(c.chans, ch)
	c.mu.Unlock()
	select {
	case c.notify <- struct{}{}:
	default:
	}
	return ch
}

func (c *controlledTimer) waitScheduled(t *testing.T, count int) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		c.mu.Lock()
		n := len(c.chans)
		c.mu.Unlock()
		if n >= count {
			return
		}
		select {
		case <-c.notify:
		case <-deadline:
			t.Fatalf("timed out waiting for %d scheduled timers (got %d)", count, n)
		}
	}
}

func (c *controlledTimer) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.chans)
}

func (c *controlledTimer) firstDelay() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.delays) == 0 {
		return 0
	}
	return c.delays[0]
}

func (c *controlledTimer) fireLatest() {
	c.mu.Lock()
	ch := c.chans[len(c.chans)-1]
	c.mu.Unlock()
	ch <- time.Now()
}

func TestProjectUpdatedDebouncesAndUpdatesInPlace(t *testing.T) {
	projID := "pppppppp"
	rig := newAppRig(t, Channel{
		Repositories: []string{"Smana/ai-native-ref"},
		MaxCostUSD:   2,
		FeedMode:     FeedModeAll,
		ProjectCards: boolPtr(true),
	})
	pb := &projectCardBroker{
		BrokerAPI: rig.broker,
		projects:  map[string]chat.Project{projID: sampleProjectView(projID, 0, 18)},
	}
	rig.app.Broker = pb
	rig.threads.put("aaaaaaaa", Thread{Channel: "C03", TS: "1729.0001", RootMessageID: "1729.0001"})
	rig.threads.put("bbbbbbbb", Thread{Channel: "D0123ABC", TS: "1729.0002", IsDM: true})

	timer := newControlledTimer()
	rig.app.ProjectCardAfter = timer.after

	// 1. Burst of 5 project.updated webhooks for the same (channel, project) coalesces into ONE refresh.
	// Synchronize after each webhook so the 1-deep reset channel is observed deterministically under -race.
	for i := range 5 {
		rig.webhook(`{"type":"project.updated","project":"` + projID + `","repo":"Smana/ai-native-ref","state":"open"}`)
		timer.waitScheduled(t, i+1)
	}
	if d := timer.firstDelay(); d != 5*time.Second {
		t.Fatalf("debounce delay = %v, want 5s", d)
	}
	if pb.projectCallCount() != 0 {
		t.Fatalf("project fetched before 5s debounce fired: %d calls", pb.projectCallCount())
	}

	// Fire the latest timer and wait for the refresh (post + PutProjectCard + metric) to complete.
	timer.fireLatest()
	waitUntil(t, func() bool { return rig.metrics.counted("project_card")["opened"] == 1 })

	if pb.projectCallCount() != 1 {
		t.Fatalf("burst made %d Project reads, want 1", pb.projectCallCount())
	}
	posts := rig.posts()
	card := posts[0]
	if card.channel != "C03" || card.thread != "" {
		t.Fatalf("project card = %+v, want top-level in C03", card)
	}
	body := card.text + "\n" + string(card.blocks)
	for _, want := range []string{
		"Auth &lt;!channel&gt; rollout &lt;https://evil.example|click&gt;",
		"Smana/ai-native-ref#412",
		"4/6 done",
		"Needs attention: 2",
		"$4.25",
		"<https://rooms.example/projects/" + projID + "|Open Project>",
		"Smana/ai-native-ref#101",
		"@alice",
		"PR #55",
		"https://slack.com/archives/C03/p17290001|thread",
		"+3 more",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("project card missing %q:\n%s", want, body)
		}
	}
	for _, forbidden := range []string{"<!channel>", "<https://evil.example|", "D0123ABC", "Smana/ai-native-ref#116"} {
		if strings.Contains(body, forbidden) {
			t.Errorf("project card leaked %q:\n%s", forbidden, body)
		}
	}
	if got := rig.metrics.counted("project_card"); got["opened"] != 1 {
		t.Fatalf("project_card metrics = %v, want opened=1", got)
	}

	// 2. Subsequent project.updated edits the SAME card in place via chat.update (no second post).
	updated := sampleProjectView(projID, 1, 5) // restricted > 0 -> cost must be omitted
	updated.Progress.Done = 5
	pb.mu.Lock()
	pb.projects[projID] = updated
	pb.mu.Unlock()

	prevTimers := timer.count()
	rig.webhook(`{"type":"project.updated","project":"` + projID + `","repo":"Smana/ai-native-ref","state":"open"}`)
	timer.waitScheduled(t, prevTimers+1)
	timer.fireLatest()
	waitUntil(t, func() bool { return rig.metrics.counted("project_card")["updated"] == 1 })

	if len(rig.posts()) != 1 {
		t.Fatalf("second project.updated posted a second card: %d posts", len(rig.posts()))
	}
	upd := rig.slack.updatesMade()[0]
	if upd.ts != card.ts || !strings.Contains(upd.text+string(upd.blocks), "5/6 done") {
		t.Fatalf("update = %+v, want ts=%s with 5/6 done", upd, card.ts)
	}
	if strings.Contains(upd.text+string(upd.blocks), "$4.25") {
		t.Fatalf("cost leaked when restricted > 0:\n%s\n%s", upd.text, upd.blocks)
	}
	if got := rig.metrics.counted("project_card"); got["updated"] != 1 {
		t.Fatalf("project_card metrics = %v, want updated=1", got)
	}

	if err := rig.app.Wait(t.Context()); err != nil {
		t.Fatalf("Wait: %v", err)
	}
}

func TestProjectCardLock3PrivateAndDisabledChannel(t *testing.T) {
	t.Run("private umbrella posts restricted stub with zero private text", func(t *testing.T) {
		projID := "qqqqqqqq"
		rig := newAppRig(t, Channel{
			Repositories: []string{"Smana/secret-repo"},
			MaxCostUSD:   2,
			ProjectCards: boolPtr(true),
		})
		pb := &projectCardBroker{
			BrokerAPI: rig.broker,
			projects: map[string]chat.Project{
				projID: {
					View: projectwire.View{
						Schema:     projectwire.Schema,
						ID:         projID,
						URL:        "https://rooms.example/projects/" + projID,
						State:      "open",
						Restricted: 3,
						Groups:     []projectwire.Group{},
					},
					Private: true,
				},
			},
		}
		rig.app.Broker = pb
		timer := newControlledTimer()
		rig.app.ProjectCardAfter = timer.after

		rig.webhook(`{"type":"project.updated","project":"` + projID + `","repo":"Smana/secret-repo","state":"open"}`)
		timer.waitScheduled(t, 1)
		timer.fireLatest()
		waitUntil(t, func() bool { return rig.metrics.counted("project_card")["restricted"] == 1 })

		card := rig.lastPost()
		body := card.text + "\n" + string(card.blocks)
		if !strings.Contains(body, "Private project") || !strings.Contains(body, "https://rooms.example/projects/"+projID) {
			t.Fatalf("restricted stub = %s", body)
		}
		if strings.Contains(body, "Smana/secret-repo") {
			t.Fatalf("private umbrella leaked repo name: %s", body)
		}
		if got := rig.metrics.counted("project_card"); got["restricted"] != 1 {
			t.Fatalf("project_card metrics = %v, want restricted=1", got)
		}
		if err := rig.app.Wait(t.Context()); err != nil {
			t.Fatalf("Wait: %v", err)
		}
	})

	t.Run("projectCards disabled ignores project.updated", func(t *testing.T) {
		rig := newAppRig(t, Channel{
			Repositories: []string{"Smana/ai-native-ref"},
			MaxCostUSD:   2,
			ProjectCards: boolPtr(false),
		})
		pb := &projectCardBroker{BrokerAPI: rig.broker}
		rig.app.Broker = pb
		rig.webhook(`{"type":"project.updated","project":"pppppppp","repo":"Smana/ai-native-ref","state":"open"}`)
		if err := rig.app.Wait(t.Context()); err != nil {
			t.Fatalf("Wait: %v", err)
		}
		if pb.projectCallCount() != 0 || len(rig.posts()) != 0 {
			t.Fatalf("disabled channel processed project.updated: calls=%d posts=%d", pb.projectCallCount(), len(rig.posts()))
		}
	})

	t.Run("Wait cancels pending debounce cleanly without calling broker", func(t *testing.T) {
		rig := newAppRig(t, Channel{
			Repositories: []string{"Smana/ai-native-ref"},
			MaxCostUSD:   2,
			ProjectCards: boolPtr(true),
		})
		pb := &projectCardBroker{BrokerAPI: rig.broker}
		rig.app.Broker = pb
		timer := newControlledTimer()
		rig.app.ProjectCardAfter = timer.after

		rig.webhook(`{"type":"project.updated","project":"pppppppp","repo":"Smana/ai-native-ref","state":"open"}`)
		timer.waitScheduled(t, 1)

		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if err := rig.app.Wait(ctx); err != nil {
			t.Fatalf("Wait did not stop pending debounce: %v", err)
		}
		if pb.projectCallCount() != 0 || len(rig.posts()) != 0 {
			t.Fatalf("cancelled debounce ran: calls=%d posts=%d", pb.projectCallCount(), len(rig.posts()))
		}
	})
}

func TestProjectOnDemandCommand(t *testing.T) {
	t.Run("channel mention resolves id and case-insensitive owner/name#N via broker", func(t *testing.T) {
		rig := newAppRig(t, Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2})
		pb := &projectCardBroker{
			BrokerAPI: rig.broker,
			projects: map[string]chat.Project{
				"pppppppp": sampleProjectView("pppppppp", 0, 3),
			},
		}
		rig.app.Broker = pb

		rig.mention("C03", "1729.0100", "<@U0BOT> project pppppppp")
		if p := rig.lastPost(); p.channel != "C03" || p.thread != "1729.0100" || !strings.Contains(p.text+string(p.blocks), "4/6 done") {
			t.Fatalf("@maku project <id> = %+v", p)
		}

		// Case-insensitive owner/name#N resolves server-side without local hashing.
		rig.mention("C03", "1729.0200", "<@U0BOT> project smana/AI-NATIVE-REF#412")
		if p := rig.lastPost(); p.channel != "C03" || p.thread != "1729.0200" || !strings.Contains(p.text+string(p.blocks), "pppppppp") {
			t.Fatalf("@maku project owner/name#N = %+v", p)
		}
		if len(pb.lookupCalls) != 2 || pb.lookupCalls[1].user != "" || !slices.Equal(pb.lookupCalls[1].repos, []string{"Smana/ai-native-ref"}) {
			t.Fatalf("lookupCalls = %+v, want channel repos passed with empty user", pb.lookupCalls)
		}
		if len(rig.broker.handoffCalls()) != 0 {
			t.Fatal("@maku project triggered handoff planner")
		}
	})

	t.Run("channel refuses unserved repository by selector, id, or private stub", func(t *testing.T) {
		rig := newAppRig(t, Channel{Repositories: []string{"Smana/pub"}, MaxCostUSD: 2})
		secretProj := sampleProjectView("s234567a", 0, 2)
		secretProj.Repository = "Smana/secret"
		secretProj.Issue = 99
		privStub := chat.Project{
			View: projectwire.View{
				Schema: projectwire.Schema, ID: "q234567b", URL: "https://rooms.example/projects/q234567b",
				State: "open", Restricted: 2, Groups: []projectwire.Group{},
			},
			Private: true,
		}
		pb := &projectCardBroker{
			BrokerAPI: rig.broker,
			projects:  map[string]chat.Project{"s234567a": secretProj, "q234567b": privStub},
		}
		rig.app.Broker = pb

		// Unserved owner/name#N refused before even calling the broker.
		rig.mention("C03", "1729.0300", "<@U0BOT> project smana/secret#99")
		if p := rig.lastPost(); p.text != projectNotFoundLine {
			t.Fatalf("unserved repo selector = %+v, want not found", p)
		}
		if len(pb.lookupCalls) != 0 {
			t.Fatalf("unserved repo selector hit broker: %+v", pb.lookupCalls)
		}

		// Even if a broker returned an unserved repo or private stub for an ID lookup, the channel
		// adapter refuses to post it (defense in depth).
		rig.mention("C03", "1729.0301", "<@U0BOT> project s234567a")
		if p := rig.lastPost(); p.text != projectNotFoundLine {
			t.Fatalf("unserved repo by ID = %+v, want not found", p)
		}
		rig.mention("C03", "1729.0302", "<@U0BOT> project q234567b")
		if p := rig.lastPost(); p.text != projectNotFoundLine {
			t.Fatalf("private stub by ID in public channel = %+v, want not found", p)
		}
	})

	t.Run("DM-only install passes requesting user and handles unlinked, unauthorized, and authorized", func(t *testing.T) {
		// Zero channels configured (DM-only install).
		rig := newAppRig(t, Channel{})
		rig.app.Channels = nil
		pb := &projectCardBroker{
			BrokerAPI: rig.broker,
			projects:  map[string]chat.Project{"pppppppp": sampleProjectView("pppppppp", 0, 2)},
		}
		rig.app.Broker = pb

		// Case-insensitive owner/name#N works in DM with zero configured channels and passes ev.User.
		got := rig.app.dm(t.Context(), slackEvent{Type: "message", Channel: dmChan, User: "U02DEF", TS: "1729.0001", Text: "project smana/AI-NATIVE-REF#412"})
		if p := rig.lastPost(); got != "answered" || p.channel != dmChan || !strings.Contains(p.text+string(p.blocks), "Open Project") {
			t.Fatalf("DM authorized project = %q %+v", got, p)
		}
		if len(pb.lookupCalls) != 1 || pb.lookupCalls[0].user != "U02DEF" || pb.lookupCalls[0].repos != nil {
			t.Fatalf("DM lookupCalls = %+v, want user=U02DEF repos=nil", pb.lookupCalls)
		}

		// Unlinked DM user (broker 403 not_linked) gets clear link guidance.
		pb.lookupErr = &chat.RouteError{Status: http.StatusForbidden, Code: "not_linked"}
		got = rig.app.dm(t.Context(), slackEvent{Type: "message", Channel: dmChan, User: "U99NEW", TS: "1729.0002", Text: "project pppppppp"})
		if p := rig.lastPost(); got != "refused" || !strings.Contains(p.text, "not linked") || !strings.Contains(p.text, "`link`") {
			t.Fatalf("DM unlinked = %q %+v", got, p)
		}

		// Unauthorized DM user (broker 404 not_found) gets not-found refusal.
		pb.lookupErr = &chat.RouteError{Status: http.StatusNotFound, Code: "not_found"}
		got = rig.app.dm(t.Context(), slackEvent{Type: "message", Channel: dmChan, User: "U03EVE", TS: "1729.0003", Text: "project pppppppp"})
		if p := rig.lastPost(); got != "refused" || p.text != projectNotFoundLine {
			t.Fatalf("DM unauthorized = %q %+v", got, p)
		}

		// Invalid selector refused before calling broker.
		pb.lookupErr = nil
		got = rig.app.dm(t.Context(), slackEvent{Type: "message", Channel: dmChan, User: "U02DEF", TS: "1729.0004", Text: "project not-valid"})
		if p := rig.lastPost(); got != "refused" || p.text != projectUsageLine {
			t.Fatalf("DM bad project = %q %+v", got, p)
		}
	})
}

func TestProjectCardSelfHealsDeletedMessage(t *testing.T) {
	projID := "pppppppp"
	rig := newAppRig(t, Channel{
		Repositories: []string{"Smana/ai-native-ref"},
		MaxCostUSD:   2,
		ProjectCards: boolPtr(true),
	})
	pb := &projectCardBroker{
		BrokerAPI: rig.broker,
		projects:  map[string]chat.Project{projID: sampleProjectView(projID, 0, 2)},
		cards: map[string]chat.ProjectCard{
			projID + "/C03": {Project: projID, Channel: "C03", Message: "1729.9999"},
		},
	}
	rig.app.Broker = pb
	rig.slack.updateErr = errors.New("slackapp: slack: message_not_found")
	timer := newControlledTimer()
	rig.app.ProjectCardAfter = timer.after

	rig.webhook(`{"type":"project.updated","project":"` + projID + `","repo":"Smana/ai-native-ref","state":"open"}`)
	timer.waitScheduled(t, 1)
	timer.fireLatest()
	waitUntil(t, func() bool { return rig.metrics.counted("project_card")["opened"] == 1 })

	posts := rig.posts()
	if posts[0].channel != "C03" || posts[0].thread != "" {
		t.Fatalf("replacement card = %+v, want top-level in C03", posts[0])
	}
	pb.mu.Lock()
	saved := pb.cards[projID+"/C03"]
	pb.mu.Unlock()
	if saved.Message != posts[0].ts {
		t.Fatalf("saved card binding = %q, want replacement ts %q", saved.Message, posts[0].ts)
	}
	if got := rig.metrics.counted("project_card"); got["opened"] != 1 || got["error"] != 0 {
		t.Fatalf("project_card metrics = %v, want opened=1 error=0", got)
	}
	if err := rig.app.Wait(t.Context()); err != nil {
		t.Fatalf("Wait: %v", err)
	}
}

func TestJoinProjectMemberLinesTruncatesOnWholeLines(t *testing.T) {
	lines := make([]string, 0, 10)
	for i := 1; i <= 10; i++ {
		lines = append(lines, fmt.Sprintf("• <https://github.com/Smana/very-long-repo-name/issues/%d|Smana/very-long-repo-name#%d> · ● Running · @alice · <https://github.com/Smana/very-long-repo-name/pull/%d|PR #%d>", i, i, i, i))
	}
	body := joinProjectMemberLines(lines, 2, "https://rooms.example/projects/pppppppp", 420)
	if len([]rune(body)) > 420 {
		t.Fatalf("body length = %d, exceeds 420:\n%s", len([]rune(body)), body)
	}
	// Every rendered line must be either an intact original line or the "+N more" trailer (zero broken mrkdwn).
	gotLines := strings.Split(body, "\n")
	if len(gotLines) < 2 {
		t.Fatalf("expected at least one line plus trailer, got %q", body)
	}
	if strings.Count(body, "<") != strings.Count(body, ">") {
		t.Fatalf("unbalanced mrkdwn brackets in truncated body:\n%s", body)
	}
	keptCount := len(gotLines) - 1
	wantMore := fmt.Sprintf("+%d more", (len(lines)-keptCount)+2)
	if !strings.Contains(gotLines[len(gotLines)-1], wantMore) {
		t.Fatalf("trailer = %q, want %q", gotLines[len(gotLines)-1], wantMore)
	}
}

func waitUntil(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out waiting for condition")
}
