// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/skillpin"
	"github.com/Smana/maku/internal/factory/skillsource"
	"github.com/Smana/maku/internal/skills"
)

type fakeSkillLister struct {
	commit string
	marked []skillpin.Marked
	err    error
}

func (f *fakeSkillLister) MarkedSkills(context.Context, string) (string, []skillpin.Marked, error) {
	return f.commit, f.marked, f.err
}

const skillText = "---\nname: chart-check\ndescription: Check charts.\nmetadata:\n  maku-roles: implementer tester\n---\nRun task chart:check.\n"

func skillsServer(l SkillLister, owned bool) *Server {
	s := catalogueServer(true)
	s.Skills = l
	s.Owned = func(string) bool { return owned }
	return s
}

func lister() *fakeSkillLister {
	return &fakeSkillLister{commit: strings.Repeat("c", 40), marked: []skillpin.Marked{
		{Listed: skills.Listed{Name: "big", Description: "Too large.", Roles: []string{"implementer"}, Refusal: skills.RefusedSkillMD, Files: []skills.File{}}},
		{Listed: skills.Listed{Name: "chart-check", Description: "Check charts.", Roles: []string{"implementer", "tester"}, SkillMDSize: int64(len(skillText)),
			Files: []skills.File{{Path: "scripts/run.sh", Size: 20, SHA256: strings.Repeat("b", 64)}}}, Text: skillText},
	}}
}

func TestSkillRoutes(t *testing.T) {
	list := "/v1/skills/" + coordPrimary
	for name, tc := range map[string]struct {
		token, path string
		code        int
		want        string
	}{
		"a reader lists the skills":       {"human", list, http.StatusOK, `"name":"big"`},
		"one skill carries its text":      {"human", list + "/chart-check", http.StatusOK, "Run task chart:check."},
		"a skill not on the branch":       {"human", list + "/nope", http.StatusNotFound, `"not_found"`},
		"a name that is not a skill name": {"human", list + "/Bad_Name", http.StatusBadRequest, `"bad_skill"`},
		"served but not readable":         {"reader", list, http.StatusNotFound, `"not_found"`},
		"an unserved repository":          {"human", "/v1/skills/Smana/elsewhere", http.StatusNotFound, `"not_found"`},
		"a sponsored principal":           {"slack", list, http.StatusForbidden, `"human_only"`},
		"a machine":                       {"machine", list, http.StatusForbidden, `"human_only"`},
		"unauthenticated":                 {"", list, http.StatusUnauthorized, `"unauthenticated"`},
	} {
		t.Run(name, func(t *testing.T) {
			w := getAs(skillsServer(lister(), true).Handler(), tc.token, tc.path)
			if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.want) {
				t.Fatalf("%d %s, want %d with %s", w.Code, w.Body, tc.code, tc.want)
			}
		})
	}

	w := getAs(skillsServer(lister(), true).Handler(), "human", list)
	var got skills.Listing
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.Commit == "" || len(got.Skills) != 2 {
		t.Fatalf("listing = (%+v, %v)", got, err)
	}
	if strings.Contains(w.Body.String(), "Run task chart:check.") || strings.Contains(w.Body.String(), `"text"`) {
		t.Fatal("the list carries SKILL.md text")
	}
	w = getAs(skillsServer(lister(), true).Handler(), "human", list+"/chart-check")
	var one skills.ListedSkill
	if err := json.Unmarshal(w.Body.Bytes(), &one); err != nil || one.Skill.Name != "chart-check" || one.Text != skillText || one.Commit == "" {
		t.Fatalf("one skill = (%+v, %v)", one, err)
	}
}

func TestSkillRoutesRefusals(t *testing.T) {
	list := "/v1/skills/" + coordPrimary
	for name, tc := range map[string]struct {
		srv  *Server
		code int
		want string
	}{
		"another factory's repository": {skillsServer(lister(), false), http.StatusNotFound, `"not_found"`},
		"GitHub cannot be read":        {skillsServer(&fakeSkillLister{err: errors.New("502")}, true), http.StatusServiceUnavailable, `"skills_unavailable"`},
		"no reader configured":         {skillsServer(nil, true), http.StatusNotFound, ""},
	} {
		t.Run(name, func(t *testing.T) {
			w := getAs(tc.srv.Handler(), "human", list)
			if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.want) {
				t.Fatalf("%d %s", w.Code, w.Body)
			}
		})
	}
}

// D33: the broker reads the catalogue with its own system token for a local-mode human. Only
// system:broker is admitted, read-only, behind the same config and ownership fence; the broker
// has already checked the human's standing, so no per-human GitHub read check applies.
func TestSkillRoutesAdmitTheBroker(t *testing.T) {
	list := "/v1/skills/" + coordPrimary
	for name, tc := range map[string]struct {
		token, path string
		owned       bool
		code        int
		want        string
	}{
		"the broker lists the skills":          {"system-with-sub", list, true, http.StatusOK, `"name":"big"`},
		"the broker reads one skill":           {"system-with-sub", list + "/chart-check", true, http.StatusOK, "Run task chart:check."},
		"the broker on an unserved repository": {"system-with-sub", "/v1/skills/Smana/elsewhere", true, http.StatusNotFound, `"not_found"`},
		"the broker on another factory's":      {"system-with-sub", list, false, http.StatusNotFound, `"not_found"`},
		"the broker, a bad skill name":         {"system-with-sub", list + "/Bad_Name", true, http.StatusBadRequest, `"bad_skill"`},
		"another system principal":             {"machine", list, true, http.StatusForbidden, `"human_only"`},
		"a sponsored system:broker":            {"sponsored-broker", list, true, http.StatusForbidden, `"human_only"`},
		"an internal system:broker":            {"internal-broker", list, true, http.StatusForbidden, `"human_only"`},
		"an internal principal":                {"internal", list, true, http.StatusForbidden, `"human_only"`},
	} {
		t.Run(name, func(t *testing.T) {
			s := skillsServer(lister(), tc.owned)
			auth := s.Auth.(byToken)
			auth["sponsored-broker"] = authn.Principal{Kind: envelope.ActorSystem, ID: BrokerPrincipal, Sub: "x", Sponsored: true}
			auth["internal-broker"] = authn.Principal{Kind: envelope.ActorSystem, ID: BrokerPrincipal, Sub: "x", Internal: true}
			w := getAs(s.Handler(), tc.token, tc.path)
			if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.want) {
				t.Fatalf("%d %s, want %d with %s", w.Code, w.Body, tc.code, tc.want)
			}
		})
	}
}

type fakeTrustedReader struct {
	sha string
}

func (f fakeTrustedReader) ResolveRef(context.Context, string, string) (string, error) {
	return f.sha, nil
}
func (f fakeTrustedReader) Tree(context.Context, string, string, string) ([]string, error) {
	return []string{"terraform-lint"}, nil
}
func (f fakeTrustedReader) File(context.Context, string, string, string) ([]byte, bool, error) {
	return []byte("---\nname: terraform-lint\ndescription: Run tflint cleanly.\n---\nBody\n"), true, nil
}

type fakeTrustedPublic map[string]bool

func (p fakeTrustedPublic) Public(_ context.Context, repo string) (bool, error) { return p[repo], nil }

func TestTrustedSkillSourcesRoute(t *testing.T) {
	const sha = "0123456789abcdef0123456789abcdef01234567"
	s := skillsServer(lister(), true)
	s.Cfg.Current().Skills.TrustedSources = []config.TrustedSource{{Repo: "anthropics/skills", Path: "skills"}}
	res := &skillsource.Resolver{
		Reader: fakeTrustedReader{sha: sha},
		Public: fakeTrustedPublic{"anthropics/skills": true},
	}
	s.SkillSources = func(context.Context, string) *skillsource.Resolver { return res }
	w := getAs(s.Handler(), "human", "/v1/skill-sources/"+coordPrimary)
	if w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	var got skills.TrustedListing
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Entries) != 1 || got.Entries[0].Name != "terraform-lint" || got.Entries[0].Commit != sha {
		t.Fatalf("got = %+v", got)
	}
}
