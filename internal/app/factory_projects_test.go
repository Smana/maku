// SPDX-License-Identifier: Apache-2.0

package app

import (
	"log/slog"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/catalogue"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/fence"
	"github.com/Smana/maku/internal/factory/forge"
)

// The project poller is the leader's, reads only the repositories this factory has a connection
// to, and with projects.label unset reads nothing at all.
func TestProjectPollerWiring(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	p := projectPoller(&config.Config{}, newRepoConns(log), &ownChoices{}, &fence.Fence{Now: time.Now, Stale: time.Hour}, nil, nil, nil, "agent-system", nil, nil, log)
	if !p.NeedLeaderElection() {
		t.Fatal("two replicas would write the same Projects")
	}
	if f, ok := p.Forges("acme/unknown"); ok || f != nil {
		t.Fatal("a repository without a connection has no forge: a nil interface, never a typed nil")
	}
	if got := p.Repositories(); len(got) != 0 {
		t.Fatalf("repositories = %q", got)
	}
	if p.Owned("acme/unknown") || !p.Unread("acme/unknown") {
		t.Fatal("before its file is read, a repository is not owned, and not another factory's either")
	}
	if err := p.Poll(t.Context()); err != nil {
		t.Fatalf("with projects off, a pass reads nothing: %v", err)
	}
}

// The poller takes what a repository publishes from its own file, and reads its versions as the merger App: what
// reads checks everywhere in Maku. A key with a fault publishes, and no tag is a version of its.
func TestProjectPollerReadsReleasesAsTheMerger(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	var none *forge.GitHub
	conns := newRepoConns(log)
	conns.by = map[string]repoConn{
		"o/merger": {gh: &forge.GitHub{}, merger: &forge.GitHub{}}, "o/absent": {gh: &forge.GitHub{}, merger: forge.Absent{}}, "o/typed-nil": {gh: &forge.GitHub{}, merger: none},
	}
	choices := &ownChoices{}
	choices.read("o/v", "maku.yaml", []byte("factory: aws-0\nreleases: \"v*\"\n"))
	choices.read("o/none", "maku.yaml", []byte("factory: aws-0\n"))
	choices.read("o/fault", "maku.yaml", []byte("factory: aws-0\nreleases: [v*]\n"))
	p := projectPoller(&config.Config{}, conns, choices, &fence.Fence{}, nil, nil, nil, "agent-system", nil, nil, log)
	for repo, want := range map[string]struct {
		pattern   config.Releases
		publishes bool
	}{"o/v": {"v*", true}, "o/none": {"", false}, "o/fault": {"", true}} {
		if pattern, publishes := p.Publishes(repo); pattern != want.pattern || publishes != want.publishes {
			t.Errorf("%s publishes %q, %v, want %q, %v", repo, pattern, publishes, want.pattern, want.publishes)
		}
	}
	for repo, want := range map[string]bool{"o/merger": true, "o/absent": false, "o/typed-nil": false, "o/unknown": false} {
		if f, ok := p.Versions(repo); ok != want || (f != nil) != want {
			t.Errorf("%s: %v, %v, want a connection: %v", repo, f, ok, want)
		}
	}
}

// The catalogue's Releases uses the same Publishes and Versions rules as the project poller.
func TestTheCatalogueSaysWhatThePollerWaitsFor(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	conns := newRepoConns(log)
	conns.by = map[string]repoConn{
		"o/seen":   {gh: &forge.GitHub{}, merger: &forge.GitHub{}},
		"o/unseen": {gh: &forge.GitHub{}, merger: forge.Absent{}},
		"o/merged": {gh: &forge.GitHub{}, merger: &forge.GitHub{}},
		"o/fault":  {gh: &forge.GitHub{}, merger: &forge.GitHub{}},
	}
	choices := &ownChoices{}
	choices.read("o/seen", "maku.yaml", []byte("factory: aws-0\nreleases: \"v*\"\n"))
	choices.read("o/unseen", "maku.yaml", []byte("factory: aws-0\nreleases: \"v*\"\n"))
	choices.read("o/merged", "maku.yaml", []byte("factory: aws-0\n"))
	choices.read("o/fault", "maku.yaml", []byte("factory: aws-0\nreleases: [v*]\n"))
	got := releasesOf(projectPoller(&config.Config{}, conns, choices, &fence.Fence{}, nil, nil, nil, "agent-system", nil, nil, log))
	for repo, want := range map[string]string{
		"o/seen":   catalogue.ReleasesSeen,
		"o/unseen": catalogue.ReleasesUnseen,
		"o/merged": "",
		"o/fault":  catalogue.ReleasesSeen,
	} {
		if r := got(repo); r != want {
			t.Errorf("%s: got %q, want %q", repo, r, want)
		}
	}
}
