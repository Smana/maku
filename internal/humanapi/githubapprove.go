// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	v1alpha1 "github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/store"
)

// Exact-head GitHub PR approval from the room page (D2, D3). Reuses the GitHub account link's
// PKCE + state-cookie discipline under a separate GitHub App (human.githubApprove, whose only user
// permission is pull_requests: write). The user token lives on the callback's stack only: never
// stored, logged, or put in an error, and revoked on every path after code exchange.

// GitHubApproveTTL bounds an in-flight approval flow from start to callback.
const GitHubApproveTTL = 10 * time.Minute

// The approval flow's paths. The callback is unauthenticated (state + signed cookie nonce, as
// /link/github/callback) and the path oauth2-proxy's skip-auth-route names.
const (
	GitHubApproveStartPath    = "/approve/github/start"
	GitHubApproveCallbackPath = "/approve/github/callback"
	githubApproveCookie       = "__Host-maku-ghapprove"
)

// GitHubApproveLinks reads a caller's linked GitHub account; *store.Store implements it.
type GitHubApproveLinks interface {
	GitHubLinkOf(ctx context.Context, sub string) (store.GitHubLink, bool, error)
}

// GitHubApproveOAuth is GitHub's web flow plus posting one PR review; github.OAuth implements it.
type GitHubApproveOAuth interface {
	GitHubOAuth
	CreatePullReview(ctx context.Context, token, repository string, pr int, commitID, body string) error
}

// GitHubApprover is human.githubApprove: the link store, GitHub's flow at WebOrigin, and the
// separate OAuth client read at use so a rotated secret needs no restart.
type GitHubApprover struct {
	Links        GitHubApproveLinks
	OAuth        GitHubApproveOAuth
	WebOrigin    string // GitHub's site, scheme://host
	ClientID     func() (string, error)
	ClientSecret func() (string, error)
	Rand         io.Reader // nil: crypto/rand
}

// Closed metric values for rooms_approve_flows_total{surface, outcome}.
const (
	approveSurfaceWeb   = "web"
	approveSurfaceSlack = "slack"

	approveOutcomePosted        = "posted"
	approveOutcomeHeadMoved     = "head_moved"
	approveOutcomeLoginMismatch = "login_mismatch"
	approveOutcomeGitHubError   = "github_error"
)

type approveFlowState struct {
	Sub        string `json:"sub"`
	Room       string `json:"room"`
	Repository string `json:"repository"`
	PR         int    `json:"pr"`
	Head       string `json:"head"`
	State      string `json:"state"`
	Nonce      string `json:"nonce"`
	Surface    string `json:"surface"`
	ExpiresAt  int64  `json:"exp"`
}

func (s *Server) approveCounted(ctx context.Context, surface, outcome string) {
	if s.Metrics != nil && s.Metrics.ApproveFlows != nil {
		if surface != approveSurfaceSlack {
			surface = approveSurfaceWeb
		}
		s.Metrics.ApproveFlows.Add(ctx, 1, metric.WithAttributes(
			attribute.String("surface", surface),
			attribute.String("outcome", outcome),
		))
	}
}

func (s *Server) githubApproveHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Cache-Control", "no-store")
		h.ServeHTTP(w, r)
	})
}

func (s *Server) githubApproveRoutes(mux *http.ServeMux) {
	mux.Handle("POST "+GitHubApproveStartPath, s.githubApproveHeaders(s.noMCPApproval(s.githubApproveStart)))
	mux.Handle("GET "+GitHubApproveCallbackPath, s.githubApproveHeaders(http.HandlerFunc(s.githubApproveCallback)))
}

func (s *Server) approveCallbackURL() string {
	return strings.TrimSuffix(s.PublicURL, "/") + GitHubApproveCallbackPath
}

func (s *Server) approveRandom() (string, error) {
	b := make([]byte, 32)
	rd := s.GitHubApprove.Rand
	if rd == nil {
		rd = rand.Reader
	}
	if _, err := io.ReadFull(rd, b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func approveSigningKey(clientSecret string) []byte {
	m := hmac.New(sha256.New, []byte(clientSecret))
	_, _ = io.WriteString(m, "maku-github-approve-state-v1")
	return m.Sum(nil)
}

func signApproveState(st approveFlowState, clientSecret string) (string, error) {
	raw, err := json.Marshal(st)
	if err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(raw)
	m := hmac.New(sha256.New, approveSigningKey(clientSecret))
	_, _ = io.WriteString(m, payload)
	sig := base64.RawURLEncoding.EncodeToString(m.Sum(nil))
	return payload + "." + sig, nil
}

func verifyApproveState(cookieVal, clientSecret string) (approveFlowState, bool) {
	var st approveFlowState
	payload, sigB64, ok := strings.Cut(cookieVal, ".")
	if !ok || payload == "" || sigB64 == "" {
		return st, false
	}
	sig, err := base64.RawURLEncoding.DecodeString(sigB64)
	if err != nil || len(sig) != sha256.Size {
		return st, false
	}
	m := hmac.New(sha256.New, approveSigningKey(clientSecret))
	_, _ = io.WriteString(m, payload)
	if !hmac.Equal(sig, m.Sum(nil)) {
		return st, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return st, false
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return st, false
	}
	if st.Sub == "" || !envelope.ValidID(st.Room) || st.Repository == "" || st.PR <= 0 ||
		len(st.Head) != 40 || !envelope.ValidCommit(st.Head) || !stateRE.MatchString(st.State) || !stateRE.MatchString(st.Nonce) {
		return st, false
	}
	return st, true
}

func clearApproveCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     githubApproveCookie,
		Value:    "",
		Path:     GitHubApproveCallbackPath,
		MaxAge:   -1,
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func wantsJSON(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept"), "application/json")
}

func writeApproveError(w http.ResponseWriter, r *http.Request, status int, code, msg string) {
	if wantsJSON(r) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": code, "message": msg})
		return
	}
	http.Error(w, msg, status)
}

func approveRepoOf(room *v1alpha1.Room, prURL string) string {
	if room != nil && strings.Count(room.Spec.Repository, "/") == 1 {
		return room.Spec.Repository
	}
	u, err := url.Parse(prURL)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return ""
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) >= 4 && parts[2] == "pull" && parts[0] != "" && parts[1] != "" {
		return parts[0] + "/" + parts[1]
	}
	return ""
}

func parseApproveStart(w http.ResponseWriter, r *http.Request) (room, head, surface string, ok bool) {
	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "application/json") {
		var in struct {
			Room    string `json:"room"`
			Head    string `json:"head"`
			Surface string `json:"surface"`
		}
		dec := json.NewDecoder(io.LimitReader(r.Body, 16<<10))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&in); err != nil {
			writeApproveError(w, r, http.StatusBadRequest, "bad_request", "invalid approval request")
			return "", "", "", false
		}
		room, head, surface = strings.TrimSpace(in.Room), strings.TrimSpace(in.Head), strings.TrimSpace(in.Surface)
	} else {
		if !postForm(w, r) {
			return "", "", "", false
		}
		room = strings.TrimSpace(r.PostForm.Get("room"))
		head = strings.TrimSpace(r.PostForm.Get("head"))
		surface = strings.TrimSpace(r.PostForm.Get("surface"))
	}
	if surface != approveSurfaceSlack {
		surface = approveSurfaceWeb
	}
	return room, head, surface, true
}

func (s *Server) approveSameOrigin(w http.ResponseWriter, r *http.Request) bool {
	if want, o := origin(s.PublicURL), r.Header.Get("Origin"); want != "" && o != "" && origin(o) == want {
		return true
	}
	writeApproveError(w, r, http.StatusForbidden, "bad_origin", "forbidden: cross-origin")
	return false
}

// githubApproveStart is POST /approve/github/start {room, head}: validates web session, same-origin,
// room state and exact head, sets a signed state cookie, and sends the browser to GitHub authorize.
func (s *Server) githubApproveStart(w http.ResponseWriter, r *http.Request) {
	if !s.approveSameOrigin(w, r) {
		return
	}
	p, ok := s.webHuman(w, r, func(context.Context) {})
	if !ok {
		return
	}
	roomID, head, surface, ok := parseApproveStart(w, r)
	if !ok {
		return
	}
	if !envelope.ValidID(roomID) || len(head) != 40 || !envelope.ValidCommit(head) {
		writeApproveError(w, r, http.StatusBadRequest, "bad_request", "room and 40-character commit head are required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()

	if _, found, err := s.GitHubApprove.Links.GitHubLinkOf(ctx, p.Sub); err != nil {
		s.log().Warn("github approve: link unreadable", "err", err)
		writeApproveError(w, r, http.StatusServiceUnavailable, "unavailable", "unavailable: try again")
		return
	} else if !found {
		writeApproveError(w, r, http.StatusForbidden, "no_github_link", "Link your GitHub account at /link/github before approving.")
		return
	}

	roomObj, row, _, err := s.readRoom(ctx, roomID, p)
	if err != nil {
		writeApproveError(w, r, roomStatus(err), "room_unavailable", err.Error())
		return
	}
	fold, err := s.foldOf(ctx, roomObj, row)
	if err != nil {
		writeApproveError(w, r, roomStatus(err), "room_unavailable", err.Error())
		return
	}
	if fold.Sealed != "" {
		writeApproveError(w, r, http.StatusConflict, "room_sealed", "This room is closed.")
		return
	}
	if fold.Facts == nil || (fold.Facts.Phase != "AwaitingHuman" && fold.Facts.Phase != "AwaitingCI") {
		writeApproveError(w, r, http.StatusConflict, "not_approvable", "This task is not waiting for a pull request approval.")
		return
	}
	if fold.Facts.PR == nil || fold.Facts.PR.Number <= 0 {
		writeApproveError(w, r, http.StatusConflict, "no_pr", "This task has no pull request yet.")
		return
	}
	if len(fold.Agents) > 0 || (fold.Facts.Run != nil && fold.Facts.Run.EndedAt.IsZero()) {
		writeApproveError(w, r, http.StatusConflict, "run_in_progress", "A run is in progress: wait for it to finish before approving.")
		return
	}
	if fold.Facts.PR.Head == "" || fold.Facts.PR.Head != head {
		s.approveCounted(ctx, surface, approveOutcomeHeadMoved)
		writeApproveError(w, r, http.StatusConflict, approveOutcomeHeadMoved, "a new commit arrived: read it")
		return
	}
	repo := approveRepoOf(roomObj, fold.Facts.PR.URL)
	if repo == "" {
		writeApproveError(w, r, http.StatusConflict, "no_repository", "This room has no repository.")
		return
	}

	clientID, err := s.GitHubApprove.ClientID()
	if err != nil {
		s.log().Warn("github approve: client id unreadable", "err", err)
		writeApproveError(w, r, http.StatusServiceUnavailable, "unavailable", "unavailable: GitHub approve is not configured")
		return
	}
	clientSecret, err := s.GitHubApprove.ClientSecret()
	if err != nil {
		s.log().Warn("github approve: client secret unreadable", "err", err)
		writeApproveError(w, r, http.StatusServiceUnavailable, "unavailable", "unavailable: GitHub approve is not configured")
		return
	}
	state, err := s.approveRandom()
	nonce, err2 := s.approveRandom()
	if err != nil || err2 != nil {
		writeApproveError(w, r, http.StatusServiceUnavailable, "unavailable", "unavailable: try again")
		return
	}
	cookieVal, err := signApproveState(approveFlowState{
		Sub:        p.Sub,
		Room:       roomID,
		Repository: repo,
		PR:         fold.Facts.PR.Number,
		Head:       head,
		State:      state,
		Nonce:      nonce,
		Surface:    surface,
		ExpiresAt:  s.now().Add(GitHubApproveTTL).Unix(),
	}, clientSecret)
	if err != nil {
		writeApproveError(w, r, http.StatusServiceUnavailable, "unavailable", "unavailable: try again")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     githubApproveCookie,
		Value:    cookieVal,
		Path:     GitHubApproveCallbackPath,
		MaxAge:   int(GitHubApproveTTL / time.Second),
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	authorizeURL := s.GitHubApprove.OAuth.AuthorizeURL(clientID, s.approveCallbackURL(), state, pkceChallenge(pkceVerifier(nonce, state)))
	if wantsJSON(r) {
		writeJSON(w, map[string]string{"authorizeURL": authorizeURL})
		return
	}
	http.Redirect(w, r, authorizeURL, http.StatusSeeOther)
}

func (s *Server) approveRoomRedirect(w http.ResponseWriter, r *http.Request, roomID, outcome, head string) {
	u := "/r/" + roomID + "?approve=" + url.QueryEscape(outcome)
	if head != "" {
		short := head
		if len(short) > 7 {
			short = short[:7]
		}
		u += "&head=" + url.QueryEscape(short)
	}
	http.Redirect(w, r, u, http.StatusSeeOther)
}

// currentRoomHead reads the room's current PR head without a web session (for the unauthenticated
// callback's re-check). Returns "" if unreadable so the callback does not falsely fail closed on
// a transient store blip when GitHub itself pins the review to commit_id.
func (s *Server) currentRoomHead(ctx context.Context, roomID string) string {
	roomObj, found, err := s.room(ctx, roomID)
	if err != nil || !found {
		return ""
	}
	row, err := s.Log.Room(ctx, roomID)
	if err != nil {
		return ""
	}
	fold, err := s.foldOf(ctx, roomObj, row)
	if err != nil || fold.Facts == nil || fold.Facts.PR == nil {
		return ""
	}
	return fold.Facts.PR.Head
}

// githubApproveCallback is GET /approve/github/callback: unauthenticated (state + signed cookie),
// exchanges the code with PKCE, checks GET /user against the caller's GitHub link, posts the
// APPROVE review on the bound commit_id, revokes the token on every path, and redirects to the room.
func (s *Server) githubApproveCallback(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !s.callbackAllowed(r) {
		s.rejected(ctx, rejectRateLimited)
		http.Error(w, rejectRateLimited, http.StatusTooManyRequests)
		return
	}
	clearApproveCookie(w)

	clientID, err := s.GitHubApprove.ClientID()
	if err != nil {
		s.log().Warn("github approve: client id unreadable", "err", err)
		http.Error(w, "unavailable: GitHub approve is not configured", http.StatusServiceUnavailable)
		return
	}
	clientSecret, err := s.GitHubApprove.ClientSecret()
	if err != nil {
		s.log().Warn("github approve: client secret unreadable", "err", err)
		http.Error(w, "unavailable: GitHub approve is not configured", http.StatusServiceUnavailable)
		return
	}

	cookie, err := r.Cookie(githubApproveCookie)
	if err != nil {
		http.Error(w, "approval state missing or expired", http.StatusBadRequest)
		return
	}
	st, ok := verifyApproveState(cookie.Value, clientSecret)
	if !ok {
		http.Error(w, "approval state invalid", http.StatusBadRequest)
		return
	}
	q := r.URL.Query()
	state := q.Get("state")
	if !stateRE.MatchString(state) || subtle.ConstantTimeCompare([]byte(st.State), []byte(state)) != 1 || s.now().Unix() >= st.ExpiresAt {
		s.approveRoomRedirect(w, r, st.Room, "state_invalid", "")
		return
	}
	code := q.Get("code")
	if q.Get("error") != "" || code == "" || len(code) > 256 {
		s.approveCounted(ctx, st.Surface, approveOutcomeGitHubError)
		s.approveRoomRedirect(w, r, st.Room, approveOutcomeGitHubError, "")
		return
	}

	o := s.GitHubApprove.OAuth
	tok, err := o.ExchangeCode(ctx, clientID, clientSecret, code, pkceVerifier(st.Nonce, state), s.approveCallbackURL())
	if err != nil {
		s.log().Warn("github approve: code exchange failed", "err", err)
		s.approveCounted(ctx, st.Surface, approveOutcomeGitHubError)
		s.approveRoomRedirect(w, r, st.Room, approveOutcomeGitHubError, "")
		return
	}
	// Always revoke the user token before returning, on every path (D3).
	defer func() {
		if revErr := o.RevokeUserToken(ctx, clientID, clientSecret, tok); revErr != nil {
			s.log().Warn("github approve: the user token was not revoked", "err", revErr)
		}
	}()

	ghID, _, err := o.User(ctx, tok)
	if err != nil {
		s.log().Warn("github approve: GET /user failed", "err", err)
		s.approveCounted(ctx, st.Surface, approveOutcomeGitHubError)
		s.approveRoomRedirect(w, r, st.Room, approveOutcomeGitHubError, "")
		return
	}
	link, found, err := s.GitHubApprove.Links.GitHubLinkOf(ctx, st.Sub)
	if err != nil {
		s.log().Warn("github approve: link unreadable", "err", err)
		http.Error(w, "unavailable: try again", http.StatusServiceUnavailable)
		return
	}
	if !found || link.GitHubID != ghID {
		s.approveCounted(ctx, st.Surface, approveOutcomeLoginMismatch)
		s.approveRoomRedirect(w, r, st.Room, approveOutcomeLoginMismatch, "")
		return
	}
	if curHead := s.currentRoomHead(ctx, st.Room); curHead != "" && curHead != st.Head {
		s.approveCounted(ctx, st.Surface, approveOutcomeHeadMoved)
		s.approveRoomRedirect(w, r, st.Room, approveOutcomeHeadMoved, "")
		return
	}
	if err := o.CreatePullReview(ctx, tok, st.Repository, st.PR, st.Head, "Approved from maku room "+st.Room); err != nil {
		s.log().Warn("github approve: review post failed", "err", err)
		s.approveCounted(ctx, st.Surface, approveOutcomeGitHubError)
		s.approveRoomRedirect(w, r, st.Room, approveOutcomeGitHubError, "")
		return
	}
	s.approveCounted(ctx, st.Surface, approveOutcomePosted)
	s.approveRoomRedirect(w, r, st.Room, approveOutcomePosted, st.Head)
}
