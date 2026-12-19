// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/store"
	"github.com/Smana/maku/internal/summary"
)

func TestInboxFallsBackToMine(t *testing.T) {
	mine := repoRoom(roomID, "Smana/a")
	mine.Status.Phase = "Active"
	mine.Status.Task = &v1alpha1.TaskStatus{Phase: "Executing", Issue: 101, IssueAuthor: "dev"}

	other := repoRoom(roomB, "Smana/a")
	other.Status.Phase = "Active"
	other.Status.Task = &v1alpha1.TaskStatus{Phase: "Executing", Issue: 102, IssueAuthor: "bob"}

	w := world(nil)
	roomsOpt := func(s *Server, _ *fanout.Hub, v *hubView) {
		s.Rooms = roomClient(t, mine, other)
		s.PublicURL = "https://rooms.test"
		w.gate(s)
		v.evs = append(v.evs,
			needsFacts(roomID, 1, envelope.TaskFacts{Phase: "Executing"}),
			needsFacts(roomB, 1, envelope.TaskFacts{Phase: "Executing"}),
		)
	}

	t.Run("needs off returns empty inbox block without rooms table", func(t *testing.T) {
		e := setup(t, mcpOn, roomsOpt)
		got := call(t, e, viaRoomctl("dev"), "inbox", map[string]any{})
		if got.isError {
			t.Fatalf("inbox failed: %s", got.text)
		}
		if got.text != "**Nothing is waiting on you.**" {
			t.Fatalf("inbox text = %q, want empty inbox block", got.text)
		}
		var env needsBody
		if err := json.Unmarshal(got.structured, &env); err != nil {
			t.Fatalf("unmarshal structured: %v (%s)", err, got.structured)
		}
		if env.APIVersion != needsVersion || len(env.Items) != 0 {
			t.Fatalf("unexpected envelope: %+v", env)
		}
		if _, err := time.Parse(time.RFC3339, env.Cursor); err != nil {
			t.Fatalf("bad cursor %q: %v", env.Cursor, err)
		}
	})

	t.Run("needs on with empty needs returns empty inbox block", func(t *testing.T) {
		e := setup(t, mcpOn, needsOn, roomsOpt)
		got := call(t, e, viaRoomctl("dev"), "inbox", map[string]any{})
		if got.isError {
			t.Fatalf("inbox failed: %s", got.text)
		}
		if got.text != "**Nothing is waiting on you.**" {
			t.Fatalf("inbox text = %q, want empty inbox block", got.text)
		}
	})

	t.Run("needs on with active needs returns needs/v1 items", func(t *testing.T) {
		e := setup(t, mcpOn, needsOn, worldWithSplitAndMerge(t).gate)
		got := call(t, e, viaRoomctl("dev"), "inbox", map[string]any{})
		if got.isError {
			t.Fatalf("inbox failed: %s", got.text)
		}
		if keys := needKeysOf(t, got); !slices.Equal(keys, []string{"26zfnuxm/plan_confirmation/2238", "3kq7x2ma/merge/2239"}) {
			t.Fatalf("keys = %v", keys)
		}
		if !strings.HasPrefix(got.text, "**Waiting on you**\n") || !strings.Contains(got.text, "#2238") {
			t.Fatalf("expected inbox block, got:\n%s", got.text)
		}
	})

	t.Run("sponsored caller narrows by room even when s.Needs is false", func(t *testing.T) {
		e := setup(t, mcpOn, withSponsored(sponsoredP), sponsoredMergeRoom(t))
		got := call(t, e, bearer("slack-app"), "inbox", map[string]any{"room": roomID})
		if got.isError {
			t.Fatalf("sponsored inbox failed: %s", got.text)
		}
		if keys := needKeysOf(t, got); !slices.Equal(keys, []string{"3kq7x2ma/merge/2239"}) {
			t.Fatalf("sponsored keys = %v", keys)
		}
	})
}

// Phase G5: inbox and /api/needs expose `type`, enforce one entry per task (its most urgent type),
// and drop stale needs for ended tasks.
func TestInboxOneEntryPerTaskWithTypesAndDropsStale(t *testing.T) {
	approval := &store.Approval{ID: "01J9A", RoomID: roomID, Class: "shell", State: "pending",
		RequestedAt: time.Date(2026, 11, 4, 19, 0, 0, 0, time.UTC), ExpiresAt: time.Now().Add(time.Hour)}
	doneApproval := &store.Approval{ID: "01OLD", RoomID: roomB, Class: "shell", State: "pending",
		RequestedAt: time.Date(2026, 11, 4, 18, 0, 0, 0, time.UTC), ExpiresAt: time.Now().Add(time.Hour)}
	w := world(nil)
	w.set(func() { w.writes = map[string][]string{"Smana/a": {"dev"}} })
	e := setup(t, mcpOn, needsOn, w.option(), func(s *Server, _ *fanout.Hub, v *hubView) {
		// roomID has both a merge (type=review) and an approval (type=blocked): only review stays.
		merge := repoRoom(roomID, "Smana/a")
		merge.Status.PendingApprovals = 1
		merge.Status.Task = &v1alpha1.TaskStatus{Phase: "AwaitingHuman", PR: 2239}
		// splitRoom has a split_proposed (type=plan).
		split := repoRoom(splitRoom, "Smana/a")
		split.Status.Task = &v1alpha1.TaskStatus{Phase: "Escalated", Issue: 2238}
		// roomB ended (Done) with a lingering approval: dropped completely.
		done := repoRoom(roomB, "Smana/a")
		done.Status.PendingApprovals = 1
		done.Status.Task = &v1alpha1.TaskStatus{Phase: "Done", Issue: 99}
		s.Rooms = roomClient(t, split, merge, done)
		s.PublicURL = "https://rooms.test"
		v.approvals = []store.Approval{*approval, *doneApproval}
		v.evs = append(v.evs,
			needsFacts(splitRoom, 1, envelope.TaskFacts{Phase: "Escalated", Reason: "split_proposed",
				Issue: &envelope.IssueFact{Number: 2238, URL: "https://github.com/Smana/a/issues/2238"}}),
			needsFacts(roomID, 11, envelope.TaskFacts{Phase: "AwaitingHuman",
				PR: &envelope.PRFact{Number: 2239, URL: "https://github.com/Smana/a/pull/2239"}}),
			needsFacts(roomB, 21, envelope.TaskFacts{Phase: "Done",
				Issue: &envelope.IssueFact{Number: 99, URL: "https://github.com/Smana/a/issues/99"}}),
		)
	})

	apiGot := mustNeeds(t, e, "", admin("dev"))
	wantKeys := []string{splitRoom + "/plan_confirmation/2238", roomID + "/merge/2239"}
	wantTypes := []string{summary.TypePlan, summary.TypeReview}
	if keys := needKeys(apiGot.Items); !slices.Equal(keys, wantKeys) {
		t.Fatalf("/api/needs keys = %v, want %v", keys, wantKeys)
	}
	for i, n := range apiGot.Items {
		if n.Type != wantTypes[i] {
			t.Fatalf("/api/needs item %d type = %q, want %q", i, n.Type, wantTypes[i])
		}
	}

	toolGot := call(t, e, viaRoomctl("dev"), "inbox", map[string]any{})
	if toolGot.isError {
		t.Fatalf("inbox error: %s", toolGot.text)
	}
	var env needsBody
	if err := json.Unmarshal(toolGot.structured, &env); err != nil {
		t.Fatalf("unmarshal structured: %v", err)
	}
	if keys := needKeys(env.Items); !slices.Equal(keys, wantKeys) {
		t.Fatalf("inbox keys = %v, want %v", keys, wantKeys)
	}
	for i, n := range env.Items {
		if n.Type != wantTypes[i] {
			t.Fatalf("inbox item %d type = %q, want %q", i, n.Type, wantTypes[i])
		}
	}
}

func TestInboxScopeMineAndTeamMatchesNeedsRoute(t *testing.T) {
	const (
		roomOwn      = "aaaa1111"
		roomMention  = "bbbb2222"
		roomFourEyes = "cccc3333"
		roomSplit    = "dddd4444"
		roomSecret   = "eeee5555"
	)
	now := time.Now().UTC().Truncate(time.Second)

	ms := newFakeMentionStore()
	_, _ = ms.RecordMentions(t.Context(), roomMention, 12, "alice", []string{"bob"})
	_, _ = ms.RecordMentions(t.Context(), roomSecret, 13, "mallory", []string{"bob"})

	rOwn := repoRoom(roomOwn, "Smana/a")
	rOwn.Spec.Owner = "system:factory"
	rOwn.Status.Task = &v1alpha1.TaskStatus{Phase: "AwaitingHuman", Issue: 10, PR: 11, LabelledBy: "bob"}

	rMention := repoRoom(roomMention, "Smana/a")
	rMention.Spec.Owner = "system:factory"
	rMention.Status.Task = &v1alpha1.TaskStatus{Phase: "Implementing", Issue: 20, LabelledBy: "alice"}

	rFourEyes := repoRoom(roomFourEyes, "Smana/a")
	rFourEyes.Spec.Owner = "system:factory"
	rFourEyes.Spec.Approvals.FourEyes = true
	rFourEyes.Spec.Members = []v1alpha1.Member{
		{Principal: v1alpha1.GitHubMemberPrefix + "alice", Role: "watcher", Approver: true},
		{Principal: v1alpha1.GitHubMemberPrefix + "bob", Role: "watcher", Approver: true},
	}
	rFourEyes.Status.PendingApprovals = 1
	rFourEyes.Status.Task = &v1alpha1.TaskStatus{Phase: "Implementing", Issue: 30, LabelledBy: "alice"}

	rSplit := repoRoom(roomSplit, "Smana/a")
	rSplit.Spec.Owner = "system:factory"
	rSplit.Status.Task = &v1alpha1.TaskStatus{Phase: "Escalated", Issue: 40, LabelledBy: "alice"}

	rSecret := repoRoom(roomSecret, "Smana/secret")
	rSecret.Spec.Owner = "system:factory"
	rSecret.Status.Task = &v1alpha1.TaskStatus{Phase: "Escalated", Issue: 50, LabelledBy: "mallory"}

	projs := &fakeProjects{items: []factoryv1.Project{
		testProject(projectSSO, "Smana/a", 412, factoryv1.ProjectOpen,
			testMember("Smana/a", 20, "open", roomMention),
			testMember("Smana/a", 30, "open", roomFourEyes),
		),
		testProject(projectOld, "Smana/secret", 99, factoryv1.ProjectOpen,
			testMember("Smana/secret", 50, "open", roomSecret),
		),
	}}

	w := world(map[string][]string{
		"Smana/a":      {"alice", "bob"},
		"Smana/secret": {"mallory"},
	})
	w.set(func() { w.writes = map[string][]string{"Smana/a": {"alice", "bob"}} })

	e := setup(t, mcpOn, needsOn, w.option(), mentionsOn(ms), projectsOn(projs), func(s *Server, _ *fanout.Hub, v *hubView) {
		s.Now = func() time.Time { return now }
		s.PublicURL = "https://rooms.test"
		s.Rooms = roomClient(t, rOwn, rMention, rFourEyes, rSplit, rSecret)
		v.approvals = []store.Approval{{
			ID:          "01FOUR",
			RoomID:      roomFourEyes,
			Class:       "forge.push",
			State:       store.ApprovalPending,
			Prompters:   []string{"human:alice"},
			RequestedAt: now.Add(-5 * time.Minute),
			ExpiresAt:   now.Add(time.Hour),
		}}
		v.evs = append(v.evs,
			needsFacts(roomOwn, 1, envelope.TaskFacts{Phase: "AwaitingHuman", PR: &envelope.PRFact{Number: 11, URL: "https://github.com/Smana/a/pull/11"}}),
			needsFacts(roomMention, 2, envelope.TaskFacts{Phase: "Implementing", Issue: &envelope.IssueFact{Number: 20, URL: "https://github.com/Smana/a/issues/20"}}),
			needsFacts(roomFourEyes, 3, envelope.TaskFacts{Phase: "Implementing", Issue: &envelope.IssueFact{Number: 30, URL: "https://github.com/Smana/a/issues/30"}}),
			needsFacts(roomSplit, 4, envelope.TaskFacts{Phase: "Escalated", Reason: "split_proposed", Issue: &envelope.IssueFact{Number: 40, URL: "https://github.com/Smana/a/issues/40"}}),
			needsFacts(roomSecret, 5, envelope.TaskFacts{Phase: "Escalated", Reason: "split_proposed", Issue: &envelope.IssueFact{Number: 50, URL: "https://github.com/Smana/secret/issues/50"}}),
		)
	})

	t.Run("default mine scope surfaces unread mention with room link and excludes team items", func(t *testing.T) {
		got := call(t, e, viaRoomctl("bob"), "inbox", map[string]any{})
		if got.isError {
			t.Fatalf("inbox error: %s", got.text)
		}
		var env needsBody
		if err := json.Unmarshal(got.structured, &env); err != nil {
			t.Fatalf("decode structured: %v", err)
		}
		apiGot := mustNeeds(t, e, "?scope=mine", header("bob"))
		if !slices.Equal(needKeys(env.Items), needKeys(apiGot.Items)) {
			t.Fatalf("inbox items %v != /api/needs %v", needKeys(env.Items), needKeys(apiGot.Items))
		}
		if len(env.TeamItems) != 0 {
			t.Fatalf("mine scope teamItems = %+v, want empty", env.TeamItems)
		}
		for _, want := range []string{"@alice", "https://rooms.test/r/" + roomMention + "#team"} {
			if !strings.Contains(got.text, want) {
				t.Errorf("inbox text lacks %q:\n%s", want, got.text)
			}
		}
		for _, bad := range []string{"Team needs you can unblock", roomSecret, "mallory"} {
			if strings.Contains(got.text, bad) || strings.Contains(string(got.structured), bad) {
				t.Errorf("mine inbox leaked %q", bad)
			}
		}
	})

	t.Run("team scope matches /api/needs?scope=team and renders team heading", func(t *testing.T) {
		got := call(t, e, viaRoomctl("bob"), "inbox", map[string]any{"scope": "team"})
		if got.isError {
			t.Fatalf("inbox team error: %s", got.text)
		}
		var env needsBody
		if err := json.Unmarshal(got.structured, &env); err != nil {
			t.Fatalf("decode structured: %v", err)
		}
		apiGot := mustNeeds(t, e, "?scope=team", header("bob"))
		if env.Scope != "team" || apiGot.Scope != "team" {
			t.Fatalf("scopes: inbox=%q api=%q", env.Scope, apiGot.Scope)
		}
		if !slices.Equal(needKeys(env.Items), needKeys(apiGot.Items)) {
			t.Fatalf("items mismatch: inbox=%v api=%v", needKeys(env.Items), needKeys(apiGot.Items))
		}
		if !slices.Equal(needKeys(env.TeamItems), needKeys(apiGot.TeamItems)) {
			t.Fatalf("teamItems mismatch: inbox=%v api=%v", needKeys(env.TeamItems), needKeys(apiGot.TeamItems))
		}
		for _, want := range []string{"**Waiting on you**", "**Team needs you can unblock**", "by @alice", "#30", "#40"} {
			if !strings.Contains(got.text, want) {
				t.Errorf("team inbox text lacks %q:\n%s", want, got.text)
			}
		}
		if strings.Contains(got.text, roomSecret) || strings.Contains(string(got.structured), "mallory") {
			t.Fatalf("team inbox leaked secret room")
		}
	})

	t.Run("team scope with project filter narrows both mine and team items without leaking unreadable projects", func(t *testing.T) {
		got := call(t, e, viaRoomctl("bob"), "inbox", map[string]any{"scope": "team", "project": projectSSO})
		if got.isError {
			t.Fatalf("inbox project error: %s", got.text)
		}
		var env needsBody
		if err := json.Unmarshal(got.structured, &env); err != nil {
			t.Fatalf("decode structured: %v", err)
		}
		if !slices.Equal(needKeys(env.Items), []string{roomMention + "/mention/12"}) {
			t.Fatalf("project items = %v", needKeys(env.Items))
		}
		if !slices.Equal(needKeys(env.TeamItems), []string{roomFourEyes + "/approval/01FOUR"}) {
			t.Fatalf("project teamItems = %v", needKeys(env.TeamItems))
		}
		// Unreadable and nonexistent projects both return empty without error or leak.
		for _, proj := range []string{projectOld, "aaaaaaaa"} {
			empty := call(t, e, viaRoomctl("bob"), "inbox", map[string]any{"scope": "team", "project": proj})
			if empty.isError {
				t.Fatalf("project %s error: %s", proj, empty.text)
			}
			var eEnv needsBody
			if err := json.Unmarshal(empty.structured, &eEnv); err != nil {
				t.Fatal(err)
			}
			if len(eEnv.Items) != 0 || len(eEnv.TeamItems) != 0 {
				t.Fatalf("project %s leaked items=%v team=%v", proj, eEnv.Items, eEnv.TeamItems)
			}
		}
	})

	t.Run("invalid scope returns invalid_arguments and counts refused metric", func(t *testing.T) {
		for _, bad := range []string{"all", "everyone", "TEAM"} {
			got := call(t, e, viaRoomctl("bob"), "inbox", map[string]any{"scope": bad})
			if !got.isError || got.code != "invalid_arguments" {
				t.Fatalf("scope=%q: got isError=%v code=%q text=%s", bad, got.isError, got.code, got.text)
			}
		}
		body := scrape(t, e)
		want := `maku_needs_list_total{outcome="refused",principal="human:bob",surface="tool"} 3`
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing refused metric %s in\n%s", want, body)
		}
	})

	t.Run("single-room inbox without scope returns teammate room actionable needs", func(t *testing.T) {
		got := call(t, e, viaRoomctl("bob"), "inbox", map[string]any{"room": roomFourEyes})
		if got.isError {
			t.Fatalf("inbox room error: %s", got.text)
		}
		var env needsBody
		if err := json.Unmarshal(got.structured, &env); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(needKeys(env.Items), []string{roomFourEyes + "/approval/01FOUR"}) || len(env.TeamItems) != 0 {
			t.Fatalf("single-room inbox = (items=%v, team=%v)", needKeys(env.Items), needKeys(env.TeamItems))
		}
	})

	t.Run("teammate plan_review and admin-visible question appear under team scope", func(t *testing.T) {
		const (
			roomPlan = "pppp1111"
			roomQ    = "qqqq2222"
		)
		rp := repoRoom(roomPlan, "Smana/a")
		rp.Spec.Owner = "system:factory"
		rp.Status.Task = &v1alpha1.TaskStatus{Phase: "AwaitingHuman", Issue: 71, LabelledBy: "alice"}

		rq := repoRoom(roomQ, "Smana/a")
		rq.Spec.Owner = "system:factory"
		rq.Status.Task = &v1alpha1.TaskStatus{Phase: "Escalated", Issue: 72, IssueAuthor: "alice"}

		w2 := world(map[string][]string{"Smana/a": {"alice", "bob"}})
		w2.set(func() { w2.writes = map[string][]string{"Smana/a": {"alice", "bob"}} })
		e2 := setup(t, mcpOn, needsOn, w2.option(), withSponsored(sponsoredP), func(s *Server, _ *fanout.Hub, v *hubView) {
			s.PublicURL = "https://rooms.test"
			s.Rooms = roomClient(t, rp, rq)
			v.evs = append(v.evs,
				needsFacts(roomPlan, 1, envelope.TaskFacts{Phase: "AwaitingHuman", Reason: "plan_review", Issue: &envelope.IssueFact{Number: 71, URL: "https://github.com/Smana/a/issues/71"}}),
				needsFacts(roomQ, 2, envelope.TaskFacts{Phase: "Escalated", Reason: "needs_author", Issue: &envelope.IssueFact{Number: 72, Author: "alice", URL: "https://github.com/Smana/a/issues/72"}}),
			)
		})

		// Non-admin writer bob sees alice's plan_review in team scope (not mine).
		bobMine := call(t, e2, viaRoomctl("bob"), "inbox", map[string]any{})
		var bMineEnv needsBody
		if err := json.Unmarshal(bobMine.structured, &bMineEnv); err != nil {
			t.Fatal(err)
		}
		if len(bMineEnv.Items) != 0 || len(bMineEnv.TeamItems) != 0 {
			t.Fatalf("bob mine = (%v, %v), want empty", bMineEnv.Items, bMineEnv.TeamItems)
		}
		bobTeam := call(t, e2, viaRoomctl("bob"), "inbox", map[string]any{"scope": "team"})
		var bTeamEnv needsBody
		if err := json.Unmarshal(bobTeam.structured, &bTeamEnv); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(needKeys(bTeamEnv.TeamItems), []string{roomPlan + "/plan_review/71"}) {
			t.Fatalf("bob team = %v, want [plan_review]", needKeys(bTeamEnv.TeamItems))
		}

		// Admin bob (CanClose) also sees alice's open question under team scope, matching /api/needs.
		admTeam := call(t, e2, viaRoomctl("bob", "X-Test-Admin", "1"), "inbox", map[string]any{"scope": "team"})
		var aTeamEnv needsBody
		if err := json.Unmarshal(admTeam.structured, &aTeamEnv); err != nil {
			t.Fatal(err)
		}
		apiAdm := mustNeeds(t, e2, "?scope=team", admin("bob"))
		wantAdm := []string{roomQ + "/question/72", roomPlan + "/plan_review/71"}
		if !slices.Equal(needKeys(aTeamEnv.TeamItems), wantAdm) || !slices.Equal(needKeys(apiAdm.TeamItems), wantAdm) {
			t.Fatalf("admin team mismatch: inbox=%v api=%v want=%v", needKeys(aTeamEnv.TeamItems), needKeys(apiAdm.TeamItems), wantAdm)
		}

		// Sponsored caller also gets invalid_arguments on invalid scope.
		spBad := call(t, e2, bearer("slack-app"), "inbox", map[string]any{"scope": "bogus"})
		if !spBad.isError || !strings.Contains(spBad.text, "invalid_arguments") {
			t.Fatalf("sponsored bad scope: %+v", spBad)
		}
	})
}
