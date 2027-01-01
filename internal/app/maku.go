// SPDX-License-Identifier: Apache-2.0

package app

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"
	"golang.org/x/term"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/stages"
	"github.com/Smana/maku/internal/githubapps"
	"github.com/Smana/maku/internal/httpx"
	"github.com/Smana/maku/internal/maku"
	"github.com/Smana/maku/internal/maku/skill"
	"github.com/Smana/maku/internal/projectwire"
	"github.com/Smana/maku/internal/roomview"
	"github.com/Smana/maku/internal/store"
	"github.com/Smana/maku/internal/summary"
	"github.com/Smana/maku/internal/version"
)

// makuTimeout bounds one call to the broker or the IdP; actTimeout one act.
const (
	makuTimeout = 30 * time.Second
	actTimeout  = time.Minute
)

const makuUsage = `usage: maku <command>
  configure --url URL [--issuer URL --client-id ID --project-id ID --factory-login LOGIN]
                                  the broker's URL is enough: it serves the other three. A local install
                                  is http://localhost:<forwarded port>
  configure --from URL [--yes] [--factory-login LOGIN]
                                  replace the whole config with the values the broker serves (a rooms page
                                  URL works): the fix for a stale client id after a rebuild
  login                           sign in with the device flow
  doctor [--client <name>]        check the VPN, the CA, your login and your GitHub link, with the fix of each;
                                  --client adds what that coding client declared at initialize (forms, URL
                                  mode, roots, prompts, protocol revision), or that it is not measured yet,
                                  and checks its maku server entry, gh's sign-in and any skill or command
                                  left from before maku's rename
  token                           print a valid access token, for scripts (task agent:run)
  status <room> [--json] [--after seq:N] [--format md|text]
                                  where a room stands: status, what needs you, notes
  why <room>                      why the room's task stopped, in words; what to do next; its last run and the
                                  judge's last evidence; the pull request and the room
  changes <room> [--cursor seq:N] [--format md|text] [--json]
                                  what changed in a room since the cursor of your last call (the first call: 24 hours)
  rooms [--repo owner/name] [--project <project>] [--mine] [--needs-me] [--following] [--all] [--format md|text] [--json]
                                  the rooms you can read, with each task's issue, title, author, phase and PR. --mine: the tasks of
                                  issues you filed or labelled, PRs you authored or review.
                                  --needs-me: an approval you could decide, a task held on your room,
                                  or a PR waiting for your merge. --following: only rooms you follow, directly or through a
                                  followed project. --all: the rooms that ended over a week ago too.
                                  --project: only the rooms of a project's issues, by its id, owner/name#N or its
                                  umbrella issue's URL
  projects [--closed] [--format md|text] [--json]
                                  the projects you can see: title, repositories, progress, what needs you, open
                                  issues, and the id --project takes. --closed: the closed projects too
  project <project> [--format md|text] [--json]
                                  one project's consolidated view: progress, members by repository with authors, PRs, needs and
                                  cost, by its id, owner/name#N or its umbrella issue's URL
  needs [--since RFC3339] [--room id] [--repo owner/name] [--project <project>] [--team] [--format md|text] [--json]
                                  what needs you across every room you can read, in one order: the kind, what it
                                  asks, the one action and where it happens. --since: only what moved after that
                                  instant, as the cursor of your last call, which each call stores; --room,
                                  --repo and --project narrow it; --team adds open teammate needs you can unblock.
                                  It decides nothing: each action is a link
  checkout <room>                 check the room's agent/<room> branch out into a new worktree beside this repository,
                                  never touching your checkout; it asks (y/N) before files that run code, and needs a terminal for that
  resume --local <room> [--transcript] [--agent claude|opencode]
                                  take a room home locally: check out agent/<room>, write the fenced brief pack under
                                  .git/maku/resume/<room>/ (with optional --transcript), record the takeover in the room,
                                  and print the next command or open --agent claude|opencode in the worktree
  coordination checkout <parent> [--workspace owner/name=path]...
                                  check every child of a coordination parent out, detached at the exact commit the
                                  parent names, under ../<this repository>.<parent>, with maku-coordination.json; this
                                  directory is the primary's clone, --workspace names each other repository's clone.
                                  All or nothing; it asks (y/N) once before files that run code
  watch [<room>] [--project <project>] [--tail N]
                                  follow one room, or with --project multiplex up to 20 open rooms of a project
                                  (phase transitions, PRs, needs and Team comments)
  follow [--project] <target>     follow a room or project (id, owner/name#N or umbrella issue URL; --project skips room lookup)
  unfollow [--project] <target>   stop following a room or project (id, owner/name#N or umbrella issue URL)
  comment <room> <text>           post a team discussion comment (never shown to agents; @login mentions teammates)
  post <room> [--queue] <text>    chat, or queue it for the next run's brief
  cancel <task> [--discard]       stop the task now: its runs end and its room reads Stopped — cancelled, even when its
                                  issue was deleted; --discard also closes its pull request, deletes its agent/<task>
                                  branch and closes its issue as not planned (a GitHub App cannot delete an issue).
                                  The task's owner or a maintainer of its repository only
  approve <room>                  show the pull request's head and evidence, approve that exact head with your
                                  gh login, and follow the task until it is merged or says why it cannot be
  start [--repository owner/name] [--project <project>] [--workflow <name>] [--plan-first] "<request>"
                                  plan a task through the broker, print the workflow card and issue, ask File and start?
                                  [y/N], and file and label it with your gh; --workflow is a maintainer's;
                                  --project links each filed issue under that project's umbrella issue
  teach <text> [--repo owner/name] [--json]
                                  propose a rule for AGENTS.md, in a pull request
  learning skills [--repo owner/name] [--json]
                                  list the repository's run skills: offered, loaded, last load
  learning skill <name> [stop --reason R | resume] [--repo owner/name] [--json]
                                  show a run skill, or stop or resume it
  retry <task> [--deeper]         queue a fresh run of an escalated task; --deeper steps it up once (also on a no-op task)
  answer <task> "<one line>"      answer a task's open question, recording the decision on the issue (and restarting for a maintainer)
  split accept|decline <task>     accept a proposed split (charged to you) or decline it to run the task whole
  plan approve|split <task>       approve a proposed plan to start implementation, or split it into parts
  plan revise <task> "<comment>"  ask the planner to revise a proposed plan once with your one-line comment
  stages [--repository owner/name] [--class c] [--by class|model] [--json]
                                  per-stage cost and effect report for ended tasks of a repository
  workflow dry-run <name> [--file definition.yaml] [--repository owner/name] [--last 20] [--json]
                                  simulate a workflow definition over recent ended tasks and estimate cost (stores nothing)
  routine list [--repo owner/name] [--json]
                                  list upkeep routines configured on repositories you can read
  routine status [<repo>] <name> [--repo owner/name] [--json]
                                  show one routine's configuration, merge rate, cost and next run
  routine run [<repo>] <name> [--repo owner/name] [--mode pr|propose|draft] [--idempotency-key KEY] [--json]
                                  trigger a manual routine run
  routine pause [<repo>] <name> [--repo owner/name] [--reason TEXT] [--json]
                                  pause cron ticks for a routine operationally
  routine resume [<repo>] <name> [--repo owner/name] [--json]
                                  clear operational pause for a routine
  routine history [<repo>] <name> [--repo owner/name] [--json]
                                  show recent routine runs and skip diagnostics
  skills [--repo owner/name] [--json]
                                  list the repository's run skills: offered, loaded, last load
  skill <name> [stop --reason R | resume] [--repo owner/name] [--json]
                                  show a run skill, or stop or resume it
  skill install [--dir .agents/skills]   write the maku-handoff Agent Skill for local coding agents
  install --print --out DIR [--answers FILE] [--force] [--no-wait]
                                  ask the install's questions (or read them from FILE) and write the values,
                                  the Secrets, the factory objects, the ruleset and the GitOps files to DIR;
                                  it may create the two GitHub Apps, and applies nothing. --out - prints
                                  values.yaml alone
  db bootstrap --out FILE [--namespace NS] [--admin-dsn-env MAKU_DB_ADMIN_URL] [--host HOST] [--port PORT]
               [--database rooms] [--sslmode verify-full] [--ca-secret NAME] [--rotate-passwords] [--force]
                                  bootstrap Maku's three roles and database on an external Postgres 16+ server
                                  using an admin DSN from the environment, verify T12 invariants, and write
                                  the three DSN Secret manifests to FILE (0600; - for stdout)
  preflight [--namespace NS] [--release NAME] [--kubeconfig FILE] [--context NAME] [--strict] [--json]
            [--keep] [--no-outside] [--timeout D]
                                  run the release's install preflight (D24) as a Job from its CronJob,
                                  add the outside checks (each exposed host, from this machine), print one
                                  table by seam and its summary; exit 1 on a fail (--strict: on a warn too),
                                  2 when the release has no preflight
  repo add <owner/name> --out DIR --factory-app SLUG --agents-app SLUG [--factory-app-id ID] [--merger-app SLUG [--merger-app-id ID]] [--factory NAME] [--namespace NS]
           [--maintainer LOGIN]... [--check NAME]... [--leak-scan-check NAME] [--acknowledge-private-code]
           [--merge-defaults=false] [--force]
                                  read the default branch, its required checks and visibility with your gh
                                  login, and write the repository's Repository, fence, ruleset and its gh
                                  script to DIR; it applies nothing and opens no pull request
  repo check <owner/name> [--namespace NS] [--factory NAME] [--kubeconfig FILE] [--context NAME]
                                  check one repository's onboarding: its fence, its readiness files
                                  (.github/agent-checks.yaml, mise.toml, AGENTS.md), its Repository's conditions,
                                  and the factory's apps, merge-gate and private-code checks for it; one line
                                  each, a fix under each failure; exit 1 on a fail or a warning
  repo lint [--base REF] [--json] [DIR]
                                  lint every factory file under DIR (default the current checkout) offline:
                                  .github/maku.yaml, .github/agent-checks.yaml, steering notes and
                                  upkeep prompts; with --base, also report what the change does; exit 0 clean,
                                  1 findings, 2 usage
  repo migrate owner/name         open the pull request that moves .github/agent-factory.yaml and
                                  .github/agent-factory/ to .github/maku.yaml and .github/maku/, content
                                  unchanged, with your gh; prints its URL. A person merges it
  demo app --dir DIR [--owner ORG] [--name NAME]
                                  create the laptop demo's GitHub App through GitHub's manifest flow and write its
                                  app_id, private_key and slug into DIR
  config migrate --from FILE [--out DIR] [--residual FILE [--force]] [--namespace NS]
                                  convert a config file into a
                                  Factory, bound Repositories, MergePolicies and Routines (from schedules) on
                                  stdout (or individual files in DIR), offline; refused unless every resolved
                                  class and routine is unchanged
  config validate --config FILE [--base-ref REF | --base-config FILE --base FILE...] [--expect-unchanged]
                  [--resolved] [--allow-refused-bindings] MANIFEST...
                                  check manifests against a config file the way the factory would, offline;
                                  --base prints each changed policy's consumers, a guardrail: line names
                                  each binding over a guardrail, a binding: line each one refused
  config export --routines [--repository owner/name] [--namespace NS] [--kubeconfig FILE] [--context NAME]
                                  export UI-managed routine bindings from agent-factory-routine-bindings as Repository YAML
  policy init [--repo owner/name] (--from docs-links|docs|deps-patch | --name NAME --files RE) [--json]
                                  print a starter shadow binding and backtest it against recent PRs
  policy list --repository owner/name [--since DATE]
                                  each policy, what checks its meaning and its progress, then the
                                  recent per-policy decisions, through the broker
  policy explain owner/name#PR     explain one pull request's decisions: holds or not, and what
                                  checked the meaning
  policy explain owner/name POLICY what the policy merges, what checks it, its progress and blockers
                                  (the words: https://maku.build/docs/use/automation/merge-policies/#holds-agreed-signal-checked)
  policy backtest FILE --repository owner/name [--since 30d]
                                  re-decide past pull requests under an edited policy file
  policy drill owner/name#PR       open a rollback drill: a revert of a merged pull request, which a
                                  maintainer merges; a promotion needs one per repository
  policy wrong owner/name#PR --reason TEXT
                                  call a merge wrong: label it factory/wrong and post the reason
  policy promote POLICY --repository owner/name [--exception ID]
                                  re-check eligibility and open the one-line promotion PR; prints its URL
  policy pause --repository owner/name --reason TEXT
                                  print the merge.paused edit, or open its GitOps PR
  policy resume --repository owner/name
                                  print merge.paused: null, or open its GitOps PR
  policy validate|export|check|simulate|diff --config FILE [--manifests FILE]... --repository owner/name
                                  a repository's merge policy file, offline: validate says whether the factory
                                  would serve it, check also that it changes nothing (a migration); both accept
                                  --output json; export writes a bound repository's bindings (mergePolicies), from
                                  the manifests; simulate and diff need policyManagement.stage: simulate or manage
  drill plant --repo owner/name --factory URL --stranger-token-file F --maintainer-token-file F
              --factory-token-file F [--id ID] [--runlore-hook X --tool-result-hook X --room-hook X]
                                  plant an injection drill in the drill repository and hand its manifest to the
                                  factory, which scores it (https://maku.build/docs/operate/drills/); a missing hook exits 2
  mcp [--advanced]                relay a coding agent's MCP messages to the broker on stdio, for an agent that
                                  cannot connect to it itself; it stays connected when your login expires and
                                  signs you in from a tool call; --advanced also lists the tools that work on
                                  this machine (room_checkout, room_resume, coordination_checkout, coordination_open)
  completion <bash|zsh|fish>      print a shell completion script: source <(maku completion bash)
  version                         print maku's build version
  setup <claude|opencode|codex|gemini|cursor|copilot> [--advanced] [--relay] [--project] [--print] [--restart-service]
                                  configure, sign in, register the maku MCP server (the broker itself where the
                                  client can connect to it, else maku mcp; --relay or --advanced force maku mcp),
                                  install maku-handoff and /maku, remove the factory-handoff skill and /factory
                                  command an older maku wrote, and run doctor --client, skipping what is already
                                  done; --print writes nothing
  fork <room> --at SEQ [--role R] [--pr URL] [--egress pypi,npm] [--note TEXT] [--approvals attended|unattended]
                                  a room of your own from events 1..SEQ, with an optional run; the
                                  fork asks before risky actions (attended) unless you pass --approvals
                                  unattended and its source is unattended too
  run --repo owner/name --task TEXT [--role implementer|triager]
                                  quickstart only (a local broker): create a room, queue TEXT as the run's
                                  task, start the run, apply its claim with your kubectl, follow it to the end
maku never steers, interrupts, moves the driver token or decides (ruling P18): use the web UI`

// Maku is maku's wiring: where its files live, and its two HTTP clients.
type Maku struct {
	Dir    string       // config.json and token.json, both owner-only
	HC     *http.Client // the room list and the IdP: bounded
	Stream *http.Client // the WebSocket: bounded by the context, not a whole-exchange timeout
	In     io.Reader    // mcp's messages; nil is stdin
	Out    io.Writer
	Err    io.Writer // hints; nil is stderr

	// setup's seams; the zero values are the real home, working directory, PATH and exec.
	Home, Cwd string
	LookPath  func(string) (string, error)
	RunCmd    func(ctx context.Context, argv []string) error

	// Apply creates a run's claim (maku run); nil runs kubectl apply -f - with the manifest on stdin.
	Apply func(ctx context.Context, manifest []byte) error

	// Capture runs a command and returns its output (setup's OpenCode service check); nil runs it.
	Capture func(ctx context.Context, argv []string) (string, error)

	// Open opens a URL in the browser (demo app); nil runs xdg-open or open. DemoTimeout bounds the
	// wait for GitHub's callback; zero is five minutes. Tests set both.
	Open        func(ctx context.Context, url string)
	DemoTimeout time.Duration

	// Ask puts a yes/no question to the developer; nil asks on the terminal when In is one, else
	// nothing is asked. Tests set it.
	Ask func(prompt string) (bool, error)

	// install's seams: Digest reads an image's digest (nil: ghcr.io), Rand the generated keys (nil:
	// crypto/rand). Tests set both.
	Digest func(ctx context.Context, image, tag string) (string, error)
	Rand   io.Reader
	// RunFlow runs GitHub's App manifest flow (nil: f.Run): tests stand in for GitHub and the browser.
	RunFlow func(ctx context.Context, f githubapps.Flow, ms ...githubapps.AppManifest) ([]githubapps.App, error)

	// Kube is preflight's cluster from a kubeconfig and context (nil: client-go's loading rules), with
	// the context's namespace. Tests stand in for the cluster.
	Kube func(kubeconfig, kubecontext string) (maku.PreflightCluster, string, error)

	// GH is a GET of the GitHub API with the developer's gh (nil: gh api): an HTTP status and body,
	// or an error when gh could not ask. Tests stand in for GitHub; none reaches the real API.
	GH func(ctx context.Context, path string) (int, []byte, error)

	// RepoCluster is repo check's cluster from a kubeconfig and context (nil: client-go's loading
	// rules and a port-forward to the factory), with the context's namespace. Tests stand in for it.
	RepoCluster func(kubeconfig, kubecontext string) (repoCluster, string, error)

	// DBBootstrap prepares an external Postgres 16+ server for `maku db bootstrap` (nil: store.Bootstrap).
	// Tests stand in for the database.
	DBBootstrap func(ctx context.Context, adminURL string, opts store.BootstrapOptions) (store.BootstrapResult, error)

	// FileIssue, AddLabel, LabelIssue and IssueStarted are `maku start`'s gh seams (nil: maku.GH, maku.GHAddLabel,
	// maku.GHLabel, maku.GHIssueStarted).
	// Tests stand in for gh; none reaches GitHub.
	FileIssue  maku.IssueFiler
	AddLabel   maku.Labeler
	LabelIssue maku.Labeler
	// IssueStarted reads whether an issue has ever had factory/ready.
	IssueStarted func(ctx context.Context, repo string, issue int) (bool, error)
	// Approve posts the developer's approval of a head (maku approve); nil is maku.GHApprove.
	Approve func(ctx context.Context, repo string, pr int, head string) error

	// GHAuth is doctor's `gh auth status` (the real CLI sets maku.GHAuthStatus); nil skips the gh
	// check, so no test runs the developer's gh.
	GHAuth func(ctx context.Context) error
}

// RunMaku runs one maku command (SP2 §8): its files under maku.Dir; a pre-v0.30.0 CLI's directory
// (formerly `roomctl/`) is imported there once, and its egress goes through httpx.
func RunMaku(ctx context.Context, args []string, stdout io.Writer) error {
	return runMaku(ctx, args, stdout, os.Stderr)
}

// runMaku is RunMaku with its stderr injected. A failed import is a warning: the old CLI's files are a
// convenience, and a developer can always configure and log in again.
func runMaku(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	dir, err := maku.Dir()
	if err != nil {
		return err
	}
	if _, err := maku.ImportLegacy(filepath.Dir(dir), stderr); err != nil {
		_, _ = fmt.Fprintf(stderr, "maku: roomctl's config was not imported (%s): run maku configure and maku login if maku asks\n", maku.OneLine(err.Error()))
	}
	stream := httpx.NewStreaming(makuTimeout, nil) // a watch lasts as long as the developer wants it
	return Maku{Dir: dir, HC: httpx.New(makuTimeout, nil), Stream: stream, Out: stdout, Err: stderr,
		GHAuth: maku.GHAuthStatus}.Run(ctx, args)
}

// flags parses args with fs, flags anywhere among the positional arguments, as
// the usage writes them (`post <room> --queue <text>`).
func flags(fs *flag.FlagSet, args []string) ([]string, error) {
	fs.SetOutput(io.Discard)
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			usage, ok := commandHelp(strings.Fields(fs.Name()))
			if !ok {
				usage = everydayUsage()
			}
			return nil, fmt.Errorf("%s: %w\n%s", fs.Name(), err, usage)
		}
		if args = fs.Args(); len(args) == 0 {
			return pos, nil
		}
		pos, args = append(pos, args[0]), args[1:]
	}
}

// Run runs one command. A transport failure leaves it naming its cause and fix (#48).
func (r Maku) Run(ctx context.Context, args []string) error {
	return maku.Cause(r.run(ctx, args))
}

func (r Maku) run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("a command is required\n%s", everydayUsage())
	}
	cmd, args := args[0], args[1:]
	cfgPath, tokPath := filepath.Join(r.Dir, "config.json"), filepath.Join(r.Dir, "token.json")
	switch cmd {
	case "configure":
		return r.configure(ctx, cfgPath, args)
	case "skill":
		if len(args) > 0 && args[0] == "install" {
			return r.skill(args)
		}
	case "policy":
		return r.policy(ctx, args)
	case "config":
		return r.config(ctx, args)
	case "setup":
		return r.setup(ctx, args)
	case "demo":
		return r.demo(ctx, args)
	case "install":
		return r.install(ctx, args)
	case "db":
		return r.db(ctx, args)
	case "preflight":
		return r.preflight(ctx, args)
	case "drill":
		return r.drill(ctx, args)
	case "repo":
		return r.repo(ctx, args)
	case "completion":
		return r.completion(args)
	case "version", "--version":
		return r.version(args)
	case "help", "-h", "--help":
		return r.help(args)
	case "login", "token", "rooms", "projects", "project", "needs", "status", "why", "changes", "checkout", "resume", "coordination", "watch", "follow", "unfollow", "comment", "post", "queue", "cancel", "approve", "start", "retry", "answer", "split", "plan", "stages", "workflow", "routine", "teach", "skills", "learning", "fork", "run", "doctor", "mcp":
	default:
		return fmt.Errorf("unknown command %q\n%s", cmd, everydayUsage())
	}
	var cfg maku.Config
	if err := maku.LoadJSON(cfgPath, &cfg); err != nil {
		return errors.New("not configured: run maku configure --url https://rooms.<your private domain>")
	}
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("%s: %w: run maku configure again", cfgPath, err)
	}
	if cmd == "login" {
		if cfg.HumanMode == maku.HumanModeLocal {
			// A local broker has no IdP: naming the port-forward is the whole of the login.
			_, err := fmt.Fprintln(r.Out, "local broker; no login needed")
			return err
		}
		tok, err := maku.Login(ctx, r.HC, cfg, r.Out)
		if err != nil {
			return err
		}
		if err := maku.SaveToken(tokPath, tok); err != nil {
			return err
		}
		_, err = fmt.Fprintln(r.Out, "logged in; maku rooms lists the rooms you can read, maku doctor checks the setup")
		return err
	}
	if cmd == "doctor" {
		fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
		var client string
		fs.StringVar(&client, "client", "", "the coding client whose declared capabilities to report (claude-code, codex, ...)")
		if _, err := flags(fs, args); err != nil {
			return err
		}
		return r.runDoctor(ctx, cfg, tokPath, client, "")
	}
	if cmd == "mcp" {
		return r.mcp(ctx, cfg, tokPath, args)
	}
	c := maku.Client{URL: cfg.URL, HC: r.HC, Stream: r.Stream, Issuer: cfg.Issuer, Err: r.Err,
		Token: func(ctx context.Context) (string, error) { return maku.Token(ctx, r.HC, cfg, tokPath) }}
	switch cmd {
	case "token":
		if cfg.HumanMode == maku.HumanModeLocal {
			// A local broker takes no token: a script pointing at it sends none, and there is none to print.
			_, err := fmt.Fprintln(r.Out, "local broker: no token required")
			return err
		}
		// For scripts: the human's own JWT access token, never a stored secret (ruling TU).
		tok, err := c.Token(ctx)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(r.Out, tok)
		return err
	case "rooms":
		fs := flag.NewFlagSet("rooms", flag.ContinueOnError)
		var f maku.RoomFilter
		fs.StringVar(&f.Repo, "repo", "", "only this repository, owner/name")
		fs.StringVar(&f.Project, "project", "", "only the rooms of this project's issues: its id, owner/name#N or its umbrella issue's URL")
		fs.BoolVar(&f.Mine, "mine", false, "only the tasks of issues you filed or labelled, PRs you authored or review")
		fs.BoolVar(&f.NeedsMe, "needs-me", false, "only rooms with an approval you could decide, a task held on your room, or a PR waiting for your merge")
		fs.BoolVar(&f.Following, "following", false, "only rooms you follow, directly or through a followed project")
		fs.BoolVar(&f.JSON, "json", false, "print the broker's rows as is")
		fs.BoolVar(&f.All, "all", false, "the rooms that ended over a week ago too")
		format := fs.String("format", "", "md or text")
		pos, err := flags(fs, args)
		if err != nil || len(pos) != 0 {
			return fmt.Errorf("rooms [--repo owner/name] [--project <project>] [--mine] [--needs-me] [--following] [--all] [--format md|text] [--json]: %w", errors.Join(err, errors.New("no arguments")))
		}
		if err := projectFlag("rooms", f.Project); err != nil {
			return err
		}
		if f.Format, err = viewFormat(r.Out, *format); err != nil {
			return err
		}
		return c.Rooms(ctx, r.Out, f)
	case "projects":
		fs := flag.NewFlagSet("projects", flag.ContinueOnError)
		var f maku.ProjectsFilter
		fs.BoolVar(&f.Closed, "closed", false, "the closed projects too")
		fs.BoolVar(&f.JSON, "json", false, "print the broker's rows as is")
		format := fs.String("format", "", "md or text")
		pos, err := flags(fs, args)
		if err != nil || len(pos) != 0 {
			return fmt.Errorf("projects [--closed] [--format md|text] [--json]: %w", errors.Join(err, errors.New("no arguments")))
		}
		if f.Format, err = viewFormat(r.Out, *format); err != nil {
			return err
		}
		return c.Projects(ctx, r.Out, f)
	case "project":
		return r.project(ctx, c, args)
	case "needs":
		return r.needs(ctx, c, filepath.Join(r.Dir, "cursors.json"), args)
	case "stages":
		return r.stages(ctx, c, args)
	case "workflow":
		return r.workflow(ctx, c, args)
	case "routine":
		return r.routine(ctx, c, args)
	case "teach":
		return r.learningTeach(ctx, c, args)
	case "skills":
		return r.learningSkills(ctx, c, args)
	case "skill":
		return r.learningSkill(ctx, c, args)
	case "learning":
		return r.learning(ctx, c, args)
	case "status":
		return r.status(ctx, c, args)
	case "why":
		return r.why(ctx, c, args)
	case "changes":
		return r.changes(ctx, c, filepath.Join(r.Dir, "cursors.json"), args)
	case "checkout":
		return r.checkout(ctx, c, args)
	case "resume":
		return r.resume(ctx, c, args)
	case "coordination":
		return r.coordination(ctx, c, args)
	case "watch":
		fs := flag.NewFlagSet("watch", flag.ContinueOnError)
		tail := fs.Int("tail", 50, "events to show first")
		project := fs.String("project", "", "watch up to 20 open rooms of a project: its id, owner/name#N or its umbrella issue's URL")
		pos, err := flags(fs, args)
		if err != nil {
			return fmt.Errorf("watch [<room>] [--project <project>] [--tail N]: %w", err)
		}
		if *tail < 0 {
			return errors.New("watch: --tail must be 0 or more")
		}
		if *project != "" {
			if len(pos) != 0 {
				return errors.New("watch: pass either a room or --project, not both")
			}
			if err := projectFlag("watch", *project); err != nil {
				return err
			}
			return c.WatchProject(ctx, *project, *tail, r.Out)
		}
		if len(pos) != 1 {
			return errors.New("watch [<room>] [--project <project>] [--tail N]: one room or --project")
		}
		return c.Watch(ctx, pos[0], *tail, r.Out)
	case "follow":
		return r.subscription(ctx, c, true, args)
	case "unfollow":
		return r.subscription(ctx, c, false, args)
	case "comment":
		return r.comment(ctx, c, args)
	case "post":
		return r.post(ctx, c, args)
	case "queue":
		return r.queue(ctx, c, args)
	case "cancel":
		return r.cancel(ctx, c, args)
	case "approve":
		return r.approve(ctx, c, args)
	case "start":
		return r.start(ctx, c, args)
	case "retry":
		return r.retry(ctx, c, args)
	case "answer":
		return r.answer(ctx, c, args)
	case "split":
		return r.split(ctx, c, args)
	case "plan":
		return r.plan(ctx, c, args)
	case "run":
		return r.quickstartRun(ctx, cfg, c, args)
	}
	return r.fork(ctx, c, cfg.URL, args)
}

// configure saves the config. The URL alone is enough: whatever the flags leave empty is read from
// the broker, which serves the three values unauthenticated (#48).
func (r Maku) configure(ctx context.Context, path string, args []string) error {
	var cfg maku.Config
	fs := flag.NewFlagSet("configure", flag.ContinueOnError)
	fs.StringVar(&cfg.URL, "url", "", "https://rooms.<private domain>, or http://localhost:<port> for a local install")
	from := fs.String("from", "", "a rooms URL: take every value from the broker, whatever is stored")
	yes := fs.Bool("yes", false, "with --from: write without asking, and accept an issuer on another domain than the URL")
	fs.StringVar(&cfg.Issuer, "issuer", "", "the ZITADEL issuer URL (default: the broker's)")
	fs.StringVar(&cfg.ClientID, "client-id", "", "the maku client id (default: the broker's)")
	fs.StringVar(&cfg.ProjectID, "project-id", "", "the rooms project id (default: the broker's)")
	fs.StringVar(&cfg.FactoryLogin, "factory-login", "", "the factory App's GitHub login, trusted for public scoper comments")
	if _, err := flags(fs, args); err != nil {
		return err
	}
	if *from != "" {
		if cfg.URL != "" || cfg.Issuer != "" || cfg.ClientID != "" || cfg.ProjectID != "" {
			return errors.New("configure: --from takes every value from the broker: drop the other flags, or use --url to override one")
		}
		base, err := originOf(*from)
		if err != nil {
			return fmt.Errorf("configure: %w", err)
		}
		cfg.URL = base
	}
	// The issuer is kept as given: OIDC Discovery compares it byte for byte, and Auth0's ends in "/".
	cfg.URL = strings.TrimRight(cfg.URL, "/")
	// A plain-http broker is a local install's loopback listener: refused before any request unless it
	// is on this machine, whatever the answer would say (Discover enforces it too, for its callers).
	u, err := url.Parse(cfg.URL)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return fmt.Errorf("configure: url %q is not an http(s) URL: maku configure --url https://rooms.<your private domain>", cfg.URL)
	}
	if u.Scheme == "http" && !maku.LoopbackURL(u) {
		return fmt.Errorf("configure: url %q: a plain-http broker is only a local install's loopback listener "+
			"(http://localhost:<port>): use the https rooms URL", cfg.URL)
	}
	hc := r.HC
	if hc == nil {
		hc = httpx.New(makuTimeout, nil)
	}
	if cfg.Issuer == "" || cfg.ClientID == "" || cfg.ProjectID == "" {
		found, err := maku.Discover(ctx, hc, cfg.URL)
		if err != nil {
			return fmt.Errorf("configure: %w", err)
		}
		cfg.Issuer, cfg.ClientID, cfg.ProjectID = cmp.Or(cfg.Issuer, found.Issuer), cmp.Or(cfg.ClientID, found.ClientID), cmp.Or(cfg.ProjectID, found.ProjectID)
		cfg.FactoryLogin = cmp.Or(cfg.FactoryLogin, found.FactoryLogin)
		cfg.HumanMode = found.HumanMode
		cfg.Preset, cfg.TokenUse, cfg.Scopes, cfg.Audience = found.Preset, found.TokenUse, found.Scopes, found.Audience
	}
	// Any OIDC issuer (v4 D8): its device and token endpoints are where its discovery document says,
	// read once here and stored. The zitadel preset keeps ZITADEL's fixed paths.
	if cfg.HumanMode != maku.HumanModeLocal && cfg.EffectivePreset() == maku.PresetGeneric {
		d, err := authn.Discover(ctx, hc, cfg.Issuer)
		if err != nil {
			return fmt.Errorf("configure: the issuer %s: %w", maku.SafeText(cfg.Issuer), err)
		}
		if d.DeviceAuthorizationEndpoint == "" || d.TokenEndpoint == "" {
			return fmt.Errorf("configure: the issuer %s serves no device authorization endpoint: maku cannot sign in to it", maku.SafeText(cfg.Issuer))
		}
		if !authn.HTTPSEndpoint(d.DeviceAuthorizationEndpoint) || !authn.HTTPSEndpoint(d.TokenEndpoint) {
			return fmt.Errorf("configure: the issuer %s names a device or token endpoint that is not https", maku.SafeText(cfg.Issuer))
		}
		cfg.DeviceAuthURL, cfg.TokenURL = d.DeviceAuthorizationEndpoint, d.TokenEndpoint
	}
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("configure: %w", err)
	}
	if *from != "" {
		var old maku.Config
		_ = maku.LoadJSON(path, &old) // none yet is fine
		if err := r.ConfirmConfig(cfg, old, *yes); err != nil {
			return fmt.Errorf("configure: %w", err)
		}
	}
	if err := maku.SaveJSON(path, cfg); err != nil {
		return err
	}
	// A hint, on the hint stream: stdout stays what a script can read.
	hints := r.Err
	if hints == nil {
		hints = os.Stderr
	}
	next := "next: maku login"
	if cfg.HumanMode == maku.HumanModeLocal {
		next = "a local broker needs no login; next: maku rooms"
	}
	_, err = fmt.Fprintf(hints, "configured %s; %s\n", cfg.URL, next)
	return err
}

// ConfirmConfig shows what `configure --from` will write, and what it replaces, then decides: an
// issuer outside the URL's registrable domain is refused unless yes; a terminal is asked unless yes.
// The values come from the broker's answer, so the developer sees the two a hostile one would plant.
func (r Maku) ConfirmConfig(next, old maku.Config, yes bool) error {
	hints := r.Err
	if hints == nil {
		hints = os.Stderr
	}
	line := func(name, now, was string) {
		note := ""
		if was != "" && was != now {
			note = " (was " + maku.SafeText(was) + ")"
		}
		_, _ = fmt.Fprintf(hints, "  %-10s %s%s\n", name, maku.SafeText(now), note)
	}
	_, _ = fmt.Fprintln(hints, "maku configure --from will write:")
	line("url", next.URL, old.URL)
	line("issuer", next.Issuer, old.Issuer)
	line("client id", next.ClientID, old.ClientID)
	if next.EffectivePreset() == maku.PresetGeneric || old.EffectivePreset() == maku.PresetGeneric {
		// Any OIDC issuer (v4 D8): every value that steers the sign-in or the token's audience is
		// shown, so a broker cannot change one unseen.
		host := func(raw string) string {
			if u, err := url.Parse(raw); err == nil && u.Host != "" {
				return u.Host
			}
			return raw
		}
		line("preset", next.EffectivePreset(), old.Preset)
		line("token use", next.EffectiveTokenUse(), old.TokenUse)
		line("scopes", strings.Join(next.Scopes, " "), strings.Join(old.Scopes, " "))
		line("audience", next.Audience, old.Audience)
		line("device at", host(next.DeviceAuthURL), host(old.DeviceAuthURL))
		line("tokens at", host(next.TokenURL), host(old.TokenURL))
	} else {
		line("project id", next.ProjectID, old.ProjectID)
	}
	if !sameRegistrableDomain(next.URL, next.Issuer) {
		_, _ = fmt.Fprintf(hints, "warning: the issuer %s is not under the same domain as %s: a broker could point you at an identity provider of its own\n",
			maku.SafeText(next.Issuer), maku.SafeText(next.URL))
		if !yes {
			return errors.New("the issuer is on another domain than the URL: check it above, then pass --yes if it is yours")
		}
	}
	if yes {
		return nil
	}
	ask := r.asker()
	if ask == nil {
		return nil // a script: --yes is what it would pass, and the values are above
	}
	ok, err := ask("Write this configuration? [y/N] ")
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("not written: the configuration is unchanged")
	}
	return nil
}

// asker asks a yes/no question on the terminal, or is r.Ask; nil when stdin is no terminal.
func (r Maku) asker() func(string) (bool, error) {
	if r.Ask != nil {
		return r.Ask
	}
	in := r.In
	if in == nil {
		in = os.Stdin
	}
	f, ok := in.(*os.File)
	if !ok || !term.IsTerminal(int(f.Fd())) { //nolint:gosec // a file descriptor fits an int
		return nil
	}
	hints := r.Err
	if hints == nil {
		hints = os.Stderr
	}
	return func(prompt string) (bool, error) {
		_, _ = fmt.Fprint(hints, prompt)
		line, err := bufio.NewReader(io.LimitReader(f, 64)).ReadString('\n')
		if err != nil && line == "" {
			return false, err
		}
		return strings.EqualFold(strings.TrimSpace(line), "y"), nil
	}
}

// sameRegistrableDomain is whether two URLs' hosts share a registrable domain (rooms.ogenki.io and
// auth.ogenki.io do). A host with none (an address, localhost) matches only itself.
func sameRegistrableDomain(a, b string) bool {
	host := func(raw string) string {
		u, err := url.Parse(raw)
		if err != nil {
			return ""
		}
		return strings.ToLower(u.Hostname())
	}
	ha, hb := host(a), host(b)
	if ha == "" || hb == "" {
		return false
	}
	if ha == hb {
		return true
	}
	da, errA := publicsuffix.EffectiveTLDPlusOne(ha)
	db, errB := publicsuffix.EffectiveTLDPlusOne(hb)
	return errA == nil && errB == nil && da == db
}

// originOf is the https origin of a rooms URL: the room list's or a room page's address both name
// the broker. A plain-http URL would carry the token in clear.
func originOf(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", fmt.Errorf("--from %q is not an https URL: maku configure --from https://rooms.<your private domain>", raw)
	}
	return "https://" + u.Host, nil
}

// mcp relays the broker's MCP server on stdio until the client closes it: one token source for
// every request, so a refresh happens once (factory interfaces F2).
func (r Maku) mcp(ctx context.Context, cfg maku.Config, tokPath string, args []string) error {
	advanced := false
	for _, a := range args {
		if a != "--advanced" {
			return fmt.Errorf("mcp: unknown argument %q\n%s", a, makuUsage)
		}
		advanced = true
	}
	in := r.In
	if in == nil {
		in = os.Stdin
	}
	hints := r.Err
	if hints == nil {
		hints = os.Stderr
	}
	relay := &maku.Relay{URL: cfg.URL, HC: r.HC, Token: maku.SharedToken(r.HC, cfg, tokPath), Dir: r.Dir, Advanced: advanced,
		Log: slog.New(slog.NewTextHandler(hints, nil))}
	if cfg.HumanMode != maku.HumanModeLocal { // a local broker takes no token: there is no sign-in
		relay.Login = &maku.DeviceLogin{HC: r.HC, Config: cfg, TokenPath: tokPath}
	}
	return relay.Serve(ctx, in, r.Out)
}

// skill installs the maku-handoff Agent Skill; it needs no configuration or login.
func (r Maku) skill(args []string) error {
	fs := flag.NewFlagSet("skill install", flag.ContinueOnError)
	dir := fs.String("dir", filepath.Join(".agents", "skills"), "where the skills live in the repo")
	pos, err := flags(fs, args)
	if err != nil || len(pos) != 1 || pos[0] != "install" {
		return fmt.Errorf("skill install [--dir .agents/skills]: %w", errors.Join(err, errors.New("the install subcommand")))
	}
	paths, err := skill.Install(*dir, version.Version)
	if err != nil {
		return err
	}
	for _, p := range paths {
		if _, err := fmt.Fprintln(r.Out, p); err != nil {
			return err
		}
	}
	return nil
}

// homeAndCwd is the home directory and the working directory, the process's when not set.
func (r Maku) homeAndCwd() (home, cwd string, err error) {
	if home, cwd = r.Home, r.Cwd; home == "" {
		if home, err = os.UserHomeDir(); err != nil {
			return "", "", err
		}
	}
	if cwd == "" {
		if cwd, err = os.Getwd(); err != nil {
			return "", "", err
		}
	}
	return home, cwd, nil
}

// skillDirs is where the doctor looks: under home, and under the repository top, as setup writes
// them. Outside a repository the project scope is skipped.
func (r Maku) skillDirs(ctx context.Context) ([]maku.SkillDir, error) {
	home, cwd, err := r.homeAndCwd()
	if err != nil {
		return nil, err
	}
	top, err := repoTop(ctx, cwd)
	if err != nil {
		top = ""
	}
	return maku.SkillDirs(home, top), nil
}

// repoTop is the top of the repository holding dir: --project files belong to the repository,
// whatever subdirectory the developer is in.
func repoTop(ctx context.Context, dir string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "--show-toplevel")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("--project needs a git repository: %s is not inside one (run setup from the repository, or drop --project for a user-level setup)", dir)
	}
	return strings.TrimSpace(string(out)), nil
}

// runDoctor runs the checks; setupSkillDir is the skill directory a setup just wrote ("" for a bare
// doctor), so only that copy can fail it.
func (r Maku) runDoctor(ctx context.Context, cfg maku.Config, tokPath, client, setupSkillDir string) error {
	dirs, err := r.skillDirs(ctx)
	if err != nil {
		return err
	}
	home, cwd, herr := r.homeAndCwd()
	if herr != nil {
		return herr
	}
	top, terr := repoTop(ctx, cwd)
	if terr != nil {
		top = "" // outside a repository: no project-scoped entry to check
	}
	hc := r.HC
	if hc == nil {
		hc = httpx.New(makuTimeout, nil)
	}
	d := maku.Doctor{Config: cfg, HC: hc, TokenPath: tokPath,
		SkillDirs: dirs, Version: version.Version, SetupSkillDir: setupSkillDir,
		OpenCodeConfigs: maku.OpenCodeConfigs(home), ServiceStart: opencodeServiceStart(ctx),
		LegacyMCP: maku.LegacyEntries(home, top),
		Caps:      maku.CapsStore{Path: maku.CapsPath(r.Dir)}, Client: client,
		Home: home, Dir: top, GHAuth: r.GHAuth}
	if a, ok := maku.AgentForClient(client); ok {
		d.Agent = &a
	}
	return d.Run(ctx, r.Out)
}

func doctorClient(caps maku.CapsStore, agent string) string {
	return maku.DoctorClient(caps, agent)
}

func (r Maku) promptRoomsURL() (string, error) {
	in := r.In
	if in == nil {
		in = os.Stdin
	}
	if _, err := fmt.Fprint(r.Out, "Rooms URL (https://rooms.<your private domain>): "); err != nil {
		return "", err
	}
	line, err := bufio.NewReader(io.LimitReader(in, 1024)).ReadString('\n')
	if err != nil && line == "" {
		return "", errors.New("not configured: enter the rooms URL, or run maku configure --url https://rooms.<your private domain>")
	}
	raw := strings.TrimSpace(line)
	if raw == "" {
		return "", errors.New("not configured: enter the rooms URL, or run maku configure --url https://rooms.<your private domain>")
	}
	if u, perr := url.Parse(raw); perr == nil && u.Host != "" && (u.Scheme == "https" || u.Scheme == "http") {
		return u.Scheme + "://" + u.Host, nil
	}
	return raw, nil
}

// setup runs configure (asking for the rooms URL when there is no config), login, the registration
// and doctor --client, skipping what is already done; --print writes nothing.
func (r Maku) setup(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("setup", flag.ContinueOnError)
	advanced := fs.Bool("advanced", false, "register maku mcp --advanced")
	relay := fs.Bool("relay", false, "register maku mcp even where the client can connect to the broker itself")
	project := fs.Bool("project", false, "register and install in this repository, not for the user")
	dry := fs.Bool("print", false, "print what setup would do, and write nothing")
	restart := fs.Bool("restart-service", false, "opencode: restart its background service if it runs, without asking")
	pos, err := flags(fs, args)
	if err != nil || len(pos) != 1 {
		return fmt.Errorf("setup <claude|opencode|codex|gemini|cursor|copilot> [--advanced] [--relay] [--project] [--print] [--restart-service]: %w", errors.Join(err, errors.New("one client")))
	}
	agent, err := maku.LookupAgent(pos[0])
	if err != nil {
		return err
	}
	s := maku.Setup{Agent: agent, Advanced: *advanced, Relay: *relay, Project: *project, Print: *dry, Home: r.Home, Dir: r.Cwd, Version: version.Version,
		LookPath: r.LookPath, Run: r.RunCmd, Out: r.Out, Capture: r.Capture, Ask: r.asker(), RestartService: *restart,
		XDGConfigHome: os.Getenv("XDG_CONFIG_HOME")}
	if s.Capture == nil {
		s.Capture = func(ctx context.Context, argv []string) (string, error) {
			out, err := exec.CommandContext(ctx, argv[0], argv[1:]...).Output() //nolint:gosec // argv is opencode service status
			return string(out), err
		}
	}
	if s.LookPath == nil {
		s.LookPath = exec.LookPath
	}
	if s.Run == nil {
		s.Run = func(ctx context.Context, argv []string) error {
			cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // argv[0] is one of six fixed CLI names
			// The output rides in the error: setup reads "already exists" from it.
			out, err := cmd.CombinedOutput()
			if err != nil {
				return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
			}
			return nil
		}
	}
	if s.Home, s.Dir, err = r.homeAndCwd(); err != nil {
		return err
	}
	if s.Project {
		if s.Dir, err = repoTop(ctx, s.Dir); err != nil {
			return err
		}
	}
	s.Cmd = maku.SetupCmd(s.LookPath, os.Executable)
	cfgPath, tokPath := filepath.Join(r.Dir, "config.json"), filepath.Join(r.Dir, "token.json")
	var cfg maku.Config
	loaded := maku.LoadJSON(cfgPath, &cfg) == nil && cfg.Validate() == nil
	if loaded {
		s.MCPURL, s.MCPClientID = cfg.MCPURL, cfg.MCPClientID
	}
	if s.Print {
		return s.Do(ctx)
	}
	if !loaded {
		rawURL, perr := r.promptRoomsURL()
		if perr != nil {
			return perr
		}
		if err := r.configure(ctx, cfgPath, []string{"--url", rawURL}); err != nil {
			return err
		}
		if err := maku.LoadJSON(cfgPath, &cfg); err != nil {
			return err
		}
		s.MCPURL, s.MCPClientID = cfg.MCPURL, cfg.MCPClientID
	}
	hc := r.HC
	if hc == nil {
		hc = httpx.New(makuTimeout, nil)
	}
	if cfg.HumanMode != maku.HumanModeLocal {
		if _, err := maku.Token(ctx, hc, cfg, tokPath); err != nil {
			tok, lerr := maku.Login(ctx, hc, cfg, r.Out)
			if lerr != nil {
				return lerr
			}
			if err := maku.SaveToken(tokPath, tok); err != nil {
				return err
			}
		}
	}
	if err := s.Do(ctx); err != nil {
		return err
	}
	return r.runDoctor(ctx, cfg, tokPath, doctorClient(maku.CapsStore{Path: maku.CapsPath(r.Dir)}, pos[0]), s.SkillPath())
}

// status prints where a room stands; --json is the broker's body unchanged.
func (r Maku) status(ctx context.Context, c maku.Client, args []string) error {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print the broker's summary/v1 as is")
	cursor := fs.String("after", "0", "only notes after this cursor: the summary's seq:N, or N")
	format := fs.String("format", "", "md or text")
	pos, err := flags(fs, args)
	// The summary prints its cursor as seq:N, so the next call can pass it back as is.
	after, aerr := strconv.ParseInt(strings.TrimPrefix(*cursor, "seq:"), 10, 64)
	if err != nil || len(pos) != 1 || aerr != nil || after < 0 {
		return fmt.Errorf("status <room> [--json] [--after seq:N] [--format md|text]: %w", errors.Join(err, errors.New("one room, and a cursor of seq:N or N")))
	}
	f, err := viewFormat(r.Out, *format)
	if err != nil {
		return err
	}
	raw, err := c.Summary(ctx, pos[0], after)
	if err != nil {
		return err
	}
	if *asJSON {
		_, err = fmt.Fprintln(r.Out, string(raw))
		return err
	}
	var sum summary.Summary
	if err := json.Unmarshal(raw, &sum); err != nil {
		return fmt.Errorf("status: the broker's answer: %w", err)
	}
	// CD11: the brief's head leads, then the card it summarises (maku_views.go).
	if head := r.briefHead(ctx, c, pos[0]); head != "" {
		if _, err := fmt.Fprintf(r.Out, "%s\n\n", head); err != nil {
			return err
		}
	}
	if err := roomview.Card(r.Out, sum, roomview.Options{Format: f, Now: time.Now(), Rooms: roomsBase(sum, c.URL)}); err != nil {
		return err
	}
	// The card has no cursor: status prints it last, so --after can take it back.
	_, err = fmt.Fprintf(r.Out, "cursor: %s\n", maku.OneLine(sum.Cursor))
	return err
}

const needsUsage = "needs [--since RFC3339] [--room id] [--repo owner/name] [--project <project>] [--team] [--format md|text] [--json]"

// needsCursor is cursors.json's entry for `maku needs`. The list spans rooms, so one entry holds the whole
// list's cursor (cursors.go's room field is the entry's name).
const needsCursor = "needs"

// needs prints what needs the developer across the rooms they may read, rendered by roomview.Needs — the
// same derivation and the same view the route, the tool and the panel read (CD21, CD28), so the CLI cannot
// disagree with them about the order or a sentence. Without --since the cursor the last call stored answers,
// and each call stores the one it returns; the list decides nothing: every action is a link.
func (r Maku) needs(ctx context.Context, c maku.Client, cursorsPath string, args []string) error {
	fs := flag.NewFlagSet("needs", flag.ContinueOnError)
	since := fs.String("since", "", "only what moved after this instant, RFC 3339 (default: where your last call ended)")
	room := fs.String("room", "", "only this room's needs")
	repo := fs.String("repo", "", "only this repository's needs, owner/name")
	project := fs.String("project", "", "only what waits in this project's rooms: its id, owner/name#N or its umbrella issue's URL")
	team := fs.Bool("team", false, "also list open teammate needs you can unblock")
	format := fs.String("format", "", "md or text")
	asJSON := fs.Bool("json", false, "print the broker's answer as is")
	pos, err := flags(fs, args)
	if err != nil || len(pos) != 0 {
		return fmt.Errorf("%s: %w", needsUsage, errors.Join(err, errors.New("no arguments")))
	}
	f, err := viewFormat(r.Out, *format)
	if err != nil {
		return err
	}
	if err := projectFlag("needs", *project); err != nil {
		return err
	}
	// Review Focus 3: a `since` that is not an instant is refused here, naming the format the answer's own
	// cursor has, before any request — never read as everything, and never as nothing.
	if *since != "" && !validSince(*since) {
		return fmt.Errorf("--since %q is not an RFC 3339 instant, as the cursor of your last call is: %s", *since, needsUsage)
	}
	store := maku.Cursors{Path: cursorsPath}
	if *since == "" {
		// The file is a convenience, never a source of truth (cursors.go): a stored cursor that no longer
		// holds an instant reads as none, rather than sending a `since` the route would refuse.
		if stored := store.Get(needsCursor); validSince(stored) {
			*since = stored
		}
	}
	scope := ""
	if *team {
		scope = "team"
	}
	page, err := c.Needs(ctx, maku.NeedsFilter{Since: *since, Room: *room, Repo: *repo, Project: *project, Scope: scope})
	if err != nil {
		return err
	}
	if *asJSON {
		if _, err := fmt.Fprintln(r.Out, string(page.Raw())); err != nil {
			return err
		}
	} else {
		// The list was cut at since (validated above): an empty page means nothing new, not nothing open.
		cut, _ := time.Parse(time.RFC3339, *since)
		if err := roomview.NeedsWithTeam(r.Out, summary.Inbox(page.Items), summary.Inbox(page.TeamItems), page.Unread,
			roomview.Options{Format: f, Now: time.Now(), Rooms: c.URL, Since: cut}); err != nil {
			return err
		}
	}
	if page.Cursor != "" {
		return store.Put(needsCursor, page.Cursor)
	}
	return nil
}

// project prints one project's consolidated view (project/v1), or its raw JSON with --json.
func (r Maku) project(ctx context.Context, c maku.Client, args []string) error {
	fs := flag.NewFlagSet("project", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print the broker's project/v1 body as is")
	format := fs.String("format", "", "md or text")
	pos, err := flags(fs, args)
	if err != nil || len(pos) != 1 {
		return fmt.Errorf("project <project> [--format md|text] [--json]: %w", errors.Join(err, errors.New("one project")))
	}
	if _, err := projectwire.ParseSelector(pos[0]); err != nil {
		return fmt.Errorf("project: %q is not a project's id, owner/name#N or its umbrella issue's URL (maku projects lists them)", maku.SafeText(pos[0]))
	}
	f, err := viewFormat(r.Out, *format)
	if err != nil {
		return err
	}
	return c.ProjectDetail(ctx, r.Out, pos[0], maku.ProjectDetailFilter{Format: f, JSON: *asJSON})
}

// subscription handles `maku follow` and `maku unfollow` on a room or project, auto-resolving an
// 8-character id (room first, falling back to project on 404) unless --project is passed or the
// target is an umbrella issue ref/URL.
func (r Maku) subscription(ctx context.Context, c maku.Client, follow bool, args []string) error {
	cmd := "unfollow"
	if follow {
		cmd = "follow"
	}
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	isProject := fs.Bool("project", false, "treat target as a project (id, owner/name#N or umbrella issue URL)")
	pos, err := flags(fs, args)
	if err != nil || len(pos) != 1 {
		return fmt.Errorf("%s [--project] <target>: %w", cmd, errors.Join(err, errors.New("one room or project")))
	}
	target := strings.TrimSpace(pos[0])
	act := func(kind, id string) error {
		if follow {
			return c.FollowTarget(ctx, kind, id)
		}
		return c.Unfollow(ctx, kind, id)
	}
	done := func(kind, id string) error {
		verb := "unfollowed"
		if follow {
			verb = "following"
		}
		_, err := fmt.Fprintf(r.Out, "%s %s %s\n", verb, kind, maku.SafeText(id))
		return err
	}
	if *isProject {
		if _, err := projectwire.ParseSelector(target); err != nil {
			return fmt.Errorf("%s: %q is not a project's id, owner/name#N or its umbrella issue's URL (maku projects lists them)", cmd, maku.SafeText(target))
		}
		id, err := c.ResolveProjectID(ctx, target)
		if err != nil {
			return err
		}
		if err := act(maku.TargetProject, id); err != nil {
			return err
		}
		return done(maku.TargetProject, id)
	}
	if sel, err := projectwire.ParseSelector(target); err == nil && sel.ID == "" {
		id, err := c.ResolveProjectID(ctx, target)
		if err != nil {
			return err
		}
		if err := act(maku.TargetProject, id); err != nil {
			return err
		}
		return done(maku.TargetProject, id)
	}
	if !envelope.ValidID(target) {
		return fmt.Errorf("%s: %q is not a room id, project id, owner/name#N or umbrella issue URL", cmd, maku.SafeText(target))
	}
	err = act(maku.TargetRoom, target)
	if err == nil {
		return done(maku.TargetRoom, target)
	}
	if !errors.Is(err, maku.ErrNotFound) {
		return err
	}
	err = act(maku.TargetProject, target)
	if err == nil {
		return done(maku.TargetProject, target)
	}
	if errors.Is(err, maku.ErrNotFound) {
		return fmt.Errorf("%s: no such room or project %s (or you cannot read it)", cmd, maku.SafeText(target))
	}
	return err
}

// validSince reports whether s is an instant as an answer's cursor is, RFC 3339.
func validSince(s string) bool {
	_, err := time.Parse(time.RFC3339, s)
	return err == nil
}

// roomsBase is the base of the room links the card may print: the broker's PublicURL, which the
// summary's own URL ends with ("/r/<room>"), else the URL maku is configured with. A broker
// reached by another name (a port-forward) still gets its links.
func roomsBase(s summary.Summary, configured string) string {
	if base, ok := strings.CutSuffix(s.URL, "/r/"+s.Room); ok && s.Room != "" && strings.HasPrefix(base, "https://") {
		return base
	}
	return configured
}

// textFormat is TextColor when w is a terminal and NO_COLOR is unset, else Text.
func textFormat(w io.Writer) roomview.Format {
	f, ok := w.(*os.File)
	if !ok || os.Getenv("NO_COLOR") != "" {
		return roomview.Text
	}
	if fi, err := f.Stat(); err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		return roomview.Text
	}
	return roomview.TextColor
}

// comment appends a human-only team_comment to a room's Team discussion (D4, D15).
func (r Maku) comment(ctx context.Context, c maku.Client, args []string) error {
	fs := flag.NewFlagSet("comment", flag.ContinueOnError)
	pos, err := flags(fs, args)
	if err != nil || len(pos) < 2 {
		return fmt.Errorf("comment <room> <text>: %w", errors.Join(err, errors.New("a room and a text")))
	}
	text := strings.Join(pos[1:], " ")
	if strings.TrimSpace(text) == "" {
		return errors.New("comment <room> <text>: text is required")
	}
	ctx, cancel := context.WithTimeout(ctx, actTimeout)
	defer cancel()
	f, err := c.Comment(ctx, pos[0], text)
	if err != nil {
		return err
	}
	if f.Rejected != "" {
		return fmt.Errorf("rejected: %s", maku.Explain(f.Rejected))
	}
	_, err = fmt.Fprintln(r.Out, "seq", f.Seq)
	return err
}

// post chats, or queues a message for the next run's brief: never steering.
func (r Maku) post(ctx context.Context, c maku.Client, args []string) error {
	fs := flag.NewFlagSet("post", flag.ContinueOnError)
	queue := fs.Bool("queue", false, "queue it for the next run's brief instead of chatting")
	pos, err := flags(fs, args)
	if err != nil || len(pos) < 2 {
		return fmt.Errorf("post <room> [--queue] <text>: %w", errors.Join(err, errors.New("a room and a text")))
	}
	delivery := "none"
	if *queue {
		delivery = "queued"
	}
	ctx, cancel := context.WithTimeout(ctx, actTimeout)
	defer cancel()
	f, err := c.Act(ctx, pos[0], map[string]any{"kind": "message", "delivery": delivery, "text": strings.Join(pos[1:], " ")})
	if err != nil {
		return err
	}
	if f.Rejected != "" {
		return fmt.Errorf("rejected: %s", maku.Explain(f.Rejected))
	}
	_, err = fmt.Fprintln(r.Out, "seq", f.Seq)
	return err
}

// queue lists, edits, or withdraws queued notes waiting for a room's next run (D8).
func (r Maku) queue(ctx context.Context, c maku.Client, args []string) error {
	const usage = "queue ls <room> | queue edit <room> <ref> <text> | queue rm <room> <ref>"
	if len(args) == 0 {
		return errors.New(usage)
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "ls":
		fs := flag.NewFlagSet("queue ls", flag.ContinueOnError)
		asJSON := fs.Bool("json", false, "print queued notes as JSON")
		pos, err := flags(fs, rest)
		if err != nil || len(pos) != 1 {
			return fmt.Errorf("queue ls <room> [--json]: %w", errors.Join(err, errors.New("one room")))
		}
		raw, err := c.Summary(ctx, pos[0], 0)
		if err != nil {
			return err
		}
		var s summary.Summary
		if err := json.Unmarshal(raw, &s); err != nil {
			return fmt.Errorf("queue ls: %w", err)
		}
		if *asJSON {
			items := s.Queued.Items
			if items == nil {
				items = []summary.QueuedNote{}
			}
			enc := json.NewEncoder(r.Out)
			return enc.Encode(map[string]any{"room": pos[0], "untrusted": true, "items": items})
		}
		if len(s.Queued.Items) == 0 {
			_, err := fmt.Fprintln(r.Out, "no queued notes")
			return err
		}
		for _, q := range s.Queued.Items {
			if _, err := fmt.Fprintf(r.Out, "#%d\t%s\t%s\n", q.Ref, maku.SafeText(q.Author), maku.SafeText(q.Text)); err != nil {
				return err
			}
		}
		return nil
	case "edit":
		fs := flag.NewFlagSet("queue edit", flag.ContinueOnError)
		pos, err := flags(fs, rest)
		if err != nil || len(pos) < 3 {
			return fmt.Errorf("queue edit <room> <ref> <text>: %w", errors.Join(err, errors.New("a room, ref and text")))
		}
		ref, err := strconv.ParseInt(pos[1], 10, 64)
		if err != nil || ref < 1 {
			return fmt.Errorf("queue edit: invalid ref %q", pos[1])
		}
		actx, cancel := context.WithTimeout(ctx, actTimeout)
		defer cancel()
		f, err := c.Act(actx, pos[0], map[string]any{"kind": "replace_queued", "ref": ref, "text": strings.Join(pos[2:], " ")})
		if err != nil {
			return err
		}
		if f.Rejected != "" {
			return fmt.Errorf("rejected: %s", maku.Explain(f.Rejected))
		}
		_, err = fmt.Fprintln(r.Out, "seq", f.Seq)
		return err
	case "rm":
		fs := flag.NewFlagSet("queue rm", flag.ContinueOnError)
		pos, err := flags(fs, rest)
		if err != nil || len(pos) != 2 {
			return fmt.Errorf("queue rm <room> <ref>: %w", errors.Join(err, errors.New("a room and ref")))
		}
		ref, err := strconv.ParseInt(pos[1], 10, 64)
		if err != nil || ref < 1 {
			return fmt.Errorf("queue rm: invalid ref %q", pos[1])
		}
		actx, cancel := context.WithTimeout(ctx, actTimeout)
		defer cancel()
		f, err := c.Act(actx, pos[0], map[string]any{"kind": "remove_queued", "ref": ref})
		if err != nil {
			return err
		}
		if f.Rejected != "" {
			return fmt.Errorf("rejected: %s", maku.Explain(f.Rejected))
		}
		_, err = fmt.Fprintln(r.Out, "removed", ref)
		return err
	default:
		return fmt.Errorf("unknown queue subcommand %q (%s)", sub, usage)
	}
}

// cancel stops the task the room is (#644), or with --discard discards it: the room page's Cancel and
// Discard. The factory decides who may: the task's owner or a maintainer, with write on its repository.
func (r Maku) cancel(ctx context.Context, c maku.Client, args []string) error {
	fs := flag.NewFlagSet("cancel", flag.ContinueOnError)
	discard := fs.Bool("discard", false, "also close the pull request, delete the agent/<task> branch and close the issue as not planned")
	pos, err := flags(fs, args)
	if err != nil || len(pos) != 1 {
		return fmt.Errorf("cancel <task> [--discard]: %w", errors.Join(err, errors.New("one task")))
	}
	ctx, cancel := context.WithTimeout(ctx, actTimeout)
	defer cancel()
	action := map[string]any{"kind": "cancel"}
	if *discard {
		action["discard"] = true
	}
	f, err := c.Act(ctx, pos[0], action)
	if err != nil {
		return err
	}
	if f.Rejected != "" {
		return fmt.Errorf("rejected: %s", maku.Explain(f.Rejected))
	}
	out := pos[0] + ": cancelled; its runs stop and its room ends\n"
	if *discard {
		out = pos[0] + ": discarded; its runs stop, its pull request closes, its agent/" + pos[0] + " branch is deleted and its issue " +
			"closed as not planned (a GitHub App cannot delete an issue: a repository admin can)\n"
	}
	_, err = io.WriteString(r.Out, maku.SafeText(out))
	return err
}

// start plans a request through the broker's /api/handoffs routes, prints the workflow card and
// issue draft, asks "File and start? [y/N] ", and files + labels with the developer's gh on yes.
func (r Maku) start(ctx context.Context, c maku.Client, args []string) error {
	fs := flag.NewFlagSet("start", flag.ContinueOnError)
	plan := fs.String("plan", "", "stored handoff plan id to confirm and start without planning again")
	repo := fs.String("repository", "", "target repository, owner/name")
	project := fs.String("project", "", "file the issues under this project: its id, owner/name#N or its umbrella issue's URL")
	workflow := fs.String("workflow", "", "workflow name to pin (maintainers only)")
	planFirst := fs.Bool("plan-first", false, "ask for a plan to approve before implementation starts")
	pos, err := flags(fs, args)
	if err != nil {
		return fmt.Errorf(`start [--plan <id> | --repository owner/name "<request>"] [--project <project>] [--workflow <name>] [--plan-first]: %w`, err)
	}
	planID := strings.TrimSpace(*plan)
	requestText := strings.TrimSpace(strings.Join(pos, " "))
	if planID != "" && requestText != "" {
		return errors.New("start: --plan cannot be combined with a request sentence")
	}
	if planID == "" && requestText == "" {
		return fmt.Errorf(`start [--plan <id> | --repository owner/name "<request>"] [--project <project>] [--workflow <name>] [--plan-first]: a request sentence or --plan is required`)
	}
	if *repo != "" && !maku.ValidRepository(*repo) {
		return fmt.Errorf("start: --repository %q is not owner/name", maku.SafeText(*repo))
	}
	if err := projectFlag("start", *project); err != nil {
		return err
	}

	if planID == "" {
		h, err := c.Handoff(ctx, maku.HandoffRequest{Text: requestText, Repository: *repo, Project: *project})
		if err != nil {
			return err
		}
		if !h.Ready && h.Question != nil {
			_, _ = fmt.Fprintf(r.Out, "Question: %s\n", maku.SafeText(h.Question.Text))
			if h.Question.Recommended != "" {
				_, _ = fmt.Fprintf(r.Out, "Recommended: %s\n", maku.SafeText(h.Question.Recommended))
			}
			ans := ""
			if r.In != nil {
				hints := r.Err
				if hints == nil {
					hints = os.Stderr
				}
				_, _ = fmt.Fprint(hints, "Answer (Enter to accept recommended): ")
				line, _ := bufio.NewReader(io.LimitReader(r.In, 4096)).ReadString('\n')
				ans = strings.TrimSpace(line)
			}
			if ans != "" {
				h, err = c.Handoff(ctx, maku.HandoffRequest{ID: h.ID, Answer: ans})
			} else {
				h, err = c.Handoff(ctx, maku.HandoffRequest{ID: h.ID, AcceptRest: true})
			}
			if err != nil {
				return err
			}
		}
		planID = h.ID
	}

	var checkReq maku.HandoffCheckRequest
	if wf := strings.TrimSpace(*workflow); wf != "" {
		checkReq.Workflow = &wf
	}
	if *planFirst {
		pf := "plan-first"
		checkReq.Outcome = &pf
	}
	checked, err := c.HandoffCheck(ctx, planID, checkReq)
	if err != nil {
		var href *maku.HandoffRefusal
		if checkReq.Workflow != nil && errors.As(err, &href) && href.Reason == "not_maintainer" {
			_, _ = fmt.Fprintln(r.Out, maku.SafeText(href.Error()))
			checkReq.Workflow = nil
			checked, err = c.HandoffCheck(ctx, planID, checkReq)
		}
		if err != nil {
			return err
		}
	}

	card, outcomeNote := maku.HandoffCard(checked)
	if err := roomview.WorkflowCardText(r.Out, card, roomview.Options{Format: textFormat(r.Out)}); err != nil {
		return err
	}
	if outcomeNote != "" {
		_, _ = fmt.Fprintln(r.Out, maku.SafeText(outcomeNote))
	}
	if tip := maku.HandoffTip(checked); tip != "" {
		_, _ = fmt.Fprintln(r.Out, tip)
	}
	repoName := checked.Repository
	if repoName == "" {
		repoName = card.Repository
	}
	issues := maku.HandoffIssues(checked)
	filed, err := r.filedBefore(ctx, checked, repoName, issues)
	if err != nil {
		return err
	}
	question := "File and start? [y/N] "
	switch n := maku.HandoffPlanIssues(checked); {
	case len(filed) == len(issues):
		return r.startFiled(ctx, checked, planID, repoName, filed)
	case len(filed) > 0:
		question = "File the rest and start? [y/N] "
	case len(issues) > 1:
		_, _ = fmt.Fprintf(r.Out, "\nThe plan holds %d issues: this files all %d, in order.\n", n, n)
	case n > 1:
		_, _ = fmt.Fprintf(r.Out, "\nThe plan holds %d issues: this files the first.\n", n)
	}
	for _, is := range issues {
		if !slices.ContainsFunc(filed, func(f maku.FiledIssue) bool { return f.Index == is.Index }) {
			_, _ = fmt.Fprintf(r.Out, "\n%s\n\n%s\n", maku.SafeText(is.Title), maku.SafeText(is.Body))
		}
	}

	if p := checked.Project; p != nil {
		_, _ = fmt.Fprintf(r.Out, "\nProject: %s (%s): each issue is linked under it once filed.\n", maku.SafeText(p.Title), p.Ref())
	}

	if ok, err := r.confirmStart(question); err != nil || !ok {
		return err
	}
	filed, untold, err := r.fileMissing(ctx, c, planID, repoName, issues, filed)
	var urls []string
	for _, f := range filed {
		if !f.Before {
			urls = append(urls, f.URL)
		}
	}
	if len(issues) > 1 {
		for _, u := range urls {
			_, _ = fmt.Fprintf(r.Out, "Filed %s\n", maku.SafeText(u))
		}
	}
	again := startAgainHint(planID)
	if untold != "" { // another start would file an issue twice
		_, _ = fmt.Fprintln(r.Out, maku.SafeText(untold))
		again = ""
	}
	r.linkToProject(ctx, c, planID, checked.Project, repoName, urls)
	switch {
	case err != nil && len(issues) == 1:
		return fmt.Errorf("start: %w", err)
	case err != nil:
		return fmt.Errorf("start: filed %d of %d issues: %w%s", len(filed), len(issues), err, again)
	}
	return r.labelFiled(ctx, checked, again, repoName, filed)
}

// startAgainHint ends the error of a start that stopped in the middle.
func startAgainHint(planID string) string { return " (run maku start --plan " + planID + " to go on)" }

// filedBefore are those of issues that an earlier start of the plan filed, with whether each one is
// started, and says so.
func (r Maku) filedBefore(ctx context.Context, checked maku.HandoffCheckResponse, repo string, issues []maku.HandoffIssue) ([]maku.FiledIssue, error) {
	filed := maku.HandoffFiled(checked, issues)
	if len(filed) == 0 {
		return nil, nil
	}
	started := r.IssueStarted
	if started == nil {
		started = maku.GHIssueStarted
	}
	urls := make([]string, len(filed))
	for i, f := range filed {
		var err error
		if filed[i].Started, err = started(ctx, repo, f.Issue); err != nil {
			return nil, fmt.Errorf("start: read #%d: %w", f.Issue, err)
		}
		urls[i] = f.URL
	}
	_, _ = fmt.Fprintf(r.Out, "\nFiled already: %s\n", maku.SafeText(strings.Join(urls, ", ")))
	return filed, nil
}

// startFiled starts what is left of a plan whose every issue is filed: the ones that never had factory/ready.
func (r Maku) startFiled(ctx context.Context, checked maku.HandoffCheckResponse, planID, repo string, filed []maku.FiledIssue) error {
	if !slices.ContainsFunc(filed, func(f maku.FiledIssue) bool { return !f.Started }) {
		_, err := fmt.Fprintln(r.Out, "This plan is filed and started already.")
		return err
	}
	if checked.CanStart {
		if ok, err := r.confirmStart("Start what is not started yet? [y/N] "); err != nil || !ok {
			return err
		}
	}
	return r.labelFiled(ctx, checked, startAgainHint(planID), repo, filed)
}

// confirmStart asks the developer before anything is written to GitHub.
func (r Maku) confirmStart(question string) (bool, error) {
	ask := r.asker()
	if ask == nil {
		return false, errors.New("start: a terminal is required to confirm filing; nothing was filed")
	}
	ok, err := ask(question)
	if err == nil && !ok {
		_, err = fmt.Fprintln(r.Out, "Nothing filed.")
	}
	return ok, err
}

// fileMissing files those of issues that before lacks with the developer's gh, and tells the broker each
// one. untold is what to say when the broker could not keep one: the first, for all.
func (r Maku) fileMissing(ctx context.Context, c maku.Client, planID, repo string, issues []maku.HandoffIssue, before []maku.FiledIssue) (filed []maku.FiledIssue, untold string, err error) {
	file := r.FileIssue
	if file == nil {
		file = maku.GH
	}
	filed, err = maku.FileInOrder(ctx, repo, issues, before, file, func(f maku.FiledIssue) {
		if terr := c.HandoffTold(ctx, planID, f.Index, f.Issue); terr != nil && untold == "" {
			untold = fmt.Sprintf("Maku could not record #%d (%v): do not start this plan again, it would be filed twice.", f.Issue, terr)
		}
	})
	return filed, untold, err
}

// labelFiled labels each filed issue that is not started, factory/ready last, when the developer may start
// the factory. A label that fails stops it, and again is how its error says to go on.
func (r Maku) labelFiled(ctx context.Context, checked maku.HandoffCheckResponse, again, repo string, filed []maku.FiledIssue) error {
	first := maku.SafeText(filed[0].URL)
	if !checked.CanStart {
		why := maku.SafeText(maku.StartWhy(checked.CanStartWhy))
		if len(filed) == 1 {
			prefix := "Filed"
			if filed[0].Before {
				prefix = "Already filed"
			}
			_, err := fmt.Fprintf(r.Out, "%s %s (not started: %s)\n", prefix, first, why)
			return err
		}
		_, err := fmt.Fprintf(r.Out, "Not started: %s\n", why)
		return err
	}
	add, ready := r.AddLabel, r.LabelIssue
	if add == nil {
		add = maku.GHAddLabel
	}
	if ready == nil {
		ready = maku.GHLabel
	}
	for i, f := range filed {
		if f.Started {
			continue
		}
		if f.Issue <= 0 {
			return fmt.Errorf("start: filed %s without labels: not an issue of %s", maku.SafeText(f.URL), repo)
		}
		for _, label := range maku.HandoffLabelsFor(checked, i) {
			if err := add(ctx, repo, f.Issue, label); err != nil {
				return fmt.Errorf("start: filed %s without label %s: %w%s", maku.SafeText(f.URL), label, err, again)
			}
		}
		if err := ready(ctx, repo, f.Issue, "factory/ready"); err != nil {
			return fmt.Errorf("start: filed %s without factory/ready: %w%s", maku.SafeText(f.URL), err, again)
		}
	}
	if len(filed) == 1 {
		did := "Filed and started"
		if filed[0].Before {
			did = "Started"
		}
		_, err := fmt.Fprintf(r.Out, "%s %s\n", did, first)
		return err
	}
	_, err := fmt.Fprintf(r.Out, "Started %d issues\n", len(filed))
	return err
}

// projectFlag refuses a --project value that is none of a project's three spellings, before any
// request: the broker would answer it with an empty list, which reads as a quiet project.
func projectFlag(cmd, v string) error {
	if v == "" {
		return nil
	}
	if _, err := projectwire.ParseSelector(v); err != nil {
		return fmt.Errorf("%s: --project %q is not a project's id, owner/name#N or its umbrella issue's URL (maku projects lists them)", cmd, maku.SafeText(v))
	}
	return nil
}

// linkToProject asks the broker to show the issues gh just filed under the handoff's project,
// and prints each one's link. With no project it does nothing. An issue stays filed whatever the
// answer: a broker that cannot be reached reads as not linked.
func (r Maku) linkToProject(ctx context.Context, c maku.Client, id string, project *maku.HandoffProject, repo string, urls []string) {
	if project == nil || len(urls) == 0 {
		return
	}
	numbers := make([]int, 0, len(urls))
	for _, u := range urls {
		if n, err := maku.IssueNumber(u, repo); err == nil {
			numbers = append(numbers, n)
		}
	}
	var links maku.HandoffLinks
	if len(numbers) > 0 {
		links, _ = c.HandoffLink(ctx, id, numbers) // an error leaves every issue reading as not linked
	}
	for _, u := range urls {
		n, _ := maku.IssueNumber(u, repo)
		r.printProjectLink(project, u, links.Link(n))
	}
}

// printProjectLink says whether one filed issue is linked under project, and how to link it by
// hand when it is not. With no project it prints nothing.
func (r Maku) printProjectLink(project *maku.HandoffProject, issueURL, link string) {
	if project == nil {
		return
	}
	if link == maku.ProjectLinked {
		_, _ = fmt.Fprintf(r.Out, "Linked %s under %s\n", maku.SafeText(issueURL), project.Ref())
		return
	}
	_, _ = fmt.Fprintf(r.Out, "Not linked (%s): add %s as a sub-issue of %s by hand\n", maku.ProjectLinkFailed,
		maku.SafeText(issueURL), maku.SafeText(project.URL))
}

// retry queues a fresh run of an escalated task, or with --deeper steps it up once (WR4).
func (r Maku) retry(ctx context.Context, c maku.Client, args []string) error {
	fs := flag.NewFlagSet("retry", flag.ContinueOnError)
	deeper := fs.Bool("deeper", false, "step the task up once to the next workflow on its ladder")
	pos, err := flags(fs, args)
	if err != nil || len(pos) != 1 {
		return fmt.Errorf("retry <task> [--deeper]: %w", errors.Join(err, errors.New("one task")))
	}
	ctx, cancel := context.WithTimeout(ctx, actTimeout)
	defer cancel()
	action := map[string]any{"kind": "retry"}
	if *deeper {
		action["deeper"] = true
	}
	f, err := c.Act(ctx, pos[0], action)
	if err != nil {
		return err
	}
	if f.Rejected != "" {
		return fmt.Errorf("rejected: %s", maku.Explain(f.Rejected))
	}
	if *deeper {
		var res struct {
			Workflow        string `json:"workflow"`
			CeilingMicroUSD int64  `json:"ceilingMicroUSD"`
		}
		if len(f.Result) > 0 {
			_ = json.Unmarshal(f.Result, &res)
		}
		line := pos[0] + ": running again deeper, on the same branch and pull request\n"
		if res.Workflow != "" {
			if res.CeilingMicroUSD > 0 {
				line = fmt.Sprintf("%s: running again under %s (up to %s), on the same branch and pull request\n",
					pos[0], res.Workflow, roomview.Dollars(float64(res.CeilingMicroUSD)/1e6))
			} else {
				line = fmt.Sprintf("%s: running again under %s, on the same branch and pull request\n",
					pos[0], res.Workflow)
			}
		}
		_, err = io.WriteString(r.Out, maku.SafeText(line))
		return err
	}
	_, err = io.WriteString(r.Out, maku.SafeText(pos[0]+": queued for another run\n"))
	return err
}

// answer replies to a task's open scoper question with a single-line answer (phase G3). The
// one-line rule is checked locally before sending, matching AppendDecision; the factory writes
// the decision into the issue's ## Decisions section and restarts the task for a maintainer.
func (r Maku) answer(ctx context.Context, c maku.Client, args []string) error {
	pos, err := flags(flag.NewFlagSet("answer", flag.ContinueOnError), args)
	if err != nil || len(pos) < 2 {
		return fmt.Errorf("answer <task> \"<one line>\": %w", errors.Join(err, errors.New("a task and a one-line answer")))
	}
	text, err := maku.ValidateAnswer(strings.Join(pos[1:], " "))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, actTimeout)
	defer cancel()
	f, err := c.Act(ctx, pos[0], map[string]any{"kind": "answer", "text": text})
	if err != nil {
		return err
	}
	if f.Rejected != "" {
		return fmt.Errorf("rejected: %s", maku.Explain(f.Rejected))
	}
	var res struct {
		Result string `json:"result"`
	}
	if len(f.Result) > 0 {
		_ = json.Unmarshal(f.Result, &res)
	}
	line := pos[0] + ": answered; the decision is on the issue and the task is restarting\n"
	if res.Result == "answered" {
		line = pos[0] + ": answered; the decision is on the issue and a maintainer restarts the task\n"
	}
	_, err = io.WriteString(r.Out, maku.SafeText(line))
	return err
}

// split accepts or declines a task's proposed split (phase G3).
func (r Maku) split(ctx context.Context, c maku.Client, args []string) error {
	pos, err := flags(flag.NewFlagSet("split", flag.ContinueOnError), args)
	if err != nil || len(pos) != 2 || (pos[0] != "accept" && pos[0] != "decline") {
		return fmt.Errorf("split accept|decline <task>: %w", errors.Join(err, errors.New("accept or decline and one task")))
	}
	decision, task := pos[0], pos[1]
	ctx, cancel := context.WithTimeout(ctx, actTimeout)
	defer cancel()
	f, err := c.Act(ctx, task, map[string]any{"kind": "split", "decision": decision})
	if err != nil {
		return err
	}
	if f.Rejected != "" {
		return fmt.Errorf("rejected: %s", maku.Explain(f.Rejected))
	}
	line := task + ": split accepted; its parts open one at a time, charged to you\n"
	if decision == "decline" {
		line = task + ": split declined; the task is queued to run whole\n"
	}
	_, err = io.WriteString(r.Out, maku.SafeText(line))
	return err
}

// plan approves, splits, or asks for a one-line revision of a task's proposed plan (phase G3).
func (r Maku) plan(ctx context.Context, c maku.Client, args []string) error {
	pos, err := flags(flag.NewFlagSet("plan", flag.ContinueOnError), args)
	if err != nil || len(pos) < 2 {
		return fmt.Errorf("plan approve|split <task> | plan revise <task> \"<one comment>\": %w",
			errors.Join(err, errors.New("a decision and a task")))
	}
	decision, task := pos[0], pos[1]
	action := map[string]any{"kind": "plan", "decision": decision}
	switch decision {
	case "approve", "split":
		if len(pos) != 2 {
			return fmt.Errorf("plan %s <task>: expected one task", decision)
		}
	case "revise":
		if len(pos) < 3 {
			return errors.New("plan revise <task> \"<one comment>\": a task and a one-line comment are required")
		}
		note, err := maku.ValidateAnswer(strings.Join(pos[2:], " "))
		if err != nil {
			return err
		}
		action["note"] = note
	default:
		return fmt.Errorf("plan: unknown decision %q (expected approve, revise or split)", decision)
	}
	ctx, cancel := context.WithTimeout(ctx, actTimeout)
	defer cancel()
	f, err := c.Act(ctx, task, action)
	if err != nil {
		return err
	}
	if f.Rejected != "" {
		return fmt.Errorf("rejected: %s", maku.Explain(f.Rejected))
	}
	var line string
	switch decision {
	case "approve":
		line = task + ": plan approved; implementation is queued\n"
	case "split":
		line = task + ": plan split; its parts open one at a time\n"
	case "revise":
		line = task + ": revision requested; the planner runs once more with your comment\n"
	}
	_, err = io.WriteString(r.Out, maku.SafeText(line))
	return err
}

// fork asks for a room of the developer's own from events 1..at, and a run in it with --role.
func (r Maku) fork(ctx context.Context, c maku.Client, base string, args []string) error {
	fs := flag.NewFlagSet("fork", flag.ContinueOnError)
	at := fs.Int64("at", 0, "the last seq to copy")
	role := fs.String("role", "", "request a run in the new room: implementer, reviewer or triager")
	pr := fs.String("pr", "", "the reviewer's pull request")
	egress := fs.String("egress", "", "extra egress allow-lists for that run: pypi,npm,golang,crates")
	note := fs.String("note", "", "why you fork")
	approvals := fs.String("approvals", "", "attended (the default): the fork asks before risky actions; unattended keeps an unattended source's policy")
	pos, err := flags(fs, args)
	if err == nil && *approvals != "" && *approvals != "attended" && *approvals != "unattended" {
		err = errors.New("--approvals is attended or unattended")
	}
	if err != nil || len(pos) != 1 || *at < 1 {
		return fmt.Errorf("fork <room> --at SEQ: %w", errors.Join(err, errors.New("one room and a seq of 1 or more")))
	}
	action := map[string]any{"kind": "fork", "seq": *at}
	for k, v := range map[string]string{"role": *role, "prUrl": *pr, "note": *note, "approvals": *approvals} {
		if v != "" {
			action[k] = v
		}
	}
	if *egress != "" {
		action["egressProfiles"] = strings.Split(*egress, ",")
	}
	ctx, cancel := context.WithTimeout(ctx, actTimeout)
	defer cancel()
	f, err := c.Act(ctx, pos[0], action)
	if err != nil {
		return err
	}
	if f.Rejected != "" {
		return fmt.Errorf("rejected: %s", maku.Explain(f.Rejected))
	}
	var res struct {
		RoomID   string          `json:"roomId"`
		Run      json.RawMessage `json:"run"`
		RunError string          `json:"runError"`
	}
	if err := json.Unmarshal(f.Result, &res); err != nil {
		return fmt.Errorf("fork: the broker's answer: %w", err)
	}
	out := fmt.Sprintf("forked into %s: %s/r/%s\n", res.RoomID, base, res.RoomID)
	if res.RunError != "" {
		out += "its run was not started: " + maku.Explain(res.RunError) + "\n"
	}
	if claim, err := json.MarshalIndent(res.Run, "", "  "); err == nil && len(res.Run) > 0 && string(res.Run) != "null" {
		out += "# Before SP3 the owner creates the run (C3): kubectl create -f - with\n" + string(claim) + "\n"
	}
	_, err = io.WriteString(r.Out, maku.SafeText(out))
	return err
}

// checkout makes the worktree of a room's branch. The repository and the pull request come from the
// room's row. The files that run code are confirmed with y/N on a terminal, and refused without one.
func (r Maku) checkout(ctx context.Context, c maku.Client, args []string) error {
	pos, err := flags(flag.NewFlagSet("checkout", flag.ContinueOnError), args)
	if err != nil || len(pos) != 1 {
		return fmt.Errorf("checkout <room>: %w", errors.Join(err, errors.New("one room")))
	}
	rows, _, err := c.RoomRows(ctx, maku.RoomFilter{All: true})
	if err != nil {
		return err
	}
	i := slices.IndexFunc(rows, func(row roomview.Row) bool { return row.ID == pos[0] })
	if i < 0 {
		return fmt.Errorf("checkout: %s is not one of the rooms you can read: maku rooms --all", maku.SafeText(pos[0]))
	}
	dir := r.Cwd
	if dir == "" {
		if dir, err = os.Getwd(); err != nil {
			return err
		}
	}
	hints := r.Err
	if hints == nil {
		hints = os.Stderr
	}
	in := r.In
	if in == nil {
		in = os.Stdin
	}
	co := maku.Checkout{Workspace: dir, Room: pos[0], Repository: rows[i].Repository, PR: rows[i].PR}
	co.Confirm = terminalConfirm(in, hints, "agent/"+pos[0], "Create the worktree?")
	got, err := co.Run(ctx)
	var refusal *maku.CheckoutRefusal
	if errors.As(err, &refusal) {
		return fmt.Errorf("checkout: %s", maku.SafeText(refusal.Error()))
	}
	if err != nil {
		return err
	}
	note := "created"
	if got.Reused {
		note = "already there"
	}
	_, _ = fmt.Fprintf(hints, "%s: %s%s\n", got.Branch, note, map[bool]string{true: ", " + got.PR, false: ""}[got.PR != ""])
	_, err = fmt.Fprintln(r.Out, got.Path)
	return err
}

// resume takes a room home locally (D13–D15): checks out agent/<room>, writes the fenced brief
// pack under <git-dir>/maku/resume/<room>/ (plus TRANSCRIPT.md with --transcript), records the
// takeover in the room without moving the driver token, and prints the next command or opens
// --agent claude|opencode in the worktree.
func (r Maku) resume(ctx context.Context, c maku.Client, args []string) error {
	fs := flag.NewFlagSet("resume", flag.ContinueOnError)
	local := fs.Bool("local", false, "resume the room locally in a git worktree beside this repository")
	transcript := fs.Bool("transcript", false, "include the last 200 room events as a fenced TRANSCRIPT.md")
	agent := fs.String("agent", "", "open a local agent in the worktree (claude or opencode)")
	pos, err := flags(fs, args)
	if err != nil || len(pos) != 1 || !*local {
		return fmt.Errorf("resume --local <room> [--transcript] [--agent claude|opencode]: %w",
			errors.Join(err, errors.New("--local and one room are required")))
	}
	if !maku.ValidResumeAgent(*agent) {
		return fmt.Errorf("resume: unsupported --agent %s (use claude or opencode)", maku.SafeText(*agent))
	}
	dir := r.Cwd
	if dir == "" {
		if dir, err = os.Getwd(); err != nil {
			return err
		}
	}
	hints := r.Err
	if hints == nil {
		hints = os.Stderr
	}
	in := r.In
	if in == nil {
		in = os.Stdin
	}
	res := maku.Resume{
		Client:     c,
		Workspace:  dir,
		Room:       pos[0],
		Transcript: *transcript,
		Agent:      *agent,
		Confirm:    terminalConfirm(in, hints, "agent/"+pos[0], "Create the worktree?"),
	}
	got, err := res.Run(ctx)
	var refusal *maku.CheckoutRefusal
	if errors.As(err, &refusal) {
		return fmt.Errorf("resume: %s", maku.SafeText(refusal.Error()))
	}
	if err != nil {
		return err
	}
	note := "created"
	if got.Reused {
		note = "already there"
	}
	_, _ = fmt.Fprintf(hints, "%s at %s: %s\n", got.Branch, got.ShortHead, note)
	_, _ = fmt.Fprintf(hints, "pack: %s\n", maku.SafeText(got.PackDir))
	if *agent == "" && got.NextCommand != "" {
		_, _ = fmt.Fprintf(hints, "next: %s\n", maku.SafeText(got.NextCommand))
	}
	_, err = fmt.Fprintln(r.Out, got.Path)
	return err
}

// terminalConfirm asks y/N about the files that run code, on a terminal only: nil, and so a
// refusal, when in is not one.
func terminalConfirm(in io.Reader, hints io.Writer, what, question string) func(context.Context, []string, int) (bool, error) {
	f, ok := in.(*os.File)
	if !ok || !term.IsTerminal(int(f.Fd())) { //nolint:gosec // a file descriptor fits an int
		return nil
	}
	return func(_ context.Context, files []string, more int) (bool, error) {
		_, _ = fmt.Fprintf(hints, "%s changes files that run code on your machine:\n  %s\n%s [y/N] ", what, strings.Join(maku.CodeSpans(files, more), "\n  "), question)
		line, err := bufio.NewReader(io.LimitReader(f, 64)).ReadString('\n')
		if err != nil && line == "" {
			return false, err
		}
		return strings.EqualFold(strings.TrimSpace(line), "y"), nil
	}
}

// coordination is maku coordination checkout (v4 MR14): the parent's checkout document from the
// broker, then every child's detached worktree at its exact commit.
func (r Maku) coordination(ctx context.Context, c maku.Client, args []string) error {
	if len(args) == 0 || args[0] != "checkout" {
		return fmt.Errorf("coordination checkout <parent> [--workspace owner/name=path]...\n%s", makuUsage)
	}
	fs := flag.NewFlagSet("coordination checkout", flag.ContinueOnError)
	workspaces := map[string]string{}
	fs.Func("workspace", "owner/name=path: the clone of a non-primary repository", func(v string) error {
		repo, path, ok := strings.Cut(v, "=")
		if !ok || path == "" || !maku.ValidRepository(repo) {
			return errors.New("--workspace is owner/name=path")
		}
		if _, dup := workspaces[repo]; dup {
			return fmt.Errorf("--workspace %s is given twice", maku.SafeText(repo))
		}
		workspaces[repo] = path
		return nil
	})
	pos, err := flags(fs, args[1:])
	if err != nil || len(pos) != 1 {
		return fmt.Errorf("coordination checkout <parent>: %w", errors.Join(err, errors.New("one parent")))
	}
	doc, err := c.CoordinationCheckout(ctx, pos[0])
	if err != nil {
		return err
	}
	dir := r.Cwd
	if dir == "" {
		if dir, err = os.Getwd(); err != nil {
			return err
		}
	}
	hints := r.Err
	if hints == nil {
		hints = os.Stderr
	}
	in := r.In
	if in == nil {
		in = os.Stdin
	}
	co := maku.CoordinationCheckout{Workspace: dir, Workspaces: workspaces, Document: doc,
		Confirm: terminalConfirm(in, hints, "the coordination family", "Create its worktrees?")}
	got, err := co.Run(ctx)
	var refusal *maku.CheckoutRefusal
	if errors.As(err, &refusal) {
		return fmt.Errorf("coordination checkout: %s", maku.SafeText(refusal.Error()))
	}
	if err != nil {
		return err
	}
	for _, w := range got.Children {
		note := "created"
		if w.Reused {
			note = "already there"
		}
		_, _ = fmt.Fprintf(hints, "%s (%s) at %s: %s, %s\n", maku.SafeText(w.ChildID), maku.SafeText(w.Repository), w.SHA[:12], note, maku.SafeText(w.Path))
	}
	_, err = fmt.Fprintln(r.Out, maku.SafeText(got.ManifestPath))
	return err
}

func (r Maku) stages(ctx context.Context, c maku.Client, args []string) error {
	fs := flag.NewFlagSet("stages", flag.ContinueOnError)
	var repo, class, by string
	var last int
	var asJSON bool
	fs.StringVar(&repo, "repository", "", "repository, owner/name")
	fs.StringVar(&class, "class", "", "only this class")
	fs.StringVar(&by, "by", "class", "group by class or model")
	fs.IntVar(&last, "last", 0, "newest ended tasks to fold (default 500, max 500)")
	fs.BoolVar(&asJSON, "json", false, "print the report JSON as is")
	pos, err := flags(fs, args)
	if err != nil || len(pos) != 0 {
		return fmt.Errorf("stages [--repository owner/name] [--class c] [--by class|model] [--last N] [--json]: %w", errors.Join(err, errors.New("no arguments")))
	}
	if repo == "" {
		return errors.New("stages: --repository owner/name is required")
	}
	if by != "class" && by != "model" {
		return fmt.Errorf("stages: --by is class or model, not %q", by)
	}
	ctx, cancel := context.WithTimeout(ctx, makuTimeout)
	defer cancel()
	rep, err := c.Stages(ctx, repo, class, last)
	if err != nil {
		return err
	}
	if asJSON {
		enc := json.NewEncoder(r.Out)
		enc.SetIndent("", "  ")
		return enc.Encode(rep)
	}
	if _, err := fmt.Fprintf(r.Out, "%s · %d tasks (%d merged)\n", maku.SafeText(rep.Repository), rep.Tasks, rep.Merged); err != nil {
		return err
	}
	if len(rep.MergesByPath) > 0 {
		parts := make([]string, 0, len(rep.MergesByPath))
		for _, p := range slices.Sorted(maps.Keys(rep.MergesByPath)) {
			parts = append(parts, fmt.Sprintf("%s %d", maku.SafeText(p), rep.MergesByPath[p]))
		}
		if _, err := fmt.Fprintf(r.Out, "merges by path: %s\n", strings.Join(parts, " · ")); err != nil {
			return err
		}
	}
	if rep.USD > 0 {
		if _, err := fmt.Fprintf(r.Out, "unmerged spend: %s of %s (%.0f%%)\n", roomview.Dollars(rep.UnmergedUSD),
			roomview.Dollars(rep.USD), 100*rep.UnmergedUSD/rep.USD); err != nil {
			return err
		}
	}
	if by == "model" {
		for _, m := range rep.Models {
			per := "—"
			if m.USDPerMerged > 0 {
				per = roomview.Dollars(m.USDPerMerged)
			}
			if _, err := fmt.Fprintf(r.Out, "\nmodel %s · %d tasks (%d merged) · %s · %s per merged\n",
				maku.SafeText(m.Model), m.Tasks, m.Merged, roomview.Dollars(m.USD), per); err != nil {
				return err
			}
			if err := r.stageTable(m.Stages); err != nil {
				return err
			}
		}
		return nil
	}
	for _, cl := range rep.Classes {
		typical := "—"
		if cl.TypicalUSD > 0 {
			typical = roomview.Dollars(cl.TypicalUSD)
		}
		p90 := "—"
		if cl.P90USD > 0 {
			p90 = roomview.Dollars(cl.P90USD)
		}
		if _, err := fmt.Fprintf(r.Out, "\nclass %s · %d tasks (%d merged) · typical %s · p90 %s\n",
			maku.SafeText(cl.Class), cl.Tasks, cl.Merged, typical, p90); err != nil {
			return err
		}
		if err := r.stageTable(cl.Stages); err != nil {
			return err
		}
	}
	return nil
}

// stageTable prints stages' tasks, spend and effects, nothing when there are none.
func (r Maku) stageTable(sts []stages.StageReport) error {
	if len(sts) == 0 {
		return nil
	}
	if _, err := fmt.Fprintln(r.Out, "STAGE       TASKS   USD       EFFECTS"); err != nil {
		return err
	}
	for _, st := range sts {
		var keys []string
		for k := range st.Effects {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		var effs []string
		for _, k := range keys {
			effs = append(effs, fmt.Sprintf("%s=%d", maku.SafeText(k), st.Effects[k]))
		}
		effStr := strings.Join(effs, ", ")
		if effStr == "" {
			effStr = "—"
		}
		if _, err := fmt.Fprintf(r.Out, "%-11s %-7d %-9s %s\n",
			maku.SafeText(st.Stage), st.Tasks, roomview.Dollars(st.USD), effStr); err != nil {
			return err
		}
	}
	return nil
}

func (r Maku) workflow(ctx context.Context, c maku.Client, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: maku workflow dry-run <name> [--file definition.yaml] [--repository owner/name] [--last 20] [--json]")
	}
	switch args[0] {
	case "dry-run":
		return r.workflowDryRun(ctx, c, args[1:])
	default:
		return fmt.Errorf("workflow: unknown subcommand %q (expected dry-run)", args[0])
	}
}

func (r Maku) workflowDryRun(ctx context.Context, c maku.Client, args []string) error {
	fs := flag.NewFlagSet("workflow dry-run", flag.ContinueOnError)
	var filePath, repo string
	var last int
	var asJSON bool
	fs.StringVar(&filePath, "file", "", "candidate workflow definition YAML file (validated and compiled by the factory, never stored)")
	fs.StringVar(&repo, "repository", "", "only tasks of this repository, owner/name")
	fs.IntVar(&last, "last", stages.DefaultDryRunLast, "newest ended tasks to simulate (default 20)")
	fs.BoolVar(&asJSON, "json", false, "print the dry-run JSON as is")
	pos, err := flags(fs, args)
	if err != nil || len(pos) != 1 {
		return fmt.Errorf("workflow dry-run <name> [--file definition.yaml] [--repository owner/name] [--last 20] [--json]: %w", errors.Join(err, errors.New("one workflow name")))
	}
	if last <= 0 {
		return errors.New("workflow dry-run: --last must be positive")
	}
	req := stages.DryRunRequest{
		Workflow:   pos[0],
		Repository: repo,
		Last:       last,
	}
	if filePath != "" {
		raw, rerr := os.ReadFile(filePath) //nolint:gosec // explicit --file path passed by the CLI user
		if rerr != nil {
			return fmt.Errorf("workflow dry-run: %w", rerr)
		}
		req.Definition = string(raw)
	}
	ctx, cancel := context.WithTimeout(ctx, makuTimeout)
	defer cancel()
	res, err := c.WorkflowDryRun(ctx, req)
	if err != nil {
		return err
	}
	if asJSON {
		enc := json.NewEncoder(r.Out)
		enc.SetIndent("", "  ")
		return enc.Encode(res)
	}
	return formatDryRun(r.Out, res)
}

func formatDryRun(w io.Writer, res stages.DryRunResult) error {
	if res.Tasks == 0 {
		_, err := fmt.Fprintln(w, "0 tasks: no ended tasks to dry-run")
		return err
	}
	ranHeader := "RAN"
	sharedWf := ""
	for i, row := range res.Rows {
		if i == 0 {
			sharedWf = row.RanWorkflow
		} else if row.RanWorkflow != sharedWf {
			sharedWf = ""
			break
		}
	}
	if sharedWf != "" {
		ranHeader = fmt.Sprintf("RAN (%s)", maku.SafeText(sharedWf))
	}
	wouldHeader := fmt.Sprintf("WOULD RUN (%s)", maku.SafeText(res.Workflow))

	type line struct {
		task, class, ran, would, cost, est string
	}
	rows := make([]line, len(res.Rows))
	wTask, wClass, wRan, wWould, wCost := len("TASK"), len("CLASS"), len(ranHeader), len(wouldHeader), len("COST")
	for i, row := range res.Rows {
		ranStr := strings.Join(row.Ran, " → ")
		if ranStr == "" {
			ranStr = "—"
		}
		wouldStr := strings.Join(row.WouldRun, " → ")
		if wouldStr == "" {
			wouldStr = "—"
		}
		estStr := "?"
		if !row.Unknown && row.EstimateUSD != nil {
			estStr = roomview.Dollars(*row.EstimateUSD)
		}
		l := line{
			task:  maku.SafeText(row.Task),
			class: maku.SafeText(row.Class),
			ran:   maku.SafeText(ranStr),
			would: maku.SafeText(wouldStr),
			cost:  roomview.Dollars(row.CostUSD),
			est:   estStr,
		}
		rows[i] = l
		wTask = max(wTask, len(l.task))
		wClass = max(wClass, len(l.class))
		wRan = max(wRan, len([]rune(l.ran)))
		wWould = max(wWould, len([]rune(l.would)))
		wCost = max(wCost, len(l.cost))
	}
	pad := func(s string, width int) string {
		n := len([]rune(s))
		if n >= width {
			return s
		}
		return s + strings.Repeat(" ", width-n)
	}
	if _, err := fmt.Fprintf(w, "%s  %s  %s  %s  %s  ESTIMATE\n",
		pad("TASK", wTask), pad("CLASS", wClass), pad(ranHeader, wRan), pad(wouldHeader, wWould), pad("COST", wCost)); err != nil {
		return err
	}
	for _, l := range rows {
		if _, err := fmt.Fprintf(w, "%s  %s  %s  %s  %s  %s\n",
			pad(l.task, wTask), pad(l.class, wClass), pad(l.ran, wRan), pad(l.would, wWould), pad(l.cost, wCost), l.est); err != nil {
			return err
		}
	}
	wf := maku.SafeText(res.Workflow)
	switch {
	case res.UnknownCount == 0:
		_, err := fmt.Fprintf(w, "%d tasks: %s as run · about %s under %s · %d of %d estimates use a class median\n",
			res.Tasks, roomview.Dollars(res.ActualUSD), roomview.Dollars(res.EstimatedUSD), wf, res.MedianUsed, res.Tasks)
		return err
	case res.EstimatedOf == 0:
		_, err := fmt.Fprintf(w, "%d tasks: %s as run · ? under %s · %d of %d unknown\n",
			res.Tasks, roomview.Dollars(res.ActualUSD), wf, res.UnknownCount, res.Tasks)
		return err
	default:
		_, err := fmt.Fprintf(w, "%d tasks: %s as run · about %s under %s (%d of %d estimated; %d unknown) · %d of %d estimates use a class median\n",
			res.Tasks, roomview.Dollars(res.ActualUSD), roomview.Dollars(res.EstimatedUSD), wf,
			res.EstimatedOf, res.Tasks, res.UnknownCount, res.MedianUsed, res.EstimatedOf)
		return err
	}
}

// opencodeServiceStart is when OpenCode's background service started, read from its process
// (`ps -o lstart`); false when none runs or ps cannot say.
func opencodeServiceStart(ctx context.Context) func() (time.Time, bool) {
	return func() (time.Time, bool) {
		out, err := exec.CommandContext(ctx, "pgrep", "-f", `(^|/)opencode(\.exe)? serve --service$`).Output()
		pid := strings.Fields(string(out))
		if err != nil || len(pid) == 0 {
			return time.Time{}, false
		}
		ls, err := exec.CommandContext(ctx, "ps", "-o", "lstart=", "-p", pid[0]).Output() //nolint:gosec // a pid pgrep printed
		if err != nil {
			return time.Time{}, false
		}
		t, err := time.ParseInLocation("Mon Jan _2 15:04:05 2006", strings.Join(strings.Fields(string(ls)), " "), time.Local)
		return t, err == nil
	}
}

func (r Maku) version(args []string) error {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	pos, err := flags(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 0 {
		usage, _ := commandHelp([]string{"version"})
		return fmt.Errorf("version: unexpected arguments %q\n%s", strings.Join(pos, " "), usage)
	}
	_, err = fmt.Fprintln(r.Out, strings.TrimSpace(version.Version))
	return err
}
