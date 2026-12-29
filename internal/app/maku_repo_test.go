// SPDX-License-Identifier: Apache-2.0

package app

import (
	"bytes"
	"cmp"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/install"
)

// ghReply is one canned answer of the GitHub API.
type ghReply struct {
	status int
	body   string
}

var (
	forbidden    = ghReply{403, `{"message":"Must have admin rights to Repository."}`}
	notProtected = ghReply{404, `{"message":"Branch not protected"}`}
	notFound     = ghReply{404, `{"message":"Not Found"}`}
)

// fakeGH stands in for the developer's gh: a reply per API path, the public repository
// acme/my-service on main with no required check and both Apps by default. Never the real API.
type fakeGH struct {
	repo, rules, protection, fence, newFence      ghReply
	checks, mise, agents, templates, templateBody ghReply // the readiness files: present unless set
	runs, statuses, statuses2                     ghReply // main's head: the check runs named ci (GitHub Actions' unless set), the statuses' two pages
	rulesets                                      ghReply // the repository's rulesets: none unless set
	calls                                         *[]string
}

func (f fakeGH) api(_ context.Context, path string) (int, []byte, error) {
	if f.calls != nil {
		*f.calls = append(*f.calls, path)
	}
	or := func(r, def ghReply) (int, []byte, error) {
		if r.status == 0 {
			r = def
		}
		return r.status, []byte(r.body), nil
	}
	switch path {
	case "repos/acme/my-service":
		return or(f.repo, ghReply{200, `{"default_branch":"main","private":false,"visibility":"public"}`})
	case "repos/acme/my-service/rules/branches/main":
		return or(f.rules, ghReply{200, `[]`})
	case "repos/acme/my-service/branches/main/protection/required_status_checks":
		return or(f.protection, notProtected)
	case "repos/acme/my-service/commits/main/check-runs?check_name=ci&per_page=100":
		return or(f.runs, ghReply{200, `{"check_runs":[{"name":"ci","app":{"slug":"github-actions"}}]}`})
	case "repos/acme/my-service/commits/main/check-runs?check_name=test+%28a%26b%29&per_page=100":
		return 200, []byte(`{"check_runs":[{"name":"test (a&b)","app":{"slug":"circleci-checks"}}]}`), nil
	case "repos/acme/my-service/commits/main/check-runs?per_page=100": // page one of every run: another App's ci only
		return circleRuns.status, []byte(circleRuns.body), nil
	case "repos/acme/my-service/commits/main/status?per_page=100&page=1":
		return or(f.statuses, ghReply{200, `{"statuses":[]}`})
	case "repos/acme/my-service/commits/main/status?per_page=100&page=2":
		return or(f.statuses2, ghReply{200, `{"statuses":[]}`})
	case "repos/acme/my-service/contents/.github/agent-factory.yaml?ref=main":
		return or(f.fence, ghReply{200, `{"encoding":"base64","content":"ZmFjdG9yeTogYWdlbnQtZmFjdG9yeQo="}`})
	case "repos/acme/my-service/contents/.github/maku.yaml?ref=main":
		return or(f.newFence, notFound)
	case "repos/acme/my-service/contents/.github/agent-checks.yaml?ref=main":
		return or(f.checks, ghReply{200, `{"type":"file"}`})
	case "repos/acme/my-service/contents/mise.toml?ref=main":
		return or(f.mise, ghReply{200, `{"type":"file"}`})
	case "repos/acme/my-service/contents/AGENTS.md?ref=main":
		return or(f.agents, ghReply{200, `{"type":"file"}`})
	case "repos/acme/my-service/contents/.github/ISSUE_TEMPLATE?ref=main":
		return or(f.templates, ghReply{200, `[{"name":"task.yaml","path":".github/ISSUE_TEMPLATE/task.yaml","type":"file"}]`})
	case "repos/acme/my-service/contents/.github/ISSUE_TEMPLATE/task.yaml?ref=main":
		return or(f.templateBody, ghReply{200, `{"encoding":"base64","content":"` + b64("name: Task\nbody:\n  - type: textarea\n    id: acceptance_check\n    attributes:\n      label: Acceptance check\n") + `"}`})
	case "user":
		return 200, []byte(`{"login":"alice"}`), nil
	case "apps/acme-factory":
		return 200, []byte(`{"id":123,"slug":"acme-factory","html_url":"https://github.com/apps/acme-factory"}`), nil
	case "apps/acme-merger":
		return 200, []byte(`{"id":125,"slug":"acme-merger","html_url":"https://github.com/apps/acme-merger"}`), nil
	case "repos/acme/my-service/rulesets":
		return or(f.rulesets, ghReply{200, `[]`})
	case "apps/acme-agents":
		return 200, []byte(`{"id":124,"slug":"acme-agents","html_url":"https://github.com/apps/acme-agents"}`), nil
	}
	return 404, []byte(`{"message":"Not Found"}`), nil
}

func runRepoAddOut(t *testing.T, gh fakeGH, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	r := Maku{Dir: t.TempDir(), Out: &out, Err: &out, GH: gh.api}
	err := r.Run(t.Context(), append([]string{"repo", "add", "--factory-app", "acme-factory", "--agents-app", "acme-agents"}, args...))
	return out.String(), err
}

func runRepoAdd(t *testing.T, gh fakeGH, args ...string) error {
	t.Helper()
	_, err := runRepoAddOut(t, gh, args...)
	return err
}

const requiredCI = `[{"type":"required_status_checks","parameters":{"required_status_checks":[{"context":"ci"},{"context":"maku/merge-gate","integration_id":123}]}}]`

// The checks are read from the branch's rulesets and its classic protection, maku/merge-gate left
// out (the factory posts it), and the files are RepoTree's, the two install links printed.
func TestRepoAddWritesTheRepositoryFromGitHub(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "out")
	out, err := runRepoAddOut(t, fakeGH{rules: ghReply{200, requiredCI},
		protection: ghReply{200, `{"contexts":["ci","lint"],"checks":[{"context":"lint"}]}`}}, "acme/my-service", "--out", dir)
	if err != nil {
		t.Fatal(err)
	}
	want, err := install.RepoTree(install.RepoInputs{Repository: "acme/my-service", Factory: "agent-factory", Namespace: "maku",
		Maintainers: []string{"alice"}, RequiredChecks: []string{"ci", "lint"}, LeakScanCheck: "ci", FactoryAppID: "123",
		FactoryLogin:      "acme-factory[bot]",
		FactoryInstallURL: "https://github.com/apps/acme-factory/installations/new",
		AgentsInstallURL:  "https://github.com/apps/acme-agents/installations/new"})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range want.Paths() {
		got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p)))
		if err != nil || !bytes.Equal(got, want[p]) {
			t.Errorf("%s: %v\n%s", p, err, got)
		}
	}
	for _, s := range []string{"https://github.com/apps/acme-factory/installations/new", "https://github.com/apps/acme-agents/installations/new", "Nothing was applied"} {
		if !strings.Contains(out, s) {
			t.Errorf("the output lacks %q:\n%s", s, out)
		}
	}
}

// Review Focus 5: a protection the caller cannot read never becomes an empty requiredChecks.
func TestRepoAddUnreadableChecksFails(t *testing.T) {
	for name, gh := range map[string]fakeGH{
		"403 on the classic protection":          {protection: forbidden},
		"404 that is not 'Branch not protected'": {protection: notFound},
		"rules unreadable":                       {rules: forbidden, protection: ghReply{200, `{"contexts":["ci"]}`}},
	} {
		dir := t.TempDir()
		err := runRepoAdd(t, gh, "acme/my-service", "--out", dir)
		if err == nil || !strings.Contains(err.Error(), "cannot read the required checks of acme/my-service: pass --check") {
			t.Errorf("%s: got %v", name, err)
		}
		if entries, _ := os.ReadDir(dir); len(entries) > 0 {
			t.Errorf("%s: wrote %d files", name, len(entries))
		}
	}
}

// circleRuns and circleStatus are ci posted by CircleCI, as a check run and as a commit status.
var (
	circleRuns   = ghReply{200, `{"check_runs":[{"name":"ci","app":{"slug":"circleci-checks"}}]}`}
	bothRuns     = ghReply{200, `{"check_runs":[{"name":"ci","app":{"slug":"circleci-checks"}},{"name":"ci","app":{"slug":"github-actions"}}]}`}
	circleStatus = ghReply{200, `{"statuses":[{"context":"ci"}]}`}
	fullPage     = ghReply{200, `{"statuses":[` + strings.Repeat(`{"context":"other"},`, 99) + `{"context":"other"}]}`}
	noRuns       = ghReply{200, `{"check_runs":[]}`}
)

// checkFlags is one --check for each of names, separated by commas.
func checkFlags(names string) (args []string) {
	for _, n := range strings.Split(names, ",") {
		args = append(args, "--check", n)
	}
	return args
}

// Maku merges into main only, on checks GitHub Actions posted: repo add refuses by name what main's
// head proves, before it writes a file. A check nothing on main's head shows is not refused: it may
// run on pull requests only.
func TestRepoAddRefusesWhatMakuCannotMerge(t *testing.T) {
	const branch = "acme/my-service: its default branch is master: Maku merges into main only"
	const foreign = "acme/my-service: ci is not posted by GitHub Actions: Maku merges on GitHub Actions checks only"
	const status = "acme/my-service: on main's head, `ci` is a commit status: Maku merges on GitHub Actions checks only"
	for name, c := range map[string]struct {
		gh    fakeGH
		check string // ci unless set
		want  string // "" accepts
	}{
		"a master branch":              {gh: fakeGH{repo: ghReply{200, `{"default_branch":"master","visibility":"public"}`}}, want: branch},
		"a check run of another App":   {gh: fakeGH{runs: circleRuns}, want: foreign},
		"another App and a status":     {gh: fakeGH{runs: circleRuns, statuses: circleStatus}, want: foreign},
		"a commit status":              {gh: fakeGH{runs: noRuns, statuses: circleStatus}, want: status},
		"a status on page two":         {gh: fakeGH{runs: noRuns, statuses: fullPage, statuses2: circleStatus}, want: status},
		"a name to escape":             {check: "test (a&b)", want: "test (a&b) is not posted by GitHub Actions"},
		"GitHub Actions":               {},
		"both post the same name":      {gh: fakeGH{runs: bothRuns, statuses: circleStatus}},
		"a check main's head lacks":    {gh: fakeGH{runs: noRuns}},
		"main's checks are unreadable": {gh: fakeGH{runs: forbidden}},
		"a refusal, then an unread check": {check: "test (a&b),ci", gh: fakeGH{runs: forbidden},
			want: "test (a&b) is not posted by GitHub Actions: Maku merges on GitHub Actions checks only (not read: GET repos/acme/my-service/commits/main/check-runs?check_name=ci&per_page=100: HTTP 403"},
		"an unread check, then a refusal": {check: "ci,test (a&b)", gh: fakeGH{runs: forbidden}, want: "test (a&b) is not posted by GitHub Actions"},
		"a refusal, then unread statuses": {check: "test (a&b),ci", gh: fakeGH{runs: noRuns, statuses: forbidden},
			want: "Maku merges on GitHub Actions checks only (not read: GET repos/acme/my-service/commits/main/status?per_page=100&page=1: HTTP 403"},
	} {
		dir := t.TempDir()
		err := runRepoAdd(t, c.gh, append([]string{"acme/my-service", "--out", dir}, checkFlags(cmp.Or(c.check, "ci"))...)...)
		if c.want == "" {
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", name, err, c.want)
		}
		if entries, _ := os.ReadDir(dir); len(entries) > 0 {
			t.Errorf("%s: wrote %d files", name, len(entries))
		}
	}
}

func TestRepoAddNoRequiredChecksFails(t *testing.T) { // readable, and empty
	err := runRepoAdd(t, fakeGH{}, "acme/my-service", "--out", t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "no required check: the factory merges on one") {
		t.Fatalf("got %v", err)
	}
}

// --check names the checks: the protection is not read, so a caller without admin rights onboards.
func TestRepoAddCheckFlagSkipsTheRead(t *testing.T) {
	var calls []string
	dir := filepath.Join(t.TempDir(), "out")
	if err := runRepoAdd(t, fakeGH{protection: forbidden, rules: forbidden, calls: &calls}, "acme/my-service", "--out", dir,
		"--check", "build", "--check", "gitleaks", "--leak-scan-check", "gitleaks", "--maintainer", "bob"); err != nil {
		t.Fatal(err)
	}
	for _, c := range calls {
		if strings.Contains(c, "protection") || strings.Contains(c, "rules/") || c == "user" {
			t.Errorf("read %s", c)
		}
	}
	got, _ := os.ReadFile(filepath.Join(dir, "factory", "repository-my-service.yaml"))
	for _, s := range []string{"requiredChecks: [build, gitleaks]", "leakScanCheck: gitleaks", "maintainers: [bob]"} {
		if !bytes.Contains(got, []byte(s)) {
			t.Errorf("lacks %q:\n%s", s, got)
		}
	}
}

func TestRepoAddPrivateRepository(t *testing.T) {
	private := fakeGH{repo: ghReply{200, `{"default_branch":"main","private":true,"visibility":"private"}`}, rules: ghReply{200, requiredCI}}
	err := runRepoAdd(t, private, "acme/my-service", "--out", t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "--acknowledge-private-code") {
		t.Fatalf("got %v", err)
	}
	dir := filepath.Join(t.TempDir(), "out")
	if err := runRepoAdd(t, private, "acme/my-service", "--out", dir, "--acknowledge-private-code"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "factory", "repository-my-service.yaml")); !bytes.Contains(got, []byte("privateCode: {acknowledged: true}")) {
		t.Fatalf("%s", got)
	}
}

// By default the Repository is short: the Factory's spec.mergeDefaults, which maku install --print
// writes, carries the shared merge settings (Q15). --merge-defaults=false writes them for a Factory
// that has none, mergerLogin from the factory App's slug.
func TestRepoAddMergeDefaults(t *testing.T) {
	for flag, want := range map[string]bool{"": false, "--merge-defaults=false": true} {
		dir := filepath.Join(t.TempDir(), "out")
		args := []string{"acme/my-service", "--out", dir}
		if flag != "" {
			args = append(args, flag)
		}
		if err := runRepoAdd(t, fakeGH{rules: ghReply{200, requiredCI}}, args...); err != nil {
			t.Fatal(err)
		}
		got, _ := os.ReadFile(filepath.Join(dir, "factory", "repository-my-service.yaml"))
		if has := bytes.Contains(got, []byte("mergerLogin: acme-factory[bot]")); has != want {
			t.Errorf("%q: mergerLogin written %v:\n%s", flag, has, got)
		}
	}
}

func TestRepoAddRefusesAnExistingDirWithoutForce(t *testing.T) { // as maku install --print does
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "keep"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	gh := fakeGH{rules: ghReply{200, requiredCI}}
	if err := runRepoAdd(t, gh, "acme/my-service", "--out", dir); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("got %v", err)
	}
	if err := runRepoAdd(t, gh, "acme/my-service", "--out", dir, "--force"); err != nil {
		t.Fatal(err)
	}
}

func TestRepoAddUsage(t *testing.T) {
	for name, args := range map[string][]string{
		"no repository":  {"--out", "x"},
		"no --out":       {"acme/my-service"},
		"not owner/name": {"my-service", "--out", "x"},
	} {
		if err := runRepoAdd(t, fakeGH{}, args...); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	var out bytes.Buffer
	if err := (Maku{Dir: t.TempDir(), Out: &out, Err: &out, GH: fakeGH{}.api}).Run(t.Context(), []string{"repo", "add", "acme/my-service", "--out", "x"}); err == nil ||
		!strings.Contains(err.Error(), "--factory-app") {
		t.Errorf("without the Apps: %v", err)
	}
}

// maku#616: a private App answers GET apps/<slug> with 404, as a missing one does. Without
// --factory-app-id the error names the flag; with it nothing is looked up and the files match.
func TestRepoAddPrivateApps(t *testing.T) {
	gh := fakeGH{rules: ghReply{200, requiredCI}}
	private := func(ctx context.Context, path string) (int, []byte, error) {
		if strings.HasPrefix(path, "apps/") {
			return 404, []byte(`{"message":"Not Found"}`), nil
		}
		return gh.api(ctx, path)
	}
	run := func(args ...string) (string, error) {
		var out bytes.Buffer
		r := Maku{Dir: t.TempDir(), Out: &out, Err: &out, GH: private}
		err := r.Run(t.Context(), append([]string{"repo", "add", "--factory-app", "acme-factory", "--agents-app", "acme-agents"}, args...))
		return out.String(), err
	}
	if _, err := run("acme/my-service", "--out", filepath.Join(t.TempDir(), "o")); err == nil ||
		!strings.Contains(err.Error(), "pass --factory-app-id ID") {
		t.Fatalf("without the ID: got %v", err)
	}
	if _, err := run("acme/my-service", "--out", filepath.Join(t.TempDir(), "o"), "--factory-app-id", "-1"); err == nil {
		t.Fatal("a negative ID was accepted")
	}
	dir := filepath.Join(t.TempDir(), "out")
	out, err := run("acme/my-service", "--out", dir, "--factory-app-id", "123")
	if err != nil {
		t.Fatal(err)
	}
	want, err := install.RepoTree(install.RepoInputs{Repository: "acme/my-service", Factory: "agent-factory", Namespace: "maku",
		Maintainers: []string{"alice"}, RequiredChecks: []string{"ci"}, LeakScanCheck: "ci", FactoryAppID: "123",
		FactoryLogin:      "acme-factory[bot]",
		FactoryInstallURL: "https://github.com/apps/acme-factory/installations/new",
		AgentsInstallURL:  "https://github.com/apps/acme-agents/installations/new"})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range want.Paths() {
		if got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p))); err != nil || !bytes.Equal(got, want[p]) {
			t.Errorf("%s: %v\n%s", p, err, got)
		}
	}
	if !strings.Contains(out, "https://github.com/apps/acme-agents/installations/new") {
		t.Errorf("the output lacks the agents install link:\n%s", out)
	}
}

// #939: --merger-app names the third App of an install that keeps the merger apart: its install link is
// printed, and the ruleset trusts its id. Private Apps are not looked up, so its id is then asked for.
func TestRepoAddMergerApp(t *testing.T) {
	gh := fakeGH{rules: ghReply{200, requiredCI}}
	const link = "https://github.com/apps/acme-merger/installations/new"
	for name, c := range map[string]struct {
		args []string
		id   string // the ruleset's App id; "" when refused
		says string
	}{
		"looked up":                    {[]string{"--merger-app", "acme-merger"}, "125", link},
		"private Apps, by id":          {[]string{"--merger-app", "acme-merger", "--factory-app-id", "123", "--merger-app-id", "900"}, "900", link},
		"private Apps without its id":  {[]string{"--merger-app", "acme-merger", "--factory-app-id", "123"}, "", "--merger-app-id"},
		"an id without the App's slug": {[]string{"--merger-app-id", "900"}, "", "--merger-app SLUG"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "out")
			out, err := runRepoAddOut(t, gh, append([]string{"acme/my-service", "--out", dir}, c.args...)...)
			if c.id == "" {
				if err == nil || !strings.Contains(err.Error(), c.says) {
					t.Fatalf("got %v, want a refusal naming %q", err, c.says)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out, c.says) || !strings.Contains(out, "Install the three Apps") {
				t.Errorf("the output:\n%s", out)
			}
			rs, _ := os.ReadFile(filepath.Join(dir, "github", "ruleset-merge-gate.json"))
			if !bytes.Contains(rs, []byte(`"integration_id": `+c.id)) {
				t.Errorf("the ruleset does not trust %s:\n%s", c.id, rs)
			}
		})
	}
}
