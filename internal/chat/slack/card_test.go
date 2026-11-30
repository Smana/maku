// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/intent"
	"github.com/Smana/maku/internal/webhook"
)

// decideView is the projector's decision for e on an install whose clicks are signed: the card with
// its decide buttons.
func decideView(e webhook.Event) chat.Card {
	return chat.DecisionCard(e, chat.TransportEvents, false, "https://rooms.example")
}

// cardValue is a decide button's value for an approval and branch of cardRoom, as the projector
// writes it.
func cardValue(approvalID, branch string) string {
	b, _ := json.Marshal(chat.ConfirmPayload{Room: cardRoom, Approval: approvalID, Branch: branch})
	return string(b)
}

// inJSON is s as it sits inside an encoded JSON string, without the quotes.
func inJSON(s string) string {
	b, _ := json.Marshal(s)
	return strings.Trim(string(b), `"`)
}

// HR28: a digest-bound approval's card adds the short digest and the protected paths, at most ten
// then "and N more", each escaped; the button value is unchanged.
func TestCardDigestFields(t *testing.T) {
	d := strings.Repeat("ab", 32)
	e := webhook.Event{Room: "aaaaaaaa", Repo: "Smana/ai-native-ref", ApprovalID: "01M4A1B2C3D4E5F6G7H8J9K0MN", Class: "forge.push",
		Branch: "agent/26zfnuxm", ExpiresAt: "2026-11-14T12:00:00Z", Digest: d, ProtectedMore: 3}
	for i := range 10 {
		e.Protected = append(e.Protected, fmt.Sprintf("dir/f%d.go", i))
	}
	e.Protected[1] = "<!here> & `x`"
	_, raw := approvalCard(e, decideView(e), "https://rooms.example", time.Date(2026, 11, 13, 0, 0, 0, 0, time.UTC))
	s := string(raw)
	for _, want := range []string{
		"*Digest*\\n" + d[:12],
		"*Protected paths*\\n`dir/f0.go`, `&lt;!here&gt; &amp; 'x'`, `dir/f2.go`",
		"`dir/f9.go`, and 3 more",
		`"value":"` + inJSON(cardValue(e.ApprovalID, e.Branch)) + `"`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("the card lacks %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, d[:13]) || strings.Contains(s, "<!here>") {
		t.Fatalf("the full digest or an unescaped path:\n%s", s)
	}
	// Paths that grow when escaped still fit Slack's 2,000-character field: what does not fit is
	// counted with the rest.
	e.Protected, e.ProtectedMore = nil, 2
	for range 10 {
		e.Protected = append(e.Protected, strings.Repeat("&", 256))
	}
	field := "*Protected paths*\n" + protectedLine(e.Protected, e.ProtectedMore, 3)
	if n := len([]rune(field)); n > maxCardField {
		t.Fatalf("the field is %d characters", n)
	}
	if !strings.Contains(field, " more; 3 not shown (hidden characters or too long)") || strings.Contains(field, ", and 2 more;") {
		t.Fatalf("the paths left out are not counted: %s", field[len(field)-80:])
	}
	// Paths the broker refused to show are flagged, even when none is shown.
	if got := protectedLine(nil, 0, 1); got != "none named; 1 not shown (hidden characters or too long)" {
		t.Fatalf("%q", got)
	}
	hidden := webhook.Event{Room: "aaaaaaaa", ApprovalID: "01M4A1B2C3D4E5F6G7H8J9K0MN", Class: "forge.push",
		Branch: "agent/26zfnuxm", Digest: d, Protected: []string{"go.mod"}, ProtectedHidden: 1}
	_, flagged := approvalCard(hidden, decideView(hidden), "https://rooms.example", time.Now())
	if !strings.Contains(string(flagged), "`go.mod`; 1 not shown (hidden characters or too long)") {
		t.Fatalf("the card does not flag the hidden path:\n%s", flagged)
	}
	// A branch-bound approval's card is unchanged.
	e.Digest, e.Protected, e.ProtectedMore = "", nil, 0
	_, plain := approvalCard(e, decideView(e), "https://rooms.example", time.Date(2026, 11, 13, 0, 0, 0, 0, time.UTC))
	if strings.Contains(string(plain), "Digest") || strings.Contains(string(plain), "Protected") {
		t.Fatalf("a branch-bound card:\n%s", plain)
	}
}

// A decide button's value round-trips, and a value the App did not write is refused rather than read:
// another key, a requester or text hash a decision never carries, a shape outside its id's, or an id
// that is not a decision's.
func TestDecideValue(t *testing.T) {
	v := cardValue(cardApprovalID, cardBranch)
	if want := `{"room":"` + cardRoom + `","approval":"` + cardApprovalID + `","branch":"` + cardBranch + `"}`; v != want {
		t.Fatalf("cardValue = %q, want %q", v, want)
	}
	for _, id := range []string{chat.ActionDecideApprove, chat.ActionDecideDeny} {
		if got, ok := parseDecideValue(id, v); !ok || got.Room != cardRoom || got.Approval != cardApprovalID || got.Branch != cardBranch {
			t.Fatalf("parseDecideValue(%s, %q) = %+v, %v", id, v, got, ok)
		}
	}
	for _, bad := range []string{
		"", "v1|forge.push|" + cardApprovalID + "|" + cardBranch,
		`{"room":"aaaaaaaa","approval":"` + cardApprovalID + `","branch":"main"}`,
		`{"room":"AAAA","approval":"` + cardApprovalID + `","branch":"` + cardBranch + `"}`,
		`{"approval":"` + cardApprovalID + `","branch":"` + cardBranch + `"}`,
		`{"room":"aaaaaaaa","approval":"x","branch":"` + cardBranch + `"}`,
		`{"room":"aaaaaaaa","approval":"` + cardApprovalID + `","branch":"` + cardBranch + `","by":"U02DEF"}`,
		`{"room":"aaaaaaaa","approval":"` + cardApprovalID + `","branch":"` + cardBranch + `","th":"ab"}`,
		`{"room":"aaaaaaaa","approval":"` + cardApprovalID + `","branch":"` + cardBranch + `","class":"forge.push"}`,
	} {
		if _, ok := parseDecideValue(chat.ActionDecideApprove, bad); ok {
			t.Fatalf("parseDecideValue(%q) accepted a value the App never wrote", bad)
		}
	}
	if _, ok := parseDecideValue(chat.ActionConfirmStop, v); ok {
		t.Fatal("a stop's id read a decision's value")
	}
}

// SS4 on the card itself: a read-only view draws no actions block and no bound block, only the room
// page's link; a view with buttons binds the broker's DecideLine in a plain_text maku_text section.
func TestCardReadOnlyAndBound(t *testing.T) {
	e := webhook.Event{Room: cardRoom, Repo: "Smana/ai-native-ref", ApprovalID: cardApprovalID, Class: "forge.push",
		Branch: cardBranch, ExpiresAt: "2026-11-16T12:00:00Z"}
	at := time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC)
	text, ro := approvalCard(e, chat.DecisionCard(e, chat.TransportSocket, false, "https://rooms.example"), "https://rooms.example", at)
	for _, banned := range []string{`"actions"`, chat.ActionDecideApprove, chat.ActionDecideDeny, cardBoundBlock, `"button"`} {
		if strings.Contains(string(ro), banned) {
			t.Fatalf("the read-only card carries %q:\n%s", banned, ro)
		}
	}
	if !strings.Contains(string(ro), "Decide it on the room page: https://rooms.example/r/"+cardRoom) ||
		!strings.Contains(text, "https://rooms.example/r/"+cardRoom) {
		t.Fatalf("the read-only card does not send the reader to the room page:\n%s\n%s", text, ro)
	}
	_, live := approvalCard(e, decideView(e), "https://rooms.example", at)
	var blocks []struct {
		Type    string `json:"type"`
		BlockID string `json:"block_id"`
		Text    *struct {
			Type, Text string
		} `json:"text"`
	}
	if err := json.Unmarshal(live, &blocks); err != nil {
		t.Fatal(err)
	}
	bound := 0
	for _, b := range blocks {
		if b.BlockID == cardBoundBlock {
			bound++
			if b.Type != "section" || b.Text == nil || b.Text.Type != "plain_text" ||
				b.Text.Text != intent.DecideLine("Smana/ai-native-ref", cardBranch, "") {
				t.Fatalf("the bound block: %+v", b)
			}
		}
	}
	if bound != 1 || !strings.Contains(string(live), `"action_id":"decide:approve"`) || !strings.Contains(string(live), `"action_id":"decide:deny"`) {
		t.Fatalf("the live card:\n%s", live)
	}
}
