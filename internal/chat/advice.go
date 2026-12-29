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
	adviceTipsPath   = "/api/advice/tips"
	adviceDigestPath = "/api/advice/digest"
)

// AdviceTip is one recommendation tip returned by GET/POST /api/rooms/{id}/advice.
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

// RoomAdvice is GET/POST /api/rooms/{id}/advice's answer for one person.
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

// RoomAdvice fetches GET /api/rooms/{room}/advice on behalf of the linked chat user.
// When recommendations are disabled (404) or the user is not permitted/unlinked (403), it returns
// an empty RoomAdvice (Ask == false) with nil error so callers quietly skip messaging.
func (b Broker) RoomAdvice(ctx context.Context, room, user string) (RoomAdvice, error) {
	path := "/api/rooms/" + url.PathEscape(room) + "/advice"
	if user != "" {
		path += "?" + url.Values{"user": {user}}.Encode()
	}
	raw, status, err := b.roundTrip(ctx, request{method: http.MethodGet, path: path})
	if err != nil {
		return RoomAdvice{}, err
	}
	if status == http.StatusNotFound || status == http.StatusForbidden {
		return RoomAdvice{}, nil
	}
	if status != http.StatusOK {
		return RoomAdvice{}, routeError(path, status, raw)
	}
	var out RoomAdvice
	if err := json.Unmarshal(raw, &out); err != nil {
		return RoomAdvice{}, fmt.Errorf("chat: room advice decode: %w", err)
	}
	return out, nil
}

// AnswerRoomAdvice posts an answer to POST /api/rooms/{room}/advice on behalf of the linked chat user.
func (b Broker) AnswerRoomAdvice(ctx context.Context, room, user, answer string) (RoomAdvice, error) {
	path := "/api/rooms/" + url.PathEscape(room) + "/advice"
	if user != "" {
		path += "?" + url.Values{"user": {user}}.Encode()
	}
	body, err := json.Marshal(struct {
		Answer string `json:"answer"`
	}{Answer: answer})
	if err != nil {
		return RoomAdvice{}, err
	}
	raw, status, err := b.roundTrip(ctx, request{method: http.MethodPost, path: path, body: body, json: true})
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

// ActOnAdviceTip posts a tip action (kept/dismissed/used/shown) to POST /api/advice/tips on behalf
// of the linked chat user.
func (b Broker) ActOnAdviceTip(ctx context.Context, user string, act AdviceTipAction) error {
	path := adviceTipsPath
	if user != "" {
		path += "?" + url.Values{"user": {user}}.Encode()
	}
	body, err := json.Marshal(act)
	if err != nil {
		return err
	}
	raw, status, err := b.roundTrip(ctx, request{method: http.MethodPost, path: path, body: body, json: true})
	if err != nil {
		return err
	}
	if status != http.StatusNoContent && status != http.StatusOK {
		return routeError(adviceTipsPath, status, raw)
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
