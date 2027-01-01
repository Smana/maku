// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/intake"
)

var (
	settingClauseRE = regexp.MustCompile(`\(setting: ` + "`" + `[^` + "`" + `]+` + "`" + `\)`)
	forbiddenWordRE = regexp.MustCompile(`(?i)\b(zitadel|rooms?|factory|factories)\b`)
)

func TestRefusalCatalogueVocabularyAndCoverage(t *testing.T) {
	required := []string{
		"planning_off", "access_off", "github_not_linked", "task_not_found",
		"task_ambiguous", "issue_changed", "not_watching", "rate_limited",
		"unavailable", "too_large", "repository_not_allowed",
	}
	for _, code := range required {
		if _, ok := refusalCatalogue[code]; !ok {
			t.Errorf("missing required refusal code %q", code)
		}
	}
	for code, entry := range refusalCatalogue {
		t.Run(code, func(t *testing.T) {
			if len(entry.Lines) == 0 || entry.Next == "" {
				t.Fatalf("entry %q must have headline and next: %+v", code, entry)
			}
			res := refusalBlockResult(code)
			if res["isError"] != true {
				t.Fatalf("isError = %v, want true", res["isError"])
			}
			content := res["content"].([]map[string]any)
			text := content[0]["text"].(string)
			stripped := settingClauseRE.ReplaceAllString(text, "")
			if strings.Contains(stripped, "human.") {
				t.Errorf("config key outside (setting: ...) form:\n%s", text)
			}
			if m := forbiddenWordRE.FindString(stripped); m != "" {
				t.Errorf("forbidden word %q in refusal %q:\n%s", m, code, text)
			}
		})
	}
}

// Speak human D5 on /mcp: every everyday tool refuses a developer with the catalogue's block, for
// the person (audience user), and one instruction for the agent (audience assistant); never a bare
// error string. The live case was `task {"task":"zzzzzzzz"}` answering "no such room".
func TestEverydayToolRefusalsAreCatalogueBlocks(t *testing.T) {
	twoRooms := func(s *Server, _ *fanout.Hub, _ *hubView) {
		sc := runtime.NewScheme()
		if err := v1alpha1.AddToScheme(sc); err != nil {
			t.Fatal(err)
		}
		room := func(id string, issue, pr int32, title string) *v1alpha1.Room {
			return &v1alpha1.Room{
				ObjectMeta: metav1.ObjectMeta{Name: id, Namespace: namespace},
				Spec:       v1alpha1.RoomSpec{Owner: "human:dev", Driver: "system:factory", Repository: "Smana/maku", DataClass: "public"},
				Status: v1alpha1.RoomStatus{Phase: "Active", Driver: "system:factory",
					Task: &v1alpha1.TaskStatus{Issue: issue, PR: pr, IssueTitle: title, Phase: "Active"}},
			}
		}
		s.Rooms = fake.NewClientBuilder().WithScheme(sc).WithObjects(
			room("aaaaaaaa", 42, 7, "Fix the dead link"), room("bbbbbbbb", 99, 42, "Update README")).Build()
	}
	const unknown = "zzzzzzzz"
	notFound := "**Maku could not find that task.**"
	for _, c := range []struct {
		name     string
		opts     []option
		tool     string
		args     map[string]any
		code     string
		headline string
		agent    string // the agent part's start
		lines    []string
	}{
		{"task names a task that does not exist", nil, "task", map[string]any{"task": unknown}, "task_not_found", notFound, refusalCatalogue["task_not_found"].Agent, nil},
		{"task names a missing issue", []option{twoRooms}, "task", map[string]any{"task": "#777"}, "task_not_found", notFound, refusalCatalogue["task_not_found"].Agent, nil},
		{"task matches two tasks", []option{twoRooms}, "task", map[string]any{"task": "42"}, "task_ambiguous",
			"**More than one task matches that reference.**", refusalCatalogue["task_ambiguous"].Agent,
			[]string{"#42 Fix the dead link", "`aaaaaaaa`", "#99 Update README", "`bbbbbbbb`"}},
		{"task takes no unknown argument", nil, "task", map[string]any{"task": roomID, "bogus": true}, "invalid_arguments",
			"**Maku could not read that request.**", refusalCatalogue["invalid_arguments"].Agent, nil},
		{"wait names a task that does not exist", nil, "wait", map[string]any{"task": unknown}, "task_not_found", notFound, refusalCatalogue["task_not_found"].Agent, nil},
		{"wait takes a timeout in range", nil, "wait", map[string]any{"timeout": 0}, "invalid_arguments",
			"**Maku could not read that request.**", refusalCatalogue["invalid_arguments"].Agent, nil},
		{"answer names a task that does not exist", nil, "answer", map[string]any{"task": unknown, "text": "yes"}, "task_not_found", notFound, refusalCatalogue["task_not_found"].Agent, nil},
		{"cancel names a task that does not exist", nil, "cancel", map[string]any{"task": unknown}, "task_not_found", notFound, refusalCatalogue["task_not_found"].Agent, nil},
		{"steer names a task that does not exist", nil, "steer", map[string]any{"task": unknown, "text": "go left"}, "task_not_found", notFound, refusalCatalogue["task_not_found"].Agent, nil},
		{"notes names a task that does not exist", nil, "notes", map[string]any{"room": unknown, "action": "list"}, "task_not_found", notFound, refusalCatalogue["task_not_found"].Agent, nil},
		{"room_tail names a task that does not exist", nil, "room_tail", map[string]any{"room": unknown}, "task_not_found", notFound, refusalCatalogue["task_not_found"].Agent, nil},
		{"room_fork names a task that does not exist", nil, "room_fork", map[string]any{"room": unknown, "at": 1}, "task_not_found", notFound, refusalCatalogue["task_not_found"].Agent, nil},
		{"rooms_list takes owner/name", nil, "rooms_list", map[string]any{"repo": "not a repo"}, "invalid_arguments",
			"**Maku could not read that request.**", refusalCatalogue["invalid_arguments"].Agent, nil},
		{"inbox refuses a future since", nil, "inbox", map[string]any{"since": "2999-01-01T00:00:00Z"}, "invalid_arguments",
			"**Maku could not read that request.**", refusalCatalogue["invalid_arguments"].Agent, nil},
		{"handoff without a planner", nil, "handoff", map[string]any{"text": "fix the dead link"}, "planning_unavailable",
			"**Maku cannot plan work here.**", refusalCatalogue["planning_unavailable"].Agent, nil},
		{"start without a planner", nil, "start", map[string]any{"id": "p_8f3a", "repository": "Smana/maku"}, "planning_unavailable",
			"**Maku cannot plan work here.**", refusalCatalogue["planning_unavailable"].Agent, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := setup(t, append([]option{mcpOn}, c.opts...)...)
			got := call(t, e, viaRoomctl("dev"), c.tool, c.args)
			if !got.isError {
				t.Fatalf("isError = false: %+v", got)
			}
			if got.code != c.code {
				t.Fatalf("code = %q, want %q: %+v", got.code, c.code, got)
			}
			if !slices.Equal(got.audience, []string{"user"}) {
				t.Errorf("block audience = %v, want [user]", got.audience)
			}
			if headline, _, _ := strings.Cut(got.text, "\n"); headline != c.headline {
				t.Errorf("headline = %q, want %q\n%s", headline, c.headline, got.text)
			}
			if !strings.Contains(got.text, "\nNext: ") {
				t.Errorf("block has no Next line:\n%s", got.text)
			}
			for _, l := range c.lines {
				if !strings.Contains(got.text, l) {
					t.Errorf("block lacks %q:\n%s", l, got.text)
				}
			}
			if m := forbiddenWordRE.FindString(settingClauseRE.ReplaceAllString(got.text, "")); m != "" {
				t.Errorf("block says %q:\n%s", m, got.text)
			}
			if strings.Contains(got.text, c.code) {
				t.Errorf("block shows its code %q:\n%s", c.code, got.text)
			}
			if c.agent == "" || !strings.HasPrefix(got.agent, c.agent) {
				t.Errorf("agent part = %q, want it to start with %q", got.agent, c.agent)
			}
		})
	}
}

// Every refusal an everyday tool can return reaches a catalogue entry of its own: the closed codes
// the tools, the planner, the start route, projects and the act path spell, and the room reads.
func TestRefusalCodeOf(t *testing.T) {
	for _, c := range []struct {
		name string
		err  error
		code string
	}{
		{"no such room", errNoSuchRoom, "task_not_found"},
		{"wrapped no such room", fmt.Errorf("read: %w", errNoSuchRoom), "task_not_found"},
		{"unknown reference", toolError("unknown_room: no room you can see is for #7; inbox shows the tasks"), "task_not_found"},
		{"unknown wait task", toolError("unknown_task: aaaaaaaa is not one of the tasks you can see"), "task_not_found"},
		{"ambiguous reference", ambiguousRef{msg: "ambiguous_room: 42 matches 2 rooms"}, "task_ambiguous"},
		{"rooms unavailable", errRoomsUnavailable, "unavailable"},
		{"log unavailable", errLogUnavailable, "unavailable"},
		{"log unreadable", errLogUnreadable, "unavailable"},
		{"access unverified", errAccessUnverified, "access_unverified"},
		{"bad arguments", toolError("invalid_arguments: task is a task id"), "invalid_arguments"},
		{"restricted answer", toolError("not_permitted: answer on the room page"), "not_permitted"},
		{"two-line answer", toolError("invalid_answer: an answer is one non-blank line"), "invalid_answer"},
		{"no question", toolError("no_question: pass text to leave a note"), "no_question"},
		{"expired handoff", errHandoffExpired, "handoff_expired"},
		{"no planner", toolError(noPlannerLine), "planning_unavailable"},
		{"other repository", toolError("repository_mismatch: the plan files into a/b, and this session is in c/d"), "repository_mismatch"},
		{"secret in a draft", toolError("invalid_draft: it holds what looks like a secret (aws-access-token); remove it"), "secret_in_request"},
		{"secret in a planned draft", draftRefusal(toolError("invalid_draft: it holds what looks like a secret (aws-access-token); remove it")), "secret_in_request"},
		{"draft shape", toolError("invalid_draft: title is required"), "plan_invalid"},
		{"planner private route off", intake.ReasonRefusal(intake.ReasonPrivateRepository), "planning_off"},
		{"planner not linked", intake.ReasonRefusal(intake.ReasonNotLinked), "github_not_linked"},
		{"planner no write", intake.ReasonRefusal(intake.ReasonNoWrite), "no_write"},
		{"planner down", intake.ReasonRefusal(intake.ReasonPlannerUnavailable), "planner_unavailable"},
		{"planner slow", intake.ReasonRefusal(intake.ReasonPlannerTimeout), "planner_unavailable"},
		{"plan changed", intake.ReasonRefusal(intake.ReasonPlanChanged), "plan_changed"},
		{"daily plans", intake.ReasonRefusal(intake.ReasonDailyPlansReached), "daily_limit"},
		{"repository unverified", intake.ReasonRefusal(intake.ReasonRepositoryUnverified), "access_unverified"},
		{"allowlist", intake.ReasonRefusal(intake.ReasonRepositoryNotAllowed), "repository_not_allowed"},
		{"plan marker", intake.ReasonRefusal(intake.ReasonUnresolvedMarker), "plan_invalid"},
		{"plan too large", intake.PlannerInvalid("issues: 6 > 5"), "plan_invalid"},
		{"start not linked", toolError("not_linked: Link your GitHub account before starting a task."), "github_not_linked"},
		{"start not offered", toolError("repository_not_offered: Starting tasks from here is not offered on this repository."), "start_not_offered"},
		{"start not maintainer", toolError("not_maintainer: " + notMaintainerStart), "not_maintainer"},
		{"start unverified", toolError("unverified: GitHub access could not be verified right now."), "access_unverified"},
		{"start unwired", toolError("access_unwired: Starting tasks from here is not allowed."), "access_off"},
		{"start off", toolError("start_unavailable: Starting tasks from the web UI is not configured on this broker."), "planning_unavailable"},
		{"project unknown", errProjectUnknown, "project_unknown"},
		{"project closed", errProjectClosed, "project_closed"},
		{"project other owner", errProjectOtherOwner, "project_other_owner"},
		{"project unavailable", errProjectUnavailable, "project_unavailable"},
		{"project read only", errProjectReadOnly("Smana/maku"), "project_read_only"},
		{"project paused", errProjectPaused, "project_paused"},
		{"a project without prices", errMeterUnpriced, "meter_unpriced"},
		{"an old maku", errUpdateMaku("https://maku.example.com/plans/abc"), "update_maku"},
		{"an edited issue", toolError("edited_issue: web#1 was changed on GitHub after it was filed"), "edited_issue"},
		{"act not permitted", toolError("rejected: " + rejectNotPermitted), "not_permitted"},
		{"act sealed", toolError("rejected: " + rejectSealed), "task_ended"},
		{"act stale", toolError("rejected: " + rejectStaleEpoch), "issue_changed"},
		{"act conflict", toolError("rejected: " + rejectConflict), "issue_changed"},
		{"act no run", toolError("rejected: " + rejectNoRunningRun), "no_run"},
		{"act not queued", toolError("rejected: " + rejectNotQueued), "note_gone"},
		{"act rate limited", toolError("rejected: " + rejectRateLimited), "rate_limited"},
		{"act busy", toolError("rejected: " + rejectRoomBusy), "rate_limited"},
		{"act too large", toolError("rejected: " + rejectTooLarge), "too_large"},
		{"act off", toolError("rejected: " + rejectActNotEnabled), "act_off"},
		{"act bad", toolError("rejected: " + rejectBadAction), "invalid_arguments"},
		{"act no factory", toolError("rejected: " + rejectNoFactory), "unavailable"},
		{"act log", toolError("rejected: " + rejectLogUnavailable), "unavailable"},
		{"a code no entry names", toolError("brand_new_code: something"), "refused"},
		{"a failure, not a refusal", errors.New("dial tcp: connection refused"), "unavailable"},
	} {
		t.Run(c.name, func(t *testing.T) {
			code, _ := refusalCodeOf(c.err)
			if code != c.code {
				t.Fatalf("code = %q, want %q", code, c.code)
			}
			if _, ok := refusalCatalogue[code]; !ok {
				t.Fatalf("code %q has no catalogue entry", code)
			}
		})
	}
}

// A bare tool error's detail reaches the agent only where it is a rule the broker wrote for the
// agent to correct its call; the developer's block never carries it.
func TestRefusalResultForCarriesDetailToTheAgentOnly(t *testing.T) {
	res := refusalResultFor(toolError("invalid_arguments: task is a task id"))
	content := res["content"].([]map[string]any)
	if len(content) != 2 {
		t.Fatalf("parts = %d, want 2: %v", len(content), content)
	}
	block, agent := content[0]["text"].(string), content[1]["text"].(string)
	if strings.Contains(block, "task is a task id") || strings.Contains(block, "invalid_arguments") {
		t.Errorf("block carries the detail:\n%s", block)
	}
	if want := refusalCatalogue["invalid_arguments"].Agent + " Detail: invalid_arguments: task is a task id"; agent != want {
		t.Errorf("agent = %q, want %q", agent, want)
	}
	if got := content[1]["annotations"].(map[string]any)["audience"]; !slices.Equal(got.([]string), []string{"assistant"}) {
		t.Errorf("agent audience = %v", got)
	}
	nf := refusalResultFor(errNoSuchRoom)
	if a := nf["content"].([]map[string]any)[1]["text"]; a != refusalCatalogue["task_not_found"].Agent {
		t.Errorf("task_not_found agent = %q, want the catalogue's sentence alone", a)
	}
}

// room_tail run as a task on a task that does not exist fails with the same catalogue block as a
// plain call: tasks/result answers it, never the bare "no such room".
func TestTailTaskOnAMissingTaskIsACatalogueBlock(t *testing.T) {
	e := setup(t, mcpOn)
	task := taskOf(t, e, viaRoomctl("dev"), map[string]any{"room": "zzzzzzzz"}, map[string]any{})
	if task.Status != "failed" || task.StatusMessage != "Maku could not find that task." {
		t.Fatalf("task: %+v", task)
	}
	_, out := rpc(t, e, viaRoomctl("dev"), "tasks/result", map[string]any{"taskId": task.TaskID})
	b, _ := json.Marshal(out["result"])
	var res struct {
		IsError    bool `json:"isError"`
		Structured struct {
			Code string `json:"code"`
		} `json:"structuredContent"`
		Content []struct {
			Text        string `json:"text"`
			Annotations struct {
				Audience []string `json:"audience"`
			} `json:"annotations"`
		} `json:"content"`
	}
	if err := json.Unmarshal(b, &res); err != nil || len(res.Content) != 2 {
		t.Fatalf("result: %v", out)
	}
	if !res.IsError || res.Structured.Code != "task_not_found" ||
		!strings.HasPrefix(res.Content[0].Text, "**Maku could not find that task.**") ||
		!slices.Equal(res.Content[0].Annotations.Audience, []string{"user"}) ||
		res.Content[1].Text != refusalCatalogue["task_not_found"].Agent ||
		!slices.Equal(res.Content[1].Annotations.Audience, []string{"assistant"}) {
		t.Fatalf("result: %s", b)
	}
}
