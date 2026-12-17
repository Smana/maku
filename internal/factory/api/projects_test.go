// SPDX-License-Identifier: Apache-2.0

package api_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/api"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/forge/forgetest"
)

const (
	linkOpen   = "k3f7a2qz" // open, its umbrella actRepo#412
	linkClosed = "m4g7b3ra" // closed, its umbrella actRepo#300
	linkFar    = "n5h7c4sb" // open, its umbrella Other/x#5
	linkMember = "Smana/web"
)

// linkAccess reads by principal and repository; nobody writes through it (Writers decides).
type linkAccess map[string]bool

func (linkAccess) CanWrite(context.Context, authn.Principal, string) (bool, error) { return false, nil }

func (a linkAccess) CanRead(_ context.Context, p authn.Principal, repository string) (bool, error) {
	return a[p.ID+"|"+repository], nil
}

func linkProject(id, repo string, issue int32, state string) *factoryv1.Project {
	return &factoryv1.Project{ObjectMeta: metav1.ObjectMeta{Name: id, Namespace: "agent-system"},
		Spec:   factoryv1.ProjectSpec{Repository: repo, Issue: issue},
		Status: factoryv1.ProjectStatus{State: state}}
}

// linkEnv serves three projects, and Smana/web beside actRepo. "dev" reads both umbrellas and
// writes every repository; "outsider" writes but reads no umbrella; "reader" reads the umbrella
// and writes the member's repository only; "nowrite" reads and writes the umbrella's repository
// and not the member's.
func linkEnv(t *testing.T) (env *actEnv, umbrella, member *forgetest.Fake) {
	t.Helper()
	env = newActEnv(t,
		linkProject(linkOpen, actRepo, 412, factoryv1.ProjectOpen),
		linkProject(linkClosed, actRepo, 300, factoryv1.ProjectClosed),
		linkProject(linkFar, "Other/x", 5, factoryv1.ProjectOpen))
	cfg := env.srv.Cfg.(*config.Config)
	cfg.Projects = config.Projects{Label: "maku/project"}
	cfg.Repositories = append(cfg.Repositories, config.Repository{Name: linkMember})
	env.srv.Auth = actTokens{
		"dev":      {Kind: envelope.ActorHuman, ID: "human:5", Sub: "zsub-contrib"},
		"outsider": {Kind: envelope.ActorHuman, ID: "human:6", Sub: "zsub-smana"},
		"nowrite":  {Kind: envelope.ActorHuman, ID: "human:7", Sub: "zsub-nowrite"},
		"reader":   {Kind: envelope.ActorHuman, ID: "human:8", Sub: "zsub-reader"},
		"slack":    {Kind: envelope.ActorSystem, ID: "system:slack-app", Sponsored: true, AccessToken: "slack"},
	}
	env.srv.Logins = actLogins{"zsub-contrib": "contributor", "zsub-smana": "Smana", "zsub-nowrite": "nowrite", "zsub-reader": "reader"}
	env.srv.Access = linkAccess{
		"human:5|" + actRepo: true, "human:5|Other/x": true,
		"human:7|" + actRepo: true,
		"human:8|" + actRepo: true,
	}
	// Who writes which repository, by GitHub login: newActEnv's own Writers ignores the repository.
	writes := map[string]bool{}
	for _, k := range []string{
		"contributor|" + actRepo, "contributor|" + linkMember, "contributor|Other/x",
		"Smana|" + actRepo, "Smana|" + linkMember,
		"nowrite|" + actRepo,
		"reader|" + linkMember,
	} {
		writes[strings.ToLower(k)] = true
	}
	env.srv.Writers = func(_ context.Context, repository, login string) (bool, error) {
		return writes[strings.ToLower(login+"|"+repository)], nil
	}
	umbrella, member = forgetest.NewFake(), forgetest.NewFake()
	member.SetIssue(forge.Issue{Number: 7, ID: 9007, State: "OPEN"})
	env.srv.ProjectForges = func(repo string) api.SubIssueForge {
		switch {
		case strings.EqualFold(repo, actRepo):
			return umbrella
		case strings.EqualFold(repo, linkMember):
			return member
		}
		return nil // a nil interface, as the wiring returns
	}
	return env, umbrella, member
}

func linkBody(umbrella string, umbrellaIssue int, repo string, issue int) string {
	return `{"umbrellaRepository":"` + umbrella + `","umbrellaIssue":` + strconv.Itoa(umbrellaIssue) +
		`,"repository":"` + repo + `","issue":` + strconv.Itoa(issue) + `}`
}

func TestLinkProjectMember(t *testing.T) {
	ok := linkBody(actRepo, 412, linkMember, 7)
	for _, tc := range []struct {
		name     string
		token    string
		project  string
		body     string
		arrange  func(env *actEnv, umbrella *forgetest.Fake)
		wantCode int
		want     string // the body's result or error code
		asked    bool   // the umbrella's forge was asked for the link
	}{
		{name: "links through the umbrella's forge with the member's numeric id", token: "dev", project: linkOpen, body: ok,
			wantCode: http.StatusOK, want: `"result":"linked"`, asked: true},
		{name: "the repository compares as GitHub does", token: "dev", project: linkOpen,
			body: linkBody(strings.ToLower(actRepo), 412, "smana/WEB", 7), wantCode: http.StatusOK, want: `"result":"linked"`, asked: true},
		{name: "projects off is a 404, objects left in the cluster or not", token: "dev", project: linkOpen, body: ok,
			arrange:  func(env *actEnv, _ *forgetest.Fake) { env.srv.Cfg.(*config.Config).Projects = config.Projects{} },
			wantCode: http.StatusNotFound, want: "404 page not found"},
		{name: "a project that does not exist", token: "dev", project: "aaaaaaaa", body: ok,
			wantCode: http.StatusNotFound, want: `"error":"project_unknown"`},
		{name: "a project whose umbrella the caller cannot read answers as one that does not exist", token: "outsider", project: linkOpen, body: ok,
			wantCode: http.StatusNotFound, want: `"error":"project_unknown"`},
		{name: "the umbrella the broker sent is not the object's", token: "dev", project: linkOpen,
			body: linkBody(actRepo, 413, linkMember, 7), wantCode: http.StatusConflict, want: `"error":"project_mismatch"`},
		{name: "a closed project", token: "dev", project: linkClosed,
			body: linkBody(actRepo, 300, linkMember, 7), wantCode: http.StatusConflict, want: `"error":"project_closed"`},
		{name: "a member of another owner", token: "dev", project: linkFar,
			body: linkBody("Other/x", 5, linkMember, 7), wantCode: http.StatusForbidden, want: `"error":"project_other_owner"`},
		{name: "a member repository the factory does not serve", token: "dev", project: linkOpen,
			body: linkBody(actRepo, 412, "Smana/unserved", 7), wantCode: http.StatusForbidden, want: `"error":"repository_not_allowed"`},
		{name: "a caller who reads the umbrella's repository and cannot write it adds nothing", token: "reader", project: linkOpen, body: ok,
			wantCode: http.StatusForbidden, want: `"error":"project_read_only"`},
		{name: "a caller who does not write the member's repository", token: "nowrite", project: linkOpen, body: ok,
			wantCode: http.StatusForbidden, want: `"error":"no_write"`},
		{name: "a sponsored principal", token: "slack", project: linkOpen, body: ok,
			wantCode: http.StatusForbidden, want: `"error":"human_only"`},
		{name: "no token", token: "", project: linkOpen, body: ok,
			wantCode: http.StatusUnauthorized, want: `"error":"unauthenticated"`},
		{name: "an id that is none", token: "dev", project: "NOPE", body: ok,
			wantCode: http.StatusBadRequest, want: `"error":"bad_member"`},
		{name: "an issue number that is none", token: "dev", project: linkOpen,
			body: linkBody(actRepo, 412, linkMember, 0), wantCode: http.StatusBadRequest, want: `"error":"bad_member"`},
		{name: "an unknown field", token: "dev", project: linkOpen, body: `{"title":"x"}`,
			wantCode: http.StatusBadRequest, want: `"error":"bad_json"`},
		{name: "a member issue GitHub does not know", token: "dev", project: linkOpen,
			body: linkBody(actRepo, 412, linkMember, 8), wantCode: http.StatusBadGateway, want: `"error":"link_failed"`},
		{name: "GitHub refuses the link", token: "dev", project: linkOpen, body: ok,
			arrange: func(_ *actEnv, umbrella *forgetest.Fake) {
				umbrella.FailSubIssues(errors.New("422 already has a parent"))
			},
			wantCode: http.StatusBadGateway, want: `"error":"link_failed"`, asked: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, umbrella, _ := linkEnv(t)
			if tc.arrange != nil {
				tc.arrange(env, umbrella)
			}
			rec := postAct(t, env.srv, tc.token, "/v1/projects/"+tc.project+"/members", tc.body)
			if rec.Code != tc.wantCode || !strings.Contains(rec.Body.String(), tc.want) {
				t.Fatalf("got %d %s, want %d with %s", rec.Code, rec.Body.String(), tc.wantCode, tc.want)
			}
			if got := slices.Contains(umbrella.Calls(), "sub-issue 412 9007"); got != tc.asked {
				t.Fatalf("umbrella calls = %v, want the link asked = %v", umbrella.Calls(), tc.asked)
			}
		})
	}
}

// The unknown project and the invisible one are one answer, byte for byte.
func TestLinkProjectMemberDoesNotTellAProjectExists(t *testing.T) {
	env, _, _ := linkEnv(t)
	body := linkBody(actRepo, 412, linkMember, 7)
	unknown := postAct(t, env.srv, "outsider", "/v1/projects/aaaaaaaa/members", body)
	invisible := postAct(t, env.srv, "outsider", "/v1/projects/"+linkOpen+"/members", body)
	closedInvisible := postAct(t, env.srv, "outsider", "/v1/projects/"+linkClosed+"/members", linkBody(actRepo, 300, linkMember, 7))
	if unknown.Code != invisible.Code || unknown.Body.String() != invisible.Body.String() ||
		unknown.Code != closedInvisible.Code || unknown.Body.String() != closedInvisible.Body.String() {
		t.Fatalf("unknown %d %q, invisible %d %q, closed and invisible %d %q", unknown.Code, unknown.Body.String(),
			invisible.Code, invisible.Body.String(), closedInvisible.Code, closedInvisible.Body.String())
	}
}

// With no forge for the umbrella's repository nothing is linked, and the route says so.
func TestLinkProjectMemberNeedsBothForges(t *testing.T) {
	env, _, member := linkEnv(t)
	env.srv.ProjectForges = func(repo string) api.SubIssueForge {
		if strings.EqualFold(repo, linkMember) {
			return member
		}
		return nil
	}
	rec := postAct(t, env.srv, "dev", "/v1/projects/"+linkOpen+"/members", linkBody(actRepo, 412, linkMember, 7))
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"error":"forge_unavailable"`) {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}
}
