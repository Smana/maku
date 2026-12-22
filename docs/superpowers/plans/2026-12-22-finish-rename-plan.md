# Finish the rename: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Someone who installs Maku installs the chart `maku` and commits `.github/maku.yaml`. Every running install and every onboarded repository keeps working under the old names until v0.80, and at no commit can an agent's pull request change who owns a repository or what merges alone.

**Architecture:** One leaf package, `internal/factory/repopath`, holds the two names of the file and of the directory. Guards ask it "is this one of them?", readers ask it "which one does this repository use?", and a file under both names is refused. Guards land first, readers second, writers third. The charts move by `git mv`: the broker chart becomes `maku-core`, which the umbrella depends on with `alias: maku`, and one release later the umbrella takes the name `maku`. A small script publishes each former name from the same chart.

**Tech Stack:** Go 1.27 (stdlib `testing`, controller-runtime's fake client, `golang.org/x/mod/semver`), Helm 4.3.0 charts, bash with `yq`, TypeScript with vitest, GitHub Actions.

**Spec:** [`docs/superpowers/specs/2026-12-22-finish-rename-design.md`](../specs/2026-12-22-finish-rename-design.md). Decisions N1 to N5 are fixed there; this plan cites them by number. Reader pages never cite them.

**Depends on:** the [positioning plan](2026-12-22-positioning-and-compare-plan.md) lands first. It rewrites the README's first screen and renames `concepts/alternatives.md` to `design-choices.md`. Find every README and website passage by its text. The other plans of 2026-12-22 name `charts/agent-factory/` and `.github/agent-factory.yaml`: whichever of them runs after PR 3 or PR 5 uses the new paths, and the completeness greps of Tasks 12, 14 and 18 catch what lands in between.

## Global Constraints

- TDD: the failing test first, then the least code that passes it. `go test` always with `-race -count=1`.
- stdlib `testing` only: no testify, gomock or mockery; table-driven `t.Run` with behaviour names; a value is asserted on, never put in a golden file.
- **Order is a security property.** PR 1 merges before PR 2, and is in the same release or an earlier one. Never merge a reader of the new name before its guard.
- **Line numbers are as of `0249a9b3`.** Find a passage by its text. A diff here that no longer applies with `git apply` is applied by hand, hunk by hunk.
- Identities do not move: Deployment, ServiceAccount, lease, Secret, metric and label names, the default Helm release name `agent-factory`, `app.kubernetes.io/part-of: agent-factory`, the labels `factory/*`, the comments `/factory`, and `.github/agent-checks.yaml`.
- `internal/factory/repopath` imports the standard library only: `maku-slack` links it through `internal/chat/slack`, and `hack/slackdeps.sh` refuses `k8s.io` there.
- Reader pages pass `task docs`: no design ids (`D1`, `R1`, `N3`, "Release N"), no cluster names (`aws-0`, `gcp-0`), no status words, links between pages as `{{< relref "/docs/….md#anchor" >}}`, at most 1,500 words for a how-to or a tutorial.
- `task check` exits 0 before each PR (Docker running for the store tests). Lint through `task lint`, never a bare `golangci-lint run`.
- One branch and one PR per section below. PR title and body in English; Conventional Commits; **no `Co-Authored-By` trailer and no "Generated with" line**.
- Never run a command with `HOME=...` or `env -i`.

## The pull requests

| PR | Branch | What ships | Release |
|---|---|---|---|
| 1 | `fix/protect-both-policy-files` | Both names are guarded. Nothing reads the new one | Any; at the latest PR 2's |
| 2 | `feat/read-either-policy-file` | Either name is read; both at once is refused | N, or earlier |
| 3 | `feat/maku-repo-migrate` | `maku repo add` writes the new name, `maku repo migrate` moves a repository | N, with or after PR 2 |
| 4 | `feat/maku-core-chart` | `maku-core` published; `maku` is still the broker chart, now its alias | N |
| 5 | `feat/umbrella-takes-maku` | `maku` is the whole product; `agent-factory` and `agent-factory-crds` are aliases | N+1: v0.70.0, or the next minor |
| 6 | `docs/rename-words` | The last words, and the gate that refuses the old names | N+1, with PR 5 |

```mermaid
flowchart LR
  p1["PR 1<br/>guard both names"] --> p2["PR 2<br/>read either"] --> p3["PR 3<br/>write and move"] --> p4["PR 4<br/>publish maku-core"]
  p4 --> n(["Release N"]) --> pin["Owner: the platform<br/>pins maku-core"] --> p5["PR 5<br/>maku is the product"]
  mark["Owner: trademark check"] --> p5 --> p6["PR 6<br/>words and gate"] --> n1(["Release N+1<br/>v0.70.0"]) --> n2(["v0.80<br/>old names stop"])
```

**Two gates belong to the owner:** the platform's pin has moved to `maku-core` (Owner task B), and the trademark check is done (Owner task D). PR 5 does not merge before both.

## Verified before planning (read at `0249a9b3`)

### Who reads or guards the file and the directory

| Place | What it does with the path | Moves in |
|---|---|---|
| `internal/factory/fence/fence.go:27` | `Path`, the constant | PR 2 deletes it |
| `internal/factory/forge/github.go:1935-1958` | `FenceFile` spells the path (`:1937`), reads the default branch | PR 2 |
| `internal/factory/forge/capabilities.go:60`, `:108-160` | the approved capabilities: the file at the head, then its history along `fence.Path` | PR 2 |
| `internal/factory/evidence/service.go:40`, `:526`, `:723`, `:731`, `:872-874` | `PolicyPath`, the head read, the proposals, the edit link | PR 2 |
| `internal/factory/promote/promote.go:370-422`, `:503`, `:524-535`; `recognize.go:409-411`, `:455-469` | the promotion's commit, body and recognition | PR 2 |
| `internal/factory/policyview/preview.go:90-91`, `timeline.go:115` | the proposal and the history link | PR 2 |
| `internal/factory/coordination/checks.go:102` | the fresh ownership read of a coordination plan | PR 2 |
| `internal/factory/repofiles/repofiles.go:34`, `:89`, `:99`, `:205-380`, `:456-466`; `tracker.go` | lint, diff, the last valid blob | PR 2 |
| `internal/factory/reconciler/configcheck.go:170-290` | the `maku/config` check of a pull request | PR 2 |
| `internal/factory/steering/steering.go:26`; `internal/factory/upkeep/prompt.go:23`, `:172`; `internal/factory/reconciler/scope.go:33-75`, `:138-180`; `internal/factory/codify/codify.go:60-116` | the notes and prompts | PR 2 |
| `internal/factory/reconciler/skillrequest.go:181` | a skill-writing run's brief: what to read first | PR 2 |
| `internal/factory/api/routines.go:600-612`, `:1520`; `internal/chat/slack/upkeep.go:145` | links to a prompt | PR 2 |
| `internal/app/factory.go:505-560`, `factory_status.go:140`, `factory_repos.go:334-340`; `internal/app/maku_repo_check.go:149-190`; `maku_repo_lint.go:120-125` | wiring, status, the CLI's checks | PR 2 |
| `internal/factory/reconciler/arm.go:391-409`, `:905`; `select.go:98-133`; `merge.go:1684-1693` | the merge gate, for auto-merge, approved heads and reverts | PR 1 |
| `internal/factory/config/config.go:2848-2858`; `internal/factory/reconciler/reuse.go:132-139` | approval reuse | PR 1 |
| `internal/factory/triage/size.go:123` | "small" never covers the file | PR 1 |
| `internal/factory/upkeep/prompt.go:143` | an upkeep prompt is protected | PR 1 |
| `internal/runctl/rules.go:46`, `:52` | the runs' own rules | PR 1 |
| `charts/agent-factory/templates/routines-catalog.yaml:12` | the routines' `protectedPaths` | PR 1 |
| `internal/hardening/paths.go:39`, `internal/factory/config/mergepolicy.go:181-192` | `.github/**` and `^\.github/`: the new names are covered already | Tests only |
| `internal/install/repo.go:98`, `:183-186`; `web/src/{policy-editor,settings,settings-api,routine-detail,routine-editor,reasons}.ts`; `hack/demo/up.sh:281`; `schemas/`, `hack/gen-schemas.go` | the writers and their words | PR 3 |
| `hack/e2e-stub/issues.go:281`, `:346`, `Dockerfile:18` | the test forge | Keeps the old name, see deviation 10 |

### What the merge gate does today

There is **no refusal specific to the file**. The gate holds steering notes and skills by path, and the ownership file only through a class's `protectedFiles`. A policy bound from a `MergePolicy` always starts with `^\.github/` (`internal/factory/config/mergepolicy.go:181-192`, applied at `internal/factory/mergepolicy/resolve.go:142`). A class written in `repositories[].classes`, with `allowedFiles` that match the file and no `protectedFiles`, has no such line; neither has an approved head under policy-bot. Proved by running Task 2's test on today's code: an agent's pull request that edits even today's `.github/agent-factory.yaml` arms. PR 1 closes that for both names.

### Who names the charts

| Place | Names |
|---|---|
| `.github/workflows/release.yaml:149-222`, `ci.yaml:325-342`, `:450-540`, `ghcr-cleanup.yaml:39` | publish, the values contract, pull-request charts, cleanup |
| `charts/agent-factory/Chart.yaml`, `templates/externalsecrets.yaml:55`, `:109`, `tests/render.sh:46-92`, `tests/schema.sh:79`, `tests/two-installs.sh:46`, `tests/identity.sh:347` | the dependency, two template conditions, five tests |
| `internal/install/secrets.go:118`, `:169`, `:237`, `:270`, `schema.go:26-49`, `gitops.go:46-183`, `write.go:49`; `internal/preflight/cluster.go:106` | the wizard's seams, its schemas, the GitOps files and README it writes, one message |
| `hack/values-contract.sh:177-204`, `hack/agentgateway-vendor.sh:27`, `hack/agentgateway.sha256`, `hack/gen-seams.go:19-21`, `hack/install-e2e/{lib,upgrade,gitops,flux,kind-calico}.sh`, `hack/e2e/multiplayer.sh`, `hack/quickstart/{up,check,e2e}.sh`, `hack/demo/up.sh:448-462`, `hack/ci-changes.sh:51-54` | scripts |
| `api/factory/v1alpha1/curlyquotes_test.go:21-23`, `api/v1alpha1/crd_test.go:133-148`, `internal/factory/{meter/recorded_test.go:16,resources/catalog_test.go:18,resources/routines_test.go:494}`, `internal/install/{repo,secrets,write}_test.go`, `charts/maku/tests/admission/*_test.go` | Go tests that open a chart's file |
| `taskfile.yaml:71-320`, `.gitignore:19-20`, `mise.toml:16`, `CONTRIBUTING.md:75-77` | tasks, ignored builds, comments, the release table |

### Helm, proved by running Helm 4.3.0 in a scratch copy

| Question | Answer |
|---|---|
| Does `alias: maku` on the dependency `maku-core` keep the values key, `.Chart.Name` and the paths? | Yes. `.Chart.Name` is `maku`, `.Template.BasePath` is `<umbrella>/charts/maku/templates`. `--show-only charts/maku/templates/broker-service.yaml` works; `charts/maku-core/…` answers `could not find template`. |
| What does PR 4 change in a render? | Nothing. The demo render is byte-identical, `# Source:` lines included: the goldens do not move. |
| Does an umbrella named `maku` with a subchart aliased `maku` render? | Yes. The demo (3,477 lines) and the production-like values (15,611 lines) render the same objects. |
| What does PR 5 change in a render? | Comment lines only: 101 of the demo's, 143 of the production one's, all of this shape: |

```diff
-# Source: agent-factory/charts/maku/templates/agents-namespace.yaml
+# Source: maku/charts/maku/templates/agents-namespace.yaml
-# Source: agent-factory/charts/maku-gateway/templates/…
+# Source: maku/charts/maku-gateway/templates/…
```

| Question | Answer |
|---|---|
| Is the alias `agent-factory` the same product? | Its demo render differs from today's by 0 lines, `# Source:` included. `agent-factory-crds`: 7,750 lines, 0 differ. `maku` made from `maku-core`: 1,180 lines, 0 differ. |
| Can the new `maku` refuse the old one's values? | Yes, in two places. `additionalProperties: false` (`charts/agent-factory/values.schema.json`) already refuses `broker`, but with a message that says nothing. An `enum` whose one value is the message puts the words in Helm's schema error; `afumbrella.gate` repeats them for `--skip-schema-validation`. `profile` is refused the same way today (`values.schema.json:83`, `_helpers.tpl:33`). |
| Do rendered objects carry the chart's name or version? | None of our own charts' objects has a `helm.sh/chart` label, so nothing in the cluster changes with the name. |

## Spec deviations

1. **The merge gate's refusal is new** (N3 says "the merge gate's refusal of an agent pull request that changes them", as if it existed). See above: PR 1 adds one that no class, approval or policy-bot verdict overrides. "Refused" means held for a person with the reason `gate_path`: the pull request stays open, and only a person can merge it.
2. **The guard's message arrives inside Helm's schema error** (N1 says the chart "fails to render with"). Helm validates the schema before any template runs, so the message is in the schema's `enum`, and in the template gate for whoever skips the schema.
3. **A file under both names disowns at once.** Today an invalid file keeps the last valid owner (`fence.go:195-215`). The spec says "as if neither existed", so both names skip that fallback. A steering note or a prompt under both names keeps its last valid content, as an unreadable one does today, and the status names both paths: those two are not read at one commit, so a move could otherwise stop a run for one read.
4. **The path is resolved per file, not per repository.** A repository with `.github/maku.yaml` and notes still under `.github/agent-factory/steering/` works; `repo migrate` finishes the move.
5. **"Aliases are the same bytes" holds for the rendered objects, not the packages.** `Chart.yaml`'s `name` and one line of `NOTES.txt` differ.
6. **`charts/maku` becomes `charts/maku-core` one release early**, in PR 4, with `maku` published as its alias. The other way round, release N would publish a chart that exists in no directory.
7. **`Rendered objects differ only in chart labels and version` is stricter in fact:** they differ in nothing but `# Source:` comments (table above).
8. **`maku repo check` suggests the move on a `PASS` line.** A `WARN` makes the command exit 1 (`maku_repo_check.go:49-75`), and an old name is not a fault.
9. **`maku repo migrate` also reports what stops protecting.** `CODEOWNERS` and `.policy.yml` lines that name the old paths do not follow a `git mv`; the command lists them in the pull request and never edits them.
10. **`hack/e2e-stub` keeps the old file name.** `hack/install-e2e/upgrade.sh` runs the newest published release against this checkout's stub, and that release reads the old name only until PR 2 has shipped.
11. **The wizard names the charts by version.** `maku install --print` accepts an older `version` (`questions.go:178`). For one before v0.70.0, `oci://…/charts/maku` is the broker alone and would take these values without a word, so the tree says `agent-factory` for those.
12. **The editor schema keeps its old address.** `https://maku.build/schemas/v1alpha1/agent-factory.schema.json` is in people's files (`website/content/docs/reference/config.md:100-106`); it stays as a generated copy of `maku.schema.json`.
13. **Two links point at `.github`,** the timeline's "policy file" and Slack's "tune prompt": a comment or a webhook does not say which name the file had.

---

# PR 1: protect both paths

Branch `fix/protect-both-policy-files`. Nothing reads `.github/maku.yaml` after this PR; an agent simply cannot put one there.

## Task 1: the two names in one leaf package

**Files:**
- Create: `internal/factory/repopath/repopath.go`
- Test: `internal/factory/repopath/repopath_test.go`

**Interfaces:**
- Produces: `File`, `OldFile`, `Dir`, `OldDir` (constants); `ErrBoth`; `IsFile(p string) bool`; `Under(p, sub string) bool`; `Current(p string) string`; `Old(p string) string`; `Read[T any](p string, read func(string) (T, bool, error)) (used string, v T, found bool, err error)`; `Both(p string) error`. Every later task uses these names.

- [ ] **Step 1: Write the failing test**

`internal/factory/repopath/repopath_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package repopath

import (
	"errors"
	"strings"
	"testing"
)

func TestTheTwoNames(t *testing.T) {
	for _, c := range []struct {
		p, current, old string
		file, steering  bool
	}{
		{p: ".github/maku.yaml", current: ".github/maku.yaml", old: ".github/agent-factory.yaml", file: true},
		{p: ".github/agent-factory.yaml", current: ".github/maku.yaml", old: ".github/agent-factory.yaml", file: true},
		{p: ".github/maku/steering/docs.md", current: ".github/maku/steering/docs.md", old: ".github/agent-factory/steering/docs.md", steering: true},
		{p: ".github/agent-factory/steering/docs.md", current: ".github/maku/steering/docs.md", old: ".github/agent-factory/steering/docs.md", steering: true},
		{p: ".github/agent-factory/upkeep/x.md", current: ".github/maku/upkeep/x.md", old: ".github/agent-factory/upkeep/x.md"},
		{p: ".github/maku/steering", current: ".github/maku/steering", old: ".github/agent-factory/steering", steering: true},
		{p: ".github/agent-checks.yaml", current: ".github/agent-checks.yaml"},
		{p: ".github/maku.yaml/x", current: ".github/maku.yaml/x", file: true},
		{p: ".github/maku.yml", current: ".github/maku.yml"},
		{p: "docs/.github/maku.yaml", current: "docs/.github/maku.yaml"},
		{p: ".github/maku-notes/steering/docs.md", current: ".github/maku-notes/steering/docs.md"},
	} {
		if got := Current(c.p); got != c.current {
			t.Errorf("Current(%s) = %s, want %s", c.p, got, c.current)
		}
		if got := Old(c.p); got != c.old {
			t.Errorf("Old(%s) = %q, want %q", c.p, got, c.old)
		}
		if got := IsFile(c.p); got != c.file {
			t.Errorf("IsFile(%s) = %v", c.p, got)
		}
		if got := Under(c.p, "steering/"); got != c.steering {
			t.Errorf("Under(%s, steering/) = %v", c.p, got)
		}
	}
	for _, p := range []string{".github/maku", ".github/agent-factory", ".github/maku/x", ".github/agent-factory/x"} {
		if !Under(p, "") {
			t.Errorf("Under(%s, \"\") = false", p)
		}
	}
	if Under(File, "") || Under(OldFile, "") {
		t.Error("the ownership file is not under the directory")
	}
}

func TestReadUsesTheOneNamePresent(t *testing.T) {
	boom := errors.New("boom")
	for name, c := range map[string]struct {
		files map[string]string // "!" fails the read
		ask   string
		used  string
		text  string
		found bool
		err   error
	}{
		"only the new name":        {files: map[string]string{File: "new"}, ask: File, used: File, text: "new", found: true},
		"only the old name":        {files: map[string]string{OldFile: "old"}, ask: File, used: OldFile, text: "old", found: true},
		"asked by the old name":    {files: map[string]string{File: "new"}, ask: OldFile, used: File, text: "new", found: true},
		"neither":                  {ask: File, used: File},
		"both, even when equal":    {files: map[string]string{File: "x", OldFile: "x"}, ask: File, used: File, err: ErrBoth},
		"the old read fails":       {files: map[string]string{OldFile: "!", File: "new"}, ask: File, used: OldFile, err: boom},
		"the new read fails":       {files: map[string]string{OldFile: "old", File: "!"}, ask: File, used: File, err: boom},
		"a path with one name":     {files: map[string]string{"AGENTS.md": "a"}, ask: "AGENTS.md", used: "AGENTS.md", text: "a", found: true},
		"a note, by its directory": {files: map[string]string{OldDir + "steering/docs.md": "n"}, ask: Dir + "steering/docs.md", used: OldDir + "steering/docs.md", text: "n", found: true},
	} {
		t.Run(name, func(t *testing.T) {
			used, text, found, err := Read(c.ask, func(p string) (string, bool, error) {
				s, ok := c.files[p]
				if s == "!" {
					return "", false, boom
				}
				return s, ok, nil
			})
			if used != c.used || text != c.text || found != c.found || !errors.Is(err, c.err) {
				t.Fatalf("Read = %q %q %v %v", used, text, found, err)
			}
			if c.err == ErrBoth && (!strings.Contains(err.Error(), File) || !strings.Contains(err.Error(), OldFile)) { //nolint:errorlint // the table's own sentinel
				t.Fatalf("the reason does not name both files: %v", err)
			}
		})
	}
}

// A move that lands between Read's two reads reads as both, never as neither: neither disowns a
// repository or drops a note, both falls back.
func TestReadNeverTakesAMoveForNeither(t *testing.T) {
	files := map[string]string{OldFile: "x"}
	_, _, _, err := Read(File, func(p string) (string, bool, error) {
		s, ok := files[p]
		files = map[string]string{File: "x"} // the move merges right after the first read
		return s, ok, nil
	})
	if !errors.Is(err, ErrBoth) {
		t.Fatalf("err = %v, want ErrBoth", err)
	}
}
```

- [ ] **Step 2: Run it**

Run: `go test -race -count=1 ./internal/factory/repopath/`
Expected: the build fails, `undefined: File` first.

- [ ] **Step 3: Write the package**

`internal/factory/repopath/repopath.go`:

```go
// SPDX-License-Identifier: Apache-2.0

// Package repopath names the files Maku reads from a repository it serves, under the names they
// have now (.github/maku.yaml, .github/maku/) and the names they had before the rename
// (.github/agent-factory.yaml, .github/agent-factory/), which are read until v0.80. Every reader
// goes through Read, so one rule says which name a repository uses; every guard goes through
// IsFile and Under, so both names are protected alike. It imports the standard library alone:
// maku-slack links it.
package repopath

import (
	"errors"
	"fmt"
	"strings"
)

// The ownership file and the directory of steering notes and upkeep prompts, now and before.
const (
	File    = ".github/maku.yaml"
	OldFile = ".github/agent-factory.yaml"
	Dir     = ".github/maku/"
	OldDir  = ".github/agent-factory/"
)

// ErrBoth is a file present under both names. It is refused as if neither existed: with a
// precedence rule, adding a second file would change who owns a repository or which policy is live
// without touching the file a reviewer knows.
var ErrBoth = errors.New("the same file under two names")

// IsFile reports whether p is the ownership file, under either name, or lies in a directory put in
// its place.
func IsFile(p string) bool {
	return p == File || p == OldFile || strings.HasPrefix(p, File+"/") || strings.HasPrefix(p, OldFile+"/")
}

// Under reports whether p lies in sub ("steering/", "upkeep/", or "" for the whole directory) of
// Maku's directory under either name, or is that directory itself (a symlink or a file put in its
// place).
func Under(p, sub string) bool {
	for _, d := range [...]string{Dir + sub, OldDir + sub} {
		if p == strings.TrimSuffix(d, "/") || strings.HasPrefix(p, d) {
			return true
		}
	}
	return false
}

// Current is p under its current name: a path under an old name moves, any other is p.
func Current(p string) string {
	if p == OldFile {
		return File
	}
	if rest, ok := strings.CutPrefix(p, OldDir); ok {
		return Dir + rest
	}
	return p
}

// Old is p under its old name, "" for a path that never had one.
func Old(p string) string {
	p = Current(p)
	if p == File {
		return OldFile
	}
	if rest, ok := strings.CutPrefix(p, Dir); ok {
		return OldDir + rest
	}
	return ""
}

// Read reads one of Maku's files through read, under the one name the repository uses: used is
// that name, or the current one when the file is under neither. p may be either name. Under both,
// the error is ErrBoth, naming both paths, and found is false.
//
// The old name is read first, so a move that lands between the two reads is seen as both, which a
// caller retries or falls back from, and never as neither. A caller whose answer must not flicker
// at all reads both names at one commit.
func Read[T any](p string, read func(path string) (T, bool, error)) (used string, v T, found bool, err error) {
	var zero T
	cur, old := Current(p), Old(p)
	if old == "" {
		v, found, err = read(cur)
		return cur, v, found, err
	}
	ov, oldFound, err := read(old)
	if err != nil {
		return old, zero, false, err
	}
	v, found, err = read(cur)
	switch {
	case err != nil:
		return cur, zero, false, err
	case found && oldFound:
		return cur, zero, false, Both(cur)
	case oldFound:
		return old, ov, true, nil
	}
	return cur, v, found, nil
}

// Both is ErrBoth for the file p, in the words a reader is shown.
func Both(p string) error {
	return fmt.Errorf("%s and %s: %w, so neither is read: keep one", Current(p), Old(p), ErrBoth)
}
```

- [ ] **Step 4: Run it again**

Run: `go test -race -count=1 ./internal/factory/repopath/ && go list -f '{{join .Imports " "}}' ./internal/factory/repopath`
Expected: `ok`, then `errors fmt strings`.

- [ ] **Step 5: Commit**

```bash
git add internal/factory/repopath
git commit -m "feat(factory): name the policy file and its directory in one place"
```

## Task 2: the merge gate holds either name

**Files:**
- Create: `internal/factory/reconciler/policyfile_test.go`
- Modify: `internal/factory/reconciler/arm.go` (`decide`, `withGatePath`, `touchesSteering`), `select.go` (`decideAmong`), `merge.go` (`mergeGreenRevert`)

**Interfaces:**
- Consumes: `repopath.IsFile`, `repopath.Under`.
- Produces: `touchesPolicyFile(stats []forge.FileStat) bool`, `reasonGatePath = "gate_path"`. The reason already exists (`internal/factory/reasons/reasons.go:118`) and is documented in `reference/merge-policies.md`, `reference/narration.md` and `use/workflow/merging.md`.

- [ ] **Step 1: Write the failing test**

`internal/factory/reconciler/policyfile_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"testing"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/mergepolicy"
)

// The ownership file says which factory owns the repository and what may merge alone. No agent
// pull request that adds, changes, removes or moves it merges without a person, under either
// name, whatever the class allows and whether policy-bot is on: the name a repository does not
// use yet is the one an attacker would add.
func TestNoAgentPullRequestMergesThePolicyFile(t *testing.T) {
	const was, is = ".github/agent-factory.yaml", ".github/maku.yaml"
	open := config.Class{Live: true, AllowedFiles: []string{`.*`}, MaxPatchFiles: 9, MaxModifiedLines: 900}
	for name, stats := range map[string][]forge.FileStat{
		"edits the old name":         {{Path: was, Status: "modified", Additions: 1, Deletions: 1}},
		"edits the new name":         {{Path: is, Status: "modified", Additions: 1, Deletions: 1}},
		"adds the new name":          {{Path: is, Status: "added", Additions: 3}},
		"adds the old name":          {{Path: was, Status: "added", Additions: 3}},
		"puts a directory there":     {{Path: is + "/x", Status: "added", Additions: 1}},
		"moves old to new":           {{Path: is, Previous: was, Status: "renamed"}},
		"moves the file elsewhere":   {{Path: "docs/x.yaml", Previous: is, Status: "renamed"}},
		"removes the old name":       {{Path: was, Status: "removed", Deletions: 3}},
		"hides it among other files": {{Path: "docs/a.md", Status: "modified", Additions: 1}, {Path: is, Status: "added", Additions: 3}},
	} {
		for _, bot := range []bool{false, true} {
			for _, approved := range []bool{false, true} {
				in := approvedGateInputs()
				in.Cfg.Repositories[0].Merge.PolicyBot = &bot
				in.Cfg.Repositories[0].Classes["docs-links"] = open
				in.Stats = stats
				if !approved {
					in.PR.Reviews = nil
				}
				for how, d := range map[string]ArmDecision{
					"central": DecideArm(in),
					"bound":   decideUnder(in, gatePolicy{on: true, snap: snapshotOf(map[string]mergepolicy.Resolved{"docs-links": {Class: open}})}),
				} {
					if d.Verdict != "human" || d.Reason != "gate_path" {
						t.Errorf("%s, policy-bot %v, approved %v, %s: %s %s, want human gate_path", name, bot, approved, how, d.Verdict, d.Reason)
					}
				}
			}
		}
	}
}
```

- [ ] **Step 2: Run it**

Run: `go test -race -count=1 -run TestNoAgentPullRequestMergesThePolicyFile ./internal/factory/reconciler/`
Expected: FAIL. The unapproved rows arm (`arm …, want human gate_path`), for the old name too: today only `protectedFiles` holds it.

- [ ] **Step 3: Hold the head at every place that can arm**

`decide` and `decideAmong` come before every class's own rules. `withGatePath` is the last word, so an approval or policy-bot's success cannot pass it. `mergeGreenRevert` merges a revert by itself.

```diff
diff --git a/internal/factory/reconciler/arm.go b/internal/factory/reconciler/arm.go
--- a/internal/factory/reconciler/arm.go
+++ b/internal/factory/reconciler/arm.go
@@ -22,4 +22,4 @@ import (
 	"github.com/Smana/maku/internal/factory/grant"
+	"github.com/Smana/maku/internal/factory/repopath"
 	"github.com/Smana/maku/internal/factory/skillscan"
-	"github.com/Smana/maku/internal/factory/steering"
 	"github.com/Smana/maku/internal/factory/upkeep"
@@ -249,2 +249,5 @@ func decide(in ArmInputs, cfg *config.Config, rc *config.Repository, cl config.C
 	}
+	if in.DiffRead && touchesPolicyFile(in.Stats) {
+		return human(reasonGatePath, class) // no agent pull request changes who owns a repository or its policy
+	}
 	// No agent pull request changes a run skill (D22), whatever its class's policy: a skill
@@ -391,2 +394,5 @@ func judge(in ArmInputs, rc *config.Repository, name string, cl config.Class, ro
 func withGatePath(d ArmDecision, in ArmInputs, rc *config.Repository, extra []string) ArmDecision {
+	if d.Verdict == "arm" && in.DiffRead && touchesPolicyFile(in.Stats) { // under policy-bot too
+		return ArmDecision{Verdict: "human", Reason: reasonGatePath, Matched: "gate", Rows: d.Rows}
+	}
 	if d.Verdict == "arm" && d.Reason == "maintainer_approved" && in.DiffRead && touchesUpkeepPath(rc, in.Stats) {
@@ -407,3 +413,3 @@ func withGatePath(d ArmDecision, in ArmInputs, rc *config.Repository, extra []st
 	}
-	return ArmDecision{Verdict: "human", Reason: "gate_path", Matched: "gate", Rows: d.Rows}
+	return ArmDecision{Verdict: "human", Reason: reasonGatePath, Matched: "gate", Rows: d.Rows}
 }
@@ -902,7 +908,19 @@ func adoptEvidence(in ArmInputs, cl config.Class) string {
 
+// reasonGatePath hands a head to a person because a path in its diff is one no agent merges.
+const reasonGatePath = "gate_path"
+
+// touchesPolicyFile is true when a changed file, or the path it was renamed from, is the ownership
+// file under either of its names: it says which factory owns the repository and what may merge
+// alone. An added file counts: the name a repository does not use yet is a second policy.
+func touchesPolicyFile(stats []forge.FileStat) bool {
+	return slices.ContainsFunc(stats, func(f forge.FileStat) bool {
+		return repopath.IsFile(f.Path) || repopath.IsFile(f.Previous)
+	})
+}
+
 // touchesSteering is true when a changed file, or the path it was renamed from, is under the
-// steering notes' directory.
+// steering notes' directory, under either of its names, or replaces that directory.
 func touchesSteering(stats []forge.FileStat) bool {
 	return slices.ContainsFunc(stats, func(f forge.FileStat) bool {
-		return strings.HasPrefix(f.Path, steering.Dir) || strings.HasPrefix(f.Previous, steering.Dir)
+		return repopath.Under(f.Path, "steering/") || repopath.Under(f.Previous, "steering/")
 	})
diff --git a/internal/factory/reconciler/merge.go b/internal/factory/reconciler/merge.go
--- a/internal/factory/reconciler/merge.go
+++ b/internal/factory/reconciler/merge.go
@@ -1690,3 +1690,3 @@ func (r *Reconciler) mergeGreenRevert(ctx context.Context, cfg *config.Config, t
 		return false, err
-	case touchesSkills(diff.Files):
+	case touchesSkills(diff.Files), touchesPolicyFile(diff.Files):
 		return false, nil
diff --git a/internal/factory/reconciler/select.go b/internal/factory/reconciler/select.go
--- a/internal/factory/reconciler/select.go
+++ b/internal/factory/reconciler/select.go
@@ -124,2 +124,5 @@ func decideAmong(in ArmInputs, cfg *config.Config, rc *config.Repository, classe
 	rows.Evidence = "ok"
+	if in.DiffRead && touchesPolicyFile(in.Stats) {
+		return human(reasonGatePath) // no agent pull request changes who owns a repository or its policy
+	}
 	if in.DiffRead && cfg.SteeringOn() && touchesSteering(in.Stats) {
```

- [ ] **Step 4: Run the package**

Run: `go test -race -count=1 ./internal/factory/reconciler/` (about three minutes)
Expected: `ok`. `TestSteering…` rows still pass: `touchesSteering` only gained the second directory.

- [ ] **Step 5: Commit**

```bash
git add internal/factory/reconciler
git commit -m "fix(factory): never merge an agent's change to the policy file without a person"
```

## Task 3: the other guards

**Files:**
- Modify: `internal/factory/config/config.go`, `internal/factory/reconciler/reuse.go`, `internal/factory/triage/size.go`, `internal/factory/upkeep/prompt.go`, `internal/runctl/rules.go`
- Test: `approval_reuse_test.go`, `reuse_test.go`, `size_test.go`, `prompt_test.go`, `objects_test.go`, `internal/hardening/paths_test.go`

**Interfaces:**
- Consumes: `repopath`. Produces nothing new.

- [ ] **Step 1: Write the failing rows**

```diff
diff --git a/internal/factory/config/approval_reuse_test.go b/internal/factory/config/approval_reuse_test.go
--- a/internal/factory/config/approval_reuse_test.go
+++ b/internal/factory/config/approval_reuse_test.go
@@ -104,2 +104,18 @@ func TestApprovalReuseValidation(t *testing.T) {
         maxLines: 40
+        maxPushes: 2`,
+			wantErr: "matches a gate path",
+		},
+		"matches maku.yaml": {
+			approveToMerge: true,
+			block: `      approvalReuse:
+        ciFixPaths: ['^\.github/maku\.yaml$']
+        maxLines: 40
+        maxPushes: 2`,
+			wantErr: "matches a gate path",
+		},
+		"matches a note under .github/maku": {
+			approveToMerge: true,
+			block: `      approvalReuse:
+        ciFixPaths: ['^\.github/maku/']
+        maxLines: 40
         maxPushes: 2`,
diff --git a/internal/factory/reconciler/reuse_test.go b/internal/factory/reconciler/reuse_test.go
--- a/internal/factory/reconciler/reuse_test.go
+++ b/internal/factory/reconciler/reuse_test.go
@@ -215,2 +215,22 @@ func TestApprovalReuseDecideArmRules(t *testing.T) {
 		},
+		"guarded steering path, new name": {
+			mutate: func(in *ArmInputs, _ *config.Config) {
+				in.Reuse.Delta = []forge.FileStat{{Path: ".github/maku/steering/review.md", Status: "modified", Additions: 1}}
+				in.Reuse.BasePaths = []string{".github/maku/steering/review.md"}
+			},
+			wantVerdict: "human",
+			wantReason:  "approval_stale",
+			wantDetail:  "guarded_path",
+			wantOutcome: "guarded_path",
+		},
+		"guarded upkeep path, new name": {
+			mutate: func(in *ArmInputs, _ *config.Config) {
+				in.Reuse.Delta = []forge.FileStat{{Path: ".github/maku/upkeep/deps.md", Status: "modified", Additions: 1}}
+				in.Reuse.BasePaths = []string{".github/maku/upkeep/deps.md"}
+			},
+			wantVerdict: "human",
+			wantReason:  "approval_stale",
+			wantDetail:  "guarded_path",
+			wantOutcome: "guarded_path",
+		},
 		"guarded upkeep path": {
diff --git a/internal/factory/triage/size_test.go b/internal/factory/triage/size_test.go
--- a/internal/factory/triage/size_test.go
+++ b/internal/factory/triage/size_test.go
@@ -180,2 +180,8 @@ func TestSizeRule(t *testing.T) {
 		},
+		"the fence file's new name is protected": {
+			cfg:     baseCfg,
+			rc:      baseRepo,
+			task:    taskWith("## Files\n- `.github/maku.yaml`\n## Acceptance check\nok\n", nil),
+			wantWhy: SizeReasonProtected,
+		},
 		"skill path is protected": {
diff --git a/internal/factory/upkeep/prompt_test.go b/internal/factory/upkeep/prompt_test.go
--- a/internal/factory/upkeep/prompt_test.go
+++ b/internal/factory/upkeep/prompt_test.go
@@ -121,2 +121,4 @@ func TestIsProtectedPath(t *testing.T) {
 		".github/agent-factory/upkeep/nested/a.md",
+		".github/maku/upkeep",
+		".github/maku/upkeep/dead-code.md",
 		".agents/skills/docs-audit",
@@ -134,2 +136,4 @@ func TestIsProtectedPath(t *testing.T) {
 		".github/agent-factory/upkeep-extra/a.md",
+		".github/maku/steering/review.md",
+		".github/maku/upkeep-extra/a.md",
 		".agents/skills/unrelated/SKILL.md",
diff --git a/internal/hardening/paths_test.go b/internal/hardening/paths_test.go
--- a/internal/hardening/paths_test.go
+++ b/internal/hardening/paths_test.go
@@ -19,3 +19,3 @@ func TestFloor(t *testing.T) {
 		".github/workflows/ci.yaml", ".github/CODEOWNERS", ".github/chainguard/agent-implementer.sts.yaml",
-		".github/agent-factory.yaml", ".gitlab-ci.yml", "Taskfile.yml", "taskfile.yaml", "taskfile.dist.yml",
+		".github/agent-factory.yaml", ".github/maku.yaml", ".github/maku/steering/docs.md", ".gitlab-ci.yml", "Taskfile.yml", "taskfile.yaml", "taskfile.dist.yml",
 		"taskfile.dist.yaml", "sub/taskfile.dist.yml", "Makefile", "GNUmakefile", "sub/GNUmakefile",
diff --git a/internal/runctl/objects_test.go b/internal/runctl/objects_test.go
--- a/internal/runctl/objects_test.go
+++ b/internal/runctl/objects_test.go
@@ -36,2 +36,12 @@ func TestRulesImplementer(t *testing.T) {
 
+// Every role is told the ownership file is not its to change, under both its names.
+func TestRulesNameBothPolicyFiles(t *testing.T) {
+	for _, role := range []string{"implementer", "reviewer", "tester"} {
+		got := Rules(run("run-abcdefgh", func(r *v1alpha1.AgentRun) { r.Spec.Role = role }), "abcdefgh")
+		if want := "Never modify .github/workflows/, .github/chainguard/, .github/maku.yaml or .github/agent-factory.yaml.\n"; !strings.Contains(got, want) {
+			t.Errorf("%s: rules lack %q:\n%s", role, want, got)
+		}
+	}
+}
+
 // HR14: a run whose claim names output_pr requests its pull request, and never writes to GitHub
```

- [ ] **Step 2: Run them**

Run: `go test -race -count=1 ./internal/factory/config/ ./internal/factory/triage/ ./internal/factory/upkeep/ ./internal/runctl/ ./internal/hardening/`
Expected: FAIL in the first four. `internal/hardening` passes: its floor is `.github/**`, and the new row pins that.

- [ ] **Step 3: Ask `repopath` in each**

```diff
diff --git a/internal/factory/config/config.go b/internal/factory/config/config.go
--- a/internal/factory/config/config.go
+++ b/internal/factory/config/config.go
@@ -31,2 +31,3 @@ import (
 	"github.com/Smana/maku/internal/authn"
+	"github.com/Smana/maku/internal/factory/repopath"
 	"github.com/Smana/maku/internal/runwatch"
@@ -2850,3 +2851,3 @@ var approvalReuseGatePaths = []string{
 	".policy.yml",
-	".github/agent-factory.yaml",
+	repopath.File, repopath.OldFile,
 	".github/workflows/ci.yml",
@@ -2855,4 +2856,4 @@ var approvalReuseGatePaths = []string{
 	".agents/skills/example/SKILL.md",
-	".github/agent-factory/steering/example.md",
-	".github/agent-factory/upkeep/example.md",
+	repopath.Dir + "steering/example.md", repopath.OldDir + "steering/example.md",
+	repopath.Dir + "upkeep/example.md", repopath.OldDir + "upkeep/example.md",
 }
diff --git a/internal/factory/reconciler/reuse.go b/internal/factory/reconciler/reuse.go
--- a/internal/factory/reconciler/reuse.go
+++ b/internal/factory/reconciler/reuse.go
@@ -18,3 +18,3 @@ import (
 	"github.com/Smana/maku/internal/factory/forge"
-	"github.com/Smana/maku/internal/factory/upkeep"
+	"github.com/Smana/maku/internal/factory/repopath"
 )
@@ -133,7 +133,6 @@ func isGateReusePath(p string) bool {
 	switch p {
-	case ".policy.yml", ".github/agent-factory.yaml", ".github/CODEOWNERS":
+	case ".policy.yml", ".github/CODEOWNERS":
 		return true
 	}
-	return strings.HasPrefix(p, ".github/workflows/") ||
-		strings.HasPrefix(p, upkeep.PromptDir)
+	return repopath.IsFile(p) || repopath.Under(p, "upkeep/") || strings.HasPrefix(p, ".github/workflows/")
 }
diff --git a/internal/factory/triage/size.go b/internal/factory/triage/size.go
--- a/internal/factory/triage/size.go
+++ b/internal/factory/triage/size.go
@@ -13,4 +13,4 @@ import (
 	"github.com/Smana/maku/internal/factory/config"
-	"github.com/Smana/maku/internal/factory/fence"
 	"github.com/Smana/maku/internal/factory/issuebody"
+	"github.com/Smana/maku/internal/factory/repopath"
 	"github.com/Smana/maku/internal/skills"
@@ -122,3 +122,3 @@ func touchesProtectedPath(cfg *config.Config, rc *config.Repository, paths []str
 	for _, p := range paths {
-		if p == fence.Path {
+		if repopath.IsFile(p) {
 			return true
diff --git a/internal/factory/upkeep/prompt.go b/internal/factory/upkeep/prompt.go
--- a/internal/factory/upkeep/prompt.go
+++ b/internal/factory/upkeep/prompt.go
@@ -17,2 +17,3 @@ import (
 	"github.com/Smana/maku/internal/factory/forge"
+	"github.com/Smana/maku/internal/factory/repopath"
 	"github.com/Smana/maku/internal/skills"
@@ -146,3 +147,3 @@ func IsProtectedPath(path string, boundSkills []string) bool {
 	}
-	if path == strings.TrimSuffix(PromptDir, "/") || strings.HasPrefix(path, PromptDir) {
+	if repopath.Under(path, "upkeep/") {
 		return true
diff --git a/internal/runctl/rules.go b/internal/runctl/rules.go
--- a/internal/runctl/rules.go
+++ b/internal/runctl/rules.go
@@ -45,3 +45,3 @@ func Rules(r *v1alpha1.AgentRun, runID string) string {
 			fmt.Sprintf("4. Every commit carries the trailer \"Agent-Run: %s\". The commit hook adds it.\n"+
-				"5. Never modify .github/workflows/, .github/chainguard/ or .github/agent-factory.yaml.\n", runID)
+				"5. Never modify .github/workflows/, .github/chainguard/, .github/maku.yaml or .github/agent-factory.yaml.\n", runID)
 		if rule6 := outputsRule(outputs); rule6 != "" {
@@ -51,3 +51,3 @@ func Rules(r *v1alpha1.AgentRun, runID string) string {
 		out += "2. Your repository access is read-only. Do not push. Your final message is your report.\n" +
-			"3. Never modify .github/workflows/, .github/chainguard/ or .github/agent-factory.yaml.\n"
+			"3. Never modify .github/workflows/, .github/chainguard/, .github/maku.yaml or .github/agent-factory.yaml.\n"
 		n := 4
```

- [ ] **Step 4: Run them again, with the reuse rows**

Run: the command of step 2, then `go test -race -count=1 -run Reuse ./internal/factory/reconciler/`
Expected: every line `ok`.

- [ ] **Step 5: Prove no guard is left on the old name alone**

Run: `git grep -nE '\bfence\.Path\b|\bupkeep\.PromptDir\b|\bsteering\.Dir\b|"\.github/agent-factory' -- 'internal/**/*.go' ':!*_test.go' | cut -d: -f1 | sort -u`
Expected: readers and links only, each a row of the first table above marked PR 2 or PR 3. None in `arm.go`, `select.go`, `merge.go`, `reuse.go`, `size.go`, `rules.go` or `approvalReuseGatePaths`.

- [ ] **Step 6: Commit**

```bash
git add internal
git commit -m "fix(factory): guard both names of the policy file in reuse, triage, upkeep and run rules"
```

## Task 4: the routine catalogue, and a note for policy-bot users

**Files:**
- Modify: `charts/agent-factory/templates/routines-catalog.yaml:12`, three goldens, `website/content/docs/operate/upgrading.md`

- [ ] **Step 1: Protect the new directory in the catalogue's routines**

```diff
diff --git a/charts/agent-factory/templates/routines-catalog.yaml b/charts/agent-factory/templates/routines-catalog.yaml
--- a/charts/agent-factory/templates/routines-catalog.yaml
+++ b/charts/agent-factory/templates/routines-catalog.yaml
@@ -11,3 +11,3 @@ catalog name that is not the catalog's fails the render (afumbrella.catalogOwner
 {{- $breaker := dict "window" 10 "minSamples" 5 "minMergeRate" 0.25 "maxConsecutiveClosed" 3 "maxConsecutiveFailures" 3 -}}
-{{- $protected := list "^\\.github/agent-factory/" -}}
+{{- $protected := list "^\\.github/agent-factory/" "^\\.github/maku/" -}}
 {{- $specs := dict
```

- [ ] **Step 2: Rewrite the goldens and read the change**

```bash
UPDATE_GOLDEN=1 bash charts/agent-factory/tests/render.sh
git diff --stat -- charts/agent-factory/tests/golden
git diff -U0 -- charts/agent-factory/tests/golden | grep '^[-+]' | grep -v '^+++\|^---' | sort | uniq -c
```

Expected: `demo.yaml`, `production-cnref-like.yaml` and `routines-catalog.yaml`, seven added lines each, nothing removed, and every added line is `- ^\.github/maku/`.

- [ ] **Step 3: Tell policy-bot users**

In `website/content/docs/operate/upgrading.md`, under the heading whose anchor is `{#unreleased}`, add:

```markdown
- **An agent's pull request never merges a change to the policy file by itself.** Whatever a class
  allows, a pull request that adds, edits, moves or removes `.github/agent-factory.yaml` or
  `.github/maku.yaml` waits for a person with the reason `gate_path`. If you keep a `.policy.yml` or
  a `CODEOWNERS` that lists `.github/agent-factory.yaml` or `.github/agent-factory/`, add
  `.github/maku.yaml` and `.github/maku/` beside them now: a later release reads those names.
```

- [ ] **Step 4: Check and open the PR**

```bash
task check
git add -A && git commit -m "fix(charts): protect .github/maku/ in the catalogue's routines"
```

PR title: `fix(factory): hold any agent pull request that changes the policy file`

---

# PR 2: read either path

Branch `feat/read-either-policy-file`. After this PR a repository may use either name. The existing tests keep the old name: that they still pass is the proof that nothing changes for a repository that does not move.

## Task 5: approved capabilities follow the file across a move

**Files:**
- Modify: `internal/factory/forge/capabilities.go`
- Test: `internal/factory/forge/capabilities_move_test.go`

**Interfaces:**
- Consumes: `repopath.Read`, `repopath.Current`, `repopath.Old`.
- Produces: `(*GitHub).policyAt(ctx, sha string) (path string, _ FileContent, found bool, _ error)`, which Task 6 uses.

GitHub lists a path's commits without following a rename. Read alone, the history of `.github/maku.yaml` starts at the move, whose author approved nothing, so an approved capability would be dropped. The walk goes on along the other name from the move's parent, and one cap counts both walks.

- [ ] **Step 1: Write the failing test**

`internal/factory/forge/capabilities_move_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// moveRepo is a repository's history, oldest first: commit i+1 is the child of commit i, and
// files is the tree's policy files at each. The pull request of commit prOf carries prHead's tree.
type moveRepo struct {
	trees   []map[string]string
	prOf    int // the commit whose merged, approved pull request is served; 0 is none
	prFiles map[string]string
}

func moveSHA(i int) string { return fmt.Sprintf("%040d", i) }

func (m moveRepo) serve(w http.ResponseWriter, r *http.Request) {
	const api = "/repos/acme/payments-api"
	head := len(m.trees)
	out := func(v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	parents := func(i int) []map[string]any {
		if i == 1 {
			return nil
		}
		return []map[string]any{{"sha": moveSHA(i - 1)}}
	}
	switch p := strings.TrimPrefix(r.URL.Path, api); {
	case p == "":
		out(map[string]any{"default_branch": "main"})
	case p == "/branches/main":
		out(map[string]any{"protected": true, "commit": map[string]any{"sha": moveSHA(head)}})
	case strings.HasPrefix(p, "/contents/"):
		path, ref := strings.TrimPrefix(p, "/contents/"), r.URL.Query().Get("ref")
		tree := m.prFiles
		if ref != moveSHA(900) {
			for i := range m.trees {
				if ref == moveSHA(i+1) {
					tree = m.trees[i]
				}
			}
		}
		text, ok := tree[path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		out(map[string]any{"type": "file", "path": path, "encoding": "base64", "sha": "b", "content": b64(text)})
	case p == "/commits": // GitHub's: the commits up to sha that change path, newest first, no rename followed
		path, from := r.URL.Query().Get("path"), head
		for i := range m.trees {
			if r.URL.Query().Get("sha") == moveSHA(i+1) {
				from = i + 1
			}
		}
		list := []map[string]any{}
		for i := from; i >= 1; i-- {
			var before string
			var had bool
			if i > 1 {
				before, had = m.trees[i-2][path]
			}
			now, has := m.trees[i-1][path]
			if has != had || now != before {
				list = append(list, map[string]any{"sha": moveSHA(i), "parents": parents(i)})
			}
		}
		out(list)
	case p == "/commits/HEAD":
		_, _ = w.Write([]byte(moveSHA(head)))
	case strings.HasSuffix(p, "/pulls"):
		if m.prOf == 0 || p != "/commits/"+moveSHA(m.prOf)+"/pulls" {
			out([]any{})
			return
		}
		out([]map[string]any{{"number": 42, "state": "closed", "merged_at": "2026-12-21T10:00:00Z", "merge_commit_sha": moveSHA(m.prOf),
			"user": map[string]any{"login": "alice", "type": "User"}, "base": map[string]any{"ref": "main"},
			"head": map[string]any{"sha": moveSHA(900)}}})
	case p == "/pulls/42/reviews":
		out([]map[string]any{{"state": "APPROVED", "commit_id": moveSHA(900), "submitted_at": "2026-12-21T09:55:00Z",
			"user": map[string]any{"login": "carol", "type": "User"}}})
	default:
		http.NotFound(w, r)
	}
}

// The rename must neither drop an approved capability nor approve one: a commit that only moves
// the file keeps the approval of the commit that introduced the IDs, and a move that changes them
// needs its own reviewed pull request.
func TestReviewedCapabilitiesAcrossTheMove(t *testing.T) {
	const was, is = ".github/agent-factory.yaml", ".github/maku.yaml"
	plain := "factory: production\n"
	opted := plain + "capabilities:\n  - payments-health-v1\n"
	more := plain + "capabilities:\n  - payments-health-v1\n  - payments-refund-v1\n"
	policy := opted + "mergePolicies:\n  - name: docs-links\n    mode: shadow\n"
	for name, c := range map[string]struct {
		repo  moveRepo
		merge string // the commit whose review counts; "" is refused
		ids   int
	}{
		"a pure move keeps the approval":     {moveRepo{trees: []map[string]string{{was: plain}, {was: opted}, {is: opted}}, prOf: 2, prFiles: map[string]string{was: opted}}, moveSHA(2), 1},
		"an edit, then a move, then an edit": {moveRepo{trees: []map[string]string{{was: plain}, {was: opted}, {was: policy}, {is: policy}, {is: opted}}, prOf: 2, prFiles: map[string]string{was: opted}}, moveSHA(2), 1},
		"a move that adds an ID, unreviewed": {moveRepo{trees: []map[string]string{{was: plain}, {was: opted}, {is: more}}, prOf: 2, prFiles: map[string]string{was: opted}}, "", 0},
		"a move that adds an ID, reviewed":   {moveRepo{trees: []map[string]string{{was: plain}, {was: opted}, {is: more}}, prOf: 3, prFiles: map[string]string{is: more}}, moveSHA(3), 2},
		"introduced under the new name":      {moveRepo{trees: []map[string]string{{is: plain}, {is: opted}}, prOf: 2, prFiles: map[string]string{is: opted}}, moveSHA(2), 1},
		"never approved, then moved":         {moveRepo{trees: []map[string]string{{was: plain}, {was: opted}, {is: opted}}}, "", 0},
		"both names at the head":             {moveRepo{trees: []map[string]string{{was: opted}, {was: opted, is: opted}}, prOf: 1, prFiles: map[string]string{was: opted}}, "", 0},
		"copied, then the old one removed":   {moveRepo{trees: []map[string]string{{was: opted}, {was: opted, is: opted}, {is: opted}}, prOf: 1, prFiles: map[string]string{was: opted}}, moveSHA(1), 1},
		"moved back to the old name":         {moveRepo{trees: []map[string]string{{is: plain}, {is: opted}, {was: opted}}, prOf: 2, prFiles: map[string]string{is: opted}}, moveSHA(2), 1},
	} {
		t.Run(name, func(t *testing.T) {
			proof, err := testCapGitHub(t, c.repo.serve).ReviewedCapabilities(t.Context(), []string{"alice", "carol"})
			if c.merge == "" {
				if !errors.Is(err, ErrCapabilityUnreviewed) {
					t.Fatalf("proof %+v err %v, want ErrCapabilityUnreviewed", proof, err)
				}
				return
			}
			if err != nil || proof.Merge != c.merge || len(proof.IDs) != c.ids {
				t.Fatalf("proof %+v err %v, want merge %s and %d ids", proof, err, c.merge, c.ids)
			}
		})
	}
}
```

- [ ] **Step 2: Run it**

Run: `go test -race -count=1 -run TestReviewedCapabilitiesAcrossTheMove ./internal/factory/forge/`
Expected: FAIL in eight of the nine rows, `a pure move keeps the approval` among them.

- [ ] **Step 3: Walk both names**

```diff
diff --git a/internal/factory/forge/capabilities.go b/internal/factory/forge/capabilities.go
--- a/internal/factory/forge/capabilities.go
+++ b/internal/factory/forge/capabilities.go
@@ -16,2 +16,3 @@ import (
 	"github.com/Smana/maku/internal/factory/fence"
+	"github.com/Smana/maku/internal/factory/repopath"
 )
@@ -59,3 +60,6 @@ func (g *GitHub) ReviewedCapabilities(ctx context.Context, maintainers []string)
 
-	fc, found, err := g.FileAtCommit(ctx, head, fence.Path)
+	used, fc, found, err := g.policyAt(ctx, head)
+	if errors.Is(err, repopath.ErrBoth) {
+		return capwire.Proof{}, fmt.Errorf("%w: %w", ErrCapabilityUnreviewed, err)
+	}
 	if err != nil {
@@ -78,3 +82,3 @@ func (g *GitHub) ReviewedCapabilities(ctx context.Context, maintainers []string)
 
-	changeSHA, err := g.findCapabilityChangeCommit(ctx, head, ids)
+	changeSHA, err := g.findCapabilityChangeCommit(ctx, head, used, ids)
 	if err != nil {
@@ -107,9 +111,31 @@ func (g *GitHub) ReviewedCapabilities(ctx context.Context, maintainers []string)
 
-// findCapabilityChangeCommit locates the most recent commit along fence.Path whose parent did not
-// carry the same capability IDs list. Unrelated commits editing only mergePolicies or hardening
-// are skipped cleanly.
-func (g *GitHub) findCapabilityChangeCommit(ctx context.Context, head string, wantIDs []string) (string, error) {
+// policyAt is the ownership file at one commit, under the name the repository uses there.
+func (g *GitHub) policyAt(ctx context.Context, sha string) (string, FileContent, bool, error) {
+	return repopath.Read(repopath.File, func(p string) (FileContent, bool, error) { return g.FileAtCommit(ctx, sha, p) })
+}
+
+// findCapabilityChangeCommit locates the most recent commit whose parent did not carry the same
+// capability IDs, walking the file's history from head under used, the name it has there. Unrelated
+// commits editing only mergePolicies or hardening are skipped cleanly, and so is the commit that
+// moved the file from its other name: GitHub lists a path's history without following a rename, so
+// the walk goes on along that name from the commit's parent. The commits read are capped over
+// both names together.
+func (g *GitHub) findCapabilityChangeCommit(ctx context.Context, head, used string, wantIDs []string) (string, error) {
+	left := maxCapabilityHistoryCommits
+	for {
+		sha, was, err := g.capabilityChangeAlong(ctx, head, used, wantIDs, &left)
+		if err != nil || was == "" {
+			return sha, err
+		}
+		head, used = sha, was
+	}
+}
+
+// capabilityChangeAlong is findCapabilityChangeCommit along one name. It stops at the commit that
+// moved the file here from its other name with the same capability IDs: was is then that name, and
+// sha the parent commit to go on from.
+func (g *GitHub) capabilityChangeAlong(ctx context.Context, head, name string, wantIDs []string, left *int) (sha, was string, err error) {
 	commits, resp, err := g.rest.Repositories.ListCommits(ctx, g.owner, g.name, &github.CommitsListOptions{
 		SHA:         head,
-		Path:        fence.Path,
+		Path:        name,
 		ListOptions: github.ListOptions{PerPage: maxCapabilityHistoryCommits},
@@ -118,15 +144,17 @@ func (g *GitHub) findCapabilityChangeCommit(ctx context.Context, head string, wa
 	if err != nil {
-		return "", wrap("list fence history", err)
+		return "", "", wrap("list fence history", err)
 	}
 	if len(commits) == 0 {
-		return "", fmt.Errorf("%w: empty history for %s", ErrCapabilityUnreviewed, fence.Path)
+		return "", "", fmt.Errorf("%w: empty history for %s", ErrCapabilityUnreviewed, name)
 	}
-
 	for _, c := range commits {
+		if *left--; *left < 0 {
+			return "", "", fmt.Errorf("%w: capability change commit older than %d fence edits", ErrCapabilityUnreviewed, maxCapabilityHistoryCommits)
+		}
 		sha := c.GetSHA()
 		if !commitSHA.MatchString(sha) {
-			return "", fmt.Errorf("%w: malformed commit sha in history", ErrCapabilityUnreviewed)
+			return "", "", fmt.Errorf("%w: malformed commit sha in history", ErrCapabilityUnreviewed)
 		}
 		if len(c.Parents) == 0 {
-			return sha, nil
+			return sha, "", nil
 		}
@@ -134,7 +162,10 @@ func (g *GitHub) findCapabilityChangeCommit(ctx context.Context, head string, wa
 		if !commitSHA.MatchString(parentSHA) {
-			return "", fmt.Errorf("%w: malformed parent sha in history", ErrCapabilityUnreviewed)
+			return "", "", fmt.Errorf("%w: malformed parent sha in history", ErrCapabilityUnreviewed)
+		}
+		parentName, pfc, found, err := g.policyAt(ctx, parentSHA)
+		if errors.Is(err, repopath.ErrBoth) {
+			return sha, "", nil // refused at the parent, so the parent carried nothing
 		}
-		pfc, found, err := g.FileAtCommit(ctx, parentSHA, fence.Path)
 		if err != nil {
-			return "", err
+			return "", "", err
 		}
@@ -145,3 +176,3 @@ func (g *GitHub) findCapabilityChangeCommit(ctx context.Context, head string, wa
 				// Previous commit had an invalid capability block, so this commit introduced the valid list.
-				return sha, nil
+				return sha, "", nil
 			}
@@ -149,10 +180,12 @@ func (g *GitHub) findCapabilityChangeCommit(ctx context.Context, head string, wa
 		if !fence.EqualCapabilityIDs(parentIDs, wantIDs) {
-			return sha, nil
+			return sha, "", nil
+		}
+		if parentName != name {
+			return parentSHA, parentName, nil
 		}
 	}
-
 	if resp != nil && resp.NextPage != 0 {
-		return "", fmt.Errorf("%w: capability change commit older than %d fence edits", ErrCapabilityUnreviewed, maxCapabilityHistoryCommits)
+		return "", "", fmt.Errorf("%w: capability change commit older than %d fence edits", ErrCapabilityUnreviewed, maxCapabilityHistoryCommits)
 	}
-	return "", fmt.Errorf("%w: could not locate commit introducing capabilities", ErrCapabilityUnreviewed)
+	return "", "", fmt.Errorf("%w: could not locate commit introducing capabilities", ErrCapabilityUnreviewed)
 }
@@ -192,3 +225,6 @@ func (g *GitHub) verifyCapabilityPR(ctx context.Context, defaultBranch, changeSH
 	// Ensure the reviewed PR head carried the exact same capability IDs that landed on defaultBranch.
-	headFile, found, err := g.FileAtCommit(ctx, prHead, fence.Path)
+	_, headFile, found, err := g.policyAt(ctx, prHead)
+	if errors.Is(err, repopath.ErrBoth) {
+		return nil, time.Time{}, fmt.Errorf("%w: PR head: %w", ErrCapabilityUnreviewed, err)
+	}
 	if err != nil {
@@ -197,3 +233,3 @@ func (g *GitHub) verifyCapabilityPR(ctx context.Context, defaultBranch, changeSH
 	if !found {
-		return nil, time.Time{}, fmt.Errorf("%w: %s absent at PR head", ErrCapabilityUnreviewed, fence.Path)
+		return nil, time.Time{}, fmt.Errorf("%w: %s absent at PR head", ErrCapabilityUnreviewed, repopath.File)
 	}
```

- [ ] **Step 4: Run the package, then commit**

Run: `go test -race -count=1 ./internal/factory/forge/`
Expected: `ok`.

```bash
git add internal/factory/forge
git commit -m "feat(factory): keep an approved capability when the policy file moves"
```

## Task 6: ownership, policies, evidence and promotions

**Files:**
- Modify: `internal/factory/forge/github.go` (`FenceFile`), `internal/factory/fence/fence.go`, `internal/factory/evidence/service.go`, `internal/factory/promote/{promote,recognize}.go`, `internal/factory/policyview/{preview,timeline}.go`, `internal/factory/coordination/checks.go`, `internal/app/{factory,factory_repos,factory_status}.go`
- Test: create `internal/factory/fence/move_test.go`, `internal/factory/promote/move_test.go`; modify the tests named in step 4

**Interfaces:**
- Consumes: `policyAt` (Task 5).
- Produces: `FenceFile(ctx) (path string, body []byte, found bool, err error)` on `*forge.GitHub` and in `evidence.Source`; `fence.Fence.Read` with the same results; `(*Fence).File(repository string) string`; `evidence.Report.FilePath` (JSON `filePath`); `evidence.EditURL(repository, branch, path string) string`.

`FenceFile` now reads both names **at one commit**: the default branch's head, then the two files there. That is three calls instead of one per repository every five minutes, and it makes "both" and "neither" facts about one commit rather than about two moments. A repository with no commit answers an error instead of "absent": it was not served before, and is not now.

- [ ] **Step 1: Write the failing tests**

`internal/factory/fence/move_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package fence

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/repopath"
)

// N3's table: the file is read under the one name a repository has, a move between the names
// changes nothing, and a file under both disowns the repository at once, saying which two files,
// with no fallback to the last valid owner and no "not onboarded".
func TestTheFileMovesAndNeverDoubles(t *testing.T) {
	now := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	const repo, body = "acme/app", "factory: aws-0\nmergePolicies: []\n"
	fs := &files{by: map[string]file{repo: {body, true, nil}}, paths: map[string]string{}}
	var heard []string
	f := &Fence{Name: "aws-0", Read: fs.read, Repositories: listed(repo), Stale: 15 * time.Minute, Now: func() time.Time { return now },
		OnFile:     func(_ context.Context, _ string, b []byte) { heard = append(heard, "file "+string(b)) },
		OnDisowned: func(context.Context, string) { heard = append(heard, "disowned") },
		OnInvalid: func(_ context.Context, _ string, _ []byte, err error, fallback bool) {
			if fallback {
				t.Error("a fallback owner while both names are present")
			}
			heard = append(heard, "invalid "+err.Error())
		}}
	step := func(name, path string, v file, owned bool, want ...string) {
		t.Helper()
		heard = nil
		fs.paths[repo] = path
		fs.set(repo, v)
		now = now.Add(5 * time.Minute)
		if err := f.Refresh(t.Context()); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if f.Owned(repo) != owned || f.File(repo) != path || f.FenceMissing(repo) || strings.Join(heard, "|") != strings.Join(want, "|") {
			t.Fatalf("%s: owned %v, file %s, missing %v, heard %q", name, f.Owned(repo), f.File(repo), f.FenceMissing(repo), heard)
		}
	}
	step("the old name", repopath.OldFile, file{body, true, nil}, true, "file "+body)
	step("moved", repopath.File, file{body, true, nil}, true, "file "+body)
	both := repopath.Both(repopath.File)
	step("both", repopath.File, file{"", false, both}, false, "disowned", "invalid "+both.Error())
	if s := both.Error(); !strings.Contains(s, repopath.File) || !strings.Contains(s, repopath.OldFile) {
		t.Fatalf("the reason does not name both files: %s", s)
	}
	step("one kept", repopath.File, file{body, true, nil}, true, "file "+body)
}
```

`internal/factory/promote/move_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package promote

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/fence"
	"github.com/Smana/maku/internal/factory/repopath"
)

// movedRig is a held rig whose watcher hears the repository through the fence, as the factory
// wires it: at sets the name and the content the default branch has, and reads them.
func movedRig(t *testing.T) (r *heldRig, at func(path, body string)) {
	t.Helper()
	r = newHeldRig(t)
	var path, body string
	f := &fence.Fence{Name: "aws-0", Repositories: func() []string { return []string{heldRepo} }, Stale: time.Hour,
		Now: func() time.Time { return heldNow }, OnFile: r.watch.Observe,
		Read: func(context.Context, string) (string, []byte, bool, error) { return path, []byte(body), true, nil }}
	return r, func(p, b string) {
		t.Helper()
		if path, body = p, b; f.Refresh(t.Context()) != nil || !f.Owned(heldRepo) {
			t.Fatalf("%s is not read or not owned", p)
		}
	}
}

// Acceptance 3: git mv changes nothing, and nothing but git mv is spared. A live class stays live
// and undemoted when its file moves unchanged; a move that also raises a class is the raise it
// would be without the move.
func TestAMoveNeitherDemotesNorPromotes(t *testing.T) {
	for name, c := range map[string]struct {
		before, after string
		live          bool
		demoted       []string
	}{
		"a live class moved unchanged stays live":        {before: liveFile, after: liveFile, live: true},
		"a shadow class moved unchanged stays shadow":    {before: heldFile, after: heldFile},
		"a move that raises a class is an unasked raise": {before: heldFile, after: liveFile, demoted: []string{"docs-links"}},
		"a move that relaxes a live class demotes it":    {before: liveFile, after: looserFile, demoted: []string{"docs-links"}},
	} {
		t.Run(name, func(t *testing.T) {
			r, at := movedRig(t)
			at(repopath.OldFile, c.before)
			at(repopath.File, c.after)
			classes, ok := r.watch.Classes(heldRepo)
			if !ok || classes["docs-links"].Live != c.live {
				t.Fatalf("live %v, want %v", classes["docs-links"].Live, c.live)
			}
			var got []string
			for class := range r.watch.Demotions(heldRepo) {
				got = append(got, class)
			}
			if !slices.Equal(got, c.demoted) {
				t.Fatalf("demoted %q, want %q", got, c.demoted)
			}
		})
	}
}

// A promotion opened before the move and merged after it is recognised: by content, at the merge
// commit, under the name the file has there.
func TestAPromotionIsRecognisedAcrossTheMove(t *testing.T) {
	for name, read := range map[string][]string{
		"this replica demoted the raise":        {heldFile, liveFile},
		"this replica served it from the start": {liveFile},
	} {
		t.Run(name, func(t *testing.T) {
			r, at := movedRig(t)
			at(repopath.OldFile, heldFile)
			if len(read) == 1 { // a replica started after the merge: its first read compares with nothing
				r, at = movedRig(t)
			}
			r.intend(t)
			for _, body := range read {
				at(repopath.File, body)
			}
			f := &fakePRForge{pr: mergedPR(), name: repopath.File, files: map[string]string{mergeSHA: liveFile}}
			if err := r.recognizer(f).RecognizeOnce(t.Context()); err != nil {
				t.Fatal(err)
			}
			if in, _ := r.intent(); in.State != factoryv1.PromotionRecognized || in.LiftedHash != hashOf(liveFile) {
				t.Fatalf("intent %+v", in)
			}
			if d := r.watch.Demotions(heldRepo); len(d) != 0 {
				t.Fatalf("still demoted: %+v", d)
			}
		})
	}
}

// A move alone never settles an open promotion: the class is not served as proposed.
func TestAMoveForgesNoPromotion(t *testing.T) {
	r, at := movedRig(t)
	at(repopath.OldFile, heldFile)
	r.intend(t)
	at(repopath.File, heldFile)
	pr := mergedPR()
	pr.State, pr.MergeCommitSHA, pr.MergedBy, pr.MergedAt = "OPEN", "", "", time.Time{}
	if err := r.recognizer(&fakePRForge{pr: pr, name: repopath.File}).RecognizeOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	classes, _ := r.watch.Classes(heldRepo)
	if in, _ := r.intent(); in.State != factoryv1.PromotionOpen || classes["docs-links"].Live {
		t.Fatalf("intent %+v, live %v", in, classes["docs-links"].Live)
	}
}

// A promotion edits the file under the name the repository has.
func TestAPromotionIsOpenedOnTheNewName(t *testing.T) {
	r := newHeldRig(t, heldFile)
	r.git.name, r.report.FilePath = repopath.File, repopath.File
	r.report.EvidenceFileHash = hashOf(heldFile)
	got, err := r.open(t)
	if err != nil || got.Proposal.Path != repopath.File {
		t.Fatalf("%+v %v", got, err)
	}
	if !slices.Contains(*r.steps, "commit "+repopath.File) || !strings.Contains(r.git.body, "Only `"+repopath.File+"` line 4 changes") {
		t.Fatalf("steps %q body:\n%s", *r.steps, r.git.body)
	}
}
```

```diff
diff --git a/internal/factory/forge/github_test.go b/internal/factory/forge/github_test.go
--- a/internal/factory/forge/github_test.go
+++ b/internal/factory/forge/github_test.go
@@ -32,2 +32,3 @@ import (
 
+	"github.com/Smana/maku/internal/factory/repopath"
 	"github.com/Smana/maku/internal/httpx"
@@ -145,5 +146,4 @@ type fakeGitHub struct {
 	perms     []map[string]string
-	// fence is .github/agent-factory.yaml on the default branch: "" is absent, "!" a 500.
-	fence string
-	steer map[string]string // default-branch steering notes by path; "!" fails the read
+	head      string            // the default branch's head commit, "" a 404
+	steer     map[string]string // default-branch steering notes by path; "!" fails the read
 	// atCommit is a file at an exact commit, keyed "<sha>:<path>", in steer's body shapes.
@@ -912,2 +912,12 @@ func newFakeGitHub(t *testing.T, pub *rsa.PublicKey, now func() time.Time) *fake
 	}))
+	mux.HandleFunc("GET /repos/Smana/demo/commits/HEAD", g.authed(func(w http.ResponseWriter, _ *http.Request) {
+		g.mu.Lock()
+		head := g.head
+		g.mu.Unlock()
+		if head == "" {
+			http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
+			return
+		}
+		_, _ = io.WriteString(w, head)
+	}))
 	mux.HandleFunc("GET /repos/Smana/demo/commits/{sha}", g.authed(func(w http.ResponseWriter, r *http.Request) {
@@ -985,15 +995,2 @@ func newFakeGitHub(t *testing.T, pub *rsa.PublicKey, now func() time.Time) *fake
 				"encoding": "base64", "size": len(text), "content": base64.StdEncoding.EncodeToString([]byte(text))})
-		case p == ".github/agent-factory.yaml" && ref == "":
-			g.mu.Lock()
-			body := g.fence
-			g.mu.Unlock()
-			switch body {
-			case "":
-				http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
-			case "!":
-				http.Error(w, `{"message":"Server Error"}`, http.StatusInternalServerError)
-			default:
-				_ = json.NewEncoder(w).Encode(map[string]any{"name": "agent-factory.yaml", "path": p, "type": "file",
-					"encoding": "base64", "size": len(body), "content": base64.StdEncoding.EncodeToString([]byte(body))})
-			}
 		case strings.HasPrefix(p, ".github/agent-factory/steering/") && ref == "":
@@ -2184,19 +2181,40 @@ func TestUserLoginReadsTheCurrentLogin(t *testing.T) {
 
-// v2 D7: the fence file on the default branch; absent is an answer, a failure is not.
+// v2 D7, N3: the fence file on the default branch, under the one name it has there; absent is an
+// answer, a failure is not, and both names together are refused. Both are read at one commit.
 func TestFenceFileReadsTheDefaultBranch(t *testing.T) {
-	r := newRig(t)
-	if body, found, err := r.g.FenceFile(t.Context()); found || err != nil || len(body) != 0 {
-		t.Fatalf("absent: %q %v %v", body, found, err)
-	}
-	r.gh.mu.Lock()
-	r.gh.fence = "factory: aws-0\n"
-	r.gh.mu.Unlock()
-	if body, found, err := r.g.FenceFile(t.Context()); !found || err != nil || string(body) != "factory: aws-0\n" {
-		t.Fatalf("present: %q %v %v", body, found, err)
+	const head, is, was = "0123456789abcdef0123456789abcdef01234567", ".github/maku.yaml", ".github/agent-factory.yaml"
+	for name, c := range map[string]struct {
+		files map[string]string // "!" fails the read
+		path  string
+		found bool
+		err   error // nil, or any error when it is errAny
+	}{
+		"neither":              {path: is},
+		"the old name":         {files: map[string]string{was: "factory: aws-0\n"}, path: was, found: true},
+		"the new name":         {files: map[string]string{is: "factory: aws-0\n"}, path: is, found: true},
+		"both names":           {files: map[string]string{was: "factory: aws-0\n", is: "factory: aws-0\n"}, path: is, err: repopath.ErrBoth},
+		"the new read fails":   {files: map[string]string{was: "factory: aws-0\n", is: "!"}, path: is, err: errAny},
+		"the old read fails":   {files: map[string]string{was: "!", is: "factory: aws-0\n"}, path: was, err: errAny},
+		"a symlink is no file": {files: map[string]string{is: "symlink"}, path: is, err: ErrNotAFile},
+	} {
+		t.Run(name, func(t *testing.T) {
+			r := newRig(t)
+			r.gh.mu.Lock()
+			r.gh.head = head
+			r.gh.atCommit = map[string]string{}
+			for p, body := range c.files {
+				r.gh.atCommit[head+":"+p] = body
+			}
+			r.gh.mu.Unlock()
+			path, body, found, err := r.g.FenceFile(t.Context())
+			if path != c.path || found != c.found || (err != nil) != (c.err != nil) || (c.err != nil && c.err != errAny && !errors.Is(err, c.err)) { //nolint:errorlint // the table's own marker
+				t.Fatalf("%q %q %v %v", path, body, found, err)
+			}
+			if c.found && string(body) != "factory: aws-0\n" {
+				t.Fatalf("body %q", body)
+			}
+		})
 	}
-	r.gh.mu.Lock()
-	r.gh.fence = "!"
-	r.gh.mu.Unlock()
-	if _, _, err := r.g.FenceFile(t.Context()); err == nil {
-		t.Fatal("a failed read is an error")
+	if _, _, _, err := newRig(t).g.FenceFile(t.Context()); err == nil {
+		t.Fatal("no head commit read is an error, never an absent file")
 	}
@@ -2204,2 +2222,5 @@ func TestFenceFileReadsTheDefaultBranch(t *testing.T) {
 
+// errAny marks a table row that wants some error, whichever.
+var errAny = errors.New("any error")
+
 // Scoper design SC3: a steering note on the default branch, with its blob sha; absent is an
diff --git a/internal/factory/promote/held_test.go b/internal/factory/promote/held_test.go
--- a/internal/factory/promote/held_test.go
+++ b/internal/factory/promote/held_test.go
@@ -5,2 +5,3 @@ package promote
 import (
+	"cmp"
 	"context"
@@ -20,2 +21,3 @@ import (
 	"github.com/Smana/maku/internal/factory/mergepolicy"
+	"github.com/Smana/maku/internal/factory/repopath"
 	"github.com/Smana/maku/internal/factory/statuswriter"
@@ -61,2 +63,3 @@ type fakeRepoGit struct {
 	base, body string
+	name       string // the policy file's name on the repository, the old one unless set
 	pr         forge.PR
@@ -77,3 +80,3 @@ func (f *fakeRepoGit) DefaultBranchHead(context.Context) (string, error) { retur
 func (f *fakeRepoGit) BranchFile(_ context.Context, path, ref string) (string, string, bool, error) {
-	if path != evidence.PolicyPath {
+	if path != cmp.Or(f.name, repopath.OldFile) {
 		return "", "", false, nil
@@ -253,6 +256,6 @@ func newHeldRig(t *testing.T, files ...string) *heldRig {
 		intents: &fakeIntents{steps: steps, by: map[string][]factoryv1.PromotionIntent{}},
-		report: &evidence.Report{Repository: heldRepo, DefaultBranch: "main", Minimum: 20, EvidenceAt: &at, Classes: []evidence.ClassReport{{
+		report: &evidence.Report{Repository: heldRepo, FilePath: repopath.OldFile, DefaultBranch: "main", Minimum: 20, EvidenceAt: &at, Classes: []evidence.ClassReport{{
 			Class: "docs-links", Source: "repository", Mode: config.ModeShadow,
 			Evidence: &evidence.Evidence{Clean: 20, Minimum: 20, Drill: evidence.DrillPassed},
-			Proposal: &evidence.Proposal{Path: evidence.PolicyPath, Line: 4}}}}}
+			Proposal: &evidence.Proposal{Path: repopath.OldFile, Line: 4}}}}}
 	r.s = &Service{Cfg: cfg, Watch: w, Intents: r.intents, Metrics: r.metrics, Now: func() time.Time { return heldNow },
diff --git a/internal/factory/promote/recognize_test.go b/internal/factory/promote/recognize_test.go
--- a/internal/factory/promote/recognize_test.go
+++ b/internal/factory/promote/recognize_test.go
@@ -6,2 +6,3 @@ import (
 	"bytes"
+	"cmp"
 	"context"
@@ -24,2 +25,3 @@ import (
 	"github.com/Smana/maku/internal/factory/forge"
+	"github.com/Smana/maku/internal/factory/repopath"
 )
@@ -46,2 +48,3 @@ type fakePRForge struct {
 	files map[string]string
+	name  string // the policy file's name at those commits, the old one unless set
 }
@@ -50,3 +53,3 @@ func (f *fakePRForge) BranchFile(_ context.Context, path, ref string) (string, s
 	c, ok := f.files[ref]
-	if path != evidence.PolicyPath || !ok {
+	if path != cmp.Or(f.name, repopath.OldFile) || !ok {
 		return "", "", false, nil
```

- [ ] **Step 2: Run them**

Run: `go vet ./internal/factory/fence/ ./internal/factory/promote/ ./internal/factory/forge/`
Expected: the three fail to compile, on `f.File`, on the number of values `Read` returns, and on `FenceFile`'s.

- [ ] **Step 3: Carry the name with the content**

In `fence.go`, keep `const Path = repopath.OldFile` until Task 8: `maku_repo_check.go`, `repofiles.go` and `install/repo.go` still use it. In `internal/app/factory.go`, leave out the line `apiSrv.PolicyFile = fenced.File` until Task 7.

```diff
diff --git a/internal/factory/fence/fence.go b/internal/factory/fence/fence.go
--- a/internal/factory/fence/fence.go
+++ b/internal/factory/fence/fence.go
@@ -11,2 +11,3 @@ import (
 	"bytes"
+	"cmp"
 	"context"
@@ -23,6 +24,8 @@ import (
 	"sigs.k8s.io/yaml"
+
+	"github.com/Smana/maku/internal/factory/repopath"
 )
 
-// Path is the fence file, read on each repository's default branch.
-const Path = ".github/agent-factory.yaml"
+// Path is the file's former name, for the readers the next tasks move.
+const Path = repopath.OldFile
 
@@ -72,4 +75,5 @@ type Fence struct {
 	Name string
-	// Read is the fence file on repository's default branch; found is false when GitHub has none.
-	Read func(ctx context.Context, repository string) (body []byte, found bool, err error)
+	// Read is the fence file on repository's default branch and the name it has there; found is
+	// false when GitHub has none. repopath.ErrBoth is a file under both names, which disowns.
+	Read func(ctx context.Context, repository string) (path string, body []byte, found bool, err error)
 	// Repositories are the served repositories, read at each pass: the config is live (factory
@@ -124,2 +128,3 @@ type entry struct {
 	fallback       bool
+	path           string
 	at             time.Time
@@ -163,2 +168,9 @@ func (f *Fence) FenceMissing(repository string) bool {
 
+// File is the name repository's fence file had at its last read, the current one before any.
+func (f *Fence) File(repository string) string {
+	f.mu.RLock()
+	defer f.mu.RUnlock()
+	return cmp.Or(f.state[strings.ToLower(repository)].path, repopath.File)
+}
+
 // Refresh reads every listed repository's fence file once. A read that fails leaves that
@@ -175,4 +187,5 @@ func (f *Fence) Refresh(ctx context.Context) error {
 	for _, repo := range repos {
-		body, found, err := f.Read(ctx, repo)
-		if err != nil {
+		path, body, found, err := f.Read(ctx, repo)
+		both := errors.Is(err, repopath.ErrBoth)
+		if err != nil && !both {
 			errs = append(errs, fmt.Errorf("fence %s: %w", repo, err))
@@ -197,2 +210,6 @@ func (f *Fence) Refresh(ctx context.Context) error {
 			switch {
+			case both:
+				// Neither file is read, so nothing says who owns the repository: disowned at once, with
+				// no fallback to the last valid owner, and not absent (its fix is not onboarding).
+				f.state[key] = entry{path: path, at: f.Now()}
 			case !found:
@@ -204,6 +221,6 @@ func (f *Fence) Refresh(ctx context.Context) error {
 				fallback = owned
-				f.state[key] = entry{owned: owned, lastValidOwned: prev.lastValidOwned, absent: false, fallback: fallback, at: f.Now()}
+				f.state[key] = entry{owned: owned, lastValidOwned: prev.lastValidOwned, absent: false, fallback: fallback, path: path, at: f.Now()}
 			default:
 				owned = owner == f.Name
-				f.state[key] = entry{owned: owned, lastValidOwned: owned, absent: false, at: f.Now()}
+				f.state[key] = entry{owned: owned, lastValidOwned: owned, absent: false, path: path, at: f.Now()}
 			}
@@ -212,2 +229,10 @@ func (f *Fence) Refresh(ctx context.Context) error {
 			switch {
+			case both:
+				f.log().Warn("fence file present under both its names", "repository", repo, "err", err)
+				if f.OnDisowned != nil {
+					f.OnDisowned(ctx, repo)
+				}
+				if f.OnInvalid != nil {
+					f.OnInvalid(ctx, repo, nil, err, false)
+				}
 			case !found:
diff --git a/internal/factory/forge/github.go b/internal/factory/forge/github.go
--- a/internal/factory/forge/github.go
+++ b/internal/factory/forge/github.go
@@ -1933,22 +1933,13 @@ func (g *GitHub) fileAt(ctx context.Context, path, ref string) (string, error) {
 
-// FenceFile is the ownership fence (v2 D7) on the default branch, found false when the repository
-// has none. Any failure other than GitHub's 404 is an error: the caller keeps its last answer.
-func (g *GitHub) FenceFile(ctx context.Context) ([]byte, bool, error) {
-	fc, _, resp, err := g.rest.Repositories.GetContents(ctx, g.owner, g.name, ".github/agent-factory.yaml", nil)
-	if resp != nil && resp.StatusCode == http.StatusNotFound {
-		g.mark(nil)
-		return nil, false, nil
-	}
-	g.mark(err)
-	if err != nil {
-		return nil, false, wrap("read the fence file", err)
-	}
-	if fc == nil {
-		return nil, false, errors.New("forge: the fence file is not a file")
-	}
-	text, err := fc.GetContent()
+// FenceFile is the ownership fence (v2 D7) on the default branch and the name it has there, found
+// false when the repository has none under either. Both names are read at one commit, so a pull
+// request that moves the file is never seen as neither (which disowns the repository) or both.
+// Any failure other than GitHub's 404 is an error: the caller keeps its last answer.
+func (g *GitHub) FenceFile(ctx context.Context) (string, []byte, bool, error) {
+	head, err := g.DefaultBranchHead(ctx)
 	if err != nil {
-		return nil, false, wrap("decode the fence file", err)
+		return "", nil, false, err
 	}
-	return []byte(text), true, nil
+	used, fc, found, err := g.policyAt(ctx, head)
+	return used, fc.Bytes, found, err
 }
```

```diff
diff --git a/internal/factory/coordination/checks.go b/internal/factory/coordination/checks.go
--- a/internal/factory/coordination/checks.go
+++ b/internal/factory/coordination/checks.go
@@ -16,2 +16,3 @@ import (
 	"github.com/Smana/maku/internal/factory/mergepolicy"
+	"github.com/Smana/maku/internal/factory/repopath"
 )
@@ -101,4 +102,11 @@ func (g GitHubChecks) Check(ctx context.Context, cfg *config.Config, actor Actor
 	}
-	text, sha, found, err := f.DefaultBranchFile(ctx, fence.Path)
+	type file struct{ text, sha string }
+	_, got, found, err := repopath.Read(repopath.File, func(p string) (file, bool, error) {
+		text, sha, found, err := f.DefaultBranchFile(ctx, p)
+		return file{text, sha}, found, err
+	})
+	text, sha := got.text, got.sha
 	switch {
+	case errors.Is(err, repopath.ErrBoth):
+		return RepositoryPolicy{}, fmt.Errorf("%w: %w", ErrRepositoryNotOwned, err)
 	case err != nil:
diff --git a/internal/factory/evidence/service.go b/internal/factory/evidence/service.go
--- a/internal/factory/evidence/service.go
+++ b/internal/factory/evidence/service.go
@@ -26,2 +26,3 @@ import (
 	"github.com/Smana/maku/internal/factory/mergepolicy"
+	"github.com/Smana/maku/internal/factory/repopath"
 	"github.com/Smana/maku/internal/factory/resources"
@@ -34,3 +35,3 @@ type Source interface {
 	AnyMerged(ctx context.Context, filter string) (bool, error)
-	FenceFile(ctx context.Context) ([]byte, bool, error)
+	FenceFile(ctx context.Context) (path string, body []byte, found bool, err error)
 	DefaultBranch(ctx context.Context) (string, error)
@@ -38,5 +39,2 @@ type Source interface {
 
-// PolicyPath is the repository file a promotion edits.
-const PolicyPath = ".github/agent-factory.yaml"
-
 // The read's bounds. Lookback is how far back merges are read: the decision index's 180 days.
@@ -163,3 +161,5 @@ type Report struct {
 	// harness profiles a class may reference, and the guardrails it is validated against.
-	File            string            `json:"file,omitempty"`
+	File string `json:"file,omitempty"`
+	// FilePath is the name File has on the default branch, the current one when there is no file.
+	FilePath        string            `json:"filePath"`
 	Policy          *mergepolicy.File `json:"policy,omitempty"`
@@ -268,4 +268,6 @@ type Service struct {
 type head struct {
+	path   string // the policy file's name there
 	body   []byte
 	found  bool
+	both   bool // present under both its names: neither is read
 	branch string
@@ -518,4 +520,3 @@ func readHead(ctx context.Context, src Source, now time.Time) (head, error) {
 	var (
-		body   []byte
-		found  bool
+		h      head
 		branch string
@@ -525,3 +526,6 @@ func readHead(ctx context.Context, src Source, now time.Time) (head, error) {
 		var err error
-		body, found, err = src.FenceFile(gctx)
+		h.path, h.body, h.found, err = src.FenceFile(gctx)
+		if h.both = errors.Is(err, repopath.ErrBoth); h.both {
+			return nil
+		}
 		if err != nil {
@@ -542,7 +546,12 @@ func readHead(ctx context.Context, src Source, now time.Time) (head, error) {
 	}
-	return head{body: body, found: found, branch: branch, readAt: now}, nil
+	h.branch, h.readAt = branch, now
+	return h, nil
 }
 
-// parse is the head's policy file, nil when absent or invalid ("invalid" is then its error).
+// parse is the head's policy file, nil when absent, invalid ("invalid" is then its error) or under
+// both its names.
 func (h head) parse() (*mergepolicy.File, string) {
+	if h.both {
+		return nil, "present under both " + repopath.File + " and " + repopath.OldFile
+	}
 	if !h.found {
@@ -674,2 +683,3 @@ func (s *Service) build(ctx context.Context, cfg *config.Config, rc *config.Repo
 	r.File, r.Policy, r.Factory, r.DefaultBranch = string(h.body), file, cfg.Factory, h.branch
+	r.FilePath = cmp.Or(h.path, repopath.File)
 	r.HarnessProfiles = slices.Sorted(maps.Keys(cfg.HarnessProfiles))
@@ -722,3 +732,3 @@ func (s *Service) build(ctx context.Context, cfg *config.Config, rc *config.Repo
 			}
-			cr.Proposal = &Proposal{Path: PolicyPath, Line: line, File: string(out)}
+			cr.Proposal = &Proposal{Path: h.path, Line: line, File: string(out)}
 		case c.mode != string(mergepolicy.ModeShadow) || c.written != string(mergepolicy.ModeShadow):
@@ -730,3 +740,3 @@ func (s *Service) build(ctx context.Context, cfg *config.Config, rc *config.Repo
 			}
-			cr.Proposal = &Proposal{Path: PolicyPath, Line: line, File: string(out)}
+			cr.Proposal = &Proposal{Path: h.path, Line: line, File: string(out)}
 		}
@@ -871,5 +881,5 @@ func (s *Service) Policy(ctx context.Context, name string) (PolicyReport, error)
 
-// EditURL is GitHub's edit page of repository's policy file on branch.
-func EditURL(repository, branch string) string {
-	return "https://github.com/" + repository + "/edit/" + branch + "/" + PolicyPath
+// EditURL is GitHub's edit page of repository's file at path on branch.
+func EditURL(repository, branch, path string) string {
+	return "https://github.com/" + repository + "/edit/" + branch + "/" + path
 }
diff --git a/internal/factory/policyview/preview.go b/internal/factory/policyview/preview.go
--- a/internal/factory/policyview/preview.go
+++ b/internal/factory/policyview/preview.go
@@ -89,4 +89,4 @@ func Check(cfg *config.Config, rc *config.Repository, rep evidence.Report, file
 	policy := checked.Classes
-	pv := Preview{Valid: true, Proposal: &evidence.Proposal{Path: evidence.PolicyPath, File: file,
-		EditURL: evidence.EditURL(rc.Name, rep.DefaultBranch)}}
+	pv := Preview{Valid: true, Proposal: &evidence.Proposal{Path: rep.FilePath, File: file,
+		EditURL: evidence.EditURL(rc.Name, rep.DefaultBranch, rep.FilePath)}}
 	if old := current(cfg, rep); old != nil {
diff --git a/internal/factory/policyview/timeline.go b/internal/factory/policyview/timeline.go
--- a/internal/factory/policyview/timeline.go
+++ b/internal/factory/policyview/timeline.go
@@ -47,3 +47,4 @@ type Decision struct {
 	Signal string `json:"signal,omitempty"`
-	// CommentURL is the PR comment that holds the record; PolicyURL the policy file's history.
+	// CommentURL is the PR comment that holds the record; PolicyURL the history of .github/, where
+	// the policy file is under either name: a comment does not say which it had then.
 	CommentURL string `json:"commentURL"`
@@ -114,3 +115,3 @@ func Decisions(repository string, pr int, factory string, comments []Comment) Ti
 			CommentURL: fmt.Sprintf("https://github.com/%s/pull/%d#issuecomment-%d", repository, pr, c.ID),
-			PolicyURL:  "https://github.com/" + repository + "/commits/HEAD/.github/agent-factory.yaml"}
+			PolicyURL:  "https://github.com/" + repository + "/commits/HEAD/.github"}
 		if h := event.FindStringSubmatch(c.Body); h != nil {
diff --git a/internal/factory/promote/promote.go b/internal/factory/promote/promote.go
--- a/internal/factory/promote/promote.go
+++ b/internal/factory/promote/promote.go
@@ -25,2 +25,3 @@ import (
 	"github.com/Smana/maku/internal/factory/mergepolicy"
+	"github.com/Smana/maku/internal/factory/repopath"
 	"github.com/Smana/maku/internal/factory/statuswriter"
@@ -369,5 +370,5 @@ func (s *Service) openInRepository(ctx context.Context, cfg *config.Config, rc *
 	}
-	raw, blob, exists, err := git.BranchFile(ctx, evidence.PolicyPath, sha)
+	path, raw, blob, exists, err := policyFile(ctx, git, sha)
 	if err != nil {
-		return Result{}, fmt.Errorf("read %s: %w", evidence.PolicyPath, err)
+		return Result{}, fmt.Errorf("read the policy file: %w", err)
 	}
@@ -411,3 +412,3 @@ func (s *Service) openInRepository(ctx context.Context, cfg *config.Config, rc *
 	}
-	head, err := git.CommitFile(ctx, evidence.PolicyPath, branch, titleFor(rc.Name, req.Class), out, blob)
+	head, err := git.CommitFile(ctx, path, branch, titleFor(rc.Name, req.Class), out, blob)
 	if err != nil {
@@ -421,3 +422,3 @@ func (s *Service) openInRepository(ctx context.Context, cfg *config.Config, rc *
 	held.head = head
-	return s.openPR(ctx, cfg, git, rc, base, c, rep, in, evidence.Proposal{Path: evidence.PolicyPath, Line: line, File: string(out)}, held)
+	return s.openPR(ctx, cfg, git, rc, base, c, rep, in, evidence.Proposal{Path: path, Line: line, File: string(out)}, held)
 }
@@ -502,3 +503,3 @@ func (s *Service) resume(ctx context.Context, cfg *config.Config, git RepoGit, r
 	c evidence.ClassReport, rep evidence.Report, in factoryv1.PromotionIntent) (Result, error) {
-	p := committedProposal(ctx, git, in.Class, in.Head)
+	p := committedProposal(ctx, git, in.Class, in.Head, rep.FilePath)
 	held, err := s.heldFor(rc.Name, in.Class, in.Kind)
@@ -521,11 +522,24 @@ func (s *Service) resume(ctx context.Context, cfg *config.Config, git RepoGit, r
 
+// policyFile is the repository's policy file at one commit, under the name it has there: a
+// promotion edits that name, and a merge is read under it, whichever side of a move they fall on.
+func policyFile(ctx context.Context, git interface {
+	BranchFile(ctx context.Context, path, ref string) (string, string, bool, error)
+}, ref string) (path, text, blob string, found bool, err error) {
+	type file struct{ text, blob string }
+	path, f, found, err := repopath.Read(repopath.File, func(p string) (file, bool, error) {
+		text, blob, found, err := git.BranchFile(ctx, p, ref)
+		return file{text, blob}, found, err
+	})
+	return path, f.text, f.blob, found, err
+}
+
 // committedProposal is the one-line change as the commit maku wrote reads it: the file at head and
-// the line of class's mode in it, or no line when that file cannot be read, never the report's
-// line, which is the base's.
-func committedProposal(ctx context.Context, git RepoGit, class, head string) evidence.Proposal {
-	p := evidence.Proposal{Path: evidence.PolicyPath}
-	raw, _, ok, err := git.BranchFile(ctx, evidence.PolicyPath, head)
+// the line of class's mode in it, or servedAs, the name the default branch has, and no line when
+// that file cannot be read: never the report's line, which is the base's.
+func committedProposal(ctx context.Context, git RepoGit, class, head, servedAs string) evidence.Proposal {
+	path, raw, _, ok, err := policyFile(ctx, git, head)
 	if err != nil || !ok {
-		return p
+		return evidence.Proposal{Path: servedAs}
 	}
+	p := evidence.Proposal{Path: path}
 	p.File = raw
diff --git a/internal/factory/promote/recognize.go b/internal/factory/promote/recognize.go
--- a/internal/factory/promote/recognize.go
+++ b/internal/factory/promote/recognize.go
@@ -459,5 +459,5 @@ func mergedFile(ctx context.Context, f PRForge, pr forge.PR) (string, error) {
 	}
-	raw, _, found, err := f.BranchFile(ctx, evidence.PolicyPath, pr.MergeCommitSHA)
+	_, raw, _, found, err := policyFile(ctx, f, pr.MergeCommitSHA)
 	if err != nil {
-		return "", fmt.Errorf("read %s at the merge commit %s: %w", evidence.PolicyPath, short(pr.MergeCommitSHA), err)
+		return "", fmt.Errorf("read the policy file at the merge commit %s: %w", short(pr.MergeCommitSHA), err)
 	}
```

```diff
diff --git a/internal/app/factory.go b/internal/app/factory.go
--- a/internal/app/factory.go
+++ b/internal/app/factory.go
@@ -520,9 +520,9 @@ func runFactory(ctx context.Context, log *slog.Logger, getenv func(string) strin
 	fenced.OnValid = func(ctx context.Context, repo string, body []byte) {
-		configFiles.RecordValid(ctx, repo, repofiles.FileFence, repofiles.FencePath, repofiles.BlobSHA(body), "")
+		configFiles.RecordValid(ctx, repo, repofiles.FileFence, fenced.File(repo), repofiles.BlobSHA(body), "")
 	}
 	fenced.OnInvalid = func(ctx context.Context, repo string, _ []byte, err error, fallback bool) {
-		configFiles.RecordInvalid(ctx, repo, repofiles.FileFence, repofiles.FencePath, err.Error(), fallback)
+		configFiles.RecordInvalid(ctx, repo, repofiles.FileFence, fenced.File(repo), err.Error(), fallback)
 	}
 	fenced.OnDisowned = func(ctx context.Context, repo string) {
-		configFiles.RecordAbsent(ctx, repo, repofiles.FileFence, repofiles.FencePath)
+		configFiles.RecordAbsent(ctx, repo, repofiles.FileFence, fenced.File(repo))
 	}
@@ -542,5 +542,5 @@ func runFactory(ctx context.Context, log *slog.Logger, getenv func(string) strin
 				if err != nil {
-					configFiles.RecordInvalid(ctx, repo, repofiles.FileMerge, repofiles.FencePath, err.Error(), fallback)
+					configFiles.RecordInvalid(ctx, repo, repofiles.FileMerge, fenced.File(repo), err.Error(), fallback)
 				} else {
-					configFiles.RecordValid(ctx, repo, repofiles.FileMerge, repofiles.FencePath, "", "")
+					configFiles.RecordValid(ctx, repo, repofiles.FileMerge, fenced.File(repo), "", "")
 				}
diff --git a/internal/app/factory_repos.go b/internal/app/factory_repos.go
--- a/internal/app/factory_repos.go
+++ b/internal/app/factory_repos.go
@@ -332,7 +332,8 @@ func (s skillRemover) RemoveSkill(ctx context.Context, repository, name string,
 
-// fenceFile reads repository's fence file through its factory App (contents: read).
-func (c *repoConns) fenceFile(ctx context.Context, repository string) ([]byte, bool, error) {
+// fenceFile reads repository's fence file, and the name it has, through its factory App
+// (contents: read).
+func (c *repoConns) fenceFile(ctx context.Context, repository string) (string, []byte, bool, error) {
 	rc, ok := c.get(repository)
 	if !ok {
-		return nil, false, fmt.Errorf("no GitHub connection for %s", repository)
+		return "", nil, false, fmt.Errorf("no GitHub connection for %s", repository)
 	}
diff --git a/internal/app/factory_status.go b/internal/app/factory_status.go
--- a/internal/app/factory_status.go
+++ b/internal/app/factory_status.go
@@ -23,2 +23,3 @@ import (
 	"github.com/Smana/maku/internal/factory/repofiles"
+	"github.com/Smana/maku/internal/factory/repopath"
 	"github.com/Smana/maku/internal/factory/statuswriter"
@@ -139,3 +140,3 @@ func seedLastValidFromRepositories(ctx context.Context, r client.Reader, ns stri
 			entries = append(entries, e)
-			if lv.Path == repofiles.FencePath {
+			if repopath.IsFile(lv.Path) {
 				fenceBlobSHA = lv.BlobSHA
```

- [ ] **Step 4: Give the remaining fakes the name**

The compiler lists them. Each `FenceFile` or `Read` fake returns `repopath.OldFile` first; `evidence.PolicyPath` becomes `repopath.OldFile`; a hand-built `evidence.Report` sets `FilePath: repopath.OldFile`.

| File | Change |
|---|---|
| `internal/factory/api/evidence_test.go`, `internal/factory/evidence/service_test.go` | the fakes' `FenceFile`; `fakeSource` gains `filePath string` and `fileErr error`, returned as `cmp.Or(f.filePath, repopath.OldFile)` and `f.fileErr` |
| `internal/factory/fence/fence_test.go` | `files` gains `paths map[string]string`, returned as `cmp.Or(f.paths[repo], repopath.OldFile)`; the two inline readers return the name |
| `internal/factory/policyview/policyview_test.go` | `FilePath: repopath.OldFile` in the report |
| `internal/factory/statuswriter/desired_test.go` | `repofiles.FencePath` becomes `repopath.OldFile` |
| `internal/humanapi/policy_test.go` | `evidence.PolicyPath` becomes `repopath.OldFile`, four times |

- [ ] **Step 5: Run the packages, then commit**

Run: `go vet ./... && go test -race -count=1 ./internal/factory/{fence,forge,evidence,promote,policyview,coordination,statuswriter}/`
Expected: every line `ok`. No expectation about the old name changed.

```bash
git add internal
git commit -m "feat(factory): read .github/maku.yaml or its former name, never both"
```

## Task 7: steering notes, upkeep prompts, lint and the config check

**Files:**
- Modify: `internal/factory/steering/steering.go`, `internal/factory/upkeep/prompt.go`, `internal/factory/repofiles/{repofiles,tracker}.go`, `internal/factory/codify/codify.go`, `internal/factory/reconciler/{scope,configcheck,skillrequest}.go`, `internal/factory/api/{routines,server}.go`, `internal/chat/slack/upkeep.go`, `internal/app/maku_repo_lint.go`, `internal/app/factory.go`
- Test: create `internal/factory/repofiles/move_test.go`; modify the tests named in step 4

**Interfaces:**
- Consumes: `repopath`, `(*Fence).File` (Task 6).
- Produces: `steering.Path` and `upkeep.PromptPath` answer the **current** name; `upkeep.ReadPrompt(ctx, reader, path) (used, text, sha string, found bool, err error)`; `repofiles.CodeBothNames`; `api.Server.PolicyFile func(repository string) string`.

- [ ] **Step 1: Write the failing test**

`internal/factory/repofiles/move_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package repofiles

import (
	"slices"
	"strings"
	"testing"
)

const (
	oldFence, newFence = ".github/agent-factory.yaml", ".github/maku.yaml"
	oldNote, newNote   = ".github/agent-factory/steering/docs.md", ".github/maku/steering/docs.md"
	oldAsk, newAsk     = ".github/agent-factory/upkeep/x.md", ".github/maku/upkeep/x.md"
	fenceBody          = "factory: prod\ncapabilities:\n  - payments-health-v1\n"
	noteBody           = "## Verify\n- x\n"
)

func tree(pairs ...string) map[string][]byte {
	out := map[string][]byte{}
	for i := 0; i < len(pairs); i += 2 {
		out[pairs[i]] = []byte(pairs[i+1])
	}
	return out
}

// Every factory file is one, and validated, under either name, and a file under both is a finding
// that names the two.
func TestBothNamesAreFactoryFiles(t *testing.T) {
	for _, p := range []string{oldFence, newFence, oldNote, newNote, oldAsk, newAsk, ChecksPath} {
		if !IsFactoryPath(p) {
			t.Errorf("IsFactoryPath(%s) = false", p)
		}
		if p != ChecksPath && len(Lint(tree(p, "\x01"), nil)) == 0 {
			t.Errorf("%s is not validated", p)
		}
	}
	for name, c := range map[string]struct {
		files map[string][]byte
		both  []string // the paths of the both_names findings
	}{
		"the old names":             {files: tree(oldFence, fenceBody, oldNote, noteBody, oldAsk, noteBody)},
		"the new names":             {files: tree(newFence, fenceBody, newNote, noteBody, newAsk, noteBody)},
		"a file moved, a note not":  {files: tree(newFence, fenceBody, oldNote, noteBody)},
		"the file under both":       {files: tree(oldFence, fenceBody, newFence, fenceBody), both: []string{newFence}},
		"a note and a prompt twice": {files: tree(oldNote, noteBody, newNote, noteBody, oldAsk, noteBody, newAsk, noteBody), both: []string{newNote, newAsk}},
	} {
		t.Run(name, func(t *testing.T) {
			var both []string
			for _, f := range Lint(c.files, nil) {
				if f.Code != CodeBothNames {
					t.Errorf("finding %+v", f)
				}
				if !strings.Contains(f.Message, newFence[:len(".github/maku")]) || !strings.Contains(f.Message, ".github/agent-factory") {
					t.Errorf("the message does not name both files: %s", f.Message)
				}
				both = append(both, f.Path)
			}
			if !slices.Equal(both, c.both) {
				t.Fatalf("both_names %q, want %q", both, c.both)
			}
		})
	}
}

// git mv is no change; move and edit is the edit; adding the second name is losing the file.
func TestDiffAcrossTheMove(t *testing.T) {
	was := tree(oldFence, fenceBody, oldNote, noteBody, oldAsk, noteBody)
	for name, c := range map[string]struct {
		head map[string][]byte
		want []ChangeKind
	}{
		"moved unchanged":        {tree(newFence, fenceBody, newNote, noteBody, newAsk, noteBody), nil},
		"moved to another owner": {tree(newFence, strings.Replace(fenceBody, "prod", "other", 1), newNote, noteBody), []ChangeKind{ChangeOwnershipMoved}},
		"moved without a note":   {tree(newFence, fenceBody), []ChangeKind{ChangeSteeringRemoved}},
		"both names":             {tree(oldFence, fenceBody, newFence, fenceBody, oldNote, noteBody), []ChangeKind{ChangeOwnershipLost, ChangeCapabilityRemoved}},
	} {
		t.Run(name, func(t *testing.T) {
			var got []ChangeKind
			for _, ch := range Diff(was, c.head) {
				got = append(got, ch.Kind)
			}
			if !slices.Equal(got, c.want) {
				t.Fatalf("changes %v, want %v", got, c.want)
			}
		})
	}
}

// What was last valid under the old name is still the fallback after the move, and one file never
// takes two of the 64 entries.
func TestTheTrackerFollowsAMove(t *testing.T) {
	tr := &Tracker{}
	ctx := t.Context()
	tr.Seed("acme/app", []LastValid{{Path: oldNote, BlobSHA: "b1"}})
	if lv, ok := tr.LastValid("acme/app", newNote); !ok || lv.BlobSHA != "b1" {
		t.Fatalf("after a restart on the old name: %+v %v", lv, ok)
	}
	tr.RecordInvalid(ctx, "acme/app", FileSteering, oldNote, "bad", true)
	tr.RecordValid(ctx, "acme/app", FileSteering, newNote, "b1", "")
	if got := tr.LastValidList("acme/app"); len(got) != 1 || got[0].Path != newNote {
		t.Fatalf("lastValid %+v", got)
	}
	if got := tr.Invalid("acme/app"); len(got) != 0 {
		t.Fatalf("the old name's finding lingers: %+v", got)
	}
	tr.RecordValid(ctx, "acme/app", FileFence, oldFence, "f1", "")
	tr.RecordAbsent(ctx, "acme/app", FileFence, newFence)
	if _, ok := tr.LastValid("acme/app", oldFence); ok {
		t.Fatal("a removed fence keeps its last valid owner across a restart")
	}
}
```

- [ ] **Step 2: Run it**

Run: `go test -race -count=1 -run 'BothNames|AcrossTheMove|FollowsAMove' ./internal/factory/repofiles/`
Expected: the build fails on `CodeBothNames`.

- [ ] **Step 3: Read through `repopath.Read`**

The tracker is keyed by the current name, so the last valid content survives a move. `touchedFactoryPaths` adds a file's other name: a pull request that adds `.github/maku.yaml` beside the old file touches one path and breaks both. Codify edits the note where it is, and creates a new one under the new directory.

```diff
diff --git a/internal/factory/repofiles/repofiles.go b/internal/factory/repofiles/repofiles.go
--- a/internal/factory/repofiles/repofiles.go
+++ b/internal/factory/repofiles/repofiles.go
@@ -3,5 +3,5 @@
 // Package repofiles validates the factory configuration files a repository keeps on its default
-// branch: the ownership fence (.github/agent-factory.yaml), sandbox checks
-// (.github/agent-checks.yaml), steering notes (.github/agent-factory/steering/<class>.md), and
-// upkeep routine prompts (.github/agent-factory/upkeep/<name>.md).
+// branch: the ownership fence (.github/maku.yaml), sandbox checks (.github/agent-checks.yaml),
+// steering notes (.github/maku/steering/<class>.md), and upkeep routine prompts
+// (.github/maku/upkeep/<name>.md), and the names three of them had before (repopath).
 //
@@ -27,2 +27,3 @@ import (
 	"github.com/Smana/maku/internal/factory/mergepolicy"
+	"github.com/Smana/maku/internal/factory/repopath"
 	"github.com/Smana/maku/internal/factory/steering"
@@ -32,5 +33,2 @@ import (
 
-// FencePath is the repository's ownership fence file.
-const FencePath = fence.Path
-
 // Code is the closed set of finding codes returned by Lint.
@@ -51,2 +49,3 @@ const (
 	CodePathInvalid         Code = "path_invalid"
+	CodeBothNames           Code = "both_names"
 )
@@ -86,2 +85,24 @@ type Change struct {
 
+// The directories of notes and prompts, under their current names.
+const (
+	steeringDir = repopath.Dir + "steering/"
+	upkeepDir   = repopath.Dir + "upkeep/"
+)
+
+// current is files under their current names: a move from an old name is then no change at all. A
+// file under both names is dropped, as the factory reads neither.
+func current(files map[string][]byte) map[string][]byte {
+	out := make(map[string][]byte, len(files))
+	for p, raw := range files {
+		if _, both := files[repopath.Old(p)]; both && repopath.Old(p) != p {
+			continue
+		}
+		if _, both := files[repopath.Current(p)]; both && repopath.Current(p) != p {
+			continue
+		}
+		out[repopath.Current(p)] = raw
+	}
+	return out
+}
+
 // IsFactoryPath reports whether path (slash-separated, repository-relative) is a factory-managed
@@ -90,6 +111,5 @@ func IsFactoryPath(p string) bool {
 	p = filepath.ToSlash(p)
-	return p == FencePath ||
-		p == ChecksPath ||
-		strings.HasPrefix(p, steering.Dir) ||
-		strings.HasPrefix(p, upkeep.PromptDir)
+	return p == ChecksPath || repopath.IsFile(p) ||
+		strings.HasPrefix(repopath.Current(p), steeringDir) ||
+		strings.HasPrefix(repopath.Current(p), upkeepDir)
 }
@@ -103,4 +123,7 @@ func Lint(files map[string][]byte, _ map[string][]byte) []Finding {
 		raw := files[p]
-		switch {
-		case p == FencePath:
+		if _, both := files[repopath.Old(p)]; both && repopath.Old(p) != p {
+			findings = append(findings, Finding{Path: p, Code: CodeBothNames, Message: repopath.Both(p).Error()})
+		}
+		switch cur := repopath.Current(p); {
+		case repopath.IsFile(p):
 			findings = append(findings, lintFence(p, raw)...)
@@ -108,5 +131,5 @@ func Lint(files map[string][]byte, _ map[string][]byte) []Finding {
 			findings = append(findings, lintChecks(p, raw)...)
-		case strings.HasPrefix(p, steering.Dir):
+		case strings.HasPrefix(cur, steeringDir):
 			findings = append(findings, lintSteering(p, raw)...)
-		case strings.HasPrefix(p, upkeep.PromptDir):
+		case strings.HasPrefix(cur, upkeepDir):
 			findings = append(findings, lintUpkeep(p, raw)...)
@@ -218,5 +241,5 @@ func lintChecks(path string, raw []byte) []Finding {
 func lintSteering(path string, raw []byte) []Finding {
-	rel := strings.TrimPrefix(path, steering.Dir)
+	rel := strings.TrimPrefix(repopath.Current(path), steeringDir)
 	name, ok := strings.CutSuffix(rel, ".md")
-	if !ok || strings.Contains(name, "/") || steering.Path(name) != path {
+	if !ok || strings.Contains(name, "/") || steering.Path(name) != repopath.Current(path) {
 		return []Finding{{
@@ -239,5 +262,5 @@ func lintSteering(path string, raw []byte) []Finding {
 func lintUpkeep(path string, raw []byte) []Finding {
-	rel := strings.TrimPrefix(path, upkeep.PromptDir)
+	rel := strings.TrimPrefix(repopath.Current(path), upkeepDir)
 	name, ok := strings.CutSuffix(rel, ".md")
-	if !ok || strings.Contains(name, "/") || upkeep.PromptPath(name) != path {
+	if !ok || strings.Contains(name, "/") || upkeep.PromptPath(name) != repopath.Current(path) {
 		return []Finding{{
@@ -260,6 +283,8 @@ func lintUpkeep(path string, raw []byte) []Finding {
 // Diff summarizes semantic changes between base and head factory files: ownership transitions,
-// steering notes added or removed, checks steps added or removed, and definedBy changes.
+// steering notes added or removed, checks steps added or removed, and definedBy changes. A file
+// that only moved from its old name to its current one is no change.
 func Diff(base, head map[string][]byte) []Change {
+	base, head = current(base), current(head)
 	var changes []Change
-	changes = append(changes, diffFence(base[FencePath], head[FencePath])...)
+	changes = append(changes, diffFence(base[repopath.File], head[repopath.File])...)
 	changes = append(changes, diffSteering(base, head)...)
@@ -281,3 +306,3 @@ func diffFence(baseRaw, headRaw []byte) []Change {
 		out = append(out, Change{
-			Path:    FencePath,
+			Path:    repopath.File,
 			Kind:    ChangeOwnershipGained,
@@ -287,3 +312,3 @@ func diffFence(baseRaw, headRaw []byte) []Change {
 		out = append(out, Change{
-			Path:    FencePath,
+			Path:    repopath.File,
 			Kind:    ChangeOwnershipLost,
@@ -293,3 +318,3 @@ func diffFence(baseRaw, headRaw []byte) []Change {
 		out = append(out, Change{
-			Path:    FencePath,
+			Path:    repopath.File,
 			Kind:    ChangeOwnershipMoved,
@@ -316,3 +341,3 @@ func diffFence(baseRaw, headRaw []byte) []Change {
 			out = append(out, Change{
-				Path:    FencePath,
+				Path:    repopath.File,
 				Kind:    ChangeCapabilityAdded,
@@ -325,3 +350,3 @@ func diffFence(baseRaw, headRaw []byte) []Change {
 			out = append(out, Change{
-				Path:    FencePath,
+				Path:    repopath.File,
 				Kind:    ChangeCapabilityRemoved,
@@ -341,3 +366,3 @@ func diffSteering(base, head map[string][]byte) []Change {
 			out = append(out, Change{
-				Path:    steering.Dir + c + ".md",
+				Path:    steeringDir + c + ".md",
 				Kind:    ChangeSteeringAdded,
@@ -350,3 +375,3 @@ func diffSteering(base, head map[string][]byte) []Change {
 			out = append(out, Change{
-				Path:    steering.Dir + c + ".md",
+				Path:    steeringDir + c + ".md",
 				Kind:    ChangeSteeringRemoved,
@@ -362,6 +387,6 @@ func steeringClasses(files map[string][]byte) map[string]bool {
 	for p := range files {
-		if !strings.HasPrefix(p, steering.Dir) {
+		if !strings.HasPrefix(p, steeringDir) {
 			continue
 		}
-		rel := strings.TrimPrefix(p, steering.Dir)
+		rel := strings.TrimPrefix(p, steeringDir)
 		if name, ok := strings.CutSuffix(rel, ".md"); ok && steering.Path(name) == p {
@@ -455,3 +480,3 @@ func CollectDir(dir string) (map[string][]byte, error) {
 	files := map[string][]byte{}
-	for _, p := range []string{FencePath, ChecksPath} {
+	for _, p := range []string{repopath.File, repopath.OldFile, ChecksPath} {
 		raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p))) //nolint:gosec // repository checkout dir chosen by caller
@@ -465,3 +490,3 @@ func CollectDir(dir string) (map[string][]byte, error) {
 	}
-	for _, sub := range []string{steering.Dir, upkeep.PromptDir} {
+	for _, sub := range []string{steeringDir, upkeepDir, repopath.Old(steeringDir), repopath.Old(upkeepDir)} {
 		entries, err := os.ReadDir(filepath.Join(dir, filepath.FromSlash(sub)))
diff --git a/internal/factory/repofiles/tracker.go b/internal/factory/repofiles/tracker.go
--- a/internal/factory/repofiles/tracker.go
+++ b/internal/factory/repofiles/tracker.go
@@ -16,2 +16,4 @@ import (
 	"unicode/utf8"
+
+	"github.com/Smana/maku/internal/factory/repopath"
 )
@@ -61,3 +63,5 @@ type Tracker struct {
 
-	mu        sync.RWMutex
+	mu sync.RWMutex
+	// Both maps are keyed by a file's current name (repopath.Current), so what was recorded under
+	// the old name still answers after a move; the entries keep the name that was read.
 	lastValid map[string]map[string]LastValid    // lower(repo) -> path -> LastValid
@@ -120,3 +124,3 @@ func (t *Tracker) Seed(repository string, entries []LastValid) {
 		}
-		if _, exists := t.lastValid[key][p]; exists {
+		if _, exists := t.lastValid[key][repopath.Current(p)]; exists {
 			continue
@@ -124,3 +128,3 @@ func (t *Tracker) Seed(repository string, entries []LastValid) {
 		e.Path = p
-		t.lastValid[key][p] = e
+		t.lastValid[key][repopath.Current(p)] = e
 	}
@@ -133,3 +137,3 @@ func (t *Tracker) RecordValid(ctx context.Context, repository, category, path, b
 	p := filepath.ToSlash(path)
-	invKey := category + "\x00" + p
+	invKey := category + "\x00" + repopath.Current(p)
 	now := t.now()
@@ -148,3 +152,3 @@ func (t *Tracker) RecordValid(ctx context.Context, repository, category, path, b
 		}
-		prev, hadPrev := t.lastValid[key][p]
+		prev, hadPrev := t.lastValid[key][repopath.Current(p)]
 		next := LastValid{
@@ -158,4 +162,4 @@ func (t *Tracker) RecordValid(ctx context.Context, repository, category, path, b
 		}
-		if !hadPrev || prev.BlobSHA != next.BlobSHA || prev.Commit != next.Commit {
-			t.lastValid[key][p] = next
+		if !hadPrev || prev.Path != next.Path || prev.BlobSHA != next.BlobSHA || prev.Commit != next.Commit {
+			t.lastValid[key][repopath.Current(p)] = next
 			changed = true
@@ -185,3 +189,3 @@ func (t *Tracker) RecordAbsent(ctx context.Context, repository, category, path s
 	p := filepath.ToSlash(path)
-	invKey := category + "\x00" + p
+	invKey := category + "\x00" + repopath.Current(p)
 
@@ -201,4 +205,4 @@ func (t *Tracker) RecordAbsent(ctx context.Context, repository, category, path s
 		if m := t.lastValid[key]; m != nil {
-			if _, had := m[p]; had {
-				delete(m, p)
+			if _, had := m[repopath.Current(p)]; had {
+				delete(m, repopath.Current(p))
 				changed = true
@@ -222,3 +226,3 @@ func (t *Tracker) RecordInvalid(ctx context.Context, repository, category, path,
 	p := filepath.ToSlash(path)
-	invKey := category + "\x00" + p
+	invKey := category + "\x00" + repopath.Current(p)
 	entry := InvalidEntry{
@@ -263,3 +267,3 @@ func (t *Tracker) LastValid(repository, path string) (LastValid, bool) {
 	defer t.mu.RUnlock()
-	lv, ok := t.lastValid[key][p]
+	lv, ok := t.lastValid[key][repopath.Current(p)]
 	return lv, ok
diff --git a/internal/factory/steering/steering.go b/internal/factory/steering/steering.go
--- a/internal/factory/steering/steering.go
+++ b/internal/factory/steering/steering.go
@@ -15,2 +15,4 @@ import (
 	"unicode/utf8"
+
+	"github.com/Smana/maku/internal/factory/repopath"
 )
@@ -24,8 +26,6 @@ const (
 
-// Dir is the directory the notes live in.
-const Dir = ".github/agent-factory/steering/"
-
 var className = regexp.MustCompile(`^[a-z0-9-]+$`)
 
-// Path is class's note in the repository it describes, "" for a class that is not a name
+// Path is class's note in the repository it describes, under its current name (read it through
+// repopath.Read), "" for a class that is not a name
 // ([a-z0-9-]+): a "/" or ".." must never reach another file. Callers read "" as no note.
@@ -35,3 +35,3 @@ func Path(class string) string {
 	}
-	return Dir + class + ".md"
+	return repopath.Dir + "steering/" + class + ".md"
 }
diff --git a/internal/factory/upkeep/prompt.go b/internal/factory/upkeep/prompt.go
--- a/internal/factory/upkeep/prompt.go
+++ b/internal/factory/upkeep/prompt.go
@@ -22,4 +22,2 @@ import (
 const (
-	// PromptDir is the default-branch directory holding repo-owned routine prompts.
-	PromptDir = ".github/agent-factory/upkeep/"
 	// SkillsDir is the default-branch directory holding open-format Agent Skills.
@@ -56,3 +54,3 @@ type LoadedPrompt struct {
 	Source       string // "repo" or "routine"
-	Path         string // PromptPath(routine) when Source == "repo", else ""
+	Path         string // the prompt's path on the default branch when Source == "repo", else ""
 	PromptText   string
@@ -61,3 +59,4 @@ type LoadedPrompt struct {
 
-// PromptPath returns routine's repo-owned prompt path, or "" if routine is not a valid name.
+// PromptPath returns routine's repo-owned prompt path under its current name (read it through
+// ReadPrompt), or "" if routine is not a valid name.
 func PromptPath(routine string) string {
@@ -66,3 +65,3 @@ func PromptPath(routine string) string {
 	}
-	return PromptDir + routine + ".md"
+	return repopath.Dir + "upkeep/" + routine + ".md"
 }
@@ -162,2 +161,16 @@ func IsProtectedPath(path string, boundSkills []string) bool {
 
+// ReadPrompt reads the prompt at path through reader, under the one of its two names the default
+// branch has. Both at once is ErrPromptInvalid: neither is run.
+func ReadPrompt(ctx context.Context, reader DefaultBranchReader, path string) (used, text, sha string, found bool, err error) {
+	type file struct{ text, sha string }
+	used, f, found, err := repopath.Read(path, func(p string) (file, bool, error) {
+		text, sha, found, err := reader.DefaultBranchFile(ctx, p)
+		return file{text, sha}, found, err
+	})
+	if errors.Is(err, repopath.ErrBoth) || errors.Is(err, forge.ErrNotAFile) {
+		err = fmt.Errorf("%w: %w", ErrPromptInvalid, err)
+	}
+	return used, f.text, f.sha, found, err
+}
+
 // LoadPrompt loads rt's prompt (defaulting to rt.DefaultPrompt only when the repo file is absent)
@@ -179,6 +192,3 @@ func LoadPrompt(ctx context.Context, reader DefaultBranchReader, _ string, rt co
 		}
-		text, blobSHA, found, err := reader.DefaultBranchFile(ctx, p)
-		if errors.Is(err, forge.ErrNotAFile) {
-			return LoadedPrompt{}, fmt.Errorf("%w: %w", ErrPromptInvalid, err)
-		}
+		used, text, blobSHA, found, err := ReadPrompt(ctx, reader, p)
 		if err != nil {
@@ -191,3 +201,3 @@ func LoadPrompt(ctx context.Context, reader DefaultBranchReader, _ string, rt co
 			out.Source = "repo"
-			out.Path = p
+			out.Path = used
 			out.PromptText = text
```

```diff
diff --git a/internal/app/factory.go b/internal/app/factory.go
--- a/internal/app/factory.go
+++ b/internal/app/factory.go
@@ -1029,2 +1029,3 @@ func runFactory(ctx context.Context, log *slog.Logger, getenv func(string) strin
 	apiSrv.ConfigKick = src.Kick
+	apiSrv.PolicyFile = fenced.File
 	apiSrv.RoutinePrompts = func(repo string) upkeep.DefaultBranchReader {
diff --git a/internal/app/maku_repo_lint.go b/internal/app/maku_repo_lint.go
--- a/internal/app/maku_repo_lint.go
+++ b/internal/app/maku_repo_lint.go
@@ -15,4 +15,3 @@ import (
 	"github.com/Smana/maku/internal/factory/repofiles"
-	"github.com/Smana/maku/internal/factory/steering"
-	"github.com/Smana/maku/internal/factory/upkeep"
+	"github.com/Smana/maku/internal/factory/repopath"
 	"github.com/Smana/maku/internal/maku"
@@ -120,6 +119,4 @@ func collectGitRef(ctx context.Context, dir, ref string) (map[string][]byte, err
 	ls, err := gitOutput(ctx, dir, "ls-tree", "-r", "--name-only", ref, "--",
-		repofiles.FencePath,
-		repofiles.ChecksPath,
-		strings.TrimSuffix(steering.Dir, "/"),
-		strings.TrimSuffix(upkeep.PromptDir, "/"),
+		repopath.File, repopath.OldFile, repofiles.ChecksPath,
+		strings.TrimSuffix(repopath.Dir, "/"), strings.TrimSuffix(repopath.OldDir, "/"),
 	)
diff --git a/internal/chat/slack/upkeep.go b/internal/chat/slack/upkeep.go
--- a/internal/chat/slack/upkeep.go
+++ b/internal/chat/slack/upkeep.go
@@ -9,3 +9,2 @@ import (
 	"maps"
-	"net/url"
 	"slices"
@@ -144,5 +143,5 @@ func (a *App) deliverRoutinePaused(ctx context.Context, e webhook.Event) string
 	reason := webhook.Clip("reason", e.Reason)
-	promptURL := "https://github.com/" + e.Repo + "/edit/main/.github/agent-factory/upkeep/" + url.PathEscape(e.Routine) + ".md"
-	text := fmt.Sprintf("[%s] %s — Routine paused (%s). Tune prompt: <%s|.github/agent-factory/upkeep/%s.md>",
-		e.Routine, slackText(e.Repo), reason, promptURL, e.Routine)
+	// The event names no file, and the prompt may be under either of its directory's names.
+	text := fmt.Sprintf("[%s] %s — Routine paused (%s). Tune prompt: <https://github.com/%s/tree/HEAD/.github|%s.md under .github/>",
+		e.Routine, slackText(e.Repo), reason, e.Repo, e.Routine)
 	for _, chID := range channels {
diff --git a/internal/factory/api/routines.go b/internal/factory/api/routines.go
--- a/internal/factory/api/routines.go
+++ b/internal/factory/api/routines.go
@@ -16,3 +16,2 @@ import (
 	"net/http"
-	"net/url"
 	"slices"
@@ -33,2 +32,3 @@ import (
 	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/repopath"
 	"github.com/Smana/maku/internal/factory/resources"
@@ -383,2 +383,3 @@ func (s *Server) listRoutines(w http.ResponseWriter, r *http.Request) {
 			ov, _ := buildRoutineOverview(cfg, rc, rr, repoStates[name], tasks, canWrite, now)
+			ov.PromptEditURL = s.promptEditURL(rc.Name, rr.Name)
 			out = append(out, ov)
@@ -555,2 +556,3 @@ func (s *Server) getRoutine(w http.ResponseWriter, r *http.Request) {
 	ov, sortedTasks := buildRoutineOverview(cfg, rc, rr, st, tasks, canWrite, now)
+	ov.PromptEditURL = s.promptEditURL(rc.Name, rr.Name)
 
@@ -605,4 +607,7 @@ func (s *Server) getRoutine(w http.ResponseWriter, r *http.Request) {
 			reader := s.cachedPromptReader(repo, rawReader)
-			if text, blobSHA, found, err := reader.DefaultBranchFile(r.Context(), promptPath); err == nil {
-				promptExists = &found
+			if used, text, blobSHA, found, err := upkeep.ReadPrompt(r.Context(), reader, promptPath); err == nil {
+				promptPath, promptExists = used, &found
+				if found {
+					ov.PromptEditURL = promptURL(repo, used)
+				}
 				if found && utf8.ValidString(text) && len(text) <= upkeep.MaxPromptBytes {
@@ -1519,3 +1524,3 @@ func buildRoutineOverview(cfg *config.Config, rc *config.Repository, rr config.R
 		USDPerMerged:      usdPerMerged,
-		PromptEditURL:     "https://github.com/" + repo + "/edit/main/.github/agent-factory/upkeep/" + url.PathEscape(rr.Name) + ".md",
+		PromptEditURL:     promptURL(repo, upkeep.PromptPath(rr.Name)),
 		PromptSHA:         promptSHA,
@@ -1528,2 +1533,15 @@ func buildRoutineOverview(cfg *config.Config, rc *config.Repository, rr config.R
 
+// promptEditURL is GitHub's edit page of routine's prompt in repo, unread: beside the ownership file.
+func (s *Server) promptEditURL(repo, routine string) string {
+	p := upkeep.PromptPath(routine)
+	if s.PolicyFile != nil && s.PolicyFile(repo) == repopath.OldFile {
+		p = repopath.Old(p)
+	}
+	return promptURL(repo, p)
+}
+
+func promptURL(repo, path string) string {
+	return "https://github.com/" + repo + "/edit/main/" + path
+}
+
 func taskBucketTime(t *factoryv1.Task) time.Time {
diff --git a/internal/factory/api/server.go b/internal/factory/api/server.go
--- a/internal/factory/api/server.go
+++ b/internal/factory/api/server.go
@@ -193,2 +193,5 @@ type Server struct {
 	ConfigKick func()
+	// PolicyFile is the name a repository's ownership file has (fence.File): a prompt not read is
+	// linked under the directory of the same generation. Nil links the current name.
+	PolicyFile func(repository string) string
 	// RoutinePrompts reads a repository's default branch for best-effort prompt checks on detail views.
diff --git a/internal/factory/codify/codify.go b/internal/factory/codify/codify.go
--- a/internal/factory/codify/codify.go
+++ b/internal/factory/codify/codify.go
@@ -14,2 +14,3 @@ import (
 	"github.com/Smana/maku/internal/factory/promote"
+	"github.com/Smana/maku/internal/factory/repopath"
 	"github.com/Smana/maku/internal/factory/steering"
@@ -85,3 +86,8 @@ func (s *Service) Open(ctx context.Context, repository, class, lessonID, text st
 	}
-	raw, blob, found, err := git.BranchFile(ctx, notePath, base)
+	type note struct{ text, blob string }
+	notePath, got, found, err := repopath.Read(notePath, func(p string) (note, bool, error) {
+		text, blob, found, err := git.BranchFile(ctx, p, base)
+		return note{text, blob}, found, err
+	})
+	raw, blob := got.text, got.blob
 	if err != nil {
diff --git a/internal/factory/reconciler/configcheck.go b/internal/factory/reconciler/configcheck.go
--- a/internal/factory/reconciler/configcheck.go
+++ b/internal/factory/reconciler/configcheck.go
@@ -20,2 +20,3 @@ import (
 	"github.com/Smana/maku/internal/factory/repofiles"
+	"github.com/Smana/maku/internal/factory/repopath"
 	"github.com/Smana/maku/internal/redact"
@@ -265,7 +266,11 @@ func touchedFactoryPaths(patches []forge.FilePatch) []string {
 	for _, fp := range patches {
-		if fp.Path != "" && repofiles.IsFactoryPath(fp.Path) {
-			set[fp.Path] = struct{}{}
-		}
-		if fp.Previous != "" && repofiles.IsFactoryPath(fp.Previous) {
-			set[fp.Previous] = struct{}{}
+		for _, p := range []string{fp.Path, fp.Previous} {
+			if p == "" || !repofiles.IsFactoryPath(p) {
+				continue
+			}
+			// Its other name too: a pull request that adds one beside the other touches one alone.
+			set[p], set[repopath.Current(p)] = struct{}{}, struct{}{}
+			if old := repopath.Old(p); old != "" {
+				set[old] = struct{}{}
+			}
 		}
diff --git a/internal/factory/reconciler/scope.go b/internal/factory/reconciler/scope.go
--- a/internal/factory/reconciler/scope.go
+++ b/internal/factory/reconciler/scope.go
@@ -16,2 +16,3 @@ import (
 	"github.com/Smana/maku/internal/factory/repofiles"
+	"github.com/Smana/maku/internal/factory/repopath"
 	"github.com/Smana/maku/internal/factory/steering"
@@ -44,4 +45,10 @@ func (r *Reconciler) scopeAtTriage(ctx context.Context, t *v1alpha1.Task) error
 	}
-	text, sha, found, err := r.gh(ctx).DefaultBranchFile(ctx, path)
-	if err != nil && !errors.Is(err, forge.ErrNotAFile) {
+	type note struct{ text, sha string }
+	path, got, found, err := repopath.Read(path, func(p string) (note, bool, error) {
+		text, sha, found, err := r.gh(ctx).DefaultBranchFile(ctx, p)
+		return note{text, sha}, found, err
+	})
+	text, sha := got.text, got.sha
+	unusable := errors.Is(err, forge.ErrNotAFile) || errors.Is(err, repopath.ErrBoth)
+	if err != nil && !unusable {
 		return err
@@ -50,3 +57,3 @@ func (r *Reconciler) scopeAtTriage(ctx context.Context, t *v1alpha1.Task) error
 	switch verr := steering.Validate(text); {
-	case errors.Is(err, forge.ErrNotAFile): // never readable: retrying cannot help (SC4)
+	case unusable: // never readable, or under both names: retrying cannot help (SC4)
 		read = "invalid"
@@ -141,5 +148,6 @@ func (r *Reconciler) hydrateRoutinePrompt(ctx context.Context, t *v1alpha1.Task)
 		}
-		text, sha, found, err := r.gh(ctx).DefaultBranchFile(ctx, p)
+		// The path the task was given at intake may have moved since.
+		p, text, sha, found, err := upkeep.ReadPrompt(ctx, r.gh(ctx), p)
 		switch {
-		case errors.Is(err, forge.ErrNotAFile):
+		case errors.Is(err, upkeep.ErrPromptInvalid):
 			if fbText, fbSHA, ok := r.tryUpkeepFallback(ctx, t.Spec.Repository, p, err.Error()); ok {
@@ -148,3 +156,3 @@ func (r *Reconciler) hydrateRoutinePrompt(ctx context.Context, t *v1alpha1.Task)
 			}
-			return RoutinePrompt{}, fmt.Errorf("%w: %w", upkeep.ErrPromptInvalid, err)
+			return RoutinePrompt{}, err
 		case err != nil:
```

In `internal/factory/reconciler/skillrequest.go`, the brief's list of what to read first names both directories. Make the same change in `skillrequest_test.go`'s expected brief:

```diff
-	".github/agent-factory/steering/). The skill holds what a run could not find there, and points to the rest by path.\n" +
+	".github/maku/steering/ or .github/agent-factory/steering/). The skill holds what a run could not find there, and points to the rest by path.\n" +
```

- [ ] **Step 4: Update the expectations that changed on purpose**

| File | Change |
|---|---|
| `steering_test.go`, `upkeep/prompt_test.go` | `Path("docs-links")` is `.github/maku/steering/docs-links.md`; `PromptPath("dead-code")` is `.github/maku/upkeep/dead-code.md` |
| `api/routines_test.go` | an unread prompt links to `.github/maku/upkeep/dead-links.md`; `DefaultBranchFile calls` is 2 for the first read, 2 within the TTL, 4 after it: one read under each name |
| `codify/codify_test.go` | the fake git answers its note only at `cmp.Or(f.notePath, ".github/agent-factory/steering/docs.md")`; a **new** note is created at `.github/maku/steering/docs.md` |
| `chat/slack/upkeep_test.go` | the link is `https://github.com/Smana/ai-native-ref/tree/HEAD/.github` |
| `repofiles_test.go`, `tracker_test.go`, `schemas/schemas_test.go` | `FencePath` becomes `repopath.OldFile` |
| `reconciler/arm_test.go` | `steering.Dir + "docs.md"` becomes `repopath.OldDir + "steering/docs.md"` |

- [ ] **Step 5: Run the packages, then commit**

Run: `go vet ./... && go test -race -count=1 ./internal/factory/{repofiles,steering,upkeep,codify,api}/ ./internal/chat/slack/ ./schemas/`, then `go test -race -count=1 ./internal/factory/reconciler/`
Expected: every line `ok`.

```bash
git add internal schemas
git commit -m "feat(factory): read steering notes and upkeep prompts under either directory"
```

## Task 8: the CLI's check, the test forge, and no constant left

**Files:**
- Modify: `internal/app/maku_repo_check.go`, `internal/install/repo.go`, `internal/factory/fence/fence.go`, `hack/e2e-stub/issues.go`, `charts/agent-factory/tests/lessons.sh`
- Test: `internal/app/maku_repo_check_test.go`, `maku_repo_test.go`, `internal/install/repo_test.go`, `hack/e2e-stub/pulls_test.go`, `hack/e2e/routines_drill_test.go`

**Interfaces:**
- Consumes: `repopath.Read`. Produces: nothing; `fence.Path` is gone.

- [ ] **Step 1: Delete `fence.Path` and let the compiler list the rest**

Run: `go vet ./... 2>&1 | grep 'undefined: fence.Path'`
Expected: `internal/app/maku_repo_check.go`, `internal/install/repo.go` and `repo_test.go`, and nothing else. **Any other file is a reader this plan missed: stop and add it.** The writer keeps the old name until PR 3.

- [ ] **Step 2: Read either name in `repo check`, and serve the head commit in the stub**

`FenceFile` now asks for `GET /repos/owner/repo/commits/HEAD` first. Without that route no repository is ever owned in an end-to-end test.

```diff
diff --git a/charts/agent-factory/tests/lessons.sh b/charts/agent-factory/tests/lessons.sh
--- a/charts/agent-factory/tests/lessons.sh
+++ b/charts/agent-factory/tests/lessons.sh
@@ -563,8 +563,8 @@ codify_class=$(jq -r '.lesson.class' "$work/lesson-codify.json")
 curl_stub "$stub_url/repos/owner/repo/pulls/$codify_pr/files" >"$work/codify-files.json"
-jq -e --arg path ".github/agent-factory/steering/$codify_class.md" \
+jq -e --arg path ".github/maku/steering/$codify_class.md" \
   'any(.[]; .filename == $path)' "$work/codify-files.json" >/dev/null || {
   cat "$work/codify-files.json" >&2
-  die "codify PR #$codify_pr did not touch .github/agent-factory/steering/$codify_class.md"
+  die "codify PR #$codify_pr did not touch .github/maku/steering/$codify_class.md"
 }
-echo "ok: codify opened PR #$codify_pr touching .github/agent-factory/steering/$codify_class.md"
+echo "ok: codify opened PR #$codify_pr touching .github/maku/steering/$codify_class.md"
 
diff --git a/hack/e2e-stub/issues.go b/hack/e2e-stub/issues.go
--- a/hack/e2e-stub/issues.go
+++ b/hack/e2e-stub/issues.go
@@ -9,2 +9,3 @@ import (
 	"fmt"
+	"io"
 	"net/http"
@@ -280,2 +281,3 @@ func (s *IssueStore) EditComment(id int64, body string) (Comment, bool) {
 func (s *Stub) registerIssueRoutes(mux *http.ServeMux) {
+	mux.HandleFunc("GET /repos/owner/repo/commits/HEAD", s.headCommit)
 	mux.HandleFunc("GET /repos/owner/repo/contents/.github/agent-factory.yaml", s.fenceFile)
@@ -350,2 +352,12 @@ func (s *Stub) fenceFile(w http.ResponseWriter, _ *http.Request) {
 
+// headCommit is the default branch's head, as GitHub answers it for the sha media type: the factory
+// reads the ownership file's two names at this one commit.
+func (s *Stub) headCommit(w http.ResponseWriter, _ *http.Request) {
+	s.repo.mu.RLock()
+	sha := s.repo.branches["refs/heads/main"]
+	s.repo.mu.RUnlock()
+	w.Header().Set("Content-Type", "application/vnd.github.v3.sha")
+	_, _ = io.WriteString(w, sha)
+}
+
 func (s *Stub) createIssue(w http.ResponseWriter, r *http.Request) {
diff --git a/hack/e2e-stub/pulls_test.go b/hack/e2e-stub/pulls_test.go
--- a/hack/e2e-stub/pulls_test.go
+++ b/hack/e2e-stub/pulls_test.go
@@ -191,2 +191,7 @@ func TestForgeCodifyServiceAgainstStub(t *testing.T) {
 
+	// The ownership file is read as the factory reads it: both names, at the head commit.
+	if name, body, found, err := g.FenceFile(t.Context()); err != nil || !found || name != ".github/agent-factory.yaml" || string(body) != "factory: demo\n" {
+		t.Fatalf("FenceFile = %q %q %v %v", name, body, found, err)
+	}
+
 	svc := &codify.Service{Git: func(repo string) (promote.Git, bool) {
@@ -237,3 +242,3 @@ func TestForgeCodifyServiceAgainstStub(t *testing.T) {
 
-	text, _, found, err := g.BranchFile(t.Context(), ".github/agent-factory/steering/docs.md", "main")
+	text, _, found, err := g.BranchFile(t.Context(), ".github/maku/steering/docs.md", "main")
 	if err != nil || !found {
diff --git a/hack/e2e/routines_drill_test.go b/hack/e2e/routines_drill_test.go
--- a/hack/e2e/routines_drill_test.go
+++ b/hack/e2e/routines_drill_test.go
@@ -1643,3 +1643,3 @@ func TestRoutinesClosedLoopDrill(t *testing.T) {
 				strings.Contains(p.Text, "consecutive_closed") &&
-				strings.Contains(p.Text, "https://github.com/"+drillRepo+"/edit/main/.github/agent-factory/upkeep/r-trip.md")
+				strings.Contains(p.Text, "<https://github.com/"+drillRepo+"/tree/HEAD/.github|r-trip.md under .github/>")
 		})
diff --git a/internal/app/maku_repo_check.go b/internal/app/maku_repo_check.go
--- a/internal/app/maku_repo_check.go
+++ b/internal/app/maku_repo_check.go
@@ -29,2 +29,3 @@ import (
 	"github.com/Smana/maku/internal/factory/fence"
+	"github.com/Smana/maku/internal/factory/repopath"
 	"github.com/Smana/maku/internal/httpx"
@@ -49,2 +50,3 @@ var repoCheckFixes = map[string]string{
 	"fence_missing":        "commit repo/.github/agent-factory.yaml (written by maku repo add) to the default branch.",
+	"fence_both_names":     "git rm the one that is not your policy, and merge it: until then the factory reads neither and does not serve the repository.",
 	"fence_other_factory":  "the repository is fenced to another factory: change the fence only if that factory's owner agrees.",
@@ -116,5 +118,5 @@ func (r Maku) repoCheck(ctx context.Context, args []string) error {
 	}
-	fenceRes, fenceRaw := r.fenceLine(ctx, repo, name)
+	fenceRes, fenceName, fenceRaw := r.fenceLine(ctx, repo, name)
 	lines = append(lines, fenceRes)
-	if capLine, ok := capabilitiesLine(fenceRaw); ok {
+	if capLine, ok := capabilitiesLine(fenceName, fenceRaw); ok {
 		lines = append(lines, capLine)
@@ -148,8 +150,8 @@ func (r Maku) repoCheck(ctx context.Context, args []string) error {
 
-// fenceLine reads .github/agent-factory.yaml on repo's default branch, as the factory does.
-// It also returns the decoded file bytes when readable so capabilitiesLine can inspect optional
+// fenceLine reads the ownership file on repo's default branch, as the factory does.
+// It also returns the file's name and decoded bytes when readable so capabilitiesLine can inspect optional
 // capability opt-ins without a second GitHub call.
-func (r Maku) fenceLine(ctx context.Context, repo, factory string) (repoLine, []byte) {
-	fail := func(code, msg string) (repoLine, []byte) {
-		return repoLine{check: "fence", outcome: preflight.Fail, code: code, message: msg}, nil
+func (r Maku) fenceLine(ctx context.Context, repo, factory string) (repoLine, string, []byte) {
+	fail := func(code, msg string) (repoLine, string, []byte) {
+		return repoLine{check: "fence", outcome: preflight.Fail, code: code, message: msg}, "", nil
 	}
@@ -159,22 +161,10 @@ func (r Maku) fenceLine(ctx context.Context, repo, factory string) (repoLine, []
 	}
-	path := "repos/" + repo + "/contents/" + fence.Path + "?ref=" + url.QueryEscape(g.DefaultBranch)
-	code, body, err := r.gh()(ctx, path)
+	name, raw, found, err := r.policyFile(ctx, repo, g.DefaultBranch)
 	switch {
+	case errors.Is(err, repopath.ErrBoth):
+		return fail("fence_both_names", err.Error())
 	case err != nil:
 		return fail("fence_unreadable", err.Error())
-	case code == 404:
-		return fail("fence_missing", fence.Path+" is missing on the default branch ("+g.DefaultBranch+")")
-	case code != 200:
-		return fail("fence_unreadable", fmt.Sprintf("GET %s: HTTP %d: %s", path, code, ghMessage(body)))
-	}
-	var f struct {
-		Encoding string `json:"encoding"`
-		Content  string `json:"content"`
-	}
-	if err := json.Unmarshal(body, &f); err != nil || f.Encoding != "base64" {
-		return fail("fence_unreadable", fence.Path+" is not a file")
-	}
-	raw, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(f.Content, "\n", ""))
-	if err != nil {
-		return fail("fence_unreadable", fence.Path+" is not base64")
+	case !found:
+		return fail("fence_missing", name+" is missing on the default branch ("+g.DefaultBranch+")")
 	}
@@ -183,3 +173,3 @@ func (r Maku) fenceLine(ctx context.Context, repo, factory string) (repoLine, []
 	case err != nil:
-		return fail("fence_invalid", fence.Path+": "+err.Error())
+		return fail("fence_invalid", name+": "+err.Error())
 	case got != factory:
@@ -187,8 +177,36 @@ func (r Maku) fenceLine(ctx context.Context, repo, factory string) (repoLine, []
 	}
-	return repoLine{check: "fence", outcome: preflight.Pass, message: fence.Path + " names " + factory}, raw
+	return repoLine{check: "fence", outcome: preflight.Pass, message: name + " names " + factory}, name, raw
+}
+
+// policyFile reads repo's ownership file at ref with the developer's gh, under the name it has there.
+func (r Maku) policyFile(ctx context.Context, repo, ref string) (name string, raw []byte, found bool, err error) {
+	return repopath.Read(repopath.File, func(p string) ([]byte, bool, error) {
+		path := "repos/" + repo + "/contents/" + p + "?ref=" + url.QueryEscape(ref)
+		code, body, err := r.gh()(ctx, path)
+		switch {
+		case err != nil:
+			return nil, false, err
+		case code == http.StatusNotFound:
+			return nil, false, nil
+		case code != http.StatusOK:
+			return nil, false, fmt.Errorf("GET %s: HTTP %d: %s", path, code, ghMessage(body))
+		}
+		var f struct {
+			Encoding string `json:"encoding"`
+			Content  string `json:"content"`
+		}
+		if err := json.Unmarshal(body, &f); err != nil || f.Encoding != "base64" {
+			return nil, false, fmt.Errorf("%s is not a file", p)
+		}
+		raw, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(f.Content, "\n", ""))
+		if err != nil {
+			return nil, false, fmt.Errorf("%s is not base64", p)
+		}
+		return raw, true, nil
+	})
 }
 
-// capabilitiesLine checks optional capabilities: entries in .github/agent-factory.yaml. It returns
+// capabilitiesLine checks optional capabilities: entries in the ownership file, called name. It returns
 // ok=false when the repository declares no capabilities so unconfigured repos keep their output.
-func capabilitiesLine(raw []byte) (repoLine, bool) {
+func capabilitiesLine(name string, raw []byte) (repoLine, bool) {
 	if len(raw) == 0 {
@@ -202,3 +220,3 @@ func capabilitiesLine(raw []byte) (repoLine, bool) {
 			code:    "capabilities_invalid",
-			message: fence.Path + ": " + err.Error(),
+			message: name + ": " + err.Error(),
 		}, true
diff --git a/internal/app/maku_repo_check_test.go b/internal/app/maku_repo_check_test.go
--- a/internal/app/maku_repo_check_test.go
+++ b/internal/app/maku_repo_check_test.go
@@ -57,3 +57,4 @@ var (
 		cond(factoryv1.ConditionBindingsValid, metav1.ConditionTrue, "BindingsValid"))
-	healthy = fakeWorld{repositories: []factoryv1.Repository{accepted}, checks: factoryResults()}
+	onboarded = ghReply{200, `{"encoding":"base64","content":"` + b64("factory: agent-factory\n") + `"}`}
+	healthy   = fakeWorld{repositories: []factoryv1.Repository{accepted}, checks: factoryResults()}
 )
@@ -113,6 +114,10 @@ func TestRepoCheck(t *testing.T) {
 	}{
-		"all good":        {healthy, 0, "PASS  merge-gate     1 repositories require maku/merge-gate"},
-		"the fence":       {healthy, 0, "PASS  fence          .github/agent-factory.yaml names agent-factory"},
-		"accepted":        {healthy, 0, "PASS  repository     Accepted"},
-		"no fence":        {with(healthy, func(w *fakeWorld) { w.gh.fence = notFound }), 1, "FAIL  fence          .github/agent-factory.yaml is missing on the default branch"},
+		"all good":  {healthy, 0, "PASS  merge-gate     1 repositories require maku/merge-gate"},
+		"the fence": {healthy, 0, "PASS  fence          .github/agent-factory.yaml names agent-factory"},
+		"accepted":  {healthy, 0, "PASS  repository     Accepted"},
+		"no fence":  {with(healthy, func(w *fakeWorld) { w.gh.fence = notFound }), 1, "FAIL  fence          .github/maku.yaml is missing on the default branch"},
+		"both files": {with(healthy, func(w *fakeWorld) { w.gh.newFence = onboarded }), 1,
+			"FAIL  fence          .github/maku.yaml and .github/agent-factory.yaml: the same file under two names, so neither is read: keep one"},
+		"the new name": {with(healthy, func(w *fakeWorld) { w.gh.fence, w.gh.newFence = notFound, onboarded }), 0,
+			"PASS  fence          .github/maku.yaml names agent-factory\n"},
 		"another factory": {fenceNames("other"), 1, "FAIL  fence          names other, this factory is agent-factory"},
diff --git a/internal/app/maku_repo_test.go b/internal/app/maku_repo_test.go
--- a/internal/app/maku_repo_test.go
+++ b/internal/app/maku_repo_test.go
@@ -30,5 +30,5 @@ var (
 type fakeGH struct {
-	repo, rules, protection, fence ghReply
-	checks, mise, agents           ghReply // the readiness files: present unless set
-	calls                          *[]string
+	repo, rules, protection, fence, newFence ghReply
+	checks, mise, agents                     ghReply // the readiness files: present unless set
+	calls                                    *[]string
 }
@@ -54,2 +54,4 @@ func (f fakeGH) api(_ context.Context, path string) (int, []byte, error) {
 		return or(f.fence, ghReply{200, `{"encoding":"base64","content":"ZmFjdG9yeTogYWdlbnQtZmFjdG9yeQo="}`})
+	case "repos/acme/my-service/contents/.github/maku.yaml?ref=main":
+		return or(f.newFence, notFound)
 	case "repos/acme/my-service/contents/.github/agent-checks.yaml?ref=main":
diff --git a/internal/factory/fence/fence.go b/internal/factory/fence/fence.go
--- a/internal/factory/fence/fence.go
+++ b/internal/factory/fence/fence.go
@@ -28,5 +28,2 @@ import (
 
-// Path is the file's former name, for the readers the next tasks move.
-const Path = repopath.OldFile
-
 // nameRE is a factory name: a DNS label, as cluster names are.
diff --git a/internal/install/repo.go b/internal/install/repo.go
--- a/internal/install/repo.go
+++ b/internal/install/repo.go
@@ -15,2 +15,3 @@ import (
 	"github.com/Smana/maku/internal/factory/fence"
+	"github.com/Smana/maku/internal/factory/repopath"
 	"github.com/Smana/maku/internal/factory/resources"
@@ -97,3 +98,3 @@ func RepoTree(in RepoInputs) (Tree, error) {
 		"factory/repository-" + name + ".yaml": repo,
-		"repo/" + fence.Path:                   []byte("factory: " + in.Factory + "\n"),
+		"repo/" + repopath.OldFile:             []byte("factory: " + in.Factory + "\n"),
 		"github/ruleset-merge-gate.json":       rs,
@@ -182,6 +183,6 @@ func repoReadme(in RepoInputs, name string) []byte {
 	fmt.Fprintf(&b, "| `factory/repository-%s.yaml` | the `Repository`: commit it where your GitOps applies the factory's objects |\n", name)
-	fmt.Fprintf(&b, "| `repo/%s` | the fence: commit it to %s's default branch |\n", fence.Path, in.Repository)
+	fmt.Fprintf(&b, "| `repo/%s` | the fence: commit it to %s's default branch |\n", repopath.OldFile, in.Repository)
 	b.WriteString("| `github/ruleset-merge-gate.json`, `github/apply-ruleset.sh` | the merge gate's ruleset and the `gh` command that creates it |\n\n")
 	b.WriteString("In order:\n\n")
-	fmt.Fprintf(&b, "1. Commit `repo/%s` to %s's default branch.\n", fence.Path, in.Repository)
+	fmt.Fprintf(&b, "1. Commit `repo/%s` to %s's default branch.\n", repopath.OldFile, in.Repository)
 	if in.FactoryInstallURL != "" && in.AgentsInstallURL != "" {
diff --git a/internal/install/repo_test.go b/internal/install/repo_test.go
--- a/internal/install/repo_test.go
+++ b/internal/install/repo_test.go
@@ -14,2 +14,3 @@ import (
 	"github.com/Smana/maku/internal/factory/fence"
+	"github.com/Smana/maku/internal/factory/repopath"
 	"github.com/Smana/maku/internal/factory/resources"
@@ -100,3 +101,3 @@ spec:
 	}
-	if name, err := fence.Parse(tree["repo/"+fence.Path]); err != nil || name != "agent-factory" {
+	if name, err := fence.Parse(tree["repo/"+repopath.OldFile]); err != nil || name != "agent-factory" {
 		t.Fatalf("the factory does not read the fence it is given: %q, %v", name, err)
```

- [ ] **Step 3: Run them**

Run: `go test -race -count=1 ./hack/e2e-stub/ ./internal/install/ && go test -race -count=1 -run 'Repo|Fence|Policy|Doctor' ./internal/app/ && go vet ./hack/...`
Expected: every line `ok`.

- [ ] **Step 4: Prove acceptance 3, 4 and 5**

Run: `go test -race -count=1 -v -run 'TheFileMovesAndNeverDoubles|AMoveNeitherDemotes|RecognisedAcrossTheMove|ForgesNoPromotion|AcrossTheMove|NoAgentPullRequest' ./internal/factory/{fence,promote,forge,repofiles,reconciler}/ | grep -E '^(---|ok|FAIL)'`
Expected: seven `--- PASS` lines and no `FAIL`.

- [ ] **Step 5: The upgrade page**

In `website/content/docs/operate/upgrading.md`, add a line for the section to "Contents", after the entry of the unreleased section, and the section itself before the newest version's:

```markdown
## The chart and file rename {#the-chart-and-file-rename}

| Before | Now | The old name |
|---|---|---|
| `.github/agent-factory.yaml` | `.github/maku.yaml` | Read until v0.80 |
| `.github/agent-factory/` (`steering/`, `upkeep/`) | `.github/maku/` | Read until v0.80 |

`.github/agent-checks.yaml`, the `factory/*` labels and the `/factory` comments keep their names.

Upgrade Maku before you move a repository's file: an older Maku does not see the new name and stops
serving the repository. For the same reason, move it only once you will not roll Maku back.

A file under both names is refused: the repository is not served, and `maku repo check` names the
two files. Moving the file with `git mv` and no edit changes nothing: the same factory owns the
repository, a live policy stays live, and an approved capability stays approved.
```

- [ ] **Step 6: Check, commit, open the PR**

```bash
task check
git add -A && git commit -m "feat(maku): check a repository's policy file under either name"
```

PR title: `feat(factory): read .github/maku.yaml, or its former name`. Say in the body that the end-to-end drill (`hack/e2e/routines_drill_test.go`) runs in CI's cluster job, not in `task check`.

---

# PR 3: write the new name, and move a repository

Branch `feat/maku-repo-migrate`. It ships in the same release as PR 2, or a later one: a file it writes is invisible to a factory older than PR 2.

## Task 9: `maku repo migrate owner/name`

**Files:**
- Create: `internal/app/maku_repo_migrate.go`, `internal/app/maku_repo_migrate_test.go`
- Modify: `internal/app/maku_repo.go` (the dispatcher), `internal/app/maku.go` (help), `website/content/docs/reference/cli.md`

**Interfaces:**
- Consumes: `repopath`; the app's `gh` runner and its test replies `ghReply`, as `maku_repo_check.go` uses them.
- Produces: the command. It opens one pull request with one commit, through GitHub's Git data API: a tree that lists each moved blob by the SHA it already has and deletes its old path. No content passes through the CLI, so the move cannot carry an edit.

- [ ] **Step 1: Write the failing tests**

`internal/app/maku_repo_migrate_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/maku"
)

// migration runs repo migrate against a repository whose .github/ holds files ("path" to
// contents) and returns its output, the bodies it posted by path, and the pull request's body.
func migration(t *testing.T, files map[string]string, extra map[string]ghReply) (out string, posted map[string]map[string]any, prBody string, err error) {
	t.Helper()
	const repo = "repos/acme/my-service"
	var tree []string
	for i, p := range slices.Sorted(func(yield func(string) bool) {
		for p := range files {
			if !yield(p) {
				return
			}
		}
	}) {
		tree = append(tree, fmt.Sprintf(`{"path":%q,"mode":"100644","type":"blob","sha":"blob%d"}`, strings.TrimPrefix(p, ".github/"), i))
	}
	gh := func(_ context.Context, path string) (int, []byte, error) {
		if a, ok := extra[path]; ok {
			return a.status, []byte(a.body), nil
		}
		switch path {
		case repo:
			return 200, []byte(`{"default_branch":"main"}`), nil
		case repo + "/branches/main":
			return 200, []byte(`{"commit":{"sha":"tip","commit":{"tree":{"sha":"root"}}}}`), nil
		case repo + "/git/trees/root":
			return 200, []byte(`{"tree":[{"path":".github","mode":"040000","type":"tree","sha":"dotgithub"},{"path":"README.md","mode":"100644","type":"blob","sha":"r"}]}`), nil
		case repo + "/git/trees/dotgithub?recursive=1":
			return 200, []byte(`{"tree":[` + strings.Join(append(tree, `{"path":"workflows","mode":"040000","type":"tree","sha":"w"}`), ",") + `]}`), nil
		}
		if p, ok := strings.CutPrefix(path, repo+"/contents/"); ok {
			if text, ok := files[strings.TrimSuffix(p, "?ref=main")]; ok {
				return 200, []byte(`{"encoding":"base64","content":"` + b64(text) + `"}`), nil
			}
		}
		return 404, []byte(`{"message":"Not Found"}`), nil
	}
	posted = map[string]map[string]any{}
	var buf bytes.Buffer
	r := Maku{Dir: t.TempDir(), Out: &buf, Err: &buf, GH: gh, Capture: func(_ context.Context, argv []string) (string, error) {
		if argv[1] == "pr" {
			prBody = argv[slices.Index(argv, "--body")+1]
			return "https://github.com/acme/my-service/pull/7\n", nil
		}
		raw, rerr := os.ReadFile(argv[slices.Index(argv, "--input")+1])
		if rerr != nil {
			return "", rerr
		}
		var body map[string]any
		if jerr := json.Unmarshal(raw, &body); jerr != nil {
			return "", jerr
		}
		posted[strings.TrimPrefix(argv[4], repo+"/")] = body
		return `{"sha":"made-` + argv[4][strings.LastIndex(argv[4], "/")+1:] + `"}`, nil
	}}
	err = r.Run(t.Context(), []string{"repo", "migrate", "acme/my-service"})
	return buf.String(), posted, prBody, err
}

// N3: one commit on the branch's tip that moves the file and the directory, the same blobs, and a
// pull request a person merges.
func TestRepoMigrateMovesTheSameBlobsInOneCommit(t *testing.T) {
	out, posted, body, err := migration(t, map[string]string{
		".github/agent-factory.yaml":             "factory: prod\n",
		".github/agent-factory/steering/docs.md": "## Verify\n- x\n",
		".github/agent-checks.yaml":              "steps: []\n",
	}, nil)
	if err != nil || strings.TrimSpace(out) != "https://github.com/acme/my-service/pull/7" {
		t.Fatalf("%v\n%s", err, out)
	}
	want := `{"base_tree":"root","tree":[` +
		`{"mode":"100644","path":".github/maku.yaml","sha":"blob1","type":"blob"},{"mode":"100644","path":".github/agent-factory.yaml","sha":null,"type":"blob"},` +
		`{"mode":"100644","path":".github/maku/steering/docs.md","sha":"blob2","type":"blob"},{"mode":"100644","path":".github/agent-factory/steering/docs.md","sha":null,"type":"blob"}]}`
	if got, _ := json.Marshal(posted["git/trees"]); string(got) != want {
		t.Fatalf("tree\n got %s\nwant %s", got, want)
	}
	if got, _ := json.Marshal(posted["git/commits"]); string(got) != `{"message":"chore: move Maku's configuration to .github/maku.yaml","parents":["tip"],"tree":"made-trees"}` {
		t.Fatalf("commit %s", got)
	}
	if got, _ := json.Marshal(posted["git/refs"]); string(got) != `{"ref":"refs/heads/maku/move-config","sha":"made-commits"}` {
		t.Fatalf("ref %s", got)
	}
	if !strings.Contains(body, "`.github/agent-factory.yaml` to `.github/maku.yaml`") || strings.Contains(body, "- [ ]") {
		t.Fatalf("body\n%s", body)
	}
}

// A move takes the file out from under the rules that name it: each such line is shown and listed
// in the pull request. An unreadable one is said, never taken for clean.
func TestRepoMigrateShowsWhatStopsProtecting(t *testing.T) {
	out, _, body, err := migration(t, map[string]string{
		".github/agent-factory.yaml": "factory: prod\nhardening:\n  protectedPaths:\n    - {path: '.github/agent-factory/**', on: blocked}\n",
		".github/CODEOWNERS":         "* @acme/dev\n/.github/agent-factory.yaml @acme/platform\n",
		".policy.yml":                "paths: ['^\\.github/agent-factory\\.yaml$']\n",
	}, map[string]ghReply{"repos/acme/my-service/contents/docs/CODEOWNERS?ref=main": {500, `{"message":"boom"}`}})
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{".github/agent-factory.yaml:4 names", ".github/CODEOWNERS:2 names", ".policy.yml:1 names", "docs/CODEOWNERS was not read"} {
		if !strings.Contains(out, "WARN  "+w) || !strings.Contains(body, "- [ ] "+w) {
			t.Errorf("%q is not shown and listed\n%s\n%s", w, out, body)
		}
	}
}

func TestRepoMigrateRefusals(t *testing.T) {
	for name, c := range map[string]struct {
		files map[string]string
		extra map[string]ghReply
		says  string // in the error, or in the output when there is none
		fails bool
	}{
		"already moved":  {files: map[string]string{".github/maku.yaml": "factory: prod\n"}, says: "nothing to move"},
		"not onboarded":  {says: "nothing to move"},
		"both files":     {files: map[string]string{".github/maku.yaml": "factory: a\n", ".github/agent-factory.yaml": "factory: a\n"}, says: "the same file under two names", fails: true},
		"one note twice": {files: map[string]string{".github/agent-factory.yaml": "factory: a\n", ".github/maku/steering/x.md": "a", ".github/agent-factory/steering/x.md": "b"}, says: "steering/x.md", fails: true},
		"a cut listing":  {extra: map[string]ghReply{"repos/acme/my-service/git/trees/root": {200, `{"truncated":true,"tree":[]}`}}, says: "git mv", fails: true},
		"a mixed layout": {files: map[string]string{".github/maku.yaml": "factory: a\n", ".github/agent-factory/steering/x.md": "b"}, says: "pull/7"},
	} {
		t.Run(name, func(t *testing.T) {
			out, posted, _, err := migration(t, c.files, c.extra)
			if (err != nil) != c.fails || !strings.Contains(out+fmt.Sprint(err), c.says) {
				t.Fatalf("%v\n%s", err, out)
			}
			var ee *maku.ExitError
			if c.fails && (len(posted) != 0 || (errors.As(err, &ee) && ee.Code != 1)) {
				t.Fatalf("posted %v before refusing: %v", posted, err)
			}
		})
	}
}
```

- [ ] **Step 2: Run them**

Run: `go test -race -count=1 -run TestRepoMigrate ./internal/app/`
Expected: FAIL, `repo: unknown subcommand "migrate"`.

- [ ] **Step 3: Write the command**

`internal/app/maku_repo_migrate.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/Smana/maku/internal/factory/repopath"
	"github.com/Smana/maku/internal/install"
	"github.com/Smana/maku/internal/maku"
)

// migrateBranch is the branch repo migrate opens its pull request from.
const migrateBranch = "maku/move-config"

// protectors are the files outside Maku's own that may name its paths to protect them. A line that
// names an old path protects nothing once the file has moved.
var protectors = []string{".policy.yml", "CODEOWNERS", ".github/CODEOWNERS", "docs/CODEOWNERS"}

// oldName matches the old file or directory, plain or escaped in a regular expression.
var oldName = regexp.MustCompile(`\.github/agent-factory(/|\\?\.yaml|$)`)

// treeEntry is one entry of a GitHub git tree. SHA is nil to delete path in a tree being created.
type treeEntry struct {
	Path string  `json:"path"`
	Mode string  `json:"mode"`
	Type string  `json:"type"`
	SHA  *string `json:"sha"`
}

// repoMigrate runs `maku repo migrate owner/name`: one pull request, by the developer, of one commit
// that moves .github/agent-factory.yaml and .github/agent-factory/ to their current names. The
// commit points at the same blobs, so no content can change. A person merges it.
func (r Maku) repoMigrate(ctx context.Context, args []string) error {
	pos, err := flags(flag.NewFlagSet("repo migrate", flag.ContinueOnError), args)
	if err != nil {
		return &maku.ExitError{Code: 2, Err: err}
	}
	if len(pos) != 1 || !install.ValidRepository(pos[0]) {
		return &maku.ExitError{Code: 2, Err: fmt.Errorf("repo migrate: one owner/name is required\n%s", makuUsage)}
	}
	repo := pos[0]
	g, err := r.readRepo(ctx, repo)
	if err != nil {
		return err
	}
	var tip struct {
		Commit struct {
			SHA    string `json:"sha"`
			Commit struct {
				Tree struct {
					SHA string `json:"sha"`
				} `json:"tree"`
			} `json:"commit"`
		} `json:"commit"`
	}
	if err := r.ghJSON(ctx, "repos/"+repo+"/branches/"+g.DefaultBranch, &tip); err != nil {
		return err
	}
	root := tip.Commit.Commit.Tree.SHA
	files, err := r.dotGitHub(ctx, repo, root)
	if err != nil {
		return err
	}
	moves, err := movesOf(files)
	if err != nil {
		return err
	}
	if len(moves) == 0 {
		_, err := fmt.Fprintf(r.Out, "%s has nothing under an old name: nothing to move\n", repo)
		return err
	}
	stale := r.staleProtection(ctx, repo, g.DefaultBranch)

	var made struct {
		SHA string `json:"sha"`
	}
	post := func(path string, body any) error {
		out, err := r.ghPost(ctx, "repos/"+repo+"/"+path, body)
		if err != nil {
			return err
		}
		return json.Unmarshal([]byte(out), &made)
	}
	if err := post("git/trees", map[string]any{"base_tree": root, "tree": moves}); err != nil {
		return err
	}
	title := "chore: move Maku's configuration to .github/maku.yaml"
	if err := post("git/commits", map[string]any{"message": title, "tree": made.SHA, "parents": []string{tip.Commit.SHA}}); err != nil {
		return err
	}
	if _, err := r.ghPost(ctx, "repos/"+repo+"/git/refs", map[string]any{"ref": "refs/heads/" + migrateBranch, "sha": made.SHA}); err != nil {
		return fmt.Errorf("create the branch %s (delete a leftover one first): %w", migrateBranch, err)
	}
	url, err := r.capture(ctx, []string{"gh", "pr", "create", "--repo", repo, "--base", g.DefaultBranch,
		"--head", migrateBranch, "--title", title, "--body", migrateBody(moves, stale)})
	if err != nil {
		return err
	}
	for _, s := range stale {
		if _, err := fmt.Fprintf(r.Out, "WARN  %s\n", s); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintln(r.Out, strings.TrimSpace(url))
	return err
}

// dotGitHub is every file under .github/ in the tree root, by repository path. .github/ is read as
// its own tree: the listing of a whole repository may be truncated.
func (r Maku) dotGitHub(ctx context.Context, repo, root string) (map[string]treeEntry, error) {
	type tree struct {
		Tree      []treeEntry `json:"tree"`
		Truncated bool        `json:"truncated"`
	}
	var top, sub tree
	if err := r.ghJSON(ctx, "repos/"+repo+"/git/trees/"+root, &top); err != nil {
		return nil, err
	}
	files := map[string]treeEntry{}
	for _, e := range top.Tree {
		if e.Path != ".github" || e.Type != "tree" || e.SHA == nil {
			continue
		}
		if err := r.ghJSON(ctx, "repos/"+repo+"/git/trees/"+*e.SHA+"?recursive=1", &sub); err != nil {
			return nil, err
		}
	}
	if top.Truncated || sub.Truncated {
		return nil, errors.New("repo migrate: GitHub cut the listing of .github/ short: move the files with git mv")
	}
	for _, e := range sub.Tree {
		if e.Type != "tree" {
			e.Path = ".github/" + e.Path
			files[e.Path] = e
		}
	}
	return files, nil
}

// movesOf is the tree change that moves every file under an old name to its current one, the same
// blob and mode. A file already under both names is refused: a person decides which one is kept.
func movesOf(files map[string]treeEntry) ([]treeEntry, error) {
	var out []treeEntry
	for _, p := range slices.Sorted(maps.Keys(files)) {
		cur := repopath.Current(p)
		if cur == p {
			continue
		}
		if _, both := files[cur]; both {
			return nil, &maku.ExitError{Code: 1, Err: fmt.Errorf("repo migrate: %w", repopath.Both(cur))}
		}
		e := files[p]
		out = append(out, treeEntry{Path: cur, Mode: e.Mode, Type: e.Type, SHA: e.SHA}, treeEntry{Path: p, Mode: e.Mode, Type: e.Type})
	}
	return out, nil
}

// staleProtection are the lines outside the moved files' names that still name an old path: the
// repository's code owners, its policy-bot rules, and the ownership file's own patterns. Reading
// them is best effort; one not readable is said.
func (r Maku) staleProtection(ctx context.Context, repo, branch string) []string {
	var out []string
	for _, p := range append([]string{repopath.OldFile}, protectors...) {
		var f struct {
			Content string `json:"content"`
		}
		code, body, err := r.gh()(ctx, "repos/"+repo+"/contents/"+p+"?ref="+branch)
		if err == nil && code == 404 {
			continue
		}
		raw := []byte(nil)
		if err == nil && code == 200 && json.Unmarshal(body, &f) == nil {
			raw, err = base64.StdEncoding.DecodeString(strings.ReplaceAll(f.Content, "\n", ""))
		}
		if err != nil || code != 200 {
			out = append(out, p+" was not read: check it for .github/agent-factory by hand")
			continue
		}
		for i, line := range strings.Split(string(raw), "\n") {
			if oldName.MatchString(line) {
				out = append(out, fmt.Sprintf("%s:%d names the old path: %s", p, i+1, maku.OneLine(line)))
			}
		}
	}
	return out
}

func migrateBody(moves []treeEntry, stale []string) string {
	var b strings.Builder
	b.WriteString("Maku reads its configuration under `.github/maku.yaml` and `.github/maku/`; the old names are read until v0.80.\n\nThis moves, without changing a byte:\n\n")
	for i := 0; i+1 < len(moves); i += 2 {
		fmt.Fprintf(&b, "- `%s` to `%s`\n", moves[i+1].Path, moves[i].Path)
	}
	if len(stale) > 0 {
		b.WriteString("\n**These lines name an old path and match nothing after the merge. Update them on this branch first:**\n\n")
		for _, s := range stale {
			fmt.Fprintf(&b, "- [ ] %s\n", s)
		}
	}
	b.WriteString("\nOpened by `maku repo migrate`. A maintainer merges it: no agent may.\n")
	return b.String()
}

// ghPost sends body as JSON with the developer's gh, through a file: a body is never on argv.
func (r Maku) ghPost(ctx context.Context, path string, body any) (string, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp("", "maku-*.json")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	if _, err := f.Write(raw); err != nil {
		return "", errors.Join(err, f.Close())
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	return r.capture(ctx, []string{"gh", "api", "--method", "POST", path, "--input", f.Name()})
}
```

```diff
diff --git a/internal/app/maku.go b/internal/app/maku.go
--- a/internal/app/maku.go
+++ b/internal/app/maku.go
@@ -185,5 +185,8 @@ const makuUsage = `usage: maku <command>
                                   lint every factory file under DIR (default the current checkout) offline:
-                                  .github/agent-factory.yaml, .github/agent-checks.yaml, steering notes and
+                                  .github/maku.yaml, .github/agent-checks.yaml, steering notes and
                                   upkeep prompts; with --base, also report what the change does; exit 0 clean,
                                   1 findings, 2 usage
+  repo migrate owner/name         open the pull request that moves .github/agent-factory.yaml and
+                                  .github/agent-factory/ to .github/maku.yaml and .github/maku/, content
+                                  unchanged, with your gh; prints its URL. A person merges it
   demo app --dir DIR [--owner ORG] [--name NAME]
diff --git a/internal/app/maku_repo.go b/internal/app/maku_repo.go
--- a/internal/app/maku_repo.go
+++ b/internal/app/maku_repo.go
@@ -30,6 +30,6 @@ func (s *stringsFlag) Set(v string) error { *s = append(*s, v); return nil }
 
-// repo runs `maku repo add`, `maku repo check`, and `maku repo lint`.
+// repo runs `maku repo add`, `check`, `lint` and `migrate`.
 func (r Maku) repo(ctx context.Context, args []string) error {
 	if len(args) == 0 {
-		return fmt.Errorf("repo: add, check or lint\n%s", makuUsage)
+		return fmt.Errorf("repo: add, check, lint or migrate\n%s", makuUsage)
 	}
@@ -42,4 +42,6 @@ func (r Maku) repo(ctx context.Context, args []string) error {
 		return r.repoLint(ctx, args[1:])
+	case "migrate":
+		return r.repoMigrate(ctx, args[1:])
 	}
-	return fmt.Errorf("repo: unknown subcommand %q: add, check or lint\n%s", args[0], makuUsage)
+	return fmt.Errorf("repo: unknown subcommand %q: add, check, lint or migrate\n%s", args[0], makuUsage)
 }
```

- [ ] **Step 4: Run them again; document the command**

Run: `go test -race -count=1 -run 'TestRepo|Help|Usage' ./internal/app/`
Expected: `ok`.

In `website/content/docs/reference/cli.md`, after the row that starts with `` | `repo lint ``:

```markdown
| `repo migrate <owner/name>` | Opens the pull request that moves `.github/agent-factory.yaml` and `.github/agent-factory/` to `.github/maku.yaml` and `.github/maku/`, in one commit, content unchanged, with your `gh` login. You merge it. The pull request lists the lines of `CODEOWNERS` and `.policy.yml` that name the old paths, which it does not edit. It refuses a repository with a file under both names, and does nothing when there is nothing to move ([what stays the same]({{< relref "/docs/operate/upgrading.md#the-chart-and-file-rename" >}})) |
```

- [ ] **Step 5: Commit**

```bash
git add internal/app website
git commit -m "feat(maku): move a repository to .github/maku.yaml with repo migrate"
```

## Task 10: the writers, the checks' hints and the schema

**Files:**
- Modify: `internal/install/repo.go`, `internal/app/maku_repo_check.go`, `internal/app/maku_policy_online.go`, `internal/factory/reasons/reasons.go`, `hack/demo/up.sh`, `hack/gen-schemas.go`, `schemas/schemas_test.go`
- Rename: `internal/install/testdata/golden/repo-add/public/repo/.github/agent-factory.yaml`, `schemas/v1alpha1/agent-factory.schema.json`, `schemas/testdata/agent-factory/`

- [ ] **Step 1: Change the expectations first**

```bash
git mv internal/install/testdata/golden/repo-add/public/repo/.github/{agent-factory,maku}.yaml
git mv schemas/v1alpha1/{agent-factory,maku}.schema.json
git mv schemas/testdata/agent-factory schemas/testdata/maku
```

```diff
diff --git a/internal/app/maku_policy_online_test.go b/internal/app/maku_policy_online_test.go
--- a/internal/app/maku_policy_online_test.go
+++ b/internal/app/maku_policy_online_test.go
@@ -541,3 +541,3 @@ func TestPolicyPromoteRefusalsInWords(t *testing.T) {
 	}{
-		{"moving", []string{"has not read the latest .github/agent-factory.yaml", "retry after its next read, within five minutes"}},
+		{"moving", []string{"has not read the latest policy file", "retry after its next read, within five minutes"}},
 		{"open", []string{"already has an open promotion", "merge or close it"}},
diff --git a/internal/app/maku_repo_check_test.go b/internal/app/maku_repo_check_test.go
--- a/internal/app/maku_repo_check_test.go
+++ b/internal/app/maku_repo_check_test.go
@@ -115,3 +115,3 @@ func TestRepoCheck(t *testing.T) {
 		"all good":  {healthy, 0, "PASS  merge-gate     1 repositories require maku/merge-gate"},
-		"the fence": {healthy, 0, "PASS  fence          .github/agent-factory.yaml names agent-factory"},
+		"the fence": {healthy, 0, "PASS  fence          .github/agent-factory.yaml names agent-factory; it is .github/maku.yaml now: maku repo migrate acme/my-service moves it\n"},
 		"accepted":  {healthy, 0, "PASS  repository     Accepted"},
diff --git a/internal/install/repo_test.go b/internal/install/repo_test.go
--- a/internal/install/repo_test.go
+++ b/internal/install/repo_test.go
@@ -98,6 +98,6 @@ spec:
 	}
-	if got := string(tree["repo/.github/agent-factory.yaml"]); got != "factory: agent-factory\n" {
+	if got := string(tree["repo/.github/maku.yaml"]); got != "factory: agent-factory\n" {
 		t.Fatalf("the fence is %q", got)
 	}
-	if name, err := fence.Parse(tree["repo/"+repopath.OldFile]); err != nil || name != "agent-factory" {
+	if name, err := fence.Parse(tree["repo/"+repopath.File]); err != nil || name != "agent-factory" {
 		t.Fatalf("the factory does not read the fence it is given: %q, %v", name, err)
diff --git a/schemas/schemas_test.go b/schemas/schemas_test.go
--- a/schemas/schemas_test.go
+++ b/schemas/schemas_test.go
@@ -28,3 +28,3 @@ func loadSchemas(t *testing.T) map[string]*jsonschema.Schema {
 	names := []string{
-		"agent-factory.schema.json",
+		"maku.schema.json",
 		"agent-checks.schema.json",
@@ -79,2 +79,14 @@ func TestStaticMirrorMatchesSchemas(t *testing.T) {
 	}
+	// The ownership file's schema keeps answering at its old address: the same bytes but its $id.
+	now, err := os.ReadFile(filepath.Join("v1alpha1", "maku.schema.json"))
+	if err != nil {
+		t.Fatal(err)
+	}
+	was, err := os.ReadFile(filepath.Join("..", "website", "static", "schemas", "v1alpha1", "agent-factory.schema.json"))
+	if err != nil {
+		t.Fatal(err)
+	}
+	if want := strings.Replace(string(now), "/maku.schema.json", "/agent-factory.schema.json", 1); string(was) != want {
+		t.Fatal("the schema's old address drifted from maku.schema.json (run `go run ./hack/gen-schemas.go`)")
+	}
 }
@@ -85,4 +97,4 @@ func TestCorpusParity(t *testing.T) {
 	parsers := map[string]func([]byte) error{
-		"agent-factory": func(raw []byte) error {
-			if fs := repofiles.Lint(map[string][]byte{repopath.OldFile: raw}, nil); len(fs) > 0 {
+		"maku": func(raw []byte) error {
+			if fs := repofiles.Lint(map[string][]byte{repopath.File: raw}, nil); len(fs) > 0 {
 				return fmt.Errorf("%s: %s", fs[0].Code, fs[0].Message)
@@ -160,17 +172,23 @@ func TestRepoOwnFilesValidate(t *testing.T) {
 		path   string
-		key    string
 	}{
-		{"agent-factory", filepath.Join("..", ".github", "agent-factory.yaml"), repopath.OldFile},
-		{"agent-checks", filepath.Join("..", ".github", "agent-checks.yaml"), repofiles.ChecksPath},
+		{"maku", repopath.File},
+		{"agent-checks", repofiles.ChecksPath},
 	} {
 		t.Run(tc.schema, func(t *testing.T) {
-			raw, err := os.ReadFile(tc.path)
-			if err != nil {
-				t.Fatal(err)
+			// This repository's own ownership file moves once its factory reads the new name.
+			path, raw, found, err := repopath.Read(tc.path, func(p string) ([]byte, bool, error) {
+				raw, err := os.ReadFile(filepath.Join("..", filepath.FromSlash(p)))
+				if errors.Is(err, os.ErrNotExist) {
+					return nil, false, nil
+				}
+				return raw, err == nil, err
+			})
+			if err != nil || !found {
+				t.Fatalf("%s: found %v, %v", tc.path, found, err)
 			}
 			if err := validateSchema(compiled[tc.schema], raw); err != nil {
-				t.Errorf("schema rejected %s: %v", tc.path, err)
+				t.Errorf("schema rejected %s: %v", path, err)
 			}
-			if fs := repofiles.Lint(map[string][]byte{tc.key: raw}, nil); len(fs) > 0 {
-				t.Errorf("repofiles.Lint rejected %s: %+v", tc.path, fs)
+			if fs := repofiles.Lint(map[string][]byte{path: raw}, nil); len(fs) > 0 {
+				t.Errorf("repofiles.Lint rejected %s: %+v", path, fs)
 			}
```

- [ ] **Step 2: Run them**

Run: `go test -race -count=1 ./schemas/ ./internal/install/ && go test -race -count=1 -run 'Repo|Policy' ./internal/app/`
Expected: FAIL in all three.

- [ ] **Step 3: Write the new name**

```diff
diff --git a/hack/demo/up.sh b/hack/demo/up.sh
--- a/hack/demo/up.sh
+++ b/hack/demo/up.sh
@@ -279,4 +279,5 @@ repository() {
   demo_login_valid "$DEMO_LOGIN" || die "DEMO_LOGIN must be a GitHub login, not '$DEMO_LOGIN'"
-  if [[ $HAVE_GH == 1 ]] && ! gh api "repos/$DEMO_REPO/contents/.github/agent-factory.yaml" >/dev/null 2>&1; then
-    warn "$DEMO_REPO has no .github/agent-factory.yaml (it is not from the template): the factory will ignore it."
+  if [[ $HAVE_GH == 1 ]] && ! gh api "repos/$DEMO_REPO/contents/.github/maku.yaml" >/dev/null 2>&1 &&
+    ! gh api "repos/$DEMO_REPO/contents/.github/agent-factory.yaml" >/dev/null 2>&1; then # its name until v0.80
+    warn "$DEMO_REPO has no .github/maku.yaml (it is not from the template): the factory will ignore it."
     warn "add that file on the default branch, containing exactly:  factory: demo"
@@ -291,3 +292,3 @@ repository() {
       - create the labels factory/ready, class:docs-links and documentation
-      - add .github/agent-factory.yaml containing exactly  factory: demo  (the factory only works on a
+      - add .github/maku.yaml containing exactly  factory: demo  (the factory only works on a
         repository that names it; the template already has it)
diff --git a/hack/gen-schemas.go b/hack/gen-schemas.go
--- a/hack/gen-schemas.go
+++ b/hack/gen-schemas.go
@@ -90,2 +90,10 @@ func main() {
 		}
+		if e.Name() != "maku.schema.json" {
+			continue
+		}
+		// Its address before the rename, which editors still fetch: until v0.80.
+		old := strings.Replace(string(raw), baseID+"maku.schema.json", baseID+"agent-factory.schema.json", 1)
+		if err := os.WriteFile(filepath.Join(staticDir, "agent-factory.schema.json"), []byte(old), 0o644); err != nil { //nolint:gosec // published static schema
+			fail(err)
+		}
 	}
diff --git a/internal/app/maku_policy_online.go b/internal/app/maku_policy_online.go
--- a/internal/app/maku_policy_online.go
+++ b/internal/app/maku_policy_online.go
@@ -421,3 +421,3 @@ func intentWords(rep evidence.Report, class string) string {
 var promoteWords = map[string]string{
-	"policy_moving":           "the factory has not read the latest .github/agent-factory.yaml on the default branch: retry after its next read, within five minutes",
+	"policy_moving":           "the factory has not read the latest policy file on the default branch: retry after its next read, within five minutes",
 	"no_write_connection":     "neither the merger App nor the factory App can write to the repository: connect a merger App and set its login (merge.mergerLogin), or connect the factory App",
diff --git a/internal/app/maku_repo_check.go b/internal/app/maku_repo_check.go
--- a/internal/app/maku_repo_check.go
+++ b/internal/app/maku_repo_check.go
@@ -49,3 +49,3 @@ var repoCheckFactoryChecks = []string{"apps", "merge-gate", "private-code"}
 var repoCheckFixes = map[string]string{
-	"fence_missing":        "commit repo/.github/agent-factory.yaml (written by maku repo add) to the default branch.",
+	"fence_missing":        "commit repo/.github/maku.yaml (written by maku repo add) to the default branch.",
 	"fence_both_names":     "git rm the one that is not your policy, and merge it: until then the factory reads neither and does not serve the repository.",
@@ -53,3 +53,3 @@ var repoCheckFixes = map[string]string{
 	"fence_unreadable":     "run gh auth login with an account that can read the repository, then run again.",
-	"capabilities_invalid": "list unique versioned binding IDs (<name>-v<N>) under capabilities: in .github/agent-factory.yaml.",
+	"capabilities_invalid": "list unique versioned binding IDs (<name>-v<N>) under capabilities: in the repository's ownership file.",
 	"repository_missing":   "commit factory/repository-<name>.yaml (written by maku repo add) where your GitOps applies the factory's objects, in this namespace.",
@@ -177,3 +177,7 @@ func (r Maku) fenceLine(ctx context.Context, repo, factory string) (repoLine, st
 	}
-	return repoLine{check: "fence", outcome: preflight.Pass, message: name + " names " + factory}, name, raw
+	msg := name + " names " + factory
+	if name == repopath.OldFile { // a pass: the old name works until v0.80, and a WARN exits 1
+		msg += "; it is " + repopath.File + " now: maku repo migrate " + repo + " moves it"
+	}
+	return repoLine{check: "fence", outcome: preflight.Pass, message: msg}, name, raw
 }
diff --git a/internal/factory/reasons/reasons.go b/internal/factory/reasons/reasons.go
--- a/internal/factory/reasons/reasons.go
+++ b/internal/factory/reasons/reasons.go
@@ -157,3 +157,3 @@ var table = map[string]Words{
 	"not_met":                       {Short: "the acceptance checks are unmet", Long: "the completion judge still found the acceptance checks unmet after the last continuation, or a continuation did not finish within its time box", Next: "read the acceptance check in the issue; if it is wrong, fix it, then a maintainer comments `/factory retry`"},
-	"not_owned":                     {Short: "the repository does not name this factory", Long: "this repository's .github/agent-factory.yaml does not name this factory", Next: ""},
+	"not_owned":                     {Short: "the repository does not name this factory", Long: "this repository's policy file (.github/maku.yaml) does not name this factory", Next: ""},
 	"oracle_finding_open":           {Short: "an oracle finding is still open", Long: "a link its task was opened to fix is still a link target in the head, or the file holding it was not changed", Next: ""},
diff --git a/internal/install/repo.go b/internal/install/repo.go
--- a/internal/install/repo.go
+++ b/internal/install/repo.go
@@ -81,3 +81,3 @@ func (in RepoInputs) validate() error {
 // RepoTree is the files `maku repo add` writes: factory/repository-<name>.yaml (no binding: the
-// catalog is evaluated in shadow without one), repo/.github/agent-factory.yaml (the fence),
+// catalog is evaluated in shadow without one), repo/.github/maku.yaml (the fence),
 // github/ruleset-merge-gate.json and github/apply-ruleset.sh (install's), and a README.md.
@@ -98,3 +98,3 @@ func RepoTree(in RepoInputs) (Tree, error) {
 		"factory/repository-" + name + ".yaml": repo,
-		"repo/" + repopath.OldFile:             []byte("factory: " + in.Factory + "\n"),
+		"repo/" + repopath.File:                []byte("factory: " + in.Factory + "\n"),
 		"github/ruleset-merge-gate.json":       rs,
@@ -183,6 +183,6 @@ func repoReadme(in RepoInputs, name string) []byte {
 	fmt.Fprintf(&b, "| `factory/repository-%s.yaml` | the `Repository`: commit it where your GitOps applies the factory's objects |\n", name)
-	fmt.Fprintf(&b, "| `repo/%s` | the fence: commit it to %s's default branch |\n", repopath.OldFile, in.Repository)
+	fmt.Fprintf(&b, "| `repo/%s` | the fence: commit it to %s's default branch |\n", repopath.File, in.Repository)
 	b.WriteString("| `github/ruleset-merge-gate.json`, `github/apply-ruleset.sh` | the merge gate's ruleset and the `gh` command that creates it |\n\n")
 	b.WriteString("In order:\n\n")
-	fmt.Fprintf(&b, "1. Commit `repo/%s` to %s's default branch.\n", repopath.OldFile, in.Repository)
+	fmt.Fprintf(&b, "1. Commit `repo/%s` to %s's default branch.\n", repopath.File, in.Repository)
 	if in.FactoryInstallURL != "" && in.AgentsInstallURL != "" {
```

In `schemas/v1alpha1/maku.schema.json`, `$id` is `https://maku.build/schemas/v1alpha1/maku.schema.json`, and `title` and `description` name `.github/maku.yaml`.

- [ ] **Step 4: Regenerate what is generated**

```bash
go run hack/gen-reasons.go          # web/src/reasons.ts
go run hack/gen-schemas.go          # website/static/schemas/v1alpha1/{maku,agent-factory}.schema.json
UPDATE_GOLDEN=1 go test -count=1 -run TestRepoTree ./internal/install/
git diff --stat
diff <(jq 'del(."$id")' website/static/schemas/v1alpha1/maku.schema.json) \
     <(jq 'del(."$id")' website/static/schemas/v1alpha1/agent-factory.schema.json) && echo "one schema, two addresses"
```

Expected: the last line prints. Run step 2's command again: every line `ok`.

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -m "feat(maku): write .github/maku.yaml when a repository is added"
```

## Task 11: the web UI

**Files:**
- Modify: `web/src/{settings-api,settings,policy-editor,routine-detail,routine-editor}.ts`, `web/test/*`, `web/preview/settings-fixtures.ts`, `internal/humanapi/ui/dist/` (built)

**Interfaces:**
- Consumes: `filePath` in the evidence report (Task 6).
- Produces: `policyFile(r): string`; `moveLine(r): string | undefined`, the Policies page's suggestion.

- [ ] **Step 1: Move the fixtures, then write the failing cases**

```bash
git grep -lE '\.github/agent-factory' -- web/test web/preview |
  xargs sed -i 's#\.github/agent-factory\.yaml#.github/maku.yaml#g; s#\.github/agent-factory/#.github/maku/#g'
sed -i 's#word: "In sync with .github/maku.yaml"#word: "In sync with the repository'"'"'s policy file"#' web/test/settings-api.test.ts
```

Add `moveLine` to the import from `../src/settings-api` in `web/test/settings-api.test.ts`, and this block before the first `describe` that uses `fileLine`:

```ts
describe("the policy file's name", () => {
  const old = ".github/agent-factory.yaml";
  it("is the one the factory read", () => {
    expect(fileLine(report({ filePath: old })).text).toBe(`Classes come from ${old}.`);
    expect(fileLine(report({ filePath: ".github/maku.yaml" })).text).toBe("Classes come from .github/maku.yaml.");
  });
  it("suggests the move from the old name only", () => {
    expect(moveLine(report({ filePath: old }))).toBe(
      "This file is .github/maku.yaml now. The old name is read until v0.80: maku repo migrate o/r opens the pull request that moves it.");
    for (const filePath of [undefined, "", ".github/maku.yaml"]) expect(moveLine(report({ filePath }))).toBeUndefined();
  });
});
```

- [ ] **Step 2: Run them**

Run: `cd web && npx vitest run test/settings-api.test.ts`
Expected: FAIL, `moveLine is not a function`.

- [ ] **Step 3: Read the name from the report**

```diff
diff --git a/web/src/policy-editor.ts b/web/src/policy-editor.ts
--- a/web/src/policy-editor.ts
+++ b/web/src/policy-editor.ts
@@ -8,3 +8,3 @@ import type { Binding } from "./settings";
 
-// PolicyFile is a repository's .github/agent-factory.yaml: its factory and its bindings (B15),
+// PolicyFile is a repository's .github/maku.yaml: its factory and its bindings (B15),
 // which the page shows read-only.
diff --git a/web/src/routine-detail.ts b/web/src/routine-detail.ts
--- a/web/src/routine-detail.ts
+++ b/web/src/routine-detail.ts
@@ -354,3 +354,3 @@ export async function mountRoutineDetail(
         repoPromptDet.append(
-          el("summary", `Repository prompt (${d.promptPath || `.github/agent-factory/upkeep/${d.routine}.md`})`),
+          el("summary", `Repository prompt (${d.promptPath || `.github/maku/upkeep/${d.routine}.md`})`),
           el("pre", d.repoPromptText!, "routine-prompt-text"),
diff --git a/web/src/routine-editor.ts b/web/src/routine-editor.ts
--- a/web/src/routine-editor.ts
+++ b/web/src/routine-editor.ts
@@ -373,3 +373,3 @@ export async function mountRoutineEditor(
     const repoEgress = detail?.repoEgress ?? cap?.egress ?? [];
-    const promptPath = detail?.promptPath || `.github/agent-factory/upkeep/${routine}.md`;
+    const promptPath = detail?.promptPath || `.github/maku/upkeep/${routine}.md`;
     const initialRepoPromptText = detail?.repoPromptText ?? "";
diff --git a/web/src/settings-api.ts b/web/src/settings-api.ts
--- a/web/src/settings-api.ts
+++ b/web/src/settings-api.ts
@@ -170,3 +170,3 @@ export function conditionWords(st?: { status: { conditions?: Condition[] } }): {
       case "InSync":
-        if (c.status === "True") return { word: "In sync with .github/agent-factory.yaml", tone: "ok" as Tone };
+        if (c.status === "True") return { word: "In sync with the repository's policy file", tone: "ok" as Tone };
         if (c.status === "False") {
@@ -196,3 +196,12 @@ const condition = (r: Report, type: string) => servingStatus(r)?.status.conditio
 
-// fileLine says what the repository's .github/agent-factory.yaml is to its classes now, and only
+// policyFile is the name the repository's policy file has on its default branch.
+export const policyFile = (r: Report) => r.filePath || ".github/maku.yaml";
+
+// moveLine suggests the move of a file still under its old name, undefined otherwise.
+export function moveLine(r: Report): string | undefined {
+  if (policyFile(r) !== ".github/agent-factory.yaml") return undefined;
+  return `This file is .github/maku.yaml now. The old name is read until v0.80: maku repo migrate ${r.repository} opens the pull request that moves it.`;
+}
+
+// fileLine says what the repository's policy file is to its classes now, and only
 // what the report shows to be true; prominent only when it needs the reader's attention: an
@@ -201,3 +210,3 @@ export function fileLine(r: Report): { text: string; prominent: boolean } {
   const state = policyState(r);
-  const F = ".github/agent-factory.yaml";
+  const F = policyFile(r);
   if (state === "not-migrated") {
diff --git a/web/src/settings.ts b/web/src/settings.ts
--- a/web/src/settings.ts
+++ b/web/src/settings.ts
@@ -10,3 +10,3 @@ import { classCard, READING } from "./class-card";
 import type { Sentence } from "./sentence";
-import { cleanCount, conditionWords, blockerActions, explain, fileLine, LADDER_LEGEND, policyState, post, read, servingStatus, timeText, trackRecord } from "./settings-api";
+import { cleanCount, conditionWords, blockerActions, explain, fileLine, moveLine, policyFile, LADDER_LEGEND, policyState, post, read, servingStatus, timeText, trackRecord } from "./settings-api";
 import { policyPage, policiesTable, type PolicyReport } from "./policy-page";
@@ -71,3 +71,3 @@ export interface Report {
   hardening?: Readiness;
-  file?: string; policy?: PolicyFile; factory: string; defaultBranch: string; harnessProfiles: string[] | null; adoptedProfiles?: string[] | null;
+  file?: string; filePath?: string; policy?: PolicyFile; factory: string; defaultBranch: string; harnessProfiles: string[] | null; adoptedProfiles?: string[] | null;
   guardrails: Record<string, unknown>;
@@ -869,2 +869,4 @@ async function repositoryPage(app: HTMLElement, repository: string, get: typeof
   }
+  const move = moveLine(r);
+  if (move) main.append(el("p", move, "file-line"));
 
@@ -938,3 +940,3 @@ async function repositoryPage(app: HTMLElement, repository: string, get: typeof
   if (state === "repository") {
-    main.append(el("h2", "Bindings"), el("p", "The bindings are in .github/agent-factory.yaml, which decides the policies: edit them there, by pull request.", "editor-footer"));
+    main.append(el("h2", "Bindings"), el("p", `The bindings are in ${policyFile(r)}, which decides the policies: edit them there, by pull request.`, "editor-footer"));
   } else if (state !== "not-migrated") {
@@ -984,3 +986,3 @@ function policyHeader(r: Report): HTMLElement {
   }
-  if (state === "repository") head.append(el("p", `The repository's .github/agent-factory.yaml decides the policies; the Repository defers to it.`, "policy-authority"));
+  if (state === "repository") head.append(el("p", `The repository's ${policyFile(r)} decides the policies; the Repository defers to it.`, "policy-authority"));
   const merge = mergeView(r);
```

- [ ] **Step 4: Run everything, build the bundle, commit**

Run: `task ui:test && task ui:build && task ui:check`
Expected: 97 test files pass; `ui:check` reports no difference.

```bash
git add web internal/humanapi/ui/dist
git commit -m "feat(ui): show the policy file's own name and suggest the move"
```

## Task 12: the file's name in the docs and comments

The documents change with the release that writes the new name, not later.

- [ ] **Step 1: Replace**

```bash
set -euo pipefail
git grep -lE '\.github/agent-factory' -- . \
  ':!docs/superpowers' ':!website/content/docs/decisions' ':!website/content/docs/operate/upgrading.md' ':!website/static' \
  ':!*_test.go' ':!*/testdata/*' ':!charts/*/tests/golden/*' ':!web' ':!internal/humanapi/ui/dist' ':!hack' \
  ':!internal/factory/repopath/repopath.go' ':!internal/app/maku.go' ':!internal/app/maku_repo_migrate.go' \
  ':!internal/runctl/rules.go' ':!internal/factory/reconciler/skillrequest.go' ':!charts/agent-factory/templates/routines-catalog.yaml' |
  xargs perl -pi -e 's#\.github/agent-factory(?=\.yaml|/)#.github/maku#g; s#\.github/agent-factory\.yml#.github/maku.yaml#g'
sed -i 's#agent-factory\.yaml give this factory#maku.yaml give this factory#' internal/factory/config/config_test.go
sed -i 's#\.github/agent-factory\.yml#.github/maku.yaml#' internal/summary/fix_test.go
```

About 100 lines change in 48 files. Read the website part of the diff once. Two passages need a hand: in `use/repositories/onboard-a-repository.md` and `reference/config.md#the-ownership-fence`, add "Maku also reads its former name, `.github/agent-factory.yaml`, until v0.80 ([the rename]({{< relref "/docs/operate/upgrading.md#the-chart-and-file-rename" >}}))." once each, where the file is introduced. In `reference/config.md`, the editor line becomes `https://maku.build/schemas/v1alpha1/maku.schema.json`.

- [ ] **Step 2: Regenerate and prove it is complete**

```bash
UPDATE_GOLDEN=1 bash charts/agent-factory/tests/render.sh   # two alert descriptions name the file
git grep -nE '\.github/agent-factory' -- . ':!docs/superpowers' ':!website/content/docs/decisions' \
  ':!website/content/docs/operate/upgrading.md' ':!website/static' ':!*_test.go' ':!*/testdata/*' \
  ':!charts/*/tests/golden/*' ':!internal/humanapi/ui/dist' | cut -d: -f1 | sort | uniq -c
```

Expected, and nothing else: `routines-catalog.yaml` 1, `hack/demo/up.sh` 1, `hack/e2e-stub/Dockerfile` 1, `hack/e2e-stub/issues.go` 2, `maku.go` 2, `maku_repo_migrate.go` 3, `skillrequest.go` 1, `repopath.go` 3, `rules.go` 2, `settings-api.ts` 1, `settings-api.test.ts` 1, and the two sentences step 1 added.

- [ ] **Step 3: Say it on the upgrade page**

At the end of the section `{#the-chart-and-file-rename}`, add:

```markdown
`maku repo migrate owner/name` opens the pull request that moves the file and the directory in one
commit; you merge it. If `CODEOWNERS` or `.policy.yml` names the old paths, the pull request lists
those lines: add the new paths to them first, or the moved file is no longer covered.
```

- [ ] **Step 4: Check, commit, open the PR**

```bash
task check
git add -A && git commit -m "docs: call the policy file .github/maku.yaml"
```

PR title: `feat(maku): write .github/maku.yaml and move a repository to it`

---

# PR 4: publish `maku-core` beside today's charts

Branch `feat/maku-core-chart`, release N. Nothing changes for an install: the umbrella renders byte for byte the same, and `oci://ghcr.io/smana/charts/maku` is still the broker chart.

## Task 13: a script that publishes a chart under its former name

**Files:**
- Create: `hack/chart-alias.sh`, `hack/chart-alias_test.sh`
- Modify: `taskfile.yaml` (the `scripts` task)

**Interfaces:**
- Produces: `chart-alias.sh SRC OLD DST UNTIL`: copies the chart `SRC` to `DST`, named `OLD`, with one line at the top of its notes that ends with the sentence `UNTIL`.

- [ ] **Step 1: Write the failing test**

`hack/chart-alias_test.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
#
# hack/chart-alias.sh publishes a chart under its former name: the same chart but its name and one line
# of its notes, so an install that upgrades under the old name renders the same objects.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
fail() { echo "FAIL: $*" >&2; exit 1; }

for notes in with without; do
  src="$tmp/$notes/new"
  mkdir -p "$src/templates"
  printf 'apiVersion: v2\nname: new\nversion: 1.2.3\n' >"$src/Chart.yaml"
  printf 'kind: ConfigMap\napiVersion: v1\nmetadata: {name: x, labels: {v: "{{ .Chart.Version }}"}}\n' >"$src/templates/cm.yaml"
  [[ $notes == without ]] || printf '{{ .Release.Name }} is installed.\n' >"$src/templates/NOTES.txt"
  bash "$here/chart-alias.sh" "$src" old "$tmp/$notes/old" "old is published until v9."
  diff -r -x Chart.yaml -x NOTES.txt "$src" "$tmp/$notes/old" || fail "$notes notes: the alias differs by more than its name and its notice"
  diff <(sed 's/^name: new$/name: old/' "$src/Chart.yaml") "$tmp/$notes/old/Chart.yaml" || fail "$notes notes: Chart.yaml differs by more than its name"
  {
    echo "DEPRECATED: the chart old is now new, with the same values: oci://ghcr.io/smana/charts/new. old is published until v9."
    cat "$src/templates/NOTES.txt" 2>/dev/null || true
  } | diff - "$tmp/$notes/old/templates/NOTES.txt" || fail "$notes notes: the notice"
  diff <(helm template r "$src" | grep -v '^# Source') <(helm template r "$tmp/$notes/old" | grep -v '^# Source') || fail "$notes notes: the objects differ"
done
if bash "$here/chart-alias.sh" "$tmp/with/new" new "$tmp/x" y 2>/dev/null; then fail "an alias of a chart's own name was made"; fi
if bash "$here/chart-alias.sh" "$tmp/with/new" old "$tmp/with/old" y 2>/dev/null; then fail "an existing directory was written over"; fi
echo "==> chart-alias_test: ok"
```

- [ ] **Step 2: Run it**

Run: `bash hack/chart-alias_test.sh`
Expected: `chart-alias.sh: No such file or directory`.

- [ ] **Step 3: Write the script, and run the test from `task scripts`**

`hack/chart-alias.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
#
# chart-alias.sh SRC OLD DST UNTIL: copy the chart SRC to DST under its former name OLD, which
# releases still publish for a while (docs/operate/upgrading.md#the-chart-and-file-rename). Two things
# differ from SRC: Chart.yaml's name, and one line at the top of NOTES.txt, which ends with UNTIL.
set -euo pipefail
[[ $# -eq 4 && -f $1/Chart.yaml && ! -e $3 ]] || { echo "usage: chart-alias.sh SRC OLD DST UNTIL (DST must not exist)" >&2; exit 2; }
src=$1 old=$2 dst=$3 until=$4
new="$(yq -er .name "$src/Chart.yaml")"
[[ $new != "$old" ]] || { echo "chart-alias: $src is already named $old" >&2; exit 2; }
mkdir -p "$(dirname "$dst")"
cp -R "$src" "$dst"
old="$old" yq -i '.name = env(old)' "$dst/Chart.yaml"
mkdir -p "$dst/templates"
line="DEPRECATED: the chart $old is now $new, with the same values: oci://ghcr.io/smana/charts/$new. $until"
{
  printf '%s\n' "$line"
  [[ ! -f $src/templates/NOTES.txt ]] || cat "$src/templates/NOTES.txt"
} >"$dst/templates/NOTES.txt"
```

```diff
diff --git a/taskfile.yaml b/taskfile.yaml
--- a/taskfile.yaml
+++ b/taskfile.yaml
@@ -70,3 +70,3 @@ tasks:
   scripts:
-    desc: The operator scripts under scripts/, hack/ci-changes.sh, hack/prerelease-publish.sh, hack/values-contract.sh and hack/subissues-probe.sh, against fakes.
+    desc: The operator scripts under scripts/, hack/ci-changes.sh, hack/prerelease-publish.sh, hack/values-contract.sh, hack/chart-alias.sh and hack/subissues-probe.sh, against fakes.
     cmds:
@@ -77,2 +77,3 @@ tasks:
       - bash hack/values-contract_test.sh
+      - bash hack/chart-alias_test.sh
       - bash hack/subissues-probe_test.sh
```

- [ ] **Step 4: Run it again, then commit**

Run: `chmod +x hack/chart-alias*.sh && bash hack/chart-alias_test.sh && shellcheck hack/chart-alias.sh hack/chart-alias_test.sh`
Expected: `==> chart-alias_test: ok`.

```bash
git add hack taskfile.yaml
git commit -m "feat(release): publish a renamed chart under its former name too"
```

## Task 14: `charts/maku` becomes `charts/maku-core`

**Files:**
- Rename: `charts/maku/` to `charts/maku-core/`, `internal/install/schema/maku.json` to `maku-core.json`
- Modify: every file the script below lists, then five by hand

**Interfaces:**
- Produces: the umbrella's dependency `{name: maku-core, alias: maku, repository: "file://../maku-core", condition: maku.enabled}`; a seam's `ValuesKey: "maku"` beside `Chart: "maku-core"` (the field exists, `internal/install/secrets.go`), so every message and every values file still says `maku.`.

- [ ] **Step 1: The mechanical part**

```bash
set -euo pipefail
git mv charts/maku charts/maku-core
git mv internal/install/schema/maku.json internal/install/schema/maku-core.json
sed -i 's/^name: maku$/name: maku-core/' charts/maku-core/Chart.yaml
yq -i '(.dependencies[] | select(.name == "maku")) |= (.name = "maku-core" | .repository = "file://../maku-core" | .alias = "maku")' charts/agent-factory/Chart.yaml
# every path to the chart's directory; a published reference (…/smana/charts/maku) and history keep the name
git grep -lP '(?<!smana/)charts/maku(?![a-z-])' -- . ':!docs/superpowers' ':!website/content/docs/decisions' \
  ':!website/content/docs/operate/upgrading.md' ':!website/static' ':!internal/skillrec' \
  ':!website/content/docs/use/learning/skill-authoring.md' ':!charts/agent-factory/tests/golden' \
  ':!.github/workflows/ghcr-cleanup.yaml' |
  xargs perl -pi -e 's#(?<!smana/)charts/maku(?![a-z-])#charts/maku-core#g'
# the loops that name the charts one by one
sed -i 's/for c in agent-factory maku maku-factory/for c in agent-factory maku-core maku-factory/' taskfile.yaml
sed -i 's/for c in maku maku-factory maku-gateway/for c in maku-core maku-factory maku-gateway/' \
  .github/workflows/ci.yaml .github/workflows/release.yaml charts/agent-factory/tests/schema.sh
# the seams: the chart is maku-core, its key in the umbrella's values is still maku
sed -i 's/Chart: "maku", Value/Chart: "maku-core", ValuesKey: "maku", Value/; s/template("ap.seams", "maku")/template("ap.seams", "maku-core")/' internal/install/secrets.go
sed -i 's/"maku":         "maku",/"maku":         "maku-core",/; s/{"agent-factory", "maku", "maku-factory"/{"agent-factory", "maku-core", "maku-factory"/' internal/install/schema.go
```

`gofmt -w internal/install hack/gen-seams.go` afterwards.

- [ ] **Step 2: See what breaks**

Run: `go test -race -count=1 ./internal/install/`
Expected: FAIL, `TestSeamsTemplate`: `_seams.tpl differs from Seams: run task chart:seams`.

- [ ] **Step 3: The part by hand**

Run `task chart:seams` (it rewrites both `_seams.tpl` and the table of `website/content/docs/install/install-secrets.md`), then:

```diff
diff --git a/.github/workflows/ghcr-cleanup.yaml b/.github/workflows/ghcr-cleanup.yaml
--- a/.github/workflows/ghcr-cleanup.yaml
+++ b/.github/workflows/ghcr-cleanup.yaml
@@ -38,3 +38,3 @@ jobs:
             maku-broker,maku-bridge,maku-browser,maku-factory,maku-harness,maku-run-controller,maku-skillspector,maku-slack,
-            charts/maku-factory,charts/maku,charts/maku-gateway,charts/maku-slack
+            charts/maku-factory,charts/maku,charts/maku-core,charts/maku-gateway,charts/maku-slack
           use-regex: true
diff --git a/.github/workflows/release.yaml b/.github/workflows/release.yaml
--- a/.github/workflows/release.yaml
+++ b/.github/workflows/release.yaml
@@ -204,3 +204,6 @@ jobs:
           # broker and run controller, same version, no dependency.
-          publish charts/maku-core maku
+          publish charts/maku-core maku-core
+          # its name before the rename: `maku` is the whole product from the next minor on.
+          bash hack/chart-alias.sh charts/maku-core maku "$RUNNER_TEMP/alias/maku" "From the next minor release, maku is the whole product."
+          publish "$RUNNER_TEMP/alias/maku" maku
           # the model gateway's objects (D7), consumed alone or through the umbrella.
diff --git a/CONTRIBUTING.md b/CONTRIBUTING.md
--- a/CONTRIBUTING.md
+++ b/CONTRIBUTING.md
@@ -76,3 +76,3 @@ operator, as the database owner, from the `atlas-db-migrations` ConfigMap.
 | A `v*` tag on `main` | The six images `ghcr.io/smana/{maku-broker,maku-bridge,maku-factory,maku-harness,maku-run-controller,maku-slack}:vX.Y.Z` |
-| | The charts `oci://ghcr.io/smana/charts/maku-factory` and `oci://ghcr.io/smana/charts/maku` (the umbrella: broker and run controller), at the tag's version, signed |
+| | The charts `oci://ghcr.io/smana/charts/maku-factory` and `oci://ghcr.io/smana/charts/maku-core` (broker and run controller; also published as `maku`, its former name), at the tag's version, signed |
 | | On the GitHub release: `maku-{os}-{arch}` (linux and darwin, amd64 and arm64), `maku.sha256`, `crd-rooms.yaml` (the `Room` CRD) and `crd-agentruns.yaml` (the quickstart's `AgentRun` CRD) |
diff --git a/charts/agent-factory/templates/externalsecrets.yaml b/charts/agent-factory/templates/externalsecrets.yaml
--- a/charts/agent-factory/templates/externalsecrets.yaml
+++ b/charts/agent-factory/templates/externalsecrets.yaml
@@ -108,3 +108,3 @@ while it writes them, cert-manager's API pair under an issuerRef. One writer per
 {{- if not $name -}}
-{{- fail (printf "externalSecrets.secrets.%s: no Secret name: set %s.%s (docs/install-secrets.md)" $id $s.chart $s.value) -}}
+{{- fail (printf "externalSecrets.secrets.%s: no Secret name: set %s.%s (docs/install-secrets.md)" $id ($s.valuesKey | default $s.chart) $s.value) -}}
 {{- end -}}
diff --git a/charts/maku-core/README.md b/charts/maku-core/README.md
--- a/charts/maku-core/README.md
+++ b/charts/maku-core/README.md
@@ -1,4 +1,4 @@
-# maku chart
+# maku-core chart
 
-The room broker, the run controller (`runController`), and the runs namespace with its default-deny
+Named `maku` before; the values and the objects are the same. The room broker, the run controller (`runController`), and the runs namespace with its default-deny
 policy. It has no factory: install [maku-factory](../maku-factory/README.md) on its own. It ships no
diff --git a/hack/values-contract.sh b/hack/values-contract.sh
--- a/hack/values-contract.sh
+++ b/hack/values-contract.sh
@@ -176,4 +176,12 @@ fi
 
-# pull CHART: the release's chart, its digest cosign-verified as the release workflow's (docs/security.md's
-# identity), its values.yaml and values.schema.json unpacked to $work/old/CHART. A chart the release did
+# published CHART: the name the release published it under, before the rename (until v0.80).
+published() {
+  case "$1" in
+    maku-core) echo maku ;;
+    *) echo "$1" ;;
+  esac
+}
+
+# pull CHART NAME: the release's chart, published as NAME, its digest cosign-verified as the release
+# workflow's (docs/security.md's identity), its values.yaml and values.schema.json unpacked to $work/old/CHART. A chart the release did
 # not publish leaves an empty directory: every key is then "added".
@@ -182,5 +190,5 @@ pull() {
   mkdir -p "$work/old/$1" "$work/tgz"
-  if ! out=$(helm pull "oci://ghcr.io/smana/charts/$1" --version "${tag#v}" -d "$work/tgz" 2>&1); then
-    grep -qiE 'not found|manifest unknown' <<<"$out" || die "helm pull $1 ${tag#v}: $out"
-    echo "values-contract: $tag published no $1 chart" >&2
+  if ! out=$(helm pull "oci://ghcr.io/smana/charts/$2" --version "${tag#v}" -d "$work/tgz" 2>&1); then
+    grep -qiE 'not found|manifest unknown' <<<"$out" || die "helm pull $2 ${tag#v}: $out"
+    echo "values-contract: $tag published no $2 chart" >&2
     return
@@ -188,9 +196,9 @@ pull() {
   d=$(sed -nE 's/^Digest: (sha256:[0-9a-f]{64})$/\1/p' <<<"$out")
-  [[ -n $d ]] || die "helm pull $1 printed no digest: $out"
-  cosign verify "ghcr.io/smana/charts/$1@$d" --certificate-oidc-issuer https://token.actions.githubusercontent.com \
+  [[ -n $d ]] || die "helm pull $2 printed no digest: $out"
+  cosign verify "ghcr.io/smana/charts/$2@$d" --certificate-oidc-issuer https://token.actions.githubusercontent.com \
     --certificate-identity-regexp '^https://github\.com/Smana/maku/\.github/workflows/release\.yaml@refs/tags/v' >/dev/null 2>&1 ||
-    die "ghcr.io/smana/charts/$1@$d is not signed by maku's release workflow"
-  tar -xzf "$work/tgz/$1-${tag#v}.tgz" -C "$work/old/$1" --strip-components=1 --wildcards \
-    "$1/values.yaml" "$1/values.schema.json" 2>/dev/null ||
-    tar -xzf "$work/tgz/$1-${tag#v}.tgz" -C "$work/old/$1" --strip-components=1 "$1/values.yaml"
+    die "ghcr.io/smana/charts/$2@$d is not signed by maku's release workflow"
+  tar -xzf "$work/tgz/$2-${tag#v}.tgz" -C "$work/old/$1" --strip-components=1 --wildcards \
+    "$2/values.yaml" "$2/values.schema.json" 2>/dev/null ||
+    tar -xzf "$work/tgz/$2-${tag#v}.tgz" -C "$work/old/$1" --strip-components=1 "$2/values.yaml"
 }
@@ -201,3 +209,3 @@ for dir in charts/*/; do
   [[ -f $dir/values.yaml ]] || continue
-  pull "$c"
+  pull "$c" "$(published "$c")"
   compare "$c" "$work/old/$c" "$dir" >>"$work/rows"
```

The error message in `externalsecrets.yaml` must print the values key: `tests/render.sh` pins `set maku.runController.gitSecret`. The values contract compares `charts/maku-core` with what the last release published as `maku`.

- [ ] **Step 4: Prove nothing rendered changed**

```bash
git add -A
bash charts/maku-core/tests/render.sh && bash charts/agent-factory/tests/schema.sh
bash charts/agent-factory/tests/render.sh      # compares with the goldens; never UPDATE_GOLDEN here
git diff --cached --stat -- charts/agent-factory/tests/golden
go test -race -count=1 ./internal/install/ ./api/... ./internal/factory/meter/ ./internal/factory/resources/
```

Expected: every script says `checks passed`, the golden `--stat` prints nothing, the tests are `ok`.

- [ ] **Step 5: Prove the replacement is complete**

```bash
git grep -nP '(?<!smana/)charts/maku(?![a-z-])' -- . ':!docs/superpowers' ':!website/content/docs/decisions' ':!website/static'
```

Expected: `# Source: agent-factory/charts/maku/…` lines of the goldens (the alias's path), the history in `operate/upgrading.md`, the example path in `skill-authoring.md` and `internal/skillrec`, `ghcr-cleanup.yaml`. Nothing under `hack/`, `api/` or `taskfile.yaml`.

- [ ] **Step 6: The upgrade page**

Add one row to the table of `{#the-chart-and-file-rename}`, and the paragraph under it:

```markdown
| chart `maku` (the broker and the run controller) | `maku-core` | Published until v0.70.0, where `maku` becomes the whole product |

If you install `oci://ghcr.io/smana/charts/maku` by itself, change its address to
`oci://ghcr.io/smana/charts/maku-core` before you upgrade to v0.70.0. The values, the objects and
the release name stay the same. If you install `agent-factory`, there is nothing to do.
```

- [ ] **Step 7: Check, commit, open the PR**

```bash
task check
git add -A && git commit -m "feat(charts): publish the broker and run controller as maku-core"
```

**For the reviewer.** Do not read the moved files. Check instead:

1. `git diff -M --name-status origin/main | grep -v '^R100'`: under `charts/maku-core`, only `Chart.yaml`, `README.md`, `_seams.tpl` and files with a path in a comment.
2. No golden file is in the diff.
3. `release.yaml` publishes `maku-core`, then `maku` from it.

PR title: `feat(charts): publish the broker and run controller as maku-core`

---

# PR 5: `maku` is the whole product

Branch `feat/umbrella-takes-maku`, release N+1. **Do not merge before Owner tasks B and D are done.** The version `v0.70.0` is written in code and in messages: if N+1 has another number, run `git grep -n 'v0\.70\.0'` over this branch and change each line.

## Task 15: move the two directories

**Files:**
- Rename: `charts/agent-factory/` to `charts/maku/`, `charts/agent-factory-crds/` to `charts/maku-crds/`, `internal/install/schema/agent-factory.json` to `maku.json`
- Modify: every file the script lists

- [ ] **Step 1: The mechanical part**

```bash
set -euo pipefail
# an ignored leftover of a helm dependency build there would make git mv nest the chart inside it
[[ ! -e charts/maku ]] || { echo "charts/maku exists: move it away first" >&2; exit 1; }
git mv charts/agent-factory charts/maku
git mv charts/agent-factory-crds charts/maku-crds
git mv internal/install/schema/agent-factory.json internal/install/schema/maku.json
sed -i 's/^name: agent-factory$/name: maku/' charts/maku/Chart.yaml
sed -i 's/^name: agent-factory-crds$/name: maku-crds/' charts/maku-crds/Chart.yaml
# 1. every path to the two directories and every published reference. The upgrade page, the gate and the
#    wizard's golden trees (a v0.48.0 install) keep the old ones; upgrade.sh is edited by hand.
git grep -lP 'charts/agent-factory(-crds)?(?![a-z-])' -- . ':!docs/superpowers' ':!website/content/docs/decisions' \
  ':!website/content/docs/operate/upgrading.md' ':!website/static' ':!hack/names.sh' ':!hack/names_test.sh' \
  ':!hack/install-e2e/upgrade.sh' ':!internal/install/testdata' |
  xargs perl -pi -e 's#charts/agent-factory-crds(?![a-z-])#charts/maku-crds#g; s#charts/agent-factory(?![a-z-])#charts/maku#g'
# 2. agent-factory-crds is only ever the chart in these trees: no object carries the name
git grep -l 'agent-factory-crds' -- charts api taskfile.yaml hack/quickstart ':!charts/maku/tests/golden' | xargs sed -i 's/agent-factory-crds/maku-crds/g'
sed -i 's#\.\./agent-factory/values-slack#../maku/values-slack#' charts/maku-slack/README.md
# 3. paths the tests join
sed -i 's/"charts", "agent-factory", "tests"/"charts", "maku", "tests"/' internal/install/repo_test.go
sed -i 's/filepath.Join(charts, "agent-factory")/filepath.Join(charts, "maku")/; s#filepath.Join(charts, "agent-factory/values#filepath.Join(charts, "maku/values#' internal/install/{secrets,write}_test.go
# 4. the package's paths, the harnesses' directories, the workflows' copy
sed -i -E "s#\"\\\$pkg\"/agent-factory-\\*\\.tgz#\"\$pkg\"/maku-*.tgz#; s#'agent-factory/values-#'maku/values-#; s#'\\^agent-factory/tests/'#'^maku/tests/'#" charts/maku/tests/render.sh
sed -i 's#\$oci_dir/agent-factory-crds#$oci_dir/maku-crds#g; s#\$oci_dir/agent-factory#$oci_dir/maku#g' hack/demo/up.sh
sed -i 's/for c in agent-factory-crds agent-factory; do/for c in maku-crds maku; do/' hack/install-e2e/gitops.sh
sed -i 's#fluxcd.io/agent-factory-crds#fluxcd.io/maku-crds#; s#fluxcd.io/agent-factory #fluxcd.io/maku #' hack/install-e2e/flux.sh
sed -i 's#charts/agent-factory-crds -n#charts/maku-crds -n#; s#charts/agent-factory \(-n\|>\)#charts/maku \1#' hack/install-e2e/upgrade.sh
sed -i 's/for c in agent-factory maku-core maku-factory/for c in maku maku-core maku-factory/' taskfile.yaml
sed -i 's#\$work/agent-factory#$work/maku#g; s#publish "\$work/maku" agent-factory#publish "$work/maku" maku#; s#publish charts/maku-crds agent-factory-crds#publish charts/maku-crds maku-crds#; s#installed before agent-factory\.#installed before maku.#' .github/workflows/{ci,release}.yaml
```

`gofmt -w internal/install` afterwards. `helm dependency build` leaves `charts/agent-factory/Chart.lock` and `charts/agent-factory/charts/` behind, which `.gitignore` no longer covers: remove them, and say so in the pull request, since every other checkout has them too.

- [ ] **Step 2: See what breaks**

Run: `go vet ./... && go test -race -count=1 ./internal/install/ 2>&1 | grep -E '^(--- FAIL|ok|FAIL)'`
Expected: FAIL. The seams and the schema loader still say `agent-factory`. Do not commit yet.

## Task 16: the guard

**Files:**
- Modify: `charts/maku/values.schema.json`, `charts/maku/templates/_helpers.tpl`
- Test: `charts/maku/tests/schema.sh`

- [ ] **Step 1: Write the failing cases**

```diff
diff --git a/charts/maku/tests/schema.sh b/charts/maku/tests/schema.sh
--- a/charts/maku/tests/schema.sh
+++ b/charts/maku/tests/schema.sh
@@ -28,2 +28,10 @@ rejects 'an unknown top-level key' "additional properties 'postgress' not allowe
 rejects 'profile, removed in v4 step 8' 'removed in v4 step 8: the defaults are production' "${demo[@]}" --set profile=demo
+# The values of the chart that was named maku before v0.70.0 never install the whole product: the schema
+# refuses them with the way out, and so does the gate when the schema is skipped.
+was='charts/maku is now the whole product. For the broker and run controller alone, use charts/maku-core.'
+for key in broker runController; do
+  rejects "the old maku chart's $key" "$was" "${demo[@]}" --set "$key.enabled=true"
+  rejects "the old maku chart's $key, schema skipped" "$was" "${demo[@]}" --skip-schema-validation --set "$key.enabled=true"
+done
+rejects "the old maku chart's quickstart values" "$was" "${img[@]}" -f ../maku-core/values-quickstart.yaml
 rejects 'tls.days 0' "minimum: got 0, want 1" "${demo[@]}" --set tls.days=0
@@ -84,2 +92,2 @@ done
 [[ $fail == 0 ]] || exit 1
-echo "agent-factory schema checks passed"
+echo "maku schema checks passed"
```

- [ ] **Step 2: Run them**

Run: `bash charts/maku/tests/schema.sh`
Expected: `FAIL: the old maku chart's broker fails without 'charts/maku is now the whole product. …'`, and `FAIL: the old maku chart's broker, schema skipped renders`: with the schema skipped, today's chart would install a different product.

- [ ] **Step 3: Refuse them, in both places**

```diff
diff --git a/charts/maku/templates/_helpers.tpl b/charts/maku/templates/_helpers.tpl
--- a/charts/maku/templates/_helpers.tpl
+++ b/charts/maku/templates/_helpers.tpl
@@ -32,2 +32,5 @@ Helm renders before any subchart's template (it is deeper). The defaults are pro
 {{- define "afumbrella.gate" -}}
+{{- if or (hasKey .Values "broker") (hasKey .Values "runController") -}}
+{{- fail "charts/maku is now the whole product. For the broker and run controller alone, use charts/maku-core." -}}
+{{- end -}}
 {{- if hasKey .Values "profile" -}}
diff --git a/charts/maku/values.schema.json b/charts/maku/values.schema.json
--- a/charts/maku/values.schema.json
+++ b/charts/maku/values.schema.json
@@ -82,2 +82,4 @@
     },
+    "broker": {"description": "A key of the chart that was named maku before v0.70.0, now maku-core. The one value it allows is the message a render shows.", "enum": ["removed in v0.70.0: charts/maku is now the whole product. For the broker and run controller alone, use charts/maku-core. (docs/operate/upgrading.md#the-chart-and-file-rename)"]},
+    "runController": {"description": "A key of the chart that was named maku before v0.70.0, now maku-core. The one value it allows is the message a render shows.", "enum": ["removed in v0.70.0: charts/maku is now the whole product. For the broker and run controller alone, use charts/maku-core. (docs/operate/upgrading.md#the-chart-and-file-rename)"]},
     "profile": {"description": "Removed in v4 step 8. The one value it allows is the message a render shows.", "enum": ["removed in v4 step 8: the defaults are production; the demo is -f values-demo.yaml (docs/upgrading.md#the-chart-contract)"]},
```

- [ ] **Step 4: Run them again**

Run: `bash charts/maku/tests/schema.sh`
Expected: `maku schema checks passed`.

## Task 17: the wizard, the seams and the messages

**Files:**
- Modify: `internal/install/{secrets,schema,gitops,write}.go`, `internal/preflight/cluster.go`, `charts/maku/templates/{externalsecrets.yaml,NOTES.txt}`, three `Chart.yaml` descriptions, `charts/maku/tests/identity.sh`, `go.mod`
- Test: `internal/install/write_test.go`

**Interfaces:**
- Produces: `umbrellaChart = "maku"`; `chartNames(version string) (umbrella, crds string)`.

- [ ] **Step 1: Write the failing test**

```diff
diff --git a/internal/install/write_test.go b/internal/install/write_test.go
--- a/internal/install/write_test.go
+++ b/internal/install/write_test.go
@@ -192,2 +192,36 @@ func TestReadmeOrder(t *testing.T) {
 
+// The tree names the charts its version published: before v0.70.0 the chart maku is the broker and the
+// run controller alone, which would take these values and install no factory.
+func TestTreeNamesTheChartsItsVersionPublished(t *testing.T) {
+	for _, tc := range []struct{ version, umbrella, crds string }{
+		{"v0.48.0", "agent-factory", "agent-factory-crds"},
+		{"v0.69.9", "agent-factory", "agent-factory-crds"},
+		{"v0.70.0", "maku", "maku-crds"},
+		{"0.71.2", "maku", "maku-crds"},
+		{"v0.0.0", "maku", "maku-crds"}, // a development build, against this checkout's charts
+	} {
+		t.Run(tc.version, func(t *testing.T) {
+			in := inputs(t, "generic")
+			in.Answers["version"] = tc.version
+			tree, err := Render(in)
+			if err != nil {
+				t.Fatal(err)
+			}
+			for file, want := range map[string][]string{
+				"README.md": {"oci://ghcr.io/smana/charts/" + tc.umbrella + " --version", "oci://ghcr.io/smana/charts/" + tc.crds + " --version"},
+				"gitops/flux.yaml": {"url: oci://ghcr.io/smana/charts/" + tc.umbrella + "\n", "url: oci://ghcr.io/smana/charts/" + tc.crds + "\n",
+					"kind: OCIRepository\n    name: " + tc.umbrella + "\n", "kind: OCIRepository\n    name: " + tc.crds + "\n"},
+				"gitops/argocd.yaml": {"chart: " + tc.umbrella + "\n", "chart: " + tc.crds + "\n"},
+				"crds/values.yaml":   {"# " + tc.crds + ":"},
+			} {
+				for _, w := range want {
+					if !strings.Contains(string(tree[file]), w) {
+						t.Errorf("%s does not hold %q", file, w)
+					}
+				}
+			}
+		})
+	}
+}
+
 // R3: no file outside secrets/ holds a PEM, a client secret or a generated key.
```

The golden trees do not change: their answers install v0.48.0, whose charts have the former names.

- [ ] **Step 2: Run it**

Run: `go test -race -count=1 -run TestTreeNamesTheChartsItsVersionPublished ./internal/install/`
Expected: FAIL for `v0.70.0`, `0.71.2` and `v0.0.0`.

- [ ] **Step 3: Name the charts**

````diff
diff --git a/go.mod b/go.mod
--- a/go.mod
+++ b/go.mod
@@ -31,2 +31,3 @@ require (
 	go.yaml.in/yaml/v3 v3.0.6
+	golang.org/x/mod v0.43.0
 	golang.org/x/net v0.65.0
@@ -195,3 +196,2 @@ require (
 	golang.org/x/exp v0.0.0-20261113113407-e3970619a1a4 // indirect
-	golang.org/x/mod v0.43.0 // indirect
 	golang.org/x/sys v0.51.0 // indirect
diff --git a/internal/install/gitops.go b/internal/install/gitops.go
--- a/internal/install/gitops.go
+++ b/internal/install/gitops.go
@@ -8,2 +8,3 @@ import (
 
+	"golang.org/x/mod/semver"
 	"sigs.k8s.io/yaml"
@@ -19,2 +20,15 @@ func chartVersion(v string) string { return strings.TrimPrefix(v, "v") }
 
+// renamedIn is the first release whose chart maku is the whole product. In an older one, maku is the
+// broker and the run controller alone (maku-core since) and accepts these values without a word.
+const renamedIn = "v0.70.0"
+
+// chartNames are the umbrella's chart and its CRDs' as release version published them: their former
+// names before renamedIn. A development build (v0.0.0) has the current ones.
+func chartNames(version string) (umbrella, crds string) {
+	if v := "v" + chartVersion(version); v != "v0.0.0" && semver.Compare(v, renamedIn) < 0 {
+		return "agent-factory", "agent-factory-crds"
+	}
+	return umbrellaChart, "maku-crds"
+}
+
 func docs(objs ...map[string]any) ([]byte, error) {
@@ -36,2 +50,3 @@ func fluxFiles(in Inputs, vals map[string]any) ([]byte, error) {
 	ns, rel, ver := in.ns(), a.String("release"), a.String("version")
+	umbrella, crds := chartNames(ver)
 	oci := func(name string) map[string]any {
@@ -45,7 +60,7 @@ func fluxFiles(in Inputs, vals map[string]any) ([]byte, error) {
 		{"apiVersion": "v1", "kind": "Namespace", "metadata": map[string]any{"name": ns}},
-		oci("agent-factory-crds"),
-		oci("agent-factory"),
+		oci(crds),
+		oci(umbrella),
 		{"apiVersion": "helm.toolkit.fluxcd.io/v2", "kind": "HelmRelease",
 			"metadata": map[string]any{"name": rel + "-crds", "namespace": ns},
-			"spec": map[string]any{"interval": "10m", "chartRef": map[string]any{"kind": "OCIRepository", "name": "agent-factory-crds"},
+			"spec": map[string]any{"interval": "10m", "chartRef": map[string]any{"kind": "OCIRepository", "name": crds},
 				"values": map[string]any{"keep": true}}},
@@ -67,3 +82,3 @@ func fluxFiles(in Inputs, vals map[string]any) ([]byte, error) {
 		"metadata": map[string]any{"name": rel, "namespace": ns},
-		"spec": map[string]any{"interval": "10m", "chartRef": map[string]any{"kind": "OCIRepository", "name": "agent-factory"},
+		"spec": map[string]any{"interval": "10m", "chartRef": map[string]any{"kind": "OCIRepository", "name": umbrella},
 			"dependsOn": deps,
@@ -84,2 +99,3 @@ func argoFiles(in Inputs, vals map[string]any) ([]byte, error) {
 	ns, rel, ver := in.ns(), a.String("release"), a.String("version")
+	umbrella, crds := chartNames(ver)
 	app := func(name, wave string, source map[string]any, opts ...string) map[string]any {
@@ -96,3 +112,3 @@ func argoFiles(in Inputs, vals map[string]any) ([]byte, error) {
 	objs := []map[string]any{
-		app(rel+"-crds", "0", map[string]any{"repoURL": strings.TrimPrefix(chartRegistry, "oci://"), "chart": "agent-factory-crds", "targetRevision": chartVersion(ver),
+		app(rel+"-crds", "0", map[string]any{"repoURL": strings.TrimPrefix(chartRegistry, "oci://"), "chart": crds, "targetRevision": chartVersion(ver),
 			"helm": map[string]any{"valuesObject": map[string]any{"keep": true}}}),
@@ -102,3 +118,3 @@ func argoFiles(in Inputs, vals map[string]any) ([]byte, error) {
 	}
-	objs = append(objs, app(rel, "2", map[string]any{"repoURL": strings.TrimPrefix(chartRegistry, "oci://"), "chart": "agent-factory", "targetRevision": chartVersion(ver),
+	objs = append(objs, app(rel, "2", map[string]any{"repoURL": strings.TrimPrefix(chartRegistry, "oci://"), "chart": umbrella, "targetRevision": chartVersion(ver),
 		"helm": map[string]any{"releaseName": rel, "skipCrds": true, "valuesObject": vals}}))
@@ -117,2 +133,3 @@ func readme(in Inputs, t Tree) []byte {
 	ns, rel, ver := in.ns(), a.String("release"), a.String("version")
+	umbrella, crds := chartNames(ver)
 	var b strings.Builder
@@ -121,3 +138,3 @@ func readme(in Inputs, t Tree) []byte {
 	b.WriteString("| `values.yaml` | the umbrella's values (the defaults are production): no secret value |\n")
-	b.WriteString("| `crds/values.yaml` | `agent-factory-crds`' values |\n")
+	fmt.Fprintf(&b, "| `crds/values.yaml` | `%s`' values |\n", crds)
 	dbMode := defaultStr(a, "database.mode", "external")
@@ -161,3 +178,3 @@ func readme(in Inputs, t Tree) []byte {
 	b.WriteString("\n## Then, in order\n\n```bash\n")
-	fmt.Fprintf(&b, "helm install %s-crds %s/agent-factory-crds --version %s -n %s --create-namespace -f crds/values.yaml\n", rel, chartRegistry, chartVersion(ver), ns)
+	fmt.Fprintf(&b, "helm install %s-crds %s/%s --version %s -n %s --create-namespace -f crds/values.yaml\n", rel, chartRegistry, crds, chartVersion(ver), ns)
 	if a.Bool("models.controller") {
@@ -176,3 +193,3 @@ func readme(in Inputs, t Tree) []byte {
 	}
-	fmt.Fprintf(&b, "helm install %s %s/agent-factory --version %s -n %s -f values.yaml\n", rel, chartRegistry, chartVersion(ver), ns)
+	fmt.Fprintf(&b, "helm install %s %s/%s --version %s -n %s -f values.yaml\n", rel, chartRegistry, umbrella, chartVersion(ver), ns)
 	fmt.Fprintf(&b, "kubectl apply -n %s -f factory/\n", ns)
diff --git a/internal/install/schema.go b/internal/install/schema.go
--- a/internal/install/schema.go
+++ b/internal/install/schema.go
@@ -47,3 +47,3 @@ func schemaSet() (schemas, error) {
 		docs := map[string]any{}
-		for _, chart := range []string{"agent-factory", "maku-core", "maku-factory", "maku-gateway", "maku-slack"} {
+		for _, chart := range []string{umbrellaChart, "maku-core", "maku-factory", "maku-gateway", "maku-slack"} {
 			raw, err := schemaFS.ReadFile("schema/" + chart + ".json")
@@ -80,3 +80,3 @@ func targets(path string) []target {
 	parts := strings.Split(path, ".")
-	ts := []target{{"agent-factory", parts}}
+	ts := []target{{umbrellaChart, parts}}
 	if sub, ok := subcharts[parts[0]]; ok && len(parts) > 1 {
diff --git a/internal/install/secrets.go b/internal/install/secrets.go
--- a/internal/install/secrets.go
+++ b/internal/install/secrets.go
@@ -96,2 +96,5 @@ var (
 
+// umbrellaChart is the whole product's chart, whose values hold every other chart's under its key.
+const umbrellaChart = "maku"
+
 // UmbrellaKey is the seam's chart's key in the umbrella's values.
@@ -117,3 +120,3 @@ var Seams = []Seam{
 		MountPath: "/etc/room-broker/db-ca", Optional: true, Doc: "The database's CA, for `sslmode=verify-full&sslrootcert=/etc/room-broker/db-ca/ca.crt`"},
-	{ID: "databasePasswords", Component: "rooms-db (demo)", Chart: "agent-factory", Default: "rooms-db-passwords", Namespace: Release,
+	{ID: "databasePasswords", Component: "rooms-db (demo)", Chart: umbrellaChart, Default: "rooms-db-passwords", Namespace: Release,
 		Keys:   []Key{{Name: "postgres", Required: true}, {Name: "rooms_owner", Required: true}, {Name: "rooms_broker", Required: true}, {Name: "rooms_retention", Required: true}},
@@ -168,3 +171,3 @@ var Seams = []Seam{
 		ReadAs: File, MountPath: "/etc/agent-factory-api-tls", Optional: true, Generated: GeneratedCertManager, Doc: "The run API's serving pair (`api.tls`), cert-manager's when `issuerRef` is set"},
-	{ID: "webProxy", Component: "rooms-web-proxy", Chart: "agent-factory", Value: "webProxy.existingSecret", Namespace: Release,
+	{ID: "webProxy", Component: "rooms-web-proxy", Chart: umbrellaChart, Value: "webProxy.existingSecret", Namespace: Release,
 		Keys: []Key{{Name: "client-id", Required: true, From: "webProxy.keys.clientID", Doc: "the web client"},
@@ -269,3 +272,3 @@ func Names(umbrella map[string]any) map[string]string {
 		vals := umbrella
-		if s.Chart != "agent-factory" {
+		if s.Chart != umbrellaChart {
 			vals, _ = umbrella[s.UmbrellaKey()].(map[string]any)
diff --git a/internal/install/write.go b/internal/install/write.go
--- a/internal/install/write.go
+++ b/internal/install/write.go
@@ -48,3 +48,4 @@ func Render(in Inputs) (Tree, error) {
 	}
-	if t["crds/values.yaml"], err = yamlDoc("# agent-factory-crds: keep the CRDs, and every Room and Task, on uninstall.\n", map[string]any{"keep": true}); err != nil {
+	_, crds := chartNames(in.Answers.String("version"))
+	if t["crds/values.yaml"], err = yamlDoc("# "+crds+": keep the CRDs, and every Room and Task, on uninstall.\n", map[string]any{"keep": true}); err != nil {
 		return nil, err
diff --git a/internal/preflight/cluster.go b/internal/preflight/cluster.go
--- a/internal/preflight/cluster.go
+++ b/internal/preflight/cluster.go
@@ -105,3 +105,3 @@ func crds(ctx context.Context, c client.Reader, want []CRD) []Result {
 		case apierrors.IsNotFound(err):
-			out = append(out, Result{Outcome: Fail, Code: "crd_missing", Message: fmt.Sprintf("CRD %s is not installed: install the agent-factory-crds chart first", w.Name)})
+			out = append(out, Result{Outcome: Fail, Code: "crd_missing", Message: fmt.Sprintf("CRD %s is not installed: install the maku-crds chart first", w.Name)})
 			continue
````

```diff
diff --git a/charts/maku-core/Chart.yaml b/charts/maku-core/Chart.yaml
--- a/charts/maku-core/Chart.yaml
+++ b/charts/maku-core/Chart.yaml
@@ -2,3 +2,3 @@ apiVersion: v2
 name: maku-core
-description: "The agent platform in one chart: the room broker and the run controller."
+description: "The room broker and the run controller."
 type: application
diff --git a/charts/maku-crds/Chart.yaml b/charts/maku-crds/Chart.yaml
--- a/charts/maku-crds/Chart.yaml
+++ b/charts/maku-crds/Chart.yaml
@@ -2,3 +2,3 @@ apiVersion: v2
 name: maku-crds
-description: "The agent factory's CustomResourceDefinitions (Rooms, AgentRuns, Tasks, Factories, Repositories, MergePolicies, Routines, Projects), as templates every tool upgrades: install before agent-factory."
+description: "Maku's CustomResourceDefinitions (Rooms, AgentRuns, Tasks, Factories, Repositories, MergePolicies, Routines, Projects), as templates every tool upgrades: install before maku."
 type: application
diff --git a/charts/maku/Chart.yaml b/charts/maku/Chart.yaml
--- a/charts/maku/Chart.yaml
+++ b/charts/maku/Chart.yaml
@@ -2,3 +2,3 @@ apiVersion: v2
 name: maku
-description: "The agent factory on a plain kind or k3d cluster: maku and maku-factory, plus the broker's TLS (generated by Helm) and a single-replica Postgres."
+description: "The whole product in one chart: the broker and run controller (maku-core), the factory, the model gateway and the Slack App, plus the broker's TLS (generated by Helm) and a single-replica Postgres."
 type: application
diff --git a/charts/maku/templates/NOTES.txt b/charts/maku/templates/NOTES.txt
--- a/charts/maku/templates/NOTES.txt
+++ b/charts/maku/templates/NOTES.txt
@@ -1,2 +1,2 @@
-agent-factory installed in {{ .Release.Namespace }}.
+Maku is installed in {{ .Release.Namespace }}.
 The broker's TLS and the rooms database are generated by this chart and kept on uninstall
diff --git a/charts/maku/templates/externalsecrets.yaml b/charts/maku/templates/externalsecrets.yaml
--- a/charts/maku/templates/externalsecrets.yaml
+++ b/charts/maku/templates/externalsecrets.yaml
@@ -54,3 +54,3 @@ while it writes them, cert-manager's API pair under an issuerRef. One writer per
 {{- $vals := $.Values -}}
-{{- if ne $s.chart "agent-factory" -}}
+{{- if ne $s.chart "maku" -}}
 {{- $key := $s.valuesKey | default $s.chart -}}
@@ -108,3 +108,3 @@ while it writes them, cert-manager's API pair under an issuerRef. One writer per
 {{- if not $name -}}
-{{- fail (printf "externalSecrets.secrets.%s: no Secret name: set %s.%s (docs/install-secrets.md)" $id ($s.valuesKey | default $s.chart) $s.value) -}}
+{{- fail (printf "externalSecrets.secrets.%s: no Secret name: set %s (docs/install-secrets.md)" $id (ternary $s.value (printf "%s.%s" ($s.valuesKey | default $s.chart) $s.value) (eq $s.chart "maku"))) -}}
 {{- end -}}
diff --git a/charts/maku/tests/identity.sh b/charts/maku/tests/identity.sh
--- a/charts/maku/tests/identity.sh
+++ b/charts/maku/tests/identity.sh
@@ -346,4 +346,4 @@ YAML
   [[ $(k -n "$NS" get deploy agent-factory -o jsonpath='{.metadata.uid}') == "$uid" ]] || die "the upgrade to the umbrella replaced the factory's Deployment"
-  [[ $(h history identity -n "$NS" -o json | jq -r 'map(.chart) | join(" ")') == "maku-factory-0.0.0 agent-factory-0.0.0" ]] ||
-    die "the release's history is not maku-factory then agent-factory: $(h history identity -n "$NS")"
+  [[ $(h history identity -n "$NS" -o json | jq -r 'map(.chart) | join(" ")') == "maku-factory-0.0.0 maku-0.0.0" ]] ||
+    die "the release's history is not maku-factory then maku: $(h history identity -n "$NS")"
   echo "ok   maku-factory alone upgraded to the umbrella (maku.enabled false): the same release, the factory's Deployment UID kept"
```

- [ ] **Step 4: Regenerate, then run**

```bash
go mod tidy
task chart:seams
UPDATE_GOLDEN=1 bash charts/maku/tests/render.sh
git add -A
git diff --cached -M -U0 origin/main -- charts/maku/tests/golden charts/agent-factory/tests/golden | grep '^[-+]' | grep -vE '^(\+\+\+|---)|^[-+]# Source: ' ; echo "objects changed: $?"
go test -race -count=1 ./internal/install/ ./internal/preflight/ ./api/... ./internal/factory/{config,meter,resources}/
```

Expected: `objects changed: 1` with no line above it (grep found nothing), and every test `ok`. **This is acceptance 1's proof on paper:** the same objects, only `# Source:` comments differ.

- [ ] **Step 5: Commit**

```bash
git commit -am "feat(charts)!: the maku chart is the whole product"
```

with this body, which the release notes lead with:

```text
BREAKING CHANGE: oci://ghcr.io/smana/charts/maku is now the whole product. For the broker and the
run controller alone, use charts/maku-core, which has the same values and objects. The chart
agent-factory is published under its old name until v0.80: an install that uses it has nothing to do.
```

## Task 18: publish both names

**Files:**
- Modify: `.github/workflows/{release,ghcr-cleanup}.yaml`, `hack/values-contract.sh`, `hack/install-e2e/upgrade.sh`

- [ ] **Step 1: The release job, the contract and the upgrade test**

```diff
diff --git a/.github/workflows/ghcr-cleanup.yaml b/.github/workflows/ghcr-cleanup.yaml
--- a/.github/workflows/ghcr-cleanup.yaml
+++ b/.github/workflows/ghcr-cleanup.yaml
@@ -38,3 +38,3 @@ jobs:
             maku-broker,maku-bridge,maku-browser,maku-factory,maku-harness,maku-run-controller,maku-skillspector,maku-slack,
-            charts/maku-factory,charts/maku,charts/maku-core,charts/maku-gateway,charts/maku-slack
+            charts/maku-factory,charts/maku,charts/maku-core,charts/maku-crds,charts/maku-gateway,charts/maku-slack
           use-regex: true
diff --git a/.github/workflows/release.yaml b/.github/workflows/release.yaml
--- a/.github/workflows/release.yaml
+++ b/.github/workflows/release.yaml
@@ -205,5 +205,2 @@ jobs:
           publish charts/maku-core maku-core
-          # its name before the rename: `maku` is the whole product from the next minor on.
-          bash hack/chart-alias.sh charts/maku-core maku "$RUNNER_TEMP/alias/maku" "From the next minor release, maku is the whole product."
-          publish "$RUNNER_TEMP/alias/maku" maku
           # the model gateway's objects (D7), consumed alone or through the umbrella.
@@ -227,2 +224,7 @@ jobs:
           publish "$work/maku" maku
+          # Their names before the rename, until v0.80: the same charts with a line in the notes.
+          bash hack/chart-alias.sh charts/maku-crds agent-factory-crds "$RUNNER_TEMP/alias/agent-factory-crds" "agent-factory-crds is published until v0.80."
+          publish "$RUNNER_TEMP/alias/agent-factory-crds" agent-factory-crds
+          bash hack/chart-alias.sh "$work/maku" agent-factory "$RUNNER_TEMP/alias/agent-factory" "agent-factory is published until v0.80."
+          publish "$RUNNER_TEMP/alias/agent-factory" agent-factory
 
diff --git a/hack/install-e2e/upgrade.sh b/hack/install-e2e/upgrade.sh
--- a/hack/install-e2e/upgrade.sh
+++ b/hack/install-e2e/upgrade.sh
@@ -88,2 +88,3 @@ from_install() {
   step "install $FROM: its CRD chart, agentgateway's CRDs, the Secrets, its umbrella, factory/"
+  # A release publishes both names until v0.80: this is an install that never heard of the new ones.
   pull_verified agent-factory-crds
diff --git a/hack/values-contract.sh b/hack/values-contract.sh
--- a/hack/values-contract.sh
+++ b/hack/values-contract.sh
@@ -179,3 +179,4 @@ published() {
   case "$1" in
-    maku-core) echo maku ;;
+    maku) echo agent-factory ;;
+    maku-crds) echo agent-factory-crds ;;
     *) echo "$1" ;;
```

The umbrella's alias is made from the built copy (`$work/maku`, after `helm dependency build`), so both packages carry the same subcharts. `ci.yaml` publishes a pull request's charts under the new names only; it has never published the broker chart, and still does not.

- [ ] **Step 2: Rehearse the aliases offline**

```bash
work=$(mktemp -d); cp -R charts "$work/"; helm dependency build "$work/charts/maku" >/dev/null
bash hack/chart-alias.sh "$work/charts/maku" agent-factory "$work/old" "agent-factory is published until v0.80."
base=$(git merge-base origin/main HEAD); mkdir "$work/base"; git archive "$base" charts | tar -x -C "$work/base"
helm dependency build "$work/base/charts/agent-factory" >/dev/null
d='v0.0.0@sha256:0000'
render() { (cd "$1" && helm template af . -n maku -f values-demo.yaml -f tests/values-demo-secret.yaml \
  --set maku.broker.image.tag=$d --set maku.runController.image.tag=$d --set maku.runController.images.harness.tag=$d \
  --set maku.runController.images.bridge.tag=$d --set maku-factory.image.tag=$d --set demo.model.baseURL=http://m.example.test/v1 \
  --set demo.model.name=m1 --set demo.model.apiKey=k1 --set demo.githubApp.id=1 --set demo.githubApp.privateKey=p | bash tests/normalize.sh); }
diff <(render "$work/base/charts/agent-factory") <(render "$work/old") && echo "the alias is today's chart"
head -1 "$work/old/templates/NOTES.txt"
```

Expected: `the alias is today's chart`, then the `DEPRECATED:` line.

- [ ] **Step 3: Run the scripts' tests**

Run: `bash charts/maku-crds/tests/render.sh && bash hack/values-contract_test.sh && bash hack/install-e2e/lib_test.sh && bash hack/quickstart/check.sh && bash hack/demo/lib_test.sh && bash hack/ci-changes_test.sh && bash hack/agentgateway-vendor.sh check`
Expected: each passes.

- [ ] **Step 4: Prove the replacement is complete**

```bash
git grep -nP 'charts/agent-factory(?![a-z-])|charts/agent-factory-crds' -- . ':!docs/superpowers' ':!website/content/docs/decisions' ':!website/static' | cut -d: -f1 | sort | uniq -c
```

Expected: `operate/upgrading.md`, `hack/names.sh`, `hack/names_test.sh`, and the wizard's golden trees. Nothing else.

- [ ] **Step 5: The upgrade page**

The table's chart rows become:

```markdown
| chart `agent-factory` | `maku` | Published until v0.80 |
| chart `agent-factory-crds` | `maku-crds` | Published until v0.80 |
| chart `maku` (the broker and the run controller) | `maku-core` | Taken over by the whole product in v0.70.0 |
```

and the paragraph under it:

```markdown
To change names, run the same `helm upgrade` with the new address: your release name, your values
file and every object stay the same. The values of the former `maku` chart are refused by the new
one, with "charts/maku is now the whole product. For the broker and run controller alone, use
charts/maku-core."
```

Under `{#unreleased}`, the first item is the text of Task 17's `BREAKING CHANGE`.

- [ ] **Step 6: Check, commit, open the PR**

```bash
task check
git add -A && git commit -m "feat(release): publish agent-factory and agent-factory-crds as aliases until v0.80"
```

Then ask CI for the live proof of acceptance 1: the upgrade leg of `demo-e2e.yaml` installs the newest release's `agent-factory` and upgrades it to `charts/maku` with the same values file.

**For the reviewer.** About a hundred files move without a change. Check instead:

1. `git diff -M --name-status origin/main | grep -v '^R100'`: every line is a path, a name or a file this PR's tasks name.
2. The golden command of Task 17 step 4 prints nothing.
3. `charts/maku/values.schema.json`, `_helpers.tpl` and `tests/schema.sh`: the guard.
4. `release.yaml`: four names published for two charts, the aliases from the built copy.
5. No Deployment, ServiceAccount, Secret, lease or label name in the diff.

PR title: `feat(charts)!: the maku chart is the whole product`

---

# PR 6: words and the names gate

Branch `docs/rename-words`, same release as PR 5.

## Task 19: refuse the old names

**Files:**
- Modify: `hack/names.sh`, `hack/names_test.sh`, seven reader pages, four diagrams

- [ ] **Step 1: Write the failing test**

```diff
diff --git a/hack/names_test.sh b/hack/names_test.sh
--- a/hack/names_test.sh
+++ b/hack/names_test.sh
@@ -25,3 +25,2 @@ printf 'see cmd/agent-factory/main.go\n' > "$tmp/docs/bad-path.md"
 printf 'helm pull oci://ghcr.io/smana/charts/agent-platform\n' > "$tmp/docs/bad-chart.md"
-printf 'the umbrella chart is charts/agent-factory, at oci://ghcr.io/smana/charts/agent-factory and agent-factory-crds\n' > "$tmp/docs/ok-umbrella.md"
 out=$(bash "$here/names.sh" "$tmp" 2>&1 || true)
@@ -31,3 +30,3 @@ done
 grep -q 'FAIL: an old name' <<<"$out"
-if grep -qE 'superpowers|humanapi|ok(-oidc|-umbrella)?\.md|history\.md' <<<"$out"; then echo "unexpected match: $out"; exit 1; fi
+if grep -qE 'superpowers|humanapi|ok(-oidc)?\.md|history\.md' <<<"$out"; then echo "unexpected match: $out"; exit 1; fi
 # Phase 2: the group as a group fails; a label or annotation key and the lease pass (plan D1, D12).
@@ -65,2 +64,19 @@ grep -q '^docs/bad-site.md:1:' <<<"$out" || { echo "names.sh missed docs/bad-sit
 if grep -qE 'ok-group\.md|superpowers' <<<"$out"; then echo "the CRD group or the history was refused: $out"; exit 1; fi
+# The names before v0.70.0: the umbrella chart, its CRD chart, a repository's file and its directory are
+# refused outside the history, the upgrade page and what still serves them; the identities pass.
+printf 'helm install af oci://ghcr.io/smana/charts/agent-factory\n' > "$tmp/docs/bad-umbrella.md"
+printf 'helm install af-crds charts/agent-factory-crds -n maku\n' > "$tmp/bad-crds.sh"
+printf 'install the `agent-factory-crds` chart first\n' > "$tmp/docs/bad-crds-prose.md"
+printf 'commit `.github/agent-factory.yaml` on the default branch\n' > "$tmp/docs/bad-file.md"
+printf 'notes: .github/agent-factory/steering/docs.md\n' > "$tmp/bad-dir.yaml"
+mkdir -p "$tmp/internal/factory/repopath" "$tmp/website/content/docs/operate"
+printf 'const OldFile = ".github/agent-factory.yaml"\n' > "$tmp/internal/factory/repopath/repopath.go"
+printf '| `.github/agent-factory.yaml` | `.github/maku.yaml` |\n| `charts/agent-factory` | `charts/maku` |\n' > "$tmp/website/content/docs/operate/upgrading.md"
+printf 'kubectl logs deploy/agent-factory; helm history agent-factory-crds; the label factory/ready; app.kubernetes.io/part-of=agent-factory; /etc/agent-factory/config.yaml\n' > "$tmp/docs/ok-identities.md"
+printf 'read charts/agent-factory and .github/agent-factory.yaml\n' > "$tmp/docs/superpowers/plans/rename.md"
+out=$(bash "$here/names.sh" "$tmp" 2>&1 || true)
+for f in docs/bad-umbrella.md bad-crds.sh docs/bad-crds-prose.md docs/bad-file.md bad-dir.yaml; do
+  grep -q "^$f:1:" <<<"$out" || { echo "names.sh missed $f"; exit 1; }
+done
+if grep -qE 'ok-identities\.md|repopath|upgrading\.md|superpowers' <<<"$out"; then echo "an identity, a reader of the old name or the history was refused: $out"; exit 1; fi
 # Local agent worktrees under .claude/ are copies of the tree: the gates must never read them (S-11).
```

- [ ] **Step 2: Run it**

Run: `bash hack/names_test.sh`
Expected: `names.sh missed docs/bad-umbrella.md`.

- [ ] **Step 3: Teach the gate, each exception with its reason**

```diff
diff --git a/hack/names.sh b/hack/names.sh
--- a/hack/names.sh
+++ b/hack/names.sh
@@ -25,3 +25,2 @@ history='carry the `Smana/agent-platform` identity'
 old='room-broker|room-bridge|agent-factory|agent-harness|run-controller|factory-slack-app'
-# charts/agent-factory is the umbrella chart again (maku + maku-factory + a demo database), not the pre-v0.30.0 chart. From v4 rollout step 1 it is published again at ghcr.io/smana/charts/agent-factory (the pre-v0.30.0 package is gone from the registry), so only charts/agent-platform stays guarded.
 artifacts="Smana/agent-platform|ghcr\\.io/smana/($old)([^a-z-]|\$)|charts/agent-platform([^a-z-]|\$)|ghcr\\.io/smana/charts/agent-platform|(cmd|images)/(roomctl|$old)([^a-z-]|\$)"
@@ -37,2 +36,23 @@ old_site='https?://maku\.ogenki\.io'
 slack_allow=(':!docs/upgrading.md' ':!website/content/docs/operate/upgrading.md' ':!internal/metrics/metrics_test.go' ':!internal/app/slackapp/slackapp_test.go')
+# The names before v0.70.0 (docs/operate/upgrading.md#the-chart-and-file-rename): the umbrella chart
+# agent-factory and its agent-factory-crds, and a repository's .github/agent-factory.yaml and
+# .github/agent-factory/. Identities keep the word: the Deployment, ServiceAccount, lease and default
+# release name agent-factory, the release agent-factory-crds, the factory/* labels and /factory comments.
+# Both names are served until v0.80, so what serves, protects or tests the old one says it:
+renamed_charts='charts/agent-factory(-crds)?([^a-z-]|$)|`agent-factory-crds`|\.\./agent-factory(-crds)?/'
+chart_allow=(':!website/content/docs/operate/upgrading.md'
+  # the wizard's tree for a release before v0.70.0
+  ':!internal/install/testdata/golden')
+renamed_file='\.github/agent-factory'
+file_allow=(':!website/content/docs/operate/upgrading.md' ':!*_test.go' ':!*/testdata/*'
+  # the one place that holds the names, the command that moves them, its help
+  ':!internal/factory/repopath/repopath.go' ':!internal/app/maku_repo_migrate.go' ':!internal/app/maku.go'
+  # what protects both names: the runs' rules, the routines' protected paths and their goldens, the skill brief
+  ':!internal/runctl/rules.go' ':!charts/maku/templates/routines-catalog.yaml' ':!charts/maku/tests/golden'
+  ':!internal/factory/reconciler/skillrequest.go'
+  # the page's hint to move, and the demo's check of a repository made before the move
+  ':!web/src/settings-api.ts' ':!web/test/settings-api.test.ts' ':!hack/demo/up.sh'
+  # the e2e stub also serves the newest published release (hack/install-e2e/upgrade.sh), which may read
+  # the old name only: move it once that release reads both
+  ':!hack/e2e-stub')
 # The instruments keep their old strings in Go; the exporter serves maku_ names only (v0.31.0). The
@@ -54,2 +74,4 @@ hits="$( { git grep --untracked -nIE "$artifacts" -- . "${allow[@]}" | grep -vF
           git grep --untracked -nIE "$slack_metrics" -- . "${allow[@]}" "${slack_allow[@]}" || true
+          git grep --untracked -nIE "$renamed_charts" -- . "${allow[@]}" "${chart_allow[@]}" || true
+          git grep --untracked -nIE "$renamed_file" -- . "${allow[@]}" "${file_allow[@]}" || true
           git grep --untracked -nIE "$old_site" -- . "${allow[@]}" || true; } )"
```

- [ ] **Step 4: Run both; the gate lists what is left**

Run: `bash hack/names_test.sh && bash hack/names.sh`
Expected: the test passes; the gate prints the pages and diagrams of step 5.

- [ ] **Step 5: The last words**

```bash
git grep -l '`agent-factory-crds`' -- website/content ':!website/content/docs/decisions' ':!website/content/docs/operate/upgrading.md' |
  xargs sed -i 's/`agent-factory-crds`/`maku-crds`/g'
d=website/static/images/diagrams
for f in docs-reference-merge-policies-concepts docs-use-repositories-onboard-a-repository-onboard-a-repository \
  docs-contributing-one-run-quickstart-prerequisites docs-operate-upgrading-how-an-upgrade-runs; do
  sed -i 's#\.github/agent-factory\.yaml#.github/maku.yaml#g; s#\.github/agent-factory/#.github/maku/#g
    s#left&quot;&gt;agent-factory-crds&lt;#left\&quot;\&gt;maku-crds\&lt;#g; s#left">agent-factory-crds<#left">maku-crds<#g' "$d/$f".{drawio,svg}
done
```

Then read, and fix by hand, the prose that calls the umbrella "the `agent-factory` chart" or "the agent-factory umbrella": the gate cannot tell it from the Deployment of that name.

```bash
git grep -nE '(agent-factory`?|`agent-factory`) (umbrella|chart)|(chart|umbrella) `agent-factory`' -- website README.md charts CONTRIBUTING.md ':!website/content/docs/decisions' ':!website/content/docs/operate/upgrading.md'
```

Look at the four diagrams once in `task docs:serve`: the shorter names must still sit inside their boxes.

- [ ] **Step 6: Prove acceptance 6, commit, open the PR**

```bash
bash hack/names.sh          # ==> names: no old artifact name outside the historical docs
task check
git add -A && git commit -m "docs: use the new chart and file names, and refuse the old ones"
```

PR title: `docs: use the new chart and file names, and refuse the old ones`

---

# Owner tasks

These are outside this repository, or need a decision or a login that an agent does not have.

## A. After release N is published

- [ ] Make the new package public: GitHub, Packages, `charts/maku-core`, Package settings, Change visibility. A new GHCR package starts private, and the platform's pull would fail. After release N+1, do the same for `charts/maku-crds`.

## B. `ai-native-ref`: pin `maku-core`, between release N and release N+1

- [ ] In `infrastructure/base/room-broker/ocirepository.yaml`, change the address, the tag and the digest together. The object's name stays `maku`, so the HelmRelease's `chartRef` (`helmrelease.yaml:18`) does not change.

```diff
-# Maku's broker chart (R1): the room broker, rendered from charts/maku instead of the hand-written
+# Maku's broker chart (R1): the room broker, rendered from charts/maku-core instead of the hand-written
```
```diff
-  url: oci://ghcr.io/smana/charts/maku
+  url: oci://ghcr.io/smana/charts/maku-core
```

The digest is the line `oci://ghcr.io/smana/charts/maku-core:<version>@sha256:…` in the summary of release N's workflow run. Prove the change is only a name before merging:

```bash
v=<release N, without the v>
for c in maku maku-core; do helm template room-broker "oci://ghcr.io/smana/charts/$c" --version "$v" -n agent-system -f <the HelmRelease's values> | grep -v '^# Source: ' >"/tmp/$c.yaml"; done
diff /tmp/maku.yaml /tmp/maku-core.yaml && echo "same objects"
```

**If this is skipped,** the first bump past N+1 gives this HelmRelease the whole product's chart. The guard makes that upgrade fail with its message, and the broker keeps running on the old version: a stuck upgrade, not an outage.

- [ ] Renovate: a rule that names `ghcr.io/smana/charts/maku` or groups it must name `maku-core`. `scripts/ci/tests/test-agent-factory-pins.py:98` reads `.github/renovate.json`, which is not on `origin/main`: find where the rule lives.

## C. `ai-native-ref`: the umbrella's names, any time from release N+1 to v0.80

- [ ] `flux/sources/ocirepo-agent-factory.yaml:9`: `oci://ghcr.io/smana/charts/agent-factory` becomes `oci://ghcr.io/smana/charts/maku`.
- [ ] `tooling/base/agent-factory/crds/ocirepository.yaml:10`: `oci://ghcr.io/smana/charts/agent-factory-crds` becomes `oci://ghcr.io/smana/charts/maku-crds`.
- [ ] `scripts/ci/tests/test-agent-factory-pins.py:46-47`, `:59-60` and `:99`: the same two addresses, and `names = {"ghcr.io/smana/charts/maku", "ghcr.io/smana/maku-factory"}` with the Renovate rule it checks.
- [ ] Both tags and both digests move in the same pull request. The objects' names stay.

## D. Before PR 5 merges: the name itself

- [ ] Search "Maku" at EUIPO, INPI and USPTO in classes 9 and 42, and compare with the product at maku.net. Write the result and its date in `docs/superpowers/naming.md`.
- [ ] A native Japanese speaker reads the name and the tagline; `naming.md` lists the question about 黒幕.
- [ ] If the result is an obstacle, stop here. PRs 1 to 4 can stay: `maku-core` is an extra name, and no user-facing name has changed meaning yet.

## E. Move the repositories' files, once the release with PR 2 runs everywhere and will not be rolled back

- [ ] `ai-native-ref`, first a pull request that accepts both names: `scripts/ci/factory_config.py:78` and `:86` (add `r"^\.github/maku/"` beside the old pattern), `scripts/ci/check-site-contract.py:43`, `scripts/ci/tests/test-agent-repo-files.py:19`, `:34`, `:40`, `scripts/ci/tests/test-agent-steering.py:18`, `scripts/ci/tests/test-check-site-contract.py:43`.
- [ ] `maku repo check owner/name`, then `maku repo migrate owner/name`, for `Smana/ai-native-ref`, `Smana/maku` (its `.github/agent-factory.yaml` is one line; `CODEOWNERS` is `* @Smana` and covers both) and the demo template `Smana/maku-demo`. Merge each yourself, unchanged.
- [ ] After each merge, wait for the factory's next read (five minutes) and check on the Policies page that the same policies are live, with their evidence. That is acceptance 3 on a real repository.

## F. At v0.80

- [ ] Remove the aliases from `release.yaml`, `OldFile` and `OldDir` from `repopath` as **readers**. Keep them in `IsFile` and `Under` for one more release: a guard costs nothing, and a repository that never moved must not become writable by an agent.

# Acceptance, and where it is proved

| Spec | Proof |
|---|---|
| 1. A v0.65.0 install upgrades with its values unchanged | Task 17 step 4 (same objects), Task 18 step 2 (the alias), `hack/values-contract.sh` (no key removed), CI's upgrade leg (live) |
| 2. The old `maku` values fail with the message | Task 16: with and without the schema, and with the chart's own quickstart values |
| 3. A live policy survives `git mv` | Task 6 `TestAMoveNeitherDemotesNorPromotes`, `TestAPromotionIsRecognisedAcrossTheMove`; Task 5 for capabilities; Task 7 `TestTheTrackerFollowsAMove`; Owner task E |
| 4. Both files: refused, both named | Task 6 `TestTheFileMovesAndNeverDoubles`; Task 7 `TestBothNamesAreFactoryFiles`; Task 8, `repo check`'s row |
| 5. An agent's pull request that adds `.github/maku.yaml` is refused before and after | Task 2, on PR 1 alone and again at every later PR through `task check` |
| 6. `task check` passes with the old names refused | Task 19 |

# What was run while writing this plan, and what was not

Run in a scratch copy, on the code printed above: every diff applied in order onto `0249a9b3`; the package tests of Tasks 1 to 12, again at the end (`internal/app`, `internal/humanapi` and `internal/factory/reconciler` whole), each of Tasks 5 to 8 compiled and tested alone in this order, `web`'s `tsc` and vitest, the chart tests of Tasks 14 to 18 (`render.sh` and `schema.sh` whole), the wizard's tests, `hack/names_test.sh` and `hack/names.sh`, `hack/docs.sh` after Task 12, `go vet ./...` and golangci-lint 2.14.0 on the touched packages at the end (no issue).

Not run: `task check` as a whole, the UI bundle's build, the values contract against a published release, the release workflow, and anything on a cluster (the drill, the upgrade leg, the demo).
