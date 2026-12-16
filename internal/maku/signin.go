// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	"golang.org/x/oauth2"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/mcpwire"
)

// signInWait is how long a signed-out tool call waits for the developer to sign in before it
// answers that the sign-in is still open: under every client's tool timeout.
const signInWait = 45 * time.Second

// maxDeviceWait bounds the background poll for an issuer that names no expiry for its device code.
const maxDeviceWait = 15 * time.Minute

// The results of a sign-in the call did not see complete.
const (
	codeSigninPending = "signin_pending"
	textSigninPending = "**Waiting for you to sign in to Maku.** Finish in the page that opened, then ask again."
	codeSigninFailed  = "signin_failed"
	textSigninFailed  = "**Sign-in to Maku did not complete.** Ask again to get a new link."
)

// errInsecureLink is a sign-in link that is not https: it is never shown.
var errInsecureLink = errors.New("the issuer's sign-in link is not an https URL")

// DeviceLogin is what maku mcp needs to sign the developer in itself: the issuer's HTTP client,
// the configuration `maku login` uses, and the token file it writes.
type DeviceLogin struct {
	HC        *http.Client
	Config    Config
	TokenPath string
}

// signIn is the relay's one pending device authorization: started by a tool call that found no
// valid token, shown through the client's URL prompt, finished in the background.
type signIn struct {
	mu      sync.Mutex
	pending *deviceFlow // nil when none is open
}

// deviceFlow is one device authorization the relay started. err is read only once done is closed:
// nil when the token was saved.
type deviceFlow struct {
	done chan struct{}
	err  error
}

// open is the device authorization in progress, started with start when none is: one at a time,
// so a second call while one is pending sends no second prompt. A flow that ended while no call
// waited on it is forgotten first, so the call that follows an expired code gets a new link.
func (s *signIn) open(start func() (*deviceFlow, error)) (*deviceFlow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending != nil {
		select {
		case <-s.pending.done:
			s.pending = nil
		default:
			return s.pending, nil
		}
	}
	f, err := start()
	if err != nil {
		return nil, err
	}
	s.pending = f
	return f, nil
}

// forget drops f once a call has seen it end.
func (s *signIn) forget(f *deviceFlow) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending == f {
		s.pending = nil
	}
}

// signedIn runs the sign-in a signed-out tool call needs. ok: the token is saved, and the call may
// run once. Otherwise refusal is the result to answer with; nil when the call or the session ended,
// and nothing more is written. ctx is the session's and owns the sign-in; call is the waiting call's.
func (r *Relay) signedIn(ctx, call context.Context) (refusal map[string]any, ok bool) {
	r.mu.Lock()
	urls := r.urls
	r.mu.Unlock()
	// The gate is what the client declared, never the revision it negotiated. Only a client with
	// no URL prompt is sent to a terminal.
	if !urls || r.Login == nil {
		return said(codeSignedOutTerminal, textSignedOutTerminal, ""), false
	}
	f, err := r.signin.open(func() (*deviceFlow, error) { return r.startFlow(ctx) })
	if err != nil {
		r.log().Info("signin failed", "reason", signInReason(err))
		return said(codeSigninFailed, textSigninFailed, ""), false
	}
	select {
	case <-f.done:
		r.signin.forget(f)
		if f.err != nil {
			return said(codeSigninFailed, textSigninFailed, ""), false
		}
		return nil, true
	case <-call.Done():
		return nil, false
	case <-r.after(signInWait):
		return said(codeSigninPending, textSigninPending, ""), false
	}
}

// startFlow asks the issuer for a device authorization, shows its link through the client's URL
// prompt, and polls for the token in the background, saving it where `maku login` does. The
// goroutine is the relay's: Serve waits for it, and ctx, the session's, stops it. The prompt's
// answer is not waited for and changes nothing, as with the approval link.
func (r *Relay) startFlow(ctx context.Context) (*deviceFlow, error) {
	g, err := startDeviceGrant(ctx, r.Login.HC, r.Login.Config)
	if err != nil {
		return nil, err
	}
	link, complete := g.link()
	if !authn.HTTPSEndpoint(link) {
		return nil, errInsecureLink
	}
	f := &deviceFlow{done: make(chan struct{})}
	r.bg.Go(func() {
		defer close(f.done)
		poll, cancel := ctx, context.CancelFunc(func() {})
		if g.da.Expiry.IsZero() {
			poll, cancel = context.WithTimeout(ctx, maxDeviceWait)
		}
		defer cancel()
		tok, err := g.token(poll)
		if err == nil {
			err = SaveToken(r.Login.TokenPath, tok)
		}
		f.err = err
		switch {
		case ctx.Err() != nil: // the session ended: nothing to say, no one to tell
		case err != nil:
			r.log().Info("signin failed", "reason", signInReason(err))
		default:
			r.log().Info("signin done")
			r.backOnline(true)
		}
	})
	code := OneLine(g.da.UserCode)
	msg := "Sign in to Maku. Your code is " + code + ": check that the page shows the same one."
	if !complete {
		msg = "Sign in to Maku. Enter the code " + code + " on the page that opens."
	}
	r.mu.Lock()
	r.nextID++
	id := "maku-" + strconv.Itoa(r.nextID)
	r.mu.Unlock()
	r.write(map[string]any{"jsonrpc": "2.0", "id": id, "method": "elicitation/create", "params": map[string]any{
		"mode": "url", "elicitationId": id, "url": link, "message": msg}})
	r.log().Info("signin started")
	return f, nil
}

// signInReason is why a sign-in ended, as a code alone: nothing the issuer wrote is logged.
func signInReason(err error) string {
	var re *oauth2.RetrieveError
	switch {
	case errors.Is(err, errInsecureLink):
		return "insecure_link"
	case errors.Is(err, context.DeadlineExceeded):
		return "expired"
	case errors.As(err, &re) && (re.ErrorCode == "access_denied" || re.ErrorCode == "expired_token"):
		return re.ErrorCode
	}
	return "error"
}

// localSignedIn is whether a local tool may run. Its calls to the broker need a token, so a
// signed-out one signs in first, as a relayed call does; a refusal is answered here, and the
// call's entry released.
func (r *Relay) localSignedIn(ctx context.Context, m message, e *localEntry) bool {
	if _, err := r.Token(e.ctx); err == nil {
		return true
	}
	refusal, ok := r.signedIn(ctx, e.ctx)
	if ok {
		return true
	}
	r.mu.Lock()
	live := !e.cancelled && e.ctx.Err() == nil // a cancelled request is never answered
	r.mu.Unlock()
	r.release(e)
	if refusal != nil && live {
		r.write(mcpwire.Response(m.ID, refusal, nil))
	}
	return false
}
