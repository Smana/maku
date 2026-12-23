// SPDX-License-Identifier: Apache-2.0

package evidence

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Smana/maku/internal/factory/config"
)

// Only a maintainer or the merger App can add, remove or excuse a wrong call. Anyone else with write
// access, an agent's run included, can label a merged pull request, rewrite its text or dismiss a
// review: none of it changes anything, in either direction. This file is the one place with that rule;
// the breaker and the promotion count both read GitHub through it.

// LabelEvent is one time a label was added or removed, and by whom.
type LabelEvent struct {
	Actor   string
	Label   string
	At      time.Time
	Removed bool
}

// BodyVersion is a pull request's text as one edit left it. Gone: GitHub no longer has the text.
type BodyVersion struct {
	At     time.Time
	Editor string
	Text   string
	Gone   bool
}

// CanWrite is whether login can write to repository.
type CanWrite func(ctx context.Context, repository, login string) (bool, error)

// Trusted is whether by may add, remove or excuse a wrong call on rc: the merger App, or a login that is
// both in rc's maintainers list and able to write to rc now. Either alone is not enough. An error is a
// permission that could not be read: the caller must then decide nothing, never that there is no wrong
// call. A nil canWrite can verify no maintainer, so it trusts none.
func Trusted(ctx context.Context, rc *config.Repository, by string, canWrite CanWrite) (bool, error) {
	if by != "" && strings.EqualFold(by, rc.Merge.MergerLogin) {
		return true, nil
	}
	if !rc.IsMaintainer(by) || canWrite == nil {
		return false, nil
	}
	return canWrite(ctx, rc.Name, by)
}

// TrustedLabel is what the newest Trusted event of label says: held, it is on, since at. decided is
// false when evs, oldest first, has no such event: then only others touched it.
func TrustedLabel(ctx context.Context, rc *config.Repository, evs []LabelEvent, label string, canWrite CanWrite) (held, decided bool, at time.Time, err error) {
	for _, e := range slices.Backward(evs) {
		if !strings.EqualFold(e.Label, label) {
			continue
		}
		ok, err := Trusted(ctx, rc, e.Actor, canWrite)
		if err != nil {
			return false, false, time.Time{}, err
		}
		if ok {
			return !e.Removed, true, e.At, nil
		}
	}
	return false, false, time.Time{}, nil
}

// factoryLabels are the labels the evidence reads: every one starts so.
const factoryLabels = "factory/"

// settleLabels are now with each factory label, as rc spells it, as its Trusted events leave it, whoever touched it
// since. cut: older events are unread, so a label they may have decided keeps what counts against a
// policy and loses what excuses it.
func settleLabels(ctx context.Context, rc *config.Repository, now []Label, evs []LabelEvent, cut bool, canWrite CanWrite) ([]Label, error) {
	var out []Label
	var names []string
	for _, l := range now {
		if strings.EqualFold(l.Name, LabelWrong) {
			continue // settleWrong's
		}
		if name := rc.FactoryLabel(l.Name); strings.HasPrefix(name, factoryLabels) {
			names = append(names, name)
		} else {
			out = append(out, l)
		}
	}
	on := len(names) // names[:on] are on it now
	for _, e := range evs {
		if name := rc.FactoryLabel(e.Label); strings.HasPrefix(name, factoryLabels) && name != LabelWrong {
			names = append(names, name)
		}
	}
	seen := map[string]bool{}
	for i, name := range names {
		if seen[name] {
			continue
		}
		seen[name] = true
		held, decided, at, err := TrustedLabel(ctx, rc, evs, name, canWrite)
		if err != nil {
			return nil, err
		}
		// factory/audit:<policy> excuses nothing, it only adds a question: unlike the drill and approval
		// labels it needs no exception here, and keeps counting when the history is cut short.
		if !decided && cut {
			held = i < on && name != labelDrill && name != labelApproved
		}
		if held {
			out = append(out, Label{Name: name, At: at})
		}
	}
	return out, nil
}

// settleWrong is p's factory/wrong as WrongStands reads it, not as settleLabels reads the other labels:
// the newest Trusted event does not decide it. Anybody's removal that stands two hours ends a call, and
// the factory's own addition only puts it back. The breaker, the poller and `maku policy wrong` decide
// by the same rule. A cut history keeps one that is on now, since older events may have made it.
func settleWrong(ctx context.Context, rc *config.Repository, p PR, canWrite CanWrite, factory string, now time.Time) (Label, bool, error) {
	var evs []LabelEvent
	for _, e := range p.LabelEvents {
		if strings.EqualFold(e.Label, LabelWrong) {
			evs = append(evs, e)
		}
	}
	at, takenBack, stands, err := WrongStands(evs, func(by string) (bool, error) { return Trusted(ctx, rc, by, canWrite) }, factory, now)
	if err != nil {
		return Label{}, false, err
	}
	if !stands && p.EventsCut && takenBack.IsZero() &&
		slices.ContainsFunc(p.Labels, func(l Label) bool { return strings.EqualFold(l.Name, LabelWrong) }) {
		at, stands = p.MergedAt, true // when it was called is unread
		for _, e := range evs {
			if !e.Removed {
				at = e.At
			}
		}
	}
	return Label{Name: LabelWrong, At: at}, stands, nil
}

// SettleReverts makes each of reverts read as maintainers and the merger left it: its labels, and for
// one edited after its merge by anybody else, the newest text they wrote or that was merged, from
// versions. When that text cannot be read the body is empty and Unread is set: the breaker then counts
// no revert, and the count is not eligible. A permission that cannot be read is an error.
func SettleReverts(ctx context.Context, rc *config.Repository, reverts []Revert, versions func(ctx context.Context, number int) ([]BodyVersion, error), canWrite CanWrite) error {
	for i := range reverts {
		r := &reverts[i]
		ls, err := settleLabels(ctx, rc, r.Labels, r.LabelEvents, r.EventsCut, canWrite)
		if err != nil {
			return err
		}
		r.Labels, r.Unread = ls, r.EventsCut && r.State == stateMerged
		if r.State != stateMerged || !r.EditedAt.After(r.MergedAt) {
			continue
		}
		ok, err := Trusted(ctx, rc, r.Editor, canWrite)
		if err != nil {
			return err
		}
		if ok {
			continue
		}
		vs, err := versions(ctx, r.Number)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		text, found := "", false
		if err == nil {
			if text, found, err = trustedText(ctx, rc, r, vs, canWrite); err != nil {
				return err
			}
		}
		r.Body, r.Unread = text, r.Unread || !found
	}
	return nil
}

// trustedText is the newest text of r that was merged, or written since by someone Trusted; false when
// vs no longer holds it.
func trustedText(ctx context.Context, rc *config.Repository, r *Revert, vs []BodyVersion, canWrite CanWrite) (string, bool, error) {
	return newestText(vs, func(v BodyVersion) (bool, error) {
		if !v.At.After(r.MergedAt) {
			return true, nil
		}
		return Trusted(ctx, rc, v.Editor, canWrite)
	})
}

// newestText is the newest of vs that counts; false when none does, or GitHub no longer has its text.
func newestText(vs []BodyVersion, counts func(BodyVersion) (bool, error)) (string, bool, error) {
	slices.SortStableFunc(vs, func(a, b BodyVersion) int { return b.At.Compare(a.At) }) // newest first
	for _, v := range vs {
		ok, err := counts(v)
		if err != nil {
			return "", false, err
		}
		if ok && v.Gone {
			return "", false, nil
		}
		if ok {
			return v.Text, true, nil
		}
	}
	return "", false, nil
}

// SettleComments is p with each comment of the factory as the factory last wrote it: anyone with write
// access, an agent's run included, can edit one, and a record written there is nobody's decision. versions
// is read only for one whose last editor is somebody else, a maintainer included. When it no longer holds
// what the factory wrote, the comment is Unread, with no text, and p.CommentsCut is set. The only error is
// ctx's.
func SettleComments(ctx context.Context, p PR, factory string, versions func(ctx context.Context, node string) ([]BodyVersion, error)) (PR, error) {
	p.Comments = slices.Clone(p.Comments)
	for i := range p.Comments {
		c := &p.Comments[i]
		if factory == "" || c.EditedAt.IsZero() || !by(c.Author.Login, factory) || by(c.Editor, factory) {
			continue
		}
		vs, err := versions(ctx, c.Node)
		if ctx.Err() != nil {
			return PR{}, ctx.Err()
		}
		text, found := "", false
		if err == nil {
			text, found, _ = newestText(vs, func(v BodyVersion) (bool, error) { return by(v.Editor, factory), nil })
		}
		c.Body, c.Unread = text, !found
		p.CommentsCut = p.CommentsCut || c.Unread
	}
	return p, nil
}

// settled is a Source whose pull requests read as maintainers and the merger left them: their labels,
// and their requests for changes, which only such a dismissal withdraws. The factory's comments read as it
// left them.
type settled struct {
	Source
	rc       *config.Repository
	canWrite CanWrite
	factory  string // the factory App's login
	now      time.Time
}

func (s settled) MergedRecords(ctx context.Context, filter string) ([]PR, error) {
	prs, err := s.Source.MergedRecords(ctx, filter)
	if err != nil {
		return nil, err
	}
	return s.settle(ctx, prs)
}

func (s settled) UnmergedRecords(ctx context.Context, filter string) ([]PR, error) {
	prs, err := s.Source.UnmergedRecords(ctx, filter)
	if err != nil {
		return nil, err
	}
	return s.settle(ctx, prs)
}

func (s settled) Record(ctx context.Context, number int) (PR, error) {
	p, err := s.Source.Record(ctx, number)
	if err != nil {
		return PR{}, err
	}
	return s.one(ctx, p)
}

func (s settled) settle(ctx context.Context, prs []PR) ([]PR, error) {
	out := make([]PR, 0, len(prs))
	for _, p := range prs {
		p, err := s.one(ctx, p)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func (s settled) one(ctx context.Context, p PR) (PR, error) {
	p, err := SettleComments(ctx, p, s.factory, s.CommentVersions)
	if err != nil {
		return PR{}, err
	}
	if p, err = SettleAudit(ctx, s.rc, p, s.canWrite, s.factory, s.now, s.Source); err != nil {
		return PR{}, err
	}
	return Settle(ctx, s.rc, p, s.canWrite, s.factory, s.now)
}

// Settle is p as maintainers and the merger left it: its factory labels, and its requests for changes
// without those one of them dismissed. factory is the factory App's login and now is when it is read:
// factory/wrong's rule needs both.
func Settle(ctx context.Context, rc *config.Repository, p PR, canWrite CanWrite, factory string, now time.Time) (PR, error) {
	wrong, stands, err := settleWrong(ctx, rc, p, canWrite, factory, now)
	if err != nil {
		return PR{}, err
	}
	if p.Labels, err = settleLabels(ctx, rc, p.Labels, p.LabelEvents, p.EventsCut, canWrite); err != nil {
		return PR{}, err
	}
	if stands {
		p.Labels = append(p.Labels, wrong)
	}
	var standing []Request
	for _, r := range p.Requests {
		if r.Dismissed {
			ok, err := Trusted(ctx, rc, r.DismissedBy, canWrite)
			if err != nil {
				return PR{}, err
			}
			if ok {
				continue
			}
		}
		standing = append(standing, r)
	}
	p.Requests = standing
	return p, nil
}

var narratedFollowUp = regexp.MustCompile(`(?m)^<!-- agent-factory scope=[^ ]* event=follow-up-([0-9]+) -->`)

// NarratedFollowUps are the pull requests the factory's comments on p call a follow-up of it: a search
// by label finds none whose label somebody removed.
func NarratedFollowUps(p PR, factory string) []int {
	var out []int
	for _, c := range own(p, factory, narratedFollowUp) {
		n, err := strconv.Atoi(narratedFollowUp.FindStringSubmatch(c.Body)[1])
		if err == nil && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}
