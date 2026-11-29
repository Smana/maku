// SPDX-License-Identifier: Apache-2.0

package adapt

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"
)

// Job protocol bounds (PR 7 Task 2).
const (
	MaxJobLeaseTTL     = 15 * time.Minute
	MaxJobOutputBytes  = MaxBundleBytes + (32 << 10)
	ScopeCandidateOnly = "candidate_artifact_export"
)

// Closed job protocol errors.
var (
	ErrLeaseInvalid      = errors.New("adapt: job lease invalid or expired")
	ErrLeaseScopeRefused = errors.New("adapt: job lease scope mismatch")
	ErrOutputInvalid     = errors.New("adapt: job output invalid or exceeds bounds")
)

// JobLease is a short-lived, single-repository, single-candidate-branch credential token minted
// for one isolated adaptation job. It carries zero production, holdout, or promotion scopes.
type JobLease struct {
	JobID           string    `json:"jobID"`
	Repository      string    `json:"repository"`
	CandidateBranch string    `json:"candidateBranch"`
	Scope           string    `json:"scope"`
	IssuedAt        time.Time `json:"issuedAt"`
	ExpiresAt       time.Time `json:"expiresAt"`
	Signature       string    `json:"signature"`
}

// JobOutput is the bounded artifact payload exported through the evaluator-controlled output path.
type JobOutput struct {
	JobID      string         `json:"jobID"`
	Repository string         `json:"repository"`
	BaseCommit string         `json:"baseCommit"`
	Kind       string         `json:"kind"`
	Summary    string         `json:"summary"`
	Files      []FileChange   `json:"files"`
	Reproducer *ReproducerRef `json:"reproducer,omitempty"`
}

// JobProtocol mints and verifies short-lived adaptation job leases and ingests bounded job outputs
// strictly into an isolated candidate branch without touching production refs.
type JobProtocol struct {
	Secret []byte
	Now    func() time.Time
}

func (p *JobProtocol) now() time.Time {
	if p != nil && p.Now != nil {
		return p.Now().UTC()
	}
	return time.Now().UTC()
}

// IssueLease mints a short-lived credential scoped strictly to one repository and candidate branch.
func (p *JobProtocol) IssueLease(spec AdaptationSandboxSpec, ttl time.Duration) (JobLease, error) {
	if len(p.Secret) < 16 {
		return JobLease{}, fmt.Errorf("%w: signing secret too short", ErrLeaseInvalid)
	}
	if err := spec.Validate(); err != nil {
		return JobLease{}, err
	}
	if ttl <= 0 || ttl > MaxJobLeaseTTL {
		ttl = MaxJobLeaseTTL
	}
	now := p.now()
	l := JobLease{
		JobID:           spec.JobID,
		Repository:      spec.Repository,
		CandidateBranch: spec.CandidateBranch,
		Scope:           ScopeCandidateOnly,
		IssuedAt:        now,
		ExpiresAt:       now.Add(ttl),
	}
	l.Signature = p.sign(l)
	return l, nil
}

// VerifyLease checks signature, expiry, single-scope confinement, and exact job/repo/branch match.
func (p *JobProtocol) VerifyLease(l JobLease, jobID, repo, branch string) error {
	if len(p.Secret) < 16 {
		return ErrLeaseInvalid
	}
	if l.Scope != ScopeCandidateOnly {
		return fmt.Errorf("%w: unexpected scope %q", ErrLeaseScopeRefused, l.Scope)
	}
	if l.JobID != jobID || l.Repository != repo || l.CandidateBranch != branch {
		return fmt.Errorf("%w: lease target mismatch", ErrLeaseScopeRefused)
	}
	if !p.now().Before(l.ExpiresAt) || l.ExpiresAt.Sub(l.IssuedAt) > MaxJobLeaseTTL {
		return ErrLeaseInvalid
	}
	want := p.sign(l)
	if !hmac.Equal([]byte(want), []byte(l.Signature)) {
		return ErrLeaseInvalid
	}
	return nil
}

// AcceptOutput strictly decodes raw job output, verifies the job lease and allow-list, and converts
// it into a content-addressed Bundle ready for isolated candidate-branch recording.
func (p *JobProtocol) AcceptOutput(
	_ context.Context,
	lease JobLease,
	raw []byte,
	spec AdaptationSandboxSpec,
	dataClass, policyHash, validityEpoch string,
	sourceLessonIDs []string,
) (Bundle, error) {
	if len(raw) == 0 || len(raw) > MaxJobOutputBytes {
		return Bundle{}, fmt.Errorf("%w: output size %d out of bounds", ErrOutputInvalid, len(raw))
	}
	if err := p.VerifyLease(lease, spec.JobID, spec.Repository, spec.CandidateBranch); err != nil {
		return Bundle{}, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var out JobOutput
	if err := dec.Decode(&out); err != nil {
		return Bundle{}, fmt.Errorf("%w: %w", ErrOutputInvalid, err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return Bundle{}, fmt.Errorf("%w: trailing JSON", ErrOutputInvalid)
	}
	if out.JobID != spec.JobID || out.Repository != spec.Repository || out.BaseCommit != spec.BaseCommit {
		return Bundle{}, fmt.Errorf("%w: output target does not match sandbox spec", ErrOutputInvalid)
	}
	b := Bundle{
		ID:                   spec.JobID,
		Repository:           spec.Repository,
		Kind:                 out.Kind,
		DataClass:            dataClass,
		BaseCommit:           spec.BaseCommit,
		ExperimentPolicyHash: policyHash,
		ValidityEpoch:        validityEpoch,
		Reproducer:           out.Reproducer,
		SourceLessonIDs:      sourceLessonIDs,
		Summary:              out.Summary,
		Files:                out.Files,
	}
	b.ContentSHA = b.CanonicalContentSHA()
	if err := b.Validate(spec.AllowedPaths); err != nil {
		return Bundle{}, err
	}
	return b, nil
}

func (p *JobProtocol) sign(l JobLease) string {
	mac := hmac.New(sha256.New, p.Secret)
	_, _ = fmt.Fprintf(mac, "%s|%s|%s|%s|%d|%d",
		l.JobID, l.Repository, l.CandidateBranch, l.Scope, l.IssuedAt.UnixNano(), l.ExpiresAt.UnixNano())
	return hex.EncodeToString(mac.Sum(nil))
}
