// SPDX-License-Identifier: Apache-2.0

package mergepolicy

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/Smana/maku/internal/factory/config"
)

// ErrNotResolved is a class the file does not resolve: no binding names it, or its binding is refused.
var ErrNotResolved = errors.New("mergepolicy: the file does not resolve the class")

// Digest is the SHA-256 hex digest of a resolved class in the form resolvedChange compares: the
// class and its approval subset, never the policy generation. A promotion's want is this digest
// (RP4): the class is what is promoted, so a comment or another class's edit leaves it unchanged.
func Digest(r Resolved) string {
	if r.Approval == nil {
		r.Approval = []string{} // resolvedChange's slices.Equal sees nil and empty alike
	}
	sum := sha256.Sum256([]byte(jsonOf(struct {
		Class    config.Class `json:"class"`
		Approval []string     `json:"approval"`
	}{r.Class, r.Approval})))
	return hex.EncodeToString(sum[:])
}

// DigestOf is the Digest of class as body resolves it for repository under the current config:
// the want of a promotion that proposes body. ErrNotResolved when the repository has no listed bindings or body does not resolve the class.
func (w *Watch) DigestOf(repository string, body []byte, class string) (string, error) {
	cfg := w.Cfg.Current()
	rc := w.listed(cfg, repository)
	if rc == nil {
		return "", ErrNotResolved
	}
	f, err := Parse(body)
	if err != nil {
		return "", err
	}
	rep, err := ValidateFile(f, rc, cfg)
	if err != nil {
		return "", err
	}
	r, ok := rep.Classes[class]
	if !ok {
		return "", ErrNotResolved
	}
	return Digest(r), nil
}

// Served is a class as the watcher serves it from its last read: the class's Digest, the read
// file's SHA-256, whether the file says live, and whether a demotion holds it in shadow.
type Served struct {
	Digest  string
	Hash    string
	Live    bool
	Demoted bool
	Read    time.Time
}

// Served is class as repository's last read resolves it; false when there is no read, the last
// read is invalid, or it does not resolve the class.
func (w *Watch) Served(repository, class string) (Served, bool) {
	key := strings.ToLower(repository)
	w.mu.RLock()
	defer w.mu.RUnlock()
	s, ok := w.state[key]
	if !ok || s.Err != nil {
		return Served{}, false
	}
	r, ok := s.Classes[class]
	if !ok {
		return Served{}, false
	}
	_, demoted := w.demoted[key][class]
	return Served{Digest: Digest(r), Hash: s.Hash, Live: r.Class.Live, Demoted: demoted, Read: s.Read}, true
}
