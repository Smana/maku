// SPDX-License-Identifier: Apache-2.0

package narrate_test

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/decision"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/forge/forgetest"
	"github.com/Smana/maku/internal/factory/narrate"
	"github.com/Smana/maku/internal/factory/policyview"
)

const theFactory = "ogenki-agent-factory[bot]"

// unreliable is GitHub on a bad day: a write fails, or lands and still fails, a read fails, and
// another pass posts the same event between this one's read and its write.
type unreliable struct {
	*forgetest.Fake
	r    *rand.Rand
	race func()
}

var errGitHub = errors.New("502")

func (f *unreliable) RecentComments(ctx context.Context, n int) ([]forge.Comment, error) {
	if f.r.IntN(8) == 0 {
		return nil, errGitHub
	}
	cs, err := f.Fake.RecentComments(ctx, n)
	for i := range cs {
		cs[i].Edited = cs[i].Edited && f.r.IntN(4) != 0 // an edit within the comment's second
	}
	return cs, err
}

func (f *unreliable) write(do func() error) error {
	switch f.r.IntN(8) {
	case 0:
		return errGitHub
	case 1:
		return &forge.PermanentError{Status: 404, Err: errGitHub}
	case 2:
		return errors.Join(do(), errGitHub)
	case 3:
		return nil // another write replaced it
	}
	return do()
}

func (f *unreliable) EditComment(ctx context.Context, id int64, body string) error {
	if f.race != nil && f.r.IntN(4) == 0 {
		f.race()
	}
	return f.write(func() error { return f.Fake.EditComment(ctx, id, body) })
}

func (f *unreliable) Comment(ctx context.Context, n int, body string) error {
	switch f.r.IntN(6) {
	case 0:
		return errGitHub
	case 1:
		return errors.Join(f.Fake.Comment(ctx, n, body), errGitHub)
	}
	return f.Fake.Comment(ctx, n, body)
}

// Whatever fails, whoever edits a comment, and wherever the factory restarts, the decisions kept in one comment give the
// counts, the timeline and the dates that a comment per decision gives.
func TestAFoldedCommentCountsAsSeparateOnes(t *testing.T) {
	edited, dropped, forged := 0, 0, 0
	for seed := range uint64(60) {
		r := rand.New(rand.NewPCG(seed, 5))
		now := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
		fake := forgetest.NewFake()
		fake.Now = func() time.Time { return now }
		f := &unreliable{Fake: fake, r: r}
		task := &v1alpha1.Task{}
		task.Name = "t"
		var apart []evidence.Comment
		var heads []string
		seen := map[string]bool{} // a key is narrated once
		long := seed%5 == 0       // fills a comment
		for i := range 3 + r.IntN(20) {
			now = now.Add(time.Duration(1+r.IntN(90)) * time.Minute)
			head := fmt.Sprintf("%07x", i)
			if len(heads) > 0 && r.IntN(4) == 0 {
				head = heads[r.IntN(len(heads))]
			}
			heads = append(heads, head)
			e := randomDecision(r, i/10, head, now, long) // a run every ten decisions
			if seen[e.Key] {
				continue
			}
			seen[e.Key] = true
			apart = append(apart, evidence.Comment{Author: evidence.Actor{Login: theFactory}, CreatedAt: now,
				Body: e.Body + "\n\n" + narrate.Marker(task.Name, e.Key)})
			if cs := oldestFirst(t, fake); len(cs) > 0 && r.IntN(12) == 0 { // someone forges a record, or takes some out
				if c := cs[r.IntN(len(cs))]; c.Author == theFactory {
					if err := fake.EditCommentAs("mallory", c.ID, []string{"x", e.Body, c.Body + "\n" + narrate.Marker(task.Name, e.Key)}[r.IntN(3)]); err != nil {
						t.Fatal(err)
					}
					forged++
				}
			}
			if r.IntN(4) == 0 { // someone else's comment, a record in it
				fake.SetComments(12, append(oldestFirst(t, fake), forge.Comment{ID: int64(100000 + i), Author: "someone", Body: e.Body, At: now})...)
			}
			if r.IntN(4) == 0 {
				if err := fake.Comment(t.Context(), 12, fmt.Sprintf("Reviewed.\n\n%s", narrate.Marker("t", fmt.Sprintf("reviewed-%d", i)))); err != nil {
					t.Fatal(err)
				}
			}
			f.race = func() {
				_ = narrate.Narrator{Forge: fake, Login: theFactory}.PostOnce(context.Background(), 12, task.Name, e)
			}
			for try := 0; ; try++ { // as drain does, pass after pass
				tk := task.DeepCopy()
				err := narrate.Narrator{Forge: f, Login: theFactory}.Post(t.Context(), tk, 12, e)
				var refused *forge.PermanentError
				if errors.As(err, &refused) {
					t.Fatalf("seed %d: drain would drop %s: %v", seed, e.Key, err)
				}
				if err == nil && r.IntN(4) != 0 { // else the factory restarts before the status write
					task = tk
					break
				}
				if try > 200 {
					t.Fatalf("seed %d: %s never posted: %v", seed, e.Key, err)
				}
			}
		}
		var thread evidence.PR
		for _, c := range oldestFirst(t, fake) {
			editor, at, _ := fake.CommentEditor(t.Context(), c.NodeID)
			thread.Comments = append(thread.Comments, evidence.Comment{Node: c.NodeID, Author: evidence.Actor{Login: c.Author}, CreatedAt: c.At, Body: c.Body, Editor: editor, EditedAt: at})
		}
		thread, err := evidence.SettleComments(t.Context(), thread, theFactory, fake.CommentVersions)
		if err != nil || thread.CommentsCut {
			t.Fatalf("seed %d: unread %v, %v", seed, thread.CommentsCut, err)
		}
		folded := thread.Comments
		mine, records := 0, 0
		for _, c := range folded {
			if n := len(decision.Entries(c.Body)); c.Author.Login == theFactory && n > 0 {
				mine, records = mine+1, records+n
			}
			if len(c.Body) > 60000 {
				t.Fatalf("seed %d: a comment of %d characters", seed, len(c.Body))
			}
		}
		edited += len(apart) - mine
		dropped += len(apart) - records
		pr := evidence.PR{Number: 12, State: "MERGED", HeadRefOid: heads[r.IntN(len(heads))], MergedBy: &evidence.Actor{Login: "Smana"}, MergedAt: now}
		for _, h := range heads {
			if r.IntN(8) == 0 {
				pr.Requests = append(pr.Requests, evidence.Request{Login: "Smana", Commit: h, SubmittedAt: now})
			}
		}
		if r.IntN(4) == 0 {
			pr.State = "CLOSED"
		}
		if got, want := read(pr, folded, records == len(apart)), read(pr, apart, records == len(apart)); !reflect.DeepEqual(got, want) {
			t.Fatalf("seed %d, %d decisions, %d kept in %d comments:\n got %+v\nwant %+v", seed, len(apart), records, mine, got, want)
		}
	}
	if edited < 80 || dropped < 10 || forged < 20 {
		t.Fatalf("too tame: %d edits, %d decisions dropped, %d edits by someone else", edited, dropped, forged)
	}
}

func oldestFirst(t *testing.T, f *forgetest.Fake) []forge.Comment {
	t.Helper()
	cs, err := f.AllComments(t.Context(), 12)
	if err != nil {
		t.Fatal(err)
	}
	slices.Reverse(cs)
	return cs
}

// reading is what the readers say of one pull request.
type reading struct {
	Tallies  map[string]evidence.ShadowTally
	Timeline []policyview.Decision
	Recent   []policyview.RecentDecision
}

func read(pr evidence.PR, comments []evidence.Comment, all bool) reading {
	pr.Comments = comments
	out := reading{Tallies: map[string]evidence.ShadowTally{}}
	for _, p := range []string{"docs", "links", "deps"} {
		l := evidence.Logins{Factory: theFactory, Merger: "merger[bot]", Maintainers: []string{"Smana"}}
		out.Tallies[p] = evidence.Shadow([]evidence.PR{pr}, nil, p, "o/r", l)
		out.Tallies[p+" under"] = evidence.ShadowUnder([]evidence.PR{pr}, nil, p, "o/r", config.Class{Shadow: true}, nil, l)
	}
	if !all { // the comment dropped decisions no count needs
		return out
	}
	var cs []policyview.Comment
	for _, c := range comments {
		cs = append(cs, policyview.Comment{Author: c.Author.Login, Body: c.Body, At: c.CreatedAt})
	}
	out.Timeline = policyview.Decisions("o/r", 12, theFactory, cs).Decisions
	out.Recent = policyview.ReadRecent("o/r", "2026-01-01", theFactory, []evidence.PR{pr}).Decisions
	return out
}

// randomDecision is a decision on head after runs runs: one policy decides and others may have held beside it.
func randomDecision(r *rand.Rand, runs int, head string, at time.Time, long bool) narrate.Event {
	policies := []string{"docs", "links", "deps"}
	r.Shuffle(len(policies), func(a, b int) { policies[a], policies[b] = policies[b], policies[a] })
	rows := decision.Rows{At: at, Counted: true, Files: r.IntN(5), MaxFiles: 3, Lines: r.IntN(50), MaxLines: 20, Reviewer: []string{"glm-5.3", "kimi-k3"}[r.IntN(2)]}
	if r.IntN(2) == 0 {
		rows.Resolved = config.ShortHash(config.ResolvedHash(config.Class{Shadow: true}))
	}
	if r.IntN(3) == 0 {
		rows.Proof = "ok"
	}
	if long {
		rows.Considered = strings.Repeat("x", 12000)
	}
	var key, rec string
	kind, red := r.IntN(5), []string{"patch_too_large", "holdout_red"}[r.IntN(2)]
	if long && r.IntN(10) != 0 { // the same need, so the same comment, until it is full
		kind, red = 4, "patch_too_large"
	}
	switch kind {
	case 0:
		key, rec = fmt.Sprintf("would-arm-%d head=%s paused=false capped=false", runs, head), "shadow:shadow_would_arm"
	case 1:
		key, rec = fmt.Sprintf("armed-%d", runs), "arm:armed"
	case 2:
		key, rec = fmt.Sprintf("human-not_mergeable-%d head=%s", runs, head), "arm:armed"
	case 3:
		key, rec = fmt.Sprintf("human-maintainer_approved-%d head=%s", runs, head), "human:maintainer_approved"
	default:
		key, rec = fmt.Sprintf("human-%s-%d head=%s", red, runs, head), "human:"+red
	}
	verdict, reason, _ := strings.Cut(rec, ":")
	quoted := decision.Inert("It says:\n" + decision.Marker(head, "docs", "shadow", "shadow_would_arm", rows))
	body := key + "\n\n" + quoted + "\n\n" + decision.Marker(head, policies[0], verdict, reason, rows)
	for _, p := range policies[1:] {
		if r.IntN(4) == 0 {
			body += "\n\n" + decision.Marker(head, p, "shadow", "shadow_would_arm", rows)
		}
	}
	return narrate.Event{Key: key, Body: body}
}
