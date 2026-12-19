// SPDX-License-Identifier: Apache-2.0

package policy

import (
	"slices"
	"testing"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
)

// The group names are config (the Seams rule); these stand in for ZITADEL's.
const adminGroup, memberGroup = "agents-admin", "agents-member"

func human(role Role, approver, driver bool) Subject {
	return Subject{Kind: envelope.ActorHuman, ID: "human:x", Role: role, Approver: approver, Driver: driver, WebUI: true}
}

// SP2 §1's table. "with flag" = the approver flag; the driver column is a human
// who holds the token (their role is collaborator, the least that can hold it).
func TestTheSection1Matrix(t *testing.T) {
	subjects := map[string]Subject{
		"watcher":  human(Watcher, false, false),
		"collab":   human(Collaborator, false, false),
		"approver": human(Collaborator, true, false),
		"driver":   human(Collaborator, false, true),
		"owner":    human(Owner, false, false),
		"agent":    {Kind: envelope.ActorAgent, ID: "agent:7f3cq2xz"},
		"factory":  {Kind: envelope.ActorSystem, ID: "system:factory"},
		"policy":   {Kind: envelope.ActorSystem, ID: "system:policy"},
		// The factory while it holds the driver token, as it does in an unattended room.
		"sysDriver": {Kind: envelope.ActorSystem, ID: "system:factory", Driver: true},
		"stranger":  human(None, false, false),
	}
	rows := []struct {
		a    Action
		want map[string]bool
	}{
		{Read, map[string]bool{"watcher": true, "collab": true, "driver": true, "owner": true, "agent": true, "factory": true, "stranger": false}},
		{TeamComment, map[string]bool{"watcher": true, "collab": true, "driver": true, "owner": true, "agent": false, "factory": false, "sysDriver": false, "stranger": false}},
		{Chat, map[string]bool{"watcher": false, "collab": true, "driver": true, "owner": true, "agent": true, "factory": true}},
		{Queue, map[string]bool{"watcher": false, "collab": true, "driver": true, "owner": true, "agent": false, "factory": true}},
		{Steer, map[string]bool{"watcher": false, "collab": false, "driver": true, "owner": false, "agent": false, "factory": false, "sysDriver": true}},
		{Interrupt, map[string]bool{"collab": false, "driver": true, "owner": false, "agent": false, "factory": false, "sysDriver": true}},
		{StartRun, map[string]bool{"collab": false, "driver": true, "owner": true, "agent": false, "factory": true}},
		{Decide, map[string]bool{"collab": false, "approver": true, "driver": false, "owner": true, "agent": false, "factory": false, "policy": true}},
		// A system holder gives, and never requests or seizes the token: it yields to humans.
		{DriverRequest, map[string]bool{"watcher": false, "collab": true, "driver": false, "agent": false, "factory": false, "sysDriver": false}},
		{DriverGive, map[string]bool{"collab": false, "driver": true, "agent": false, "factory": false, "sysDriver": true}},
		{DriverTake, map[string]bool{"collab": false, "driver": false, "owner": true, "agent": false, "factory": false, "sysDriver": false}},
		{Fork, map[string]bool{"watcher": true, "collab": true, "driver": true, "owner": true, "agent": false, "factory": true, "stranger": false}},
		{Invite, map[string]bool{"collab": false, "driver": false, "owner": true, "agent": false, "factory": true}},
		{Close, map[string]bool{"collab": false, "owner": true, "factory": true}},
		{PromoteQueued, map[string]bool{"collab": false, "driver": true, "owner": false, "agent": false, "factory": false, "sysDriver": true}},
		{RemoveQueued, map[string]bool{"watcher": false, "collab": true, "agent": false}},
	}
	for _, r := range rows {
		t.Run(string(r.a), func(t *testing.T) {
			for who, want := range r.want {
				if got := Allowed(subjects[who], r.a); got != want {
					t.Errorf("%s by %s: got %v, want %v", r.a, who, got, want)
				}
			}
		})
	}
}

// Ruling P18: a CLI token never steers, interrupts, takes the driver or decides.
// Each subject would be allowed the refused action from the web UI, so only the
// WebUI gate refuses it.
func TestCLITokensNeverSteerOrDecide(t *testing.T) {
	cli := func(s Subject) Subject { s.WebUI = false; return s }
	ownerDriver := cli(human(Owner, true, true))     // the ui-only actions but DriverRequest
	collab := cli(human(Collaborator, false, false)) // DriverRequest, which needs a non-holder
	cases := []struct {
		who  string
		s    Subject
		a    Action
		want bool
	}{
		{"owner driver", ownerDriver, Steer, false}, {"owner driver", ownerDriver, Interrupt, false},
		{"owner driver", ownerDriver, Decide, false}, {"owner driver", ownerDriver, DriverGive, false},
		{"owner driver", ownerDriver, DriverTake, false}, {"owner driver", ownerDriver, PromoteQueued, false},
		{"collaborator", collab, DriverRequest, false},
		{"collaborator sys-held", Subject{Kind: envelope.ActorHuman, ID: "human:x", Role: Collaborator, SystemHolder: true}, SteerNow, false},
		{"owner driver", ownerDriver, Read, true}, {"owner driver", ownerDriver, TeamComment, true}, {"owner driver", ownerDriver, Chat, true},
		{"watcher", cli(human(Watcher, false, false)), TeamComment, true},
		{"owner driver", ownerDriver, Queue, true}, {"owner driver", ownerDriver, Fork, true},
	}
	for _, c := range cases {
		t.Run(c.who+"/"+string(c.a), func(t *testing.T) {
			if web := c.s; !c.want {
				web.WebUI = true
				if !Allowed(web, c.a) {
					t.Fatalf("%s by %s is refused from the web UI too: the case does not isolate the gate", c.a, c.who)
				}
			}
			if got := Allowed(c.s, c.a); got != c.want {
				t.Errorf("%s by %s from a CLI token: got %v, want %v", c.a, c.who, got, c.want)
			}
		})
	}
}

func TestParseRole(t *testing.T) {
	cases := map[string]Role{"watcher": Watcher, "collaborator": Collaborator, "owner": Owner, "": None, "admin": None}
	for in, want := range cases {
		if got := ParseRole(in); got != want {
			t.Errorf("ParseRole(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestResolve(t *testing.T) {
	room := &v1alpha1.Room{Spec: v1alpha1.RoomSpec{Owner: "human:own",
		Members: []v1alpha1.Member{{Principal: "human:col", Role: "collaborator", Approver: true}}}}
	p := func(id string, groups ...string) authn.Principal {
		return authn.Principal{Kind: envelope.ActorHuman, ID: id, Groups: groups}
	}
	cases := []struct {
		name         string
		p            authn.Principal
		driver       string
		wantRole     Role
		wantApprover bool
		wantDriver   bool
	}{
		{"an agents-member watches everywhere", p("human:dev", memberGroup), "system:factory", Watcher, false, false},
		{"a member entry grants its role and flag", p("human:col", memberGroup), "human:col", Collaborator, true, true},
		{"spec.owner is owner", p("human:own", memberGroup), "system:factory", Owner, false, false},
		{"agents-admin is owner and approver everywhere", p("human:boss", adminGroup), "system:factory", Owner, true, false},
		{"a human in neither group and not in the spec has no role", p("human:stranger", "backend"), "system:factory", None, false, false},
		{"a non-human keeps only its driver standing",
			authn.Principal{Kind: envelope.ActorSystem, ID: "system:factory", Groups: []string{adminGroup}},
			"system:factory", None, false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := Groups{Admin: adminGroup, Member: memberGroup}.Resolve(room, c.p, c.driver, true)
			if s.Role != c.wantRole || s.Approver != c.wantApprover || s.Driver != c.wantDriver || !s.WebUI {
				t.Errorf("got %+v, want role %v approver %v driver %v", s, c.wantRole, c.wantApprover, c.wantDriver)
			}
		})
	}
}

func TestAdmitted(t *testing.T) {
	p := func(groups ...string) authn.Principal {
		return authn.Principal{Kind: envelope.ActorHuman, ID: "human:x", Groups: groups}
	}
	g := Groups{Admin: adminGroup, Member: memberGroup}
	cases := []struct {
		name   string
		groups Groups
		p      authn.Principal
		want   bool
	}{
		{"the member group is admitted", g, p(memberGroup), true},
		{"the admin group is admitted", g, p("backend", adminGroup), true},
		{"any other group is refused", g, p("backend"), false},
		{"no group is refused", g, p(), false},
		{"an unset group name never matches an empty claim", Groups{}, p(""), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.groups.Admitted(c.p); got != c.want {
				t.Errorf("Admitted(%v) = %v, want %v", c.p.Groups, got, c.want)
			}
		})
	}
}

// D7: the admin group sees every room, whatever GitHub says; nobody else bypasses.
func TestIsAdmin(t *testing.T) {
	g := Groups{Admin: adminGroup, Member: memberGroup}
	for _, c := range []struct {
		name   string
		groups Groups
		p      authn.Principal
		want   bool
	}{
		{"an admin", g, authn.Principal{Kind: envelope.ActorHuman, Groups: []string{"backend", adminGroup}}, true},
		{"a member", g, authn.Principal{Kind: envelope.ActorHuman, Groups: []string{memberGroup}}, false},
		{"no group", g, authn.Principal{Kind: envelope.ActorHuman}, false},
		{"an unset admin group never matches an empty claim", Groups{}, authn.Principal{Kind: envelope.ActorHuman, Groups: []string{""}}, false},
		{"an agent carrying the group name", g, authn.Principal{Kind: envelope.ActorAgent, Groups: []string{adminGroup}}, false},
	} {
		if got := c.groups.IsAdmin(c.p); got != c.want {
			t.Errorf("%s: IsAdmin = %v, want %v", c.name, got, c.want)
		}
	}
}

// Every action has an explicit answer for a system actor: nothing is granted by omission (T7).
// The allowed set is what the wired callers use: Read, Chat and Queue are the system API's
// reads, posts and queued messages (internal/bridgeapi/system.go), StartRun is the factory's
// admission check (internal/factory/api/server.go). Fork, Invite and Close are the section 1 matrix's system grants, kept explicit.
func TestASystemActorIsGrantedNothingByDefault(t *testing.T) {
	all := []Action{Read, TeamComment, Chat, Queue, Steer, SteerNow, Interrupt, Decide, DriverRequest, DriverGive, DriverTake,
		PromoteQueued, RemoveQueued, StartRun, Fork, Invite, Close}
	granted := []Action{Read, Chat, Queue, StartRun, Fork, Invite, Close}
	sys := Subject{Kind: envelope.ActorSystem, ID: "system:factory"}
	for _, a := range all {
		t.Run(string(a), func(t *testing.T) {
			if want := slices.Contains(granted, a); Allowed(sys, a) != want {
				t.Errorf("Allowed(system:factory, %v) = %v, want %v", a, !want, want)
			}
		})
	}
}

// R13, I1: a sponsored subject reads and nothing else, whatever its kind is granted.
func TestAllowedSponsoredReadsOnly(t *testing.T) {
	s := Subject{Kind: envelope.ActorSystem, ID: "system:slack-app", Role: Watcher, Sponsored: true}
	all := []Action{Read, TeamComment, Chat, Queue, Steer, SteerNow, Interrupt, StartRun, Decide, DriverRequest, DriverGive, DriverTake,
		Fork, Invite, Close, PromoteQueued, RemoveQueued}
	for _, a := range all {
		if got := Allowed(s, a); got != (a == Read) {
			t.Errorf("%s: %v", a, got)
		}
	}
	s.Driver = true // even a holder of the driver token
	for _, a := range all {
		if got := Allowed(s, a); got != (a == Read) {
			t.Errorf("driver, %s: %v", a, got)
		}
	}
	// SEC-H8: a sponsored subject with Role None reads nothing, even if Driver is set.
	none := Subject{Kind: envelope.ActorSystem, ID: "system:slack-app", Role: None, Driver: true, Sponsored: true}
	for _, a := range all {
		if got := Allowed(none, a); got {
			t.Errorf("role none, %s: got true, want false", a)
		}
	}
	if !Allowed(Subject{Kind: envelope.ActorSystem, ID: "system:factory"}, Queue) {
		t.Fatal("a system subject that is not sponsored is unchanged")
	}
}

// Resolve marks a sponsored principal's subject.
func TestResolveMarksSponsored(t *testing.T) {
	room := &v1alpha1.Room{Spec: v1alpha1.RoomSpec{Members: []v1alpha1.Member{{Principal: "system:slack-app", Role: "watcher"}}}}
	s := Groups{}.Resolve(room, authn.Principal{Kind: envelope.ActorSystem, ID: "system:slack-app", Sponsored: true}, "", false)
	if !s.Sponsored || s.Role != Watcher {
		t.Fatalf("%+v", s)
	}
}

// #879: a member named by GitHub login is an approver to whoever has just read a human's current
// login, and to nobody else: Resolve, which the room page and every other route use, never
// matches it, so the room page's standing does not widen.
func TestGitHubApprovers(t *testing.T) {
	room := &v1alpha1.Room{Spec: v1alpha1.RoomSpec{Owner: "system:factory", Members: []v1alpha1.Member{
		{Principal: "system:slack-app", Role: "watcher"},
		{Principal: "github:Smana", Role: "watcher", Approver: true},
		{Principal: "github:watcher-only", Role: "watcher"},
		{Principal: "human:dana", Role: "watcher", Approver: true},
	}}}
	if got := GitHubApprovers(room); !slices.Equal(got, []string{"Smana"}) {
		t.Fatalf("GitHubApprovers = %q, want only the flagged github member", got)
	}
	if got := GitHubApprovers(&v1alpha1.Room{}); len(got) != 0 {
		t.Fatalf("a room with no members: %q", got)
	}
	for name, p := range map[string]authn.Principal{
		"a human whose sub is the login":    {Kind: envelope.ActorHuman, ID: "human:Smana", Sub: "Smana"},
		"a principal spelled as the member": {Kind: envelope.ActorHuman, ID: "github:Smana", Sub: "github:Smana"},
	} {
		t.Run(name, func(t *testing.T) {
			s := Groups{Admin: adminGroup, Member: memberGroup}.Resolve(room, p, "", true)
			if s.Approver || s.Role != None || Allowed(s, Decide) {
				t.Fatalf("Resolve matched a github member: %+v", s)
			}
		})
	}
}

func TestIsGitHubApprover(t *testing.T) {
	room := &v1alpha1.Room{Spec: v1alpha1.RoomSpec{Members: []v1alpha1.Member{
		{Principal: "github:Bob", Role: "watcher", Approver: true},
		{Principal: "github:watcher-only", Role: "watcher"},
		{Principal: "human:dana", Role: "watcher", Approver: true},
	}}}
	cases := []struct {
		name  string
		login string
		want  bool
	}{
		{"exact case match", "Bob", true},
		{"case-insensitive match", "bob", true},
		{"upper case match", "BOB", true},
		{"unflagged github member", "watcher-only", false},
		{"human principal member is not matched", "dana", false},
		{"unlisted login", "carol", false},
		{"empty login", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := IsGitHubApprover(room, c.login); got != c.want {
				t.Errorf("IsGitHubApprover(%q) = %v, want %v", c.login, got, c.want)
			}
		})
	}
}

func TestResolveWithGitHub(t *testing.T) {
	factoryRoom := &v1alpha1.Room{Spec: v1alpha1.RoomSpec{
		Owner:      "system:factory",
		Driver:     "system:factory",
		Repository: "acme/api",
		Members: []v1alpha1.Member{
			{Principal: "system:slack-app", Role: "watcher"},
			{Principal: "github:Bob", Role: "watcher", Approver: true},
			{Principal: "human:promoted", Role: "owner", Approver: true},
			{Principal: "human:explicit-watcher", Role: "watcher"},
		},
	}}
	adHocRoom := &v1alpha1.Room{Spec: v1alpha1.RoomSpec{
		Owner:      "human:alice",
		Driver:     "human:alice",
		Repository: "acme/api",
	}}
	noRepoRoom := &v1alpha1.Room{Spec: v1alpha1.RoomSpec{
		Owner:  "system:factory",
		Driver: "system:factory",
		Members: []v1alpha1.Member{
			{Principal: "github:Bob", Role: "watcher", Approver: true},
		},
	}}

	humanP := func(id string, groups ...string) authn.Principal {
		return authn.Principal{Kind: envelope.ActorHuman, ID: id, Groups: groups}
	}
	g := Groups{Admin: adminGroup, Member: memberGroup}

	cases := []struct {
		name         string
		groups       Groups
		room         *v1alpha1.Room
		p            authn.Principal
		driver       string
		gh           GitHubStanding
		wantRole     Role
		wantApprover bool
		wantDriver   bool
	}{
		{
			name:     "agents-member with CanRead only on factory room stays Watcher",
			groups:   g,
			room:     factoryRoom,
			p:        humanP("human:carol", memberGroup),
			driver:   "system:factory",
			gh:       GitHubStanding{Login: "carol", CanRead: true},
			wantRole: Watcher,
		},
		{
			name:     "agents-member with CanWrite on factory room becomes Collaborator",
			groups:   g,
			room:     factoryRoom,
			p:        humanP("human:dave", memberGroup),
			driver:   "system:factory",
			gh:       GitHubStanding{Login: "dave", CanRead: true, CanWrite: true},
			wantRole: Collaborator,
		},
		{
			name:         "agents-member with CanWrite and IsMaintainer becomes Collaborator and Approver",
			groups:       g,
			room:         factoryRoom,
			p:            humanP("human:eve", memberGroup),
			driver:       "system:factory",
			gh:           GitHubStanding{Login: "eve", CanRead: true, CanWrite: true, IsMaintainer: true},
			wantRole:     Collaborator,
			wantApprover: true,
		},
		{
			name:         "agents-member with CanWrite matching github approver case-insensitively becomes Collaborator and Approver",
			groups:       g,
			room:         factoryRoom,
			p:            humanP("human:bob", memberGroup),
			driver:       "system:factory",
			gh:           GitHubStanding{Login: "bob", CanRead: true, CanWrite: true},
			wantRole:     Collaborator,
			wantApprover: true,
		},
		{
			name:     "github approver without CanWrite does not gain Approver or Collaborator",
			groups:   g,
			room:     factoryRoom,
			p:        humanP("human:bob", memberGroup),
			driver:   "system:factory",
			gh:       GitHubStanding{Login: "bob", CanRead: true, CanWrite: false, IsMaintainer: true},
			wantRole: Watcher,
		},
		{
			name:     "agents-member with CanWrite on ad-hoc human-owned room becomes Collaborator",
			groups:   g,
			room:     adHocRoom,
			p:        humanP("human:bob", memberGroup),
			driver:   "human:alice",
			gh:       GitHubStanding{Login: "bob", CanRead: true, CanWrite: true},
			wantRole: Collaborator,
		},
		{
			name:       "ad-hoc room owner is never downgraded by empty GitHubStanding",
			groups:     g,
			room:       adHocRoom,
			p:          humanP("human:alice", memberGroup),
			driver:     "human:alice",
			gh:         GitHubStanding{},
			wantRole:   Owner,
			wantDriver: true,
		},
		{
			name:     "room without repository ignores CanWrite and IsMaintainer",
			groups:   g,
			room:     noRepoRoom,
			p:        humanP("human:bob", memberGroup),
			driver:   "system:factory",
			gh:       GitHubStanding{Login: "bob", CanRead: true, CanWrite: true, IsMaintainer: true},
			wantRole: Watcher,
		},
		{
			name:     "room without repository ignores CanRead too under zero Groups",
			groups:   Groups{},
			room:     noRepoRoom,
			p:        humanP("human:bob"),
			driver:   "system:factory",
			gh:       GitHubStanding{Login: "bob", CanRead: true, CanWrite: true, IsMaintainer: true},
			wantRole: None,
		},
		{
			name:     "sponsored principal ignores GitHubStanding and stays Watcher",
			groups:   g,
			room:     factoryRoom,
			p:        authn.Principal{Kind: envelope.ActorSystem, ID: "system:slack-app", Sponsored: true},
			driver:   "system:factory",
			gh:       GitHubStanding{Login: "bob", CanRead: true, CanWrite: true, IsMaintainer: true},
			wantRole: Watcher,
		},
		{
			name:       "non-human principal ignores GitHubStanding",
			groups:     g,
			room:       factoryRoom,
			p:          authn.Principal{Kind: envelope.ActorSystem, ID: "system:factory", Groups: []string{adminGroup}},
			driver:     "system:factory",
			gh:         GitHubStanding{Login: "bob", CanRead: true, CanWrite: true, IsMaintainer: true},
			wantRole:   None,
			wantDriver: true,
		},
		{
			name:         "explicit Room.spec.members owner overrides CanWrite upward",
			groups:       g,
			room:         factoryRoom,
			p:            humanP("human:promoted", memberGroup),
			driver:       "system:factory",
			gh:           GitHubStanding{Login: "promoted", CanRead: true, CanWrite: true},
			wantRole:     Owner,
			wantApprover: true,
		},
		{
			name:     "explicit Room.spec.members watcher does not downgrade CanWrite Collaborator",
			groups:   g,
			room:     factoryRoom,
			p:        humanP("human:explicit-watcher", memberGroup),
			driver:   "system:factory",
			gh:       GitHubStanding{Login: "explicit-watcher", CanRead: true, CanWrite: true},
			wantRole: Collaborator,
		},
		{
			name:         "agents-admin stays Owner and Approver regardless of GitHubStanding",
			groups:       g,
			room:         factoryRoom,
			p:            humanP("human:boss", adminGroup),
			driver:       "system:factory",
			gh:           GitHubStanding{},
			wantRole:     Owner,
			wantApprover: true,
		},
		{
			name:     "unadmitted human gets no role from GitHubStanding when Groups is configured",
			groups:   g,
			room:     factoryRoom,
			p:        humanP("human:stranger", "backend"),
			driver:   "system:factory",
			gh:       GitHubStanding{Login: "bob", CanRead: true, CanWrite: true, IsMaintainer: true},
			wantRole: None,
		},
		{
			name:         "zero Groups derives Collaborator and Approver from GitHubStanding for chat routes",
			groups:       Groups{},
			room:         factoryRoom,
			p:            humanP("human:bob"),
			driver:       "system:factory",
			gh:           GitHubStanding{Login: "bob", CanRead: true, CanWrite: true},
			wantRole:     Collaborator,
			wantApprover: true,
		},
		{
			name:     "zero Groups with CanRead only derives Watcher",
			groups:   Groups{},
			room:     factoryRoom,
			p:        humanP("human:carol"),
			driver:   "system:factory",
			gh:       GitHubStanding{Login: "carol", CanRead: true},
			wantRole: Watcher,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := c.groups.ResolveWithGitHub(c.room, c.p, c.driver, true, c.gh)
			if s.Role != c.wantRole || s.Approver != c.wantApprover || s.Driver != c.wantDriver || !s.WebUI {
				t.Errorf("got %+v, want role %v approver %v driver %v", s, c.wantRole, c.wantApprover, c.wantDriver)
			}
		})
	}
}
