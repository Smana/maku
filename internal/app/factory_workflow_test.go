// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/fence"
	"github.com/Smana/maku/internal/factory/repofiles"
	"github.com/Smana/maku/internal/factory/repopath"
	"github.com/Smana/maku/internal/runwatch"
)

// ownFile is a factory that serves o/r, whose file on GitHub is body: "" is no file.
type ownFile struct {
	body    string
	live    *config.Live
	fence   *fence.Fence
	files   *repofiles.Tracker
	choices *ownChoices
}

func newOwnFile() *ownFile {
	o := &ownFile{files: &repofiles.Tracker{}}
	c := repos("o/r")
	c.HarnessProfiles, _, _ = config.ShippedWorkflows()
	o.live = config.NewLive(c)
	o.choices = &ownChoices{cfg: o.live}
	o.live.Prepare(func(c *config.Config) { c.SetWorkflowSource(o.choices.workflow) })
	o.fence = &fence.Fence{Name: "aws-0", Repositories: func() []string { return []string{"o/r"} }, Stale: time.Hour, Now: time.Now,
		Read: func(context.Context, string) (string, []byte, bool, error) {
			return repopath.File, []byte(o.body), o.body != "", nil
		}}
	followOwnFile(o.fence, o.files, o.choices)
	return o
}

// runs is the workflow o/r's next task takes.
func (o *ownFile) runs() string { return o.live.Current().RepositoryFor("o/r").DefaultWorkflow() }

func TestARepositorysOwnFileChoosesItsWorkflow(t *testing.T) {
	o := newOwnFile()
	for _, step := range []struct{ what, body, runs, fault string }{
		{"no block", "factory: aws-0\n", "standard", ""},
		{"careful", "factory: aws-0\nworkflow: {default: careful}\n", "careful", ""},
		{"an unknown workflow keeps the last good block", "factory: aws-0\nworkflow: {default: thorough}\n", "careful",
			`workflow.default "thorough" is not one of this factory's workflows: careful, quick, standard`},
		{"so does a key of the platform's", "factory: aws-0\nworkflow: {default: quick, budget: light}\n", "careful",
			"workflow.budget is the platform's"},
		{"quick", "factory: aws-0\nworkflow: {default: quick}\n", "quick", ""},
		{"the block is removed", "factory: aws-0\n", "standard", ""},
		{"a fault with nothing before it", "factory: aws-0\nworkflow: [careful]\n", "standard", "workflow: expected a mapping"},
		{"careful again", "factory: aws-0\nworkflow: {default: careful}\n", "careful", ""},
		{"a file that is not read keeps it", "factory: aws-0\nworkflow: {default: quick\n", "careful", "fence: not YAML"},
		{"another factory's", "factory: gcp-0\nworkflow: {default: careful}\n", "standard", ""},
		{"careful once more", "factory: aws-0\nworkflow: {default: careful}\n", "careful", ""},
		{"no file", "", "standard", ""},
	} {
		o.body = step.body
		if err := o.fence.Refresh(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := o.runs(); got != step.runs {
			t.Fatalf("%s: runs %s, want %s", step.what, got, step.runs)
		}
		var faults []string
		for _, e := range o.files.Invalid("o/r") {
			faults = append(faults, e.Message)
		}
		if (step.fault == "") != (len(faults) == 0) || !slices.ContainsFunc(append(faults, ""), func(s string) bool { return strings.Contains(s, step.fault) }) {
			t.Fatalf("%s: faults %q, want %q", step.what, faults, step.fault)
		}
		if owned := o.fence.Owned("o/r"); owned != (step.body != "" && !strings.Contains(step.body, "gcp-0")) {
			t.Fatalf("%s: owned %v", step.what, owned)
		}
	}
}

// publishes is the pattern of o/r's versions, ? while it is not known.
func (o *ownFile) publishes() string {
	pattern, known := o.choices.releases("O/R")
	if !known {
		return "?"
	}
	return string(pattern)
}

// Each block is taken on its own: a fault in one leaves its last good value, and the other as the file has it. A
// repository whose key was never read well is not one that publishes nothing.
func TestARepositorysOwnFileSaysWhatItPublishes(t *testing.T) {
	const notGlob = "is not a tag pattern"
	o := newOwnFile()
	if got := o.publishes(); got != "?" {
		t.Fatalf("before the first read it publishes %q", got)
	}
	for _, step := range []struct {
		what, body      string
		publishes, runs string
		faults          []string // "category: what it says"
	}{
		{"a fault with nothing before it", "factory: aws-0\nreleases: ^v\n", "?", "standard", []string{"releases: " + notGlob}},
		{"no key", "factory: aws-0\n", "", "standard", nil},
		{"a fault where there was no key", "factory: aws-0\nreleases: ^v\n", "?", "standard", []string{"releases: " + notGlob}},
		{"versions", "factory: aws-0\nreleases: v*\n", "v*", "standard", nil},
		{"a fault keeps the last good pattern", "factory: aws-0\nreleases: ^v\n", "v*", "standard", []string{"releases: " + notGlob}},
		{"and the workflow beside it is taken", "factory: aws-0\nreleases: ^v\nworkflow: {default: careful}\n", "v*", "careful", []string{"releases: " + notGlob}},
		{"a fault in the workflow", "factory: aws-0\nreleases: maku-*\nworkflow: {default: thorough}\n", "maku-*", "careful", []string{"workflow: is not one of"}},
		{"one in each", "factory: aws-0\nreleases: [v*]\nworkflow: [quick]\n", "maku-*", "careful", []string{"releases: such as", "workflow: expected a mapping"}},
		{"none any more", "factory: aws-0\nworkflow: {default: quick}\n", "", "quick", nil},
		{"versions again", "factory: aws-0\nreleases: v*\n", "v*", "standard", nil},
		{"another factory's", "factory: gcp-0\nreleases: v*\n", "?", "standard", nil},
		{"versions once more", "factory: aws-0\nreleases: v*\n", "v*", "standard", nil},
		{"no file", "", "?", "standard", nil},
	} {
		o.body = step.body
		if err := o.fence.Refresh(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := o.publishes(); got != step.publishes || o.runs() != step.runs {
			t.Fatalf("%s: publishes %q and runs %s, want %q and %s", step.what, got, o.runs(), step.publishes, step.runs)
		}
		faults := o.files.Invalid("o/r")
		if len(faults) != len(step.faults) {
			t.Fatalf("%s: faults %+v, want %q", step.what, faults, step.faults)
		}
		for i, f := range faults {
			category, says, _ := strings.Cut(step.faults[i], ": ")
			if f.Category != category || !strings.Contains(f.Message, says) {
				t.Fatalf("%s: fault %+v, want %q", step.what, f, step.faults[i])
			}
		}
	}
}

// The platform stops defining the workflow a repository chose: its own setting applies at once, and the
// next read of the file says so.
func TestAChoiceThePlatformNoLongerOffers(t *testing.T) {
	o := newOwnFile()
	o.body = "factory: aws-0\nworkflow: {default: careful}\n"
	if err := o.fence.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	next := repos("o/r")
	next.Hash = "next"
	next.HarnessProfiles, _, _ = config.ShippedWorkflows()
	delete(next.HarnessProfiles, "careful")
	o.live.Publish(next)
	if got := o.runs(); got != "standard" {
		t.Fatalf("runs %s, which this factory has not", got)
	}
	if err := o.fence.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if f := o.files.Invalid("o/r"); len(f) != 1 || f[0].Category != repofiles.FileWorkflow || !strings.Contains(f[0].Message, `"careful" is not one of`) {
		t.Fatalf("faults %+v", f)
	}
}

// A restart while a block has a fault goes on with the last good one: the status names the last file whose
// blocks were all good, and the start reads it again.
func TestARestartKeepsTheLastGoodChoice(t *testing.T) {
	for name, bad := range map[string]string{
		"a fault in the workflow": "factory: aws-0\nworkflow: {default: thorough}\nreleases: v*\n",
		"a fault in the releases": "factory: aws-0\nworkflow: {default: careful}\nreleases: ^v\n",
	} {
		t.Run(name, func(t *testing.T) { restartKeeps(t, bad) })
	}
}

func restartKeeps(t *testing.T, bad string) {
	const good = "factory: aws-0\nworkflow: {default: careful}\nreleases: v*\n"
	before := newOwnFile()
	for _, before.body = range []string{good, bad} {
		if err := before.fence.Refresh(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	kept, ok := before.files.LastValid("o/r", repopath.File)
	if !ok || kept.BlobSHA != repofiles.BlobSHA([]byte(good)) {
		t.Fatalf("the status names %+v, want the last good file", kept)
	}

	sch, err := factoryScheme(runwatch.DefaultKind)
	if err != nil {
		t.Fatal(err)
	}
	repo := &factoryv1.Repository{ObjectMeta: metav1.ObjectMeta{Name: "r", Namespace: "ns"}, Spec: factoryv1.RepositorySpec{Repository: "O/r"},
		Status: factoryv1.RepositoryStatus{Config: &factoryv1.RepositoryConfigStatus{LastValid: []factoryv1.LastValidFile{{Path: kept.Path, BlobSHA: kept.BlobSHA}}}}}
	after := newOwnFile()
	after.body = bad
	blob := func(_ context.Context, repository, sha string) ([]byte, error) {
		if repository != "O/r" || sha != kept.BlobSHA {
			t.Fatalf("asked for %s of %s", sha, repository)
		}
		return []byte(good), nil
	}
	seedLastValidFromRepositories(t.Context(), fake.NewClientBuilder().WithScheme(sch).WithObjects(repo).Build(), "ns",
		after.files, after.fence, nil, after.choices, blob, nil)
	if err := after.fence.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if after.runs() != "careful" || after.publishes() != "v*" {
		t.Fatalf("after the restart it runs %s and publishes %q, want careful and v*", after.runs(), after.publishes())
	}
}

// A repository's first-ever .github/maku.yaml with a valid factory and an invalid workflow block still
// persists its lastValid fence SHA so a restart keeps ownership.
func TestFirstFileWithInvalidWorkflowStillPersistsFenceLastValid(t *testing.T) {
	badFirst := "factory: aws-0\nworkflow: [careful]\n"
	before := newOwnFile()
	before.body = badFirst
	if err := before.fence.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	kept, ok := before.files.LastValid("o/r", repopath.File)
	if !ok || kept.BlobSHA != repofiles.BlobSHA([]byte(badFirst)) {
		t.Fatalf("first valid fence with invalid workflow: lastValid = %+v (ok=%v), want SHA %s",
			kept, ok, repofiles.BlobSHA([]byte(badFirst)))
	}
	if got := before.runs(); got != "standard" {
		t.Fatalf("runs %s, want standard", got)
	}
	if f := before.files.Invalid("o/r"); len(f) != 1 || f[0].Category != repofiles.FileWorkflow {
		t.Fatalf("faults %+v, want one workflow fault", f)
	}

	sch, err := factoryScheme(runwatch.DefaultKind)
	if err != nil {
		t.Fatal(err)
	}
	repo := &factoryv1.Repository{
		ObjectMeta: metav1.ObjectMeta{Name: "r", Namespace: "ns"},
		Spec:       factoryv1.RepositorySpec{Repository: "o/r"},
		Status: factoryv1.RepositoryStatus{Config: &factoryv1.RepositoryConfigStatus{
			LastValid: []factoryv1.LastValidFile{{Path: kept.Path, BlobSHA: kept.BlobSHA}},
		}},
	}
	// Restart with a broken YAML file: seeded lastValid fence ownership keeps it owned.
	after := newOwnFile()
	after.body = "factory: [\n"
	seedLastValidFromRepositories(t.Context(), fake.NewClientBuilder().WithScheme(sch).WithObjects(repo).Build(), "ns",
		after.files, after.fence, nil, nil, nil, nil)
	if err := after.fence.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !after.fence.Owned("o/r") {
		t.Fatal("after restart with broken YAML, repository lost ownership despite prior valid fence")
	}
}
