// SPDX-License-Identifier: Apache-2.0

// Package taskid derives Task names from idempotency keys (§1, §4): the first 8 characters
// of the lowercase, unpadded RFC 4648 base32 of sha256(key), so [a-z2-7]{8} as C2 requires.
// The names are the dedup, so a key's format never changes between releases.
package taskid

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Name is the Task name for an idempotency key.
func Name(key string) string {
	sum := sha256.Sum256([]byte(key))
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(sum[:]))[:8]
}

// Run is the deterministic id of task's nth run (R48). The reconciler names its claims and
// reservations with it; the meter recognises a Queued task's next run by it (#55).
func Run(task string, n int) string { return Name(task + ":run:" + strconv.Itoa(n)) }

// Random is a fresh C2 id for a run or a brief's nonce: 5 random bytes are exactly 8 base32
// characters.
func Random() string {
	var b [5]byte
	_, _ = rand.Read(b[:]) // crypto/rand never fails on Linux; Go 1.24 aborts rather than return an error
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b[:]))
}

// IssueKey is an issue task's key; gen counts every factory/ready label event on the issue (R4).
func IssueKey(repo string, number, gen int) string {
	return fmt.Sprintf("github:issue:%s#%d:gen%d", repo, number, gen)
}

// ReviewKey is a pull-request review task's key; gen counts every factory/review label event on the PR (phase F4).
func ReviewKey(repo string, number, gen int) string {
	return fmt.Sprintf("github:review:%s#%d:gen%d", repo, number, gen)
}

// FixKey is the change task filed by a maintainer's /factory fix on a completed report task (phase F5).
func FixKey(repo string, issue int, reportTask string) string {
	return fmt.Sprintf("github:fix:%s#%d:%s", repo, issue, reportTask)
}

// ProjectKey is a project's key: its umbrella issue. A Project is named Name(ProjectKey(...)), and
// that name is the project's id in every URL and argument, so the format never changes.
func ProjectKey(repo string, issue int) string {
	return fmt.Sprintf("github:project:%s#%d", repo, issue)
}

// SplitKey keys a split's part k (splitter design SL7): one Task per part of a parent, whatever replays.
func SplitKey(parent string, k int) string { return fmt.Sprintf("split:%s/%d", parent, k) }

// RunloreKey dedups "while a task for it is open" (§1): the caller checks openness.
func RunloreKey(alert, resourceRef string) string {
	return fmt.Sprintf("runlore:%s:%s", alert, resourceRef)
}

// IncidentKey is what a finding's task is named from: its dedup key, the UTC hour it arrived in and
// gen, one more than the tasks the key already has. gen alone is not unique (#885): a rebuilt
// cluster holds no Task and counts from 1 again, while the broker still holds the earlier
// incident's room under that id. The hour is coarse so that two replicas handling one replay agree
// on the name, and the second loses on AlreadyExists.
func IncidentKey(key string, at time.Time, gen int) string {
	return fmt.Sprintf("%s:%s:gen%d", key, at.UTC().Format("2006-01-02T15"), gen)
}

// ScheduleKey is a scheduled task's key: one per schedule and firing time, in UTC.
func ScheduleKey(name string, at time.Time) string {
	return fmt.Sprintf("schedule:%s:%s", name, at.UTC().Format(time.RFC3339))
}

// RoutineKey is a scheduled routine task's idempotency key: one per repository, routine, and UTC firing slot.
func RoutineKey(repo, name string, slot time.Time) string {
	return fmt.Sprintf("routine:%s:%s:%s", repo, name, slot.UTC().Format(time.RFC3339))
}

// ManualRoutineKey is a manually triggered routine task's idempotency key.
func ManualRoutineKey(repo, name, idempotencyKey string) string {
	return fmt.Sprintf("routine:%s:%s:manual:%s", repo, name, idempotencyKey)
}

// DefaultBranchRedRoutineKey keys one defaultBranchRed routine firing per (repo, routine, first red head SHA) (D14).
func DefaultBranchRedRoutineKey(repo, name, firstRedSHA string) string {
	return fmt.Sprintf("routine:%s:%s:default-branch-red:%s", repo, name, firstRedSHA)
}

// RunloreRoutineKey keys a RunLore-triggered routine task for dedup while open (D15).
func RunloreRoutineKey(repo, name, alert, resourceRef string) string {
	return fmt.Sprintf("routine:%s:%s:runlore:%s:%s", repo, name, alert, resourceRef)
}

// CoordinationChildKey keys one generation of a coordination child (v4 MR2): one Task per parent,
// child, plan version and generation, whatever replays. Generation 1 is a child's first.
func CoordinationChildKey(parent, childID string, version, generation int) string {
	return fmt.Sprintf("coordination:%s/%s:v%d:gen%d", parent, childID, version, generation)
}

// CoordinationIntegrationKey keys one integration attempt of a coordination parent (v4 MR10): its
// purpose, the hash of its immutable manifest and its attempt number, so another subject byte is
// another Task and a replay of the same attempt creates nothing twice.
func CoordinationIntegrationKey(parent, purpose, manifestHash string, attempt int) string {
	return fmt.Sprintf("coordination:%s/integration:%s:%s:a%d", parent, purpose, manifestHash, attempt)
}
