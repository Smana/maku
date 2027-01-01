// SPDX-License-Identifier: Apache-2.0

package projectview

import (
	"cmp"
	"slices"
	"strings"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/projectorder"
	"github.com/Smana/maku/internal/projectwire"
)

// states are those of a release, from the one with the most left to do to the one with nothing.
var states = []string{v1alpha1.ReleaseUnseen, v1alpha1.ReleaseWaiting, v1alpha1.ReleaseFailed, v1alpha1.ReleaseRunning, v1alpha1.ReleasePassed, v1alpha1.ReleaseDone}

// furthest is how far the release of by is, issues of one repository: as far as the one with the most left to do.
func furthest(by []v1alpha1.ProjectBlocker) v1alpha1.ProjectRelease {
	return *slices.MinFunc(by, func(a, b v1alpha1.ProjectBlocker) int {
		return cmp.Compare(slices.Index(states, a.Release.State), slices.Index(states, b.Release.State))
	}).Release
}

// addReleases puts before each step of view what other repositories have to release for it. A viewer who may not
// read a repository is not told of its releases, and one with nothing left behind it is not one to make. Nobody is
// asked for it before someone has started what comes after it. apart are the members that are in no step.
func addReleases(p *v1alpha1.Project, places []projectorder.Place, apart []bool, v Viewer, view *projectwire.View) {
	explained := false
	for _, r := range projectorder.Releases(p.Status.Members) {
		left, waits, seen, room := false, false, 0, false
		for _, j := range r.Holds {
			next := p.Status.Members[j]
			if (len(apart) > j && apart[j]) || started(next) {
				continue
			}
			left = true
			inRoom := slices.ContainsFunc(next.Tasks, func(t v1alpha1.ProjectTask) bool { return t.Waiting })
			if !inRoom && !pending(p, j, places[j]) {
				continue
			}
			waits = true
			if v.sees(next.Repository, next.Issue) {
				seen, room = seen+1, room || inRoom
			}
		}
		out, how := releaseOf(r, p.Spec.Repository, v, room)
		at := slices.IndexFunc(view.Steps, func(s projectwire.Step) bool { return s.Number >= r.Step }) // its own may be empty, and gone
		if at < 0 || !v.reads(r.Repository) || !left && out.State != v1alpha1.ReleaseDone {
			continue
		}
		out.WaitedBy = seen
		if !waits {
			out.Need = ""
		}
		if how != "" && !explained { // once on a page is enough
			out.Text, explained = out.Text+" "+how, true
		}
		if out.Need != "" {
			view.NeedsYou++
		}
		view.Steps[at].Releases = append(view.Steps[at].Releases, out)
	}
}

// releaseOf is r in v's words, on the page of a project of home, and how Maku hears of a version that is still to
// be made. Someone who may not make it is told what is missing, as a fact. room is whether v sees an issue that
// waits for r in its room, where Start anyway is.
func releaseOf(r projectorder.Release, home string, v Viewer, room bool) (out projectwire.Release, how string) {
	far, name := furthest(r.Gathers), projectwire.RepositoryName(home, r.Repository)
	mine := v.CanRelease != nil && v.CanRelease(r.Repository)
	out = projectwire.Release{Repository: r.Repository, State: far.State, Title: name + " " + far.Version}
	switch far.State {
	case v1alpha1.ReleaseDone:
		var versions []string
		for _, b := range r.Gathers {
			if !slices.Contains(versions, b.Release.Version) {
				versions = append(versions, b.Release.Version)
			}
		}
		out.Title, out.Text = name+" "+projectwire.AndList(versions), "is out"
		if len(versions) > 1 {
			out.Text = "are out"
		}
	case v1alpha1.ReleasePassed:
		out.Text = "passed its checks. Maku waits a few minutes in case more start."
	case v1alpha1.ReleaseRunning:
		out.Text = "is tagged, and its checks are running."
	case v1alpha1.ReleaseFailed:
		failed := out.Title + ": " + far.Check + " failed"
		out.Title, out.Text = failed+".", "It needs a rerun or another tag."
		if mine {
			out.Need, out.Text = failed, "Rerun it, or push another tag."
		}
		if mine && room {
			out.Text = "Rerun it, push another tag, or start anyway from the waiting issue's room."
		}
	default:
		merged, due := whenMerged(r, v)
		out.Title, out.Text, how = name+" needs a release", merged, "Maku sees the new version by itself."
		next := ""
		if far.State == v1alpha1.ReleaseUnseen {
			how, next = "Maku can't see the new version without a merger App: start what waits for it from its room.", ", then start what waits for it"
		}
		if mine {
			out.Title = "You release " + name
		}
		if mine && due {
			out.Need = "Release " + name + next
		}
	}
	return out, how
}

// whenMerged names what r still has to hold: what has to merge first or, when all of it has, what did.
func whenMerged(r projectorder.Release, v Viewer) (words string, all bool) {
	all = !slices.ContainsFunc(r.Gathers, func(b v1alpha1.ProjectBlocker) bool { return b.Work != v1alpha1.WorkDone })
	var named []string
	unread := 0
	for _, b := range r.Gathers {
		switch {
		case b.Done() || !all && b.Work == v1alpha1.WorkDone:
		case v.sees(b.Repository, b.Issue):
			named = append(named, ref(r.Repository, b.Repository, int(b.Issue)))
		default:
			unread++
		}
	}
	when, are := "once ", " are merged."
	if all {
		when = "now that "
	}
	if len(named)+unread == 1 {
		are = " is merged."
	}
	return when + projectwire.AndList(few(named, unread)) + are, all
}

// awaited is the release that has to hold by, issues of one repository, as an issue of home waits for it, and what
// to add when that is all it waits for. shared is whether the release holds others too: then it names its own.
func awaited(home string, by []v1alpha1.ProjectBlocker, shared bool) (name, howFar string) {
	far := furthest(by)
	name = projectwire.RepositoryName(home, by[0].Repository)
	switch far.State {
	case v1alpha1.ReleaseRunning:
		return name + " " + far.Version, ": its checks are running"
	case v1alpha1.ReleasePassed:
		return name + " " + far.Version, ": its checks have just passed"
	case v1alpha1.ReleaseFailed:
		return name + " " + far.Version, ": " + far.Check + " failed"
	}
	article := "a "
	if strings.IndexAny(name, "aeioAEIO") == 0 {
		article = "an "
	}
	name = article + name + " release"
	if shared {
		var with []string
		for _, b := range by {
			with = append(with, ref(b.Repository, b.Repository, int(b.Issue)))
		}
		name += " with " + projectwire.AndList(few(with, 0))
	}
	return name, ""
}
