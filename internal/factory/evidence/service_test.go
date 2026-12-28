// SPDX-License-Identifier: Apache-2.0

package evidence

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/mergepolicy"
	"github.com/Smana/maku/internal/factory/repopath"
	"github.com/Smana/maku/internal/factory/resources"
)

type fakeSource struct {
	// How an audited pull request ended, and the fingerprint of its change.
	closedBy, changes map[int]string
	closedAt          map[int]time.Time
	file              string
	filePath          string
	fileErr           error
	found             bool
	merged            map[string][]PR // by the filter's first word
	reverts           []Revert
	bodies            map[int][]BodyVersion
	texts             map[string][]BodyVersion // a comment's, by node
	records           map[int]PR               // by number: what no search finds any more
	unmerged          map[string][]PR          // the same
	err               error
	// gate, when set, holds every search until it is closed or the search's context ends.
	gate chan struct{}

	mu       sync.Mutex
	filters  []string
	inFlight int
	peak     int
	ctxErr   error // a search's context error when it ended
}

func (f *fakeSource) enter(ctx context.Context, filter string) error {
	f.mu.Lock()
	f.filters = append(f.filters, filter)
	f.inFlight++
	f.peak = max(f.peak, f.inFlight)
	f.mu.Unlock()
	defer func() { f.mu.Lock(); f.inFlight--; f.mu.Unlock() }()
	if f.gate == nil {
		return nil
	}
	select {
	case <-f.gate:
		return nil
	case <-ctx.Done():
		f.mu.Lock()
		f.ctxErr = ctx.Err()
		f.mu.Unlock()
		return ctx.Err()
	}
}

func (f *fakeSource) MergedRecords(ctx context.Context, filter string) ([]PR, error) {
	if err := f.enter(ctx, filter); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := slices.Clone(f.merged[strings.Fields(filter)[0]])
	for i, p := range out {
		out[i].LabelEvents = byMerger(p.Labels, p.LabelEvents)
	}
	return out, f.err
}
func (f *fakeSource) RevertRecords(context.Context) ([]Revert, error) {
	out := slices.Clone(f.reverts)
	for i, r := range out {
		out[i].LabelEvents = byMerger(r.Labels, r.LabelEvents)
	}
	return out, nil
}

func (f *fakeSource) BodyVersions(_ context.Context, n int) ([]BodyVersion, error) {
	vs, ok := f.bodies[n]
	if !ok {
		return nil, errors.New("github: 502")
	}
	return vs, nil
}

func (f *fakeSource) CommentVersions(_ context.Context, node string) ([]BodyVersion, error) {
	vs, ok := f.texts[node]
	if !ok {
		return nil, errors.New("github: 502")
	}
	return vs, nil
}

func (f *fakeSource) ClosedBy(_ context.Context, n int) (string, time.Time, error) {
	return f.closedBy[n], f.closedAt[n], nil
}

func (f *fakeSource) Change(_ context.Context, n int) (string, error) { return f.changes[n], nil }

func (f *fakeSource) Record(_ context.Context, n int) (PR, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.records[n]
	if !ok {
		return PR{}, fmt.Errorf("github: no pull request %d", n)
	}
	return p, nil
}

// byMerger are evs, or, for a fixture that names none, the merger adding each of ls.
func byMerger(ls []Label, evs []LabelEvent) []LabelEvent {
	if evs != nil {
		return evs
	}
	for _, l := range ls {
		evs = append(evs, LabelEvent{Actor: "ogenki-agent-merger[bot]", Label: l.Name})
	}
	return evs
}

// UnmergedRecords never waits on the gate: it is read before the classes, once per author.
func (f *fakeSource) UnmergedRecords(_ context.Context, filter string) ([]PR, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.filters = append(f.filters, filter)
	return f.unmerged[strings.Fields(filter)[0]], nil
}
func (f *fakeSource) FenceFile(context.Context) (string, []byte, bool, error) {
	return cmp.Or(f.filePath, repopath.OldFile), []byte(f.file), f.found, f.fileErr
}
func (f *fakeSource) DefaultBranch(context.Context) (string, error) { return "main", nil }

func (f *fakeSource) searches() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.filters)
}

func cleanPRs(n int) []PR {
	var out []PR
	resolved := config.ShortHash(config.ResolvedHash(serviceCfg().Repositories[0].Classes["docs-links"]))
	for i := range n {
		head := fmt.Sprintf("%040x", i)
		out = append(out, PR{Number: 100 + i, HeadRefOid: head, MergedBy: &Actor{Login: "Smana"}, Comments: []Comment{{
			Author: Actor{Login: "ogenki-agent-factory[bot]"},
			Body: "would auto-merge: `docs-links`\n\n<!-- agent-factory scope=x event=would-arm-1 head=" + head + " -->\n\n" +
				"<!-- agent-factory-decision head=" + head + " class=docs-links decision=shadow:shadow_would_arm files=1/3 lines=2/20 paused=false capped=false resolved=" + resolved + " reviewer=glm-5.3 -->"}}})
	}
	return out
}

func serviceCfg() *config.Config {
	return &config.Config{FactoryLogin: "ogenki-agent-factory[bot]", AgentsLogin: "ogenki-agents[bot]",
		Repositories: []config.Repository{{Name: "Smana/cloud-native-ref", Maintainers: []string{"Smana"}, Merge: config.Merge{MergerLogin: "ogenki-agent-merger[bot]"},
			Classes: map[string]config.Class{"docs-links": {Shadow: true}}}}}
}

func service(src Source, now func() time.Time) *Service {
	return &Service{Cfg: serviceCfg(), Sources: func(string) (Source, bool) { return src, true }, Now: now,
		CanWrite: func(context.Context, string, string) (bool, error) { return true, nil }}
}

// cutOver is a service whose repository is cut over to its own file (stage 4): the file's bindings
// are its classes.
func cutOver(src Source, now func() time.Time) *Service {
	cfg := serviceCfg()
	cfg.PolicyManagement.Stage = config.StageManage
	cfg.Repositories[0].ClassAuthority = config.ClassAuthorityRepository
	s := service(src, now)
	s.Cfg = cfg
	return s
}

// wait blocks until no refresh of repository runs.
func (s *Service) wait(t *testing.T, repository string) {
	t.Helper()
	s.mu.Lock()
	idle := s.entry(repository).idle()
	s.mu.Unlock()
	select {
	case <-idle:
	case <-time.After(5 * time.Second):
		t.Fatal("the refresh never ended")
	}
}

// The canary at its exit: twenty decisions merged unchanged, no bad outcome, a merged drill. Once
// refreshed, the report proposes the one-line change and is served from the cache for TTL.
func TestServiceReportsAndProposes(t *testing.T) {
	now := time.Date(2026, 11, 8, 0, 0, 0, 0, time.UTC)
	src := &fakeSource{file: policyFile, found: true,
		merged:  map[string][]PR{"author:app/ogenki-agents": cleanPRs(20)},
		reverts: []Revert{{Body: "Reverts Smana/cloud-native-ref#100", Labels: []Label{{Name: "factory/drill"}}, State: "MERGED"}}}
	s := cutOver(src, func() time.Time { return now })
	if err := s.Refresh(t.Context(), "smana/cloud-native-ref"); err != nil {
		t.Fatal(err)
	}
	r, err := s.Report(t.Context(), "smana/cloud-native-ref")
	if err != nil {
		t.Fatal(err)
	}
	if r.Repository != "Smana/cloud-native-ref" || r.Minimum != 20 || len(r.Classes) != 2 || r.EvidenceAt == nil || !r.EvidenceAt.Equal(now) {
		t.Fatalf("%+v", r)
	}
	c := r.Classes[0]
	if c.Class != "docs-links" || c.Source != "repository" || c.Mode != "shadow" || c.Evidence == nil || !c.Evidence.Eligible || c.Evidence.Clean != 20 ||
		c.Proposal == nil || c.Proposal.Line != 6 || c.Proposal.EditURL != "" ||
		!strings.Contains(c.Proposal.File, "mode: live   # promoted") {
		t.Fatalf("%+v", c)
	}
	if !slices.Contains(src.filters, "author:app/ogenki-agents merged:>=2026-05-12 commenter:app/ogenki-agent-factory") ||
		!slices.Contains(src.filters, `label:"factory/merged:docs-links" merged:>=2026-05-12`) {
		t.Fatalf("%q", src.filters)
	}
	n := src.searches()
	if _, err := s.Report(t.Context(), "Smana/cloud-native-ref"); err != nil {
		t.Fatal(err)
	}
	s.wait(t, "Smana/cloud-native-ref")
	if src.searches() != n {
		t.Fatal("read again inside the TTL")
	}
}

// B5, follow-up of #538: a repository file in the binding shape reports its bindings, each with
// its binding's mode, and proposes the one-token change of a shadow binding.
func TestServiceProposesABindingsMode(t *testing.T) {
	now := time.Date(2026, 11, 8, 0, 0, 0, 0, time.UTC)
	src := &fakeSource{file: boundFile, found: true}
	s := service(src, func() time.Time { return now })
	// Cut over (stage 4): the file holds the authoritative bindings, so it is the one promoted.
	cfg := s.Cfg.Current()
	cfg.Repositories[0].ClassAuthority, cfg.PolicyManagement.Stage = config.ClassAuthorityRepository, config.StageManage
	if err := s.Refresh(t.Context(), "smana/cloud-native-ref"); err != nil {
		t.Fatal(err)
	}
	r, err := s.Report(t.Context(), "smana/cloud-native-ref")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, c := range r.Classes {
		names = append(names, c.Class+":"+c.Source+":"+c.Mode)
	}
	if strings.Join(names, " ") != "docs:repository:disabled docs-links:repository:shadow revert:repository:shadow" {
		t.Fatalf("classes %v", names)
	}
	for _, c := range r.Classes {
		if c.Proposal != nil && c.Proposal.EditURL != "" {
			t.Fatalf("%s: a repository-held class carries an edit link: %+v", c.Class, c.Proposal)
		}
		switch {
		case c.Mode == "shadow" && (c.Proposal == nil || !strings.Contains(c.Proposal.File, "mode: live")):
			t.Fatalf("%s: %+v", c.Class, c.Proposal)
		case c.Mode != "shadow" && c.Unproposed != "not_shadow":
			t.Fatalf("%s: %+v", c.Class, c)
		}
	}
}

// D10: a cut-over repository's class reads as it is served. A live binding a relaxing edit demoted
// reads shadow, reason relaxed, and offers a lift: maku's pull request annotates its mode
// line. Its sentence is the shadow one.
func TestACutOverClassReadsAsServedWhileDemoted(t *testing.T) {
	src := &fakeSource{file: strings.Replace(boundFile, "{name: docs-links, mode: shadow", "{name: docs-links, mode: live", 1), found: true}
	s := cutOver(src, time.Now)
	// The watch's view, as config.SetClassSource serves it: the demoted class in shadow.
	s.Cfg.Current().SetClassSource(func(string) (map[string]config.Class, bool) {
		return map[string]config.Class{"docs-links": {Shadow: true}, "revert": {Shadow: true}}, true
	})
	s.Demoted = func(repository string) map[string]mergepolicy.Demotion {
		if repository != "Smana/cloud-native-ref" {
			t.Fatalf("asked for %q", repository)
		}
		return map[string]mergepolicy.Demotion{"docs-links": {Hash: "abc", Why: []string{"maxModifiedLines raised or removed"}}}
	}
	r, err := s.Report(t.Context(), "Smana/cloud-native-ref")
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(r.Classes, func(c ClassReport) bool { return c.Class == "docs-links" })
	if i < 0 {
		t.Fatalf("%+v", r.Classes)
	}
	c := r.Classes[i]
	if c.Source != "repository" || c.Mode != "shadow" || c.Reason != "relaxed" || c.Unproposed != "" || c.Proposal == nil ||
		c.Proposal.Line != 4 || c.Proposal.EditURL != "" ||
		!strings.Contains(c.Proposal.File, "{name: docs-links, mode: live, holdoutChecks: ['Check the documentation links 🔗']}  # maku: live over relaxation abc\n") {
		t.Fatalf("%+v %+v", c, c.Proposal)
	}
	if c.Meaning == nil || !strings.HasPrefix(c.Meaning.Lead, "Would merge") {
		t.Fatalf("the shadow sentence: %+v", c.Meaning)
	}
	for _, other := range r.Classes {
		if other.Class != "docs-links" && other.Reason != "" {
			t.Fatalf("only the demoted class carries a reason: %+v", other)
		}
	}
}

// A policy file maku cannot edit costs its policies their proposal, never the repository its report.
func TestAFileWithAnotherLineBreakIsStillReported(t *testing.T) {
	s := cutOver(&fakeSource{file: "# one\u2028# two\n" + boundFile, found: true}, time.Now)
	r, err := s.Report(t.Context(), "Smana/cloud-native-ref")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, c := range r.Classes {
		if c.Proposal != nil {
			t.Errorf("%s is proposed: %+v", c.Class, c.Proposal)
		}
		got[c.Class] = c.Unproposed
	}
	want := map[string]string{"docs-links": "unsupported_line_break", "revert": "unsupported_line_break", "docs": "not_shadow"}
	if !maps.Equal(got, want) {
		t.Fatalf("reported %v, want %v", got, want)
	}
}

// The same for a manifest that quotes such a character, from a check's name here.
func TestAManifestWithAnotherLineBreakIsStillReported(t *testing.T) {
	cfg := boundCfg()
	cfg.Repositories[0].Bindings[0].HoldoutChecks = []string{"lint\u2028docs"}
	s := service(&fakeSource{file: "factory: aws-0\n", found: true}, time.Now)
	s.Cfg, s.Namespace = cfg, "factory"
	r, err := s.Report(t.Context(), "Smana/cloud-native-ref")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Classes) != 3 || r.Classes[0].Proposal != nil || r.Classes[0].Unproposed != "unsupported_line_break" {
		t.Fatalf("%+v", r.Classes)
	}
}

// RP7: a demoted class whose line cannot be annotated, here a file read before the relaxation
// landed, is not proposed: lift_refused, and the card says to tighten it by hand.
func TestADemotedClassWhoseLineCannotBeAnnotatedIsNotProposed(t *testing.T) {
	s := cutOver(&fakeSource{file: boundFile, found: true}, time.Now) // docs-links reads shadow here
	s.Cfg.Current().SetClassSource(func(string) (map[string]config.Class, bool) {
		return map[string]config.Class{"docs-links": {Shadow: true}, "revert": {Shadow: true}}, true
	})
	s.Demoted = func(string) map[string]mergepolicy.Demotion {
		return map[string]mergepolicy.Demotion{"docs-links": {Hash: "abc"}}
	}
	r, err := s.Report(t.Context(), "Smana/cloud-native-ref")
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(r.Classes, func(c ClassReport) bool { return c.Class == "docs-links" })
	if i < 0 || r.Classes[i].Proposal != nil || r.Classes[i].Unproposed != "lift_refused" {
		t.Fatalf("%+v", r.Classes)
	}
}

// MP15: under repository authority every class is the file's, even while the file the report read
// declares none (just cut over, or a fence-only file serving the last valid classes): never central.
func TestACutOverRepositorysClassesAreTheFilesWhateverTheReadFileSays(t *testing.T) {
	s := cutOver(&fakeSource{file: "factory: aws-0\n", found: true}, time.Now)
	r, err := s.Report(t.Context(), "Smana/cloud-native-ref")
	if err != nil || len(r.Classes) != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	if c := r.Classes[0]; c.Source != "repository" || c.Proposal != nil || c.Unproposed != "not_in_repository_policy" {
		t.Fatalf("%+v", c)
	}
}

// Without classes in the file, the central classes are reported with no proposal: a promotion
// edits the repository's file (MP1), never the central config.
func TestServiceFallsBackToTheCentralClasses(t *testing.T) {
	src := &fakeSource{file: "factory: aws-0\n", found: true}
	s := service(src, time.Now)
	r, err := s.Report(t.Context(), "Smana/cloud-native-ref")
	if err != nil || len(r.Classes) != 1 || r.Classes[0].Source != "central" || r.Classes[0].Proposal != nil ||
		r.Classes[0].Unproposed != "not_in_repository_policy" {
		t.Fatalf("%+v %v", r, err)
	}
	// CS7: each class carries the sentence of what this repository serves.
	if m := r.Classes[0].Meaning; m == nil || m.Text == "" || m.Signal == "" {
		t.Fatalf("no sentence: %+v", r.Classes[0])
	}
	if _, err := s.Report(t.Context(), "Smana/elsewhere"); !errors.Is(err, ErrUnknownRepository) {
		t.Fatal(err)
	}
	if err := s.Refresh(t.Context(), "Smana/elsewhere"); !errors.Is(err, ErrUnknownRepository) {
		t.Fatal(err)
	}
}

// The editor gives a template a profile its author may take: the report names those that run
// nothing, which only an adopted class takes.
func TestServiceNamesTheProfilesAnAdoptedClassTakes(t *testing.T) {
	cfg := serviceCfg()
	cfg.HarnessProfiles = map[string]config.HarnessProfile{"plain": {}, "checked": {Checks: new(true)}, "adopted-none": {Template: config.TemplateNone}}
	src := &fakeSource{file: policyFile, found: true}
	s := &Service{Cfg: cfg, Sources: func(string) (Source, bool) { return src, true }, Now: time.Now}
	r, err := s.Report(t.Context(), "Smana/cloud-native-ref")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.HarnessProfiles, []string{"adopted-none", "checked", "plain"}) || !slices.Equal(r.AdoptedProfiles, []string{"adopted-none"}) {
		t.Fatalf("%v %v", r.HarnessProfiles, r.AdoptedProfiles)
	}
}

// The page's read never waits on GitHub's search: with every search held, the report answers at
// once with the policy, the classes and the editor's inputs, each class's evidence pending.
func TestReportAnswersWhileTheSearchesHang(t *testing.T) {
	src := &fakeSource{file: policyFile, found: true, gate: make(chan struct{})}
	defer close(src.gate)
	s := cutOver(src, time.Now)
	done := make(chan Report, 1)
	go func() {
		r, err := s.Report(t.Context(), "Smana/cloud-native-ref")
		if err != nil {
			t.Error(err)
		}
		done <- r
	}()
	select {
	case r := <-done:
		if len(r.Classes) != 2 || r.Policy == nil || r.DefaultBranch != "main" || r.File == "" || r.EvidenceAt != nil {
			t.Fatalf("%+v", r)
		}
		for _, c := range r.Classes {
			if c.Evidence != nil {
				t.Fatalf("%s: evidence before any search returned: %+v", c.Class, c.Evidence)
			}
		}
		if r.Classes[0].Proposal == nil {
			t.Fatal("the proposal needs the file only, never the evidence")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the report waited on the evidence")
	}
}

// The request that found the evidence missing started its read, and the read outlives the request:
// its context is its own, bounded by the Service's deadline.
func TestACancelledRequestDoesNotCancelTheRead(t *testing.T) {
	src := &fakeSource{file: policyFile, found: true, gate: make(chan struct{}),
		merged: map[string][]PR{"author:app/ogenki-agents": cleanPRs(3)}}
	s := service(src, time.Now)
	ctx, cancel := context.WithCancel(t.Context())
	if _, err := s.Report(ctx, "Smana/cloud-native-ref"); err != nil {
		t.Fatal(err)
	}
	cancel()
	time.Sleep(20 * time.Millisecond) // a read tied to the request would end here
	close(src.gate)
	s.wait(t, "Smana/cloud-native-ref")
	if src.ctxErr != nil {
		t.Fatalf("the read was cancelled with the request: %v", src.ctxErr)
	}
	r, err := s.Report(t.Context(), "Smana/cloud-native-ref")
	if err != nil || r.EvidenceAt == nil || r.Classes[0].Evidence == nil || r.Classes[0].Evidence.Clean != 3 {
		t.Fatalf("%+v %v", r, err)
	}
}

// One read per repository at a time: reports and refreshes that arrive while it runs start none.
func TestOneReadPerRepositoryAtATime(t *testing.T) {
	src := &fakeSource{file: policyFile, found: true, gate: make(chan struct{})}
	s := cutOver(src, time.Now)
	for range 5 {
		if _, err := s.Report(t.Context(), "Smana/cloud-native-ref"); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Refresh(t.Context(), "Smana/cloud-native-ref"); !errors.Is(err, ErrInFlight) {
		t.Fatalf("a second read started: %v", err)
	}
	close(src.gate)
	s.wait(t, "Smana/cloud-native-ref")
	// One read: the reverts and the author's unmerged pull requests, then per class one author search
	// and two label searches.
	if n := src.searches(); n != 1+2*3 {
		t.Fatalf("%d searches: %q", n, src.filters)
	}
}

// The classes are read concurrently, never more than Parallel searches at once.
func TestTheClassReadsAreBounded(t *testing.T) {
	var b strings.Builder
	b.WriteString("factory: aws-0\nmergePolicies:\n")
	for i := range 12 {
		fmt.Fprintf(&b, "  - {name: c%02d, mode: shadow}\n", i)
	}
	src := &fakeSource{file: b.String(), found: true, gate: make(chan struct{})}
	s := cutOver(src, time.Now)
	s.Parallel = 3
	go func() { _ = s.Refresh(t.Context(), "Smana/cloud-native-ref") }()
	deadline := time.After(2 * time.Second)
	for {
		src.mu.Lock()
		in := src.inFlight
		src.mu.Unlock()
		if in == 3 {
			break
		}
		select {
		case <-deadline:
			t.Fatalf("%d searches in flight, want 3", in)
		case <-time.After(time.Millisecond):
		}
	}
	time.Sleep(20 * time.Millisecond) // room for a fourth to start, were it allowed
	close(src.gate)
	s.wait(t, "Smana/cloud-native-ref")
	if src.peak != 3 {
		t.Fatalf("peak %d searches in flight, want 3", src.peak)
	}
	if r, _ := s.Report(t.Context(), "Smana/cloud-native-ref"); len(r.Classes) != 12 || r.Classes[11].Evidence == nil {
		t.Fatalf("%+v", r)
	}
}

// A failed read keeps the last good evidence and says why it is stale; a rate limit backs off
// before the next read, which then replaces both.
func TestAFailedReadKeepsTheLastGoodEvidence(t *testing.T) {
	now := time.Date(2026, 11, 8, 0, 0, 0, 0, time.UTC)
	src := &fakeSource{file: policyFile, found: true, merged: map[string][]PR{"author:app/ogenki-agents": cleanPRs(4)}}
	s := service(src, func() time.Time { return now })
	if err := s.Refresh(t.Context(), "Smana/cloud-native-ref"); err != nil {
		t.Fatal(err)
	}
	good := now
	now = now.Add(TTL)
	src.mu.Lock()
	src.err = errors.New(`forge: search pull request records: non-200 OK status code: 403 Forbidden body: "API rate limit exceeded for installation"`)
	src.mu.Unlock()
	if err := s.Refresh(t.Context(), "Smana/cloud-native-ref"); err == nil {
		t.Fatal("a failed read is an error")
	}
	r, err := s.Report(t.Context(), "Smana/cloud-native-ref")
	if err != nil || r.EvidenceAt == nil || !r.EvidenceAt.Equal(good) || r.EvidenceError != ReasonRateLimited ||
		r.Classes[0].Evidence == nil || r.Classes[0].Evidence.Clean != 4 {
		t.Fatalf("%+v %v", r, err)
	}
	if s.due("Smana/cloud-native-ref") {
		t.Fatal("a rate limit is read again at once")
	}
	now = now.Add(maxBackoff)
	if !s.due("Smana/cloud-native-ref") {
		t.Fatal("never read again after the backoff")
	}
	src.mu.Lock()
	src.err = nil
	src.mu.Unlock()
	if err := s.Refresh(t.Context(), "Smana/cloud-native-ref"); err != nil {
		t.Fatal(err)
	}
	if r, _ := s.Report(t.Context(), "Smana/cloud-native-ref"); r.EvidenceError != "" || !r.EvidenceAt.Equal(now) {
		t.Fatalf("%+v", r)
	}
}

func TestReasonNamesTheFailure(t *testing.T) {
	for err, want := range map[error]string{
		errors.New("You have exceeded a secondary rate limit"): ReasonRateLimited,
		fmt.Errorf("x: %w", context.DeadlineExceeded):          ReasonDeadline,
		fmt.Errorf("x: %w", context.Canceled):                  ReasonCancelled,
		errors.New("boom"):                                     ReasonUnreadable,
	} {
		if got := Reason(err); got != want {
			t.Errorf("%v: %s, want %s", err, got, want)
		}
	}
}

// The refresher reads the owned repositories that are due, and records each one's evidence age.
func TestRefresherReadsOwnedRepositories(t *testing.T) {
	now := time.Date(2026, 11, 8, 0, 0, 0, 0, time.UTC)
	src := &fakeSource{file: policyFile, found: true}
	s := service(src, func() time.Time { return now })
	s.Cfg.Current().Repositories = append(s.Cfg.Current().Repositories, config.Repository{Name: "Smana/elsewhere"})
	ages := map[string]time.Duration{}
	r := &Refresher{Service: s, Owned: func(repo string) bool { return repo == "Smana/cloud-native-ref" },
		OnAge: func(_ context.Context, repo string, age time.Duration) { ages[repo] = age }}
	if !r.NeedLeaderElection() {
		t.Fatal("every replica would read GitHub")
	}
	r.Tick(t.Context())
	if src.searches() == 0 || len(ages) != 1 || ages["Smana/cloud-native-ref"] != 0 {
		t.Fatalf("%d searches, ages %v", src.searches(), ages)
	}
	n := src.searches()
	now = now.Add(time.Minute)
	r.Tick(t.Context())
	if src.searches() != n || ages["Smana/cloud-native-ref"] != time.Minute {
		t.Fatalf("read again inside the TTL, or no age: %v", ages)
	}
}

// A merge whose watch never finished is handed over for recovery, one with a verdict is not.
func TestRefresherHandsOverTheMergesWithoutAVerdict(t *testing.T) {
	now := time.Date(2026, 11, 8, 0, 0, 0, 0, time.UTC)
	at := now.Add(-20 * 24 * time.Hour)
	src := &fakeSource{file: policyFile, found: true, merged: map[string][]PR{"label:\"factory/merged:docs-links\"": {
		{Number: 7, MergedBy: &Actor{Login: "Smana"}, MergedAt: at, MergeCommitOid: "c7"},
		{Number: 8, MergedBy: &Actor{Login: "Smana"}, MergedAt: at, MergeCommitOid: "c8", Comments: []Comment{{
			Author: Actor{Login: "ogenki-agent-factory[bot]"}, Body: "<!-- agent-factory scope=x event=monitor-8 verdict=healthy -->"}}},
	}}}
	got := map[string][]SilentMerge{}
	r := &Refresher{Service: service(src, func() time.Time { return now }), Owned: func(repo string) bool { return repo == "Smana/cloud-native-ref" },
		OnSilent: func(_ context.Context, repo, class string, merges []SilentMerge) { got[repo+"/"+class] = merges }}
	r.Tick(t.Context())
	if want := []SilentMerge{{Number: 7, MergeCommitOid: "c7", MergedAt: at}}; len(got) != 1 || !slices.Equal(got["Smana/cloud-native-ref/docs-links"], want) {
		t.Fatalf("%+v", got)
	}
}

// A bound policy the factory serves no class for has unknown adopted logins: nothing is handed over,
// or the bot's own unjudged merges would be.
func TestAnUnresolvedClassHandsOverNothing(t *testing.T) {
	now := time.Date(2026, 11, 8, 0, 0, 0, 0, time.UTC)
	pr := []PR{{Number: 7, MergedBy: &Actor{Login: "Smana"}, MergedAt: now.Add(-20 * 24 * time.Hour), MergeCommitOid: "c7"}}
	src := &fakeSource{file: policyFile, found: true, merged: map[string][]PR{
		"label:\"factory/merged:docs-links\"": pr, "label:\"factory/merged:ghost\"": pr}}
	s := service(src, func() time.Time { return now })
	s.Cfg.Current().Repositories[0].Bindings = []config.Binding{{Name: "docs-links", Mode: "shadow"}, {Name: "ghost", Mode: "shadow"}}
	var got []string
	r := &Refresher{Service: s, Owned: func(string) bool { return true },
		OnSilent: func(_ context.Context, _, class string, _ []SilentMerge) { got = append(got, class) }}
	r.Tick(t.Context())
	if !slices.Equal(got, []string{"docs-links"}) {
		t.Fatalf("handed over %v", got)
	}
}

// D11: the refresher emits clean, changed and reverted shadow tally counts per class after each tick.
func TestRefresherEmitsShadowTally(t *testing.T) {
	now := time.Date(2026, 11, 8, 0, 0, 0, 0, time.UTC)
	prs := cleanPRs(3)
	// PR 101 was changed after the shadow decision (different merged head).
	prs[1].HeadRefOid = strings.Repeat("f", 40)
	// PR 102 was reverted.
	src := &fakeSource{
		file:    policyFile,
		found:   true,
		merged:  map[string][]PR{"author:app/ogenki-agents": prs},
		reverts: []Revert{{Body: "Reverts Smana/cloud-native-ref#102", State: stateMerged}},
	}
	s := service(src, func() time.Time { return now })
	got := map[string]int{}
	etas := map[string]int{}
	r := &Refresher{
		Service: s,
		Owned:   func(repo string) bool { return repo == "Smana/cloud-native-ref" },
		OnShadowTally: func(_ context.Context, repo, class, result string, n int) {
			got[repo+"/"+class+"/"+result] = n
		},
		OnPromotionETA: func(_ context.Context, repo, class string, weeks int) {
			etas[repo+"/"+class] = weeks
		},
	}
	r.Tick(t.Context())
	for k, want := range map[string]int{
		"Smana/cloud-native-ref/docs-links/clean":    1,
		"Smana/cloud-native-ref/docs-links/changed":  1,
		"Smana/cloud-native-ref/docs-links/reverted": 1,
	} {
		if got[k] != want {
			t.Errorf("%s = %d, want %d (all: %v)", k, got[k], want, got)
		}
	}
	// cleanPRs have zero MergedAt, so pace=0 and OnPromotionETA is not called.
	if len(etas) != 0 {
		t.Errorf("zero-pace ETA emitted %v, want none", etas)
	}
}

// D14: the refresher emits promotion ETA weeks when pace > 0 and clean < minimum.
func TestRefresherEmitsPromotionETA(t *testing.T) {
	now := time.Date(2026, 11, 8, 0, 0, 0, 0, time.UTC)
	prs := cleanPRs(2)
	prs[0].MergedAt = now.Add(-2 * 24 * time.Hour)
	prs[1].MergedAt = now.Add(-5 * 24 * time.Hour)
	src := &fakeSource{
		file:   policyFile,
		found:  true,
		merged: map[string][]PR{"author:app/ogenki-agents": prs},
	}
	s := service(src, func() time.Time { return now })
	etas := map[string]int{}
	r := &Refresher{
		Service: s,
		Owned:   func(repo string) bool { return repo == "Smana/cloud-native-ref" },
		OnPromotionETA: func(_ context.Context, repo, class string, weeks int) {
			etas[repo+"/"+class] = weeks
		},
	}
	r.Tick(t.Context())
	// minimum=20, clean=2, pace=2 in 28d (0.5/week) => ceil(18 / 0.5) = 36 weeks.
	if got := etas["Smana/cloud-native-ref/docs-links"]; got != 36 {
		t.Fatalf("eta = %d, want 36 (all: %v)", got, etas)
	}
}

// boundCfg serves Smana/cloud-native-ref from its Repository's bindings (B3): dead-links is
// bound but dropped (B9), the other two served at their policies' generations.
func boundCfg() *config.Config {
	cfg := serviceCfg()
	rc := &cfg.Repositories[0]
	rc.Maintainers, rc.TriggerLabel = []string{"Smana"}, "factory/ready"
	rc.Classes = map[string]config.Class{"docs-links": {Shadow: true}, "revert": {Shadow: true}}
	rc.Bound = []string{"docs-links", "revert", "dead-links"}
	rc.Bindings = []config.Binding{{Name: "docs-links", Mode: "shadow", HoldoutChecks: []string{"lint"}},
		{Name: "revert", Mode: "shadow", HoldoutChecks: []string{"lint"}},
		{Name: "dead-links", Mode: "shadow", AllowedFiles: []string{`^docs/`}, HoldoutChecks: []string{"links"}, OracleWorkflow: "dead-links.yaml"}}
	rc.Merge = config.Merge{RequiredChecks: []string{"lint"}, VerifyChecks: []string{"lint"}, LeakScanCheck: "lint",
		PolicyBotLogin: "policy-bot[bot]", MergerLogin: "ogenki-agent-merger[bot]", MaxPerDay: 2}
	rc.MergeDefaulted = []string{"maxPerDay"}
	cfg.Factory = "aws-0"
	cfg.Generations = config.Generations{Repos: map[string]config.RepoGenerations{"smana/cloud-native-ref": {Repository: 7, RepositoryName: "cloud-native-ref",
		Classes: map[string]config.ClassGeneration{"docs-links": {Policy: 1, PolicyName: "docs-links"}, "revert": {Policy: 2, PolicyName: "revert"}}}}}
	cfg.Policies = map[string]config.ServedPolicy{
		"docs-links": {Spec: config.PolicySpec{}, Generation: 1},
		"revert":     {Spec: config.PolicySpec{}, Generation: 2},
		"dead-links": {Spec: config.PolicySpec{MergeClass: config.MergeClass{Description: "Retargets dead links."}}, Generation: 4},
	}
	return cfg
}

// B16: a bound repository's report lists its bindings, their policies' generations and their
// status; its Repository manifest round-trips through the factory's decoder; no MergePolicy.
func TestReportOfABoundRepository(t *testing.T) {
	cfg := boundCfg()
	s := &Service{Cfg: cfg, Namespace: "factory", Now: time.Now,
		Sources: func(string) (Source, bool) { return &fakeSource{file: "factory: aws-0\n", found: true}, true },
		RepositoryStatus: func(_ context.Context, name string) (RepositoryStatusView, bool) {
			if name != "cloud-native-ref" {
				return RepositoryStatusView{}, false
			}
			return RepositoryStatusView{Namespace: "factory", Generation: 7, Status: factoryv1.RepositoryStatus{Classes: []factoryv1.BindingStatus{
				{Name: "docs-links", Mode: "shadow", PolicyGeneration: 1, Accepted: true},
				{Name: "revert", Mode: "shadow", PolicyGeneration: 2, Accepted: true},
				{Name: "dead-links", Mode: "shadow", Reason: "MissingParameter"}}}}, true
		}}
	r, err := s.Report(t.Context(), "Smana/cloud-native-ref")
	if err != nil {
		t.Fatal(err)
	}
	if r.RepositoryObject != "cloud-native-ref" || r.RepositoryManifestPath != "repository-cloud-native-ref.yaml" ||
		r.RepositoryStatus == nil || r.RepositoryStatus.Generation != 7 {
		t.Fatalf("%+v", r)
	}
	var got []string
	for _, b := range r.Bindings {
		got = append(got, fmt.Sprintf("%s:%s:%d:%v:%s:%d", b.Name, b.Mode, b.PolicyGeneration, b.Accepted, b.Reason, len(b.Parameters.HoldoutChecks)))
	}
	if strings.Join(got, " ") != "docs-links:shadow:1:true::1 revert:shadow:2:true::1 dead-links:shadow:0:false:MissingParameter:1" {
		t.Fatalf("bindings %v", got)
	}
	objs, err := resources.Decode([]byte(r.RepositoryManifest))
	if err != nil || len(objs) != 1 || objs[0].Kind != resources.KindRepository || objs[0].Name != "cloud-native-ref" || objs[0].Namespace != "factory" {
		t.Fatalf("%v %+v\n%s", err, objs, r.RepositoryManifest)
	}
	merge, _ := objs[0].Spec["merge"].(map[string]any)
	if _, defaulted := merge["maxPerDay"]; defaulted || merge["mergerLogin"] != "ogenki-agent-merger[bot]" {
		t.Fatalf("the manifest's merge is the Repository's own, the defaults left out: %v", merge)
	}
	// Review of #546: a zero value is left out, so a default added later applies; one that
	// overrides a default is kept.
	if _, zero := merge["fixRuns"]; zero {
		t.Fatalf("fixRuns 0, which no default sets, is written: %v", merge)
	}
	cfg.MergeDefaults = &config.Merge{FixRuns: 2}
	r, err = s.Report(t.Context(), "Smana/cloud-native-ref")
	if err != nil {
		t.Fatal(err)
	}
	objs, err = resources.Decode([]byte(r.RepositoryManifest))
	if merge, _ := objs[0].Spec["merge"].(map[string]any); err != nil || merge["fixRuns"] != float64(0) {
		t.Fatalf("fixRuns 0 overriding the default 2 must be written: %v %v", merge, err)
	}
	if bs, _ := objs[0].Spec["mergePolicies"].([]any); len(bs) != 3 || objs[0].Spec["factoryRef"] != "aws-0" {
		t.Fatalf("spec %v", objs[0].Spec)
	}
}

// B16: the class policies, each with its manifest and its stored status (the consumers).
func TestPolicies(t *testing.T) {
	cfg := boundCfg()
	s := &Service{Cfg: cfg, Namespace: "factory", Now: time.Now,
		PolicyStatus: func(_ context.Context, name string) (PolicyStatus, bool) {
			if name != "dead-links" {
				return PolicyStatus{}, false
			}
			return PolicyStatus{Namespace: "factory", Generation: 4, Status: factoryv1.MergePolicyStatus{ConsumerCount: 2,
				Consumers: []factoryv1.ConsumerStatus{{Repository: "ai-native-ref"}, {Repository: "cloud-native-ref"}}}}, true
		}}
	all := s.Policies(t.Context())
	if len(all) != 3 || all[0].Name != "dead-links" || all[1].Name != "docs-links" {
		t.Fatalf("%+v", all)
	}
	p, err := s.Policy(t.Context(), "dead-links")
	if err != nil || p.Generation != 4 || p.ManifestPath != "mergepolicy-dead-links.yaml" || len(p.Status.Consumers) != 2 || p.Spec.Description != "Retargets dead links." {
		t.Fatalf("%+v %v", p, err)
	}
	objs, err := resources.Decode([]byte(p.Manifest))
	if err != nil || len(objs) != 1 || objs[0].Kind != resources.KindMergePolicy || objs[0].Spec["repositoryRef"] != nil || objs[0].Spec["description"] != "Retargets dead links." {
		t.Fatalf("%v %+v\n%s", err, objs, p.Manifest)
	}
	if p.Meaning.Signal != "none" || !strings.HasPrefix(p.Meaning.Text, "**Would merge without you when**") {
		t.Fatalf("the policy read alone carries its sentence: %+v", p.Meaning)
	}
	if _, err := s.Policy(t.Context(), "nope"); !errors.Is(err, ErrUnknownPolicy) {
		t.Fatalf("an unknown policy: %v", err)
	}
}

// B5 (review of #546): under central authority a bound repository's classes are its Repository's
// bindings, with the served mode, whatever its file says; a shadow one is promoted by editing the
// binding's mode in repository-<name>.yaml, the file or no file.
func TestACentralBindingIsPromotedInTheRepositoryManifest(t *testing.T) {
	for name, file := range map[string]string{"a file in the binding shape": boundFile, "a fence alone": "factory: aws-0\n"} {
		t.Run(name, func(t *testing.T) {
			cfg := boundCfg()
			s := &Service{Cfg: cfg, Namespace: "factory", Now: time.Now,
				Sources: func(string) (Source, bool) { return &fakeSource{file: file, found: true}, true }}
			r, err := s.Report(t.Context(), "Smana/cloud-native-ref")
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, c := range r.Classes {
				got = append(got, c.Class+":"+c.Source+":"+c.Mode)
			}
			if strings.Join(got, " ") != "dead-links:central:shadow docs-links:central:shadow revert:central:shadow" {
				t.Fatalf("classes %v", got)
			}
			c := r.Classes[1]
			if c.Proposal == nil || c.Proposal.Path != "repository-cloud-native-ref.yaml" || c.Proposal.Line == 0 {
				t.Fatalf("docs-links: %+v %+v", c.Proposal, c)
			}
			objs, err := resources.Decode([]byte(c.Proposal.File))
			if err != nil || len(objs) != 1 {
				t.Fatalf("%v\n%s", err, c.Proposal.File)
			}
			modes := map[string]any{}
			for _, b := range objs[0].Spec["mergePolicies"].([]any) {
				m := b.(map[string]any)
				modes[m["name"].(string)] = m["mode"]
			}
			if modes["docs-links"] != "live" || modes["revert"] != "shadow" || modes["dead-links"] != "shadow" {
				t.Fatalf("one binding promoted: %v", modes)
			}
		})
	}
}

// MP15: a Repository under repository authority binds nothing itself (the file holds the bindings),
// yet it is served from its object: the report names the object, so the page shows the repository
// authority rather than "not migrated". A repository the config file serves names none.
func TestReportOfARepositoryAuthorityObject(t *testing.T) {
	cfg := serviceCfg()
	cfg.Factory = "aws-0"
	cfg.PolicyManagement.Stage = config.StageManage
	cfg.Repositories[0].ClassAuthority = config.ClassAuthorityRepository
	cfg.Generations = config.Generations{Repos: map[string]config.RepoGenerations{"smana/cloud-native-ref": {Repository: 3, RepositoryName: "cloud-native-ref"}}}
	s := &Service{Cfg: cfg, Namespace: "factory", Now: time.Now,
		Sources: func(string) (Source, bool) { return &fakeSource{file: policyFile, found: true}, true }}
	r, err := s.Report(t.Context(), "Smana/cloud-native-ref")
	if err != nil || r.RepositoryObject != "cloud-native-ref" || r.RepositoryManifestPath != "repository-cloud-native-ref.yaml" || len(r.Bindings) != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	file := service(&fakeSource{file: "factory: aws-0\n", found: true}, time.Now)
	if r, err := file.Report(t.Context(), "Smana/cloud-native-ref"); err != nil || r.RepositoryObject != "" {
		t.Fatalf("a file-served repository names no object: %+v %v", r, err)
	}
}

// MR4: the clean decisions a class needs are its policy's evidence level.
func TestReportMinimumIsThePolicys(t *testing.T) {
	now := time.Date(2026, 11, 8, 0, 0, 0, 0, time.UTC)
	src := &fakeSource{merged: map[string][]PR{"author:app/ogenki-agents": cleanPRs(5)}}
	cfg := serviceCfg()
	cfg.Repositories[0].Classes["docs-links"] = config.Class{Shadow: true, Evidence: config.EvidenceLow}
	cfg.Repositories[0].Classes["docs"] = config.Class{Shadow: true, AllowedFiles: []string{`^.+\.md$`}}
	s := service(src, func() time.Time { return now })
	s.Cfg = cfg
	if err := s.Refresh(t.Context(), "Smana/cloud-native-ref"); err != nil {
		t.Fatal(err)
	}
	r, err := s.Report(t.Context(), "Smana/cloud-native-ref")
	if err != nil {
		t.Fatal(err)
	}
	if r.Minimum != config.DefaultMinPromotionEvidence {
		t.Fatalf("report minimum %d", r.Minimum)
	}
	got := map[string]int{}
	for _, c := range r.Classes {
		if c.Evidence == nil {
			t.Fatalf("%s: no evidence", c.Class)
		}
		got[c.Class] = c.Evidence.Minimum
	}
	if got["docs-links"] != 5 || got["docs"] != 20 {
		t.Fatalf("minimums %v", got)
	}
}

type panicOnceSource struct {
	*fakeSource
	panicked bool
}

func (p *panicOnceSource) RevertRecords(ctx context.Context) ([]Revert, error) {
	if !p.panicked {
		p.panicked = true
		panic("boom")
	}
	return p.fakeSource.RevertRecords(ctx)
}

// REL-M14: a panic inside collectAll must still release e.done so the repository is not wedged.
func TestRefreshPanicReleasesInFlightClaim(t *testing.T) {
	src := &panicOnceSource{fakeSource: &fakeSource{file: policyFile, found: true}}
	s := service(src, time.Now)

	func() {
		defer func() {
			if r := recover(); r == nil {
				t.Fatal("expected panic from source")
			}
		}()
		_ = s.Refresh(t.Context(), "Smana/cloud-native-ref")
	}()

	// A subsequent Refresh must succeed instead of returning ErrInFlight forever.
	if err := s.Refresh(t.Context(), "Smana/cloud-native-ref"); err != nil {
		t.Fatalf("subsequent Refresh failed after panic: %v", err)
	}
}

// The follow-ups of a policy's merges are read six merges to a search, the youngest included: a
// merged follow-up is a wrong call from the moment it merged.
func TestCollectBatchesFollowUpSearches(t *testing.T) {
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	var merges []PR
	for i := 1; i <= 13; i++ {
		merges = append(merges, PR{Number: i, MergedAt: now.Add(-2 * time.Hour), Labels: []Label{{Name: "factory/auto-merged:docs-links"}}})
	}
	src := &batchFollowUpSource{
		fakeSource: &fakeSource{file: "factory: aws-0\n", found: true, merged: map[string][]PR{`label:"factory/auto-merged:docs-links"`: merges}},
		followUp:   PR{Number: 40, MergedAt: now.Add(-time.Hour), Labels: []Label{{Name: "factory/follow-up-of:#9"}}},
	}
	s := service(src, func() time.Time { return now })
	if err := s.Refresh(t.Context(), "Smana/cloud-native-ref"); err != nil {
		t.Fatal(err)
	}
	_, m, _ := s.evidenceSnapshot("Smana/cloud-native-ref")
	if e := m["docs-links"]; e.Wrong == nil || *e.Wrong != (WrongCall{PullRequest: 9, Kind: WrongFollowUp, At: now.Add(-time.Hour)}) || e.Bad != 1 {
		t.Fatalf("%+v", e)
	}
	if src.searches != 3 {
		t.Fatalf("%d searches for 13 merges, want 3", src.searches)
	}
}

// One failed search of several fails the read: counted without it, a class would look better than it is.
func TestOneFailedSearchFailsTheRead(t *testing.T) {
	for _, failing := range []string{"factory/merged:", "factory/auto-merged:", "author:"} {
		src := &failingSearch{fakeSource: &fakeSource{file: policyFile, found: true, merged: map[string][]PR{"author:app/ogenki-agents": cleanPRs(4)}}, on: failing}
		s := service(src, func() time.Time { return time.Date(2026, 11, 8, 0, 0, 0, 0, time.UTC) })
		if err := s.Refresh(t.Context(), "Smana/cloud-native-ref"); err == nil {
			t.Errorf("the search on %s failed, and the read did not", failing)
		}
	}
}

type failingSearch struct {
	*fakeSource
	on string
}

func (f *failingSearch) MergedRecords(ctx context.Context, filter string) ([]PR, error) {
	if strings.Contains(filter, f.on) {
		return nil, errors.New("HTTP 502: Bad Gateway")
	}
	return f.fakeSource.MergedRecords(ctx, filter)
}

type batchFollowUpSource struct {
	*fakeSource
	followUp PR
	searches int
}

func (b *batchFollowUpSource) MergedRecords(ctx context.Context, filter string) ([]PR, error) {
	if !strings.Contains(filter, "factory/follow-up-of:") {
		return b.fakeSource.MergedRecords(ctx, filter)
	}
	b.searches++
	if strings.Contains(filter, `"`+b.followUp.Labels[0].Name+`"`) {
		p := b.followUp
		p.LabelEvents = byMerger(p.Labels, p.LabelEvents)
		return []PR{p}, nil
	}
	return nil, nil
}

// A request for changes on a pull request still open restarts the count of every policy that
// would have merged it, read by one search per author.
func TestAnOpenPullRequestsRequestForChangesCounts(t *testing.T) {
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	agreed := cleanPRs(3)
	open := cleanPRs(4)[3]
	open.State, open.MergedBy = "OPEN", nil
	open.Requests = []Request{{Login: "Smana", Commit: open.HeadRefOid, SubmittedAt: now.Add(-time.Hour)}}
	for i := range agreed {
		agreed[i].MergedAt = now.Add(-24 * time.Hour)
	}
	src := &fakeSource{file: "factory: aws-0\n", found: true, merged: map[string][]PR{"author:app/ogenki-agents": agreed},
		unmerged: map[string][]PR{"author:app/ogenki-agents": {open}}}
	s := service(src, func() time.Time { return now })
	if err := s.Refresh(t.Context(), "Smana/cloud-native-ref"); err != nil {
		t.Fatal(err)
	}
	_, m, _ := s.evidenceSnapshot("Smana/cloud-native-ref")
	if e := m["docs-links"]; e.Clean != 0 || e.Shadow.MergedUnchanged != 3 || e.Wrong == nil || e.Wrong.PullRequest != open.Number {
		t.Fatalf("%+v", e)
	}
	if want := "author:app/ogenki-agents updated:>=2026-05-24 commenter:app/ogenki-agent-factory"; !slices.Contains(src.filters, want) {
		t.Fatalf("no search %q in %q", want, src.filters)
	}
}

// Only a maintainer who can write, or the merger, adds, removes or excuses a wrong call, whatever anyone
// else with write access does to the pull requests: the evidence reads them on the breaker's terms.
func TestOnlyATrustedActorChangesAWrongCall(t *testing.T) {
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	merged, later := now.Add(-time.Hour), now.Add(-time.Minute)
	const reverts, merger = "Reverts Smana/cloud-native-ref#101", "ogenki-agent-merger[bot]"
	drilled := []Label{{Name: labelDrill}}
	for name, tc := range map[string]struct {
		change  func(by string, r *Revert, last *PR, bodies map[int][]BodyVersion)
		trusted int // agreed decisions once a trusted actor did it
		others  int
		unread  bool // when anyone else did it
	}{
		"a drill label": {func(by string, r *Revert, _ *PR, _ map[int][]BodyVersion) {
			r.Body, r.Labels, r.LabelEvents = reverts, drilled, []LabelEvent{{Actor: by, Label: labelDrill, At: later}}
		}, 3, 0, false},
		"a revert-of label": {func(by string, r *Revert, _ *PR, _ map[int][]BodyVersion) {
			l := labelRevertOf + "101"
			r.Labels, r.LabelEvents = []Label{{Name: l}}, []LabelEvent{{Actor: by, Label: l, At: later}}
		}, 0, 3, false},
		"an emptied text": {func(by string, r *Revert, _ *PR, bodies map[int][]BodyVersion) {
			r.EditedAt, r.Editor = later, by
			bodies[9] = []BodyVersion{{At: later, Editor: by}, {At: merged.Add(-time.Hour), Editor: "someone", Text: reverts}}
		}, 3, 0, false},
		"an emptied text whose history is gone": {func(by string, r *Revert, _ *PR, _ map[int][]BodyVersion) {
			r.EditedAt, r.Editor = later, by
		}, 3, 3, true},
		"a dismissed request for changes": {func(by string, _ *Revert, last *PR, _ map[int][]BodyVersion) {
			last.Requests = []Request{{Login: "Smana", Commit: last.HeadRefOid, SubmittedAt: later, Dismissed: true, DismissedBy: by}}
		}, 3, 0, false},
	} {
		for actor, who := range map[string]struct {
			login   string
			writes  bool
			trusted bool
		}{"a maintainer": {"Smana", true, true}, "the merger": {merger, false, true}, "someone with write access who is not listed": {"someone", true, false},
			"a listed maintainer who no longer has write access": {"Smana", false, false}} {
			t.Run(name+" by "+actor, func(t *testing.T) {
				agreed := cleanPRs(3)
				for i := range agreed {
					agreed[i].MergedAt = now.Add(-24 * time.Hour)
				}
				r := Revert{Number: 9, State: "MERGED", MergedAt: merged}
				src := &fakeSource{file: "factory: aws-0\n", found: true, bodies: map[int][]BodyVersion{}}
				tc.change(who.login, &r, &agreed[2], src.bodies)
				src.merged, src.reverts = map[string][]PR{"author:app/ogenki-agents": agreed}, []Revert{r}
				s := service(src, func() time.Time { return now })
				s.CanWrite = func(context.Context, string, string) (bool, error) { return who.writes, nil }
				if err := s.Refresh(t.Context(), "Smana/cloud-native-ref"); err != nil {
					t.Fatal(err)
				}
				_, m, _ := s.evidenceSnapshot("Smana/cloud-native-ref")
				e, want, unread := m["docs-links"], tc.trusted, []int(nil)
				if !who.trusted {
					want = tc.others
					if tc.unread {
						unread = []int{9}
					}
				}
				if e.Clean != want || !slices.Equal(e.Unread, unread) || slices.Contains(e.Blockers, BlockUnread) != (unread != nil) {
					t.Fatalf("%d agreed, unread %v, blockers %v: want %d, %v", e.Clean, e.Unread, e.Blockers, want, unread)
				}
			})
		}
	}
}

// A search by label finds no pull request whose label somebody removed. The factory's own comment names
// the follow-up, and the merge is still its author's: an outsider's removal hides neither.
func TestARemovedLabelHidesNoFollowUp(t *testing.T) {
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	const auto, follow, merger = "factory/auto-merged:docs-links", "factory/follow-up-of:#100", "ogenki-agent-merger[bot]"
	for by, wrong := range map[string]bool{"someone": true, "Smana": false, merger: false} {
		for _, removed := range []string{follow, auto} {
			t.Run(removed+" removed by "+by, func(t *testing.T) {
				history := func(label string) []LabelEvent {
					evs := []LabelEvent{{Actor: merger, Label: label, At: now.Add(-3 * time.Hour)}}
					if label == removed {
						evs = append(evs, LabelEvent{Actor: by, Label: label, At: now.Add(-time.Hour), Removed: true})
					}
					return evs
				}
				p := cleanPRs(1)[0]
				p.MergedAt, p.MergedBy, p.LabelEvents = now.Add(-24*time.Hour), &Actor{Login: merger}, history(auto)
				p.Comments = append(p.Comments, Comment{Author: Actor{Login: "ogenki-agent-factory[bot]"}, Body: "<!-- agent-factory scope=x event=follow-up-40 -->"})
				later := PR{Number: 40, State: "MERGED", MergedAt: now.Add(-2 * time.Hour), LabelEvents: history(follow)}
				src := &fakeSource{file: "factory: aws-0\n", found: true, merged: map[string][]PR{}, records: map[int]PR{40: later}}
				if removed == follow {
					p.Labels = []Label{{Name: auto}}
					src.merged[`label:"`+auto+`"`] = []PR{p}
				} else {
					later.Labels = []Label{{Name: follow}}
					src.records[40] = later
				}
				src.merged["author:app/ogenki-agents"] = []PR{p}
				s := service(src, func() time.Time { return now })
				if err := s.Refresh(t.Context(), "Smana/cloud-native-ref"); err != nil {
					t.Fatal(err)
				}
				_, m, _ := s.evidenceSnapshot("Smana/cloud-native-ref")
				if e := m["docs-links"]; (e.Wrong != nil) != wrong || (wrong && e.Wrong.Kind != WrongFollowUp) {
					t.Fatalf("wrong call %+v, want one: %v", e.Wrong, wrong)
				}
			})
		}
	}
}

// A removal buried under more label changes than are read is unread: the count names the pull request and
// waits. It matters only to a policy that merged alone, whose wrong call it may hide.
func TestABuriedRemovalBlocksThePromotion(t *testing.T) {
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	const auto, merged, follow = "factory/auto-merged:docs-links", "factory/merged:docs-links", "factory/follow-up-of:#"
	for name, tc := range map[string]struct {
		label, state string // of the merge, and of its follow-up #40
		held         string // a label #40 still has
		whole        bool   // every label change of #40 was read
		cut          bool   // the merge's own were not, and its author is not the policy's any more
		comments     bool   // its comments were not all read, and none read is a decision
		want         []int
	}{
		"its follow-up's":                           {label: auto, state: "MERGED", want: []int{40}},
		"of one that also follows another merge":    {label: auto, state: "MERGED", held: follow + "101", want: []int{40}},
		"all read":                                  {label: auto, state: "MERGED", whole: true},
		"the label is still there":                  {label: auto, state: "MERGED", held: follow + "100"},
		"a follow-up nobody merged":                 {label: auto, state: "OPEN"},
		"a person's merge, which it makes no wrong": {label: merged, state: "MERGED"},
		"its own, by an author no longer adopted":   {label: auto, state: "OPEN", cut: true, want: []int{100}},
		"more comments than are read":               {label: auto, state: "OPEN", comments: true, want: []int{100}},
		"the same, on a merge it may have judged":   {label: merged, state: "OPEN", comments: true, want: []int{100}},
		"the same, by an author no longer adopted":  {label: auto, state: "OPEN", comments: true, cut: true, want: []int{100}},
	} {
		t.Run(name, func(t *testing.T) {
			ps := cleanPRs(2)
			for i := range ps {
				ps[i].MergedAt, ps[i].Labels = now.Add(-24*time.Hour), []Label{{Name: tc.label}}
				ps[i].LabelEvents = []LabelEvent{{Actor: "ogenki-agent-merger[bot]", Label: tc.label, At: now.Add(-24 * time.Hour)}}
			}
			ps[0].EventsCut, ps[0].CommentsCut = tc.cut && !tc.comments, tc.comments
			ps[0].Comments = append(ps[0].Comments, Comment{Author: Actor{Login: "ogenki-agent-factory[bot]"}, Body: "<!-- agent-factory scope=x event=follow-up-40 -->"})
			if tc.comments {
				ps[0].Comments = nil
			}
			later := PR{Number: 40, State: tc.state, EventsCut: !tc.whole}
			if tc.state == "MERGED" {
				later.MergedAt = now.Add(-2 * time.Hour)
			}
			src := &fakeSource{file: "factory: aws-0\n", found: true, merged: map[string][]PR{`label:"` + tc.label + `"`: ps}}
			if tc.held != "" {
				later.Labels = []Label{{Name: tc.held}}
				src.merged[followUpFilter([]int{100, 101})] = []PR{later}
			}
			src.records = map[int]PR{40: later}
			if !tc.cut {
				src.merged["author:app/ogenki-agents"] = ps
			}
			s := service(src, func() time.Time { return now })
			if err := s.Refresh(t.Context(), "Smana/cloud-native-ref"); err != nil {
				t.Fatal(err)
			}
			_, m, _ := s.evidenceSnapshot("Smana/cloud-native-ref")
			if e := m["docs-links"]; !slices.Equal(e.Unread, tc.want) || slices.Contains(e.Blockers, BlockUnread) != (tc.want != nil) {
				t.Fatalf("unread %v, blockers %v, want %v", e.Unread, e.Blockers, tc.want)
			}
		})
	}
}

// A permission that cannot be read excuses nothing: the read fails, and no evidence is served from it.
func TestAnUnreadPermissionExcusesNoWrongCall(t *testing.T) {
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	agreed := cleanPRs(1)
	agreed[0].Requests = []Request{{Login: "Smana", Commit: agreed[0].HeadRefOid, Dismissed: true, DismissedBy: "Smana"}}
	drill := Revert{Number: 9, State: "MERGED", Body: "Reverts Smana/cloud-native-ref#100", MergedAt: now.Add(-time.Hour),
		Labels: []Label{{Name: labelDrill}}, LabelEvents: []LabelEvent{{Actor: "Smana", Label: labelDrill}}}
	edited := Revert{Number: 9, State: "MERGED", MergedAt: now.Add(-time.Hour), EditedAt: now, Editor: "Smana"}
	for name, src := range map[string]*fakeSource{
		"a drill label":       {reverts: []Revert{drill}},
		"an edited text":      {reverts: []Revert{edited}},
		"a dismissed request": {merged: map[string][]PR{"author:app/ogenki-agents": agreed}},
	} {
		t.Run(name, func(t *testing.T) {
			src.file, src.found = "factory: aws-0\n", true
			s := service(src, func() time.Time { return now })
			unread := errors.New("github: 502")
			s.CanWrite = func(context.Context, string, string) (bool, error) { return false, unread }
			if err := s.Refresh(t.Context(), "Smana/cloud-native-ref"); !errors.Is(err, unread) {
				t.Fatalf("%v, want the permission's error", err)
			}
			if _, m, _ := s.evidenceSnapshot("Smana/cloud-native-ref"); len(m) != 0 {
				t.Fatalf("served %+v", m)
			}
		})
	}
}

// datedSource holds merged records by merge day and refuses, as the forge does, any search whose
// range holds more than bound of them.
type datedSource struct {
	fakeSource
	byDay   map[string]int // records merged each day, YYYY-MM-DD
	bound   int
	queries []string
}

func (d *datedSource) MergedRecords(_ context.Context, filter string) ([]PR, error) {
	d.queries = append(d.queries, filter)
	var rng string
	for _, f := range strings.Fields(filter) {
		if r, ok := strings.CutPrefix(f, "merged:"); ok {
			rng = r
		}
	}
	from, to, _ := strings.Cut(strings.TrimPrefix(rng, ">="), "..")
	var out []PR
	for day, n := range d.byDay {
		if day < from || (to != "" && day > to) {
			continue
		}
		at, _ := time.Parse(time.DateOnly, day)
		for i := range n {
			out = append(out, PR{Number: int(at.Unix()/86400)*1000 + i, MergedAt: at})
		}
	}
	if len(out) > d.bound {
		return nil, fmt.Errorf("evidence: x: %w", ErrTruncated)
	}
	return out, nil
}

// A busy author's 180 days past the forge's bound (cloud-native-ref: 502 Renovate merges) is read
// whole, as disjoint day ranges: every record once, none dropped. One day past the bound is refused.
func TestASearchPastTheBoundIsReadByDayRanges(t *testing.T) {
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	since := now.Add(-Lookback)
	d := &datedSource{byDay: map[string]int{}, bound: 500}
	want := 0
	for day := since.Truncate(24 * time.Hour); !day.After(now); day = day.AddDate(0, 0, 1) {
		d.byDay[day.Format(time.DateOnly)] = 3 // 543 records over 181 days
		want += 3
	}
	d.byDay["2026-01-01"] = 7 // before since: never read
	prs, err := recordsSince(t.Context(), d.MergedRecords, func(m string) string { return "author:app/renovate merged:" + m }, since, now)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[int]bool{}
	for _, p := range prs {
		if seen[p.Number] {
			t.Fatalf("#%d read twice", p.Number)
		}
		seen[p.Number] = true
	}
	if len(prs) != want || d.queries[0] != "author:app/renovate merged:>=2026-05-29" {
		t.Fatalf("read %d of %d records; queries %q", len(prs), want, d.queries)
	}

	d = &datedSource{byDay: map[string]int{"2026-11-20": 501}, bound: 500}
	if _, err := recordsSince(t.Context(), d.MergedRecords, func(m string) string { return "author:app/renovate merged:" + m }, since, now); !errors.Is(err, ErrTruncated) {
		t.Fatalf("one day past the bound: %v", err)
	}
}

type blockingHeadSource struct {
	*fakeSource
	started   chan struct{}
	release   chan struct{}
	fenceHits atomic.Int32
	branchHit atomic.Int32
}

func (b *blockingHeadSource) FenceFile(context.Context) (string, []byte, bool, error) {
	if b.fenceHits.Add(1) == 1 {
		close(b.started)
	}
	<-b.release
	return cmp.Or(b.filePath, repopath.OldFile), []byte(b.file), b.found, b.fileErr
}

func (b *blockingHeadSource) DefaultBranch(context.Context) (string, error) {
	b.branchHit.Add(1)
	<-b.release
	return "main", nil
}

func TestReportSingleflightsHeadRefresh(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	src := &blockingHeadSource{
		fakeSource: &fakeSource{file: "factory: gcp-0\n", found: true},
		started:    make(chan struct{}),
		release:    make(chan struct{}),
	}
	s := service(src, func() time.Time { return now })
	// Mark evidence fresh so Report doesn't also launch background collectAll (which calls readHead).
	s.mu.Lock()
	s.entry("Smana/cloud-native-ref").at = now
	s.mu.Unlock()

	const n = 6
	var wg sync.WaitGroup
	wg.Add(n)
	for range n {
		go func() {
			defer wg.Done()
			rep, err := s.Report(t.Context(), "Smana/cloud-native-ref")
			if err != nil || rep.DefaultBranch != "main" {
				t.Errorf("Report = %+v, %v", rep, err)
			}
		}()
	}
	<-src.started
	time.Sleep(15 * time.Millisecond)
	close(src.release)
	wg.Wait()
	if got := src.fenceHits.Load(); got != 1 {
		t.Fatalf("FenceFile called %d times across %d concurrent Reports, want 1", got, n)
	}
	if got := src.branchHit.Load(); got != 1 {
		t.Fatalf("DefaultBranch called %d times across %d concurrent Reports, want 1", got, n)
	}
}

// ReadSince asks for evidence computed at or after since, for the promotion recognizer: it starts
// one read in the background when the last good read began before since, and none while a read
// runs, while the last good read is recent enough, or while a failure's backoff holds.
func TestReadSince(t *testing.T) {
	const repo = "Smana/cloud-native-ref"
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	advance := func(d time.Duration) { mu.Lock(); now = now.Add(d); mu.Unlock() }
	src := &fakeSource{file: policyFile, found: true, merged: map[string][]PR{"author:app/ogenki-agents": cleanPRs(2)}}
	s := service(src, clock)
	if err := s.Refresh(t.Context(), repo); err != nil {
		t.Fatal(err)
	}
	read := clock()
	if s.ReadSince(t.Context(), repo, read) || s.ReadSince(t.Context(), repo, read.Add(-time.Minute)) {
		t.Fatal("started a read while the last one is recent enough")
	}
	advance(time.Minute) // well within TTL: the scheduled read would not run yet
	if s.ReadSince(t.Context(), repo, clock().Add(time.Second)) {
		t.Fatal("started a read that cannot satisfy a since still ahead of now")
	}
	since := read.Add(30 * time.Second)
	src.mu.Lock()
	src.gate = make(chan struct{})
	src.mu.Unlock()
	if !s.ReadSince(t.Context(), repo, since) {
		t.Fatal("no read started for evidence older than since")
	}
	if s.ReadSince(t.Context(), repo, since) {
		t.Fatal("a second read started while one runs")
	}
	close(src.gate)
	s.wait(t, repo)
	r, err := s.Report(t.Context(), repo)
	if err != nil || r.EvidenceAt == nil || r.EvidenceAt.Before(since) {
		t.Fatalf("%+v %v", r.EvidenceAt, err)
	}
	src.mu.Lock()
	src.gate, src.err = nil, errors.New("github: 502")
	src.mu.Unlock()
	advance(time.Minute)
	if !s.ReadSince(t.Context(), repo, clock()) {
		t.Fatal("no read started")
	}
	s.wait(t, repo)
	if s.ReadSince(t.Context(), repo, clock()) {
		t.Fatal("a read started inside a failure's backoff")
	}
	if s.ReadSince(t.Context(), "Acme/unknown", clock()) {
		t.Fatal("a read started for a repository the config does not list")
	}
}

// A report names the file its evidence was read against, not the head read again since: a
// promotion decided on a newer file than the evidence's waits for the next read (RP5).
func TestReportNamesTheFileItsEvidenceRead(t *testing.T) {
	hash := func(b string) string {
		sum := sha256.Sum256([]byte(b))
		return hex.EncodeToString(sum[:])
	}
	now := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
	src := &fakeSource{file: policyFile, found: true}
	s := service(src, func() time.Time { return now })
	if r, err := s.Report(t.Context(), "Smana/cloud-native-ref"); err != nil || r.EvidenceFileHash != "" {
		t.Fatalf("before any read: %q %v", r.EvidenceFileHash, err)
	}
	s.wait(t, "Smana/cloud-native-ref")
	if err := s.Refresh(t.Context(), "Smana/cloud-native-ref"); err != nil {
		t.Fatal(err)
	}
	edited := policyFile + "# edited\n"
	src.mu.Lock()
	src.file = edited
	src.mu.Unlock()
	now = now.Add(TTL)
	r, err := s.Report(t.Context(), "Smana/cloud-native-ref") // the head is read again, the evidence is not yet
	if err != nil || r.File != edited || r.EvidenceFileHash != hash(policyFile) {
		t.Fatalf("file %q evidence file %q %v", r.File, r.EvidenceFileHash, err)
	}
	s.wait(t, "Smana/cloud-native-ref")
	if r, _ := s.Report(t.Context(), "Smana/cloud-native-ref"); r.EvidenceFileHash != hash(edited) {
		t.Fatalf("after the read: %q", r.EvidenceFileHash)
	}
}

// OnRead hears of each good read, by the configured name, once the read released its claim: the
// promotion recognizer decides a merge waiting on it without a full pass. A failed read says nothing.
func TestOnReadHearsGoodReadsOnly(t *testing.T) {
	const repo = "Smana/cloud-native-ref"
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	src := &fakeSource{file: policyFile, found: true, merged: map[string][]PR{"author:app/ogenki-agents": cleanPRs(2)}}
	s := service(src, func() time.Time { return now })
	var mu sync.Mutex
	var heard []string
	s.OnRead = func(repository string) {
		// Called with no lock held: a read of the service from the hook must not deadlock.
		if !s.due(repository) && s.ReadSince(t.Context(), repository, now) {
			t.Error("a read started from the hook while the last one is recent enough")
		}
		mu.Lock()
		heard = append(heard, repository)
		mu.Unlock()
	}
	if err := s.Refresh(t.Context(), "smana/CLOUD-native-ref"); err != nil {
		t.Fatal(err)
	}
	src.mu.Lock()
	src.err = errors.New("github: 502")
	src.mu.Unlock()
	if err := s.Refresh(t.Context(), repo); err == nil {
		t.Fatal("a failed read reported no error")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(heard) != 1 || heard[0] != repo {
		t.Fatalf("heard %v, want one good read of %s", heard, repo)
	}
}

// The versions a Repository's status keeps count the decisions made under them after a restart: an
// edited description hides none, a loosened policy starts again, an unknown version is said. An
// entry whose class is not the one its hash names is no version: it could earn credit for a policy
// looser than the one the decisions were made under.
func TestEvidenceSurvivesARestartUnderAKnownVersion(t *testing.T) {
	old := config.Class{Shadow: true, MaxModifiedLines: 40}
	hash := config.ShortHash(config.ResolvedHash(old))
	kept := []factoryv1.PolicyVersion{{Hash: hash, Class: mergepolicy.ClassJSON(config.Class{MaxModifiedLines: 40})}}
	described, tighter, looser, live := old, old, old, old
	described.Description, tighter.MaxModifiedLines, looser.MaxModifiedLines = "a better sentence", 10, 41
	live.Live, live.Shadow, live.Description = true, false, "live now"
	entry := func(hash, class string) []factoryv1.PolicyVersion {
		return []factoryv1.PolicyVersion{{Hash: hash, Class: class}}
	}
	// A version of an earlier release, with a limit this one no longer reads.
	const removed = `{"maxModifiedLines":40,"removedLimit":true}`
	sum := sha256.Sum256([]byte("[" + removed + "]"))
	removedHash := config.ShortHash(hex.EncodeToString(sum[:]))
	for name, tc := range map[string]struct {
		now             config.Class
		made            string // the hash the decisions carry
		versions        []factoryv1.PolicyVersion
		agreed, unknown int
	}{
		"its description edited":       {described, hash, kept, 20, 0},
		"tightened":                    {tighter, hash, kept, 20, 0},
		"loosened":                     {looser, hash, kept, 0, 0},
		"promoted, then edited":        {live, hash, kept, 20, 0},
		"a version nobody kept":        {described, hash, nil, 0, 20},
		"a version that is not read":   {described, hash, entry(hash, "{"), 0, 20},
		"another class under its hash": {looser, hash, entry(hash, `{"maxModifiedLines":500}`), 0, 20},
		"no limits under its hash":     {looser, hash, entry(hash, "{}"), 0, 20},
		"null under its hash":          {looser, hash, entry(hash, "null"), 0, 20},
		"no hash":                      {looser, "", entry("", "{}"), 0, 20},
		"a limit since removed":        {described, removedHash, entry(removedHash, removed), 0, 20},
	} {
		t.Run(name, func(t *testing.T) {
			var prs []PR
			for i := range 20 {
				p := decisionPR(i+1, "Smana", "ogenki-agent-factory[bot]", tc.made, "shadow_would_arm", "")
				p.MergedAt = time.Now().Add(-24 * time.Hour)
				prs = append(prs, p)
			}
			cfg := serviceCfg()
			cfg.Repositories[0].Classes = map[string]config.Class{"docs": tc.now}
			s := service(&fakeSource{file: "factory: aws-0\n", found: true, merged: map[string][]PR{"author:app/ogenki-agents": prs}}, time.Now)
			s.Cfg = cfg
			s.RepositoryStatus = func(_ context.Context, name string) (RepositoryStatusView, bool) {
				return RepositoryStatusView{Status: factoryv1.RepositoryStatus{Classes: []factoryv1.BindingStatus{{Name: "docs", Versions: tc.versions}}}}, name == "cloud-native-ref"
			}
			if err := s.Refresh(t.Context(), "Smana/cloud-native-ref"); err != nil {
				t.Fatal(err)
			}
			_, m, _ := s.evidenceSnapshot("Smana/cloud-native-ref")
			if e := m["docs"]; e.Clean != tc.agreed || e.Shadow.UnknownVersion != tc.unknown {
				t.Fatalf("%d agreed, %d under an unknown version", e.Clean, e.Shadow.UnknownVersion)
			}
		})
	}
}

// The entries a policy's status row cannot prove are said once per policy, without their content.
func TestVersionsLogsWhatItSkipsOncePerPolicy(t *testing.T) {
	good := mergepolicy.ClassJSON(config.Class{MaxModifiedLines: 40})
	hash := config.ShortHash(config.ResolvedHash(config.Class{MaxModifiedLines: 40}))
	bad := []factoryv1.PolicyVersion{{Hash: hash, Class: good}, {Hash: "abc", Class: `{"description":"private"}`}, {Hash: "def", Class: `{"maxModifiedLines":"private"}`}, {Class: "{}"}}
	var logs bytes.Buffer
	s := service(&fakeSource{}, time.Now)
	s.Log = slog.New(slog.NewTextHandler(&logs, nil))
	s.RepositoryStatus = func(context.Context, string) (RepositoryStatusView, bool) {
		return RepositoryStatusView{Status: factoryv1.RepositoryStatus{Classes: []factoryv1.BindingStatus{
			{Name: "docs", Versions: bad}, {Name: "deps", Versions: bad[1:]}, {Name: "links", Versions: bad[:1]}}}}, true
	}
	cfg := serviceCfg()
	got := s.versions(t.Context(), cfg, &cfg.Repositories[0])
	if len(got["docs"]) != 1 || got["docs"][hash].MaxModifiedLines != 40 || len(got["deps"]) != 0 || len(got["links"]) != 1 {
		t.Fatalf("kept %+v", got)
	}
	out := logs.String()
	if strings.Count(out, "\n") != 2 || strings.Count(out, "class=docs") != 1 || strings.Count(out, "class=deps") != 1 || strings.Contains(out, "private") {
		t.Fatalf("want one line for docs, one for deps, no content:\n%s", out)
	}
}

// A shadow binding the factory would refuse once live is not eligible: its report names the
// refusal, so the card, the CLI and the promotion say it before a pull request is merged.
func TestABindingRefusedLiveBlocksItsPromotion(t *testing.T) {
	for name, c := range map[string]struct {
		flux    string
		proof   *config.Proof
		refused bool
		file    bool // the binding is the repository's own file's, not its object's
	}{
		"Flux, no proof":                        {flux: "flux-system/flux-system", refused: true},
		"Flux, no proof, the repository's file": {flux: "flux-system/flux-system", refused: true, file: true},
		"Flux, a proof":                         {flux: "flux-system/flux-system", proof: &config.Proof{Kind: config.ProofRendered, Check: "p", Workflow: ".github/workflows/p.yaml", Allow: config.ProofAllowVersions}},
		"no Flux":                               {},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := boundCfg()
			rc := &cfg.Repositories[0]
			rc.Merge.FluxSource = c.flux
			rc.Bound = append(rc.Bound, "deps-patch")
			rc.Bindings = append(rc.Bindings, config.Binding{Name: "deps-patch", Mode: "shadow"})
			rc.Classes["deps-patch"] = config.Class{Shadow: true, Author: &config.Author{Adopt: &config.Adopt{Logins: []string{"renovate[bot]"}, Branches: []string{"^renovate/"}}},
				DiffShape: "semver-patch", ModifyOnly: true, AllowedFiles: []string{`^apps/.+\.yaml$`}, MaxPatchFiles: 3, Proof: c.proof}
			var h head
			if c.file {
				cfg.PolicyManagement.Stage = config.StageManage
				rc.ClassAuthority, rc.Bound, rc.Bindings = config.ClassAuthorityRepository, nil, nil
				h = head{found: true, body: []byte("factory: aws-0\nmergePolicies:\n  - {name: docs-links, mode: shadow}\n  - {name: deps-patch, mode: shadow}\n")}
			}
			s := &Service{Cfg: cfg, Namespace: "factory", Now: time.Now}
			read := Evidence{Clean: 20, Minimum: 20, Drill: DrillPassed, Eligible: true}
			r, err := s.build(t.Context(), cfg.Current(), &cfg.Current().Repositories[0], h, map[string]Evidence{"deps-patch": read, "docs-links": read}, time.Now(), "")
			if err != nil {
				t.Fatal(err)
			}
			for _, cr := range r.Classes {
				if cr.Evidence == nil {
					continue
				}
				e := *cr.Evidence
				if refused := c.refused && cr.Class == "deps-patch"; refused != slices.Contains(e.Blockers, BlockLiveRefused) || refused == e.Eligible || refused != strings.Contains(e.Refusal, "needs a rendered proof") {
					t.Fatalf("%s: %+v", cr.Class, e)
				}
				if cr.Proposal == nil {
					t.Fatalf("%s: setup: no proposal (%s)", cr.Class, cr.Unproposed)
				}
			}
		})
	}
}

// A policy whose name fits no merge label is refused before its promotion is proposed, from the
// Repository object or in the repository's own file.
func TestATooLongNameBlocksItsPromotion(t *testing.T) {
	long := strings.Repeat("a", 31)
	for name, bound := range map[string]bool{"bound": true, "in its own file": false} {
		t.Run(name, func(t *testing.T) {
			cfg := serviceCfg()
			h := head{path: ".github/maku.yaml", found: true, body: []byte("factory: aws-0\nmergePolicies:\n  - {name: " + long + ", mode: shadow}\n")}
			if bound {
				h = head{}
				b := boundCfg()
				cfg = b.Current()
				rc := &cfg.Repositories[0]
				rc.Bound = append(rc.Bound, long)
				rc.Bindings = append(rc.Bindings, config.Binding{Name: long, Mode: "shadow"})
			}
			rc := &cfg.Repositories[0]
			if !bound {
				cfg.PolicyManagement.Stage, rc.ClassAuthority = config.StageManage, config.ClassAuthorityRepository
			}
			rc.Classes[long] = config.Class{Shadow: true, AllowedFiles: []string{`^docs/.+\.md$`}}
			s := &Service{Namespace: "factory", Now: time.Now}
			read := Evidence{Clean: 20, Minimum: 20, Drill: DrillPassed, Eligible: true}
			r, err := s.build(t.Context(), cfg, rc, h, map[string]Evidence{long: read}, time.Now(), "")
			if err != nil {
				t.Fatal(err)
			}
			for _, cr := range r.Classes {
				if cr.Class != long {
					continue
				}
				if cr.Proposal == nil {
					t.Fatalf("setup: no proposal (%s)", cr.Unproposed)
				}
				if e := *cr.Evidence; e.Eligible || !slices.Contains(e.Blockers, BlockLiveRefused) || !strings.Contains(e.Refusal, "at most 30 characters") {
					t.Fatalf("%+v", e)
				}
				return
			}
			t.Fatal("no report")
		})
	}
}
