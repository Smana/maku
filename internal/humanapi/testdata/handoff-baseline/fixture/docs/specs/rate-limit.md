# Rate limit login attempts

**Goal:** slow down password guessing in `internal/auth`.

**Requirements**
- Add an exported `ErrTooManyAttempts` sentinel error and a concurrency-safe in-memory `Limiter` in `internal/auth/limiter.go` with `NewLimiter(now func() time.Time) *Limiter` (using `time.Now` when `now` is nil) and `(*Limiter).Authenticate(store map[string]string, user, password string, d time.Duration) (Session, error)` wrapping `Authenticate`.
- Allow at most 5 failed attempts per user within a 15-minute rolling window; the sixth failed attempt (and any further attempt until the oldest failure leaves the window) returns `ErrTooManyAttempts` without calling `Authenticate`.
- A successful authentication clears that user's failure history.
- No new dependency.

**Scope:** `internal/auth/` only.

**Acceptance check:** `go test -race ./internal/auth/...` passes, with deterministic clock-injected tests covering the sixth failed attempt, window expiry, and reset after a successful login.

**Out of scope:** limits per IP address, persistence, HTTP handlers.
