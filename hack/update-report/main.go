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
	// KubeVersion is the Kubernetes version the charts were rendered for, "" when helm did not say.
	KubeVersion string `json:"kubeVersion"`
}

type update struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	// Alone is an update its own author, a bot, merged with no person's part in it.
	Alone         bool   `json:"alone"`
	Head          string `json:"head"`
	ClusterValues bool   `json:"clusterValues"`
	// Doubts is why the render may not be what the cluster gets.
	Doubts []string `json:"doubts"`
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
	"Cannot be judged", "**Could not be rendered**"}

// howToRead defines the page's words. Its last lines are the run's own counts.
const howToRead = "\n## How to read this\n\n" +
	"- Plain manifests are compared as written. Charts are rendered with `helm template`, before and after the merge, with no access to a cluster: " +
	"anything a chart creates only when the cluster offers a certain API is not compared.\n" +
	"- A chart's `crds/` folder is compared as Flux applies it on upgrade: new definitions by default, changes to existing ones only with `upgrade.crds: CreateReplace`.\n" +
	"- A release may be suspended, or used by no cluster: a change here does not show that anything was deployed.\n" +
	"- This page assumes the cluster is not OpenShift: what a chart does only there is not compared.\n" +
	"- **Changed only versions**: the only differences are image tags or digests (same image name), version labels and the chart's version. " +
	"Any such change counts, including a downgrade or a major version. " +
	"A version written anywhere else, such as an environment variable, an annotation or a separate `tag` field, counts as \"something else\".\n" +
	"- **Changed permissions** means `Role`, `ClusterRole`, `RoleBinding` and `ClusterRoleBinding` only. Such a change is listed here even when the rest of the update cannot be judged.\n" +
	"- **Cannot be judged**: the update moves something this page does not open (a Git reference, a file that is not a Kubernetes manifest), " +
	"or the render may miss settings or values the cluster uses.\n" +
	"- **Merged by Renovate alone** means that the pull request shows Renovate merging it, with no approval by a person, no commit by anybody else and no auto-merge switched on by a person.\n"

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
	v := renderproof.Judge(r, config.ProofAllowVersions)
	switch {
	case len(roles) > 0: // seen to change, whatever else was not seen
		return permissions, some(roles)
	case v.Reason == renderproof.ReasonUnseen:
		return unseen, notCompared(v.Refused)
	case v.Reason != "":
		return other, some(kinds)
	case len(u.Doubts) > 0:
		why := make([]string, len(u.Doubts))
		for i, d := range u.Doubts {
			why[i] = renderproof.Inert(d)
		}
		return unseen, "only versions moved in what was rendered, but " + strings.Join(why, "; ")
	}
	return versions, ""
}

// notCompared says which of the things an update moved the comparison did not open.
func notCompared(list []string) string {
	switch {
	case len(list) == 0:
		return "nothing in the comparison shows what it did"
	case !slices.ContainsFunc(list, func(s string) bool { return !strings.HasPrefix(s, "`GitRepository ") }):
		return "it moves a Git reference, and this page does not open what that points to (" + some(list) + ")"
	}
	return "not compared: " + some(list)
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
	cluster, generated, doubted := 0, 0, 0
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
		if len(u.Doubts) > 0 && (line == permissions || line == other) {
			doubted++
			what += ", rendered without all its inputs"
		}
		if what != "" {
			what = ": " + what
		}
		said[line] = append(said[line], fmt.Sprintf("- [#%d](https://github.com/%s/pull/%d) `%s`%s%s",
			u.Number, in.Repository, u.Number, renderproof.Inert(u.Title), what, how))
	}
	total := len(in.Updates)
	var b strings.Builder
	fmt.Fprintf(&b, "# What the last %d updates of %s changed, once rendered\n\n", total, in.Repository)
	switch {
	case total < tooFew:
		fmt.Fprintf(&b, "Only %d merged Renovate updates touched a manifest: too few to say anything.\n", total)
	case count[notRendered]*3 > total:
		fmt.Fprintf(&b, "**%d of these %d updates could not be rendered**, so this page draws no conclusion from the others.\n", count[notRendered], total)
	default:
		fmt.Fprintf(&b, "Of your last %d updates that touched a Kubernetes manifest, %d changed only versions once rendered, %d changed permissions, and %d cannot be judged. "+
			"Renovate merged %d of the %d permission changes alone.\n",
			total, count[versions], count[permissions], count[unseen], alone[permissions], count[permissions])
	}
	b.WriteString("\nUpdates merged by branch automerge have no pull request, so they are missing here.\n")
	b.WriteString("\n| Once rendered | Updates | Merged by Renovate alone |\n|---|---|---|\n")
	for i := range lines {
		fmt.Fprintf(&b, "| %s | %d | %d |\n", labels[i], count[i], alone[i])
	}
	for i := range lines {
		if len(said[i]) > 0 {
			fmt.Fprintf(&b, "\n## %s\n\n%s\n", strings.Trim(labels[i], "*"), strings.Join(said[i], "\n"))
		}
	}
	b.WriteString(howToRead)
	version := ""
	if in.KubeVersion != "" {
		version = " (" + renderproof.Inert(in.KubeVersion) + ")"
	}
	fmt.Fprintf(&b, "- Charts are rendered for Helm's default Kubernetes version%s, not the cluster's, so a part that a chart includes only for some versions can differ.\n", version)
	fmt.Fprintf(&b, "- %d updates were rendered without some of their settings, which a `HelmRelease` reads from a `ConfigMap` or a `Secret` in the cluster.\n", cluster)
	fmt.Fprintf(&b, "- %d of the updates under \"%s\" come from a chart that generates new values at each render, a certificate for example, so they always differ.\n", generated, labels[other])
	fmt.Fprintf(&b, "- %d of the updates under \"%s\" or \"%s\" were rendered without all their inputs, so the cluster may get something else.\n", doubted, labels[permissions], labels[other])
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
