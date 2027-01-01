// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/fence"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/narrate"
	"github.com/Smana/maku/internal/factory/repofiles"
	"github.com/Smana/maku/internal/factory/repopath"
	"github.com/Smana/maku/internal/redact"
)

// ConfigCheckContext is the commit status context posted for factory configuration validation.
const ConfigCheckContext = "maku/config"

// DefaultConfigCheckEvery is the default polling interval for ConfigChecker.
const DefaultConfigCheckEvery = time.Minute

// maxConfigCheckCache bounds the in-memory cache of already-checked PR heads.
const maxConfigCheckCache = 1024

const (
	configCheckNoChange = "no factory file changed"
	configCheckValid    = "factory configuration valid"
)

var commitSHARE = regexp.MustCompile(`^[0-9a-f]{40}$`)

// ConfigCheckForge is the part of the forge ConfigChecker uses through the factory App.
type ConfigCheckForge interface {
	OpenPullRequests(ctx context.Context) ([]forge.PRSummary, error)
	CompareFiles(ctx context.Context, base, head string) ([]forge.FilePatch, error)
	FileAtCommit(ctx context.Context, sha, path string) (forge.FileContent, bool, error)
	RecentComments(ctx context.Context, number int) ([]forge.Comment, error)
	Comment(ctx context.Context, number int, body string) error
}

// ConfigCheckStatus is the commit-status surface ConfigChecker uses to read and post maku/config.
type ConfigCheckStatus interface {
	CommitStatus(ctx context.Context, sha, statusContext string) (forge.Status, bool, error)
	SetStatus(ctx context.Context, sha, state, statusContext, description, targetURL string) error
}

// ConfigCheckMetrics counts maku/config outcomes; *fmetrics.Set implements it.
type ConfigCheckMetrics interface {
	ConfigCheck(ctx context.Context, outcome string)
}

type configCheckKey struct {
	repo    string
	headSHA string
	mode    string
}

// ConfigChecker validates factory configuration files on open pull requests in owned repositories
// and posts the maku/config commit status plus one deduplicated findings comment on failure.
//
// In advisory mode (the default), it only posts when a pull request touches a factory path.
// In required mode (merge.configCheck: required), it posts on every pull request head so a
// repository ruleset can require maku/config.
type ConfigChecker struct {
	Clients func(repo string) (ConfigCheckForge, ConfigCheckStatus, bool)
	Owned   func(repo string) bool
	Cfg     config.Source
	Metrics ConfigCheckMetrics
	Redact  *redact.Redactor
	Every   time.Duration
	Log     *slog.Logger

	mu      sync.Mutex
	checked map[configCheckKey]struct{}
	order   []configCheckKey
}

// NeedLeaderElection keeps the config checker on the leader so only one replica posts statuses.
func (c *ConfigChecker) NeedLeaderElection() bool { return true }

// Start runs a pass immediately and then every Every (DefaultConfigCheckEvery when unset) until
// ctx ends.
func (c *ConfigChecker) Start(ctx context.Context) error {
	every := c.Every
	if every <= 0 {
		every = DefaultConfigCheckEvery
	}
	c.Pass(ctx)
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			c.Pass(ctx)
		}
	}
}

// Pass checks every open pull request across all owned, configured repositories once.
func (c *ConfigChecker) Pass(ctx context.Context) {
	if c.Cfg == nil || c.Clients == nil {
		return
	}
	cfg := c.Cfg.Current()
	if cfg == nil {
		return
	}
	for _, repo := range cfg.Repos() {
		if ctx.Err() != nil {
			return
		}
		if c.Owned != nil && !c.Owned(repo.Name) {
			continue
		}
		c.checkRepo(ctx, cfg, repo)
	}
}

func (c *ConfigChecker) checkRepo(ctx context.Context, cfg *config.Config, repo config.Repository) {
	f, st, ok := c.Clients(repo.Name)
	if !ok || f == nil || st == nil {
		return
	}
	prs, err := f.OpenPullRequests(ctx)
	if err != nil {
		c.log().Warn("config check: list open pull requests failed", "repository", repo.Name, "error", c.redact(err.Error()))
		c.count(ctx, "error")
		return
	}
	for _, pr := range prs {
		if ctx.Err() != nil {
			return
		}
		c.checkPR(ctx, cfg, repo, f, st, pr)
	}
}

func (c *ConfigChecker) checkPR(ctx context.Context, cfg *config.Config, repo config.Repository, f ConfigCheckForge, st ConfigCheckStatus, pr forge.PRSummary) {
	if !commitSHARE.MatchString(pr.HeadSHA) {
		return
	}
	mode := repo.Merge.ConfigCheckMode()
	key := configCheckKey{
		repo:    strings.ToLower(repo.Name),
		headSHA: pr.HeadSHA,
		mode:    mode,
	}
	if c.seen(key) {
		return
	}

	if _, found, err := st.CommitStatus(ctx, pr.HeadSHA, ConfigCheckContext); err != nil {
		c.log().Warn("config check: read commit status failed", "repository", repo.Name, "pr", pr.Number, "head", pr.HeadSHA, "error", c.redact(err.Error()))
		c.count(ctx, "error")
		return
	} else if found {
		c.mark(key)
		return
	}

	base := cmp.Or(pr.BaseSHA, pr.BaseRef)
	if base == "" {
		return
	}
	patches, err := f.CompareFiles(ctx, base, pr.HeadSHA)
	if err != nil {
		c.log().Warn("config check: compare files failed", "repository", repo.Name, "pr", pr.Number, "head", pr.HeadSHA, "error", c.redact(err.Error()))
		c.count(ctx, "error")
		return
	}

	touched := touchedFactoryPaths(patches)
	if len(touched) == 0 {
		if mode != config.ConfigCheckRequired {
			c.mark(key)
			return
		}
		if err := st.SetStatus(ctx, pr.HeadSHA, "success", ConfigCheckContext, configCheckNoChange, ""); err != nil {
			c.log().Warn("config check: post status failed", "repository", repo.Name, "pr", pr.Number, "head", pr.HeadSHA, "error", c.redact(err.Error()))
			c.count(ctx, "error")
			return
		}
		c.count(ctx, "success")
		c.mark(key)
		return
	}

	headFiles := make(map[string][]byte, len(touched))
	baseFiles := make(map[string][]byte, len(touched))
	hasBaseSHA := commitSHARE.MatchString(pr.BaseSHA)
	for _, p := range touched {
		fc, found, err := f.FileAtCommit(ctx, pr.HeadSHA, p)
		if err != nil {
			c.log().Warn("config check: read head file failed", "repository", repo.Name, "pr", pr.Number, "path", p, "head", pr.HeadSHA, "error", c.redact(err.Error()))
			c.count(ctx, "error")
			return
		}
		if found {
			headFiles[p] = fc.Bytes
		}
		if hasBaseSHA {
			bfc, bfound, err := f.FileAtCommit(ctx, pr.BaseSHA, p)
			if err != nil {
				c.log().Warn("config check: read base file failed", "repository", repo.Name, "pr", pr.Number, "path", p, "base", pr.BaseSHA, "error", c.redact(err.Error()))
				c.count(ctx, "error")
				return
			}
			if bfound {
				baseFiles[p] = bfc.Bytes
			}
		}
	}

	findings := repofiles.Lint(headFiles, baseFiles)
	linted := len(findings) > 0
	changes := repofiles.Diff(baseFiles, headFiles)
	own := repopath.File
	if _, ok := headFiles[own]; !ok {
		own = repopath.OldFile
	}
	switch ch, err := workflowChange(cfg, repo, headFiles[own]); {
	case err != nil:
		findings = append(findings, repofiles.Finding{Path: own, Code: repofiles.CodeWorkflowInvalid, Message: err.Error()})
	case ch != "": // first: the status has room for one, and this one says what a task may spend
		changes = slices.Insert(changes, 0, repofiles.Change{Path: own, Kind: repofiles.ChangeWorkflow, Message: ch})
	}

	if len(findings) == 0 {
		desc := configCheckValid
		if len(changes) > 0 {
			desc = truncateRunes(c.redact("valid: "+changes[0].Message), statusDescriptionMax)
		}
		if err := st.SetStatus(ctx, pr.HeadSHA, "success", ConfigCheckContext, desc, ""); err != nil {
			c.log().Warn("config check: post success status failed", "repository", repo.Name, "pr", pr.Number, "head", pr.HeadSHA, "error", c.redact(err.Error()))
			c.count(ctx, "error")
			return
		}
		c.count(ctx, "success")
		c.mark(key)
		return
	}

	desc := truncateRunes(c.redact(formatConfigFindingShort(findings[0])), statusDescriptionMax)
	if err := st.SetStatus(ctx, pr.HeadSHA, "failure", ConfigCheckContext, desc, ""); err != nil {
		c.log().Warn("config check: post failure status failed", "repository", repo.Name, "pr", pr.Number, "head", pr.HeadSHA, "error", c.redact(err.Error()))
		c.count(ctx, "error")
		return
	}
	if cfg.FactoryLogin != "" {
		body := c.formatFindingsComment(findings, changes, linted)
		n := narrate.Narrator{Forge: f, Login: cfg.FactoryLogin}
		if err := n.PostOnce(ctx, pr.Number, "config-check", narrate.Event{
			Key:   pr.HeadSHA,
			Class: narrate.ClassNeedsYou,
			Body:  body,
		}); err != nil {
			c.log().Warn("config check: post findings comment failed", "repository", repo.Name, "pr", pr.Number, "head", pr.HeadSHA, "error", c.redact(err.Error()))
		}
	}
	c.count(ctx, "failure")
	c.mark(key)
}

// workflowChange says what file, repo's own at a pull request's head, changes in the workflow its tasks run: "" for
// nothing (WS3). An error is a choice this factory does not offer. A block that does not parse is Lint's to name, and
// a file that names another factory chooses among that one's workflows.
func workflowChange(cfg *config.Config, repo config.Repository, file []byte) (string, error) {
	if owner, err := fence.Parse(file); err != nil || owner != cfg.Factory {
		return "", nil
	}
	choice, err := config.ReadWorkflowChoice(file)
	if err != nil {
		return "", nil
	}
	next, err := cfg.WithWorkflowChoice(repo.Name, choice)
	if err != nil {
		return "", err
	}
	var said []string
	if was, now := repo.DefaultWorkflow(), next.DefaultWorkflow(); was != now {
		said = append(said, fmt.Sprintf("Default workflow: %s to %s.", was, now))
		if from, to := cfg.DefaultCeilingUSD(&repo), cfg.DefaultCeilingUSD(&next); from != to {
			said = append(said, fmt.Sprintf("A task may now spend up to $%.2f instead of $%.2f.", to, from))
		}
	}
	if on := next.Workflow.TestFirst; on != repo.Workflow.TestFirst {
		said = append(said, "Public tasks "+map[bool]string{true: "now", false: "no longer"}[on]+" write their tests first.")
	}
	if gate := next.PlanGateMode(); gate != repo.PlanGateMode() {
		said = append(said, "A Plan first task "+map[bool]string{true: "now waits", false: "no longer waits"}[gate == "ask"]+" for your approval.")
	}
	return strings.Join(said, " "), nil
}

func touchedFactoryPaths(patches []forge.FilePatch) []string {
	set := map[string]struct{}{}
	for _, fp := range patches {
		for _, p := range []string{fp.Path, fp.Previous} {
			if p == "" || !repofiles.IsFactoryPath(p) {
				continue
			}
			// Its other name too: a pull request that adds one beside the other touches one alone.
			set[p], set[repopath.Current(p)] = struct{}{}, struct{}{}
			if old := repopath.Old(p); old != "" {
				set[old] = struct{}{}
			}
		}
	}
	return slices.Sorted(maps.Keys(set))
}

func formatConfigFindingShort(f repofiles.Finding) string {
	msg := strings.Join(strings.Fields(f.Message), " ")
	if f.Line > 0 {
		return fmt.Sprintf("%s:%d: %s", f.Path, f.Line, msg)
	}
	return fmt.Sprintf("%s: %s", f.Path, msg)
}

// formatFindingsComment: linted is whether `maku repo lint` finds any of them too.
func (c *ConfigChecker) formatFindingsComment(findings []repofiles.Finding, changes []repofiles.Change, linted bool) string {
	var b strings.Builder
	b.WriteString("### `maku/config` validation failed\n\n")
	for _, f := range findings {
		loc := f.Path
		if f.Line > 0 {
			loc = fmt.Sprintf("%s:%d", f.Path, f.Line)
		}
		fmt.Fprintf(&b, "- `%s` (`%s`): %s\n", loc, f.Code, c.redact(f.Message))
	}
	if len(changes) > 0 {
		b.WriteString("\n**Changes against base:**\n")
		for _, ch := range changes {
			fmt.Fprintf(&b, "- `%s` (`%s`): %s\n", ch.Path, ch.Kind, c.redact(ch.Message))
		}
	}
	if linted {
		b.WriteString("\nRun `maku repo lint` locally to verify before pushing.")
	} else {
		b.WriteString("\n`maku repo lint` does not see this: it runs offline, and only the factory knows what its platform allows.")
	}
	return b.String()
}

func truncateRunes(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	if limit <= 1 {
		return string(r[:limit])
	}
	return string(r[:limit-1]) + "…"
}

func (c *ConfigChecker) redact(s string) string {
	if c.Redact == nil || s == "" {
		return s
	}
	out, _ := c.Redact.String(s)
	return out
}

func (c *ConfigChecker) count(ctx context.Context, outcome string) {
	if c.Metrics != nil {
		c.Metrics.ConfigCheck(ctx, outcome)
	}
}

func (c *ConfigChecker) log() *slog.Logger {
	if c.Log != nil {
		return c.Log
	}
	return slog.New(slog.DiscardHandler)
}

func (c *ConfigChecker) seen(key configCheckKey) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.checked[key]
	return ok
}

func (c *ConfigChecker) mark(key configCheckKey) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.checked == nil {
		c.checked = make(map[configCheckKey]struct{}, 64)
	}
	if _, ok := c.checked[key]; ok {
		return
	}
	for len(c.order) >= maxConfigCheckCache {
		oldest := c.order[0]
		c.order = c.order[1:]
		delete(c.checked, oldest)
	}
	c.checked[key] = struct{}{}
	c.order = append(c.order, key)
}
