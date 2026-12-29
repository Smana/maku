// SPDX-License-Identifier: Apache-2.0

package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const (
	adviceTipsPath     = "/api/advice/tips"
	adviceSwitchesPath = "/api/advice/switches"
	adviceDigestPath   = "/api/advice/digest"
)

func roomAdvicePath(room string) string { return "/api/rooms/" + url.PathEscape(room) + "/advice" }

// actAs is path for the linked person behind the chat user.
func actAs(path, user string) string { return path + "?" + url.Values{"user": {user}}.Encode() }

// AdviceTip is one thing to try next time.
type AdviceTip struct {
	Repository string    `json:"repository"`
	Entry      string    `json:"entry"`
	Pain       string    `json:"pain"`
	Line       string    `json:"line"`
	StartLine  string    `json:"startLine"`
	Insert     string    `json:"insert"`
	Source     string    `json:"source"`
	Room       string    `json:"room,omitempty"`
	State      string    `json:"state"`
	Kept       bool      `json:"kept"`
	New        bool      `json:"new"`
	AtStart    bool      `json:"atStart"`
	At         time.Time `json:"at"`
}

// RoomAdvice is what the broker says of one task to one person: ask them, or here is a tip.
type RoomAdvice struct {
	Ask    bool       `json:"ask"`
	Why    string     `json:"why,omitempty"`
	Answer string     `json:"answer,omitempty"`
	Tip    *AdviceTip `json:"tip,omitempty"`
}

// AdviceTipAction is POST /api/advice/tips's body.
type AdviceTipAction struct {
	Repository string `json:"repository"`
	Entry      string `json:"entry"`
	Act        string `json:"act"`
	Room       string `json:"room,omitempty"`
}

// AdviceDigest is GET /api/advice/digest's aggregate-only summary for one repository.
type AdviceDigest struct {
	Repository    string         `json:"repository"`
	Days          int            `json:"days"`
	Answers       map[string]int `json:"answers"`
	TipsOffered   int            `json:"tipsOffered"`
	TipsUsed      int            `json:"tipsUsed"`
	TipsKept      int            `json:"tipsKept"`
	TipsDismissed int            `json:"tipsDismissed"`
	FixesSent     int            `json:"fixesSent"`
}

// ClaimAdviceDM asks whether user gets room's question as a private message now
// (POST /api/rooms/{room}/advice/dm). A yes is their one message of the day, so the caller sends it. With
// recommendations off (404) or a user the broker does not know (403) the answer is no.
func (b Broker) ClaimAdviceDM(ctx context.Context, room, user string) (RoomAdvice, error) {
	path := roomAdvicePath(room) + "/dm"
	raw, status, err := b.roundTrip(ctx, request{method: http.MethodPost, path: actAs(path, user)})
	switch {
	case err != nil:
		return RoomAdvice{}, err
	case status == http.StatusNotFound || status == http.StatusForbidden:
		return RoomAdvice{}, nil
	case status != http.StatusOK:
		return RoomAdvice{}, routeError(path, status, raw)
	}
	var out RoomAdvice
	if err := json.Unmarshal(raw, &out); err != nil {
		return RoomAdvice{}, fmt.Errorf("chat: advice message decode: %w", err)
	}
	return out, nil
}

// AnswerRoomAdvice records user's answer about room, and returns the tip it brings, if any.
func (b Broker) AnswerRoomAdvice(ctx context.Context, room, user, answer string) (RoomAdvice, error) {
	body, err := json.Marshal(map[string]string{"answer": answer})
	if err != nil {
		return RoomAdvice{}, err
	}
	path := roomAdvicePath(room)
	raw, status, err := b.roundTrip(ctx, request{method: http.MethodPost, path: actAs(path, user), body: body, json: true})
	if err != nil {
		return RoomAdvice{}, err
	}
	if status != http.StatusOK {
		return RoomAdvice{}, routeError(path, status, raw)
	}
	var out RoomAdvice
	if err := json.Unmarshal(raw, &out); err != nil {
		return RoomAdvice{}, fmt.Errorf("chat: answer room advice decode: %w", err)
	}
	return out, nil
}

// ActOnAdviceTip records what user did with a tip: kept or dismissed.
func (b Broker) ActOnAdviceTip(ctx context.Context, user string, act AdviceTipAction) error {
	return b.adviceSend(ctx, http.MethodPost, adviceTipsPath, user, act)
}

// StopAdvice turns the question off for user, in the chat and on the web.
func (b Broker) StopAdvice(ctx context.Context, user string) error {
	return b.adviceSend(ctx, http.MethodPut, adviceSwitchesPath, user, map[string]bool{"ask": false})
}

func (b Broker) adviceSend(ctx context.Context, method, path, user string, in any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	raw, status, err := b.roundTrip(ctx, request{method: method, path: actAs(path, user), body: body, json: true})
	if err != nil {
		return err
	}
	if status != http.StatusNoContent {
		return routeError(path, status, raw)
	}
	return nil
}

// AdviceDigest fetches GET /api/advice/digest?repository=<repo>&days=<days> for a repository's
// weekly maintainer digest.
func (b Broker) AdviceDigest(ctx context.Context, repository string, days int) (AdviceDigest, error) {
	q := url.Values{"repository": {repository}}
	if days > 0 {
		q.Set("days", strconv.Itoa(days))
	}
	path := adviceDigestPath + "?" + q.Encode()
	raw, status, err := b.roundTrip(ctx, request{method: http.MethodGet, path: path})
	if err != nil {
		return AdviceDigest{}, err
	}
	if status != http.StatusOK {
		return AdviceDigest{}, routeError(adviceDigestPath, status, raw)
	}
	var out AdviceDigest
	if err := json.Unmarshal(raw, &out); err != nil {
		return AdviceDigest{}, fmt.Errorf("chat: advice digest decode: %w", err)
	}
	return out, nil
}
