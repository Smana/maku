// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/coordinationview"
	"github.com/Smana/maku/internal/coordinationwire"
	"github.com/Smana/maku/internal/factory/coordination"
)

// A plain owner/name counts only when the factory serves it somewhere (so "and/or" is a word), and
// a GitHub URL always counts: an unserved repository named by URL still refuses before any model call.
func TestExplicitRepositoriesSelectCoordination(t *testing.T) {
	for text, want := range map[string][]string{
		"change Smana/public-contracts then Smana/public-consumer": {"Smana/public-contracts", "Smana/public-consumer"},
		"fix Smana/a": {"Smana/a"},
		"fix Smana/a and again Smana/a, then https://github.com/Smana/b": {"Smana/a", "Smana/b"},
		"no repository here, just a/b-ish words like and/or":             {},
		"three: o/a o/b o/c": {"o/a", "o/b", "o/c"},
	} {
		known := []string{"Smana/public-contracts", "Smana/public-consumer", "Smana/a", "o/a", "o/b", "o/c"}
		if got := explicitRepositories(text, known); (len(got) > 0 || len(want) > 0) && !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %v, want %v", text, got, want)
		}
	}
}

func projectionView(restricted int) coordinationwire.View {
	v := coordination.CoordinationView{ParentTask: "pppppppp", Phase: "Coordinating", Reason: "children_running", PlanHash: "0123456789abcdef",
		Plan: v1alpha1.CoordinationPlan{ID: "pppppppp", Version: 2, Primary: v1alpha1.CoordinationPrimary{Repository: "o/a"},
			Children: []v1alpha1.CoordinationChild{{ID: "contract", Repository: "o/a"}, {ID: "consumer", Repository: "o/b"}}},
		Children: []coordination.CoordinationChildView{
			{ID: "contract", Repository: "o/a", Room: "aaaabbbb", Phase: "Merged", PRURL: "https://github.com/o/a/pull/2"},
			{ID: "consumer", Repository: "o/b", Room: "ccccdddd", Phase: "Running", Reason: "BSECRET"},
		},
		Recovery: &v1alpha1.RecoveryProposal{Code: "retry_child", ChildID: "consumer"}}
	if restricted > 0 {
		v.Plan.Children, v.Children, v.Recovery = v.Plan.Children[:1], v.Children[:1], nil
	}
	w, err := coordinationview.Wire(coordinationview.View{CoordinationView: v, RestrictedChildren: restricted})
	if err != nil {
		panic(err) // a fixture that does not round-trip
	}
	return w
}

func TestSlackProjectionFullServesEveryChild(t *testing.T) {
	p, ok := projectCoordination(projectionView(0), Channel{Repositories: []string{"o/a", "o/b"}}, "https://rooms.example")
	if !ok || p.Outcome != projectionFull || len(p.Lines) < 3 {
		t.Fatalf("%+v", p)
	}
	text := strings.Join(p.Lines, "\n")
	for _, want := range []string{"contract (o/a): Merged", "consumer (o/b): Running", "retry_child", "https://rooms.example/r/pppppppp"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %s", want, text)
		}
	}
}

func TestSlackProjectionPartialIsCoarseOnly(t *testing.T) {
	for name, c := range map[string]struct {
		v  coordinationwire.View
		ch Channel
	}{
		"a channel serving the primary only": {projectionView(0), Channel{Repositories: []string{"o/a"}}},
		"a child withheld from the App":      {projectionView(1), Channel{Repositories: []string{"o/a", "o/b"}}},
	} {
		t.Run(name, func(t *testing.T) {
			p, ok := projectCoordination(c.v, c.ch, "https://rooms.example")
			text := strings.Join(p.Lines, "\n")
			if !ok || p.Outcome != projectionCoarse || len(p.Lines) != 1 || strings.Contains(text, "consumer") || strings.Contains(text, "BSECRET") ||
				strings.Contains(text, "o/b") || !strings.Contains(text, "https://rooms.example/r/pppppppp") {
				t.Fatalf("%+v", p)
			}
		})
	}
}

func TestSlackProjectionUnservedPrimaryDrops(t *testing.T) {
	if p, ok := projectCoordination(projectionView(0), Channel{Repositories: []string{"o/b"}}, "https://rooms.example"); ok || p.Outcome != projectionDropped {
		t.Fatalf("%+v", p)
	}
}

// coordination_draft sends the planner's plan and planning record back as the broker served them, byte
// for byte: the App reads the plan through its own read model, which keeps only what it renders, and a
// re-encoding through it would drop what the hash covers.
func TestCoordinationDraftPassesThePlanThrough(t *testing.T) {
	var body []byte
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ = io.ReadAll(r.Body)
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{"structuredContent":{"parentTask":"pppppppp","planHash":"h","version":1}}}`)
	}))
	defer srv.Close()
	b := Broker{Broker: chat.Broker{URL: srv.URL, HC: srv.Client(), Tokens: &Tokens{Fetch: func(context.Context) (*oauth2.Token, error) {
		return &oauth2.Token{AccessToken: "t", Expiry: time.Now().Add(time.Hour)}, nil
	}}}}
	plan := `{"id":"pppppppp","version":1,"primary":{"repository":"o/a"},"children":[{"id":"c","repository":"o/a","maintainer":"github:dev","tier":"light"}]}`
	res := CoordinationPlanResult{Plan: json.RawMessage(plan), Hash: strings.Repeat("a", 64), Planning: json.RawMessage(`{"attemptID":"att"}`)}
	if err := b.CoordinationDraft(t.Context(), "pppppppp", res, "slack:T01ABC/U02DEF"); err != nil {
		t.Fatal(err)
	}
	var call struct {
		Params struct {
			Name      string                     `json:"name"`
			Arguments map[string]json.RawMessage `json:"arguments"`
		} `json:"params"`
	}
	if err := json.Unmarshal(body, &call); err != nil {
		t.Fatal(err)
	}
	if call.Params.Name != "coordination_draft" || string(call.Params.Arguments["plan"]) != plan ||
		string(call.Params.Arguments["planning"]) != `{"attemptID":"att"}` {
		t.Fatalf("%s", body)
	}
	if err := b.CoordinationDraft(t.Context(), "qqqqqqqq", res, "slack:T01ABC/U02DEF"); err == nil {
		t.Fatal("a draft for another parent than the plan's was sent")
	}
}
