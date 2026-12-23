// SPDX-License-Identifier: Apache-2.0

package evidence

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Smana/maku/internal/factory/config"
)

// The audit of a live policy that nothing checks (correctness signals CS4), as the breaker and the
// evidence both read it: what was asked, by the factory's own record, and what a maintainer answered.

const (
	auditLabelPrefix = "factory/audit:"
	auditReason      = "audit_sample"
	// AuditRecordWithin is how long after its label the comment of an audit may come: the pass that writes
	// the label posts it. A later first record means that the question's own is gone.
	AuditRecordWithin = 10 * time.Minute
)

// AuditRecord is what one audit comment says was asked: the head, the fingerprint of its change, and the
// whole line that says so.
type AuditRecord struct {
	Head, Change, Line string
	comment            Comment
	match              []string
}

// AuditRecords are class's audit records on p, oldest first, from the factory's own comments as
// SettleComments leaves them. asked is when the question was. None when the first may be missing: a
// comment of the factory's since then that cannot be read, before any record, may have been it, and a
// first record that comes long after the question is a later head's.
func AuditRecords(p PR, class, factory string, asked time.Time) []AuditRecord {
	var cs []Comment
	for _, c := range p.Comments {
		if by(c.Author.Login, factory) {
			cs = append(cs, c)
		}
	}
	slices.SortStableFunc(cs, func(a, b Comment) int { return a.CreatedAt.Compare(b.CreatedAt) })
	var out []AuditRecord
	for _, c := range cs {
		if c.Unread && len(out) == 0 && !c.CreatedAt.Before(asked) {
			return nil
		}
		for _, m := range record.FindAllStringSubmatch(c.Body, -1) {
			if m[2] != class || m[3] != "human" || m[4] != auditReason {
				continue
			}
			if len(out) == 0 && c.CreatedAt.After(asked.Add(AuditRecordWithin)) {
				return nil
			}
			r := AuditRecord{Head: m[1], Line: m[0], comment: c, match: m}
			if f := recordChange.FindStringSubmatch(m[0]); f != nil {
				r.Change = f[1]
			}
			out = append(out, r)
		}
	}
	return out
}

var recordChange = regexp.MustCompile(` change=([0-9a-f]+) `)

// AuditResult is what the end of an audited pull request says.
type AuditResult int

const (
	// AuditUnanswered is nobody's answer, or one that cannot be proven one.
	AuditUnanswered AuditResult = iota
	// AuditAgreed is a pull request merged unchanged.
	AuditAgreed
	// AuditChanged is one closed, or merged as another change: a wrong call (owner decision 8 of 2026-11-26).
	AuditChanged
)

// AuditEnd is how an audited pull request ended.
type AuditEnd struct {
	Merged bool
	// By merged it, or closed it.
	By      string
	Head    string
	Records []AuditRecord
	// Change is the fingerprint of the change that merged, "" when it is never shown whole. It is read
	// only for a head that moved.
	Change func() (string, error)
}

// AnswerAudit is the one rule on what the end of an audit says, factory/wrong aside: a maintainer's call
// stands whatever this answers (CalledWrong). Only a maintainer answers: by closing the pull request, or
// by merging it, themselves or by the merger, which merges an audited pull request on their approval
// only. A rebase or an "Update branch" makes a new head of the same change: that is not the commit the
// maintainer was asked about, so no answer, unless Maku asked again at that very head about that same
// change. The merger's close is not an answer, unlike its merge: it can be the factory's own login, which
// closes what went stale and what a maintainer cancelled.
func AnswerAudit(ctx context.Context, rc *config.Repository, canWrite CanWrite, e AuditEnd) (AuditResult, error) {
	if e.By == "" || !e.Merged && by(e.By, rc.Merge.MergerLogin) {
		return AuditUnanswered, nil
	}
	ok, err := Trusted(ctx, rc, e.By, canWrite)
	switch {
	case err != nil || !ok:
		return AuditUnanswered, err
	case !e.Merged:
		return AuditChanged, nil
	case len(e.Records) == 0:
		return AuditUnanswered, nil
	}
	first := e.Records[0]
	if e.Head == first.Head {
		return AuditAgreed, nil
	}
	change, err := e.Change()
	switch {
	case err != nil || change == "" || first.Change == "":
		return AuditUnanswered, err
	case change != first.Change:
		return AuditChanged, nil
	case slices.ContainsFunc(e.Records[1:], func(r AuditRecord) bool { return r.Head == e.Head && r.Change == change }):
		return AuditAgreed, nil
	}
	return AuditUnanswered, nil
}

// CalledWrong reads an ended pull request's factory/wrong events. stands is WrongStands': the call holds.
// once is whether it stands or the merger or a maintainer made it once the pull request had ended, though
// taken back since: either is their word, and the factory labels nothing over it. One that ended while the
// pull request was open says nothing.
func CalledWrong(evs []LabelEvent, ended time.Time, trusted func(string) (bool, error), factory string, now time.Time) (stands, once bool, err error) {
	if _, _, stands, err = WrongStands(evs, trusted, factory, now); err != nil || stands {
		return stands, stands, err
	}
	for _, e := range evs {
		if e.Removed || e.At.Before(ended) {
			continue
		}
		if ok, err := trusted(e.Actor); err != nil || ok {
			return false, ok, err
		}
	}
	return false, false, nil
}

// AskedAudit is the policy whose question p carries and when it was asked, "" when p was never asked
// about: the first such label the merger put, whether it is still on or not, else one a maintainer put by
// hand that is still on. byMerger: it is Maku's own question, so a record of it was posted. p's labels are
// GitHub's, not Settle's. Events cut short may hide Maku's: while the audit label is on, or a record is
// there, the count then reads p as unread.
func AskedAudit(ctx context.Context, rc *config.Repository, p PR, canWrite CanWrite) (class string, at time.Time, byMerger bool, err error) {
	last := map[string]string{} // who added each label last
	for _, e := range p.LabelEvents {
		if !e.Removed {
			last[rc.FactoryLabel(e.Label)] = e.Actor
		}
	}
	for _, e := range p.LabelEvents {
		label := rc.FactoryLabel(e.Label)
		name, ok := strings.CutPrefix(label, auditLabelPrefix)
		if !ok || e.Removed {
			continue
		}
		merger := by(e.Actor, rc.Merge.MergerLogin)
		if !merger && (class != "" || !slices.ContainsFunc(p.Labels, func(l Label) bool { return strings.EqualFold(l.Name, label) })) {
			continue
		}
		// A maintainer's counts when its last adder is one too, as the breaker reads it.
		actors := []string{e.Actor}
		if !merger {
			actors = append(actors, last[label])
		}
		ok, err := allTrusted(ctx, rc, actors, canWrite)
		if err != nil {
			return "", time.Time{}, false, err
		}
		if !ok {
			continue
		}
		class, at, byMerger = name, e.At, merger
		if merger {
			break
		}
	}
	return class, at, byMerger, nil
}

func allTrusted(ctx context.Context, rc *config.Repository, logins []string, canWrite CanWrite) (bool, error) {
	for _, l := range logins {
		if ok, err := Trusted(ctx, rc, l, canWrite); err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

// askedAbout are the factory's surviving questions about class, however late they were posted.
func askedAbout(p PR, class, factory string) []AuditRecord {
	var out []AuditRecord
	for _, c := range p.Comments {
		if !by(c.Author.Login, factory) {
			continue
		}
		for _, m := range record.FindAllStringSubmatch(c.Body, -1) {
			if m[2] != class || m[3] != "human" || m[4] != auditReason {
				continue
			}
			r := AuditRecord{Head: m[1]}
			if f := recordChange.FindStringSubmatch(m[0]); f != nil {
				r.Change = f[1]
			}
			out = append(out, r)
		}
	}
	return out
}

// excused is whether one of asked is about the change that merged: asked at the merged commit, since
// Maku asks again only when the change is the same, or about that change.
func excused(asked []AuditRecord, e AuditEnd) (bool, error) {
	if slices.ContainsFunc(asked, func(r AuditRecord) bool { return r.Head == e.Head }) {
		return true, nil
	}
	if !slices.ContainsFunc(asked, func(r AuditRecord) bool { return r.Change != "" }) {
		return false, nil
	}
	change, err := e.Change()
	return change != "" && slices.ContainsFunc(asked, func(r AuditRecord) bool { return r.Change == change }), err
}

// Audit is what became of the question p was asked (PR.Audit).
type Audit struct {
	Class  string
	Result AuditResult
	// At is when the pull request ended.
	At time.Time
	// Records are what was asked, the first one the judged commit.
	Records []AuditRecord
	// ByMerger: Maku asked, so a record was posted.
	ByMerger bool
	// Answerable: merged by somebody whose merge answers, so a record could change what it says.
	Answerable bool
	// Excused: Records is empty, and a question that survives is about the very change that merged: it was
	// asked at the merged commit, or records its change.
	Excused bool
	// TakenBack: the merger or a maintainer called it wrong once it had ended, and the call no longer stands.
	TakenBack bool
}

// AuditSource reads what only an ended audit needs.
type AuditSource interface {
	// ClosedBy is who closed pull request number, and when.
	ClosedBy(ctx context.Context, number int) (login string, at time.Time, err error)
	// Change is the fingerprint of its change (forge.Fingerprint), "" when it is never shown whole.
	Change(ctx context.Context, number int) (string, error)
}

// SettleAudit is p with Audit set, when it ended and was asked about. p's comments are as SettleComments
// leaves them.
func SettleAudit(ctx context.Context, rc *config.Repository, p PR, canWrite CanWrite, factory string, now time.Time, src AuditSource) (PR, error) {
	if !p.merged() && p.State != stateClosed {
		return p, nil
	}
	class, asked, byMerger, err := AskedAudit(ctx, rc, p, canWrite)
	if err != nil || class == "" {
		return p, err
	}
	end := AuditEnd{Merged: p.merged(), Head: p.HeadRefOid, Records: AuditRecords(p, class, factory, asked),
		Change: func() (string, error) { return src.Change(ctx, p.Number) }}
	a := Audit{Class: class, At: p.MergedAt, Records: end.Records, ByMerger: byMerger}
	if end.Merged {
		if p.MergedBy != nil {
			end.By = p.MergedBy.Login
		}
	} else if end.By, a.At, err = src.ClosedBy(ctx, p.Number); err != nil {
		return p, err
	}
	if end.Merged {
		if a.Answerable, err = Trusted(ctx, rc, end.By, canWrite); err != nil {
			return p, err
		}
	}
	if a.ByMerger && a.Answerable && len(a.Records) == 0 {
		if a.Excused, err = excused(askedAbout(p, class, factory), end); err != nil {
			return p, err
		}
	}
	if a.Result, err = AnswerAudit(ctx, rc, canWrite, end); err != nil {
		return p, err
	}
	var evs []LabelEvent
	for _, e := range p.LabelEvents {
		if strings.EqualFold(e.Label, LabelWrong) {
			evs = append(evs, e)
		}
	}
	stands, once, err := CalledWrong(evs, cmp.Or(a.At, p.MergedAt), func(who string) (bool, error) { return Trusted(ctx, rc, who, canWrite) }, factory, now)
	if err != nil {
		return p, err
	}
	a.TakenBack = once && !stands
	p.Audit = &a
	return p, nil
}
