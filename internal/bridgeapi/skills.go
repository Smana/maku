// SPDX-License-Identifier: Apache-2.0

package bridgeapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/skills"
	"github.com/Smana/maku/internal/store"
	"github.com/Smana/maku/internal/wire"
)

// maxSkillPinBody bounds a pin: 20 offered SKILL.md texts of 32 KiB, their file lists, and the refused.
const maxSkillPinBody = 2 << 20

// SkillPins stores a run's skill pin and reads the repository's stopped skills; *store.Store
// implements it.
type SkillPins interface {
	PinSkills(ctx context.Context, in store.SkillPinInput) (skills.Pin, bool, error)
	StoppedSkills(ctx context.Context, repository string) (map[string]store.SkillStop, error)
}

// pinSkills: POST /v1/skills/pin, the factory alone (skills for task runs). The factory read the
// pin on the default branch when it started the run; the broker refuses an offered skill whose text
// the redactor flags, stores the pin, and on the first store appends skills_pinned to the room.
func (s *Server) pinSkills(w http.ResponseWriter, r *http.Request) {
	p, ok := s.systemAuth(w, r)
	if !ok {
		return
	}
	if s.OutputClient == "" || p.ID != s.OutputClient {
		fail(w, http.StatusForbidden, wire.ReasonNotPermitted)
		return
	}
	release, ok := s.admit(w, p.ID)
	if !ok {
		return
	}
	defer release()
	if s.SkillPins == nil {
		http.NotFound(w, r)
		return
	}
	var in struct {
		RoomID     string     `json:"roomID"`
		RunID      string     `json:"runID"`
		Repository string     `json:"repository"`
		Role       string     `json:"role"`
		Pin        skills.Pin `json:"pin"`
	}
	if !decodeLessonBody(w, r, &in) {
		return
	}
	if !envelope.ValidID(in.RoomID) || !envelope.ValidID(in.RunID) || !validLessonRepo(in.Repository) ||
		!slices.Contains(skills.RunRoles, in.Role) || in.Pin.Validate() != nil {
		fail(w, http.StatusBadRequest, wire.ReasonBadMessage)
		return
	}
	pin, err := s.withoutSecrets(r.Context(), in.Pin)
	if err != nil {
		s.log().Error("pin skills: redact", "room", logSafe(in.RoomID), "run", logSafe(in.RunID), errAttr(err))
		fail(w, http.StatusServiceUnavailable, wire.ReasonLogUnavailable)
		return
	}
	if pin, err = s.withoutStopped(r.Context(), in.Repository, pin); err != nil {
		s.log().Error("pin skills: stops", "room", logSafe(in.RoomID), "run", logSafe(in.RunID), errAttr(err))
		fail(w, http.StatusServiceUnavailable, wire.ReasonLogUnavailable)
		return
	}
	stored, inserted, err := s.SkillPins.PinSkills(r.Context(), store.SkillPinInput{RunID: in.RunID, RoomID: in.RoomID,
		Repository: in.Repository, Role: in.Role, Pin: pin})
	if err != nil {
		s.logFailure(w, err, "pin skills", "room", logSafe(in.RoomID), "run", logSafe(in.RunID))
		return
	}
	// Always append: the origin key dedupes, so a retry after a failed append fills the gap.
	if err := s.appendPinned(r.Context(), in.RoomID, in.RunID, in.Role, stored); err != nil {
		s.logFailure(w, err, "pin skills: room message", "room", logSafe(in.RoomID), "run", logSafe(in.RunID))
		return
	}
	if inserted && s.Metrics != nil {
		s.Metrics.SkillPin(r.Context(), stored.Outcome)
	}
	out := struct {
		Commit  string   `json:"commit"`
		Outcome string   `json:"outcome"`
		Offered []string `json:"offered"`
	}{Commit: stored.Commit, Outcome: stored.Outcome, Offered: []string{}}
	for _, e := range stored.Offered() {
		out.Offered = append(out.Offered, e.Name)
	}
	reply(w, http.StatusOK, out)
}

// stoppedSkills: GET /v1/skills/stopped?repository=<owner/name>, the factory alone (D34). The names
// of the repository's stopped skills, sorted, so the scoper's brief leaves them out as the pin does;
// never a reason or an actor. More than skills.MaxStopped is an error, never a cut list: the factory
// then lists no skill at all.
func (s *Server) stoppedSkills(w http.ResponseWriter, r *http.Request) {
	_, release, ok := s.outputCaller(w, r, s.SkillPins != nil)
	if !ok {
		return
	}
	defer release()
	repo := r.URL.Query().Get("repository")
	if !validLessonRepo(repo) {
		fail(w, http.StatusBadRequest, wire.ReasonBadMessage)
		return
	}
	stops, err := s.SkillPins.StoppedSkills(r.Context(), repo)
	if err == nil && len(stops) > skills.MaxStopped {
		err = fmt.Errorf("%d stopped skills, over %d", len(stops), skills.MaxStopped)
	}
	if err != nil {
		s.log().Error("stopped skills", errAttr(err))
		fail(w, http.StatusServiceUnavailable, wire.ReasonLogUnavailable)
		return
	}
	names := make([]string, 0, len(stops))
	for n := range stops {
		if skills.ValidName(n) { // any other could match no offered skill
			names = append(names, n)
		}
	}
	slices.Sort(names)
	reply(w, http.StatusOK, map[string][]string{"stopped": names})
}

// withoutSecrets refuses, as secret_found, every skill whose description or SKILL.md the redactor
// flags, offered or not, and clears both from the entry: nothing unredacted is stored. A pin left
// with nothing offered becomes empty. Fails closed when no redactor is configured.
func (s *Server) withoutSecrets(ctx context.Context, p skills.Pin) (skills.Pin, error) {
	if s.Redactor == nil {
		return skills.Pin{}, errors.New("pin skills: redactor is not configured")
	}
	flagged := func(text string) (bool, error) {
		if text == "" {
			return false, nil
		}
		raw, err := json.Marshal(map[string]string{"text": text})
		if err != nil {
			return false, err
		}
		_, found, err := s.Redactor.Payload(ctx, raw)
		return len(found) > 0, err
	}
	p.Entries = slices.Clone(p.Entries)
	offered := 0
	for i, e := range p.Entries {
		bad, err := flagged(e.Description)
		if err == nil && !bad && e.Offered {
			bad, err = flagged(e.Text)
		}
		if err != nil {
			return skills.Pin{}, err
		}
		switch {
		case bad:
			p.Entries[i] = skills.Entry{Name: e.Name, Refusal: skills.RefusedSecret}
		case e.Offered:
			offered++
		}
	}
	if offered == 0 && p.Outcome == skills.OutcomePinned {
		p.Outcome = skills.OutcomeEmpty
	}
	return p, nil
}

// withoutStopped refuses, as stopped, every offered skill a maintainer stopped in repository
// (D19): the run neither lists nor extracts it, and skills_pinned names it refused. Deny-only: it
// never offers a skill the factory did not. A pin left with nothing offered becomes empty.
func (s *Server) withoutStopped(ctx context.Context, repository string, p skills.Pin) (skills.Pin, error) {
	stops, err := s.SkillPins.StoppedSkills(ctx, repository)
	if err != nil {
		return skills.Pin{}, err
	}
	if len(stops) == 0 {
		return p, nil
	}
	p.Entries = slices.Clone(p.Entries)
	offered := 0
	for i, e := range p.Entries {
		if _, stopped := stops[e.Name]; stopped && e.Offered {
			p.Entries[i] = skills.Entry{Name: e.Name, Description: e.Description, Refusal: skills.RefusedStopped}
			continue
		}
		if e.Offered {
			offered++
		}
	}
	if offered == 0 && p.Outcome == skills.OutcomePinned {
		p.Outcome = skills.OutcomeEmpty
	}
	return p, nil
}

// appendPinned writes the run's skills_pinned message: names and codes, by the broker's origin, at
// client seq 1, so a retried call appends nothing twice.
func (s *Server) appendPinned(ctx context.Context, room, run, role string, p skills.Pin) error {
	rec := envelope.SkillRecord{Commit: p.Commit, Role: role, Outcome: p.Outcome}
	for _, e := range p.Entries {
		if e.Offered {
			rec.Offered = append(rec.Offered, e.Name)
		} else {
			rec.Refused = append(rec.Refused, envelope.SkillRefusal{Name: e.Name, Code: e.Refusal})
		}
	}
	if err := rec.Validate(envelope.KindSkillsPinned); err != nil {
		return err
	}
	_, _, err := s.Log.Append(ctx, envelope.Draft{RoomID: room, RunID: run,
		Actor: envelope.Actor{Kind: envelope.ActorSystem, ID: envelope.BrokerActor},
		Type:  envelope.Message, Origin: envelope.OriginBroker, OriginClient: "broker:skills:" + run, OriginSeq: 1,
		Payload: envelope.Must(envelope.MessagePayload{Kind: envelope.KindSkillsPinned, Delivery: envelope.DeliveryNone,
			Text: pinnedText(rec), Skill: &rec})})
	return err
}

// pinnedText is the room's line for a pin: names, a short commit and codes, all from closed shapes.
func pinnedText(rec envelope.SkillRecord) string {
	short := rec.Commit
	if len(short) > 7 {
		short = short[:7]
	}
	switch {
	case rec.Outcome == skills.OutcomeUnavailable:
		return fmt.Sprintf("Skills for this %s run: unavailable (the default branch could not be read). It runs without skills.", rec.Role)
	case len(rec.Offered) == 0 && len(rec.Refused) == 0:
		return fmt.Sprintf("Skills for this %s run: none marked at %s.", rec.Role, short)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Skills for this %s run, from %s: ", rec.Role, short)
	if len(rec.Offered) > 0 {
		b.WriteString("offered " + strings.Join(rec.Offered, ", "))
	} else {
		b.WriteString("none offered")
	}
	if len(rec.Refused) > 0 {
		parts := make([]string, 0, len(rec.Refused))
		for _, x := range rec.Refused {
			parts = append(parts, x.Name+" ("+x.Code+")")
		}
		b.WriteString("; not offered " + strings.Join(parts, ", "))
	}
	b.WriteString(".")
	return b.String()
}
