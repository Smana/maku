# The update report for five maintainers: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** One command renders the last 50 Renovate updates of a public repository, and writes one page that says what they really deployed.

**Architecture:** Two throwaway programs in `hack/update-report/`. `render.py` clones the repository, renders each update before and after its merge, and compares the two with the proof's own `rendered_proof.py`. `main.go` judges each comparison with the merge gate's own `renderproof` package and prints the page. The files between them are the same `proof.json` that the gate reads, so the report and the gate cannot disagree.

**Tech Stack:** Python 3 with PyYAML, Go, `git`, `gh`, Helm.

**Spec:** [2026-12-23-update-report-design.md](../specs/2026-12-23-update-report-design.md)

**Starts from:** [the rendered-update proof](2026-12-23-rendered-update-proof-plan.md), Tasks 1, 2 and 7. Nothing else of that plan is needed, so this can start before the rest merges.

## Global Constraints

- One pull request on `Smana/maku`, branch `chore/update-report`. Conventional Commits, in English. **No `Co-Authored-By` trailer and no "Generated with" line.**
- **Throwaway.** No reference to it from Maku's code, charts, website or taskfile. It is deleted or rewritten after the five answers.
- **It only reads.** No write to GitHub, no comment, no issue, no message to anyone. The owner chooses the maintainers, reads each page, and contacts them.
- **Public repositories only**, and no registry login: Helm runs with an empty configuration of its own.
- **No value of a rendered manifest is printed**, by either program. Helm's error text can hold one, so it goes to a local log only.
- Charts and repositories are untrusted. Nothing from them is executed: `helm template` renders text, and no script of the clone is run.
- The working directory is outside this repository. The page is not committed.
- Never run a command with `HOME=...` or `env -i`.

## Verified before planning

Both programs were built in a scratch worktree and run on cloud-native-ref.

| Question | Answer |
|---|---|
| Do the 21 known updates fall in the right groups? (acceptance 1) | **Yes, all 21.** 17 are in the last 50. The 4 older ones were run apart with the same functions. 7 changed only versions, 7 cannot be seen, 7 changed more |
| Does it run unattended, and reuse the charts? (acceptance 2) | Yes. 50 updates, all rendered. The second run took 41 seconds and downloaded no chart again |
| Is any `Secret` value on the page? (acceptance 3) | No. The page prints object names and field paths, never a value |
| Is there any reference to it? (acceptance 4) | None outside `hack/update-report/` and `docs/superpowers/` |
| What does the page say for cloud-native-ref? | "Of your last 50 updates, 14 changed only versions once rendered, 6 changed permissions, and Renovate merged 5 of those alone." Then 15 changed something else, 15 cannot be seen, 0 could not be rendered |
| Which checks passed? | `go test ./hack/update-report`, `render_test.py`, golangci-lint on the package |
| **Not run** | Any repository but cloud-native-ref. Another layout may render less well. The page then says so |

## Spec deviations

| Spec | Plan | Why |
|---|---|---|
| "The last 50 merged Renovate updates" | The last 50 that touch a Kubernetes manifest. The page says how many others it skipped | On cloud-native-ref, 68 updates of the same period only touch workflows or tools. Nothing can be said about those |
| The page's five lines | One more note: "from a chart that generates new values at each render" | aws-load-balancer-controller makes a new certificate at each render, so its `Secret` always differs. Without the note, the page would present that as a change of the update. The count does not move: the gate would also refuse it |
| One script | Two small programs | The judge is Go code and the comparison is Python. A second version of either could disagree with the gate |

**Known limits, for the reviewer:**

- Rebase merges: only the last commit of an update is seen. Renovate writes one commit in most cases.
- An update that changes a `kustomization.yaml`, or a chart version set by an overlay's patch, is listed as not rendered. Building overlays would tie the script to each repository's layout.
- A Helm chart taken from a Git source is listed as not rendered.

## Files

| File | Responsibility |
|---|---|
| `hack/update-report/render.py` | Fetch, render, compare. One `proof.json` per update and one `updates.json` |
| `hack/update-report/render_test.py` | Its rules, offline |
| `hack/update-report/main.go` | Judge and write the page |
| `hack/update-report/main_test.go` | The counts, and what the page refuses to claim |

```mermaid
flowchart LR
  G["GitHub, read only"] --> R["render.py"]
  H["chart registries,<br/>no login"] --> R
  R --> P["proof.json per update<br/>updates.json"]
  P --> M["main.go<br/>the gate's judge"]
  M --> F["report.md, local"]
  F --> O["The owner reads it,<br/>and contacts the maintainer"]
```

---

### Task 1: The page

**Files:**
- Create: `hack/update-report/main.go`
- Test: `hack/update-report/main_test.go`

**Interfaces:**
- Consumes: `renderproof.{Parse, Judge, Kind, Permission, Inert}`, `config.ProofAllowVersions`
- Produces: `go run ./hack/update-report DIR`, which reads `DIR/updates.json` and `DIR/updates/<number>/proof.json`
- `updates.json`: `{repository, elsewhere, updates: [{number, title, alone, head, clusterValues, generated, notRendered}]}`

- [ ] **Step 1: Write the failing test**

`hack/update-report/main_test.go`:

````go
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/renderproof"
)

var head = strings.Repeat("a", 40)

func proofOf(t *testing.T, unseen []string, changes ...renderproof.Change) []byte {
	t.Helper()
	b, err := json.Marshal(renderproof.Report{Version: 1, Head: head, Base: strings.Repeat("b", 40), Changes: changes, Unseen: unseen})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

var (
	image = renderproof.Change{Object: "apps/v1/Deployment/a/b", Op: "changed", Field: "spec.template.spec.containers[].image", From: "r/a:1", To: "r/a:2"}
	verb  = renderproof.Change{Object: "rbac.authorization.k8s.io/v1/ClusterRole/-/op", Op: "changed", Field: "rules[].verbs[]"}
	label = renderproof.Change{Object: "rbac.authorization.k8s.io/v1/ClusterRole/-/op", Op: "changed", Field: "metadata.labels[helm.sh/chart]", From: "a-1", To: "a-2"}
	crd   = renderproof.Change{Object: "apiextensions.k8s.io/v1/CustomResourceDefinition/-/x", Op: "added"}
)

func render(t *testing.T, in updates, proofs map[int][]byte) string {
	t.Helper()
	var b strings.Builder
	if err := page(&b, in, func(n int) []byte { return proofs[n] }); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestThePageCountsWhatTheGateWouldSay(t *testing.T) {
	in := updates{Repository: "o/r", Elsewhere: 3}
	proofs := map[int][]byte{}
	for i, p := range [][]byte{
		proofOf(t, nil, image, label), proofOf(t, nil, image), proofOf(t, nil, image), proofOf(t, nil, image), proofOf(t, nil, image),
		proofOf(t, nil, image, verb), proofOf(t, nil, verb, crd),
		proofOf(t, nil, crd), proofOf(t, []string{"source.toolkit.fluxcd.io/v1/GitRepository/f/git"}),
	} {
		in.Updates = append(in.Updates, update{Number: i + 1, Title: "bump `x`\n@all", Head: head, Alone: i%2 == 1, ClusterValues: i == 0, Generated: i > 5})
		proofs[i+1] = p
	}
	in.Updates = append(in.Updates, update{Number: 10, NotRendered: "its registry needs a login"})
	got := render(t, in, proofs)
	for _, want := range []string{
		"Of your last 10 updates, 5 changed only versions once rendered, 2 changed permissions, and Renovate merged 1 of those alone.",
		"| Changed only versions | 5 | 2 |", "| Changed permissions | 2 | 1 |", "| Changed something else | 1 | 1 |",
		"| Cannot be seen | 1 | 0 |", "| **Could not be rendered** | 1 | 0 |",
		"- [#6](https://github.com/o/r/pull/6) `bump x@all`: `ClusterRole op` (`rules[].verbs[]`), merged by Renovate alone",
		"`CustomResourceDefinition`, from a chart that generates new values at each render, merged by Renovate alone", "the render cannot see behind `GitRepository git`", "its registry needs a login",
		"- 1 updates were rendered without cluster values", "- 1 of the updates under \"Changed something else\" come from a chart",
		"- 3 other updates of the same period touched no manifest",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the page lacks %q:\n%s", want, got)
		}
	}
}

// A page over partial data opens with what is missing, and a page over little data says so.
func TestThePageClaimsNothingItCannot(t *testing.T) {
	many := updates{Repository: "o/r"}
	proofs := map[int][]byte{}
	for i := range 12 {
		u := update{Number: i, Head: head}
		if i < 5 {
			u.NotRendered = "helm template failed"
		} else {
			proofs[i] = proofOf(t, nil, image)
		}
		many.Updates = append(many.Updates, u)
	}
	got := render(t, many, proofs)
	if !strings.Contains(got, "**5 of these 12 updates could not be rendered**") || strings.Contains(got, "Of your last") {
		t.Errorf("5 of 12 unrendered:\n%s", got)
	}
	many.Updates = many.Updates[4:] // 1 of 8
	if got = render(t, many, proofs); !strings.Contains(got, "too few to say anything") || strings.Contains(got, "Of your last") {
		t.Errorf("8 updates:\n%s", got)
	}
	many.Updates = append(many.Updates, many.Updates[1:]...) // 1 of 15, none on permissions
	if got = render(t, many, proofs); !strings.Contains(got, "0 changed permissions, and Renovate merged 0 of those alone.") {
		t.Errorf("zero is printed as zero:\n%s", got)
	}
	if line, _ := classify(update{Head: strings.Repeat("c", 40)}, proofOf(t, nil, image)); line != notRendered {
		t.Errorf("another commit's proof: line %d", line)
	}
}
````

- [ ] **Step 2: Run it and see it fail**

Run: `go test ./hack/update-report`
Expected: a build failure, `undefined: updates`.

- [ ] **Step 3: Write the page**

`hack/update-report/main.go`:

````go
// SPDX-License-Identifier: Apache-2.0

// Command update-report judges the updates render.py rendered, with the merge gate's own code, and
// writes one Markdown page about them. Throwaway: see
// docs/superpowers/specs/2026-12-23-update-report-design.md.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/renderproof"
)

// updates is updates.json, as render.py writes it.
type updates struct {
	Repository string `json:"repository"`
	// Elsewhere is how many updates of the same period touched no manifest, and are not counted.
	Elsewhere int      `json:"elsewhere"`
	Updates   []update `json:"updates"`
}

type update struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	// Alone is an update its own author merged.
	Alone         bool   `json:"alone"`
	Head          string `json:"head"`
	ClusterValues bool   `json:"clusterValues"`
	// Generated is an update whose chart renders new values each time, a certificate for example.
	Generated   bool   `json:"generated"`
	NotRendered string `json:"notRendered"`
}

// The page's lines, in its order.
const (
	versions = iota
	permissions
	other
	unseen
	notRendered
	lines
)

var labels = [lines]string{"Changed only versions", "Changed permissions", "Changed something else",
	"Cannot be seen", "**Could not be rendered**"}

// tooFew is the number of updates under which a page says nothing about them.
const tooFew = 10

// classify is the line u belongs to and what the page says of it.
func classify(u update, raw []byte) (int, string) {
	if u.NotRendered != "" {
		return notRendered, renderproof.Inert(u.NotRendered)
	}
	r, err := renderproof.Parse(raw, u.Head)
	if err != nil {
		return notRendered, "too many changes to compare, or an unreadable comparison"
	}
	v := renderproof.Judge(r, config.ProofAllowVersions)
	switch v.Reason {
	case "":
		return versions, ""
	case renderproof.ReasonUnseen:
		return unseen, v.Detail()
	}
	var roles, kinds []string
	for _, c := range r.Changes {
		one := renderproof.Judge(renderproof.Report{Changes: []renderproof.Change{c}}, config.ProofAllowVersions)
		if one.Reason == "" {
			continue
		}
		if kind := "`" + renderproof.Inert(renderproof.Kind(c.Object)) + "`"; !slices.Contains(kinds, kind) {
			kinds = append(kinds, kind)
		}
		if renderproof.Permission(c.Object) && !slices.Contains(roles, one.Refused[0]) {
			roles = append(roles, one.Refused[0])
		}
	}
	if len(roles) > 0 {
		return permissions, some(roles)
	}
	return other, some(kinds)
}

// some is the first five of list, and how many more.
func some(list []string) string {
	if n := len(list) - 5; n > 0 {
		return strings.Join(list[:5], ", ") + fmt.Sprintf(" and %d more", n)
	}
	return strings.Join(list, ", ")
}

// page writes the report on in; read is an update's proof.json.
func page(w io.Writer, in updates, read func(number int) []byte) error {
	var count, alone [lines]int
	var said [lines][]string
	cluster, generated := 0, 0
	for _, u := range in.Updates {
		line, what := classify(u, read(u.Number))
		count[line]++
		how := ""
		if u.Alone {
			alone[line]++
			how = ", merged by Renovate alone"
		}
		if u.ClusterValues {
			cluster++
		}
		if u.Generated && line == other {
			generated++
			what += ", from a chart that generates new values at each render"
		}
		if what != "" {
			what = ": " + what
		}
		said[line] = append(said[line], fmt.Sprintf("- [#%d](https://github.com/%s/pull/%d) `%s`%s%s",
			u.Number, in.Repository, u.Number, renderproof.Inert(u.Title), what, how))
	}
	total := len(in.Updates)
	var b strings.Builder
	fmt.Fprintf(&b, "# What the last %d updates of %s deployed\n\n", total, in.Repository)
	switch {
	case total < tooFew:
		fmt.Fprintf(&b, "Only %d merged Renovate updates touched a manifest: too few to say anything.\n", total)
	case count[notRendered]*3 > total:
		fmt.Fprintf(&b, "**%d of these %d updates could not be rendered**, so this page draws no conclusion from the others.\n", count[notRendered], total)
	default:
		fmt.Fprintf(&b, "Of your last %d updates, %d changed only versions once rendered, %d changed permissions, and Renovate merged %d of those alone.\n",
			total, count[versions], count[permissions], alone[permissions])
	}
	b.WriteString("\n| Once rendered | Updates | Merged by Renovate alone |\n|---|---|---|\n")
	for i := range lines {
		fmt.Fprintf(&b, "| %s | %d | %d |\n", labels[i], count[i], alone[i])
	}
	for i := range lines {
		if len(said[i]) > 0 {
			fmt.Fprintf(&b, "\n## %s\n\n%s\n", strings.Trim(labels[i], "*"), strings.Join(said[i], "\n"))
		}
	}
	b.WriteString("\n## How to read this\n\n" +
		"Each update's manifests, and the charts it moved, were rendered with `helm template` before and after its merge, then compared. " +
		"\"Only versions\" is an image's tag, a version label, or the version of a chart rendered on both sides.\n\n")
	fmt.Fprintf(&b, "- %d updates were rendered without cluster values: a `HelmRelease` reads some from a `ConfigMap` or a `Secret`.\n", cluster)
	fmt.Fprintf(&b, "- %d of the updates under \"%s\" come from a chart that generates new values at each render, a certificate for example, so they always differ.\n", generated, labels[other])
	fmt.Fprintf(&b, "- %d other updates of the same period touched no manifest and are not counted.\n", in.Elsewhere)
	_, err := io.WriteString(w, b.String())
	return err
}

func run(args []string, w io.Writer) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: update-report DIR, the directory render.py wrote")
	}
	dir, err := os.OpenRoot(args[0])
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	raw, err := dir.ReadFile("updates.json")
	if err != nil {
		return err
	}
	var in updates
	if err := json.Unmarshal(raw, &in); err != nil {
		return fmt.Errorf("updates.json: %w", err)
	}
	return page(w, in, func(n int) []byte {
		b, _ := dir.ReadFile(fmt.Sprintf("updates/%d/proof.json", n)) // absent: not rendered
		return b
	})
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
````

- [ ] **Step 4: Run the test and the linter**

Run: `go test ./hack/update-report && bash hack/lint.sh ./hack/update-report/...`
Expected: `ok`, then `0 issues.`

- [ ] **Step 5: Commit**

```bash
git add hack/update-report
git commit -m "chore(hack): a page on what a repository's updates deployed"
```

---

### Task 2: Fetch and render

**Files:**
- Create: `hack/update-report/render.py`
- Test: `hack/update-report/render_test.py`

**Interfaces:**
- Consumes: `rendered_proof.{proof, load, compare, Unproven, Loader}` from `examples/proofs/rendered/`
- Produces: the directory that Task 1 reads

- [ ] **Step 1: Write the failing test**

`hack/update-report/render_test.py`:

````python
#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
"""Tests for render.py, offline: no GitHub, no registry, no helm."""
import contextlib
import io
import pathlib
import subprocess
import sys
import tempfile
import unittest
from unittest import mock

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parent))
import render  # noqa: E402


def release(**spec):
    return {"kind": "HelmRelease", "apiVersion": "helm.toolkit.fluxcd.io/v2", "metadata": {"name": "r", "namespace": "a"}, "spec": spec}


def chart(kind="HelmRepository", version="1.2.3"):
    return release(chart={"spec": {"chart": "c", "version": version, "sourceRef": {"kind": kind, "name": "repo"}}})


def repo(url, kind="HelmRepository", **spec):
    return {"kind": kind, "metadata": {"name": "repo", "namespace": "flux-system"}, "spec": {"url": url, **spec}}


class Test(unittest.TestCase):
    def test_where_a_chart_comes_from(self):
        https, oci = {"HelmRepository": [repo("https://x")]}, {"HelmRepository": [repo("oci://x/y/")]}
        ref = {"OCIRepository": [repo("oci://x/c", "OCIRepository", ref={"tag": "1.0.0"})]}
        self.assertEqual(render.chart_of(chart(), https), ("https://x", "c", "1.2.3"))
        self.assertEqual(render.chart_of(chart(), oci), ("oci://x/y/c", None, "1.2.3"))
        self.assertEqual(render.chart_of(release(chartRef={"kind": "OCIRepository", "name": "repo"}), ref), ("oci://x/c", None, "1.0.0"))

    def test_why_a_chart_cannot_be_rendered(self):
        for doc, flux, why in ((chart(), {}, "not in the repository"), (chart("GitRepository"), {}, "Git source"),
                               (release(values={}), {}, "overlay")):
            with self.assertRaisesRegex(render.NotRendered, why):
                render.chart_of(doc, flux)
        with tempfile.TemporaryDirectory() as tmp, self.assertRaisesRegex(render.NotRendered, "not exact"):
            render.Helm(pathlib.Path(tmp)).pull("https://x", "c", "1.x")

    def test_a_source_that_moves_touches_its_releases(self):
        flux = {"HelmRelease": [release(chartRef={"kind": "OCIRepository", "name": "repo"}), chart()]}
        self.assertEqual(list(render.touched([repo("oci://x", "OCIRepository")], flux)), [("a", "r")])
        self.assertEqual(render.touched([{"kind": "Deployment", "metadata": {"name": "d"}}], flux), {})

    def test_helm_uses_no_login_and_its_error_is_not_repeated(self):
        with tempfile.TemporaryDirectory() as tmp:
            helm = render.Helm(pathlib.Path(tmp))
            self.assertTrue(all(helm.env[k].startswith(tmp) for k in ("HELM_CONFIG_HOME", "DOCKER_CONFIG")))
            for stderr, why in (("401 Unauthorized hunter2", "needs a login"), ("404 hunter2", "no longer exists"), ("hunter2", "helm template failed")):
                with mock.patch.object(render, "run", side_effect=subprocess.CalledProcessError(1, "helm", stderr=stderr)), \
                        self.assertRaisesRegex(render.NotRendered, why) as caught:
                    helm.call("template")
                self.assertNotIn("hunter2", str(caught.exception))

    def test_a_private_repository_is_refused(self):
        with tempfile.TemporaryDirectory() as tmp, mock.patch.object(render, "run", return_value='{"visibility": "PRIVATE"}') as run, \
                mock.patch.object(sys, "argv", ["render.py", "o/r", "--work", tmp + "/w"]), contextlib.redirect_stderr(io.StringIO()):
            self.assertEqual(render.main(), 1)
            self.assertEqual(run.call_count, 1)
            self.assertFalse(pathlib.Path(tmp, "w").exists())


if __name__ == "__main__":
    unittest.main()
````

- [ ] **Step 2: Run it and see it fail**

Run: `python3 hack/update-report/render_test.py`
Expected: `ModuleNotFoundError: No module named 'render'`.

- [ ] **Step 3: Write the script**

`hack/update-report/render.py`:

````python
#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
"""Render a public repository's last merged Renovate updates, before and after each one.

Usage: render.py OWNER/NAME --work DIR [--updates 50] [--author app/renovate]

Throwaway: it exists to show five maintainers what their own updates deployed. It reads the
repository and its merged pull requests, renders the HelmReleases each update touched, and writes
DIR/updates.json with one proof.json per update. `go run ./hack/update-report DIR` turns that into
the page. It writes nothing to GitHub, uses no registry login, and never prints a rendered value.
Needs git, gh (signed in), helm and PyYAML. A second run reuses DIR's clone and charts.
"""
import argparse
import hashlib
import json
import os
import pathlib
import re
import shutil
import subprocess
import sys

import yaml

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parents[2] / "examples/proofs/rendered"))
import rendered_proof  # noqa: E402  (the proof's own comparison)

FLUX = re.compile(r"^kind: *[\"']?(HelmRelease|HelmRepository|OCIRepository)\b", re.M)
EXACT = re.compile(r"v?\d+\.\d+\.\d+[-+.0-9A-Za-z]*")
QUERY = """query($q: String!, $after: String) { search(query: $q, type: ISSUE, first: 50, after: $after) {
  pageInfo { hasNextPage endCursor }
  nodes { ... on PullRequest { number title author { login } mergedBy { login }
    mergeCommit { oid parents(first: 1) { nodes { oid } } } } } } }"""


class NotRendered(Exception):
    """Why an update could not be rendered, in words a page may print."""


def run(*args, cwd=None, env=None, stdin=None):
    return subprocess.run(args, cwd=cwd, env=env, input=stdin, capture_output=True, text=True, timeout=300, check=True).stdout


def merged(repository, author):
    """The merged updates, newest first, read a page at a time."""
    after = None
    while True:
        args = ["gh", "api", "graphql", "-f", "query=" + QUERY, "-f",
                f"q=repo:{repository} is:pr is:merged author:{author} sort:created-desc"]
        page = json.loads(run(*args, *(["-f", "after=" + after] if after else [])))["data"]["search"]
        yield from page["nodes"]
        if not page["pageInfo"]["hasNextPage"]:
            return
        after = page["pageInfo"]["endCursor"]


def documents(path):
    if path.is_symlink() or not path.is_file():
        return []
    try:
        docs = list(yaml.load_all(path.read_text(encoding="utf-8"), Loader=rendered_proof.Loader))
    except (yaml.YAMLError, UnicodeDecodeError) as err:
        raise NotRendered("a changed file is not plain YAML") from err
    return [d for d in docs if isinstance(d, dict) and d.get("kind") and d.get("apiVersion")]


def flux_objects(tree):
    """Every HelmRelease and chart source of a tree, by kind."""
    out = {"HelmRelease": [], "HelmRepository": [], "OCIRepository": []}
    for path in sorted(tree.rglob("*")):
        if path.suffix not in (".yaml", ".yml") or ".git" in path.parts or path.is_symlink() or not path.is_file():
            continue
        try:
            if FLUX.search(path.read_text(encoding="utf-8")):
                for doc in documents(path):
                    if doc["kind"] in out:
                        out[doc["kind"]].append(doc)
        except (UnicodeDecodeError, NotRendered):
            continue
    return out


def meta(doc):
    m = doc.get("metadata") or {}
    return m.get("namespace"), m.get("name")


def source(flux, kind, ref, namespace):
    found = [d for d in flux.get(kind, []) if meta(d)[1] == ref.get("name")]
    exact = [d for d in found if meta(d)[0] == (ref.get("namespace") or namespace)]
    if not found:
        raise NotRendered("its chart's source is not in the repository")
    return (exact or found)[0]


def chart_of(release, flux):
    """(url or oci reference, chart name or None, version) of a HelmRelease."""
    spec, namespace = release.get("spec") or {}, meta(release)[0]
    if ref := spec.get("chartRef"):
        if ref.get("kind") != "OCIRepository":
            raise NotRendered("its chart comes from a Git source")
        oci = source(flux, "OCIRepository", ref, namespace)["spec"]
        return oci["url"], None, str((oci.get("ref") or {}).get("tag") or "")
    chart = ((spec.get("chart") or {}).get("spec")) or {}
    ref = chart.get("sourceRef") or {}
    if not chart:
        raise NotRendered("the changed file is an overlay: it names no chart")
    if ref.get("kind") != "HelmRepository":
        raise NotRendered("its chart comes from a Git source")
    url = source(flux, "HelmRepository", ref, namespace)["spec"]["url"]
    if url.startswith("oci://"):
        return url.rstrip("/") + "/" + chart["chart"], None, str(chart.get("version") or "")
    return url, chart["chart"], str(chart.get("version") or "")


class Helm:
    def __init__(self, work):
        self.charts, self.log = work / "charts", work / "helm.log"
        home = work / "helm"
        home.mkdir(parents=True, exist_ok=True)
        # Its own empty configuration: no login of this machine is ever used.
        self.env = {**os.environ, "HELM_CONFIG_HOME": str(home / "config"), "HELM_CACHE_HOME": str(home / "cache"),
                    "HELM_DATA_HOME": str(home / "data"), "DOCKER_CONFIG": str(home / "docker")}

    def call(self, *args, stdin=None):
        try:
            return run("helm", *args, env=self.env, stdin=stdin)
        except subprocess.TimeoutExpired as err:
            raise NotRendered("helm did not answer in five minutes") from err
        except subprocess.CalledProcessError as err:
            with self.log.open("a", encoding="utf-8") as log:  # local only: the text may hold a value
                log.write(err.stderr + "\n")
            text = err.stderr.lower()
            if any(w in text for w in ("401", "403", "unauthorized", "denied")):
                raise NotRendered("its registry needs a login") from err
            if any(w in text for w in ("not found", "404", "no such host", "no chart version")):
                raise NotRendered("its chart or that version no longer exists") from err
            raise NotRendered("helm template failed") from err

    def pull(self, url, name, version):
        if not EXACT.fullmatch(version):
            raise NotRendered("its chart's version is not exact")
        folder = self.charts / hashlib.sha256(f"{url} {name} {version}".encode()).hexdigest()[:16]
        if not list(folder.glob("*.tgz")):
            folder.mkdir(parents=True, exist_ok=True)
            self.call("pull", *([url] if name is None else [name, "--repo", url]), "--version", version, "--destination", str(folder))
        return str(next(folder.glob("*.tgz")))

    def template(self, release, flux):
        spec = release.get("spec") or {}
        namespace, name = meta(release)
        chart = self.pull(*chart_of(release, flux))
        return self.call("template", spec.get("releaseName") or name, chart, "--namespace",
                         spec.get("targetNamespace") or namespace or "default", "--include-crds", "--values", "-",
                         stdin=yaml.safe_dump(spec.get("values") or {}))

    def generates(self, release, flux, folder):
        """Whether two renders of one release differ: its chart makes a certificate or a password."""
        for side in ("one", "two"):
            (folder / side).mkdir(parents=True)
            (folder / side / "helm.yaml").write_text(self.template(release, flux), encoding="utf-8")
        return any(True for _ in rendered_proof.compare(*(rendered_proof.load(folder / side) for side in ("one", "two"))))


def touched(changed, flux):
    """The HelmReleases an update touches: in its files, or through a source it moves."""
    sources = {(d["kind"], meta(d)[1]) for d in changed if d["kind"] in ("HelmRepository", "OCIRepository")}
    out = {meta(d): d for d in changed if d["kind"] == "HelmRelease"}
    for release in flux["HelmRelease"]:
        spec = release.get("spec") or {}
        ref = spec.get("chartRef") or ((spec.get("chart") or {}).get("spec") or {}).get("sourceRef") or {}
        if (ref.get("kind"), ref.get("name")) in sources:
            out.setdefault(meta(release), release)
    return out


def render(tree, paths, helm, out):
    """One side of an update: its changed manifests as written, and the charts it touches."""
    out.mkdir(parents=True)
    changed = [d for p in paths for d in documents(tree / p)]
    if any(d["kind"] == "Kustomization" and d["apiVersion"].startswith("kustomize.config.k8s.io") for d in changed):
        raise NotRendered("it changes a kustomization, which this script does not build")
    flux = flux_objects(tree)
    releases = touched(changed, flux)
    (out / "changed.yaml").write_text(yaml.safe_dump_all(changed, sort_keys=False), encoding="utf-8")
    for number, release in enumerate(releases.values()):
        (out / f"helm-{number}.yaml").write_text(helm.template(release, flux), encoding="utf-8")
    (out / "rendered.txt").write_text("".join(f"{ns or '-'}/{name}\n" for ns, name in releases), encoding="utf-8")
    return {"clusterValues": any((r.get("spec") or {}).get("valuesFrom") for r in releases.values()),
            "generated": any([helm.generates(r, flux, out.parent / f"{out.name}-twice-{n}") for n, r in enumerate(releases.values())])}


def manifests(clone, base, head):
    """The changed YAML files that hold a Kubernetes object on either side."""
    names = run("git", "diff", "--name-only", "--no-renames", base, head, cwd=clone).splitlines()
    out = []
    for name in names:
        if not name.endswith((".yaml", ".yml")):
            continue
        for commit in (base, head):
            shown = subprocess.run(["git", "show", f"{commit}:{name}"], cwd=clone, capture_output=True, check=False).stdout
            if re.search(rb"^kind:", shown, re.M) and re.search(rb"^apiVersion:", shown, re.M):
                out.append(name)
                break
    return out


def update(clone, work, helm, node, paths, base, head):
    """Render and compare one update; its proof.json, or the reason there is none."""
    folder = work / "updates" / str(node["number"])
    shutil.rmtree(folder, ignore_errors=True)
    entry = {"number": node["number"], "title": node["title"],
             "alone": bool(node["mergedBy"]) and node["mergedBy"]["login"] == node["author"]["login"]}
    try:
        for side, commit in (("base", base), ("head", head)):
            run("git", "checkout", "--quiet", "--force", "--detach", commit, cwd=clone)
            for name, value in render(clone, paths, helm, folder / side).items():
                entry[name] = entry.get(name, False) or value
        report = rendered_proof.proof(folder / "base", folder / "head", base, head)
        (folder / "proof.json").write_text(json.dumps(report), encoding="utf-8")
        entry["head"] = head
    except NotRendered as err:
        entry["notRendered"] = str(err)
    except (rendered_proof.Unproven, KeyError, TypeError, AttributeError, ValueError):
        entry["notRendered"] = "its manifests are not in a shape this script reads"
    return entry


def main():
    parser = argparse.ArgumentParser(description="Render a public repository's last merged Renovate updates.")
    parser.add_argument("repository", metavar="OWNER/NAME")
    parser.add_argument("--updates", type=int, default=50, choices=range(1, 51), metavar="1..50")
    parser.add_argument("--author", default="app/renovate", help="who opens the updates, as GitHub's search names it")
    parser.add_argument("--work", type=pathlib.Path, required=True, help="a directory of its own, outside this repository")
    args = parser.parse_args()
    if not re.fullmatch(r"[A-Za-z0-9-]+/[A-Za-z0-9._-]+", args.repository):
        parser.error("the repository is OWNER/NAME")
    if json.loads(run("gh", "repo", "view", args.repository, "--json", "visibility"))["visibility"] != "PUBLIC":
        print("refused: the repository is not public", file=sys.stderr)
        return 1
    work = args.work.resolve()
    work.mkdir(parents=True, exist_ok=True)
    clone, helm = work / "clone", Helm(work)
    if clone.is_dir():
        run("git", "fetch", "--quiet", "origin", cwd=clone)
    else:
        run("git", "clone", "--quiet", "--no-checkout", f"https://github.com/{args.repository}", str(clone))
    entries, elsewhere = [], 0
    for node in merged(args.repository, args.author):
        commit = node.get("mergeCommit")
        if not commit or not commit["parents"]["nodes"]:
            continue
        base, head = commit["parents"]["nodes"][0]["oid"], commit["oid"]
        paths = manifests(clone, base, head)
        if not paths:
            elsewhere += 1
            continue
        entries.append(update(clone, work, helm, node, paths, base, head))
        print(f"{len(entries)}/{args.updates} #{node['number']}: {entries[-1].get('notRendered', 'rendered')}", file=sys.stderr)
        if len(entries) == args.updates:
            break
    (work / "updates.json").write_text(json.dumps(
        {"repository": args.repository, "elsewhere": elsewhere, "updates": entries}, indent=1), encoding="utf-8")
    print(f"next: go run ./hack/update-report {work} > {work}/report.md", file=sys.stderr)
    return 0


if __name__ == "__main__":
    sys.exit(main())
````

- [ ] **Step 4: Run the test**

Run: `python3 hack/update-report/render_test.py`
Expected: `Ran 5 tests`, `OK`.

- [ ] **Step 5: Commit**

```bash
git add hack/update-report
git commit -m "chore(hack): render a repository's updates before and after"
```

---

### Task 3: The run whose answer is known

**Files:** none. Nothing of this task is committed.

- [ ] **Step 1: Run it on cloud-native-ref**

```bash
work=$(mktemp -d)
python3 hack/update-report/render.py Smana/cloud-native-ref --work "$work"
go run ./hack/update-report "$work" > "$work/report.md"
```

Expected: 50 lines `N/50 #…: rendered` on standard error, then a page that opens with "Of your last 50 updates".

- [ ] **Step 2: Compare with the known groups**

The numbers move as new updates merge. These must not:

| Group | Updates |
|---|---|
| Changed only versions | 3073, 3071, 2864, 2823, 2816, 2582, 2809 |
| Cannot be seen | 2653, 2662, 2819, 2829, 2835, 2865, 2873 |
| Changed permissions | 2825, 2876, 2907 |
| Changed something else | 2570, 2826, 2903, 2926 |

An update that has left the last 50 is not on the page, which is fine. **If one is in another group, stop:** the page for someone else is made only after this one is right.

- [ ] **Step 3: Check the reuse, and that nothing leaks**

```bash
touch "$work/before"
python3 hack/update-report/render.py Smana/cloud-native-ref --work "$work"
find "$work/charts" -name '*.tgz' -newer "$work/before" | wc -l
git grep -l "update-report" -- ':!hack/update-report' ':!docs/superpowers'
```

Expected: `0` charts downloaded again, and no file from `git grep`.

- [ ] **Step 4: Run the gate, and open the pull request**

Run: `task check`
Expected: exit 0.

---

## Then, by the owner

| Step | Rule |
|---|---|
| Choose five maintainers | People who run Renovate on a **public** repository with Flux or Helm |
| Run Task 3's two commands on each | An agent can do it on request |
| **Read each page before sending it** | It names files and pull requests of someone else's repository |
| Contact them, in person | No tool sends anything |
| Record each answer | Asked to run it, interested, not interested, no answer |

**The decision rule, set on 22 December:** the merge gate is packaged alone only if **three of the five ask to run it**. After the fifth answer, delete `hack/update-report/`.

Two pages to expect, and not to send as they are:

- **"N of these M updates could not be rendered"** opens the page when more than a third failed. That layout does not fit the script: choose another maintainer, or say so.
- **"too few to say anything"** appears under 10 updates.
