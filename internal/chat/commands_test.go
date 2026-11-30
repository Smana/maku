// SPDX-License-Identifier: Apache-2.0

package chat

import (
	"strings"
	"testing"

	"github.com/Smana/maku/internal/summary"
)

func TestTopLevelCommands_Parse(t *testing.T) {
	tests := []struct {
		in   string
		want Command
		ok   bool
	}{
		{"link", CmdLink, true},
		{"unlink", CmdUnlink, true},
		{"help", CmdHelp, true},
		{"inbox", CmdInbox, true},
		{"needs me", CmdInbox, true},
		{"what needs me", CmdInbox, true},
		{"my tasks", CmdTasks, true},
		{"tasks", CmdTasks, true},
		{"status", CmdTasks, true},
		{"  INBOX  ", CmdInbox, true},
		{"My   Tasks?", CmdTasks, true},
		{"Help!", CmdHelp, true},
		{"what needs me?", CmdInbox, true},
		{"link.", CmdLink, true},
		{"\tNeeds me\n", CmdInbox, true},
		{"", "", false},
		{"fix flaky test in api", "", false},
		{"link my account please", "", false},
		{"help me fix the api", "", false},
		{"inbox zero", "", false},
		{"relink", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, ok := TopLevel(tt.in)
			if got != tt.want || ok != tt.ok {
				t.Fatalf("TopLevel(%q) = %q,%v; want %q,%v", tt.in, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestTopLevelCommands_NeedsHome(t *testing.T) {
	for cmd, want := range map[Command]bool{CmdInbox: true, CmdTasks: true, CmdHelp: false, CmdLink: false, CmdUnlink: false} {
		if got := cmd.NeedsHome(); got != want {
			t.Errorf("%s.NeedsHome() = %v, want %v", cmd, got, want)
		}
	}
}

func TestTopLevelCommands_AlwaysPrivate(t *testing.T) {
	for _, c := range []Command{CmdInbox, CmdTasks, CmdHelp, CmdLink, CmdUnlink} {
		if !Respond(c, Home{Linked: true}).Private {
			t.Errorf("%s reply is not private", c)
		}
	}
}

func TestTopLevelCommands_InboxRendersNeedsWithLinks(t *testing.T) {
	h := Home{Linked: true, NeedsMore: 3, Needs: []HomeNeed{
		{Need: summary.Need{Kind: "plan_review", What: "Review the plan *now*", URL: "https://ui/r/a"}, Channel: "C1", Thread: "1.2"},
		{Need: summary.Need{Kind: "approval", What: "Approve push", URL: "https://ui/r/b"}},
	}}
	r := Respond(CmdInbox, h)
	if len(r.Items) != 2 {
		t.Fatalf("items = %d, want 2", len(r.Items))
	}
	if it := r.Items[0]; it.Text != "Review the plan *now*" || it.URL != "https://ui/r/a" || it.Channel != "C1" || it.Thread != "1.2" {
		t.Errorf("item 0 = %+v", it)
	}
	if r.Items[1].Channel != "" || r.Items[1].Thread != "" {
		t.Errorf("unbound need carries a thread: %+v", r.Items[1])
	}
	if !strings.Contains(r.Footer, "3 more") {
		t.Errorf("footer = %q, want the 3 more", r.Footer)
	}
}

func TestTopLevelCommands_InboxEmptyAndUnlinked(t *testing.T) {
	if r := Respond(CmdInbox, Home{Linked: true}); len(r.Items) != 0 || r.Text == "" {
		t.Errorf("empty inbox = %+v", r)
	}
	r := Respond(CmdInbox, Home{})
	if !strings.Contains(r.Text, "link") || len(r.Items) != 0 {
		t.Errorf("unlinked inbox = %+v, want a link prompt", r)
	}
	if r := Respond(CmdTasks, Home{}); !strings.Contains(r.Text, "link") {
		t.Errorf("unlinked tasks = %+v", r)
	}
}

func TestTopLevelCommands_MyTasksRendersOpenRooms(t *testing.T) {
	h := Home{Linked: true, RestrictedCount: 2, Rooms: []HomeRoom{
		{Room: "r1", Repository: "o/api", Title: "Fix flaky", Phase: "working", URL: "https://ui/r1"},
		{Room: "r2", URL: "https://ui/r2", Restricted: true},
	}}
	r := Respond(CmdTasks, h)
	if len(r.Items) != 2 {
		t.Fatalf("items = %d, want 2", len(r.Items))
	}
	it := r.Items[0]
	for _, s := range []string{"Fix flaky", "o/api", "working"} {
		if !strings.Contains(it.Text, s) {
			t.Errorf("item text %q lacks %q", it.Text, s)
		}
	}
	if it.URL != "https://ui/r1" || it.Thread != "" {
		t.Errorf("item = %+v", it)
	}
	if strings.Contains(r.Items[1].Text, "o/api") || r.Items[1].URL != "https://ui/r2" {
		t.Errorf("restricted stub = %+v", r.Items[1])
	}
	if !strings.Contains(r.Footer, "2 restricted") {
		t.Errorf("footer = %q", r.Footer)
	}
}

func TestTopLevelCommands_HelpListsCommands(t *testing.T) {
	r := Respond(CmdHelp, Home{})
	for _, w := range []string{"inbox", "my tasks", "link", "unlink"} {
		if !strings.Contains(r.Text, w) {
			t.Errorf("help lacks %q", w)
		}
	}
}
