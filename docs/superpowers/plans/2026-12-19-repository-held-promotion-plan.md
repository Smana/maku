# Promotion for repository-held merge policies: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Under `classAuthority: repository`, maku opens a one-line promotion pull request on the repository itself, records the commit as an intent on `Repository.status.promotions`, and lifts the watcher's demotion once a verified, maintainer-merged, unchanged merge is read. A demoted policy whose relaxation was meant is lifted the same way.

**Architecture:** `promote.Service.OpenFor` branches on `cfg.RepositoryAuthoritative(rc)`. The repository branch writes a branch and a commit as the writer App, then the intent (through the status writer), then the pull request. A new `promote.Recognizer` runs on every replica. On the leader it checks each open intent against GitHub and the evidence vetoes, then calls the guarded `mergepolicy.Watch.LiftDemotion`. On every replica it re-applies the lifts the leader recognised, because each replica's watcher demotes on its own read. The watcher's fail-safe `demote` path is not touched. The central GitOps path stays as it is.

**Tech Stack:** Go 1.27 (stdlib `testing`, controller-runtime fake client, `httptest`), kubebuilder/controller-gen CRDs, OpenTelemetry metrics, TypeScript + vitest (`web/`), Hugo reader docs.

**Spec:** `docs/superpowers/specs/2026-12-19-repository-held-promotion-design.md`. Read it with this plan. Decision numbers (RP1 to RP13, A1 to A4) refer to it.

## Global Constraints

- **TDD.** Write the failing test first, run it and see it fail, then write the least code that passes.
- **Tests:** table-driven `t.Run` by default, and case names state the behaviour. Use stdlib `testing` only: no testify, gomock or mockery. Write hand-written `fake…` structs for the consumer's interface, and assert behaviour, not call sequences, except where the spec makes the order the behaviour (RP12: commit, then intent, then PR).
- **`-race` always.** Heavy Go suites run **one at a time**, because the laptop OOMs. Each task verifies only its own packages (`go test -race -count=1 ./internal/factory/promote/...`). `task check` runs once, in the final task.
- **Idioms:**
  - Wrap errors with `%w` and compare them with `errors.Is` / `errors.As`.
  - Use typed sentinels for what callers branch on, and map them to status codes in one place per API.
  - Inject `log/slog` (never `slog.Default()`) and the clock (`Now func() time.Time`). No `time.Sleep` outside tests.
  - `ctx` comes first on every function that does I/O.
- **Every exported symbol has a doc comment** stating its contract (`revive`).
- **SPDX:** every new `.go` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- **Metrics:**
  - Create new instruments with the old `agent_factory_*` prefix. They are served as `maku_factory_*`.
  - Label values are bounded: `repository` goes through `s.repository(...)`, `class` is config-bounded, and `outcome` comes from a closed list.
  - Never put a payload or a PR text in a label, a log or an error.
- **CRD:** after a change to `api/factory/v1alpha1`, run `task crd:gen` and commit everything it regenerates (`config/crd`, `api`, `charts`, `schemas`, `website/static/schemas`). `task crd:check` must pass.
- **UI:** a change in `web/` needs vitest tests, `npm run typecheck`, and a rebuilt, committed bundle in `internal/humanapi/ui/dist/` (`task ui:check`).
- **Docs:**
  - Reader pages pass `task docs`.
  - They are timeless and human-readable: no PR numbers, no per-row status tags.
  - Never write "harness profile", "capability profile", "egress profile" or "trio".
- **Lint** only through `task lint`, never a bare `golangci-lint run`.
- **Commits:** conventional style, in English, with **no** `Co-Authored-By` and **no** "Generated with" lines. Commit after each task. Do not push.
- **Never override `HOME`.** At most three subagents at once.

## Slice map (the spec's rollout, in order)

| Spec slice | Tasks |
|---|---|
| 1. `PromotionIntent`, the status writer keeping it, the `LiftDemotion` guard | 1, 2, 3 |
| 2. `Open` on a repository-held class (raise), `bodyFor`, `Status`, metric `opened` | 4, 5, 6, 7 |
| 3. `Recognizer`, outcomes and their metric, PR comments | 8, 9 |
| 4. `ProposeLift` and the report's lift proposal | 10, 11 |
| 5. Card, `explain`, `promote`, reader pages (optional ruleset included) | 12, 13, 14 |
| Gate | 15 |

The gcp-0 live check (spec §Tests, "Live check on gcp-0") is a **manual follow-up** after Task 15 and is not a task here.

## File Structure

| File | Change | Responsibility |
|---|---|---|
| `api/factory/v1alpha1/factoryconfig_types.go` | modify | `PromotionIntent`, its kind and state constants, `RepositoryStatus.Promotions` |
| `api/factory/v1alpha1/factoryconfig_crd_test.go` | modify | CRD carries the promotions map |
| `config/crd/…`, `charts/…`, `schemas/…`, `website/static/schemas/…`, `api/factory/v1alpha1/zz_generated.deepcopy.go` | regenerate | `task crd:gen` |
| `internal/factory/mergepolicy/served.go` | create | `Digest`, `ErrNotResolved`, `(*Watch).DigestOf`, `Served`, `(*Watch).Served` |
| `internal/factory/mergepolicy/served_test.go` | create | `TestLiftDemotionGuard`, digest and served tests |
| `internal/factory/mergepolicy/watch.go` | modify | `LiftDemotion` gains `want` and the guard |
| `internal/factory/mergepolicy/watch_test.go` | modify | existing explicit-lift test passes `want` |
| `internal/factory/statuswriter/promotions.go` | create | `Promotions`, `AllPromotions`, `PutPromotion`, `DropPromotion`, `ErrNoRepositoryObject` |
| `internal/factory/statuswriter/promotions_test.go` | create | put/drop, keep-on-conflict |
| `internal/factory/statuswriter/desired.go`, `writer.go` | modify | status pass keeps stored promotions |
| `internal/factory/statuswriter/desired_test.go` | modify | `TestKeepsPromotions` |
| `internal/factory/forge/policychange.go`, `policychange_test.go` | modify | `CommitFile` returns the commit SHA |
| `internal/factory/fmetrics/fmetrics.go`, `repository_test.go` | modify | `agent_factory_policy_promotions_total`, `PolicyPromotion` |
| `internal/factory/promote/promote.go` | modify | `OpenFor`, `openInRepository`, `Status` for a repository-held class, interfaces, refusals, outcomes |
| `internal/factory/promote/held_test.go` | create | repository-held open/status tests and the shared rig |
| `internal/factory/promote/recognize.go` | create | `Recognizer` |
| `internal/factory/promote/recognize_test.go` | create | `TestRecognize` and friends |
| `internal/factory/api/promote.go`, `evidence.go`, `promote_test.go`, `evidence_test.go` | modify | refusal mapping, the requester |
| `internal/humanapi/policy.go`, `policy_test.go` | modify | forward refusals; `kind` and `head`; close a failed promotion's record |
| `internal/app/factory.go`, `factory_repos.go`, `factory_live_test.go` | modify | wiring, `promotionWriter`, `elected` |
| `internal/factory/evidence/promote.go`, `promote_test.go` | modify | `ProposeLift` |
| `internal/factory/evidence/service.go`, `service_test.go` | modify | lift proposal; no `EditURL` for a repository-held class; corrected `Proposal` comment |
| `web/src/settings.ts`, `web/src/class-card.ts`, `web/src/settings-api.ts` | modify | card sentences, intent line, refusal words |
| `web/test/class-card.test.ts`, `web/test/bindings.test.ts` | modify | vitest |
| `internal/humanapi/ui/dist/**` | rebuild | committed bundle |
| `internal/maku/policy.go` | modify | 201 accepted; `PromotionReply` |
| `internal/app/maku_policy_online.go`, `maku_policy_online_test.go` | modify | `promote` output and refusals; `explain` sentences |
| `website/content/docs/operate/merge-policies.md` | modify | demotions, repository promotion, optional ruleset |
| `website/content/docs/reference/merge-policies.md` | modify | tightening paragraph, promotion section, troubleshooting |
| `website/content/docs/use/automation/policies-pages.md`, `use/automation/merge-policies.md` | modify | reader wording |
| `website/content/docs/reference/metrics.md` | modify | the new metric row |

---

### Task 1: `PromotionIntent` on `Repository.status`

**Files:**
- Modify: `api/factory/v1alpha1/factoryconfig_types.go` (`RepositoryStatus` at line 232; add the type after `BindingStatus`, which ends near line 328)
- Modify: `api/factory/v1alpha1/factoryconfig_crd_test.go` (append a test)
- Regenerate: `task crd:gen` outputs

**Interfaces:**
- Produces:
  - `v1alpha1.PromotionIntent{Class, Kind string; PullRequest int; Branch, Head, Want, OpenedBy, RequestedBy string; Threshold int; OpenedAt metav1.Time; State, Reason, LiftedHash string}`.
  - `RepositoryStatus.Promotions []PromotionIntent`.
  - Constants `PromotionKindRaise="raise"`, `PromotionKindLift="lift"`, `PromotionOpen="open"`, `PromotionChanged="changed"`, `PromotionClassChanged="class_changed"`, `PromotionVetoed="vetoed"`, `PromotionRecognized="recognized"`.
  - `LiftedHash` is an addition to the spec's shape. Task 8 explains why: every replica re-applies a recognised lift of that exact file.

- [ ] **Step 1: Write the failing CRD test.** Append it to `api/factory/v1alpha1/factoryconfig_crd_test.go`:

```go
// RP11: a Repository's promotion intents are a map keyed by class, at most 32, each head and
// digest a fixed-length lowercase hex string, each state one of five.
func TestRepositoryCRDCarriesPromotionIntents(t *testing.T) {
	_, crd := readCRD(t, "repositories")
	p, ok := crd.Spec.Versions[0].Schema.OpenAPIV3Schema.Properties["status"].Properties["promotions"]
	if !ok {
		t.Fatal("repositories status declares no promotions")
	}
	if p.XListType == nil || *p.XListType != "map" || len(p.XListMapKeys) != 1 || p.XListMapKeys[0] != "class" ||
		p.MaxItems == nil || *p.MaxItems != 32 {
		t.Fatalf("promotions: listType %v keys %v maxItems %v", p.XListType, p.XListMapKeys, p.MaxItems)
	}
	item := p.Items.Schema.Properties
	for field, pattern := range map[string]string{"head": "^[0-9a-f]{40}$", "want": "^[0-9a-f]{64}$", "liftedHash": "^[0-9a-f]{64}$"} {
		if item[field].Pattern != pattern {
			t.Errorf("%s pattern %q, want %q", field, item[field].Pattern, pattern)
		}
	}
	if got := len(item["state"].Enum); got != 5 {
		t.Errorf("state enum has %d values, want 5", got)
	}
	if got := len(item["kind"].Enum); got != 2 {
		t.Errorf("kind enum has %d values, want 2", got)
	}
}
```

- [ ] **Step 2: Run it and watch it fail.**

Run: `go test -race -count=1 -run 'TestRepositoryCRDCarriesPromotionIntents' ./api/factory/v1alpha1/`
Expected: FAIL with `repositories status declares no promotions`.

- [ ] **Step 3: Add the field.** In `RepositoryStatus` (`factoryconfig_types.go`), after the `Config *RepositoryConfigStatus` field, add:

```go
	// Promotions are the promotion pull requests the factory opened on the repository's own policy
	// file, one per class, replaced by the class's next request (RP11). Only the factory writes them:
	// Open adds one, the recognizer alone moves its state.
	// +listType=map
	// +listMapKey=class
	// +kubebuilder:validation:MaxItems=32
	// +optional
	Promotions []PromotionIntent `json:"promotions,omitempty"`
```

- [ ] **Step 4: Add the type.** After the `BindingStatus` type, add:

```go
// The kinds and states of a PromotionIntent (RP1, RP8).
const (
	// PromotionKindRaise takes a shadow class live; PromotionKindLift serves a demoted live class
	// as written.
	PromotionKindRaise = "raise"
	PromotionKindLift  = "lift"

	// PromotionOpen waits for the merge and the watcher's read; the others are final.
	PromotionOpen         = "open"
	PromotionChanged      = "changed"
	PromotionClassChanged = "class_changed"
	PromotionVetoed       = "vetoed"
	PromotionRecognized   = "recognized"
)

// PromotionIntent is a promotion pull request the factory opened on the repository's own policy
// file: the one change it recognises as this class's step to live (RP1, RP2).
type PromotionIntent struct {
	// +kubebuilder:validation:MaxLength=63
	Class string `json:"class"`
	// +kubebuilder:validation:Enum=raise;lift
	Kind string `json:"kind"`
	// PullRequest is 0 between the commit and the pull request (RP12).
	// +kubebuilder:validation:Minimum=0
	// +optional
	PullRequest int `json:"pullRequest,omitempty"`
	// +kubebuilder:validation:MaxLength=255
	Branch string `json:"branch"`
	// Head is the commit the factory wrote: the merge of any other head promotes nothing (RP2.3).
	// +kubebuilder:validation:Pattern=`^[0-9a-f]{40}$`
	// +kubebuilder:validation:MaxLength=40
	Head string `json:"head"`
	// Want is the SHA-256 of the resolved class as proposed (mergepolicy.Digest, RP4).
	// +kubebuilder:validation:Pattern=`^[0-9a-f]{64}$`
	// +kubebuilder:validation:MaxLength=64
	Want string `json:"want"`
	// OpenedBy is the writer App's login, the pull request's author (RP2.4).
	// +kubebuilder:validation:MaxLength=64
	OpenedBy string `json:"openedBy"`
	// RequestedBy is the maintainer's principal as the factory API authenticated it.
	// +kubebuilder:validation:MaxLength=64
	// +optional
	RequestedBy string `json:"requestedBy,omitempty"`
	// Threshold is the agreed-decision minimum the request was checked against.
	// +kubebuilder:validation:Minimum=0
	// +optional
	Threshold int         `json:"threshold,omitempty"`
	OpenedAt  metav1.Time `json:"openedAt"`
	// +kubebuilder:validation:Enum=open;changed;class_changed;vetoed;recognized
	State string `json:"state"`
	// Reason is a blocker code, or merged_by_other, when State is vetoed.
	// +kubebuilder:validation:MaxLength=64
	// +optional
	Reason string `json:"reason,omitempty"`
	// LiftedHash is the SHA-256 of the policy file whose demotion the recognizer lifted: every
	// replica lifts its own demotion of that file, and of no other.
	// +kubebuilder:validation:Pattern=`^[0-9a-f]{64}$`
	// +kubebuilder:validation:MaxLength=64
	// +optional
	LiftedHash string `json:"liftedHash,omitempty"`
}
```

- [ ] **Step 5: Regenerate.**

Run: `task crd:gen && git status --short`
Expected: modified `api/factory/v1alpha1/zz_generated.deepcopy.go`, `config/crd/maku.ogenki.io_repositories.yaml`, and the chart and schema copies of that CRD.

- [ ] **Step 6: Run the CRD tests.**

Run: `go test -race -count=1 -run 'TestRepositoryCRDCarriesPromotionIntents|TestFactoryResourceCRDs' ./api/factory/v1alpha1/`
Expected: PASS. `TestFactoryResourceCRDsBoundEveryStringListAndMap` covers the new strings' bounds (`openedAt` is `format: date-time`).

- [ ] **Step 7: Commit.**

```bash
git add api config/crd charts schemas website/static/schemas
git commit -m "feat(api): record repository-held promotion intents on Repository.status"
```

---

### Task 2: the `LiftDemotion` guard, `Digest` and `Served`

**Files:**
- Create: `internal/factory/mergepolicy/served.go`
- Create: `internal/factory/mergepolicy/served_test.go`
- Modify: `internal/factory/mergepolicy/watch.go:394-410` (`LiftDemotion`)
- Modify: `internal/factory/mergepolicy/watch_test.go:221-244` (`TestDemotionLiftsOnShadowOrExplicitLift`)

**Interfaces:**
- Consumes: `jsonOf` (`structural.go:115`), `Parse`, `ValidateFile`, `(*Watch).listed`, `w.state`, `w.demoted`.
- Produces:
  - `func Digest(r Resolved) string`
  - `var ErrNotResolved`
  - `func (w *Watch) DigestOf(repository string, body []byte, class string) (string, error)`
  - `type Served struct{ Digest, Hash string; Live, Demoted bool; Read time.Time }`
  - `func (w *Watch) Served(repository, class string) (Served, bool)`
  - `func (w *Watch) LiftDemotion(ctx context.Context, repository, class, want string) bool`

- [ ] **Step 1: Write the failing tests.** Create `internal/factory/mergepolicy/served_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package mergepolicy

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"
)

// RP10: LiftDemotion lifts only a demoted class whose current read resolves to want, and says so.
func TestLiftDemotionGuard(t *testing.T) {
	digest := func(t *testing.T, w *Watch, body string) string {
		t.Helper()
		d, err := w.DigestOf("o/r", []byte(body), "docs-links")
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	relaxed := func(t *testing.T, w *Watch) {
		w.Observe(t.Context(), "o/r", []byte(liveDocs))
		w.Observe(t.Context(), "o/r", []byte(looserDocs))
	}
	for name, tc := range map[string]struct {
		setup   func(t *testing.T, w *Watch)
		want    func(t *testing.T, w *Watch) string
		lifted  bool
		demoted int
	}{
		"lifts when the served class equals want": {setup: relaxed,
			want: func(t *testing.T, w *Watch) string { return digest(t, w, looserDocs) }, lifted: true},
		"keeps it when want differs": {setup: relaxed,
			want: func(t *testing.T, w *Watch) string { return digest(t, w, liveDocs) }, demoted: 1},
		"an empty want never lifts": {setup: relaxed,
			want: func(*testing.T, *Watch) string { return "" }, demoted: 1},
		"a seeded demotion compares against the current read": {
			setup: func(t *testing.T, w *Watch) {
				w.SeedDemotions(t.Context(), "o/r", map[string]string{"docs-links": "abc"})
				w.Observe(t.Context(), "o/r", []byte(looserDocs))
			},
			want: func(t *testing.T, w *Watch) string { return digest(t, w, looserDocs) }, lifted: true},
		"a seeded demotion before any read is kept": {
			setup: func(t *testing.T, w *Watch) {
				w.SeedDemotions(t.Context(), "o/r", map[string]string{"docs-links": "abc"})
			},
			want: func(t *testing.T, w *Watch) string { return digest(t, w, looserDocs) }, demoted: 1},
		"no demotion is a no-op": {
			setup: func(t *testing.T, w *Watch) { w.Observe(t.Context(), "o/r", []byte(liveDocs)) },
			want:  func(t *testing.T, w *Watch) string { return digest(t, w, liveDocs) }},
	} {
		t.Run(name, func(t *testing.T) {
			w, r, _ := authorityRig()
			tc.setup(t, w)
			before := len(r.demoted)
			kicks := 0
			w.OnDemotionChange = func() { kicks++ }
			got := w.LiftDemotion(t.Context(), "o/r", "docs-links", tc.want(t, w))
			if got != tc.lifted || len(w.Demotions("o/r")) != tc.demoted {
				t.Fatalf("lifted %v, demotions %v; want lifted %v and %d demoted", got, w.Demotions("o/r"), tc.lifted, tc.demoted)
			}
			if tc.lifted && (kicks != 1 || len(r.demoted) != before+1 || r.demoted[len(r.demoted)-1] != "docs-links:0") {
				t.Fatalf("a lift is counted and kicked once: kicks %d, %v", kicks, r.demoted)
			}
			if !tc.lifted && (kicks != 0 || len(r.demoted) != before) {
				t.Fatalf("no lift, no count, no kick: kicks %d, %v", kicks, r.demoted)
			}
		})
	}
	// The tightening lift (demote, watch.go) is unchanged by the guard.
	w, _, _ := authorityRig()
	for _, body := range []string{liveDocs, looserDocs, tighterDocs} {
		w.Observe(t.Context(), "o/r", []byte(body))
	}
	if len(w.Demotions("o/r")) != 0 {
		t.Fatalf("a tightening edit no longer lifts: %v", w.Demotions("o/r"))
	}
}

// RP4: the digest is the served class's, never the file's: a comment does not change it, a cap does.
func TestDigestOfIsTheResolvedClass(t *testing.T) {
	w, _, _ := authorityRig()
	commented := "factory: aws-0\nmergePolicies:\n  - {name: docs-links, mode: live, maxModifiedLines: 10}  # meant\n  - {name: revert, mode: shadow}\n"
	a, err := w.DigestOf("o/r", []byte(liveDocs), "docs-links")
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := w.DigestOf("o/r", []byte(commented), "docs-links"); b != a {
		t.Fatalf("a comment changed the digest: %s %s", a, b)
	}
	if c, _ := w.DigestOf("o/r", []byte(looserDocs), "docs-links"); c == a || len(c) != 64 {
		t.Fatalf("a cap did not change the digest: %s %s", a, c)
	}
	if _, err := w.DigestOf("o/r", []byte(liveDocs), "nope"); !errors.Is(err, ErrNotResolved) {
		t.Fatalf("an unbound class resolved: %v", err)
	}
}

// Served is the last valid read's class: its digest and file hash, live or not, demoted or not.
func TestServedIsTheLastRead(t *testing.T) {
	w, _, _ := authorityRig()
	if _, ok := w.Served("o/r", "docs-links"); ok {
		t.Fatal("served before any read")
	}
	w.Observe(t.Context(), "o/r", []byte(liveDocs))
	w.Observe(t.Context(), "o/r", []byte(looserDocs))
	s, ok := w.Served("O/R", "docs-links")
	want, _ := w.DigestOf("o/r", []byte(looserDocs), "docs-links")
	sum := sha256.Sum256([]byte(looserDocs))
	if !ok || s.Digest != want || s.Hash != hex.EncodeToString(sum[:]) || !s.Live || !s.Demoted {
		t.Fatalf("%+v %v", s, ok)
	}
}
```

- [ ] **Step 2: Run them and watch them fail.**

Run: `go test -race -count=1 -run 'TestLiftDemotionGuard|TestDigestOfIsTheResolvedClass|TestServedIsTheLastRead' ./internal/factory/mergepolicy/`
Expected: build FAIL: `w.DigestOf undefined`, `too many arguments in call to w.LiftDemotion`.

- [ ] **Step 3: Create `internal/factory/mergepolicy/served.go`.**

```go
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
	sum := sha256.Sum256([]byte(jsonOf(struct {
		Class    config.Class `json:"class"`
		Approval []string     `json:"approval"`
	}{r.Class, r.Approval})))
	return hex.EncodeToString(sum[:])
}

// DigestOf is the Digest of class as body resolves it for repository under the current config:
// the want of a promotion that proposes body. ErrNotResolved when body does not resolve it.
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
```

- [ ] **Step 4: Replace `LiftDemotion` in `watch.go`.** Replace the whole function at lines 394-410:

```go
// LiftDemotion lifts class's demotion when, and only when, the class the current read resolves
// hashes to want (RP10): the promotion's recognizer calls it once the merge is verified. A
// demotion seeded from status (no relaxed class yet) compares against the current read too, and
// waits while there is none. It returns whether a demotion was lifted; it does nothing when the
// class is not demoted. The tightening lift (demote) and the "no longer live" lift (observe)
// are unchanged: each ends in the same delete, and the first one wins.
func (w *Watch) LiftDemotion(ctx context.Context, repository, class, want string) bool {
	if want == "" {
		return false
	}
	key := strings.ToLower(repository)
	w.mu.Lock()
	_, demoted := w.demoted[key][class]
	s, read := w.state[key]
	r, resolved := s.Classes[class]
	ok := demoted && read && s.Err == nil && resolved && Digest(r) == want
	if ok {
		delete(w.demoted[key], class)
	}
	w.mu.Unlock()
	if !ok {
		return false
	}
	if w.Metrics != nil {
		w.Metrics.PolicyDemoted(ctx, repository, class, false)
	}
	w.log().Info("repository merge policy demotion lifted", "repository", repository, "class", class, "hash", s.Hash)
	if w.OnDemotionChange != nil {
		w.OnDemotionChange()
	}
	return true
}
```

- [ ] **Step 5: Update the existing explicit-lift test.** In `watch_test.go`, replace line 228 (`w.LiftDemotion(t.Context(), "o/r", "docs-links")`) with:

```go
	want, err := w.DigestOf("o/r", []byte(looserDocs), "docs-links")
	if err != nil {
		t.Fatal(err)
	}
	if !w.LiftDemotion(t.Context(), "o/r", "docs-links", want) {
		t.Fatal("LiftDemotion of the served class did not lift")
	}
```

- [ ] **Step 6: Confirm there is no other caller.**

Run: `grep -rn "LiftDemotion(" --include=*.go . | grep -v internal/factory/mergepolicy/`
Expected: no output.

- [ ] **Step 7: Run the package.**

Run: `go test -race -count=1 ./internal/factory/mergepolicy/...`
Expected: PASS.

- [ ] **Step 8: Commit.**

```bash
git add internal/factory/mergepolicy
git commit -m "feat(mergepolicy): lift a demotion only when the served class is the promoted one"
```

---

### Task 3: the status writer keeps and edits promotions

**Files:**
- Create: `internal/factory/statuswriter/promotions.go`
- Create: `internal/factory/statuswriter/promotions_test.go`
- Modify: `internal/factory/statuswriter/desired.go:247-250` (`desirer.repository`)
- Modify: `internal/factory/statuswriter/writer.go:135-146` (the repositories' `set` closure)
- Modify: `internal/factory/statuswriter/desired_test.go` (append `TestKeepsPromotions`)

**Interfaces:**
- Consumes: `update(ctx, c, r, o, set)` (`writer.go:192`), `v1alpha1.PromotionIntent` (Task 1).
- Produces:
  - `var ErrNoRepositoryObject`
  - `func (w *Writer) Promotions(ctx context.Context, repository string) ([]v1alpha1.PromotionIntent, bool, error)`. The bool is false when no Repository object names the repository.
  - `func (w *Writer) AllPromotions(ctx context.Context) (map[string][]v1alpha1.PromotionIntent, error)`, keyed by `spec.repository`.
  - `func (w *Writer) PutPromotion(ctx context.Context, repository string, p v1alpha1.PromotionIntent) error`
  - `func (w *Writer) DropPromotion(ctx context.Context, repository, class string) error`

- [ ] **Step 1: Write the failing desired test.** Append it to `desired_test.go`:

```go
// RP11: a desired status keeps the stored promotions: only the promotion paths write them.
func TestKeepsPromotions(t *testing.T) {
	r := repoObj("app", repo, 1)
	r.Status.Promotions = []v1alpha1.PromotionIntent{{Class: "docs-links", State: v1alpha1.PromotionOpen, PullRequest: 93}}
	st := Desired(Inputs{Config: cfg(config.Repository{Name: repo})}, nil, []v1alpha1.Repository{r}, nil, nil, now).Repositories["app"]
	if len(st.Promotions) != 1 || st.Promotions[0].PullRequest != 93 || st.Promotions[0].State != v1alpha1.PromotionOpen {
		t.Fatalf("promotions %+v", st.Promotions)
	}
}
```

- [ ] **Step 2: Write the failing writer tests.** Create `promotions_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package statuswriter

import (
	"context"
	"errors"
	"strings"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/Smana/maku/api/factory/v1alpha1"
)

func intent(class string, pr int) v1alpha1.PromotionIntent {
	return v1alpha1.PromotionIntent{Class: class, Kind: v1alpha1.PromotionKindRaise, PullRequest: pr,
		Branch: "factory/promote-" + class + "-ba5e000", Head: strings.Repeat("c", 40), Want: strings.Repeat("d", 64),
		OpenedBy: "merger[bot]", OpenedAt: now, State: v1alpha1.PromotionOpen}
}

// RP11: an intent is put by class, replaced by the class's next, dropped by class, and read back by
// repository whatever its case; a repository no object names has nowhere to keep one.
func TestPutAndDropPromotion(t *testing.T) {
	r := repoObj("r", "Acme/App", 1)
	r.Namespace = "ns"
	c := fake.NewClientBuilder().WithScheme(fakeScheme(t)).WithObjects(&r).WithStatusSubresource(&r).Build()
	w := &Writer{Client: c, Namespace: "ns"}
	if err := w.PutPromotion(t.Context(), "acme/app", intent("docs-links", 0)); err != nil {
		t.Fatal(err)
	}
	if err := w.PutPromotion(t.Context(), "acme/app", intent("docs-links", 93)); err != nil {
		t.Fatal(err)
	}
	if err := w.PutPromotion(t.Context(), "acme/app", intent("revert", 94)); err != nil {
		t.Fatal(err)
	}
	ps, found, err := w.Promotions(t.Context(), "ACME/app")
	if err != nil || !found || len(ps) != 2 || ps[0].PullRequest != 93 || ps[1].Class != "revert" {
		t.Fatalf("%+v %v %v", ps, found, err)
	}
	all, err := w.AllPromotions(t.Context())
	if err != nil || len(all["Acme/App"]) != 2 {
		t.Fatalf("%+v %v", all, err)
	}
	if err := w.DropPromotion(t.Context(), "acme/app", "docs-links"); err != nil {
		t.Fatal(err)
	}
	if ps, _, _ := w.Promotions(t.Context(), "acme/app"); len(ps) != 1 || ps[0].Class != "revert" {
		t.Fatalf("after drop: %+v", ps)
	}
	if _, found, err := w.Promotions(t.Context(), "acme/other"); err != nil || found {
		t.Fatalf("an unnamed repository: %v %v", found, err)
	}
	if err := w.PutPromotion(t.Context(), "acme/other", intent("docs-links", 1)); !errors.Is(err, ErrNoRepositoryObject) {
		t.Fatalf("put without an object: %v", err)
	}
}

// RP11: an intent written between the status pass's list and its write survives: the conflict
// re-reads the object, and the pass keeps the stored promotions.
func TestStatusPassKeepsAPromotionWrittenMeanwhile(t *testing.T) {
	r := repoObj("r", repo, 1)
	r.Namespace = "ns"
	base := fake.NewClientBuilder().WithScheme(fakeScheme(t)).WithObjects(&r).WithStatusSubresource(&r).Build()
	first := true
	c := interceptor.NewClient(base, interceptor.Funcs{
		SubResourceUpdate: func(ctx context.Context, cl client.Client, sub string, o client.Object, opts ...client.SubResourceUpdateOption) error {
			if first {
				first = false
				if err := (&Writer{Client: base, Namespace: "ns"}).PutPromotion(ctx, repo, intent("docs-links", 93)); err != nil {
					t.Fatal(err)
				}
				return apierrors.NewConflict(schema.GroupResource{Resource: "repositories"}, o.GetName(), errors.New("moved"))
			}
			return cl.SubResource(sub).Update(ctx, o, opts...)
		},
	})
	w := &Writer{Client: c, Reader: base, Namespace: "ns", Inputs: func(context.Context) Inputs { return Inputs{Config: cfg()} }}
	if err := w.WriteOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	var got v1alpha1.Repository
	if err := base.Get(t.Context(), client.ObjectKey{Namespace: "ns", Name: "r"}, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Status.Promotions) != 1 || got.Status.Promotions[0].PullRequest != 93 {
		t.Fatalf("the status pass dropped the intent: %+v", got.Status.Promotions)
	}
}
```

- [ ] **Step 3: Run them and watch them fail.**

Run: `go test -race -count=1 -run 'TestKeepsPromotions|TestPutAndDropPromotion|TestStatusPassKeepsAPromotionWrittenMeanwhile' ./internal/factory/statuswriter/`
Expected: build FAIL: `w.PutPromotion undefined`.

- [ ] **Step 4: Create `promotions.go`.**

```go
// SPDX-License-Identifier: Apache-2.0

package statuswriter

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/Smana/maku/api/factory/v1alpha1"
)

// maxPromotions is RepositoryStatus.promotions' MaxItems.
const maxPromotions = 32

// ErrNoRepositoryObject is a repository no Repository object in the namespace names: there is
// nowhere to keep its promotion intents.
var ErrNoRepositoryObject = errors.New("statuswriter: no Repository object names the repository")

// Promotions are repository's promotion intents, and whether a Repository object names it (RP11).
func (w *Writer) Promotions(ctx context.Context, repository string) ([]v1alpha1.PromotionIntent, bool, error) {
	o, err := w.repositoryObject(ctx, repository)
	if errors.Is(err, ErrNoRepositoryObject) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return o.Status.Promotions, true, nil
}

// AllPromotions are every Repository object's promotion intents by spec.repository, for the
// recognizer's pass; an object with none is left out.
func (w *Writer) AllPromotions(ctx context.Context) (map[string][]v1alpha1.PromotionIntent, error) {
	var l v1alpha1.RepositoryList
	if err := w.reader().List(ctx, &l, client.InNamespace(w.Namespace)); err != nil {
		return nil, fmt.Errorf("list repositories: %w", err)
	}
	out := map[string][]v1alpha1.PromotionIntent{}
	for _, o := range l.Items {
		if len(o.Status.Promotions) > 0 {
			out[o.Spec.Repository] = o.Status.Promotions
		}
	}
	return out, nil
}

// PutPromotion writes p as repository's intent for p.Class, replacing the class's last one.
func (w *Writer) PutPromotion(ctx context.Context, repository string, p v1alpha1.PromotionIntent) error {
	return w.editPromotions(ctx, repository, func(ps []v1alpha1.PromotionIntent) ([]v1alpha1.PromotionIntent, error) {
		if i := slices.IndexFunc(ps, func(x v1alpha1.PromotionIntent) bool { return x.Class == p.Class }); i >= 0 {
			ps[i] = p
			return ps, nil
		}
		if len(ps) >= maxPromotions {
			return nil, fmt.Errorf("statuswriter: %s already holds %d promotion intents", repository, maxPromotions)
		}
		return append(ps, p), nil
	})
}

// DropPromotion removes repository's intent for class; none is no error.
func (w *Writer) DropPromotion(ctx context.Context, repository, class string) error {
	return w.editPromotions(ctx, repository, func(ps []v1alpha1.PromotionIntent) ([]v1alpha1.PromotionIntent, error) {
		return slices.DeleteFunc(ps, func(x v1alpha1.PromotionIntent) bool { return x.Class == class }), nil
	})
}

// editPromotions applies edit to the stored promotions through update: re-read on a conflict, so a
// status pass between the read and the write is never overwritten, nor overwrites this one.
func (w *Writer) editPromotions(ctx context.Context, repository string, edit func([]v1alpha1.PromotionIntent) ([]v1alpha1.PromotionIntent, error)) error {
	o, err := w.repositoryObject(ctx, repository)
	if err != nil {
		return err
	}
	var editErr error
	err = update(ctx, w.Client, w.reader(), o, func() bool {
		next, err := edit(slices.Clone(o.Status.Promotions))
		if err != nil {
			editErr = err
			return false
		}
		if len(next) == 0 {
			next = nil
		}
		if apiequality.Semantic.DeepEqual(o.Status.Promotions, next) {
			return false
		}
		o.Status.Promotions = next
		return true
	})
	if editErr != nil {
		return editErr
	}
	if err != nil {
		return fmt.Errorf("write the promotions of %s: %w", repository, err)
	}
	return nil
}

// repositoryObject is the Repository naming repository, read through the uncached reader.
func (w *Writer) repositoryObject(ctx context.Context, repository string) (*v1alpha1.Repository, error) {
	var l v1alpha1.RepositoryList
	if err := w.reader().List(ctx, &l, client.InNamespace(w.Namespace)); err != nil {
		return nil, fmt.Errorf("list repositories: %w", err)
	}
	for i := range l.Items {
		if strings.EqualFold(l.Items[i].Spec.Repository, repository) {
			return &l.Items[i], nil
		}
	}
	return nil, ErrNoRepositoryObject
}

func (w *Writer) reader() client.Reader {
	if w.Reader == nil {
		return w.Client
	}
	return w.Reader
}
```

- [ ] **Step 5: Keep promotions in the desired status.** In `desired.go`, inside `func (d *desirer) repository(r *v1alpha1.Repository)`, change

```go
	st := v1alpha1.RepositoryStatus{ObservedGeneration: g}
```

to

```go
	// RP11: the promotion paths own promotions; the status pass carries them over.
	st := v1alpha1.RepositoryStatus{ObservedGeneration: g, Promotions: r.Status.DeepCopy().Promotions}
```

- [ ] **Step 6: Keep a re-read object's promotions in the pass.** In `writer.go`, in the repositories loop's closure (lines 137-145), add the promotions line after `want := d.Repositories[o.Name]`:

```go
		errs = append(errs, update(ctx, w.Client, reader, o, func() bool {
			want := d.Repositories[o.Name]
			want.Promotions = o.Status.Promotions // RP11: a re-read copy's, written meanwhile by a promotion
			want.Conditions = keepTimes(o.Status.Conditions, want.Conditions)
```

- [ ] **Step 7: Run the package.**

Run: `go test -race -count=1 ./internal/factory/statuswriter/...`
Expected: PASS. The envtest test skips without `KUBEBUILDER_ASSETS`.

- [ ] **Step 8: Commit.**

```bash
git add internal/factory/statuswriter
git commit -m "feat(statuswriter): keep and edit Repository promotion intents"
```

---

### Task 4: `forge.CommitFile` returns the commit

**Files:**
- Modify: `internal/factory/forge/policychange.go` (after `UpdateFile`, line 56)
- Modify: `internal/factory/forge/policychange_test.go` (append)

**Interfaces:**
- Consumes: `g.rest.Repositories.UpdateFile` (returns `*github.RepositoryContentResponse`, whose embedded `Commit` carries the SHA), `commitSHA`, `wrap`, `g.mark`.
- Produces: `func (g *GitHub) CommitFile(ctx context.Context, path, branch, message string, content []byte, blob string) (string, error)`.

- [ ] **Step 1: Write the failing test.** Append it to `policychange_test.go`:

```go
// RP2.3: a promotion records the commit it wrote, so CommitFile returns it, and refuses a reply
// without one.
func TestCommitFileReturnsTheCommit(t *testing.T) {
	for name, tc := range map[string]struct {
		reply string
		want  string
	}{
		"the commit":   {`{"content":{"sha":"newblob"},"commit":{"sha":"c0ffee0000000000000000000000000000000000"}}`, "c0ffee0000000000000000000000000000000000"},
		"no commit sha": {`{"content":{"sha":"newblob"},"commit":{}}`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			var got map[string]any
			mux := http.NewServeMux()
			mux.HandleFunc("PUT /repos/owner/repo/contents/.github/agent-factory.yaml", func(w http.ResponseWriter, r *http.Request) {
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
					t.Error(err)
				}
				_, _ = io.WriteString(w, tc.reply)
			})
			g := connectToMux(t, mux)
			sha, err := g.CommitFile(t.Context(), ".github/agent-factory.yaml", "factory/promote-docs-links-ba5e000", "Promote docs-links",
				[]byte("factory: aws-0\n"), "blob1")
			if tc.want == "" {
				if err == nil {
					t.Fatalf("a reply with no commit sha was accepted: %q", sha)
				}
				return
			}
			if err != nil || sha != tc.want {
				t.Fatalf("%q %v", sha, err)
			}
			if got["branch"] != "factory/promote-docs-links-ba5e000" || got["sha"] != "blob1" {
				t.Fatalf("request %v", got)
			}
		})
	}
}
```

- [ ] **Step 2: Run it and watch it fail.**

Run: `go test -race -count=1 -run TestCommitFileReturnsTheCommit ./internal/factory/forge/`
Expected: build FAIL: `g.CommitFile undefined`.

- [ ] **Step 3: Implement it.** Add to `policychange.go` after `UpdateFile`:

```go
// CommitFile writes content to path on branch, as UpdateFile does, and returns the commit it made:
// a promotion records it as the only head its pull request may merge (RP2.3).
func (g *GitHub) CommitFile(ctx context.Context, path, branch, message string, content []byte, blob string) (string, error) {
	opts := &github.RepositoryContentFileOptions{Message: new(message), Content: content, Branch: new(branch)}
	if blob != "" {
		opts.SHA = new(blob)
	}
	resp, _, err := g.rest.Repositories.UpdateFile(ctx, g.owner, g.name, path, opts)
	g.mark(err)
	if err != nil {
		return "", wrap("commit "+path, err)
	}
	sha := resp.Commit.GetSHA()
	if !commitSHA.MatchString(sha) {
		return "", errors.New("forge: the commit GitHub answered is not a commit sha")
	}
	return sha, nil
}
```

- [ ] **Step 4: Run the package.**

Run: `go test -race -count=1 ./internal/factory/forge/...`
Expected: PASS.

- [ ] **Step 5: Commit.**

```bash
git add internal/factory/forge
git commit -m "feat(forge): return the commit a file update made"
```

---

### Task 5: `agent_factory_policy_promotions_total`

**Files:**
- Modify: `internal/factory/fmetrics/fmetrics.go`: the struct field near line 318, the instrument near line 746, and a method after `PolicyChange` (line 1047)
- Modify: `internal/factory/fmetrics/repository_test.go` (`TestPolicyMetricsAreBounded`, line 76)

**Interfaces:**
- Produces: `func (s *Set) PolicyPromotion(ctx context.Context, repository, class, outcome string)`. Outcomes: `opened`, `recognized`, `changed`, `class_changed`, `vetoed`, `merged_by_other`, `closed`, `unreadable`.

- [ ] **Step 1: Extend the bounded-metrics test.** In `TestPolicyMetricsAreBounded`, after `s.PolicyChange(t.Context(), "Smana/a", "docs-links", "not-a-change")` add:

```go
	s.PolicyPromotion(t.Context(), "Smana/a", "docs-links", "opened")
	s.PolicyPromotion(t.Context(), "Smana/a", "docs-links", "not-an-outcome")
```

Add the series to the `want` list:

```go
		`maku_factory_policy_promotions_total{class="docs-links",outcome="opened",repository="Smana/a"`,
```

Extend the outside-the-list check:

```go
	if strings.Contains(out, "not-a-reason") || strings.Contains(out, "not-an-agreement") || strings.Contains(out, "not-an-event") ||
		strings.Contains(out, "not-a-change") || strings.Contains(out, "not-a-result") || strings.Contains(out, "docs-zero") ||
		strings.Contains(out, "not-an-outcome") {
```

- [ ] **Step 2: Run it and watch it fail.**

Run: `go test -race -count=1 -run TestPolicyMetricsAreBounded ./internal/factory/fmetrics/`
Expected: build FAIL: `s.PolicyPromotion undefined`.

- [ ] **Step 3: Add the instrument.** Add `policyPromotions metric.Int64Counter` beside `policyChanges` in the `Set` struct. After the `policyChanges` instrument add:

```go
	s.policyPromotions, err = meter.Int64Counter("agent_factory_policy_promotions_total",
		metric.WithDescription("Promotion pull requests the factory opened on a repository's own policy file, by outcome: opened; recognized (the merge verified, the policy served live); changed, class_changed, vetoed or merged_by_other (each leaving it in shadow); closed (unmerged); unreadable (the evidence read failed and is retried)."))
	check(err)
```

Add after `PolicyChange`:

```go
func policyPromotionOutcomes() []string {
	return []string{"opened", "recognized", "changed", "class_changed", "vetoed", "merged_by_other", "closed", "unreadable"}
}

// PolicyPromotion counts one outcome of a repository-held promotion; an outcome outside the list
// is not counted.
func (s *Set) PolicyPromotion(ctx context.Context, repository, class, outcome string) {
	if s == nil || !slices.Contains(policyPromotionOutcomes(), outcome) {
		return
	}
	s.policyPromotions.Add(ctx, 1, metric.WithAttributes(attribute.String("repository", s.repository(repository)),
		attribute.String("class", class), attribute.String("outcome", outcome)))
}
```

- [ ] **Step 4: Run the package.**

Run: `go test -race -count=1 ./internal/factory/fmetrics/...`
Expected: PASS.

- [ ] **Step 5: Commit.**

```bash
git add internal/factory/fmetrics
git commit -m "feat(fmetrics): count repository-held promotion outcomes"
```

---

### Task 6: `promote.Service` opens a raise on the repository itself

**Files:**
- Modify: `internal/factory/promote/promote.go`
- Create: `internal/factory/promote/held_test.go`
- Leave untouched: `internal/factory/promote/promote_test.go`. It must still pass, because the central path does not change (RP9).

**Interfaces:**
- Consumes:
  - `mergepolicy.Snapshot`, `mergepolicy.Demotion`, `(*mergepolicy.Watch).DigestOf` (Task 2)
  - `v1alpha1.PromotionIntent` and its constants (Task 1)
  - `forge.RepositoryInfo`, `forge.ErrBranchExists`, `forge.ErrPRExists`, `(*forge.GitHub).CommitFile` (Task 4)
  - `evidence.Propose`, `evidence.PolicyPath`
- Produces (later tasks use these exact names):
  - The `RepoGit` interface, with `var _ RepoGit = (*forge.GitHub)(nil)`.
  - `PolicyWatch{Snapshot; Demotions; DigestOf}`.
  - `Intents{Promotions(ctx, repo) ([]factoryv1.PromotionIntent, bool, error); AllPromotions; PutPromotion; DropPromotion}`.
  - `Recorder{PolicyPromotion(ctx, repository, class, outcome string)}`.
  - New `Service` fields `Watch PolicyWatch`, `Intents Intents`, `Writer func(repository string) (RepoGit, string, bool)`, `Metrics Recorder`, `Now func() time.Time`.
  - `type Request struct{ Repository, Class string; Minimum int; RequestedBy string }`.
  - `func (s *Service) OpenFor(ctx context.Context, req Request) (Result, error)`. `Open(ctx, repository, class, minimum)` stays and calls it.
  - `Result.Kind`, `Result.Head`; `Status.Intent`.
  - Errors `ErrNotEligible`, `ErrNotPromotable`, `ErrPolicyMoving`, `ErrNoWriteConnection`, `ErrPromotionOpen`, `ErrPromotionBranch`, `ErrNoRepositoryObject`.
  - Outcome constants `OutcomeOpened`, `OutcomeRecognized`, `OutcomeChanged`, `OutcomeClassChanged`, `OutcomeVetoed`, `OutcomeMergedByOther`, `OutcomeClosed`, `OutcomeUnreadable`.
  - Helpers `short`, `heldPR`.

- [ ] **Step 1: Write the rig and the failing tests.** Create `internal/factory/promote/held_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package promote

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/mergepolicy"
)

const (
	heldRepo  = "Smana/ai-native-ref"
	baseSHA   = "ba5e000000000000000000000000000000000000"
	testHead  = "c0ffee0000000000000000000000000000000000"
	otherHead = "deadbeef00000000000000000000000000000000"
	heldFile  = `factory: aws-0
mergePolicies:
  - name: docs-links
    mode: shadow
    maxModifiedLines: 10
  - name: revert
    mode: shadow
`
)

var (
	heldNow      = time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	liveFile     = strings.Replace(heldFile, "    mode: shadow\n    maxModifiedLines: 10", "    mode: live\n    maxModifiedLines: 10", 1)
	looserFile   = strings.Replace(liveFile, "maxModifiedLines: 10", "maxModifiedLines: 50", 1)
	bothLiveFile = strings.Replace(liveFile, "name: revert\n    mode: shadow", "name: revert\n    mode: live", 1)
)

type nopWatchMetrics struct{}

func (nopWatchMetrics) PolicyLoadError(context.Context, string, string)              {}
func (nopWatchMetrics) PolicyDivergence(context.Context, string, int)                {}
func (nopWatchMetrics) ForgetPolicyDivergence(string)                                {}
func (nopWatchMetrics) PolicyChange(context.Context, string, string, string)         {}
func (nopWatchMetrics) PolicyDemoted(context.Context, string, string, bool)          {}

// fakeRepoGit is the writer App's connection; steps records the writes in order, shared with
// fakeIntents, so a test reads the order of commit, intent and pull request (RP12).
type fakeRepoGit struct {
	steps      *[]string
	file, blob string
	head       string
	branchErr  error
	committed  []byte
	commitBlob string
	base, body string
	pr         forge.PR
	created    int
}

func (f *fakeRepoGit) RepositoryInfo(context.Context) (forge.RepositoryInfo, error) {
	return forge.RepositoryInfo{FullName: heldRepo, DefaultBranch: "main"}, nil
}
func (f *fakeRepoGit) DefaultBranchHead(context.Context) (string, error) { return f.head, nil }
func (f *fakeRepoGit) BranchFile(_ context.Context, path, ref string) (string, string, bool, error) {
	if path != evidence.PolicyPath || ref != f.head {
		return "", "", false, nil
	}
	return f.file, f.blob, true, nil
}
func (f *fakeRepoGit) CreateBranchAt(_ context.Context, branch, sha string) error {
	if f.branchErr != nil {
		return f.branchErr
	}
	*f.steps = append(*f.steps, "branch "+branch+"@"+sha[:7])
	return nil
}
func (f *fakeRepoGit) CommitFile(_ context.Context, path, _, _ string, content []byte, blob string) (string, error) {
	f.committed, f.commitBlob = content, blob
	*f.steps = append(*f.steps, "commit "+path)
	return testHead, nil
}
func (f *fakeRepoGit) CreatePR(_ context.Context, base, head, _, body string, _ bool) (forge.PR, error) {
	f.created++
	f.base, f.body = base, body
	*f.steps = append(*f.steps, "pr "+head)
	return forge.PR{Number: 93, URL: "https://github.com/Smana/ai-native-ref/pull/93", State: "OPEN", HeadSHA: testHead}, nil
}
func (f *fakeRepoGit) PullRequestForBranchInto(context.Context, string, string) (int, error) { return 0, nil }
func (f *fakeRepoGit) PullRequest(_ context.Context, n int) (forge.PR, error) {
	pr := f.pr
	pr.Number = n
	return pr, nil
}

type fakeIntents struct {
	steps *[]string
	none  bool // no Repository object names the repository
	by    map[string][]factoryv1.PromotionIntent
}

func (f *fakeIntents) Promotions(_ context.Context, repo string) ([]factoryv1.PromotionIntent, bool, error) {
	if f.none {
		return nil, false, nil
	}
	return slices.Clone(f.by[strings.ToLower(repo)]), true, nil
}
func (f *fakeIntents) AllPromotions(context.Context) (map[string][]factoryv1.PromotionIntent, error) {
	out := map[string][]factoryv1.PromotionIntent{}
	for k, v := range f.by {
		out[k] = slices.Clone(v)
	}
	return out, nil
}
func (f *fakeIntents) PutPromotion(_ context.Context, repo string, p factoryv1.PromotionIntent) error {
	key := strings.ToLower(repo)
	*f.steps = append(*f.steps, fmt.Sprintf("intent %s pr=%d", p.State, p.PullRequest))
	ps := f.by[key]
	if i := slices.IndexFunc(ps, func(x factoryv1.PromotionIntent) bool { return x.Class == p.Class }); i >= 0 {
		ps[i] = p
	} else {
		ps = append(ps, p)
	}
	f.by[key] = ps
	return nil
}
func (f *fakeIntents) DropPromotion(_ context.Context, repo, class string) error {
	key := strings.ToLower(repo)
	f.by[key] = slices.DeleteFunc(f.by[key], func(x factoryv1.PromotionIntent) bool { return x.Class == class })
	return nil
}

type fakeOutcomes struct{ got []string }

func (f *fakeOutcomes) PolicyPromotion(_ context.Context, _, class, outcome string) {
	f.got = append(f.got, class+":"+outcome)
}

func heldConfig() *config.Config {
	return &config.Config{FactoryLogin: "ogenki-agent-factory[bot]",
		HarnessProfiles:  map[string]config.HarnessProfile{"plain": {}},
		Policies:         map[string]config.ServedPolicy{"docs-links": {Generation: 1}, "revert": {Generation: 1}},
		PolicyManagement: config.PolicyManagement{Stage: config.StageManage},
		Repositories: []config.Repository{{Name: heldRepo, Maintainers: []string{"Smana"}, ClassAuthority: config.ClassAuthorityRepository,
			Merge: config.Merge{PolicyBot: new(true), MergerLogin: "ogenki-agent-merger[bot]"}}}}
}

// heldRig is a repository under classAuthority: repository, its watcher having read files in
// order, an eligible shadow docs-links, and the merger App as writer.
type heldRig struct {
	s       *Service
	git     *fakeRepoGit
	intents *fakeIntents
	watch   *mergepolicy.Watch
	metrics *fakeOutcomes
	steps   *[]string
	report  *evidence.Report
}

func newHeldRig(t *testing.T, files ...string) *heldRig {
	t.Helper()
	cfg := heldConfig()
	w := &mergepolicy.Watch{Cfg: cfg, Metrics: nopWatchMetrics{}, Now: func() time.Time { return heldNow }, Stale: 15 * time.Minute}
	cfg.SetClassSource(w.Classes)
	for _, f := range files {
		w.Observe(t.Context(), heldRepo, []byte(f))
	}
	steps := &[]string{}
	at := heldNow
	r := &heldRig{watch: w, steps: steps, metrics: &fakeOutcomes{},
		git:     &fakeRepoGit{steps: steps, file: heldFile, blob: "blob1", head: baseSHA},
		intents: &fakeIntents{steps: steps, by: map[string][]factoryv1.PromotionIntent{}},
		report: &evidence.Report{Repository: heldRepo, DefaultBranch: "main", Minimum: 20, EvidenceAt: &at, Classes: []evidence.ClassReport{{
			Class: "docs-links", Source: "repository", Mode: config.ModeShadow,
			Evidence: &evidence.Evidence{Clean: 20, Minimum: 20, Drill: evidence.DrillPassed},
			Proposal: &evidence.Proposal{Path: evidence.PolicyPath, Line: 4}}}}}
	r.s = &Service{Cfg: cfg, Watch: w, Intents: r.intents, Metrics: r.metrics, Now: func() time.Time { return heldNow },
		Reports: reportFunc(func(context.Context, string) (evidence.Report, error) { return *r.report, nil }),
		Writer:  func(string) (RepoGit, string, bool) { return r.git, "ogenki-agent-merger[bot]", true }}
	return r
}

// intend records an open raise of docs-links as Open would have: pull request 93, the head the
// factory wrote, and liveFile's docs-links as want.
func (r *heldRig) intend(t *testing.T) factoryv1.PromotionIntent {
	t.Helper()
	want, err := r.watch.DigestOf(heldRepo, []byte(liveFile), "docs-links")
	if err != nil {
		t.Fatal(err)
	}
	in := factoryv1.PromotionIntent{Class: "docs-links", Kind: factoryv1.PromotionKindRaise, PullRequest: 93,
		Branch: "factory/promote-docs-links-ba5e000", Head: testHead, Want: want, OpenedBy: "ogenki-agent-merger[bot]",
		Threshold: 20, OpenedAt: metav1.NewTime(heldNow.Add(-2 * time.Hour)), State: factoryv1.PromotionOpen}
	r.intents.by[strings.ToLower(heldRepo)] = []factoryv1.PromotionIntent{in}
	return in
}

func (r *heldRig) intent() (factoryv1.PromotionIntent, bool) {
	ps := r.intents.by[strings.ToLower(heldRepo)]
	if len(ps) == 0 {
		return factoryv1.PromotionIntent{}, false
	}
	return ps[0], true
}

func TestOpenOnRepositoryHeldClass(t *testing.T) {
	for name, tc := range map[string]struct {
		mutate func(t *testing.T, r *heldRig)
		want   error
		check  func(t *testing.T, r *heldRig, got Result)
	}{
		"opens a one-line PR on the default branch as the writer App, the intent before the PR": {
			check: func(t *testing.T, r *heldRig, got Result) {
				steps := []string{"branch factory/promote-docs-links-ba5e000@ba5e000", "commit .github/agent-factory.yaml",
					"intent open pr=0", "pr factory/promote-docs-links-ba5e000", "intent open pr=93"}
				if !slices.Equal(*r.steps, steps) {
					t.Fatalf("steps %q, want %q", *r.steps, steps)
				}
				if got.PullRequest != 93 || got.Command != "" || got.Kind != factoryv1.PromotionKindRaise || got.Head != testHead || r.git.base != "main" {
					t.Fatalf("%+v", got)
				}
				if string(r.git.committed) != liveFile || r.git.commitBlob != "blob1" {
					t.Fatalf("committed %q", r.git.committed)
				}
				in, _ := r.intent()
				want, _ := r.watch.DigestOf(heldRepo, []byte(liveFile), "docs-links")
				if in.Head != testHead || in.Want != want || in.OpenedBy != "ogenki-agent-merger[bot]" || in.RequestedBy != "human:291" ||
					in.Threshold != 20 || in.Kind != factoryv1.PromotionKindRaise || !in.OpenedAt.Time.Equal(heldNow) {
					t.Fatalf("intent %+v", in)
				}
				for _, w := range []string{"Merge this pull request unchanged. Maku recognises the commit `c0ffee0`",
					"Only `.github/agent-factory.yaml` line 4 changes, from `mode: shadow` to `mode: live`.", "never merges it"} {
					if !strings.Contains(r.git.body, w) {
						t.Errorf("body lacks %q:\n%s", w, r.git.body)
					}
				}
				if !slices.Equal(r.metrics.got, []string{"docs-links:opened"}) {
					t.Fatalf("outcomes %q", r.metrics.got)
				}
			},
		},
		"refuses an ineligible class": {
			mutate: func(_ *testing.T, r *heldRig) { r.report.Classes[0].Evidence.Clean = 12 }, want: ErrNotEligible},
		"refuses a class that is not in shadow": {
			mutate: func(_ *testing.T, r *heldRig) { r.report.Classes[0].Mode = config.ModeLive }, want: ErrNotPromotable},
		"refuses policy_moving when the read file is not the watcher's snapshot": {
			mutate: func(_ *testing.T, r *heldRig) {
				r.git.file = strings.Replace(heldFile, "name: revert\n", "name: revert   # edited\n", 1)
			}, want: ErrPolicyMoving},
		"refuses no_write_connection and prints no command": {
			mutate: func(_ *testing.T, r *heldRig) { r.s.Writer = func(string) (RepoGit, string, bool) { return nil, "", false } },
			want:   ErrNoWriteConnection},
		"refuses without a Repository object to record the intent": {
			mutate: func(_ *testing.T, r *heldRig) { r.intents.none = true }, want: ErrNoRepositoryObject},
		"refuses a leftover branch": {
			mutate: func(_ *testing.T, r *heldRig) { r.git.branchErr = forge.ErrBranchExists }, want: ErrPromotionBranch},
		"returns the open PR while its head matches": {
			mutate: func(t *testing.T, r *heldRig) {
				r.intend(t)
				r.git.pr = forge.PR{State: "OPEN", HeadSHA: testHead, URL: "https://github.com/Smana/ai-native-ref/pull/93"}
			},
			check: func(t *testing.T, r *heldRig, got Result) {
				if got.PullRequest != 93 || got.PullRequestURL == "" || got.Head != testHead || r.git.created != 0 || len(*r.steps) != 0 {
					t.Fatalf("%+v steps %q", got, *r.steps)
				}
			},
		},
		"refuses while the open PR's head moved": {
			mutate: func(t *testing.T, r *heldRig) {
				r.intend(t)
				r.git.pr = forge.PR{State: "OPEN", HeadSHA: otherHead}
			}, want: ErrPromotionOpen},
	} {
		t.Run(name, func(t *testing.T) {
			r := newHeldRig(t, heldFile)
			if tc.mutate != nil {
				tc.mutate(t, r)
			}
			got, err := r.s.OpenFor(t.Context(), Request{Repository: heldRepo, Class: "docs-links", RequestedBy: "human:291"})
			if tc.want != nil {
				if !errors.Is(err, tc.want) || got.Command != "" || r.git.created != 0 {
					t.Fatalf("err %v (want %v), result %+v, PRs %d", err, tc.want, got, r.git.created)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			tc.check(t, r, got)
		})
	}
}

// RP9: a central repository writes no intent and never asks for the repository's writer.
func TestOpenCentralPathUnchanged(t *testing.T) {
	s, git := promotionRig("shadow")
	steps := &[]string{}
	s.Intents = &fakeIntents{steps: steps, by: map[string][]factoryv1.PromotionIntent{}}
	s.Writer = func(string) (RepoGit, string, bool) {
		t.Error("the central path asked for the repository's writer")
		return nil, "", false
	}
	if _, err := s.Open(t.Context(), "Smana/ai-native-ref", "docs", 0); err != nil {
		t.Fatal(err)
	}
	if len(*steps) != 0 || !strings.Contains(string(git.updated), "name: docs\n      mode: live") {
		t.Fatalf("steps %q manifest %s", *steps, git.updated)
	}
}

// Status of a repository-held promotion reads the pull request and the intent's state, and the
// mode the watcher serves: a merged raise reads shadow until its demotion is lifted.
func TestStatusOnRepositoryHeldClass(t *testing.T) {
	r := newHeldRig(t, heldFile)
	r.intend(t)
	r.git.pr = forge.PR{State: "MERGED", HeadSHA: testHead}
	if got, err := r.s.Status(t.Context(), heldRepo, "docs-links", 93); err != nil || got.PullRequestState != "MERGED" ||
		got.ServedMode != config.ModeShadow || got.Intent != factoryv1.PromotionOpen {
		t.Fatalf("%+v %v", got, err)
	}
	r.watch.Observe(t.Context(), heldRepo, []byte(liveFile)) // the merged raise, demoted on read
	if got, _ := r.s.Status(t.Context(), heldRepo, "docs-links", 93); got.ServedMode != config.ModeShadow {
		t.Fatalf("a demoted class reads %+v", got)
	}
	live := newHeldRig(t, liveFile) // a first read compares with nothing: served live
	live.git.pr = forge.PR{State: "MERGED"}
	if got, _ := live.s.Status(t.Context(), heldRepo, "docs-links", 93); got.ServedMode != config.ModeLive || got.Intent != "" {
		t.Fatalf("%+v", got)
	}
}
```

- [ ] **Step 2: Run them and watch them fail.**

Run: `go test -race -count=1 -run 'TestOpenOnRepositoryHeldClass|TestOpenCentralPathUnchanged|TestStatusOnRepositoryHeldClass' ./internal/factory/promote/`
Expected: build FAIL: `undefined: RepoGit`, `undefined: Request`.

- [ ] **Step 3: Add the interfaces, errors, outcomes and fields.** In `promote.go`:

1. Change the package comment to: `// Package promote opens policy-promotion pull requests and rollback drills, and recognises the merge of a repository-held promotion. It never merges one.`
2. Add the imports `crypto/sha256`, `encoding/hex`, `time`, `metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"` and `"github.com/Smana/maku/internal/factory/mergepolicy"`.
3. After the `Reverter` interface, add:

```go
// RepoGit is a repository's write connection for a promotion on its own policy file: the writer
// App, the merger when connected, else the factory App (RP2.4).
type RepoGit interface {
	RepositoryInfo(ctx context.Context) (forge.RepositoryInfo, error)
	DefaultBranchHead(ctx context.Context) (string, error)
	BranchFile(ctx context.Context, path, ref string) (string, string, bool, error)
	CreateBranchAt(ctx context.Context, branch, sha string) error
	CommitFile(ctx context.Context, path, branch, message string, content []byte, blob string) (string, error)
	CreatePR(ctx context.Context, base, head, title, body string, draft bool) (forge.PR, error)
	PullRequestForBranchInto(ctx context.Context, branch, base string) (int, error)
	PullRequest(ctx context.Context, number int) (forge.PR, error)
}

var _ RepoGit = (*forge.GitHub)(nil)

// PolicyWatch is the fence read a repository-held promotion is decided on (RP5): the snapshot the
// gate serves, its demotions, and the digest of a proposed class.
type PolicyWatch interface {
	Snapshot(repository string) (mergepolicy.Snapshot, bool)
	Demotions(repository string) map[string]mergepolicy.Demotion
	DigestOf(repository string, body []byte, class string) (string, error)
}

// Intents keeps promotion intents on Repository.status (RP11); the bool of Promotions is false
// when no Repository object names the repository.
type Intents interface {
	Promotions(ctx context.Context, repository string) ([]factoryv1.PromotionIntent, bool, error)
	AllPromotions(ctx context.Context) (map[string][]factoryv1.PromotionIntent, error)
	PutPromotion(ctx context.Context, repository string, p factoryv1.PromotionIntent) error
	DropPromotion(ctx context.Context, repository, class string) error
}

// Recorder counts a repository-held promotion's outcomes.
type Recorder interface {
	PolicyPromotion(ctx context.Context, repository, class, outcome string)
}

// A repository-held promotion's refusals (RP5, RP12, RP13), each a distinct reason on
// POST /v1/policy/promote. ErrNotEligible is the central path's too.
var (
	ErrNotEligible        = errors.New("promotion is not eligible")
	ErrNotPromotable      = errors.New("the policy is neither in shadow nor demoted in the repository's file")
	ErrPolicyMoving       = errors.New("the policy file is not the one the factory last read")
	ErrNoWriteConnection  = errors.New("the repository has no connection that can write")
	ErrPromotionOpen      = errors.New("the policy already has an open promotion")
	ErrPromotionBranch    = errors.New("a promotion branch of that name is left on the repository")
	ErrNoRepositoryObject = errors.New("no Repository object records the repository's promotions")
)

// The outcomes of a repository-held promotion: the metric's closed label values.
const (
	OutcomeOpened        = "opened"
	OutcomeRecognized    = "recognized"
	OutcomeChanged       = "changed"
	OutcomeClassChanged  = "class_changed"
	OutcomeVetoed        = "vetoed"
	OutcomeMergedByOther = "merged_by_other"
	OutcomeClosed        = "closed"
	OutcomeUnreadable    = "unreadable"
)
```

4. Add to `Service`, after `Merger`:

```go
	// Watch, Intents and Writer serve a repository-held class (classAuthority: repository): the
	// fence read it is decided on (RP5), where its intent is kept (RP11), and the repository's
	// write connection with the login it writes as (RP2.4). Metrics counts opened; Now stamps
	// the intent.
	Watch   PolicyWatch
	Intents Intents
	Writer  func(repository string) (RepoGit, string, bool)
	Metrics Recorder
	Now     func() time.Time
```

5. Extend `Result` and `Status`:

```go
// Result is a promotion PR, or the command to open it when gitops is not configured. Kind and Head
// are a repository-held promotion's: raise or lift, and the commit maku recognises.
type Result struct {
	Proposal       evidence.Proposal `json:"proposal"`
	Command        string            `json:"command,omitempty"`
	PullRequest    int               `json:"pullRequest,omitempty"`
	PullRequestURL string            `json:"pullRequestURL,omitempty"`
	Branch         string            `json:"branch,omitempty"`
	Kind           string            `json:"kind,omitempty"`
	Head           string            `json:"head,omitempty"`
}

// Status is the PR and served-mode facts that close a promotion record; Intent is a repository-held
// promotion's state, when its intent is for this pull request.
type Status struct {
	PullRequestState string `json:"pullRequestState"`
	ServedMode       string `json:"servedMode"`
	Intent           string `json:"intent,omitempty"`
}
```

- [ ] **Step 4: Split `Open` and add the repository path.** Rename today's `Open` to `openCentral` and leave its body as it is, apart from two edits. First, the eligibility lines become calls to the helpers below. Second, it passes the proposal and a nil `held` to `bodyFor`. Concretely, replace the lines from `if minimum < 0 {` through `return Result{}, errors.New("promotion is not eligible")` with:

```go
	minimum, err = thresholdOf(minimum, c, rep)
	if err != nil {
		return Result{}, err
	}
	if !eligible(*c.Evidence, minimum) {
		return Result{}, ErrNotEligible
	}
```

Change both `bodyFor(cfg, repository, class, c, rep)` calls in `openCentral` to `bodyFor(cfg, repository, class, c, rep, *c.Proposal, nil)`. Then add:

```go
// Request is a promotion request as the factory API forwards it.
type Request struct {
	Repository, Class string
	// Minimum is the threshold the broker checked: an approved exception's, or 0 for the class's own.
	Minimum int
	// RequestedBy is the maintainer's principal, kept on a repository-held promotion's intent.
	RequestedBy string
}

// Open is OpenFor with no requester, as the central path's callers ask it.
func (s *Service) Open(ctx context.Context, repository, class string, minimum int) (Result, error) {
	return s.OpenFor(ctx, Request{Repository: repository, Class: class, Minimum: minimum})
}

// OpenFor opens req's promotion: on the repository itself when its own file holds the classes
// (classAuthority: repository, RP9), else the central path's GitOps pull request or command.
func (s *Service) OpenFor(ctx context.Context, req Request) (Result, error) {
	cfg := s.Cfg.Current()
	if rc := cfg.RepositoryFor(req.Repository); rc != nil && cfg.RepositoryAuthoritative(rc) {
		return s.openInRepository(ctx, cfg, rc, req)
	}
	return s.openCentral(ctx, req.Repository, req.Class, req.Minimum)
}

// openInRepository opens a repository-held class's promotion on the repository itself (RP5,
// RP11-RP13): the branch and commit, then the intent, then the pull request, so every failure
// leaves the class in shadow (RP12). It never answers a command: a pull request a person opens is
// never recognised.
func (s *Service) openInRepository(ctx context.Context, cfg *config.Config, rc *config.Repository, req Request) (Result, error) {
	_, c, rep, err := s.currentClass(ctx, rc.Name, req.Class)
	if err != nil {
		return Result{}, err
	}
	if c.Evidence == nil || rep.EvidenceAt == nil {
		return Result{}, errors.New("promotion evidence is pending")
	}
	threshold, err := thresholdOf(req.Minimum, c, rep)
	if err != nil {
		return Result{}, err
	}
	if !eligible(*c.Evidence, threshold) {
		return Result{}, ErrNotEligible
	}
	if c.Reason == "relaxed" || c.Mode != config.ModeShadow {
		return Result{}, ErrNotPromotable
	}
	kind := factoryv1.PromotionKindRaise
	if s.Writer == nil {
		return Result{}, ErrNoWriteConnection
	}
	git, login, ok := s.Writer(rc.Name)
	if !ok {
		return Result{}, ErrNoWriteConnection
	}
	if s.Intents == nil {
		return Result{}, ErrNoRepositoryObject
	}
	intents, found, err := s.Intents.Promotions(ctx, rc.Name)
	if err != nil {
		return Result{}, fmt.Errorf("read promotion intents: %w", err)
	}
	if !found {
		return Result{}, ErrNoRepositoryObject
	}
	info, err := git.RepositoryInfo(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("read the repository: %w", err)
	}
	base := info.DefaultBranch
	if base == "" {
		return Result{}, errors.New("the repository names no default branch")
	}
	if prior, ok := intentFor(intents, req.Class); ok && prior.State == factoryv1.PromotionOpen {
		return s.resume(ctx, cfg, git, rc, base, c, rep, prior)
	}
	if s.Watch == nil {
		return Result{}, ErrPolicyMoving
	}
	sha, err := git.DefaultBranchHead(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("read the default branch: %w", err)
	}
	raw, blob, exists, err := git.BranchFile(ctx, evidence.PolicyPath, sha)
	if err != nil {
		return Result{}, fmt.Errorf("read %s: %w", evidence.PolicyPath, err)
	}
	snap, read := s.Watch.Snapshot(rc.Name)
	sum := sha256.Sum256([]byte(raw))
	if !exists || !read || snap.Err != nil || snap.Hash != hex.EncodeToString(sum[:]) {
		return Result{}, ErrPolicyMoving // RP5: decide on the very file the gate serves
	}
	out, line, err := evidence.Propose([]byte(raw), req.Class)
	if errors.Is(err, evidence.ErrNotShadow) || errors.Is(err, evidence.ErrNoClass) {
		return Result{}, ErrNotPromotable
	} else if err != nil {
		return Result{}, fmt.Errorf("propose %s: %w", req.Class, err)
	}
	held := &heldPR{head: ""}
	want, err := s.Watch.DigestOf(rc.Name, out, req.Class)
	if err != nil {
		return Result{}, fmt.Errorf("resolve the proposed %s: %w", req.Class, err)
	}
	branch := repositoryBranch(req.Class, sha)
	if err := git.CreateBranchAt(ctx, branch, sha); errors.Is(err, forge.ErrBranchExists) {
		return Result{}, ErrPromotionBranch // RP13: a leftover branch is never reused
	} else if err != nil {
		return Result{}, fmt.Errorf("create %s: %w", branch, err)
	}
	head, err := git.CommitFile(ctx, evidence.PolicyPath, branch, titleFor(rc.Name, req.Class), out, blob)
	if err != nil {
		return Result{}, fmt.Errorf("commit the promotion: %w", err)
	}
	held.head = head
	in := factoryv1.PromotionIntent{Class: req.Class, Kind: kind, Branch: branch, Head: head, Want: want, OpenedBy: login,
		RequestedBy: bounded(req.RequestedBy, 64), Threshold: threshold, OpenedAt: metav1.NewTime(s.now()), State: factoryv1.PromotionOpen}
	if err := s.Intents.PutPromotion(ctx, rc.Name, in); err != nil {
		return Result{}, fmt.Errorf("record the promotion intent: %w", err)
	}
	return s.openPR(ctx, cfg, git, rc, base, c, rep, in, evidence.Proposal{Path: evidence.PolicyPath, Line: line, File: string(out)}, held)
}

// openPR opens in's pull request and records its number on the intent; an earlier call's lost
// answer is read back (forge.ErrPRExists).
func (s *Service) openPR(ctx context.Context, cfg *config.Config, git RepoGit, rc *config.Repository, base string,
	c evidence.ClassReport, rep evidence.Report, in factoryv1.PromotionIntent, p evidence.Proposal, held *heldPR) (Result, error) {
	pr, err := git.CreatePR(ctx, base, in.Branch, titleFor(rc.Name, in.Class), bodyFor(cfg, rc.Name, in.Class, c, rep, p, held), false)
	if errors.Is(err, forge.ErrPRExists) {
		n, ferr := git.PullRequestForBranchInto(ctx, in.Branch, base)
		switch {
		case ferr != nil:
			return Result{}, fmt.Errorf("find the promotion pull request: %w", ferr)
		case n > 0:
			pr, err = git.PullRequest(ctx, n)
		}
	}
	if err != nil {
		return Result{}, fmt.Errorf("open the promotion pull request: %w", err)
	}
	in.PullRequest = pr.Number
	if err := s.Intents.PutPromotion(ctx, rc.Name, in); err != nil {
		return Result{}, fmt.Errorf("record the promotion pull request: %w", err)
	}
	if s.Metrics != nil {
		s.Metrics.PolicyPromotion(ctx, rc.Name, in.Class, OutcomeOpened)
	}
	return resultOf(in, pr, p), nil
}

// resume answers a request while the class's intent is open (RP13): its pull request while its head
// is the intent's, the pull request a cut-short call never opened, else a refusal.
func (s *Service) resume(ctx context.Context, cfg *config.Config, git RepoGit, rc *config.Repository, base string,
	c evidence.ClassReport, rep evidence.Report, in factoryv1.PromotionIntent) (Result, error) {
	p := evidence.Proposal{Path: evidence.PolicyPath}
	if c.Proposal != nil {
		p = *c.Proposal
	}
	if in.PullRequest == 0 {
		return s.openPR(ctx, cfg, git, rc, base, c, rep, in, p, &heldPR{head: in.Head})
	}
	pr, err := git.PullRequest(ctx, in.PullRequest)
	if err != nil {
		return Result{}, fmt.Errorf("read #%d: %w", in.PullRequest, err)
	}
	if pr.State == "OPEN" && pr.HeadSHA == in.Head {
		return resultOf(in, pr, p), nil
	}
	return Result{}, ErrPromotionOpen
}

func resultOf(in factoryv1.PromotionIntent, pr forge.PR, p evidence.Proposal) Result {
	return Result{Proposal: p, PullRequest: pr.Number, PullRequestURL: pr.URL, Branch: in.Branch, Kind: in.Kind, Head: in.Head}
}

func intentFor(ps []factoryv1.PromotionIntent, class string) (factoryv1.PromotionIntent, bool) {
	for _, p := range ps {
		if p.Class == class {
			return p, true
		}
	}
	return factoryv1.PromotionIntent{}, false
}

// thresholdOf is the agreed-decision minimum a request is checked against: the broker's, else the
// class's, else the repository's.
func thresholdOf(minimum int, c evidence.ClassReport, rep evidence.Report) (int, error) {
	if minimum < 0 {
		return 0, errors.New("promotion minimum must not be negative")
	}
	if minimum == 0 {
		minimum = c.Evidence.Minimum
	}
	if minimum == 0 {
		minimum = rep.Minimum
	}
	return minimum, nil
}

// eligible is RP5's gate: agreed decisions at the threshold, no wrong call, a passed drill.
func eligible(e evidence.Evidence, threshold int) bool {
	return e.Clean >= threshold && e.Bad == 0 && e.Drill == evidence.DrillPassed
}

// repositoryBranch is a repository-held promotion's branch (RP13): one per class and base commit.
func repositoryBranch(class, base string) string { return "factory/promote-" + class + "-" + short(base) }

func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

func bounded(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func (s *Service) now() time.Time {
	if s.Now == nil {
		return time.Now()
	}
	return s.Now()
}
```

Then, in `openInRepository`, delete the line `held := &heldPR{head: ""}` and the later `held.head = head`. Pass `&heldPR{head: head}` as the last `openPR` argument instead. The intermediate form above only shows where the head is known.

- [ ] **Step 5: `Status` for a repository-held class.** Replace the first line of `Status` (`cfg, c, _, err := s.currentClass(ctx, repository, class)`) with:

```go
	if live := s.Cfg.Current(); live.RepositoryFor(repository) != nil && live.RepositoryAuthoritative(live.RepositoryFor(repository)) {
		return s.statusInRepository(ctx, live.RepositoryFor(repository), class, number)
	}
	cfg, c, _, err := s.currentClass(ctx, repository, class)
```

Add:

```go
// statusInRepository reads a repository-held promotion's pull request, the mode the watcher serves
// the class in (live only once no demotion holds it), and its intent's state for this pull request.
func (s *Service) statusInRepository(ctx context.Context, rc *config.Repository, class string, number int) (Status, error) {
	if s.Writer == nil {
		return Status{}, ErrNoWriteConnection
	}
	git, _, ok := s.Writer(rc.Name)
	if !ok {
		return Status{}, ErrNoWriteConnection
	}
	pr, err := git.PullRequest(ctx, number)
	if err != nil {
		return Status{}, err
	}
	out := Status{PullRequestState: pr.State, ServedMode: config.ModeShadow}
	if s.Watch != nil {
		if snap, ok := s.Watch.Snapshot(rc.Name); ok && snap.Err == nil {
			if r, ok := snap.Classes[class]; ok && r.Class.Live {
				if _, demoted := s.Watch.Demotions(rc.Name)[class]; !demoted {
					out.ServedMode = config.ModeLive
				}
			}
		}
	}
	if s.Intents != nil {
		if intents, _, err := s.Intents.Promotions(ctx, rc.Name); err == nil {
			if in, ok := intentFor(intents, class); ok && in.PullRequest == number {
				out.Intent = in.State
			}
		}
	}
	return out, nil
}
```

- [ ] **Step 6: `bodyFor` names what to merge.** Replace `bodyFor` with:

```go
// heldPR is what a repository-held promotion's body adds (RP12): the commit maku recognises.
type heldPR struct {
	head string
}

// bodyFor is the promotion pull request's body: what the policy will do once live and what checks
// its meaning (correctness signals CS7), then the evidence with its judge, never "clean". p is the
// one-line change; held, for a repository-held class, says what merging recognises.
func bodyFor(cfg *config.Config, repository, class string, c evidence.ClassReport, rep evidence.Report, p evidence.Proposal, held *heldPR) string {
	e := c.Evidence
	var body strings.Builder
	fmt.Fprintf(&body, "%s.\n\n", titleFor(repository, class))
	in, ok := meaning.For(cfg.RepositoryFor(repository), class)
	if !ok {
		in = meaning.Input{Name: class, Rules: meaning.InForce}
	}
	in.Mode = config.ModeLive
	fmt.Fprintf(&body, "Once merged: %s\n\n", meaning.Build(in).Text)
	fmt.Fprintf(&body, "Evidence read at %s:\n\n", rep.EvidenceAt.UTC().Format("2006-01-02 15:04 UTC"))
	fmt.Fprintf(&body, "- %d agreed decisions (minimum %d): shadow decisions a maintainer merged unchanged\n- %d wrong calls\n- rollback drill %s\n",
		e.Clean, e.Minimum, e.Bad, meaning.DrillWords(e.Drill))
	if len(e.Shadow.Judged) > 0 {
		body.WriteString("\nAgreed decisions:\n")
		for _, n := range e.Shadow.Judged {
			fmt.Fprintf(&body, "- https://github.com/%s/pull/%d\n", repository, n)
		}
	}
	fmt.Fprintf(&body, "\nOnly `%s` line %d changes, from `mode: shadow` to `mode: live`.\n", p.Path, p.Line)
	if held != nil {
		fmt.Fprintf(&body, "Merge this pull request unchanged. Maku recognises the commit `%s`; a push to it, or editing `mode` by hand, runs the policy in shadow.\n", short(held.head))
	}
	body.WriteString("The factory opens this pull request and never merges it. A maintainer reviews and merges it.")
	return body.String()
}
```

- [ ] **Step 7: Run the package.** It covers the untouched central tests (RP9).

Run: `go test -race -count=1 ./internal/factory/promote/...`
Expected: PASS, `TestOpenPromotesOneLineWithItsEvidence` and the rest of `promote_test.go` included.

- [ ] **Step 8: Commit.**

```bash
git add internal/factory/promote
git commit -m "feat(promote): open a repository-held promotion on the repository itself"
```

---

### Task 7: the factory API, the broker and the wiring of `OpenFor`

**Files:**
- Modify: `internal/factory/api/evidence.go:171` (`PolicyEditor.Promote`)
- Modify: `internal/factory/api/promote.go:42-65` (`policyPromote`); add `promoteRefusal`
- Modify: `internal/factory/api/evidence_test.go:75-84` (`fakeEditor`)
- Modify: `internal/factory/api/promote_test.go` (append)
- Modify: `internal/humanapi/policy.go:446-465` (`requestPromotion`)
- Modify: `internal/humanapi/policy_test.go` (`fakePolicyFactory`, append a test)
- Modify: `internal/app/factory_repos.go` (add `promotionWriter`); `internal/app/factory.go:869` (the `promote.Service`) and `:1595` (`policyEditor.Promote`)
- Modify: `internal/app/factory_live_test.go` (append)

**Interfaces:**
- Consumes: `promote.Request`, `(*promote.Service).OpenFor`, the promote errors (Task 6), `(*statuswriter.Writer)` as `promote.Intents` (Task 3), `(*fmetrics.Set)` as `promote.Recorder` (Task 5).
- Produces:
  - `PolicyEditor.Promote(ctx, repository, class, requestedBy string, minimum int) (any, error)`
  - `func promoteRefusal(err error) (int, string)`
  - `func (c *repoConns) promotionWriter(src config.Source) func(string) (promote.RepoGit, string, bool)`
  - The broker reply gains `kind` and `head`.

- [ ] **Step 1: Write the failing API test.** In `evidence_test.go`, give `fakeEditor` two fields and a new `Promote`:

```go
type fakeEditor struct {
	previews, timelines, recents, backtests int
	backtestErr                             error
	drillErr                                error
	promoteErr                              error
	promotedBy                              string
}
```

```go
func (f *fakeEditor) Promote(_ context.Context, repo, class, requestedBy string, _ int) (any, error) {
	f.promotedBy = requestedBy
	if f.promoteErr != nil {
		return nil, f.promoteErr
	}
	return map[string]any{"repository": repo, "class": class, "pullRequest": 42, "pullRequestURL": "https://github.com/example/repo/pull/42"}, nil
}
```

Append to `promote_test.go`:

```go
// RP5, RP12, RP13: a promotion that opens nothing says why, and the factory logs the cause.
func TestPromoteRefusalNamesAndLogsItsCause(t *testing.T) {
	for _, tc := range []struct {
		err    error
		code   int
		reason string
	}{
		{promote.ErrPolicyMoving, http.StatusConflict, "policy_moving"},
		{promote.ErrNoWriteConnection, http.StatusServiceUnavailable, "no_write_connection"},
		{promote.ErrPromotionOpen, http.StatusConflict, "promotion_open"},
		{promote.ErrPromotionBranch, http.StatusConflict, "promotion_branch_exists"},
		{promote.ErrNotEligible, http.StatusConflict, "not_eligible"},
		{promote.ErrNotPromotable, http.StatusConflict, "not_promotable"},
		{promote.ErrNoRepositoryObject, http.StatusServiceUnavailable, "no_repository_object"},
		{errors.New("GitHub answered 502"), http.StatusServiceUnavailable, "promotion_unavailable"},
	} {
		s := policiesServer(true)
		s.Editor.(*fakeEditor).promoteErr = tc.err
		var logs bytes.Buffer
		s.Log = slog.New(slog.NewTextHandler(&logs, nil))
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/policy/promote",
			strings.NewReader(`{"repository":"`+coordPrimary+`","class":"docs"}`))
		req.Header.Set("Authorization", "Bearer human")
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, req)
		if w.Code != tc.code || !strings.Contains(w.Body.String(), `"`+tc.reason+`"`) {
			t.Errorf("%v: %d %s", tc.err, w.Code, w.Body)
		}
		if !strings.Contains(logs.String(), tc.reason) {
			t.Errorf("%v: not logged: %s", tc.err, logs.String())
		}
	}
}

// The intent names who asked: the principal the factory authenticated, never a body field.
func TestPromoteForwardsTheRequester(t *testing.T) {
	s := policiesServer(true)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/policy/promote",
		strings.NewReader(`{"repository":"`+coordPrimary+`","class":"docs"}`))
	req.Header.Set("Authorization", "Bearer human")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK || s.Editor.(*fakeEditor).promotedBy == "" {
		t.Fatalf("%d %s, requester %q", w.Code, w.Body, s.Editor.(*fakeEditor).promotedBy)
	}
}
```

- [ ] **Step 2: Run it and watch it fail.**

Run: `go test -race -count=1 -run 'TestPromoteRefusalNamesAndLogsItsCause|TestPromoteForwardsTheRequester|TestPromotionAndDrillRoutes' ./internal/factory/api/`
Expected: build FAIL: `*fakeEditor does not implement PolicyEditor (wrong type for method Promote)`.

- [ ] **Step 3: Change the interface and the handler.** In `evidence.go`, change the `Promote` line of `PolicyEditor` to:

```go
	// Promote opens a promotion; requestedBy is the authenticated principal, kept on a
	// repository-held promotion's intent.
	Promote(ctx context.Context, repository, class, requestedBy string, minimum int) (any, error)
```

In `promote.go`, replace the call and the error branch of `policyPromote`:

```go
	out, err := s.Editor.Promote(r.Context(), repo, in.Class, p.ID, in.Minimum)
	if err != nil {
		code, reason := promoteRefusal(err)
		if s.Log != nil {
			s.Log.ErrorContext(r.Context(), "policy promote: "+reason, "repository", repo, "class", in.Class, "error", err)
		}
		refuse(w, code, reason)
		return
	}
```

Add after `drillRefusal`:

```go
// promoteRefusal names why a promotion opened nothing (RP5, RP12, RP13), so the page and
// `maku policy promote` say which; anything else is promotion_unavailable.
func promoteRefusal(err error) (int, string) {
	switch {
	case errors.Is(err, promote.ErrPolicyMoving):
		return http.StatusConflict, "policy_moving"
	case errors.Is(err, promote.ErrNoWriteConnection):
		return http.StatusServiceUnavailable, "no_write_connection"
	case errors.Is(err, promote.ErrPromotionOpen):
		return http.StatusConflict, "promotion_open"
	case errors.Is(err, promote.ErrPromotionBranch):
		return http.StatusConflict, "promotion_branch_exists"
	case errors.Is(err, promote.ErrNotEligible):
		return http.StatusConflict, "not_eligible"
	case errors.Is(err, promote.ErrNotPromotable):
		return http.StatusConflict, "not_promotable"
	case errors.Is(err, promote.ErrNoRepositoryObject):
		return http.StatusServiceUnavailable, "no_repository_object"
	}
	return http.StatusServiceUnavailable, "promotion_unavailable"
}
```

- [ ] **Step 4: Run the API package.**

Run: `go test -race -count=1 ./internal/factory/api/...`
Expected: PASS.

- [ ] **Step 5: Write the failing broker test.** In `internal/humanapi/policy_test.go`, add fields to `fakePolicyFactory`:

```go
	// promoted and promoteErr are PolicyPromote's answer when set.
	promoted   promotepkg.Result
	promoteErr error
```

Begin `PolicyPromote` with:

```go
	f.tokens = append(f.tokens, token)
	if f.promoteErr != nil {
		return promotepkg.Result{}, f.promoteErr
	}
	if f.promoted.PullRequest != 0 {
		return f.promoted, nil
	}
```

Remove the original `f.tokens = append(f.tokens, token)` line that follows. Append:

```go
// RP5, RP12: the factory's refusal reaches the page in its own words, and a repository-held
// promotion answers its pull request, its kind and its head, with no command.
func TestPromotionForwardsTheFactorysAnswer(t *testing.T) {
	f, m := newPolicy(20)
	f.promoted = promotepkg.Result{PullRequest: 93, PullRequestURL: "https://github.com/Smana/maku/pull/93", Branch: "factory/promote-docs-links-ba5e000",
		Kind: "raise", Head: "c0ffee0000000000000000000000000000000000", Proposal: evidence.Proposal{Path: evidence.PolicyPath, Line: 4, File: "factory: aws-0\n"}}
	e := setup(t, policyOn(f, m))
	code, body := promote(t, e, "maint", map[string]string{"repository": policyRepo, "class": "docs-links"})
	if code != http.StatusCreated || !strings.Contains(body, `"pullRequestURL":"https://github.com/Smana/maku/pull/93"`) ||
		!strings.Contains(body, `"kind":"raise"`) || !strings.Contains(body, `"head":"c0ffee0000000000000000000000000000000000"`) ||
		strings.Contains(body, `"command"`) {
		t.Fatalf("%d %s", code, body)
	}
	f2, m2 := newPolicy(20)
	f2.promoteErr = runrequest.ErrRefused{Status: http.StatusConflict, Reason: "policy_moving"}
	e2 := setup(t, policyOn(f2, m2))
	if code, body := promote(t, e2, "maint", map[string]string{"repository": policyRepo, "class": "docs-links"}); code != http.StatusConflict ||
		!strings.Contains(body, `"policy_moving"`) {
		t.Fatalf("%d %s", code, body)
	}
}
```

- [ ] **Step 6: Run it and watch it fail.**

Run: `go test -race -count=1 -run TestPromotionForwardsTheFactorysAnswer ./internal/humanapi/`
Expected: FAIL. There is no `"kind"` in the reply, and the refusal reads `promotion_unavailable`.

- [ ] **Step 7: Forward the answer.** In `requestPromotion` (`humanapi/policy.go`), replace the `PolicyPromote` error branch:

```go
	opened, err := s.Policy.Factory.PolicyPromote(r.Context(), p.AccessToken, rep.Repository, c.Class, threshold)
	if err != nil {
		var ref runrequest.ErrRefused
		if errors.As(err, &ref) { // the factory's bounded reason: policy_moving, no_write_connection, …
			refuseJSON(w, ref.Status, ref.Reason)
			return
		}
		refuseJSON(w, http.StatusServiceUnavailable, "promotion_unavailable")
		return
	}
```

Replace the final reply's struct:

```go
	_ = json.NewEncoder(w).Encode(struct {
		Promotion store.Promotion   `json:"promotion"`
		Proposal  evidence.Proposal `json:"proposal"`
		Command   string            `json:"command,omitempty"`
		Kind      string            `json:"kind,omitempty"`
		Head      string            `json:"head,omitempty"`
	}{out, opened.Proposal, opened.Command, opened.Kind, opened.Head})
```

- [ ] **Step 8: Run the broker package.**

Run: `go test -race -count=1 ./internal/humanapi/...`
Expected: PASS. The MCP refusal of `/api/policy/promotions` stays covered by `approvalroutes_test.go`.

- [ ] **Step 9: Write the failing wiring test.** Append to `internal/app/factory_live_test.go`:

```go
// RP2.4: a promotion writes as writeGit's choice and names its login: the merger App when
// connected, else the factory App; none without a write connection or a login.
func TestRepoConnsPromotionWriterNamesItsLogin(t *testing.T) {
	factoryGH, mergerGH := &forge.GitHub{}, &forge.GitHub{}
	var typedNilGH *forge.GitHub
	c := &repoConns{by: map[string]repoConn{
		"o/separate": {gh: factoryGH, merger: mergerGH},
		"o/absent":   {gh: factoryGH, merger: forge.Absent{}},
		"o/typednil": {gh: factoryGH, merger: typedNilGH},
		"o/empty":    {gh: nil, merger: forge.Absent{}},
	}}
	cfg := &config.Config{FactoryLogin: "factory[bot]", Repositories: []config.Repository{
		{Name: "o/separate", Merge: config.Merge{MergerLogin: "merger[bot]"}}, {Name: "o/absent"}, {Name: "o/typednil"}, {Name: "o/empty"}}}
	w := c.promotionWriter(cfg)
	if g, login, ok := w("O/Separate"); !ok || g != promote.RepoGit(mergerGH) || login != "merger[bot]" {
		t.Fatalf("separate: %v %q %v", g, login, ok)
	}
	for _, repo := range []string{"o/absent", "o/typednil"} {
		if g, login, ok := w(repo); !ok || g != promote.RepoGit(factoryGH) || login != "factory[bot]" {
			t.Fatalf("%s: %v %q %v", repo, g, login, ok)
		}
	}
	for _, repo := range []string{"o/empty", "o/unknown"} {
		if _, _, ok := w(repo); ok {
			t.Fatalf("%s has a writer", repo)
		}
	}
}
```

If `factory_live_test.go` does not import `promote` yet, add the import `"github.com/Smana/maku/internal/factory/promote"`.

- [ ] **Step 10: Implement `promotionWriter`.** Add to `factory_repos.go` after `writeGit`:

```go
// promotionWriter is a repository's promotion connection and the login it writes as (RP2.4):
// writeGit's choice, the merger App when connected, else the factory App. The login becomes the
// intent's openedBy, which the recognizer compares with the pull request's author.
func (c *repoConns) promotionWriter(src config.Source) func(string) (promote.RepoGit, string, bool) {
	return func(name string) (promote.RepoGit, string, bool) {
		rc, ok := c.get(name)
		if !ok {
			return nil, "", false
		}
		cfg := src.Current()
		if g, ok := rc.merger.(promote.RepoGit); ok && g != nil {
			if gh, isGH := g.(*forge.GitHub); !isGH || gh != nil {
				r := cfg.RepositoryFor(name)
				if r == nil || r.Merge.MergerLogin == "" {
					return nil, "", false
				}
				return g, r.Merge.MergerLogin, true
			}
		}
		if rc.gh == nil || cfg.FactoryLogin == "" {
			return nil, "", false
		}
		return rc.gh, cfg.FactoryLogin, true
	}
}
```

- [ ] **Step 11: Wire the service.** In `factory.go`, replace `Promotions: &promote.Service{Cfg: live, Reports: ev, Git: conns.writeGit, Merger: func(repo string) (promote.Reverter, bool) { … }}}` with a variable built before `apiSrv.Editor = …`:

```go
		promotions := &promote.Service{Cfg: live, Reports: ev, Git: conns.writeGit, Merger: func(repo string) (promote.Reverter, bool) {
			// A drill's revert is a merge-side call (R16): the merger App holds contents: write, the
			// factory App does not when the merger is separate.
			c, ok := conns.get(repo)
			if !ok || c.merger == nil {
				return nil, false
			}
			return c.merger, true
		}, Intents: statusWriter, Writer: conns.promotionWriter(live), Metrics: m, Now: time.Now}
		if policyWatch != nil { // a nil *Watch in the interface would not read as nil
			promotions.Watch = policyWatch
		}
```

Then write `Promotions: promotions}` in the `policyEditor` literal. Replace `policyEditor.Promote`:

```go
func (e policyEditor) Promote(ctx context.Context, repository, class, requestedBy string, minimum int) (any, error) {
	return e.Promotions.OpenFor(ctx, promote.Request{Repository: repository, Class: class, Minimum: minimum, RequestedBy: requestedBy})
}
```

- [ ] **Step 12: Build and run the app tests that cover it.**

Run: `go build ./... && go test -race -count=1 -run 'TestRepoConns' ./internal/app/`
Expected: PASS.

- [ ] **Step 13: Commit.**

```bash
git add internal/factory/api internal/humanapi internal/app
git commit -m "feat(factory): open repository-held promotions and say why one is refused"
```

---

### Task 8: the `Recognizer`

**Files:**
- Create: `internal/factory/promote/recognize.go`
- Create: `internal/factory/promote/recognize_test.go`

**Interfaces:**
- Consumes:
  - `Intents`, `Reports`, `Recorder`, the outcomes, `short` (Task 6)
  - `mergepolicy.Served`, `(*Watch).Served`, `(*Watch).LiftDemotion`, `(*Watch).Demotions` (Task 2)
  - `evidence.BlockBadOutcome`, `evidence.BlockNoDrill`
  - `(*config.Repository).IsMaintainer`
- Produces:
  - `type LiftWatch interface{ Served; Demotions; LiftDemotion }`
  - `type PRForge interface{ PullRequest; Comment }`
  - `type Recognizer struct{ Cfg; Intents; Watch LiftWatch; Reports; Forge func(string) (PRForge, bool); Metrics; Log; Now; Leader func() bool; Every }`
  - `Kick()`, `NeedLeaderElection() bool` (false), `Start(ctx) error`, `RecognizeOnce(ctx) error`

Recognition rule, with every fact read from GitHub or the factory (RP2):
1. A missing PR after one hour drops the intent (RP12).
2. CLOSED drops it (`closed`).
3. OPEN with a moved head marks it `changed` and comments once.
4. MERGED with a moved head, another author, a fork or another base marks it `changed` and comments once.
5. A merger who is not a maintainer gives `vetoed` / `merged_by_other`.
6. An unreadable evidence read is counted `unreadable` and retried.
7. `bad_outcome` or `no_drill` gives `vetoed` (RP6).
8. If `LiftDemotion` lifts, the intent is `recognized`. It is also `recognized` if the served class already equals `want`, is live and is not demoted.
9. A differing class read more than 10 minutes after the merge gives `class_changed`. Otherwise the recognizer waits.

On every replica, a `recognized` intent re-lifts that replica's own demotion of the file named by `LiftedHash`. Each replica's watcher demotes on its own read, and only the leader verifies.

- [ ] **Step 1: Write the failing tests.** Create `recognize_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package promote

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/forge"
)

type fakePRForge struct {
	pr       forge.PR
	err      error
	reads    int
	comments []string
}

func (f *fakePRForge) PullRequest(_ context.Context, n int) (forge.PR, error) {
	f.reads++
	pr := f.pr
	pr.Number = n
	return pr, f.err
}
func (f *fakePRForge) Comment(_ context.Context, _ int, body string) error {
	f.comments = append(f.comments, body)
	return nil
}

func mergedPR() forge.PR {
	return forge.PR{State: "MERGED", BaseRef: "main", HeadSHA: testHead, Author: "ogenki-agent-merger[bot]", MergedBy: "Smana",
		MergedAt: heldNow.Add(-time.Minute), URL: "https://github.com/Smana/ai-native-ref/pull/93"}
}

func (r *heldRig) recognizer(f *fakePRForge) *Recognizer {
	return &Recognizer{Cfg: r.s.Cfg, Intents: r.intents, Watch: r.watch, Reports: r.s.Reports, Metrics: r.metrics, Now: r.s.Now,
		Forge: func(string) (PRForge, bool) { return f, true }}
}

func hashOf(body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:])
}

func TestRecognize(t *testing.T) {
	for name, tc := range map[string]struct {
		read     []string // files the watcher reads once the intent exists, in order
		pr       func(pr *forge.PR)
		before   func(t *testing.T, r *heldRig)
		noIntent bool
		state    string // "" once the intent is dropped
		reason   string
		demoted  []string
		outcomes []string
		comment  string // a substring of the one comment, when one is expected
	}{
		"merged unchanged by a maintainer lifts the demotion": {read: []string{liveFile},
			state: factoryv1.PromotionRecognized, outcomes: []string{"docs-links:recognized"}},
		"a moved head keeps it demoted and comments once": {read: []string{liveFile}, pr: func(pr *forge.PR) { pr.HeadSHA = otherHead },
			state: factoryv1.PromotionChanged, demoted: []string{"docs-links"}, outcomes: []string{"docs-links:changed"},
			comment: "merged a different change than maku opened at `c0ffee0`"},
		"an open pull request whose head moved is marked changed before it merges": {
			pr:    func(pr *forge.PR) { pr.State, pr.HeadSHA = "OPEN", otherHead },
			state: factoryv1.PromotionChanged, outcomes: []string{"docs-links:changed"},
			comment: "This pull request changed after maku opened it at `c0ffee0`. Merging it will not promote `docs-links`"},
		"an author that is not the recorded App keeps it": {read: []string{liveFile}, pr: func(pr *forge.PR) { pr.Author = "ogenki-agents[bot]" },
			state: factoryv1.PromotionChanged, demoted: []string{"docs-links"}, outcomes: []string{"docs-links:changed"}, comment: "not promoted"},
		"a pull request from a fork keeps it": {read: []string{liveFile}, pr: func(pr *forge.PR) { pr.CrossRepository = true },
			state: factoryv1.PromotionChanged, demoted: []string{"docs-links"}, outcomes: []string{"docs-links:changed"}, comment: "not promoted"},
		"a merge into another base keeps it": {read: []string{liveFile}, pr: func(pr *forge.PR) { pr.BaseRef = "release" },
			state: factoryv1.PromotionChanged, demoted: []string{"docs-links"}, outcomes: []string{"docs-links:changed"}, comment: "not promoted"},
		"a merge by someone who is not a maintainer keeps it": {read: []string{liveFile}, pr: func(pr *forge.PR) { pr.MergedBy = "outsider" },
			state: factoryv1.PromotionVetoed, reason: OutcomeMergedByOther, demoted: []string{"docs-links"}, outcomes: []string{"docs-links:merged_by_other"}},
		"a hand edit, or an agent's pull request with the same line, has no intent and keeps it": {read: []string{liveFile}, noIntent: true,
			demoted: []string{"docs-links"}},
		"a class changed on the base keeps it": {read: []string{liveFile, looserFile}, pr: func(pr *forge.PR) { pr.MergedAt = heldNow.Add(-20 * time.Minute) },
			state: factoryv1.PromotionClassChanged, demoted: []string{"docs-links"}, outcomes: []string{"docs-links:class_changed"}},
		"a relaxation right after the promotion merge stays demoted": {read: []string{liveFile, looserFile},
			state: factoryv1.PromotionOpen, demoted: []string{"docs-links"}},
		"another class relaxed in the same merge stays demoted while this one lifts": {read: []string{bothLiveFile},
			state: factoryv1.PromotionRecognized, demoted: []string{"revert"}, outcomes: []string{"docs-links:recognized"}},
		"a wrong call after open keeps it, vetoed": {read: []string{liveFile},
			before: func(_ *testing.T, r *heldRig) {
				r.report.Classes[0].Evidence.Bad, r.report.Classes[0].Evidence.Blockers = 1, []string{evidence.BlockBadOutcome}
			},
			state: factoryv1.PromotionVetoed, reason: evidence.BlockBadOutcome, demoted: []string{"docs-links"}, outcomes: []string{"docs-links:vetoed"}},
		"a missing drill at merge keeps it, vetoed": {read: []string{liveFile},
			before: func(_ *testing.T, r *heldRig) { r.report.Classes[0].Evidence.Blockers = []string{evidence.BlockNoDrill} },
			state:  factoryv1.PromotionVetoed, reason: evidence.BlockNoDrill, demoted: []string{"docs-links"}, outcomes: []string{"docs-links:vetoed"}},
		"unreadable evidence retries and never lifts": {read: []string{liveFile},
			before: func(_ *testing.T, r *heldRig) { r.report.EvidenceAt = nil },
			state:  factoryv1.PromotionOpen, demoted: []string{"docs-links"}, outcomes: []string{"docs-links:unreadable"}},
		"closed unmerged drops the intent": {pr: func(pr *forge.PR) { pr.State = "CLOSED" }, outcomes: []string{"docs-links:closed"}},
		"an intent whose pull request never opened is dropped after an hour": {
			before: func(_ *testing.T, r *heldRig) { r.intents.by[strings.ToLower(heldRepo)][0].PullRequest = 0 }},
	} {
		t.Run(name, func(t *testing.T) {
			r := newHeldRig(t, heldFile)
			if !tc.noIntent {
				r.intend(t)
			}
			for _, f := range tc.read {
				r.watch.Observe(t.Context(), heldRepo, []byte(f))
			}
			pr := mergedPR()
			if tc.pr != nil {
				tc.pr(&pr)
			}
			f := &fakePRForge{pr: pr}
			if tc.before != nil {
				tc.before(t, r)
			}
			if err := r.recognizer(f).RecognizeOnce(t.Context()); err != nil {
				t.Fatal(err)
			}
			state, reason := "", ""
			if in, ok := r.intent(); ok {
				state, reason = in.State, in.Reason
			}
			if state != tc.state || reason != tc.reason {
				t.Fatalf("intent %q (%q), want %q (%q)", state, reason, tc.state, tc.reason)
			}
			if got := slices.Sorted(maps.Keys(r.watch.Demotions(heldRepo))); !slices.Equal(got, tc.demoted) {
				t.Fatalf("demoted %q, want %q", got, tc.demoted)
			}
			if !slices.Equal(r.metrics.got, tc.outcomes) {
				t.Fatalf("outcomes %q, want %q", r.metrics.got, tc.outcomes)
			}
			if tc.comment == "" && len(f.comments) != 0 || tc.comment != "" && (len(f.comments) != 1 || !strings.Contains(f.comments[0], tc.comment)) {
				t.Fatalf("comments %q, want one with %q", f.comments, tc.comment)
			}
		})
	}
}

// Either order converges (RP1): a pass before the watcher's read waits, the read demotes as
// before, and the next pass lifts it and records the file it lifted.
func TestRecognizeWaitsForTheWatchersRead(t *testing.T) {
	r := newHeldRig(t, heldFile)
	r.intend(t)
	rec := r.recognizer(&fakePRForge{pr: mergedPR()})
	if err := rec.RecognizeOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if in, _ := r.intent(); in.State != factoryv1.PromotionOpen {
		t.Fatalf("recognised before the read: %+v", in)
	}
	r.watch.Observe(t.Context(), heldRepo, []byte(liveFile))
	if len(r.watch.Demotions(heldRepo)) != 1 {
		t.Fatal("the merged raise is not demoted on read")
	}
	if err := rec.RecognizeOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if in, _ := r.intent(); in.State != factoryv1.PromotionRecognized || in.LiftedHash != hashOf(liveFile) || len(r.watch.Demotions(heldRepo)) != 0 {
		t.Fatalf("%+v %v", in, r.watch.Demotions(heldRepo))
	}
}

// A restart: the demotion seeded from status and the persisted intent lift after the first read.
func TestRecognizeAfterARestart(t *testing.T) {
	r := newHeldRig(t)
	r.watch.SeedDemotions(t.Context(), heldRepo, map[string]string{"docs-links": hashOf(liveFile)})
	r.intend(t)
	rec := r.recognizer(&fakePRForge{pr: mergedPR()})
	if err := rec.RecognizeOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(r.watch.Demotions(heldRepo)) != 1 {
		t.Fatal("lifted before any read")
	}
	r.watch.Observe(t.Context(), heldRepo, []byte(liveFile))
	if err := rec.RecognizeOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if in, _ := r.intent(); in.State != factoryv1.PromotionRecognized || len(r.watch.Demotions(heldRepo)) != 0 {
		t.Fatalf("%+v %v", in, r.watch.Demotions(heldRepo))
	}
}

// Each replica's watcher demotes on its own read: a follower lifts its demotion of the very file the
// leader recognised, reads no pull request, counts nothing, and keeps a later relaxation demoted.
func TestEveryReplicaReappliesARecognizedLift(t *testing.T) {
	r := newHeldRig(t, heldFile)
	in := r.intend(t)
	r.watch.Observe(t.Context(), heldRepo, []byte(liveFile))
	f := &fakePRForge{err: errors.New("a follower reads no pull request")}
	rec := r.recognizer(f)
	rec.Leader = func() bool { return false }
	if err := rec.RecognizeOnce(t.Context()); err != nil || f.reads != 0 || len(r.watch.Demotions(heldRepo)) != 1 {
		t.Fatalf("a follower acted on an open intent: %v reads %d", err, f.reads)
	}
	in.State, in.LiftedHash = factoryv1.PromotionRecognized, hashOf(liveFile)
	r.intents.by[strings.ToLower(heldRepo)] = []factoryv1.PromotionIntent{in}
	if err := rec.RecognizeOnce(t.Context()); err != nil || len(r.watch.Demotions(heldRepo)) != 0 || f.reads != 0 || len(r.metrics.got) != 0 {
		t.Fatalf("not re-applied: %v %v reads %d outcomes %q", err, r.watch.Demotions(heldRepo), f.reads, r.metrics.got)
	}
	r.watch.Observe(t.Context(), heldRepo, []byte(looserFile))
	if err := rec.RecognizeOnce(t.Context()); err != nil || len(r.watch.Demotions(heldRepo)) != 1 {
		t.Fatalf("a later relaxation was lifted: %v %v", err, r.watch.Demotions(heldRepo))
	}
}
```

- [ ] **Step 2: Run them and watch them fail.**

Run: `go test -race -count=1 -run 'TestRecognize|TestEveryReplicaReappliesARecognizedLift' ./internal/factory/promote/`
Expected: build FAIL: `undefined: Recognizer`.

- [ ] **Step 3: Implement `recognize.go`.**

```go
// SPDX-License-Identifier: Apache-2.0

package promote

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/mergepolicy"
)

const (
	recognizeEvery = 5 * time.Minute // A3: the fence period
	// settle is how long after a merge the watcher's read may still be the file before it: past it,
	// a served class that is not the proposed one changed on the default branch.
	settle = 10 * time.Minute
	// orphanAfter is how long an intent may wait for its pull request (RP12).
	orphanAfter = time.Hour
)

// The comments a changed promotion gets, once (RP8): never the pull request's text.
const (
	openChanged   = "This pull request changed after maku opened it at `%s`. Merging it will not promote `%s`: the policy will run in shadow. Close it and promote again."
	mergedChanged = "This pull request merged a different change than maku opened at `%s`: `%s` was not promoted and runs in shadow. Promote it again."
)

// LiftWatch is the watcher's side of recognition (RP10).
type LiftWatch interface {
	Served(repository, class string) (mergepolicy.Served, bool)
	Demotions(repository string) map[string]mergepolicy.Demotion
	LiftDemotion(ctx context.Context, repository, class, want string) bool
}

// PRForge reads a promotion pull request and comments on it, as the factory App.
type PRForge interface {
	PullRequest(ctx context.Context, number int) (forge.PR, error)
	Comment(ctx context.Context, number int, body string) error
}

// Recognizer lifts a demotion once a promotion pull request the factory opened merged as it was
// opened, by a maintainer, with no veto since (RP1, RP2, RP6, RP8). Nothing is read from the pull
// request's title, body, branch name, labels or trailers. Only the leader reads GitHub, moves an
// intent's state, comments and counts. Every replica re-applies the lifts the leader recognised,
// because each replica's watcher demotes on its own read.
type Recognizer struct {
	Cfg     config.Source
	Intents Intents
	Watch   LiftWatch
	Reports Reports
	Forge   func(repository string) (PRForge, bool)
	Metrics Recorder
	Log     *slog.Logger
	Now     func() time.Time
	// Leader reports whether this replica leads; nil leads.
	Leader func() bool
	Every  time.Duration // recognizeEvery when zero

	kick chan struct{}
	once sync.Once
}

func (r *Recognizer) init() { r.once.Do(func() { r.kick = make(chan struct{}, 1) }) }

// Kick asks for a pass soon; kicks coalesce. The watcher kicks it on each demotion change.
func (r *Recognizer) Kick() {
	r.init()
	select {
	case r.kick <- struct{}{}:
	default:
	}
}

// NeedLeaderElection is false: every replica re-applies recognised lifts, and RecognizeOnce does
// the leader's part only where Leader says so.
func (*Recognizer) NeedLeaderElection() bool { return false }

// Start runs a pass at once, then every period and on each kick, until ctx ends.
func (r *Recognizer) Start(ctx context.Context) error {
	r.init()
	every := r.Every
	if every <= 0 {
		every = recognizeEvery
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if err := r.RecognizeOnce(ctx); err != nil {
			r.log().Warn("repository merge policy promotions: pass failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		case <-r.kick:
		}
	}
}

// RecognizeOnce is one pass over every Repository's intents, for the repositories whose own file
// holds the classes (RP9).
func (r *Recognizer) RecognizeOnce(ctx context.Context) error {
	all, err := r.Intents.AllPromotions(ctx)
	if err != nil {
		return err
	}
	cfg := r.Cfg.Current()
	leader := r.Leader == nil || r.Leader()
	var errs []error
	for repository, intents := range all {
		rc := cfg.RepositoryFor(repository)
		if rc == nil || !cfg.RepositoryAuthoritative(rc) {
			continue
		}
		for _, in := range intents {
			switch {
			case in.State == factoryv1.PromotionRecognized:
				r.reapply(ctx, rc.Name, in)
			case in.State == factoryv1.PromotionOpen && leader:
				errs = append(errs, r.recognize(ctx, rc, in))
			}
		}
	}
	return errors.Join(errs...)
}

// reapply lifts this replica's demotion of the very file a recognised promotion lifted, and of no
// other: a later relaxation is another file, and LiftDemotion still checks want.
func (r *Recognizer) reapply(ctx context.Context, repository string, in factoryv1.PromotionIntent) {
	if d, ok := r.Watch.Demotions(repository)[in.Class]; ok && in.LiftedHash != "" && d.Hash == in.LiftedHash {
		r.Watch.LiftDemotion(ctx, repository, in.Class, in.Want)
	}
}

// recognize moves one open intent (RP2, RP6, RP8, RP12); a state it cannot settle yet it leaves.
func (r *Recognizer) recognize(ctx context.Context, rc *config.Repository, in factoryv1.PromotionIntent) error {
	repository := rc.Name
	if in.PullRequest == 0 {
		if r.now().Sub(in.OpenedAt.Time) >= orphanAfter {
			return r.Intents.DropPromotion(ctx, repository, in.Class)
		}
		return nil
	}
	f, ok := r.Forge(repository)
	if !ok {
		return nil
	}
	pr, err := f.PullRequest(ctx, in.PullRequest)
	if err != nil {
		return fmt.Errorf("read %s#%d: %w", repository, in.PullRequest, err)
	}
	switch pr.State {
	case "CLOSED":
		r.count(ctx, repository, in, OutcomeClosed, pr)
		return r.Intents.DropPromotion(ctx, repository, in.Class)
	case "OPEN":
		if pr.HeadSHA != in.Head {
			return r.changed(ctx, f, repository, in, pr, openChanged)
		}
		return nil
	case "MERGED":
	default:
		return nil
	}
	if pr.CrossRepository || pr.HeadSHA != in.Head || !sameLogin(pr.Author, in.OpenedBy) {
		return r.changed(ctx, f, repository, in, pr, mergedChanged)
	}
	rep, err := r.Reports.Report(ctx, repository)
	if err != nil {
		r.count(ctx, repository, in, OutcomeUnreadable, pr) // RP6: retried next pass, never lifted
		return nil
	}
	if !strings.EqualFold(pr.BaseRef, rep.DefaultBranch) {
		return r.changed(ctx, f, repository, in, pr, mergedChanged)
	}
	if !rc.IsMaintainer(pr.MergedBy) {
		return r.finish(ctx, repository, in, factoryv1.PromotionVetoed, OutcomeMergedByOther, OutcomeMergedByOther, pr)
	}
	ev, ok := classEvidence(rep, in.Class)
	if !ok {
		r.count(ctx, repository, in, OutcomeUnreadable, pr)
		return nil
	}
	for _, b := range ev.Blockers {
		if b == evidence.BlockBadOutcome || b == evidence.BlockNoDrill {
			return r.finish(ctx, repository, in, factoryv1.PromotionVetoed, b, OutcomeVetoed, pr)
		}
	}
	if r.Watch.LiftDemotion(ctx, repository, in.Class, in.Want) {
		return r.recognized(ctx, repository, in, pr)
	}
	served, ok := r.Watch.Served(repository, in.Class)
	switch {
	case !ok:
		return nil
	case served.Digest == in.Want && served.Live && !served.Demoted:
		return r.recognized(ctx, repository, in, pr)
	case served.Digest != in.Want && served.Read.After(pr.MergedAt.Add(settle)):
		return r.finish(ctx, repository, in, factoryv1.PromotionClassChanged, "", OutcomeClassChanged, pr)
	}
	return nil // the watcher has not read the merged file yet
}

// recognized records the file whose demotion was lifted, for every replica to re-apply.
func (r *Recognizer) recognized(ctx context.Context, repository string, in factoryv1.PromotionIntent, pr forge.PR) error {
	if s, ok := r.Watch.Served(repository, in.Class); ok {
		in.LiftedHash = s.Hash
	}
	return r.finish(ctx, repository, in, factoryv1.PromotionRecognized, "", OutcomeRecognized, pr)
}

// changed marks in changed and says so once on the pull request (RP8): the state is written first,
// so the next pass never comments again.
func (r *Recognizer) changed(ctx context.Context, f PRForge, repository string, in factoryv1.PromotionIntent, pr forge.PR, words string) error {
	if err := r.finish(ctx, repository, in, factoryv1.PromotionChanged, "", OutcomeChanged, pr); err != nil {
		return err
	}
	if err := f.Comment(ctx, pr.Number, fmt.Sprintf(words, short(in.Head), in.Class)); err != nil {
		return fmt.Errorf("comment on %s#%d: %w", repository, pr.Number, err)
	}
	return nil
}

// finish moves in to state and counts outcome once: a failed write is retried by the next pass.
func (r *Recognizer) finish(ctx context.Context, repository string, in factoryv1.PromotionIntent, state, reason, outcome string, pr forge.PR) error {
	in.State, in.Reason = state, reason
	if err := r.Intents.PutPromotion(ctx, repository, in); err != nil {
		return fmt.Errorf("record the promotion of %s in %s: %w", in.Class, repository, err)
	}
	r.count(ctx, repository, in, outcome, pr)
	return nil
}

// count counts outcome and logs it: ids and codes only, never pull request text.
func (r *Recognizer) count(ctx context.Context, repository string, in factoryv1.PromotionIntent, outcome string, pr forge.PR) {
	if r.Metrics != nil {
		r.Metrics.PolicyPromotion(ctx, repository, in.Class, outcome)
	}
	if outcome == OutcomeRecognized {
		r.log().Info("repository merge policy promotion recognized", "repository", repository, "class", in.Class,
			"pr", pr.Number, "head", in.Head, "merged_by", pr.MergedBy)
		return
	}
	r.log().Info("repository merge policy promotion not recognized", "repository", repository, "class", in.Class,
		"pr", pr.Number, "head", in.Head, "outcome", outcome)
}

// classEvidence is class's evidence in rep; false while it is unread.
func classEvidence(rep evidence.Report, class string) (evidence.Evidence, bool) {
	if rep.EvidenceAt == nil {
		return evidence.Evidence{}, false
	}
	for _, c := range rep.Classes {
		if c.Class == class && c.Evidence != nil {
			return *c.Evidence, true
		}
	}
	return evidence.Evidence{}, false
}

// sameLogin compares two GitHub logins as GitHub does, case aside; an empty one is no one.
func sameLogin(a, b string) bool { return a != "" && strings.EqualFold(a, b) }

func (r *Recognizer) now() time.Time {
	if r.Now == nil {
		return time.Now()
	}
	return r.Now()
}

func (r *Recognizer) log() *slog.Logger {
	if r.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return r.Log
}
```

- [ ] **Step 4: Run the package.**

Run: `go test -race -count=1 ./internal/factory/promote/...`
Expected: PASS.

- [ ] **Step 5: Commit.**

```bash
git add internal/factory/promote
git commit -m "feat(promote): recognise a verified promotion merge and lift its demotion"
```

---

### Task 9: run the recognizer and close a failed promotion's record

**Files:**
- Modify: `internal/app/factory.go`: inside the `if cfg.PolicyManagement.Manages()` block after `promotions` (Task 7), and after `var runnables []manager.Runnable` (line ~885). Add `elected` near `policyEditor`.
- Modify: `internal/app/factory_live_test.go` (append)
- Modify: `internal/humanapi/policy.go:303-329` (`closePromotions`)
- Modify: `internal/humanapi/policy_test.go:715-734` (`TestPromotionRecordsCloseFromFactoryState`)

**Interfaces:**
- Consumes: `promote.Recognizer`, `promote.PRForge` (Task 8), `promote.Status.Intent` (Task 6), `mgr.Elected()`.
- Produces: `func elected(ch <-chan struct{}) func() bool`.

- [ ] **Step 1: Write the failing `elected` test.** Append to `factory_live_test.go`:

```go
// The recognizer leads only once the manager says this replica was elected.
func TestElectedReadsTheManagersChannel(t *testing.T) {
	open := make(chan struct{})
	if elected(open)() {
		t.Fatal("elected before the channel closed")
	}
	close(open)
	if !elected(open)() {
		t.Fatal("not elected once the channel closed")
	}
}
```

- [ ] **Step 2: Run it and watch it fail.**

Run: `go test -race -count=1 -run TestElectedReadsTheManagersChannel ./internal/app/`
Expected: build FAIL: `undefined: elected`.

- [ ] **Step 3: Implement and wire it.** Add to `factory.go`, near `policyEditor`:

```go
// elected reports whether this replica leads, from the manager's Elected channel.
func elected(ch <-chan struct{}) func() bool {
	return func() bool {
		select {
		case <-ch:
			return true
		default:
			return false
		}
	}
}
```

Before the `if cfg.PolicyManagement.Manages() {` block that builds `ev`, declare `var recognizer *promote.Recognizer`. Right after the `promotions` variable (Task 7), add:

```go
		if policyWatch != nil {
			// RP1: the recognizer lifts a verified promotion's demotion; the watcher kicks it on
			// each demotion change, as it kicks the status writer.
			recognizer = &promote.Recognizer{Cfg: live, Intents: statusWriter, Watch: policyWatch, Reports: ev, Metrics: m, Log: log,
				Now: time.Now, Leader: elected(mgr.Elected()), Forge: func(repo string) (promote.PRForge, bool) {
					c, ok := conns.get(repo)
					if !ok || c.gh == nil {
						return nil, false
					}
					return c.gh, true
				}}
			policyWatch.OnDemotionChange = func() { statusWriter.Kick(); recognizer.Kick() }
		}
```

After `var runnables []manager.Runnable`, add:

```go
	if recognizer != nil {
		runnables = append(runnables, recognizer)
	}
```

- [ ] **Step 4: Write the failing broker test.** At the end of `TestPromotionRecordsCloseFromFactoryState`, before its closing brace, add:

```go
	// RP8: a changed, class_changed or vetoed promotion merged promotes nothing: its record
	// closes abandoned, so the next request can open; one still open stays.
	m.promotions["rrrrrrrr"] = store.Promotion{ID: "rrrrrrrr", Repository: policyRepo, Class: "docs-links", State: store.PromotionPROpened, PullRequest: 93}
	f.status = promotepkg.Status{PullRequestState: "OPEN", ServedMode: "shadow", Intent: "changed"}
	if code, body := getPolicy(t, e, "/api/policy/repositories/Smana/maku", header("anyone")); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	if got := m.promotions["rrrrrrrr"]; got.State != store.PromotionPROpened {
		t.Fatalf("an open changed promotion closed: %+v", got)
	}
	f.status = promotepkg.Status{PullRequestState: "MERGED", ServedMode: "shadow", Intent: "changed"}
	if code, body := getPolicy(t, e, "/api/policy/repositories/Smana/maku", header("anyone")); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	if got := m.promotions["rrrrrrrr"]; got.State != store.PromotionAbandoned {
		t.Fatalf("a merged changed promotion did not abandon: %+v", got)
	}
```

- [ ] **Step 5: Run it and watch it fail.**

Run: `go test -race -count=1 -run TestPromotionRecordsCloseFromFactoryState ./internal/humanapi/`
Expected: FAIL with `a merged changed promotion did not abandon`.

- [ ] **Step 6: Close it.** In `closePromotions`, extend the switch:

```go
		switch {
		case status.ServedMode == config.ModeLive:
			state = store.PromotionMerged
		case status.PullRequestState == "CLOSED":
			state = store.PromotionAbandoned
		case status.PullRequestState != "OPEN" && failedIntent(status.Intent):
			// RP8: a repository-held promotion that merged changed, or vetoed, promotes nothing.
			state = store.PromotionAbandoned
		}
```

Add below `closePromotions`:

```go
// failedIntent is a repository-held promotion's final state that leaves the policy in shadow
// (Repository.status.promotions[].state).
func failedIntent(state string) bool {
	return state == "changed" || state == "class_changed" || state == "vetoed"
}
```

- [ ] **Step 7: Run both packages, one after the other.**

Run: `go build ./... && go test -race -count=1 ./internal/humanapi/... && go test -race -count=1 -run 'TestElected|TestRepoConns' ./internal/app/`
Expected: PASS.

- [ ] **Step 8: Commit.**

```bash
git add internal/app internal/humanapi
git commit -m "feat(factory): run the promotion recognizer and close failed promotion records"
```

---

### Task 10: `ProposeLift` and the report's lift proposal

**Files:**
- Modify: `internal/factory/evidence/promote.go` (add `ProposeLift`, `ErrNotLive`, `ErrLiftUnsafe`)
- Modify: `internal/factory/evidence/promote_test.go` (append `TestProposeLift`)
- Modify: `internal/factory/evidence/service.go:57-64` (the `Proposal` comment) and `:657-670` (the `build` switch)
- Modify: `internal/factory/evidence/service_test.go:152-153`, `:205-240`; append a test

**Interfaces:**
- Consumes: `mergepolicy.Parse`, `mergepolicy.ModeLive`, `binding`, `child`, `modeOf`.
- Produces:
  - `func ProposeLift(file []byte, class, demotedHash string) (out []byte, line int, err error)`
  - `var ErrNotLive`, `var ErrLiftUnsafe`
  - The report gives a demoted class a lift `Proposal`, or `Unproposed: "lift_refused"`.
  - A repository-held proposal carries no `EditURL`.

- [ ] **Step 1: Write the failing `ProposeLift` test.** Append to `promote_test.go`:

```go
// RP7: a lift changes only the trailing comment of the class's mode: live line, to the maku
// annotation; anything that would change more is refused.
func TestProposeLift(t *testing.T) {
	hash := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	mark := "  # maku: live over relaxation 0123456789ab"
	live := strings.Replace(policyFile, "mode: shadow   # promoted", "mode: live   # promoted", 1)
	liveRevert := strings.Replace(policyFile, "name: revert\n    mode: shadow", "name: revert\n    mode: live", 1)
	liveBound := strings.Replace(boundFile, "{name: docs-links, mode: shadow", "{name: docs-links, mode: live", 1)
	unsafe := "factory: aws-0\nmergePolicies:\n  - {name: docs-links, mode: live, requiredLabel: \"a #b\"}\n"
	for name, tc := range map[string]struct {
		file, class string
		want        string
		line        int
		err         error
	}{
		"replaces the mode line's comment": {file: live, class: "docs-links", line: 6,
			want: strings.Replace(live, "    mode: live   # promoted after the drill\n", "    mode: live"+mark+"\n", 1)},
		"adds the comment to a bare mode line": {file: liveRevert, class: "revert", line: 8,
			want: strings.Replace(liveRevert, "name: revert\n    mode: live\n", "name: revert\n    mode: live"+mark+"\n", 1)},
		"ends a flow binding's line": {file: liveBound, class: "docs-links", line: 4,
			want: strings.Replace(liveBound, "documentation links 🔗']}\n", "documentation links 🔗']}"+mark+"\n", 1)},
		"refuses a shadow class":  {file: policyFile, class: "docs-links", err: ErrNotLive},
		"refuses an unknown class": {file: live, class: "nope", err: ErrNoClass},
		"refuses a cut that would change a binding": {file: unsafe, class: "docs-links", err: ErrLiftUnsafe},
	} {
		t.Run(name, func(t *testing.T) {
			got, line, err := ProposeLift([]byte(tc.file), tc.class, hash)
			if tc.err != nil {
				if !errors.Is(err, tc.err) {
					t.Fatalf("err %v, want %v", err, tc.err)
				}
				return
			}
			if err != nil || string(got) != tc.want || line != tc.line {
				t.Fatalf("line %d err %v:\n%s", line, err, got)
			}
			if _, _, again := ProposeLift(got, tc.class, hash); !errors.Is(again, ErrLiftUnsafe) {
				t.Fatalf("an annotated line was proposed again: %v", again)
			}
		})
	}
}
```

- [ ] **Step 2: Run it and watch it fail.**

Run: `go test -race -count=1 -run TestProposeLift ./internal/factory/evidence/`
Expected: build FAIL: `undefined: ProposeLift`.

- [ ] **Step 3: Implement it.** In `evidence/promote.go`, add `"reflect"` to the imports and extend the error block:

```go
	ErrNotLive    = errors.New("the class is not live in the file")
	ErrLiftUnsafe = errors.New("the annotation would change more than the mode line's comment, or nothing")
```

Then add:

```go
// liftMark begins the comment a lift leaves on the class's mode line (RP7): a human-readable trace
// of the relaxation served live, never read as proof.
const liftMark = "  # maku: live over relaxation "

// ProposeLift is file with the trailing comment of class's `mode: live` line replaced by the maku
// annotation naming demotedHash's first twelve characters, and nothing else (RP7): a lift's
// one-line change. The result must parse to the very bindings file does, and differ from it, or it
// is refused with ErrLiftUnsafe. line is the 1-based line it changes.
func ProposeLift(file []byte, class, demotedHash string) (out []byte, line int, err error) {
	f, err := mergepolicy.Parse(file)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %w", ErrInvalidPolicy, err)
	}
	if mode, ok := modeOf(f, class); !ok {
		return nil, 0, ErrNoClass
	} else if mode != string(mergepolicy.ModeLive) {
		return nil, 0, ErrNotLive
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(file, &doc); err != nil || len(doc.Content) != 1 {
		return nil, 0, ErrInvalidPolicy
	}
	mode := child(binding(child(doc.Content[0], "mergePolicies"), class), "mode")
	if mode == nil || mode.Kind != yaml.ScalarNode {
		return nil, 0, ErrNoClass
	}
	lines := bytes.SplitAfter(file, []byte("\n"))
	l := lines[mode.Line-1]
	text := bytes.TrimRight(l, "\r\n")
	eol := l[len(text):]
	end := mode.Column - 1 + len("live")
	if mode.Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle) != 0 {
		end += 2 // the scalar's column is its opening quote's
	}
	if end > len(text) {
		return nil, 0, ErrLiftUnsafe
	}
	code := text
	if i := bytes.Index(text[end:], []byte(" #")); i >= 0 {
		code = text[:end+i]
	}
	mark := demotedHash
	if len(mark) > 12 {
		mark = mark[:12]
	}
	lines[mode.Line-1] = slices.Concat(bytes.TrimRight(code, " \t"), []byte(liftMark+mark), eol)
	out = bytes.Join(lines, nil)
	if bytes.Equal(out, file) {
		return nil, 0, ErrLiftUnsafe // already annotated: nothing to merge
	}
	if g, err := mergepolicy.Parse(out); err != nil || !reflect.DeepEqual(*f, *g) {
		return nil, 0, ErrLiftUnsafe
	}
	return out, mode.Line, nil
}
```

- [ ] **Step 4: Run it.**

Run: `go test -race -count=1 -run 'TestProposeLift|TestPropose' ./internal/factory/evidence/`
Expected: PASS.

- [ ] **Step 5: Write the failing report tests.** In `service_test.go`:

(a) In `TestServiceReportsAndProposes`, replace `c.Proposal.EditURL != "https://github.com/Smana/cloud-native-ref/edit/main/.github/agent-factory.yaml"` with `c.Proposal.EditURL != ""`. Under repository authority, editing the file by hand demotes the policy.

(b) Rewrite `TestACutOverClassReadsAsServedWhileDemoted`. Its comment becomes:

```go
// D10, RP7: a cut-over repository's class reads as it is served. A live binding a relaxing edit
// demoted reads shadow, reason relaxed, and offers a lift: maku's pull request annotates its mode
// line. Its sentence is the shadow one.
```

Replace its assertion line with:

```go
	if c.Source != "repository" || c.Mode != "shadow" || c.Reason != "relaxed" || c.Unproposed != "" || c.Proposal == nil ||
		c.Proposal.Line != 4 || c.Proposal.EditURL != "" ||
		!strings.Contains(c.Proposal.File, "{name: docs-links, mode: live, holdoutChecks: ['Check the documentation links 🔗']}  # maku: live over relaxation abc\n") {
		t.Fatalf("%+v %+v", c, c.Proposal)
	}
```

(c) Append:

```go
// RP7: a demoted class whose line cannot be annotated, here a file read before the relaxation
// landed, is not proposed: lift_refused, and the card says to tighten it by hand.
func TestADemotedClassWhoseLineCannotBeAnnotatedIsNotProposed(t *testing.T) {
	s := cutOver(&fakeSource{file: boundFile, found: true}, time.Now) // docs-links reads shadow here
	s.Cfg.Current().SetClassSource(func(string) (map[string]config.Class, bool) {
		return map[string]config.Class{"docs-links": {Shadow: true}, "revert": {Shadow: true}}, true
	})
	s.Demoted = func(string) map[string]mergepolicy.Demotion {
		return map[string]mergepolicy.Demotion{"docs-links": {Hash: "abc"}}
	}
	r, err := s.Report(t.Context(), "Smana/cloud-native-ref")
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(r.Classes, func(c ClassReport) bool { return c.Class == "docs-links" })
	if i < 0 || r.Classes[i].Proposal != nil || r.Classes[i].Unproposed != "lift_refused" {
		t.Fatalf("%+v", r.Classes)
	}
}
```

- [ ] **Step 6: Run them and watch them fail.**

Run: `go test -race -count=1 -run 'TestServiceReportsAndProposes|TestACutOverClassReadsAsServedWhileDemoted|TestADemotedClassWhoseLineCannotBeAnnotatedIsNotProposed' ./internal/factory/evidence/`
Expected: FAIL. The `EditURL` is still set, and the demoted class still reads `Unproposed: relaxed`.

- [ ] **Step 7: Change the report.** In `service.go`, replace the `Proposal` comment (lines 57-58) with:

```go
// Proposal is the promotion's one-line change: the file as it would be and the line it changes.
// Under central authority the factory opens it on the GitOps repository, or answers the command to
// open it; under repository authority it opens it on the repository itself and recognises its
// merge (RP1). EditURL is empty for a repository-held class: editing the file by hand demotes it.
```

In `build`, replace the `case relaxed:` arm and the `default:` arm:

```go
		case relaxed:
			// RP7: a meant relaxation is served live by maku's one-line pull request annotating the
			// mode line; a line it cannot annotate safely is tightened by hand instead.
			out, line, err := ProposeLift(h.body, c.name, demoted[c.name].Hash)
			if err != nil {
				cr.Unproposed = "lift_refused"
				break
			}
			cr.Proposal = &Proposal{Path: PolicyPath, Line: line, File: string(out)}
		case c.mode != string(mergepolicy.ModeShadow) || c.written != string(mergepolicy.ModeShadow):
			cr.Unproposed = "not_shadow"
		default:
			out, line, err := Propose(h.body, c.name)
			if err != nil {
				return Report{}, fmt.Errorf("evidence: propose %s: %w", c.name, err)
			}
			cr.Proposal = &Proposal{Path: PolicyPath, Line: line, File: string(out)}
```

`EditURL` (the function) stays: `policyview/preview.go:91` still uses it for a previewed edit.

- [ ] **Step 8: Run the package.**

Run: `go test -race -count=1 ./internal/factory/evidence/...`
Expected: PASS.

- [ ] **Step 9: Commit.**

```bash
git add internal/factory/evidence
git commit -m "feat(evidence): propose a lift for a demoted repository-held policy"
```

---

### Task 11: `Open` lifts a demoted class

**Files:**
- Modify: `internal/factory/promote/promote.go` (`openInRepository`, `resume`, `heldPR`, `bodyFor`)
- Modify: `internal/factory/promote/held_test.go`, `recognize_test.go` (append)

**Interfaces:**
- Consumes: `evidence.ProposeLift`, `evidence.ErrNotLive`, `evidence.ErrLiftUnsafe` (Task 10); `PolicyWatch.Demotions` (Task 6).
- Produces: `heldPR{head, kind string; why []string}`. `Result.Kind` and the intent's `Kind` read `lift`.

- [ ] **Step 1: Write the failing tests.** Append to `held_test.go`:

```go
// RP7: a demoted class's promotion annotates only its mode line, names the relaxation it serves
// live, and its want is the served class: a comment changes nothing the gate reads.
func TestOpenLiftsADemotedClass(t *testing.T) {
	r := newHeldRig(t, liveFile, looserFile) // the meant relaxation, demoted on read
	d, ok := r.watch.Demotions(heldRepo)["docs-links"]
	if !ok {
		t.Fatal("not demoted")
	}
	r.git.file = looserFile
	r.report.Classes[0].Reason = "relaxed"
	got, err := r.s.OpenFor(t.Context(), Request{Repository: heldRepo, Class: "docs-links", RequestedBy: "human:291"})
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(looserFile, "    mode: live\n", "    mode: live  # maku: live over relaxation "+d.Hash[:12]+"\n", 1)
	if string(r.git.committed) != want || got.Kind != factoryv1.PromotionKindLift {
		t.Fatalf("%+v\n%s", got, r.git.committed)
	}
	in, _ := r.intent()
	digest, _ := r.watch.DigestOf(heldRepo, []byte(looserFile), "docs-links")
	if in.Kind != factoryv1.PromotionKindLift || in.Want != digest {
		t.Fatalf("%+v", in)
	}
	for _, w := range []string{strings.Join(d.Why, "; "), "Merge this pull request unchanged", "line 4"} {
		if !strings.Contains(r.git.body, w) {
			t.Errorf("body lacks %q:\n%s", w, r.git.body)
		}
	}
}
```

Append to `recognize_test.go`:

```go
// A lift of a demoted class lifts it once its merged annotation is verified: the annotated file
// reads unchanged, so only the recognizer serves it live.
func TestRecognizeALift(t *testing.T) {
	r := newHeldRig(t, liveFile, looserFile)
	d := r.watch.Demotions(heldRepo)["docs-links"]
	lifted, _, err := evidence.ProposeLift([]byte(looserFile), "docs-links", d.Hash)
	if err != nil {
		t.Fatal(err)
	}
	in := r.intend(t)
	in.Kind = factoryv1.PromotionKindLift
	if in.Want, err = r.watch.DigestOf(heldRepo, lifted, "docs-links"); err != nil {
		t.Fatal(err)
	}
	r.intents.by[strings.ToLower(heldRepo)] = []factoryv1.PromotionIntent{in}
	r.watch.Observe(t.Context(), heldRepo, lifted)
	if _, ok := r.watch.Demotions(heldRepo)["docs-links"]; !ok {
		t.Fatal("the annotation alone lifted the demotion")
	}
	if err := r.recognizer(&fakePRForge{pr: mergedPR()}).RecognizeOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.intent(); got.State != factoryv1.PromotionRecognized || len(r.watch.Demotions(heldRepo)) != 0 {
		t.Fatalf("%+v %v", got, r.watch.Demotions(heldRepo))
	}
}
```

- [ ] **Step 2: Run them and watch them fail.**

Run: `go test -race -count=1 -run 'TestOpenLiftsADemotedClass|TestRecognizeALift' ./internal/factory/promote/`
Expected: `TestOpenLiftsADemotedClass` FAILs with `ErrNotPromotable`. `TestRecognizeALift` already passes, because recognition does not depend on the kind. Keep it as the lift's end-to-end guard.

- [ ] **Step 3: Choose the kind.** In `openInRepository`, replace

```go
	if c.Reason == "relaxed" || c.Mode != config.ModeShadow {
		return Result{}, ErrNotPromotable
	}
	kind := factoryv1.PromotionKindRaise
```

with

```go
	kind := factoryv1.PromotionKindRaise
	switch {
	case c.Reason == "relaxed":
		kind = factoryv1.PromotionKindLift // RP7: served live as written, after a verified merge
	case c.Mode != config.ModeShadow:
		return Result{}, ErrNotPromotable
	}
```

- [ ] **Step 4: Propose by kind.** Replace

```go
	out, line, err := evidence.Propose([]byte(raw), req.Class)
	if errors.Is(err, evidence.ErrNotShadow) || errors.Is(err, evidence.ErrNoClass) {
		return Result{}, ErrNotPromotable
	} else if err != nil {
		return Result{}, fmt.Errorf("propose %s: %w", req.Class, err)
	}
```

with

```go
	held, err := s.heldFor(rc.Name, req.Class, kind)
	if err != nil {
		return Result{}, err
	}
	var out []byte
	var line int
	if kind == factoryv1.PromotionKindLift {
		out, line, err = evidence.ProposeLift([]byte(raw), req.Class, held.hash)
	} else {
		out, line, err = evidence.Propose([]byte(raw), req.Class)
	}
	switch {
	case errors.Is(err, evidence.ErrNotShadow), errors.Is(err, evidence.ErrNotLive), errors.Is(err, evidence.ErrNoClass), errors.Is(err, evidence.ErrLiftUnsafe):
		return Result{}, ErrNotPromotable
	case err != nil:
		return Result{}, fmt.Errorf("propose %s: %w", req.Class, err)
	}
```

Pass `held` as the last argument of `openPR`, after setting `held.head = head` once the commit is made.

- [ ] **Step 5: Extend `heldPR`, add `heldFor` and fix `resume`.** Replace the `heldPR` type with:

```go
// heldPR is what a repository-held promotion's body adds (RP7, RP12): the commit maku recognises
// and, for a lift, the demoted file's hash and the relaxation it serves live.
type heldPR struct {
	head string
	kind string
	hash string
	why  []string
}

// heldFor is a promotion's kind facts: a lift names its demotion, which must still hold on this
// replica's watcher, else the report and the watcher disagree for one read (policy_moving).
func (s *Service) heldFor(repository, class, kind string) (*heldPR, error) {
	h := &heldPR{kind: kind}
	if kind != factoryv1.PromotionKindLift {
		return h, nil
	}
	if s.Watch == nil {
		return nil, ErrPolicyMoving
	}
	d, ok := s.Watch.Demotions(repository)[class]
	if !ok {
		return nil, ErrPolicyMoving
	}
	h.hash, h.why = d.Hash, d.Why
	return h, nil
}
```

In `resume`, replace `&heldPR{head: in.Head}` with:

```go
	held, err := s.heldFor(rc.Name, in.Class, in.Kind)
	if err != nil {
		held = &heldPR{kind: in.Kind}
	}
	held.head = in.Head
```

Declare it before the `if in.PullRequest == 0` branch, and pass `held` to `openPR`.

- [ ] **Step 6: Make the body say what a lift changes.** In `bodyFor`, replace the line

```go
	fmt.Fprintf(&body, "\nOnly `%s` line %d changes, from `mode: shadow` to `mode: live`.\n", p.Path, p.Line)
```

with

```go
	if held != nil && held.kind == factoryv1.PromotionKindLift {
		fmt.Fprintf(&body, "\nOnly the comment of `%s` line %d changes: the policy stays `mode: live` and is served live over the relaxation it was demoted for (%s).\n",
			p.Path, p.Line, strings.Join(held.why, "; "))
	} else {
		fmt.Fprintf(&body, "\nOnly `%s` line %d changes, from `mode: shadow` to `mode: live`.\n", p.Path, p.Line)
	}
```

- [ ] **Step 7: Run the package.**

Run: `go test -race -count=1 ./internal/factory/promote/...`
Expected: PASS.

- [ ] **Step 8: Commit.**

```bash
git add internal/factory/promote
git commit -m "feat(promote): lift a demoted repository-held policy through its own pull request"
```

---

### Task 12: the Policies card

**Files:**
- Modify: `web/src/settings.ts:58-61` (`RepositoryStatus`; add `PromotionIntent`)
- Modify: `web/src/class-card.ts`: `unproposedWords` at line 30, the demoted paragraph at line 215, promote-where at lines 258-261, eligibility at line 263, the open check at line 271, and a new `intentLine`
- Modify: `web/src/settings-api.ts:20-32` (`reasons`)
- Modify: `web/test/class-card.test.ts:211-224`; append tests
- Modify: `web/test/bindings.test.ts:46`
- Rebuild: `internal/humanapi/ui/dist/`

**Interfaces:**
- Consumes: `report.repositoryStatus.status.promotions` (Task 1, served by the cached `RepositoryStatus` view), `report.repositoryStatus.status.classes[].message` (the demotion's why), and the lift `proposal` (Task 10).
- Produces: `export function intentLine(i: PromotionIntent | undefined, c: ClassReport, repository: string): HTMLElement | undefined`.

- [ ] **Step 1: Write the failing tests.** In `web/test/class-card.test.ts`, replace the test `"says a demoted class runs in shadow because an edit relaxed it, and how to lift it, with no promotion"` with:

```ts
  it("says a demoted class runs in shadow because an edit relaxed it, and offers its promotion when eligible", () => {
    const p = page();
    p.report.repositoryObject = "r";
    p.report.repositoryStatus = { namespace: "agent-system", generation: 3, status: { authority: "repository",
      classes: [{ name: "docs", mode: "live", accepted: true, reason: "relaxed", message: "maxModifiedLines raised or removed" }] } };
    p.report.policy = { factory: "aws-0", mergePolicies: [{ name: "docs", mode: "live" }] };
    p.report.classes[0] = { class: "docs", source: "repository", mode: "shadow", reason: "relaxed", evidence: ev({ eligible: true, blockers: [] }),
      meaning: docsMeaning, proposal: { path: ".github/agent-factory.yaml", line: 4, file: "", editURL: "" } };
    const c = classCard(p.report.classes[0], ctx(p));
    expect(c.querySelector(".mode-badge")?.textContent).toBe("Shadow");
    expect(c.querySelector(".class-demoted")?.textContent).toBe(
      "Demoted: a merged edit relaxed this live policy (maxModifiedLines raised or removed). Promote to serve it live as written, or tighten it in the file.");
    expect(c.querySelector(".promote-where")).toBeNull();
    expect(c.querySelector(".evidence-eligibility")?.textContent).toContain("Eligible to promote");
    const b = c.querySelector<HTMLButtonElement>("button.primary");
    expect(b?.textContent).toBe("Promote to live");
    expect(b?.disabled).toBe(false);
  });
  it("says a repository-held promotion opens a pull request, never to set mode: live by hand", () => {
    const p = page();
    p.report.repositoryObject = "r";
    p.report.repositoryStatus = { namespace: "agent-system", generation: 3, status: { authority: "repository" } };
    const c = classCard(p.report.classes[0], ctx(p));
    expect(c.querySelector(".promote-where")?.textContent).toBe(
      "Promotion opens a one-line pull request on this repository; merge it to take the policy live. Editing mode by hand runs it in shadow.");
    expect(c.textContent).not.toContain("set mode: live");
  });
  it.each<[string, string | undefined, string]>([
    ["open", undefined, "Pull request #93 open: merge it unchanged."],
    ["changed", undefined, "#93 changed after maku opened it: merging it will not promote. Close it and promote again."],
    ["class_changed", undefined, "#93 merged, but the policy changed on the default branch since: it runs in shadow. Promote again."],
    ["vetoed", "merged_by_other", "#93 was merged by someone who is not a maintainer here: the policy runs in shadow."],
    ["vetoed", "no_drill", "#93 merged but did not promote. No rollback drill on this repository yet."],
    ["recognized", undefined, "Live since #93."],
  ])("says the factory's promotion pull request in state %s (%s)", (state, reason, words) => {
    const p = page();
    p.report.repositoryObject = "r";
    p.report.repositoryStatus = { namespace: "agent-system", generation: 3, status: { authority: "repository", promotions: [
      { class: "docs", kind: "raise", pullRequest: 93, branch: "factory/promote-docs-ba5e000", head: "c".repeat(40), want: "d".repeat(64),
        openedBy: "merger[bot]", openedAt: "2026-12-19T12:00:00Z", state, ...(reason ? { reason } : {}) }] } };
    const line = classCard(p.report.classes[0], ctx(p)).querySelector(".promotion-intent");
    expect(line?.textContent).toBe(words);
    expect(line?.querySelector("a")?.getAttribute("href")).toBe("https://github.com/o/r/pull/93");
  });
  it("offers no second promotion while the factory's pull request is open", () => {
    const p = page();
    p.report.repositoryObject = "r";
    p.report.classes[0] = { ...p.report.classes[0], evidence: ev({ eligible: true, blockers: [], clean: 20 }),
      proposal: { path: ".github/agent-factory.yaml", line: 4, file: "", editURL: "" } };
    p.report.repositoryStatus = { namespace: "agent-system", generation: 3, status: { authority: "repository", promotions: [
      { class: "docs", kind: "raise", pullRequest: 93, branch: "b", head: "c".repeat(40), want: "d".repeat(64), openedBy: "m[bot]",
        openedAt: "2026-12-19T12:00:00Z", state: "open" }] } };
    expect(classCard(p.report.classes[0], ctx(p)).querySelector("button.primary")).toBeNull();
  });
```

In `web/test/bindings.test.ts`, replace line 46's expectation:

```ts
    expect(card(app2, "docs-links").textContent).toContain("Promotion opens a one-line pull request on this repository; merge it to take the policy live. Editing mode by hand runs it in shadow.");
```

- [ ] **Step 2: Run them and watch them fail.**

Run: `cd web && npm ci && npx vitest run test/class-card.test.ts test/bindings.test.ts`
Expected: FAIL. The old demoted words are still there, there is no `.promotion-intent`, and the type errors appear in `promotions`.

- [ ] **Step 3: Types.** In `web/src/settings.ts`, add before `RepositoryStatus`:

```ts
// A promotion pull request the factory opened on the repository's own file (RP11): its state is the factory's.
export interface PromotionIntent {
  class: string; kind: string; pullRequest?: number; branch: string; head: string; want: string;
  openedBy: string; requestedBy?: string; threshold?: number; openedAt: string; state: string; reason?: string; liftedHash?: string;
}
```

Add `promotions?: PromotionIntent[]` to `RepositoryStatus.status`:

```ts
  status: { observedGeneration?: number; authority?: string; conditions?: Condition[]; classes?: BindingStatus[];
    merge?: Record<string, unknown>; mergeDefaulted?: string[]; promotions?: PromotionIntent[] };
```

- [ ] **Step 4: The card.** In `web/src/class-card.ts`:

1. Change the imports:

```ts
import { blockerLine, blockerLines, blockerList } from "./promote-blockers";
import type { Binding, Catalogue, CatalogueClass, CatalogueProfile, ClassReport, Evidence, Promotion, PromotionIntent, Proposal, RepositoryPage } from "./settings";
```

2. Change `unproposedWords`. The `relaxed` entry goes (RP7):

```ts
const unproposedWords: Record<string, string> = {
  not_shadow: "the class is not in shadow",
  not_in_repository_policy: "the class is not declared in the repository's policy file",
  lift_refused: "maku cannot annotate this policy's mode line safely; tighten the policy in the file instead",
};
```

3. Replace the demoted block:

```ts
  // D10, RP7: the file says live and the factory serves shadow until maku's promotion merges, or an edit tightens it.
  if (c.reason === "relaxed") {
    const why = r.repositoryStatus?.status.classes?.find((x) => x.name === c.class)?.message;
    card.append(el("p", `Demoted: a merged edit relaxed this live policy${why ? ` (${why})` : ""}. Promote to serve it live as written, or tighten it in the file.`, "class-demoted"));
  }
```

4. Replace the promote-where block and the eligibility guard:

```ts
    if (r.repositoryObject && c.reason !== "relaxed") {
      card.append(el("p", policyState(r) === "repository"
        ? "Promotion opens a one-line pull request on this repository; merge it to take the policy live. Editing mode by hand runs it in shadow."
        : `To promote, set mode: live on the binding in ${r.repositoryManifestPath ?? "the Repository manifest"} and merge the change.`, "promote-where"));
    }
    card.append(el("p", eligible
      ? (e.eligible ? "Eligible to promote: enough agreed decisions, no wrong call, rollback drill done." : `Eligible to promote under exception ${exc!.id} (${exc!.minimum} agreed decisions required).`)
      : (e.blockers ?? []).length ? "Blocks promotion:" : "Blocks promotion: no reason given.", "evidence-eligibility"));
    // W6: one line per blocker, each with its next step.
    if (!eligible && (e.blockers ?? []).length) card.append(blockerList(blockerLines(e)));
```

5. Replace the open check:

```ts
    // The broker refuses a second request while one is open (promotion_open), and so does the
    // factory while its pull request is (RP13): offer neither then.
    const intent = r.repositoryStatus?.status.promotions?.find((x) => x.class === c.class);
    const open = intent?.state === "open" || ctx.page.promotions.some((p) => p.class === c.class && (p.state === "requested" || p.state === "pr_opened"));
```

6. After `card.append(act);`, add:

```ts
  const il = intentLine(r.repositoryStatus?.status.promotions?.find((x) => x.class === c.class), c, r.repository);
  if (il) card.append(il);
```

7. Add the function after `classCard`:

```ts
// intentLine is the factory's promotion pull request for the class, in words (RP8): its state is
// the factory's own, read from the Repository's status.
export function intentLine(i: PromotionIntent | undefined, c: ClassReport, repository: string): HTMLElement | undefined {
  if (!i?.pullRequest) return undefined;
  const n = `#${i.pullRequest}`;
  let words: string;
  switch (i.state) {
    case "open": words = `Pull request ${n} open: merge it unchanged.`; break;
    case "changed": words = `${n} changed after maku opened it: merging it will not promote. Close it and promote again.`; break;
    case "class_changed": words = `${n} merged, but the policy changed on the default branch since: it runs in shadow. Promote again.`; break;
    case "vetoed":
      words = i.reason === "merged_by_other"
        ? `${n} was merged by someone who is not a maintainer here: the policy runs in shadow.`
        : `${n} merged but did not promote. ${blockerLine(i.reason ?? "", c.evidence ?? { clean: 0, minimum: 0, bad: 1 }).says}`;
      break;
    case "recognized": words = `Live since ${n}.`; break;
    default: return undefined;
  }
  const p = el("p", undefined, "promotion-intent");
  p.dataset.state = i.state;
  const a = el("a", words);
  a.href = `https://github.com/${repository}/pull/${i.pullRequest}`;
  p.append(a);
  return p;
}
```

- [ ] **Step 5: Refusal words.** In `web/src/settings-api.ts` `reasons`, change `not_promotable` and add the new codes:

```ts
  not_promotable: "The class is neither a shadow class nor a demoted one of the repository's own policy file.",
  policy_moving: "The factory has not read the latest policy file yet. Try again after its next read, within five minutes.",
  no_write_connection: "The factory has no connection that can write to this repository, so it cannot open the promotion pull request.",
  promotion_branch_exists: "A promotion branch for this policy is left on the repository. Delete it, then promote again.",
  no_repository_object: "This repository has no Repository object to record the promotion on.",
  promotion_unavailable: "The factory could not open the promotion. Retry.",
```

- [ ] **Step 6: Run the UI suite, typecheck and rebuild.**

Run: `cd web && npm run typecheck && npm test && npm run build && cd .. && git status --short internal/humanapi/ui/dist`
Expected: typecheck clean, vitest PASS, and the bundle files modified.

- [ ] **Step 7: Commit.**

```bash
git add web internal/humanapi/ui/dist
git commit -m "feat(web): say how a repository-held policy is promoted, and its pull request's state"
```

---

### Task 13: `maku policy promote` and `maku policy explain`

**Files:**
- Modify: `internal/maku/policy.go:72-79` (`PolicyPromote`), `:126` (`policyDo`), and the imports (drop `promote`)
- Modify: `internal/app/maku_policy_online.go:102-118` (promote), `:300-347` (`demotedWords`, `explainPolicy`)
- Modify: `internal/app/maku_policy_online_test.go`: the fake at line 40, the fixture at lines 187-196, `TestPolicyBacktestPromoteAndDrill`, `TestPolicyCLISaysAPolicyIsDemoted`; append a test

**Interfaces:**
- Consumes: the broker's 201 reply `{promotion, proposal, command, kind, head}` (Task 7); `Report.RepositoryStatus.Status.{Classes, Promotions}` (Task 1); `makucli.Refusal.Refused`.
- Produces:
  - `makucli.PromotionReply{Promotion PromotionRecord; Proposal evidence.Proposal; Command, Kind, Head string}`
  - `makucli.PromotionRecord{ID, State string; PullRequest int; PullRequestURL, Branch string}`
  - In `internal/app`: `demotedLine(why string) string`, `heldWords`, `intentWords(rep, class) string`, `promoteRefusal(err) error`

- [ ] **Step 1: Write the failing tests.** In `maku_policy_online_test.go`:

(a) Replace the `/api/policy/promotions` case of the fake with the broker's real shape and status:

```go
		case "/api/policy/promotions":
			var in struct {
				Class string `json:"class"`
			}
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in.Class == "moving" {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"error":"policy_moving"}`))
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"promotion":{"id":"p1","state":"pr_opened","pullRequest":91,"pullRequestURL":"https://github.com/Smana/a/pull/91","branch":"factory/promote-docs-ba5e000"},"proposal":{"path":".github/agent-factory.yaml","line":6,"file":"factory: aws-0\n"},"kind":"raise","head":"c0ffee0000000000000000000000000000000000"}`))
```

(b) In `TestPolicyBacktestPromoteAndDrill`, after the promote assertion, add:

```go
	out.Reset()
	if err := m.run(t.Context(), []string{"policy", "promote", "docs", "--repository", "Smana/a", "--output", "json"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"kind": "raise"`) || !strings.Contains(out.String(), `"head": "c0ffee0000000000000000000000000000000000"`) {
		t.Fatalf("promotion JSON: %s", out.String())
	}
	if err := m.run(t.Context(), []string{"policy", "promote", "moving", "--repository", "Smana/a"}); err == nil ||
		!strings.Contains(err.Error(), "has not read the latest .github/agent-factory.yaml") {
		t.Fatalf("refusal: %v", err)
	}
```

If `writePolicyJSON` writes compact JSON, assert `"kind":"raise"` instead. Check `writePolicyJSON` in `maku_policy_online.go` and match its indentation.

(c) In `policyReportJSON`, set `Source: "repository"` on `alert-rules` and on `readme`. Add before `json.Marshal`:

```go
	rep.RepositoryStatus = &evidence.RepositoryStatusView{Namespace: "agent-system", Generation: 3, Status: factoryv1.RepositoryStatus{Authority: "repository",
		Classes:    []factoryv1.BindingStatus{{Name: "readme", Mode: "live", ServedMode: "shadow", Reason: "relaxed", Message: "maxModifiedLines raised or removed"}},
		Promotions: []factoryv1.PromotionIntent{{Class: "alert-rules", Kind: "raise", PullRequest: 91, State: "open"}}}}
```

Add the import `factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"`.

(d) Replace the body of `TestPolicyCLISaysAPolicyIsDemoted` after `out.Reset()` and update its comment:

```go
// D10, RP7: a demoted policy reads as served, shadow, says why, offers its promotion and what
// blocks it.
```

```go
	if err := m.run(t.Context(), []string{"policy", "explain", "Smana/a", "readme"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Demoted: a merged edit relaxed this live policy (maxModifiedLines raised or removed). Promote to serve it live as written, or tighten it in the file.",
		"Promote: maku policy promote readme --repository Smana/a",
		"Blocks promotion: No rollback drill on this repository yet.",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in\n%s", want, out.String())
		}
	}
```

(e) Append:

```go
// RP12: a repository-held policy's explain says what promotion opens, how to ask for it, and the
// factory's pull request in words; never to set mode: live by hand.
func TestPolicyExplainOfARepositoryHeldPolicy(t *testing.T) {
	m, out, _ := policyOnlineApp(t)
	if err := m.run(t.Context(), []string{"policy", "explain", "Smana/a", "alert-rules"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Promotion opens a one-line pull request on this repository; merge it to take the policy live. Editing mode by hand runs it in shadow.",
		"Promote: maku policy promote alert-rules --repository Smana/a",
		"Pull request #91 open: merge it unchanged. https://github.com/Smana/a/pull/91",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "set mode: live") {
		t.Errorf("tells to edit the mode by hand:\n%s", out.String())
	}
}
```

- [ ] **Step 2: Run them and watch them fail.**

Run: `go test -race -count=1 -run 'TestPolicyBacktestPromoteAndDrill|TestPolicyCLISaysAPolicyIsDemoted|TestPolicyExplainOfARepositoryHeldPolicy' ./internal/app/`
Expected: FAIL. `policyDo` refuses the 201, and the demoted words are the old ones.

- [ ] **Step 3: The client.** In `internal/maku/policy.go`, replace `PolicyPromote` and drop the `promote` import:

```go
// PromotionReply is the broker's answer to a promotion request: its record, the one-line change,
// the command when the factory opened nothing, and, for a repository-held policy, the kind of
// promotion (raise or lift) and the commit maku recognises.
type PromotionReply struct {
	Promotion PromotionRecord   `json:"promotion"`
	Proposal  evidence.Proposal `json:"proposal"`
	Command   string            `json:"command,omitempty"`
	Kind      string            `json:"kind,omitempty"`
	Head      string            `json:"head,omitempty"`
}

// PromotionRecord is the broker's record of a promotion request, as the reply carries it.
type PromotionRecord struct {
	ID             string `json:"id"`
	State          string `json:"state"`
	PullRequest    int    `json:"pullRequest,omitempty"`
	PullRequestURL string `json:"pullRequestURL,omitempty"`
	Branch         string `json:"branch,omitempty"`
}

// PolicyPromote requests a policy's promotion through the broker, which answers 201 Created.
func (c Client) PolicyPromote(ctx context.Context, repository, class string) (PromotionReply, error) {
	var out PromotionReply
	body, err := json.Marshal(map[string]string{"repository": repository, "class": class})
	if err != nil {
		return out, err
	}
	return out, c.policyPost(ctx, "/api/policy/promotions", body, &out)
}
```

In `policyDo`, change `if resp.StatusCode != http.StatusOK {` to:

```go
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
```

- [ ] **Step 4: The promote verb.** In `maku_policy_online.go`, replace the `case "promote":` body after its argument check:

```go
		reply, err := client.PolicyPromote(ctx, *repository, pos[0])
		if err != nil {
			return promoteRefusal(err)
		}
		if *output == "json" {
			return writePolicyJSON(r.Out, reply)
		}
		if reply.Promotion.PullRequestURL != "" {
			_, err = fmt.Fprintln(r.Out, reply.Promotion.PullRequestURL)
		} else {
			_, err = fmt.Fprintln(r.Out, reply.Command)
		}
		return err
```

Add near `explainPolicy`:

```go
// promoteWords are the factory's promotion refusals in words (RP5, RP12, RP13).
var promoteWords = map[string]string{
	"policy_moving":           "the factory has not read the latest .github/agent-factory.yaml yet: try again after its next read, within five minutes",
	"no_write_connection":     "the factory has no connection that can write to the repository, so it cannot open the promotion pull request",
	"promotion_open":          "a promotion of this policy is already open: merge or close its pull request first",
	"promotion_branch_exists": "a promotion branch of this policy is left on the repository: delete it, then promote again",
}

// promoteRefusal is err in words when the broker refused with one of promoteWords' codes.
func promoteRefusal(err error) error {
	var ref *makucli.Refusal
	if errors.As(err, &ref) {
		if words, ok := promoteWords[ref.Refused]; ok {
			return fmt.Errorf("policy promote: %s", words)
		}
	}
	return err
}
```

- [ ] **Step 5: Explain.** Replace the `demotedWords` constant with:

```go
// demotedLine says why a policy its file writes live runs in shadow, and what serves it live
// (D10, RP7); the web class card says the same.
func demotedLine(why string) string {
	if why != "" {
		why = " (" + why + ")"
	}
	return "Demoted: a merged edit relaxed this live policy" + why + ". Promote to serve it live as written, or tighten it in the file."
}

// heldWords is the class card's promotion sentence for a policy the repository's own file holds.
const heldWords = "Promotion opens a one-line pull request on this repository; merge it to take the policy live. Editing mode by hand runs it in shadow."

// demotedWhy is the demotion's why, as Repository.status.classes[] carries it.
func demotedWhy(rep evidence.Report, class string) string {
	if rep.RepositoryStatus == nil {
		return ""
	}
	for _, b := range rep.RepositoryStatus.Status.Classes {
		if b.Name == class {
			return b.Message
		}
	}
	return ""
}

// intentWords is the factory's promotion pull request of class in words, as the class card says it.
func intentWords(rep evidence.Report, class string) string {
	if rep.RepositoryStatus == nil {
		return ""
	}
	for _, i := range rep.RepositoryStatus.Status.Promotions {
		if i.Class != class || i.PullRequest == 0 {
			continue
		}
		n := "#" + strconv.Itoa(i.PullRequest)
		url := "https://github.com/" + rep.Repository + "/pull/" + strconv.Itoa(i.PullRequest)
		switch i.State {
		case factoryv1.PromotionOpen:
			return "Pull request " + n + " open: merge it unchanged. " + url
		case factoryv1.PromotionChanged:
			return n + " changed after maku opened it: merging it will not promote. Close it and promote again. " + url
		case factoryv1.PromotionClassChanged:
			return n + " merged, but the policy changed on the default branch since: it runs in shadow. Promote again. " + url
		case factoryv1.PromotionVetoed:
			if i.Reason == "merged_by_other" {
				return n + " was merged by someone who is not a maintainer here: the policy runs in shadow. " + url
			}
			says, _ := meaning.Blocker(i.Reason, meaning.Counts{}, meaning.InForce)
			return n + " merged but did not promote. " + says + " " + url
		case factoryv1.PromotionRecognized:
			return "Live since " + n + ". " + url
		}
	}
	return ""
}
```

In `explainPolicy`, replace the block from `if c.Reason == "relaxed" {` through the end of the blockers loop with:

```go
	held := c.Source == "repository" // under classAuthority: repository every class is the file's
	switch {
	case c.Reason == "relaxed":
		lines = append(lines, demotedLine(demotedWhy(rep, c.Class)))
	case held && c.Mode == "shadow":
		lines = append(lines, heldWords)
	}
	if e := c.Evidence; e != nil && c.Meaning != nil {
		lines = append(lines, meaning.Progress(c.Mode, *c.Meaning, countsOf(e)))
		for _, code := range e.Blockers {
			says, next := meaning.Blocker(code, countsOf(e), meaning.InForce)
			if next != "" {
				says += " " + next
			}
			lines = append(lines, "Blocks promotion: "+says)
		}
	}
	if words := intentWords(rep, c.Class); words != "" {
		lines = append(lines, words)
	}
	if held && c.Mode == "shadow" {
		lines = append(lines, "Promote: maku policy promote "+c.Class+" --repository "+repository)
	}
```

Add the import `factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"`.

- [ ] **Step 6: Run the CLI tests and the client package, one after the other.**

Run: `go test -race -count=1 ./internal/maku/... && go test -race -count=1 -run 'TestPolicy' ./internal/app/`
Expected: PASS.

- [ ] **Step 7: Commit.**

```bash
git add internal/maku internal/app
git commit -m "fix(maku): read the broker's promotion reply and say how a repository-held policy is promoted"
```

---

### Task 14: reader pages

**Files:**
- Modify: `website/content/docs/operate/merge-policies.md`: the diagram at line 23, and lines 64-82 of §demotions
- Modify: `website/content/docs/reference/merge-policies.md`: lines 759-764 (tightening), §Promotion (lines 868-915), and troubleshooting (lines 1129-1133)
- Modify: `website/content/docs/use/automation/policies-pages.md:73-76`, `:98-106`
- Modify: `website/content/docs/use/automation/merge-policies.md:37-45`
- Modify: `website/content/docs/reference/metrics.md` (after the `maku_factory_policy_demoted` row)

**Interfaces:**
- Produces the anchor `operate/merge-policies.md#repository-promotion`, which the reference, the use page and policies-pages link to.

- [ ] **Step 1: The operate page diagram.** Replace `  demoted --> live: tightening edit merged` with:

```text
  demoted --> live: tightening edit, or maku's promotion, merged
```

- [ ] **Step 2: The operate page §demotions.** Replace everything from `Nothing else brings it back to live:` through the paragraph ending `Promotion takes a policy to live only where the \`Repository\` holds its bindings.` with:

````markdown
**Or promote it**, when you meant the relaxation. **Promote to live** on its card (or
`maku policy promote <policy> --repository owner/name`) opens a one-line pull request on the
repository. It changes only the comment on the policy's `mode: live` line, to
`# maku: live over relaxation <hash>`. Once a maintainer merges it unchanged, the factory recognises
the merge and lifts the demotion within one fence read. The usual evidence gate applies.

| Change | Result |
|---|---|
| An edit that leaves the policy as it is (a comment, another policy) | Still demoted |
| Maku's promotion pull request, merged unchanged by a maintainer | Lifted: the factory opened it, recorded its commit, and checks the merge on GitHub |
| A promotion pull request someone else opened, or maku's with a commit pushed to it | Still demoted: only the commit maku wrote and recorded is recognised |
| `mode: shadow`, then `mode: live` again by hand | Lifted while in shadow, then demoted again: raising a mode is a relaxation |
| Removing the binding, then adding it back live | Demoted again: a new binding is a relaxation |
| A factory restart | Still demoted: the demotion is read back from `Repository.status` |

## Promotion on a repository that keeps its own file {#repository-promotion}

Changing a binding from `mode: shadow` to `mode: live` by hand raises its mode. That is a relaxation,
so the policy is demoted as soon as the factory reads the file. To take a shadow policy live, promote
it instead. The factory works as the writer App: the merger App, or the factory App when no merger
is connected. It opens `factory/promote-<policy>-<base sha7>` on the repository with the one-line mode
change, and records the commit in `Repository.status.promotions`. A maintainer merges it. The factory
still demotes the policy when it reads the file. It lifts that demotion once all of these hold, read
from GitHub:

| Fact | Why |
|---|---|
| The pull request merged into the default branch, from a branch of the repository itself | A fork's branch is not the factory's |
| Its head is the commit the factory wrote | A push to the branch changes the head |
| Its author is the writer App | An agent's pull request with the same line promotes nothing |
| A maintainer of the repository merged it | `maintainers` in the factory config |
| The policy served from the file is the one proposed | A later edit on the default branch is judged on its own |
| No wrong call and a passed rollback drill, checked again at merge | A wrong call after the request still stops it |

Read a promotion's state on the `Repository`:

```bash
kubectl get repository <name> -n <factory namespace> \
  -o jsonpath='{range .status.promotions[*]}{.class}{"\t"}{.pullRequest}{"\t"}{.state}{"\t"}{.reason}{"\n"}{end}'
```

| State | Meaning | Next step |
|---|---|---|
| `open` | The pull request is open, or merged and waiting for the factory's next read | Merge it unchanged, or wait up to five minutes |
| `changed` | Its head, author, base or fork changed; the factory said so on the pull request | Close it and promote again |
| `class_changed` | Merged, but the policy served from the file is not the one proposed | Promote again |
| `vetoed` | Merged, but a wrong call, a missing drill, or a merge by someone who is not a maintainer (`reason`) stopped it | Clear the blocker, then promote again |
| `recognized` | Lifted: the policy is live | Nothing |

`maku_factory_policy_promotions_total{repository, class, outcome}` counts each outcome. The broker's
record of the request closes `merged` once the policy is served live, and `abandoned` when the pull
request closes unmerged or merges in any other state.

**Optional: restrict who may push promotion branches.** Recognition never relies on it, and the
factory does not check for it. A branch ruleset on the repository that lets only the writer App
create, update and delete `factory/promote-*` branches stops anyone else from pushing to a promotion
pull request in the first place. Under **Settings → Rules → Rulesets**, target `factory/promote-*`,
restrict creations, updates and deletions, and add the writer App to the bypass list.
````

- [ ] **Step 3: The reference page, tightening and relaxing.** Replace the sentence that starts `A promotion pull request does not lift it, and raising a binding from \`shadow\` to \`live\` in the file is itself a relaxation (` and runs through the end of that link, with:

```markdown
Raising a binding from `shadow` to `live` in the file is itself a relaxation. A promotion pull
request the factory opened, merged unchanged by a maintainer, lifts it
([promotion on a repository that keeps its own file]({{< relref "/docs/operate/merge-policies.md#repository-promotion" >}})).
```

- [ ] **Step 4: The reference page, promotion.** Replace `Only a served \`shadow\` policy is promotable.` with `Only a served \`shadow\` policy is promotable, or a demoted one on a repository that keeps its own file.`. After the paragraph that ends `allowing another request.`, insert:

```markdown
Where the bindings live decides what **Promote to live** opens:

| Bindings | What promotion opens | What takes the policy live |
|---|---|---|
| The `Repository` (central authority) | A pull request on the GitOps repository (`Factory.spec.gitops`), or the `gh pr create` command when it is unset | Flux applying the merged manifest |
| The repository's `.github/agent-factory.yaml` (`classAuthority: repository`) | A pull request on the repository itself, `factory/promote-<policy>-<base sha7>`, as the writer App; never a command | The factory recognising the merge |

On a repository that keeps its own file, a demoted policy is promotable too: its pull request
changes only the comment on its `mode: live` line. The factory decides on the file its fence last
read, records the commit as an intent on `Repository.status.promotions`, and lifts the demotion only
after verifying the merge on GitHub
([the facts it checks]({{< relref "/docs/operate/merge-policies.md#repository-promotion" >}})).
It refuses a request in words:

| Refusal | Why | Next step |
|---|---|---|
| `policy_moving` | The file on the default branch is not the one the factory last read | Retry after its next read, within five minutes |
| `no_write_connection` | Neither the merger App nor the factory App can write to the repository | Connect one |
| `promotion_open` | The policy already has an open promotion | Merge or close it |
| `promotion_branch_exists` | A branch of that name is left on the repository | Delete it, then promote again |
| `no_repository_object` | No `Repository` object records the promotion | Serve the repository from a `Repository` |
```

- [ ] **Step 5: The reference page, troubleshooting.** In the paragraph `**A live policy went to shadow on its own.**`, replace its last two sentences (`A later edit that tightens it lifts the demotion. A relaxation you meant cannot be served live … another relaxation.`) with:

```markdown
A later edit that tightens it lifts the demotion. If you meant the relaxation, promote it: its pull
request annotates the `mode: live` line, and the verified merge serves it live
([promotion on a repository that keeps its own file]({{< relref "/docs/operate/merge-policies.md#repository-promotion" >}})).

**A merged promotion was not recognised.** Read `status.promotions[].state` on the `Repository`:
`open` waits for the factory's next read, and every other state says why the policy stays in shadow
([states]({{< relref "/docs/operate/merge-policies.md#repository-promotion" >}})). The log names
the outcome: `repository merge policy promotion not recognized`.
```

- [ ] **Step 6: The policies-pages and use pages.** In `policies-pages.md` §evidence, replace `Where your platform points the factory at the repository's manifest, the factory opens a one-line \`mode: live\` pull request and the page links it; otherwise the page shows the change and the \`gh pr create\` command.` with:

```markdown
Where the repository keeps its policies in its own file, the factory opens a one-line pull request
on the repository itself; merge it unchanged. Where your platform points the factory at the
repository's manifest, it opens a one-line `mode: live` pull request there. Either way the page
links it; with neither, the page shows the change and the `gh pr create` command.
```

In `policies-pages.md` §demoted, replace `A promotion pull request does not lift it, nor does switching it to shadow and back.` with:

```markdown
If you meant the relaxation, **Promote to live** opens a one-line pull request that annotates the
policy's mode line; merge it unchanged and the policy runs live. Switching it to shadow and back
does not lift it.
```

In `use/automation/merge-policies.md` §promote-a-policy, replace the first paragraph's second sentence (`In a repository that keeps its policies in its own file, that change is a relaxation and demotes the policy at once ([demotions](…)).`) with:

```markdown
In a repository that keeps its policies in its own file, making that change by hand is a relaxation and demotes the policy at once: promote it instead, and merge the pull request the factory opens unchanged ([promotion on a repository that keeps its own file]({{< relref "/docs/operate/merge-policies.md#repository-promotion" >}})).
```

In the same section, replace step 2 with:

```markdown
2. **Use Promote to live.** When eligible, the **Policies** page offers **Promote to live**. It opens a pull request with the one-line change: on the repository itself when its own file holds the policies, or on the repository's manifest when `Factory.spec.gitops` points at it.
```

- [ ] **Step 7: The metric row.** In `reference/metrics.md`, after the `maku_factory_policy_demoted` row, add:

```markdown
| `maku_factory_policy_promotions_total` | counter | `repository`, `class`, `outcome` | A promotion pull request the factory opened on a repository's own `.github/agent-factory.yaml` (`classAuthority: repository`), by outcome: `opened`; `recognized`, its merge verified and the policy served live; `changed` (its head, author, base or fork changed), `class_changed`, `vetoed` (a wrong call or no drill at merge) and `merged_by_other` (merged by someone who is not a maintainer), each leaving it in shadow; `closed`, closed unmerged; `unreadable`, the evidence read failed and is retried |
```

- [ ] **Step 8: Run the docs gate.**

Run: `task docs`
Expected: exit 0. No dead anchor, and no banned word.

- [ ] **Step 9: Commit.**

```bash
git add website/content/docs
git commit -m "docs: promote a policy a repository keeps in its own file"
```

---

### Task 15: the full gate

**Files:** none new.

- [ ] **Step 1: Run the whole gate.** It needs a running Docker daemon (store tests use testcontainers). Run nothing else heavy at the same time.

Run: `task check`
Expected: exit 0. That covers `spdx`, `tidy`, `lint`, `vuln`, `test`, `crd:check`, `chart:check`, `quickstart:check`, `migrations`, `docs`, `names`, `scripts`, `ui:test` and `ui:check`.

- [ ] **Step 2: Fix any failure in the task that introduced it**, rerun only that package, then rerun `task check`. Typical causes and fixes:

| Failure | Fix |
|---|---|
| `lint` (a missing doc comment) | Add the doc comment |
| `crd:check` drift | Run `task crd:gen`, then commit the output |
| `ui:check` | Rebuild with `npm run build` in `web/`, then commit `internal/humanapi/ui/dist` |

- [ ] **Step 3: Commit any fix.**

```bash
git add -A
git commit -m "chore: satisfy the quality gate for repository-held promotion"
```

**Manual follow-up (not a task): the live check on gcp-0**, as the spec's §Tests lists it. Use a test repository with `classAuthority: repository`, an eligible shadow class (or one under an approved exception), and the merger App connected.

1. Promote from the web. The pull request is one line, authored by the merger App.
2. Merge as a maintainer. Within one fence period:
   - `kubectl get repository <r> -o jsonpath='{.status.classes}'` shows `servedMode: live` with no `demotedHash`;
   - `status.promotions[0].state` is `recognized`;
   - `maku_factory_policy_promotions_total{outcome="recognized"}` is 1.
3. Push a commit to a second promotion pull request and merge it. The class stays `relaxed`, and the pull request gets the `changed` comment.
4. A hand edit `shadow → live` stays demoted.
5. Relax the live class by hand (it is demoted), promote it, and merge. It serves live again.
6. With two replicas, delete the leader pod after step 2. The new leader serves the class live: it re-applies the recognised lift, and `status.classes[]` gets no `demotedHash` back.

---

## Self-review

**Spec coverage.**

- RP1, recognition never suppresses a demotion: Task 2 leaves `demote` untouched, and Task 8 lifts after the read. Both orders converge (`TestRecognizeWaitsForTheWatchersRead`).
- RP2, the six facts: Task 8's `recognize` checks base, fork, head, author, maintainer and digest; nothing is read from text.
- RP3, agents excluded: Task 7 keeps the intent behind the broker's maintainer and MCP refusals. The test case "a hand edit, or an agent's pull request…" shows no intent, no lift.
- RP4, digest of the resolved class: Task 2 (`TestDigestOfIsTheResolvedClass`).
- RP5, the open gate (eligibility, raise or lift, `policy_moving`, no open intent): Tasks 6 and 11.
- RP6, merge-time vetoes only, `unreadable` retries: Task 8.
- RP7, one class per pull request and `ProposeLift`: Tasks 10 and 11.
- RP8, `changed` with one comment, `class_changed`, closed drops, the broker closes `abandoned`: Tasks 8 and 9.
- RP9, the central path unchanged: Task 6 (`TestOpenCentralPathUnchanged`; `promote_test.go` untouched).
- RP10, the `LiftDemotion` guard: Task 2.
- RP11, intents on status, kept by the writer: Tasks 1 and 3.
- RP12, failure order, orphan drop, no command: Tasks 6 and 8.
- RP13, branch per request, leftover refused, open PR returned only while its head matches: Task 6.
- UX:
  - the card: Task 12;
  - `explain` and `promote`: Task 13;
  - the reader pages: Task 14, which includes the optional `factory/promote-*` ruleset paragraph (decision 2) and the troubleshooting runbook row.
- Observability: the metric is in Tasks 5, 6 and 8, the logs in Task 8. The broker's own counters are unchanged.
- A1, decision 1 (a lift counts evidence as `ShadowUnder` does): no evidence change. `openInRepository` reuses the report's evidence for both kinds.
- The live check is the manual follow-up.

**Placeholder scan.** There is no "TBD" or "similar to". Every code step carries the code. Task 13 Step 1(b) leaves the exact JSON spacing to be read from `writePolicyJSON`, and names both forms.

**Type consistency.**

- `Promotions(ctx, repo) ([]PromotionIntent, bool, error)` is defined in Task 3 and consumed by the `promote.Intents` interface (Task 6) and the fakes (Task 6).
- `LiftDemotion(ctx, repo, class, want) bool` and `Served{Digest, Hash, Live, Demoted, Read}` come from Task 2 and are used in Task 8.
- `Request{Repository, Class, Minimum, RequestedBy}` and `OpenFor` come from Task 6 and are used in Task 7.
- `heldPR` is `{head}` in Task 6 and is extended to `{head, kind, hash, why}` in Task 11, with `bodyFor` changed there.
- The outcome constants come from Task 6 and are used in Task 8.
- `PromotionReply` comes from Task 13. `promoteRefusal` exists in two packages (api and app), by design: each is the consumer's own.
