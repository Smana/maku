// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"errors"

	"github.com/Smana/maku/internal/chat"
)

// coordinationParent is the coordination marker a parent's row carries on the broker's wire
// (chat.Thread.Coordination): the thread is told the family, recomputed at every event.
const coordinationParent = "parent"

// errNoBinding is a Patch for a room the thread store does not bind.
var errNoBinding = errors.New("slack: the room has no thread binding")

// Thread is where a room filed from Slack is followed (R25): the binding Put writes (channel, thread,
// repository, who asked and who filed) and the per-room state only Patch changes (its end line, its
// done mention, its coordination marker). IsDM is the broker's, derived from the channel.
type Thread struct {
	Channel    string
	TS         string
	Repository string
	// Author is the Slack user id of the requester; Filer is the Slack user id of the maintainer
	// who confirmed/filed the task (G6). Both are validated against userRE before any mention.
	Author string
	Filer  string
	// EndTS is the ts of the thread's one end line (UX7): posted on room.ended (or room.merged when it
	// arrives first) and rewritten in place on a later merge or revert.
	EndTS string
	// DoneMentioned records that the thread's done notification has already mentioned once (G6),
	// so later end-line updates (room.merged after room.ended, or a revert) do not mention again.
	DoneMentioned bool
	// Coordination marks a coordination parent's thread (v4): its deliveries are recomputed against
	// the channel at every event (projectCoordination), never posted as a single room's line.
	Coordination bool
	// RootMessageID is the ts of the universal repo channel feed's live-edited root message (D8),
	// empty for threads without a live-edited feed root.
	RootMessageID string
	// ProjectID is the visible maku project id attached to this thread's task (D11), empty if none.
	ProjectID string
	IsDM      bool
}

// actorFor returns the one Slack user id who can act on a notification in this thread, or "" when
// none is recorded or valid. For a question to the issue's author (needs_author), the requester
// comes first; for maintainer actions and done notifications, the filer comes first.
func (t Thread) actorFor(reason string) string {
	first, second := t.Filer, t.Author
	if reason == "needs_author" {
		first, second = t.Author, t.Filer
	}
	if userRE.MatchString(first) {
		return first
	}
	if userRE.MatchString(second) {
		return second
	}
	return ""
}

// Threads is the thread map, the broker's /api/chat/threads in production (BrokerThreads). Put binds
// a room at its first write and sends only the binding (channel, thread, repository, author, filer);
// the end line, the done mention and the coordination marker change only through Patch.
type Threads interface {
	Put(ctx context.Context, room string, t Thread) error
	Get(ctx context.Context, room string) (Thread, bool, error)
	Patch(ctx context.Context, room string, p chat.ThreadPatch) error
}

// BrokerThreads is Threads over the broker's thread store: one row per room, so a thread hosts many
// rooms, scoped to the App's workspace by its principal.
type BrokerThreads struct {
	Store chat.ThreadStore
}

// Put binds room to t's thread; the same binding again refreshes its expiry.
func (b BrokerThreads) Put(ctx context.Context, room string, t Thread) error {
	return b.Store.Put(ctx, chat.Thread{Channel: t.Channel, Thread: t.TS, Room: room, Repository: t.Repository,
		Author: t.Author, Filer: t.Filer, RootMessageID: t.RootMessageID, ProjectID: t.ProjectID})
}

// Get is the thread a room is followed in, if any.
func (b BrokerThreads) Get(ctx context.Context, room string) (Thread, bool, error) {
	t, ok, err := b.Store.ByRoom(ctx, room)
	if err != nil || !ok {
		return Thread{}, false, err
	}
	return Thread{Channel: t.Channel, TS: t.Thread, Repository: t.Repository, Author: t.Author, Filer: t.Filer,
		EndTS: t.EndMessage, DoneMentioned: t.DoneMentioned, Coordination: t.Coordination == coordinationParent,
		RootMessageID: t.RootMessageID, ProjectID: t.ProjectID, IsDM: t.IsDM}, true, nil
}

// Patch sets the room's per-thread state; a room with no binding is errNoBinding.
func (b BrokerThreads) Patch(ctx context.Context, room string, p chat.ThreadPatch) error {
	found, err := b.Store.Patch(ctx, room, p)
	if err == nil && !found {
		return errNoBinding
	}
	return err
}

// markDone records that the thread's done notification mentioned, once; a failure is logged, as a
// second mention is the worst it costs.
func (a *App) markDone(ctx context.Context, room string) {
	done := true
	if err := a.Threads.Patch(ctx, room, chat.ThreadPatch{DoneMentioned: &done}); err != nil {
		a.log().Warn("thread map patch failed", "room", room, "err", err)
	}
}
