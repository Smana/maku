// SPDX-License-Identifier: Apache-2.0

package bridgeapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/skills"
	"github.com/Smana/maku/internal/store"
	"github.com/Smana/maku/internal/wire"
)

// fakeSkillPins records the input and answers as the store does: the first pin wins.
type fakeSkillPins struct {
	got      []store.SkillPinInput
	pins     map[string]skills.Pin
	stopped  map[string]store.SkillStop
	stopsErr error
}

func (f *fakeSkillPins) StoppedSkills(context.Context, string) (map[string]store.SkillStop, error) {
	return f.stopped, f.stopsErr
}

func (f *fakeSkillPins) PinSkills(_ context.Context, in store.SkillPinInput) (skills.Pin, bool, error) {
	f.got = append(f.got, in)
	if p, ok := f.pins[in.RunID]; ok {
		return p, false, nil
	}
	if f.pins == nil {
		f.pins = map[string]skills.Pin{}
	}
	stored := in.Pin
	stored.Entries = slices.Clone(in.Pin.Entries)
	for i := range stored.Entries {
		stored.Entries[i].Text = ""
	}
	f.pins[in.RunID] = stored
	return stored, true, nil
}

// secretRedactor flags any payload holding SECRET.
type secretRedactor struct{}

func (secretRedactor) Payload(_ context.Context, raw json.RawMessage) (json.RawMessage, []string, error) {
	if bytes.Contains(raw, []byte("SECRET")) {
		return raw, []string{"generic-api-key"}, nil
	}
	return raw, nil, nil
}

const pinCommit = "0123456789abcdef0123456789abcdef01234567"

func offeredEntry(name, text string) skills.Entry {
	return skills.Entry{Name: name, Description: name + " skill", Offered: true, SHA256: skills.SHA256Hex([]byte(text)), Text: text}
}

func pinBody(pin skills.Pin) map[string]any {
	return map[string]any{"roomID": room, "runID": runA, "repository": "Smana/maku", "role": "implementer", "pin": pin}
}

func TestPinSkillsRoute(t *testing.T) {
	const bodyA, bodyB = "# alpha\nDo the alpha thing.\n", "# beta\nDo the beta thing.\n"
	pin := skills.Pin{Commit: pinCommit, Outcome: skills.OutcomePinned, Entries: []skills.Entry{
		offeredEntry("alpha", bodyA), offeredEntry("beta", bodyB),
		{Name: "gamma", Refusal: skills.RefusedRoles},
	}}
	setup := func(t *testing.T) (http.Handler, *memLog, *fakeSkillPins) {
		t.Helper()
		s, log, _ := newServer(t)
		s.OutputClient = factory
		s.Redactor = secretRedactor{}
		f := &fakeSkillPins{}
		s.SkillPins = f
		return s.Routes(), log, f
	}
	noText := func(t *testing.T, log *memLog, texts ...string) {
		t.Helper()
		for _, e := range log.stored() {
			for _, x := range texts {
				if strings.Contains(string(e.Payload), x) {
					t.Fatalf("payload holds SKILL.md text %q: %s", x, e.Payload)
				}
			}
		}
	}

	t.Run("pins two offered and one refused, appends one message", func(t *testing.T) {
		h, log, f := setup(t)
		rec := call(t, h, http.MethodPost, "/v1/skills/pin", "sys:"+factory, pinBody(pin))
		if rec.Code != http.StatusOK {
			t.Fatalf("code %d: %s", rec.Code, rec.Body)
		}
		var out struct {
			Commit, Outcome string
			Offered         []string
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if out.Commit != pinCommit || out.Outcome != "pinned" || !slices.Equal(out.Offered, []string{"alpha", "beta"}) {
			t.Fatalf("reply %+v", out)
		}
		if len(f.got) != 1 || f.got[0].Repository != "Smana/maku" || f.got[0].Role != "implementer" {
			t.Fatalf("stored %+v", f.got)
		}
		evs := log.stored()
		if len(evs) != 1 {
			t.Fatalf("%d events", len(evs))
		}
		e := evs[0]
		if e.Type != envelope.Message || e.Actor != (envelope.Actor{Kind: envelope.ActorSystem, ID: envelope.BrokerActor}) ||
			e.Origin != envelope.OriginBroker || e.RunID != runA {
			t.Fatalf("event %+v", e)
		}
		var mp envelope.MessagePayload
		if err := json.Unmarshal(e.Payload, &mp); err != nil {
			t.Fatal(err)
		}
		if mp.Kind != envelope.KindSkillsPinned || mp.Skill == nil || !slices.Equal(mp.Skill.Offered, []string{"alpha", "beta"}) ||
			len(mp.Skill.Refused) != 1 || mp.Skill.Refused[0] != (envelope.SkillRefusal{Name: "gamma", Code: skills.RefusedRoles}) {
			t.Fatalf("payload %s", e.Payload)
		}
		for _, n := range []string{"alpha", "beta", "gamma"} {
			if !strings.Contains(mp.Text, n) {
				t.Fatalf("text %q misses %s", mp.Text, n)
			}
		}
		noText(t, log, bodyA, bodyB)
		if k := log.keys[room+"/broker:skills:"+runA+"/1"]; k != 1 {
			t.Fatalf("origin client key %v", log.keys)
		}
	})

	t.Run("the same run again answers the first pin and appends nothing", func(t *testing.T) {
		h, log, _ := setup(t)
		call(t, h, http.MethodPost, "/v1/skills/pin", "sys:"+factory, pinBody(pin))
		other := skills.Pin{Commit: strings.Repeat("a", 40), Outcome: skills.OutcomePinned, Entries: []skills.Entry{offeredEntry("delta", "x")}}
		rec := call(t, h, http.MethodPost, "/v1/skills/pin", "sys:"+factory, pinBody(other))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), pinCommit) || strings.Contains(rec.Body.String(), "delta") {
			t.Fatalf("code %d: %s", rec.Code, rec.Body)
		}
		if n := len(log.stored()); n != 1 {
			t.Fatalf("%d events", n)
		}
	})

	t.Run("a flagged text is refused as secret_found", func(t *testing.T) {
		h, log, f := setup(t)
		leaky := skills.Pin{Commit: pinCommit, Outcome: skills.OutcomePinned, Entries: []skills.Entry{
			offeredEntry("alpha", bodyA), offeredEntry("leaky", "token SECRET here")}}
		rec := call(t, h, http.MethodPost, "/v1/skills/pin", "sys:"+factory, pinBody(leaky))
		if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "leaky") {
			t.Fatalf("code %d: %s", rec.Code, rec.Body)
		}
		got := f.got[0].Pin.Entries[1]
		if got.Name != "leaky" || got.Offered || got.Refusal != skills.RefusedSecret || got.Text != "" || got.SHA256 != "" {
			t.Fatalf("entry %+v", got)
		}
		if !f.got[0].Pin.Entries[0].Offered {
			t.Fatalf("alpha should stay offered")
		}
		noText(t, log, "SECRET", bodyA)
	})

	t.Run("every skill flagged makes the pin empty", func(t *testing.T) {
		h, _, f := setup(t)
		leaky := skills.Pin{Commit: pinCommit, Outcome: skills.OutcomePinned, Entries: []skills.Entry{offeredEntry("leaky", "SECRET")}}
		rec := call(t, h, http.MethodPost, "/v1/skills/pin", "sys:"+factory, pinBody(leaky))
		if rec.Code != http.StatusOK || f.got[0].Pin.Outcome != skills.OutcomeEmpty {
			t.Fatalf("code %d: %s %+v", rec.Code, rec.Body, f.got)
		}
	})

	t.Run("a principal other than the factory is not permitted", func(t *testing.T) {
		h, log, f := setup(t)
		rec := call(t, h, http.MethodPost, "/v1/skills/pin", "sys:system:other", pinBody(pin))
		if rec.Code != http.StatusForbidden || reason(t, rec) != "not_permitted" || len(f.got) != 0 || len(log.stored()) != 0 {
			t.Fatalf("code %d: %s", rec.Code, rec.Body)
		}
	})

	t.Run("a bad pin, room, role or field is bad_message", func(t *testing.T) {
		bad := pin
		bad.Entries = slices.Clone(pin.Entries)
		bad.Entries[0].SHA256 = strings.Repeat("0", 64)
		badRoom := pinBody(pin)
		badRoom["roomID"] = "NOT AN ID"
		badRole := pinBody(pin)
		badRole["role"] = "judge"
		extra := pinBody(pin)
		extra["extra"] = true
		for name, body := range map[string]map[string]any{"hash mismatch": pinBody(bad), "room": badRoom, "role": badRole, "unknown field": extra} {
			t.Run(name, func(t *testing.T) {
				h, log, f := setup(t)
				rec := call(t, h, http.MethodPost, "/v1/skills/pin", "sys:"+factory, body)
				if rec.Code != http.StatusBadRequest || reason(t, rec) != "bad_message" || len(f.got) != 0 || len(log.stored()) != 0 {
					t.Fatalf("code %d: %s", rec.Code, rec.Body)
				}
			})
		}
	})

	t.Run("no store serves 404", func(t *testing.T) {
		s, _, _ := newServer(t)
		s.OutputClient = factory
		rec := call(t, s.Routes(), http.MethodPost, "/v1/skills/pin", "sys:"+factory, pinBody(pin))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("code %d", rec.Code)
		}
	})

	t.Run("a flagged description is cleared and the entry refused", func(t *testing.T) {
		for name, e := range map[string]skills.Entry{
			"offered": {Name: "leaky", Description: "uses SECRET", Offered: true, SHA256: skills.SHA256Hex([]byte("ok")), Text: "ok"},
			"refused": {Name: "leaky", Description: "uses SECRET", Refusal: skills.RefusedRoles},
		} {
			t.Run(name, func(t *testing.T) {
				h, log, f := setup(t)
				p := skills.Pin{Commit: pinCommit, Outcome: skills.OutcomePinned, Entries: []skills.Entry{offeredEntry("alpha", bodyA), e}}
				rec := call(t, h, http.MethodPost, "/v1/skills/pin", "sys:"+factory, pinBody(p))
				if rec.Code != http.StatusOK {
					t.Fatalf("code %d: %s", rec.Code, rec.Body)
				}
				got := f.got[0].Pin.Entries[1]
				if got.Description != "" || got.Text != "" || got.Offered || got.Refusal != skills.RefusedSecret {
					t.Fatalf("entry %+v", got)
				}
				noText(t, log, "SECRET")
			})
		}
	})

	t.Run("a failed append is retried into exactly one event", func(t *testing.T) {
		h, log, _ := setup(t)
		log.refuse = func(envelope.Draft) error { return errors.New("down") }
		rec := call(t, h, http.MethodPost, "/v1/skills/pin", "sys:"+factory, pinBody(pin))
		if rec.Code != http.StatusServiceUnavailable || len(log.stored()) != 0 {
			t.Fatalf("code %d: %s", rec.Code, rec.Body)
		}
		log.refuse = nil
		rec = call(t, h, http.MethodPost, "/v1/skills/pin", "sys:"+factory, pinBody(pin))
		if rec.Code != http.StatusOK || len(log.stored()) != 1 {
			t.Fatalf("code %d: %s, %d events", rec.Code, rec.Body, len(log.stored()))
		}
		call(t, h, http.MethodPost, "/v1/skills/pin", "sys:"+factory, pinBody(pin))
		if n := len(log.stored()); n != 1 {
			t.Fatalf("%d events", n)
		}
	})

	t.Run("an unknown room is 404 no_room", func(t *testing.T) {
		h, _, _ := setup(t)
		pb := pinBody(pin)
		pb["roomID"] = "zzzzzzzz"
		rec := call(t, h, http.MethodPost, "/v1/skills/pin", "sys:"+factory, pb)
		if rec.Code != http.StatusNotFound || reason(t, rec) != "no_room" {
			t.Fatalf("code %d: %s", rec.Code, rec.Body)
		}
	})

	t.Run("a nil redactor fails closed", func(t *testing.T) {
		s, log, _ := newServer(t)
		s.OutputClient = factory
		s.Redactor = nil
		f := &fakeSkillPins{}
		s.SkillPins = f
		rec := call(t, s.Routes(), http.MethodPost, "/v1/skills/pin", "sys:"+factory, pinBody(pin))
		if rec.Code != http.StatusServiceUnavailable || reason(t, rec) != wire.ReasonLogUnavailable || len(f.got) != 0 || len(log.stored()) != 0 {
			t.Fatalf("code %d %s, stored %d, events %d", rec.Code, rec.Body, len(f.got), len(log.stored()))
		}
	})
}

func TestPinSkillsRefusesStoppedSkills(t *testing.T) {
	pin := skills.Pin{Commit: pinCommit, Outcome: skills.OutcomePinned, Entries: []skills.Entry{
		offeredEntry("alpha", "# alpha\n"), offeredEntry("beta", "# beta\n"),
	}}
	setup := func(t *testing.T, f *fakeSkillPins) (http.Handler, *memLog) {
		t.Helper()
		s, log, _ := newServer(t)
		s.OutputClient = factory
		s.SkillPins = f
		return s.Routes(), log
	}
	reply := func(t *testing.T, rec *httptest.ResponseRecorder) (out struct {
		Outcome string
		Offered []string
	}) {
		t.Helper()
		if rec.Code != http.StatusOK {
			t.Fatalf("code %d: %s", rec.Code, rec.Body)
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	t.Run("a stopped skill is pinned refused and named so in the room", func(t *testing.T) {
		f := &fakeSkillPins{stopped: map[string]store.SkillStop{"beta": {Name: "beta", State: "stopped"}}}
		h, log := setup(t, f)
		out := reply(t, call(t, h, http.MethodPost, "/v1/skills/pin", "sys:"+factory, pinBody(pin)))
		if out.Outcome != skills.OutcomePinned || !slices.Equal(out.Offered, []string{"alpha"}) {
			t.Fatalf("reply %+v", out)
		}
		beta := f.got[0].Pin.Entries[1]
		if beta.Name != "beta" || beta.Offered || beta.Refusal != skills.RefusedStopped || beta.Text != "" || beta.SHA256 != "" {
			t.Fatalf("stored beta %+v", beta)
		}
		var mp envelope.MessagePayload
		if err := json.Unmarshal(log.stored()[0].Payload, &mp); err != nil {
			t.Fatal(err)
		}
		if len(mp.Skill.Refused) != 1 || mp.Skill.Refused[0] != (envelope.SkillRefusal{Name: "beta", Code: skills.RefusedStopped}) {
			t.Fatalf("payload %+v", mp.Skill)
		}
	})

	t.Run("every offered skill stopped leaves an empty pin", func(t *testing.T) {
		f := &fakeSkillPins{stopped: map[string]store.SkillStop{"alpha": {Name: "alpha"}, "beta": {Name: "beta"}}}
		h, _ := setup(t, f)
		if out := reply(t, call(t, h, http.MethodPost, "/v1/skills/pin", "sys:"+factory, pinBody(pin))); out.Outcome != skills.OutcomeEmpty || len(out.Offered) != 0 {
			t.Fatalf("reply %+v", out)
		}
	})

	t.Run("an unreadable stop list refuses the pin", func(t *testing.T) {
		f := &fakeSkillPins{stopsErr: errors.New("db down")}
		h, log := setup(t, f)
		if rec := call(t, h, http.MethodPost, "/v1/skills/pin", "sys:"+factory, pinBody(pin)); rec.Code != http.StatusServiceUnavailable || len(f.got) != 0 || len(log.stored()) != 0 {
			t.Fatalf("code %d, stored %d, events %d", rec.Code, len(f.got), len(log.stored()))
		}
	})
}

// D34: the factory reads a repository's stopped skill names so the scoper's brief leaves them out.
// The route is the factory's alone, names only, sorted and bounded.
func TestStoppedSkillsRoute(t *testing.T) {
	const path = "/v1/skills/stopped?repository=Smana/maku"
	many := map[string]store.SkillStop{}
	for i := range skills.MaxStopped + 1 {
		n := fmt.Sprintf("skill-%03d", i)
		many[n] = store.SkillStop{Name: n}
	}
	for name, c := range map[string]struct {
		f      *fakeSkillPins
		path   string
		token  string
		code   int
		reason string
		want   []string
	}{
		"the factory reads names, sorted": {f: &fakeSkillPins{stopped: map[string]store.SkillStop{
			"beta": {Name: "beta", Reason: "SECRET reason"}, "alpha": {Name: "alpha"}}},
			path: path, token: "sys:" + factory, code: http.StatusOK, want: []string{"alpha", "beta"}},
		"none stopped is an empty list": {f: &fakeSkillPins{}, path: path, token: "sys:" + factory, code: http.StatusOK, want: []string{}},
		"a stored name that is not a skill name is left out": {f: &fakeSkillPins{stopped: map[string]store.SkillStop{
			"Bad Name": {Name: "Bad Name"}, "alpha": {Name: "alpha"}}}, path: path, token: "sys:" + factory, code: http.StatusOK, want: []string{"alpha"}},
		"another system is refused":    {f: &fakeSkillPins{}, path: path, token: "sys:system:triage", code: http.StatusForbidden, reason: wire.ReasonNotPermitted},
		"the broker itself is refused": {f: &fakeSkillPins{}, path: path, token: "sys:system:broker", code: http.StatusForbidden, reason: wire.ReasonNotPermitted},
		"a run is refused":             {f: &fakeSkillPins{}, path: path, token: "run:" + runA, code: http.StatusUnauthorized, reason: wire.ReasonUnauthenticated},
		"no token is refused":          {f: &fakeSkillPins{}, path: path, code: http.StatusUnauthorized, reason: wire.ReasonUnauthenticated},
		"a bad repository": {f: &fakeSkillPins{}, path: "/v1/skills/stopped?repository=not-a-repo", token: "sys:" + factory,
			code: http.StatusBadRequest, reason: wire.ReasonBadMessage},
		"no repository": {f: &fakeSkillPins{}, path: "/v1/skills/stopped", token: "sys:" + factory, code: http.StatusBadRequest, reason: wire.ReasonBadMessage},
		"an unreadable stop list is 503": {f: &fakeSkillPins{stopsErr: errors.New("db down")}, path: path, token: "sys:" + factory,
			code: http.StatusServiceUnavailable, reason: wire.ReasonLogUnavailable},
		"more stops than the bound is 503, never a cut list": {f: &fakeSkillPins{stopped: many}, path: path, token: "sys:" + factory,
			code: http.StatusServiceUnavailable, reason: wire.ReasonLogUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			s, _, _ := newServer(t)
			s.OutputClient = factory
			s.SkillPins = c.f
			rec := call(t, s.Routes(), http.MethodGet, c.path, c.token, nil)
			if rec.Code != c.code {
				t.Fatalf("code %d: %s", rec.Code, rec.Body)
			}
			if c.code != http.StatusOK {
				if got := reason(t, rec); got != c.reason {
					t.Fatalf("reason %q, want %q", got, c.reason)
				}
				return
			}
			if strings.Contains(rec.Body.String(), "SECRET") {
				t.Fatalf("a stop reason left the broker: %s", rec.Body)
			}
			var out struct {
				Stopped []string `json:"stopped"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
			if out.Stopped == nil || !slices.Equal(out.Stopped, c.want) {
				t.Fatalf("stopped %#v, want %#v", out.Stopped, c.want)
			}
		})
	}
	t.Run("a broker with no skill store refuses", func(t *testing.T) {
		s, _, _ := newServer(t)
		s.OutputClient = factory
		if rec := call(t, s.Routes(), http.MethodGet, path, "sys:"+factory, nil); rec.Code != http.StatusForbidden {
			t.Fatalf("code %d", rec.Code)
		}
	})
}
