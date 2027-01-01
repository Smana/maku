// SPDX-License-Identifier: Apache-2.0

package runrequest

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"unicode"

	"github.com/Smana/maku/internal/httpx"
)

// refusalCode is the shape of every refusal the factory's routes write: a bounded snake_case
// reason. Anything else is "refused", so the factory's free text never reaches a page or a model.
// Its one exception is loaderWords.
var refusalCode = regexp.MustCompile(`^[a-z][a-z_]{0,47}$`)

// call is one call of the factory's routes with the caller's own token: out, when set, is a 200's
// document; a 204 is success with none; any other status is an ErrRefused with a bounded reason.
func (f Factory) call(ctx context.Context, method, accessToken, path string, body io.Reader, out any) error {
	return f.callLimit(ctx, method, accessToken, path, body, out, maxResponse)
}

// callLimit is call with an explicit response body cap for endpoints whose answers exceed maxResponse.
func (f Factory) callLimit(ctx context.Context, method, accessToken, path string, body io.Reader, out any, limit int64) error {
	if accessToken == "" { // never an unauthenticated or asserted request (C4)
		return ErrForbidden
	}
	req, err := http.NewRequestWithContext(ctx, method, f.URL+path, body)
	if err != nil {
		return fmt.Errorf("runrequest: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Content-Type", "application/json")
	hc, err := f.client()
	if err != nil {
		return err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("runrequest: factory: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := httpx.ReadBody(resp.Body, limit)
	if err != nil {
		return fmt.Errorf("runrequest: factory: %w", err)
	}
	switch resp.StatusCode {
	case http.StatusNoContent:
		return nil
	case http.StatusOK:
		if out == nil {
			return nil
		}
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("runrequest: factory answer: %w", err)
		}
		return nil
	}
	var refusal struct {
		Error    string            `json:"error"`
		Blockers []json.RawMessage `json:"blockers"`
		Detail   string            `json:"detail"`
	}
	_ = json.Unmarshal(raw, &refusal)
	if !refusalCode.MatchString(refusal.Error) {
		return ErrRefused{Status: resp.StatusCode, Reason: "refused"}
	}
	ref := ErrRefused{Status: resp.StatusCode, Reason: refusal.Error, Blockers: blockerCodes(refusal.Blockers)}
	if ref.Reason == "invalid_definition" {
		ref.Detail = loaderWords(refusal.Detail)
	}
	return ref
}

// maxLoaderWords bounds what the loader says of a definition: a line for each of its faults.
const maxLoaderWords = 2 << 10

// loaderWords is what the factory's loader says of a definition it refuses: about the text that the caller sent, for the
// caller. It is bounded, with no control character but a line break.
func loaderWords(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || unicode.IsPrint(r) {
			return r
		}
		return -1
	}, s)
	if len(s) > maxLoaderWords {
		s = strings.ToValidUTF8(s[:maxLoaderWords], "") + "…"
	}
	return s
}

// maxBlockers caps the blockers a refusal keeps: evidence names three today.
const maxBlockers = 8

// blockerCodes is a refusal's blockers as the caller may read them: codes of refusalCode's
// shape only, at most maxBlockers, so the factory's free text never reaches a page or a model.
func blockerCodes(raw []json.RawMessage) []string {
	var out []string
	for _, r := range raw {
		var code string
		if json.Unmarshal(r, &code) != nil || !refusalCode.MatchString(code) {
			continue
		}
		if out = append(out, code); len(out) == maxBlockers {
			break
		}
	}
	return out
}
