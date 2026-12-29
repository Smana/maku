// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/advice"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/intake"
	"github.com/Smana/maku/internal/runrequest"
	"github.com/Smana/maku/internal/skillrec"
	"github.com/Smana/maku/internal/skills"
	"github.com/Smana/maku/internal/store"
)

type fakeStaticAuth struct{ p authn.Principal }

func (f fakeStaticAuth) Authenticate(_ context.Context, _ string) (authn.Principal, error) {
	return f.p, nil
}

type fakeChatLinkLookup struct {
	links map[string]string // provider|workspace|user -> sub
}

func (f fakeChatLinkLookup) ChatLink(_ context.Context, provider, workspace, user string) (string, bool, error) {
	sub, ok := f.links[provider+"|"+workspace+"|"+user]
	return sub, ok, nil
}

type countingSkillCatalogue struct {
	memSkillCatalogue
	calls int
}

func (c *countingSkillCatalogue) Skills(ctx context.Context, tok, repo string) (skills.Listing, error) {
	c.calls++
	return c.memSkillCatalogue.Skills(ctx, tok, repo)
}

func (c *countingSkillCatalogue) Skill(ctx context.Context, tok, repo, name string) (skills.ListedSkill, error) {
	c.calls++
	return c.memSkillCatalogue.Skill(ctx, tok, repo, name)
}

type errVisibility struct{ err error }

func (v errVisibility) Public(context.Context, string) (bool, error) { return false, v.err }

func getDigest(t *testing.T, e env, query string, h http.Header) (int, http.Header, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, e.ts.URL+"/api/advice/digest?repository="+query, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header = h.Clone()
	resp, err := e.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, string(b)
}

func TestTheDigestSaysOnlyThatSomethingIsOpen(t *testing.T) {
	now := time.Now().UTC()
	sent := func(state string) func(*Server, *fakeAdvice, *countingSkillCatalogue, *fakeTrusted) {
		return func(s *Server, st *fakeAdvice, _ *countingSkillCatalogue, _ *fakeTrusted) {
			_ = st.RecordAdviceFixSent(t.Context(), store.AdviceFix{Repository: "acme/web", FixID: "agents-scope", Pain: advice.OffCourse, Kind: "rule",
				URL: "https://github.com/acme/web/pull/57"}, now)
			s.AdviceFixes = &fakeAdviceFixSender{state: runrequest.AdviceFixState{State: state, At: now}}
		}
	}
	setup := func(dismissed bool) func(*Server, *fakeAdvice, *countingSkillCatalogue, *fakeTrusted) {
		return func(s *Server, _ *fakeAdvice, _ *countingSkillCatalogue, _ *fakeTrusted) {
			rs := newFakeReadinessStore(nil)
			if dismissed {
				_ = rs.DismissAdviceReadiness(t.Context(), "human:maint", "acme/web", now)
			}
			s.Readiness, s.ReadinessCheck = rs, &fakeReadinessInspector{}
		}
	}
	lint := []store.EvidenceCount{{Item: "tflint", Count: 3, Rooms: []string{"k2m4p6qa", "k2m4p6qb", "k2m4p6qc"}}}
	key := skillrec.CICards([]skillrec.CIFailure{{Check: "tflint", Count: 3}})[0].Key
	failing := func(dismissals map[string]time.Time) func(*Server, *fakeAdvice, *countingSkillCatalogue, *fakeTrusted) {
		return func(s *Server, _ *fakeAdvice, cat *countingSkillCatalogue, tr *fakeTrusted) {
			s.Skills, s.SkillCatalogue, s.TrustedSkills = &memSkillStore{}, cat, tr
			s.Recommendations = &fakeRecs{ci: lint, dismissals: dismissals}
		}
	}
	for _, c := range []struct {
		name string
		with func(*Server, *fakeAdvice, *countingSkillCatalogue, *fakeTrusted)
		open bool
	}{
		{"nothing", func(*Server, *fakeAdvice, *countingSkillCatalogue, *fakeTrusted) {}, false},
		{"a sent fix, open on GitHub", sent(runrequest.AdviceFixOpen), true},
		{"a sent fix, merged since", sent(runrequest.AdviceFixDone), false},
		{"a sent fix, closed since", sent(runrequest.AdviceFixClosed), false},
		{"a problem that repeats, not sent yet", func(_ *Server, st *fakeAdvice, _ *countingSkillCatalogue, _ *fakeTrusted) {
			repeat(st, now, advice.OffCourse, "dev1", "dev2", "maint")
		}, false},
		{"a setup check", setup(false), true},
		{"a setup check, dismissed", setup(true), false},
		{"a check that keeps failing", failing(nil), true},
		{"that suggestion, dismissed", failing(map[string]time.Time{key: now}), false},
		{"a model card alone", func(s *Server, _ *fakeAdvice, cat *countingSkillCatalogue, tr *fakeTrusted) {
			s.Skills, s.SkillCatalogue, s.TrustedSkills = &memSkillStore{}, cat, tr
			s.Recommendations = &fakeRecs{cards: []store.RecCard{{
				Pass: 1, Ordinal: 1, Suggestion: "Add a skill", Why: "verdicts",
				Evidence: []string{"room:k2m4p6qa"}, At: now,
			}}}
		}, false},
		{"a removal card alone", func(s *Server, _ *fakeAdvice, cat *countingSkillCatalogue, tr *fakeTrusted) {
			cat.list = skills.Listing{Commit: "abc123", Skills: []skills.Listed{{Name: "idle-skill", Description: "old"}}}
			s.Skills, s.SkillCatalogue, s.TrustedSkills = &memSkillStore{}, cat, tr
			s.Recommendations = &fakeRecs{outcomes: map[string]store.SkillOutcome{"idle-skill": {
				Loaded: store.OutcomeCounts{Tasks: 10, Merged: 1, Clean: 0},
			}}}
		}, false},
		{"an import card with its ci_check dismissed", func(s *Server, _ *fakeAdvice, cat *countingSkillCatalogue, tr *fakeTrusted) {
			tr.entries = []skills.TrustedEntry{{Repo: "anthropics/skills", Commit: "abc123", Path: "skills/tflint-style", Name: "tflint-style", Description: "tflint checks"}}
			s.Skills, s.SkillCatalogue, s.TrustedSkills = &memSkillStore{}, cat, tr
			s.Recommendations = &fakeRecs{ci: lint, dismissals: map[string]time.Time{key: now}}
		}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := newFakeAdvice()
			cat := &countingSkillCatalogue{memSkillCatalogue: memSkillCatalogue{err: errors.New("not a person")}}
			tr := &fakeTrusted{}
			e := slackAdvice(t, st, "public", closedUnmerged())
			c.with(e.srv, st, cat, tr)
			code, hdr, body := getDigest(t, e, "Acme/Web", asSlack)
			if want := fmt.Sprintf(`{"open":%v}`, c.open); code != http.StatusOK || strings.TrimSpace(body) != want {
				t.Errorf("%d %s, want %s", code, body, want)
			}
			if cc := hdr.Get("Cache-Control"); cc != "no-store" {
				t.Errorf("Cache-Control = %q, want no-store", cc)
			}
			if cat.calls != 0 {
				t.Errorf("SkillCatalogue called %d times, want 0", cat.calls)
			}
			if tr.asked != 0 {
				t.Errorf("TrustedSkills called %d times, want 0", tr.asked)
			}
		})
	}
}

func TestTheDigestHonorsLock3AndRefusesInternal(t *testing.T) {
	now := time.Now().UTC()
	openFix := func(t *testing.T, allowPrivate bool, vis intake.Publicity) env {
		t.Helper()
		st := newFakeAdvice()
		_ = st.RecordAdviceFixSent(t.Context(), store.AdviceFix{Repository: "acme/web", FixID: "agents-scope", Pain: advice.OffCourse, Kind: "rule",
			URL: "https://github.com/acme/web/pull/57"}, now)
		e := slackAdvice(t, st, "public", closedUnmerged())
		e.srv.AdviceFixes = &fakeAdviceFixSender{state: runrequest.AdviceFixState{State: runrequest.AdviceFixOpen, At: now}}
		e.srv.ChatProof.Providers[0].AllowPrivateRepos = allowPrivate
		e.srv.Visibility = vis
		return e
	}

	for _, c := range []struct {
		name         string
		allowPrivate bool
		vis          intake.Publicity
		want         string
	}{
		{"private repo with allowPrivateRepos false", false, fakeVisibility(false), `{"open":false}`},
		{"unverified visibility with allowPrivateRepos false", false, errVisibility{err: errors.New("github down")}, `{"open":false}`},
		{"private repo with allowPrivateRepos true", true, fakeVisibility(false), `{"open":true}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			code, hdr, body := getDigest(t, openFix(t, c.allowPrivate, c.vis), "acme/web", asSlack)
			if code != http.StatusOK || strings.TrimSpace(body) != c.want {
				t.Errorf("%d %s, want 200 %s", code, body, c.want)
			}
			if cc := hdr.Get("Cache-Control"); cc != "no-store" {
				t.Errorf("Cache-Control = %q, want no-store", cc)
			}
		})
	}

	t.Run("internal principal refused", func(t *testing.T) {
		e := openFix(t, true, fakeVisibility(true))
		e.srv.Sponsored = fakeStaticAuth{p: authn.Principal{
			Kind:        envelope.ActorSystem,
			ID:          "system:slack-app",
			Sponsored:   true,
			Internal:    true,
			AccessToken: "slack-tok",
			Expiry:      time.Now().Add(time.Hour),
		}}
		code, hdr, body := getDigest(t, e, "acme/web", asSlack)
		if code != http.StatusForbidden {
			t.Errorf("%d %s, want 403", code, body)
		}
		if cc := hdr.Get("Cache-Control"); cc != "no-store" {
			t.Errorf("Cache-Control = %q, want no-store", cc)
		}
	})
}

func TestTheDigestIsTheChatAppsOnly(t *testing.T) {
	e := slackAdvice(t, newFakeAdvice(), "public", closedUnmerged())
	for name, c := range map[string]struct {
		query string
		h     http.Header
	}{
		"a person":                       {"acme/web", header("dev1")},
		"a repository it does not serve": {"acme/other", asSlack},
		"no repository":                  {"", asSlack},
	} {
		if code, body := doReq(t, e, http.MethodGet, "/api/advice/digest?repository="+c.query, "", c.h); code != http.StatusForbidden {
			t.Errorf("%s: %d %s, want 403", name, code, body)
		}
	}
}

func TestAdviceDelegatedChatCaller(t *testing.T) {
	e, h := slackAdvice(t, newFakeAdvice(), "public", closedUnmerged()), asSlack
	// Missing ?user= is refused.
	if code, _ := doReq(t, e, http.MethodGet, "/api/rooms/"+roomID+"/advice", "", h); code != http.StatusForbidden {
		t.Fatalf("missing user: got %d, want 403", code)
	}
	// Linked starter gets ask:true.
	if code, body := doReq(t, e, http.MethodGet, "/api/rooms/"+roomID+"/advice?user=U01DEV", "", h); code != http.StatusOK || !strings.Contains(body, `"ask":true`) {
		t.Fatalf("linked starter GET: %d %s", code, body)
	}
	// Linked teammate gets ask:false.
	if code, body := doReq(t, e, http.MethodGet, "/api/rooms/"+roomID+"/advice?user=U02PEER", "", h); code != http.StatusOK || strings.TrimSpace(body) != `{"ask":false}` {
		t.Fatalf("linked teammate GET: %d %s", code, body)
	}
	// Starter answers via Slack delegation -> tip returned, then kept via /api/advice/tips.
	if code, body := doReq(t, e, http.MethodPost, "/api/rooms/"+roomID+"/advice?user=U01DEV", `{"answer":"off_course"}`, h); code != http.StatusOK || !strings.Contains(body, `"entry":"scope"`) {
		t.Fatalf("linked starter POST answer: %d %s", code, body)
	}
	if code, _ := doReq(t, e, http.MethodPost, "/api/advice/tips?user=U01DEV", `{"repository":"acme/web","entry":"scope","act":"kept","room":"`+roomID+`"}`, h); code != http.StatusNoContent {
		t.Fatalf("linked starter POST tip: %d, want 204", code)
	}

	// Lock 3: internal/private room with AllowPrivateRepos=false returns ask=false on GET and 403 on POST.
	ePriv := slackAdvice(t, newFakeAdvice(), "internal", closedUnmerged())
	if code, body := doReq(t, ePriv, http.MethodGet, "/api/rooms/"+roomID+"/advice?user=U01DEV", "", h); code != http.StatusOK || strings.TrimSpace(body) != `{"ask":false}` {
		t.Fatalf("Lock 3 GET: %d %s", code, body)
	}
	if code, _ := doReq(t, ePriv, http.MethodPost, "/api/rooms/"+roomID+"/advice?user=U01DEV", `{"answer":"off_course"}`, h); code != http.StatusForbidden {
		t.Fatalf("Lock 3 POST: %d, want 403", code)
	}
}
