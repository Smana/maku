// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/Smana/maku/internal/maku"
	"github.com/Smana/maku/internal/projectwire"
)

const importerPlan = "mfrggzdfmztwq2lknnwg23tpoa"

// importer is a plan over two repositories, as the broker answers a check of it.
func importer() *projectwire.Plan {
	return &projectwire.Plan{
		Project: projectwire.PlanProject{Title: "Ship the importer", Repository: "acme/app"},
		Steps: []projectwire.PlanStep{
			{Number: 1, Issues: []projectwire.PlanIssue{{Index: 1, Repository: "acme/app", Title: "importer: read a file", Workflow: "standard", MicroUSD: 5_100_000}}},
			{Number: 2, Issues: []projectwire.PlanIssue{{Index: 2, Repository: "acme/docs", Title: "docs: a guide to import", Workflow: "careful", MicroUSD: 13_600_000}}},
		},
		Repositories: []projectwire.PlanRepository{{Repository: "acme/app", CanStart: true}, {Repository: "acme/docs", CanStart: true}},
		Issues:       2, MicroUSD: 18_700_000, Label: "Start 2 issues, up to $18.70",
		Does: []string{"Maku files an umbrella issue and 2 issues in 2 repositories, links them in this order, and starts each one when its turn comes."},
	}
}

// startImporter runs maku start on importerPlan. plan is what the broker's check says of it, and presses what its start
// answers, one after the other. yes is the developer's answer.
func startImporter(t *testing.T, plan *projectwire.Plan, yes bool, presses ...string) (out string, asked []string, started int, err error) {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		body, _ := io.ReadAll(r.Body)
		switch r.URL.RequestURI() {
		case "/api/handoffs/" + importerPlan + "/check?projects=1":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": importerPlan, "hash": "h1", "canStart": plan.Label != "", "repository": "acme/app", "approval": plan})
		case "/api/handoffs/" + importerPlan + "/start":
			if string(body) != `{"hash":"h1"}` || started >= len(presses) {
				t.Errorf("press %d sends %s", started+1, body)
			}
			if strings.HasPrefix(presses[started], `{"error"`) {
				w.WriteHeader(http.StatusServiceUnavailable)
			}
			_, _ = io.WriteString(w, presses[started])
			started++
		default:
			t.Errorf("asked for %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	said := &strings.Builder{}
	r := Maku{Dir: t.TempDir(), HC: srv.Client(), Out: said, Err: io.Discard,
		Ask: func(q string) (bool, error) { asked = append(asked, q); return yes, nil },
		FileIssue: func(context.Context, string, string, string) (string, error) {
			t.Error("the developer's gh filed an issue")
			return "", nil
		}}
	if err := r.Run(t.Context(), []string{"configure", "--url", srv.URL, "--issuer", srv.URL, "--client-id", "cli", "--project-id", "1"}); err != nil {
		t.Fatal(err)
	}
	if err := maku.SaveToken(filepath.Join(r.Dir, "token.json"), &oauth2.Token{AccessToken: "tok-test", TokenType: "Bearer", Expiry: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	said.Reset()
	err = r.Run(t.Context(), []string{"start", "--plan", importerPlan})
	return strings.ReplaceAll(said.String(), srv.URL, "https://maku.test"), asked, started, err
}

const importerDone = `{"repository":"acme/app","link":"linked","project":{"id":"n3w2pr7j","title":"Ship the importer","repository":"acme/app","issue":101}}`

// The terminal shows what the page shows, asks once, and leaves the filing to Maku: gh knows one repository.
func TestMakuStartsAPlanOverSeveralRepositories(t *testing.T) {
	out, asked, started, err := startImporter(t, importer(), true,
		`{"more":true,"text":"2 of 3 filed"}`, `{"more":true,"text":"3 of 3 filed. Linking them."}`, importerDone)
	want := `Ship the importer · a new project in acme/app

Step 1
- importer: read a file · app · standard · $5.10

Step 2
- docs: a guide to import · docs · careful · $13.60

Maku files an umbrella issue and 2 issues in 2 repositories, links them in this order, and starts each one when its turn comes.

Start 2 issues, up to $18.70 · Read each issue, or change its workflow (https://maku.test/plans/` + importerPlan + `)
2 of 3 filed
3 of 3 filed. Linking them.
Started: Ship the importer
2 issues, up to $18.70. Each one starts when its turn comes: follow the project (https://maku.test/projects/n3w2pr7j).
`
	if err != nil || out != want || started != 3 || !slices.Equal(asked, []string{"Start 2 issues, up to $18.70? [y/N] "}) {
		t.Fatalf("asked %q, started %d times, %v\n%s\nwant\n%s", asked, started, err, out, want)
	}
}

func TestMakuStartsNothingThatTheDeveloperDidNotSayYesTo(t *testing.T) {
	out, _, started, err := startImporter(t, importer(), false)
	if err != nil || started != 0 || !strings.HasSuffix(out, "\nNothing filed.\n") {
		t.Errorf("after a no: started %d times, %v\n%s", started, err, out)
	}

	theirs := importer()
	theirs.Label, theirs.Does = "", []string{"You can't start tasks in app: ask @sam.", "You can't start tasks in docs: ask @sam."}
	out, asked, started, err := startImporter(t, theirs, true)
	if err == nil || err.Error() != "start: you may start none of these tasks, so nothing was filed" || started != 0 || len(asked) != 0 || !strings.Contains(out, "ask @sam.") {
		t.Errorf("a plan that is someone else's to start: asked %q, started %d times, %v\n%s", asked, started, err, out)
	}

	done := importer()
	done.Started, done.Label, done.Does, done.Project.ID = true, "", nil, "n3w2pr7j"
	out, asked, started, err = startImporter(t, done, true)
	if err != nil || started != 0 || len(asked) != 0 || !strings.HasSuffix(out, "\nThis plan is filed and started already: https://maku.test/projects/n3w2pr7j\n") {
		t.Errorf("a plan that is started: asked %q, started %d times, %v\n%s", asked, started, err, out)
	}
}

func TestMakuSaysHowToGoOnAfterAFailure(t *testing.T) {
	said := "1 of 2 issues are filed: #102. GitHub did not take the next one. Start again to file the rest."
	_, _, started, err := startImporter(t, importer(), true, `{"more":true,"text":"2 of 3 filed"}`, fmt.Sprintf(`{"error":"start_failed","message":%q}`, said))
	if want := "start: " + said + " (run maku start --plan " + importerPlan + " to go on)"; err == nil || err.Error() != want || started != 2 {
		t.Fatalf("started %d times, %v, want %q", started, err, want)
	}

	// An answer with an empty project ID is refused cleanly instead of printing a broken /projects/ URL.
	_, _, _, err = startImporter(t, importer(), true, `{"repository":"acme/app","link":"linked","project":{"title":"Ship the importer"}}`)
	if want := "start: the broker names no project (run maku start --plan " + importerPlan + " to go on)"; err == nil || err.Error() != want {
		t.Fatalf("empty project id: %v, want %q", err, want)
	}
}
