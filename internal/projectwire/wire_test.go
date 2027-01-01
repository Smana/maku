// SPDX-License-Identifier: Apache-2.0

package projectwire

import (
	"encoding/json"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
	"time"
)

// The project/v1 example, key for key and in its order.
const specExample = `{"schema":"project/v1","id":"k3f7a2qz","title":"SSO for tenants","url":"https://github.com/acme/platform/issues/412","repository":"acme/platform","issue":412,"state":"open","observedAt":"2026-12-16T10:02:11Z","progress":{"done":4,"total":6},"needsYou":1,"costMicroUSD":8420000,"restricted":0,"unserved":1,"truncated":0,` +
	`"steps":[{"number":1,"state":"now","members":[` + memberExample + `],"restricted":1}],"groups":[{"repository":"acme/platform","members":[` + memberExample + `]}]}`

const memberExample = `{"repository":"acme/platform","issue":413,"title":"OIDC client","url":"https://github.com/acme/platform/issues/413","state":"open","room":"h2k9x4mb","status":{"kind":"waiting-pr","icon":"⏳","text":"Waiting — review and approve PR #420"},"reason":"needs_you","needsYou":true,"need":{"room":"h2k9x4mb","kind":"merge","id":"420","label":"Review","text":"Approve pull request #420"},"waitedBy":2,"pullRequests":[{"repository":"acme/platform","number":420,"state":"open","url":"https://github.com/acme/platform/pull/420"}],"costMicroUSD":2310000}`

func example() View {
	at := time.Date(2026, 12, 16, 10, 2, 11, 0, time.UTC)
	cost := int64(8420000)
	oidc := Member{Repository: "acme/platform", Issue: 413, Title: "OIDC client", URL: "https://github.com/acme/platform/issues/413", State: "open", Room: "h2k9x4mb",
		Status: &Status{Kind: "waiting-pr", Icon: "⏳", Text: "Waiting — review and approve PR #420"}, Reason: ReasonNeedsYou, NeedsYou: true, WaitedBy: 2,
		Need:         &Need{Room: "h2k9x4mb", Kind: "merge", ID: "420", Label: "Review", Text: "Approve pull request #420"},
		PullRequests: []PullRequest{{Repository: "acme/platform", Number: 420, State: "open", URL: "https://github.com/acme/platform/pull/420"}},
		CostMicroUSD: 2310000}
	return View{Schema: Schema, ID: "k3f7a2qz", Title: "SSO for tenants", URL: "https://github.com/acme/platform/issues/412",
		Repository: "acme/platform", Issue: 412, State: "open", ObservedAt: &at, Progress: Progress{Done: 4, Total: 6},
		NeedsYou: 1, CostMicroUSD: &cost, Unserved: 1,
		Steps:  []Step{{Number: 1, State: StepNow, Members: []Member{oidc}, Restricted: 1}},
		Groups: []Group{{Repository: "acme/platform", Members: []Member{oidc}}}}
}

func TestViewReadsAsTheSpecsJSON(t *testing.T) {
	got, err := json.Marshal(example())
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != specExample {
		t.Fatalf("got\n%s\nwant\n%s", got, specExample)
	}
}

func TestCostIsOmittedOnlyWhenWithheld(t *testing.T) {
	zero := int64(0)
	for name, tc := range map[string]struct {
		cost *int64
		want bool
	}{
		"withheld":       {nil, false},
		"a known zero":   {&zero, true},
		"a known amount": {example().CostMicroUSD, true},
	} {
		t.Run(name, func(t *testing.T) {
			v := example()
			v.CostMicroUSD = tc.cost
			raw, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			var keys map[string]json.RawMessage
			if err := json.Unmarshal(raw, &keys); err != nil {
				t.Fatal(err)
			}
			if _, has := keys["costMicroUSD"]; has != tc.want {
				t.Fatalf("costMicroUSD present = %v, want %v", has, tc.want)
			}
		})
	}
}

func TestRowAndRefKeys(t *testing.T) {
	row, err := json.Marshal(Row{ID: "k3f7a2qz", Title: "SSO", URL: "https://github.com/acme/platform/issues/412",
		Repository: "acme/platform", Issue: 412, State: "open", Repositories: 2, Progress: Progress{Done: 1, Total: 3}, NeedsYou: 1, Open: 2})
	if err != nil {
		t.Fatal(err)
	}
	const wantRow = `{"id":"k3f7a2qz","title":"SSO","url":"https://github.com/acme/platform/issues/412","repository":"acme/platform","issue":412,"state":"open","repositories":2,"progress":{"done":1,"total":3},"needsYou":1,"open":2}`
	if string(row) != wantRow {
		t.Fatalf("row\n%s\nwant\n%s", row, wantRow)
	}
	ref, err := json.Marshal(Ref{ID: "k3f7a2qz", Title: "SSO"})
	if err != nil {
		t.Fatal(err)
	}
	if string(ref) != `{"id":"k3f7a2qz","title":"SSO"}` {
		t.Fatalf("ref %s", ref)
	}
}

func TestAuthorAndFollowingSerializeWhenSet(t *testing.T) {
	v := example()
	v.Following = true
	v.Groups[0].Members[0].Author = "alice"
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"following":true`) || !strings.Contains(string(raw), `"author":"alice"`) {
		t.Fatalf("expected following and author in view JSON: %s", raw)
	}
	row, err := json.Marshal(Row{ID: "k3f7a2qz", Title: "SSO", Following: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(row), `"following":true`) {
		t.Fatalf("expected following in row JSON: %s", row)
	}
}

// The CLI and the MCP relay import this package: it links the standard library and nothing else.
func TestImportsTheStandardLibraryOnly(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), e.Name(), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			path := strings.Trim(imp.Path.Value, `"`)
			if first, _, _ := strings.Cut(path, "/"); strings.Contains(first, ".") {
				t.Errorf("%s imports %s: projectwire is standard library only", e.Name(), path)
			}
		}
	}
}
