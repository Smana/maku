// SPDX-License-Identifier: Apache-2.0

package rooms

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"testing"

	"github.com/Smana/maku/internal/skills"
	"github.com/Smana/maku/internal/wire"
)

func TestPinSkills(t *testing.T) {
	text := "# alpha\n"
	pin := skills.Pin{Commit: "0123456789abcdef0123456789abcdef01234567", Outcome: skills.OutcomePinned,
		Entries: []skills.Entry{{Name: "alpha", Offered: true, SHA256: skills.SHA256Hex([]byte(text)), Text: text}}}
	req := SkillPinRequest{RoomID: "3buqdlot", RunID: "cf4ato2x", Repository: "Smana/maku", Role: "implementer", Pin: pin}

	t.Run("round-trips the pin and decodes the answer", func(t *testing.T) {
		mux := http.NewServeMux()
		mux.HandleFunc("POST /v1/skills/pin", func(w http.ResponseWriter, r *http.Request) {
			var got SkillPinRequest
			b, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(b, &got); err != nil || got.RoomID != req.RoomID || got.RunID != req.RunID ||
				got.Role != "implementer" || got.Pin.Validate() != nil || got.Pin.Entries[0].Text != text {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = io.WriteString(w, `{"commit":"`+pin.Commit+`","outcome":"pinned","offered":["alpha"]}`)
		})
		out, err := newLessonTestClient(t, mux).PinSkills(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		if out.Commit != pin.Commit || out.Outcome != "pinned" || !slices.Equal(out.Offered, []string{"alpha"}) {
			t.Fatalf("out %+v", out)
		}
	})

	t.Run("a 400 answer is an error", func(t *testing.T) {
		c := newLessonTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(wire.Error{Reason: wire.ReasonBadMessage})
		}))
		if _, err := c.PinSkills(t.Context(), req); err == nil {
			t.Fatal("want an error")
		}
	})

	t.Run("a bad room id is refused before the call", func(t *testing.T) {
		bad := req
		bad.RoomID = "no good"
		if _, err := newLessonTestClient(t, http.NotFoundHandler()).PinSkills(t.Context(), bad); err == nil {
			t.Fatal("want an error")
		}
	})
}
