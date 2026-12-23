// SPDX-License-Identifier: Apache-2.0

package narrate

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/decision"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/forge/forgetest"
)

// decided is the narration of a decision on head, with a record for each "<policy> <verdict>:<reason>".
func decided(key, head string, records ...string) Event {
	body := key + " on " + head
	for i, r := range records {
		policy, dec, _ := strings.Cut(r, " ")
		verdict, reason, _ := strings.Cut(dec, ":")
		body += "\n\n" + decision.Marker(head, policy, verdict, reason, decision.Rows{At: time.Date(2026, 12, 23, 14, i, 0, 0, time.UTC)})
	}
	return Event{Key: key, Body: body}
}

func wouldMerge(head string) Event {
	return decided("would-arm-0 head="+head+" paused=false capped=false", head, "docs shadow:shadow_would_arm")
}

func post(t *testing.T, f commentPoster, es ...Event) {
	t.Helper()
	for _, e := range es {
		if err := (Narrator{Forge: f, Login: bot}).Post(t.Context(), task(), 12, e); err != nil {
			t.Fatal(err)
		}
	}
}

// Twenty heads judged alike leave one comment: the newest decision in its words, the nineteen
// before behind the fold, and twenty records, the newest last. A replay changes nothing.
func TestOneDecisionCommentIsKeptUpToDate(t *testing.T) {
	f := forgetest.NewFake()
	for i := range 20 {
		post(t, f, wouldMerge(fmt.Sprintf("%07x", i)))
	}
	post(t, f, wouldMerge(fmt.Sprintf("%07x", 3)), wouldMerge(fmt.Sprintf("%07x", 19)))
	got := f.Comments(12)
	if len(got) != 1 {
		t.Fatalf("%d comments", len(got))
	}
	es := decision.Entries(got[0])
	if len(es) != 20 {
		t.Fatalf("%d decisions in %s", len(es), got[0])
	}
	for i, e := range es {
		if len(e.Records) != 1 || !strings.Contains(e.Records[0], fmt.Sprintf("head=%07x ", i)) || !strings.Contains(e.Event, fmt.Sprintf("head=%07x ", i)) {
			t.Fatalf("decision %d: %+v", i, e)
		}
	}
	text, fold, _ := strings.Cut(got[0], "<details><summary>Earlier decisions</summary>")
	if strings.TrimSpace(text) != "would-arm-0 head=0000013 paused=false capped=false on 0000013" ||
		!strings.Contains(fold, "- 23 December 14:00 UTC, `0000000`: "+Reason("shadow_would_arm")+"\n") || strings.Contains(fold, "`0000013`:") {
		t.Fatalf("%s", got[0])
	}
}

// An audit is read from its comment, so no decision is folded into it, and it is folded into none: not
// twenty later ones on the same pull request either.
func TestAnAuditsCommentIsNeverEdited(t *testing.T) {
	f := forgetest.NewFake()
	asked := func(head string) Event {
		return decided("human-audit_sample-1 head="+head, head, "docs human:audit_sample")
	}
	later := func(i int) Event { // one that asks nobody, so it would be folded into the newest comment
		return decided(fmt.Sprintf("decided-%d", i), fmt.Sprintf("%07x", i), "docs wait:proof_pending")
	}
	post(t, f, asked("aaa"))
	question := f.Comments(12)[0]
	post(t, f, asked("bbb"))
	if got := f.Comments(12); len(got) != 2 || got[0] != question {
		t.Fatalf("asked again in the same comment: %q", got)
	}
	again := f.Comments(12)[1]
	for i := range 20 {
		post(t, f, later(i))
	}
	got := f.Comments(12)
	if len(got) != 3 || got[0] != question || got[1] != again || len(decision.Entries(got[2])) != 20 {
		t.Fatalf("%d comments\n%s", len(got), strings.Join(got, "\n---\n"))
	}
}

func chatter(n int) []Event {
	var es []Event
	for i := range n {
		es = append(es, Event{Key: fmt.Sprintf("reviewed-%d", i), Body: "Reviewed."})
	}
	return es
}

// GitHub notifies nobody of an edit, so a decision that starts to need a person, or needs one for
// another reason, is a comment of its own, the one kept up to date from then on.
func TestAPersonIsAskedInANewComment(t *testing.T) {
	const person = "someone"
	red := func(head string) Event { return decided("human-ci_red-1", head, "- human:ci_red") }
	merged := decided("armed-1", "ccc", "docs arm:armed")
	for _, tc := range []struct {
		name  string
		posts []Event
		want  []int // decisions held by each comment
	}{
		{"the same need", []Event{wouldMerge("aaa"), wouldMerge("bbb")}, []int{2}},
		{"another need", []Event{wouldMerge("aaa"), red("bbb"), wouldMerge("ccc"), wouldMerge("ddd")}, []int{1, 1, 2}},
		{"a hand-off whose record says armed", []Event{merged, decided("human-not_mergeable-1", "ccc", "docs arm:armed")}, []int{1, 1}},
		{"a wait that ran out in between", []Event{wouldMerge("aaa"), {Key: "ci-wait-expired-bbb", Body: "Waited."}, wouldMerge("ccc")}, []int{1, 0, 1}},
		{"a comment the next ones may push out of reach", slices.Concat([]Event{wouldMerge("aaa")}, chatter(25), []Event{wouldMerge("bbb")}), append(append([]int{1}, make([]int, 25)...), 1)},
		{"nobody any more", []Event{red("aaa"), merged}, []int{2}},
		{"a comment that is no decision", []Event{wouldMerge("aaa"), {Key: "pr-opened", Body: "Opened."}, wouldMerge("bbb")}, []int{2, 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := forgetest.NewFake()
			f.SetComments(12, forge.Comment{ID: 900, Author: person, Body: wouldMerge("fff").Body})
			post(t, f, tc.posts...)
			var got []int
			for _, c := range f.Comments(12)[1:] {
				got = append(got, len(decision.Entries(c)))
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("%v decisions, want %v", got, tc.want)
			}
		})
	}
}

// A task that ran again asks again, though it asks for the same thing: whoever answered the first
// request is told of the second. What happened in between may be on the issue, so the run count in the
// key says it. An adopted task has no runs and keeps one comment.
func TestAPersonIsAskedAgainAfterAnotherRun(t *testing.T) {
	would := func(runs int, head string) Event {
		return decided(fmt.Sprintf("would-arm-%d head=%s paused=false capped=false", runs, head), head, "docs shadow:shadow_would_arm")
	}
	red := func(runs int, head string) Event {
		return decided(fmt.Sprintf("human-holdout_red-%d", runs), head, "docs human:holdout_red")
	}
	between := []Event{{Key: "rounds-2-6", Body: "Used its 2 review rounds."}, {Key: "escalated-approve-6-0", Body: "Escalated."}, {Key: "retry-1", Body: "Retrying."}}
	for name, tc := range map[string]struct {
		first, second Event
		between       []Event
		thread        int // where between is posted
		want          int
	}{
		"would merge, on the pull request": {would(2, "aaa"), would(8, "bbb"), between, 12, 2},
		"would merge, on the issue":        {would(2, "aaa"), would(8, "bbb"), between, 7, 2},
		"a retry alone":                    {would(2, "aaa"), would(8, "bbb"), between[2:], 7, 2},
		"a refusal, on the issue":          {red(2, "aaa"), red(8, "bbb"), between, 7, 2},
		"a merge asks nobody":              {would(2, "aaa"), decided("armed-8", "bbb", "docs arm:armed"), between, 7, 1},
		"adopted, no run":                  {would(0, "aaa"), would(0, "bbb"), nil, 7, 1},
	} {
		t.Run(name, func(t *testing.T) {
			f := forgetest.NewFake()
			post(t, f, tc.first)
			for _, e := range tc.between {
				if err := (Narrator{Forge: f, Login: bot}).Post(t.Context(), task(), tc.thread, e); err != nil {
					t.Fatal(err)
				}
			}
			post(t, f, tc.second)
			got := slices.DeleteFunc(f.Comments(12), func(c string) bool { return len(decision.Entries(c)) == 0 })
			if len(got) != tc.want || len(decision.Entries(strings.Join(got, "\n"))) != 2 {
				t.Fatalf("%d decision comments: %q", len(got), got)
			}
		})
	}
}

// A failed edit posts a new comment, once, whatever the failure: the thread is read back first, so an
// edit that landed and still failed is found. A thread that cannot be read is tried again later.
func TestAFailedDecisionEdit(t *testing.T) {
	for _, tc := range []struct {
		name          string
		lands         bool
		editErr       error
		readBack      error
		comments, all int
		retried       bool
	}{
		{name: "refused for good", editErr: &forge.PermanentError{Status: 404, Err: errors.New("gone")}, comments: 2, all: 2},
		{name: "refused for now", editErr: errors.New("502"), comments: 2, all: 2},
		{name: "landed, then failed", lands: true, editErr: errors.New("timeout"), comments: 1, all: 2},
		{name: "GitHub is down", editErr: errors.New("502"), readBack: errors.New("502"), comments: 1, all: 1, retried: true},
		{name: "landed, not read back", lands: true, readBack: errors.New("502"), comments: 1, all: 2, retried: true},
		{name: "lost to another write", comments: 1, all: 1, retried: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &flakyForge{Fake: forgetest.NewFake()}
			post(t, f, wouldMerge("aaa"))
			f.fails, f.lands, f.editErr, f.readBack = true, tc.lands, tc.editErr, tc.readBack
			tk := task()
			err := (Narrator{Forge: f, Login: bot}).Post(t.Context(), tk, 12, wouldMerge("bbb"))
			var refused *forge.PermanentError // drain drops a narration on one
			if (err != nil) != tc.retried || errors.As(err, &refused) || (len(tk.Status.Narrated) == 0) != tc.retried {
				t.Fatalf("%v, narrated %q", err, tk.Status.Narrated)
			}
			if got := f.Comments(12); len(got) != tc.comments || len(decision.Entries(strings.Join(got, "\n"))) != tc.all {
				t.Fatalf("%q", got)
			}
			f.fails, f.readBack = false, nil
			post(t, f, wouldMerge("bbb"))
			if got := f.Comments(12); len(got) != tc.comments || len(decision.Entries(strings.Join(got, "\n"))) != 2 {
				t.Fatalf("after a replay: %q", got)
			}
		})
	}
}

// flakyForge fails an edit, or loses it, and then the read that follows.
type flakyForge struct {
	*forgetest.Fake
	fails, lands, edited bool
	editErr, readBack    error
}

func (f *flakyForge) EditComment(ctx context.Context, id int64, body string) error {
	if !f.fails {
		return f.Fake.EditComment(ctx, id, body)
	}
	f.edited = true
	if f.lands {
		if err := f.Fake.EditComment(ctx, id, body); err != nil {
			return err
		}
	}
	return f.editErr
}

func (f *flakyForge) RecentComments(ctx context.Context, n int) ([]forge.Comment, error) {
	if f.edited && f.readBack != nil {
		return nil, f.readBack
	}
	return f.Fake.RecentComments(ctx, n)
}

// Past the size GitHub takes, the oldest decisions go that evidence does not count: never a merge a
// policy would have made, nor a policy's newest decision, even under an approval's record.
func TestALongDecisionCommentDropsWhatEvidenceDoesNotCount(t *testing.T) {
	f := forgetest.NewFake()
	person := func(i int, records ...string) Event {
		head := fmt.Sprintf("%07x", i)
		return decided("human-patch_too_large-0 head="+head, head, records...)
	}
	post(t, f, person(0xddba11, "docs human:patch_too_large", "links shadow:shadow_would_arm"), person(0xddba12, "images human:patch_too_large"),
		person(0xddba13, "images human:maintainer_approved"))
	for i := range 300 {
		post(t, f, person(i, "docs human:patch_too_large"))
	}
	got := f.Comments(12)
	if len(got) != 1 || len(got[0]) > maxDecisionComment {
		t.Fatalf("%d comments, the first of %d characters", len(got), len(got[0]))
	}
	es := decision.Entries(got[0])
	if len(es) < 100 || len(es[0].Records) != 2 || !strings.Contains(es[1].Records[0], "head=0ddba12 ") || !strings.Contains(es[2].Records[0], "head=0ddba13 ") ||
		!strings.Contains(es[len(es)-1].Records[0], fmt.Sprintf("head=%07x ", 299)) || strings.Contains(got[0], "head=0000000 ") {
		t.Fatalf("%d decisions, the oldest %+v", len(es), es[:3])
	}
}

// When evidence counts every decision a full comment holds, the next one starts a new comment and
// none is lost.
func TestAFullDecisionCommentIsFollowedByANewOne(t *testing.T) {
	f := forgetest.NewFake()
	for i := range 250 {
		post(t, f, wouldMerge(fmt.Sprintf("%07x", i)))
	}
	n := 0
	for _, c := range f.Comments(12) {
		if len(c) > maxDecisionComment {
			t.Fatalf("%d characters", len(c))
		}
		for _, e := range decision.Entries(c) {
			if !strings.Contains(e.Records[0], fmt.Sprintf("head=%07x ", n)) {
				t.Fatalf("decision %d is %s", n, e.Records[0])
			}
			n++
		}
	}
	if n != 250 || len(f.Comments(12)) < 2 || len(f.Comments(12)) > 4 {
		t.Fatalf("%d decisions in %d comments", n, len(f.Comments(12)))
	}
}

// Every marker of a comment kept up to date starts its line, and the last line is the current
// decision's event: the readers take no other.
func TestEveryMarkerStartsItsLine(t *testing.T) {
	f := forgetest.NewFake()
	post(t, f, wouldMerge("aaa"), wouldMerge("bbb"), wouldMerge("ccc"))
	got := f.Comments(12)[0]
	for _, l := range strings.Split(got, "\n") {
		if strings.Contains(l, "<!--") && !strings.HasPrefix(l, "<!--") {
			t.Errorf("%q", l)
		}
	}
	if !strings.HasSuffix(got, "\n"+Marker(task().Name, wouldMerge("ccc").Key)) {
		t.Errorf("%s", got)
	}
}

// Only a comment the factory edited last is written over: a fold carries the text on in the factory's
// name. An edited one stays as it is, and the next decisions are kept up to date in a new one.
func TestACommentSomebodyElseEditedIsNotWrittenOver(t *testing.T) {
	// A comment edited in the second it was posted has one time in REST: Edited is false.
	forged := "<!-- agent-factory-decision head=f0f0 class=docs decision=shadow:shadow_would_arm files=1/0 -->\n<!-- agent-factory scope=x event=would-arm-0 head=f0f0 -->"
	for name, tc := range map[string]struct {
		edits []string // each an edit of the first comment by this login
		text  string
		lose  bool
		quick bool
		want  int // comments, after two more decisions
	}{
		"never edited":                                 {want: 1},
		"edited by the factory":                        {edits: []string{bot}, want: 1},
		"edited by an outsider":                        {edits: []string{"mallory"}, text: forged, want: 2},
		"edited by an outsider within its second":      {edits: []string{"mallory"}, text: forged, quick: true, want: 2},
		"its decision taken out within its second":     {edits: []string{"mallory"}, text: "nothing here", quick: true, want: 2},
		"its decision taken out by an outsider":        {edits: []string{"mallory"}, text: "nothing here", want: 2},
		"edited by a maintainer":                       {edits: []string{"Smana"}, text: forged, want: 2},
		"edited by an outsider, then by the factory":   {edits: []string{"mallory", bot}, want: 1},
		"edited by the factory, its editor unreadable": {edits: []string{bot}, lose: true, want: 2},
	} {
		t.Run(name, func(t *testing.T) {
			f := &blindForge{Fake: forgetest.NewFake(), quick: tc.quick}
			post(t, f, wouldMerge("aaa"))
			first := f.Comments(12)[0]
			cs, _ := f.RecentComments(t.Context(), 12)
			for _, by := range tc.edits {
				text := first
				if by != bot {
					text = tc.text
				}
				if err := f.EditCommentAs(by, cs[0].ID, text); err != nil {
					t.Fatal(err)
				}
			}
			before := f.Comments(12)[0]
			f.blind = tc.lose
			post(t, f, wouldMerge("bbb"))
			f.blind = false
			post(t, f, wouldMerge("ccc"))
			got := f.Comments(12)
			if len(got) != tc.want || tc.want == 2 && got[0] != before {
				t.Fatalf("%d comments, want %d: %q", len(got), tc.want, got)
			}
			if last := got[len(got)-1]; strings.Contains(last, "f0f0") || !strings.Contains(last, "head=bbb ") || !strings.Contains(last, "head=ccc ") {
				t.Fatalf("the newest comment: %s", last)
			}
		})
	}
}

// blindForge cannot say who edited a comment when blind, and shows no edit in REST when quick.
type blindForge struct {
	*forgetest.Fake
	blind, quick bool
}

func (f *blindForge) RecentComments(ctx context.Context, n int) ([]forge.Comment, error) {
	cs, err := f.Fake.RecentComments(ctx, n)
	for i := range cs {
		cs[i].Edited = cs[i].Edited && !f.quick
	}
	return cs, err
}

func (f *blindForge) CommentEditor(ctx context.Context, node string) (string, time.Time, error) {
	if f.blind {
		return "", time.Time{}, errors.New("502")
	}
	return f.Fake.CommentEditor(ctx, node)
}

// A marker somebody writes into a comment of the factory silences nothing: the refusal is posted, so a
// person is asked and the count holds it, and so is the monitor's verdict. The factory's own marker, in a
// comment somebody else edited since, still spares a second post.
func TestAPlantedMarkerSilencesNothing(t *testing.T) {
	refusal := decided("human-holdout_red-1", "aaa", "docs human:holdout_red")
	regression := MonitorVerdict(task(), 12, "regression", nil, false, false)
	for name, tc := range map[string]struct {
		next         Event
		by, plant    string
		quick, blind bool
		lose         bool
		again        bool // next is posted before the edit too
	}{
		"a hand-off":                     {next: refusal, by: "mallory", plant: refusal.Key},
		"a hand-off, by a maintainer":    {next: refusal, by: "Smana", plant: refusal.Key},
		"a hand-off, within the second":  {next: refusal, by: "mallory", plant: refusal.Key, quick: true},
		"a hand-off, no editor":          {next: refusal, by: "mallory", plant: refusal.Key, blind: true},
		"a hand-off, no history":         {next: refusal, by: "mallory", plant: refusal.Key, lose: true},
		"the monitor's verdict":          {next: regression, by: "mallory", plant: "monitor-12 verdict=healthy"},
		"posted, then edited by another": {next: refusal, by: "mallory", plant: "x", again: true},
		"posted, then by the factory":    {next: refusal, by: bot, plant: "x", again: true},
	} {
		t.Run(name, func(t *testing.T) {
			f := &blindForge{Fake: forgetest.NewFake(), quick: tc.quick}
			post(t, f, wouldMerge("aaa"))
			if tc.again {
				post(t, f, tc.next)
			}
			cs, _ := f.RecentComments(t.Context(), 12) // newest first
			if err := f.EditCommentAs(tc.by, cs[0].ID, cs[0].Body+"\n"+Marker(task().Name, tc.plant)); err != nil {
				t.Fatal(err)
			}
			f.blind = tc.blind
			if tc.lose {
				f.LoseCommentVersions(cs[0].NodeID)
			}
			post(t, f, tc.next, tc.next)
			got := f.Comments(12)
			if len(got) != 2 || !strings.Contains(got[1], Marker(task().Name, tc.next.Key)) {
				t.Fatalf("%d comments: %q", len(got), got)
			}
			if tc.next.Key != refusal.Key || tc.lose {
				return
			}
			f.SetPR(forge.PR{Number: 12, State: "MERGED", MergedAt: time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)})
			pr, err := f.Record(t.Context(), 12)
			if err == nil {
				pr, err = evidence.SettleComments(t.Context(), pr, bot, f.CommentVersions)
			}
			if err != nil {
				t.Fatal(err)
			}
			pr.HeadRefOid, pr.MergedBy = "aaa", &evidence.Actor{Login: "Smana"}
			sh := evidence.Shadow([]evidence.PR{pr}, nil, "docs", "o/r", evidence.Logins{Factory: bot, Merger: "merger[bot]", Maintainers: []string{"Smana"}})
			if sh.MergedUnchanged != 0 || sh.Refused != 1 {
				t.Fatalf("agreed %d, refused %d", sh.MergedUnchanged, sh.Refused)
			}
		})
	}
}
