// SPDX-License-Identifier: Apache-2.0

package projectwire

// Why an issue of a project stands where it stands: a closed list. The first that holds, in this order, is the
// member's reason, and its status says it in words, so a reader that does not know a later one shows the words.
const (
	ReasonDone       = "done"        // its change merged, or it was closed as completed
	ReasonDropped    = "dropped"     // it was closed as not planned, or as a duplicate
	ReasonNeedsYou   = "needs_you"   // its task waits for the viewer
	ReasonRunning    = "running"     // a task works on it
	ReasonPaused     = "paused"      // it was started, and the project is paused or its umbrella issue is closed
	ReasonCircle     = "circle"      // it and other issues wait for each other
	ReasonHidden     = "hidden"      // an issue Maku cannot see blocks it
	ReasonBlocked    = "blocked"     // an issue it comes after is not done
	ReasonRelease    = "release"     // another repository has to release what it comes after, and nothing else holds it back
	ReasonAmount     = "amount"      // what is left of the amount approved does not cover a run
	ReasonTomorrow   = "tomorrow"    // today's tasks are used, so it starts tomorrow
	ReasonNext       = "next"        // it waits for a free place, or its task is about to come
	ReasonNested     = "nested"      // it is a project of its own, whose page says where it stands
	ReasonParent     = "parent"      // it has sub-issues of its own, listed beside it, and they do its work
	ReasonStopped    = "stopped"     // its last task ended or its change was reverted, and nothing holds it back
	ReasonNotStarted = "not_started" // nothing holds it back, and no task has started
)
