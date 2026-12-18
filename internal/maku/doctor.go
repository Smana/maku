// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/httpx"
	"github.com/Smana/maku/internal/maku/skill"
	"github.com/Smana/maku/internal/mcpwire"
)

// setupPath is the broker's unauthenticated endpoint for the values `maku configure` needs.
// None of them is a secret: the CLI setup view renders them to any member.
const setupPath = "/.well-known/maku"

// maxSetupBody bounds the setup answer.
const maxSetupBody = 64 << 10

// Cause names the cause of a transport failure and its fix, wrapping err so errors.Is still
// finds it: the runbook's developer saw a resolver address and an x509 sentence, and neither
// said "connect your VPN" or "trust the platform CA" (#48). Any other error passes unchanged.
func Cause(err error) error {
	if err == nil {
		return nil
	}
	host := hostOf(err)
	var dns *net.DNSError
	var unknownCA x509.UnknownAuthorityError
	var timeout interface{ Timeout() bool }
	switch {
	case errors.As(err, &dns):
		return fmt.Errorf("cannot resolve %s: connect your VPN (Tailscale), the rooms host is private: %w", firstNonEmpty(dns.Name, host), err)
	case errors.As(err, &unknownCA):
		return fmt.Errorf("the certificate of %s is signed by an authority this machine does not trust: "+
			"trust the platform CA (add it to the system trust store, or point SSL_CERT_FILE at a bundle holding it): %w", host, err)
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &timeout) && timeout.Timeout()):
		return fmt.Errorf("%s did not answer in time: is your VPN connected? %w", host, err)
	case strings.Contains(err.Error(), "connection refused"):
		return fmt.Errorf("%s refused the connection: the broker may be down or the host is not the rooms host: %w", host, err)
	}
	return err
}

// hostOf is the host a failed request was for, "" when err does not say.
func hostOf(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		if u, perr := url.Parse(ue.URL); perr == nil {
			return u.Hostname()
		}
	}
	return ""
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// Discover reads the issuer, client id and project id from the broker at base, so `configure`
// takes the URL alone. The URL is the one asked for: a proxy in front may name the broker
// otherwise. A broker with no maku client yet is refused with that reason.
//
// A local install is the one broker discovered over plain http, and only on this machine: its
// listener is the port-forward, and there is no token for TLS to protect. Every other plain-http
// URL is refused before any request, so a URL a mistyped config names is never asked.
func Discover(ctx context.Context, hc *http.Client, base string) (Config, error) {
	base = strings.TrimRight(base, "/")
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return Config{}, fmt.Errorf("%q is not an http(s) URL", base)
	}
	if u.Scheme == "http" && !LoopbackURL(u) {
		return Config{}, fmt.Errorf("%s: a plain-http broker is only a local install's loopback listener (http://localhost:<port>): "+
			"use the https rooms URL", base)
	}
	noRedirect := *hc
	noRedirect.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+setupPath, nil)
	if err != nil {
		return Config{}, err
	}
	resp, err := noRedirect.Do(req)
	if err != nil {
		return Config{}, Cause(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return Config{}, fmt.Errorf("%s does not serve its setup values at %s (HTTP %d): "+
			"copy them from the room list's CLI setup view and pass --issuer, --client-id and --project-id", base, setupPath, resp.StatusCode)
	}
	body, err := httpx.ReadBody(resp.Body, maxSetupBody)
	if err != nil {
		return Config{}, fmt.Errorf("setup values of %s: %w", base, err)
	}
	var got Config
	if err := json.Unmarshal(body, &got); err != nil {
		return Config{}, fmt.Errorf("setup values of %s: %w", base, err)
	}
	switch {
	case got.HumanMode == HumanModeLocal:
		// No IdP values to take: the loopback listener is the whole credential.
		if err := samePort(u, got.URL); err != nil {
			return Config{}, err
		}
	case got.HumanMode != "" && got.HumanMode != HumanModeOIDC:
		return Config{}, fmt.Errorf("%s reports humanMode %q, which this maku does not know: upgrade maku", base, got.HumanMode)
	case u.Scheme == "http":
		return Config{}, fmt.Errorf("%s answers at plain http but reports humanMode %q: "+
			"only a local broker is reached without TLS", base, got.HumanMode)
	case got.ClientID == "" || got.EffectivePreset() == PresetZITADEL && got.ProjectID == "":
		return Config{}, fmt.Errorf("%s has no maku client yet: ask an admin to finish the broker's setup", base)
	}
	got.URL = base
	return got, nil
}

// samePort refuses a local broker reached on another port than its publicURL names: its Host
// check answers only that port, so every later call would be a bare 403. An answer with no url
// (a broker before install-anywhere) is not checked.
func samePort(base *url.URL, public string) error {
	if public == "" {
		return nil
	}
	p, err := url.Parse(public)
	if err != nil || p.Port() == "" {
		return fmt.Errorf("%s reports publicURL %q, which names no port: its config is wrong", base, public)
	}
	if p.Port() != base.Port() {
		return fmt.Errorf("%s: the broker's publicURL is %s, so it answers only on port %s: forward that port "+
			"(kubectl port-forward deploy/room-broker %s:8080) and configure --url http://localhost:%s, or reinstall with LOCAL_PORT=%s",
			base, public, p.Port(), p.Port(), p.Port(), base.Port())
	}
	return nil
}

// Doctor checks what a first `maku rooms` needs, in the order it fails, and prints the fix of
// each failure (#48).
type Doctor struct {
	Config    Config
	HC        *http.Client
	TokenPath string
	Lookup    func(ctx context.Context, host string) ([]string, error) // nil is the system resolver
	SkillDirs []SkillDir                                               // where agents read skills from
	Version   string                                                   // this binary's version
	// SetupSkillDir is the skill directory `maku setup` just wrote, empty for a bare `maku doctor`.
	// When set, only a stale copy there fails: another client's stale copy is a warning, so setting
	// up one client never exits 1 over another (#627).
	SetupSkillDir string
	// OpenCodeConfigs are the OpenCode config files setup writes, and ServiceStart when its
	// background service started (false: none runs); nil ServiceStart skips the check.
	OpenCodeConfigs []string
	ServiceStart    func() (time.Time, bool)
	// LegacyMCP are the agents' factory entries that still run roomctl (LegacyEntries).
	LegacyMCP []LegacyEntry
	// Caps is what each coding client declared at initialize; Client names the one to report, and
	// empty reports every measured client (fast-follow 4).
	Caps   CapsStore
	Client string
	// Agent is the coding agent Client names, when maku setup knows it (AgentForClient). With it the
	// doctor also checks what that agent sees: its maku server entry, the developer's gh, and any
	// skill or command left from before maku's rename. Home and Dir are the home directory and the
	// repository top ("" outside a repository): where the agent's files are.
	Agent     *Agent
	Home, Dir string
	// GHAuth runs `gh auth status`; nil skips the gh check.
	GHAuth func(ctx context.Context) error
}

// Run prints one line per check and returns an error if any failed.
func (d Doctor) Run(ctx context.Context, out io.Writer) error {
	failed := false
	report := func(ok bool, name, msg string) {
		mark := "ok  "
		if !ok {
			mark, failed = "FAIL", true
		}
		_, _ = fmt.Fprintf(out, "%s %s: %s\n", mark, name, OneLine(msg))
	}
	warn := func(name, msg string) { _, _ = fmt.Fprintf(out, "warn %s: %s\n", name, OneLine(msg)) }
	skip := func(name, why string) { _, _ = fmt.Fprintf(out, "skip %s: %s\n", name, why) }

	u, err := url.Parse(d.Config.URL)
	if err != nil || u.Hostname() == "" {
		report(false, "dns", fmt.Sprintf("%q is not a URL: run maku configure --url https://rooms.<domain>", d.Config.URL))
		d.skill(report, warn, skip) // neither needs the network
		d.caps(report, warn, skip)
		d.agent(ctx, report, warn, skip)
		return errors.New("doctor: the configuration is unusable")
	}
	lookup := d.Lookup
	if lookup == nil {
		lookup = net.DefaultResolver.LookupHost
	}
	// A local broker is the loopback listener: no VPN, no certificate, no login.
	local := d.Config.HumanMode == HumanModeLocal
	reachable := false
	if _, err := lookup(ctx, u.Hostname()); err != nil {
		report(false, "dns", fmt.Sprintf("%s does not resolve: connect your VPN (Tailscale), the rooms host is private (%v)", u.Hostname(), err))
		skip("tls", "needs dns")
	} else {
		report(true, "dns", u.Hostname()+" resolves")
		req, rerr := http.NewRequestWithContext(ctx, http.MethodGet, d.Config.URL+setupPath, nil)
		if rerr != nil {
			return rerr
		}
		resp, err := d.HC.Do(req)
		if err == nil {
			_ = resp.Body.Close()
		}
		switch {
		case err != nil:
			report(false, "tls", fmt.Sprint(Cause(err)))
		case local && u.Scheme == "http":
			reachable = true
			report(true, "tls", "plain http on the loopback listener: no certificate to check")
		default:
			reachable = true
			report(true, "tls", "the certificate chain is trusted")
		}
	}

	// Any OIDC issuer (v4 D8): maku reads its endpoints from the discovery document.
	if !local && d.Config.EffectivePreset() == PresetGeneric {
		if _, err := authn.Discover(ctx, d.HC, d.Config.Issuer); err != nil {
			report(false, "issuer", fmt.Sprintf("%s: its discovery document cannot be read (%v): check the broker's human.issuer and your network",
				d.Config.Issuer, Cause(err)))
		} else {
			report(true, "issuer", d.Config.Issuer+" serves its discovery document")
		}
	}

	tok, terr := "", error(nil)
	if local {
		report(true, "login", "local broker; no login needed")
	} else if tok, terr = Token(ctx, d.HC, d.Config, d.TokenPath); terr != nil {
		report(false, "login", "not logged in or the session expired: run maku login")
	} else {
		report(true, "login", "the token is valid")
	}

	switch {
	case !reachable || terr != nil:
		skip("github", "needs tls and login")
	default:
		d.github(ctx, tok, report, warn)
	}
	d.skill(report, warn, skip)
	d.caps(report, warn, skip)
	d.agent(ctx, report, warn, skip)
	if d.checkOpenCode() {
		d.opencode(report, warn)
		d.opencodeCodeMode(warn)
	}
	for _, e := range d.LegacyMCP {
		warn("mcp", e.Fix())
	}
	if failed {
		return errors.New("doctor: a check failed, see the fix above")
	}
	return nil
}

// checkOpenCode is whether this doctor run should report OpenCode's service and config checks:
// always for a bare doctor, and otherwise only when the requested client is OpenCode.
func (d Doctor) checkOpenCode() bool {
	if d.Client == "" {
		return true
	}
	if d.Agent != nil {
		return d.Agent.Name == "opencode"
	}
	a, ok := AgentForClient(d.Client)
	return ok && a.Name == "opencode"
}

// opencode warns when OpenCode's background service started before its config last changed: the
// service keeps the config it started with, so its sessions have no factory tools although
// `opencode mcp list` says connected. It says nothing when no service runs.
func (d Doctor) opencode(report func(bool, string, string), warn func(string, string)) {
	if d.ServiceStart == nil {
		return
	}
	start, running := d.ServiceStart()
	if !running {
		return
	}
	var newest time.Time
	var file string
	for _, p := range d.OpenCodeConfigs {
		if fi, err := os.Stat(p); err == nil && fi.ModTime().After(newest) {
			newest, file = fi.ModTime(), p
		}
	}
	switch {
	case file == "":
		return
	case start.Before(newest):
		warn("opencode", fmt.Sprintf("the background service started %s, before %s changed (%s): its sessions have no factory tools until `opencode service restart`",
			start.Format(time.DateTime), file, newest.Format(time.DateTime)))
	default:
		report(true, "opencode", "the background service started after its config changed")
	}
}

// opencodeCodeMode warns when an `execute` deny rule turns OpenCode's Code Mode off and the maku
// (or legacy factory) entry does not opt out with codemode:false.
func (d Doctor) opencodeCodeMode(warn func(string, string)) {
	for _, p := range d.OpenCodeConfigs {
		b, err := os.ReadFile(filepath.Clean(p))
		if err != nil {
			continue
		}
		var cfg map[string]any
		if json.Unmarshal(b, &cfg) != nil { // comments: not ours to read
			continue
		}
		servers := mapAt(mapAt(cfg, "mcp"), "servers")
		for _, key := range []string{"maku", "factory"} {
			entry, ok := servers[key].(map[string]any)
			if !ok {
				continue
			}
			if executionTimeout(entry) == 0 {
				warn("opencode", p+" sets no timeout.execution on mcp.servers."+key+": OpenCode cuts start's form at its default tool timeout (add \"timeout\": {\"execution\": 900000}; maku setup opencode does it)")
			}
			if entry["codemode"] != false && hasExecuteDeny(cfg) {
				warn("opencode", p+" denies execute, which turns Code Mode off and hides the "+key+" tools: add \"codemode\": false to mcp.servers."+key+" (maku setup opencode does it)")
				return
			}
			break
		}
	}
}

// hasExecuteDeny is whether any object in v is a permission rule that denies the execute action.
func hasExecuteDeny(v any) bool {
	switch x := v.(type) {
	case map[string]any:
		if x["action"] == "execute" && x["effect"] == "deny" {
			return true
		}
		for _, c := range x {
			if hasExecuteDeny(c) {
				return true
			}
		}
	case []any:
		for _, c := range x {
			if hasExecuteDeny(c) {
				return true
			}
		}
	}
	return false
}

// skill compares the maku-version each installed maku-handoff skill carries with this binary's:
// a copy from another release names tools or commands this one lacks. Each fix names the client
// whose setup rewrites that copy.
func (d Doctor) skill(report func(bool, string, string), warn, skip func(string, string)) {
	found := false
	for _, dir := range d.SkillDirs {
		v, ok, err := skill.Version(dir.Path)
		const skillName = "maku-handoff"
		fix := firstNonEmpty(dir.Setup, "maku setup <client>")
		// A copy setup did not just write belongs to another client: say so, do not fail the setup.
		bad := func(msg string) { report(false, "skill", msg) }
		if d.SetupSkillDir != "" && dir.Path != d.SetupSkillDir {
			bad = func(msg string) { warn("skill", msg) }
		}
		switch {
		case err != nil:
			found = true
			bad(fmt.Sprintf("%v: run %s to rewrite it", err, fix))
		case !ok:
		case v != d.Version:
			found = true
			bad(fmt.Sprintf("%s holds %s %s, this maku is %s: run %s, or delete the directory", filepath.Join(dir.Path, skillName), skillName, v, d.Version, fix))
		default:
			found = true
			report(true, "skill", fmt.Sprintf("%s is %s", filepath.Join(dir.Path, skillName), v))
		}
	}
	if !found {
		skip("skill", "no maku-handoff skill installed: run maku setup <client>")
	}
}

// maxCapsReport is how many measured clients one run names without --client. The record holds
// maxClients entries, and a diagnostic line per client is a report, not a listing.
const maxCapsReport = 5

// notMeasured is what maku says about a client no initialize ever named: the one honest answer, and
// what to do about it.
const notMeasured = "not measured yet — run a session and ask again"

// DeclaredNames are the names each maku setup client gives at initialize, newest first.
var DeclaredNames = map[string][]string{
	"claude":   {"claude-code", "claude"},
	"codex":    {"codex-mcp-client", "codex"},
	"opencode": {"opencode", "cli"},
}

// DoctorClient resolves a setup client name to the first name with a recorded capabilities entry.
func DoctorClient(caps CapsStore, agent string) string {
	for _, name := range DeclaredNames[agent] {
		if _, ok := caps.Get(name); ok {
			return name
		}
	}
	return agent
}

// caps reports what each coding client declared at initialize, and says nothing about a client maku
// has not met (fast-follow 4): a named client with no entry, an unreadable record and an empty one
// all read "not measured yet", and no capability is ever filled in from the relay's own behaviour.
// The record is a file on disk, so the line is printed even when the broker cannot be reached.
func (d Doctor) caps(report func(bool, string, string), warn, skip func(string, string)) {
	line := func(c Caps) {
		if gap, ok := formsGap(c); ok {
			warn(capsHead(c), gap)
			return
		}
		report(true, capsHead(c), capsBody(c))
		if (c.Client == "codex-mcp-client" || c.Client == "codex") && (!c.URLs || c.Protocol < urlMode) {
			warn("codex sign-in", "sign-in from the agent is not available in this Codex: run maku login in a terminal when asked")
		}
	}
	if d.Client != "" {
		c, ok := d.Caps.Get(d.Client)
		if !ok {
			if resolved := DoctorClient(d.Caps, d.Client); resolved != d.Client {
				c, ok = d.Caps.Get(resolved)
			}
		}
		if !ok {
			skip("factory capabilities ("+capsField(d.Client)+")", notMeasured)
			return
		}
		line(c)
		return
	}
	seen := make([]Caps, 0, maxClients)
	for _, c := range d.Caps.load().Clients {
		seen = append(seen, c)
	}
	if len(seen) == 0 {
		skip("factory capabilities", notMeasured)
		return
	}
	// The client measured last comes first, so the session the developer just ran is never the one
	// the bound pushes out; the name breaks a tie, so two runs print the same order.
	slices.SortStableFunc(seen, func(a, b Caps) int {
		if c := b.At.Compare(a.At); c != 0 {
			return c
		}
		return strings.Compare(a.Client, b.Client)
	})
	shown := seen[:min(len(seen), maxCapsReport)]
	for _, c := range shown {
		line(c)
	}
	if rest := len(seen) - len(shown); rest > 0 {
		skip("factory capabilities", fmt.Sprintf("%d more measured: maku doctor --client <name> names one", rest))
	}
}

// formsGaps are the client releases known to declare form elicitation and never show the form, so a
// measured "forms yes" from them would be a lie (#627). Each is the name and version the client
// gives at initialize, the first release that shows forms, and the fix.
var formsGaps = []struct{ client, fixedIn, fix string }{
	// OpenCode before 2.3.0 initializes as "cli" 2.0.x and declares forms it never shows.
	{client: "cli", fixedIn: "2.3.0", fix: "forms declared, not shown by this OpenCode: update to 2.3.2+"},
}

// formsGap is the warning for a client that declares forms in a release known not to show them.
func formsGap(c Caps) (string, bool) {
	if !c.Forms {
		return "", false
	}
	for _, g := range formsGaps {
		if c.Client != g.client {
			continue
		}
		if below, ok := versionBelow(c.Version, g.fixedIn); ok && below {
			return g.fix + " — " + capsBody(c), true
		}
	}
	return "", false
}

// versionBelow compares two dotted numeric versions (a leading v is dropped); ok is false when v
// is not one, so a version maku cannot read claims nothing.
func versionBelow(v, floor string) (below, ok bool) {
	parse := func(s string) ([3]int, bool) {
		var n [3]int
		parts := strings.SplitN(strings.TrimPrefix(s, "v"), ".", 3)
		for i, p := range parts {
			p, _, _ = strings.Cut(p, "-") // a pre-release tag
			x, err := strconv.Atoi(p)
			if err != nil {
				return n, false
			}
			n[i] = x
		}
		return n, true
	}
	a, okA := parse(v)
	b, okB := parse(floor)
	if !okA || !okB {
		return false, false
	}
	return slices.Compare(a[:], b[:]) < 0, true
}

// capsHead is the line's subject: the client and the parts of itself it declared — its version and
// the protocol revision it asked for. A client that declared neither reads as its name alone: maku
// prints nothing where the client said nothing. Each part is a string the client chose, so each is
// made one inert line here, the last place it becomes terminal output, even though the record
// already bounds and flattens what it keeps.
func capsHead(c Caps) string {
	name, version, protocol := OneLine(c.Client), OneLine(c.Version), OneLine(c.Protocol)
	switch {
	case version != "" && protocol != "":
		name += " " + version + ", MCP " + protocol
	case version != "":
		name += " " + version
	case protocol != "":
		name += ", MCP " + protocol
	}
	return "factory capabilities (" + name + ")"
}

// capsBody is the four capabilities the relay acts on, in one fixed order, then the day the client
// was measured. A capability the client did not declare reads "no", which is the relay's own
// behaviour rather than a gap: with no forms, issue_file refuses and hands the draft back; with no
// roots, a run works in the process's directory. A record with no day says nothing about when.
func capsBody(c Caps) string {
	yes := func(b bool) string {
		if b {
			return "yes"
		}
		return "no"
	}
	line := "forms " + yes(c.Forms) + " · url mode " + yes(c.URLs) + " · roots " + yes(c.Roots) +
		" · prompts " + yes(c.Prompts)
	if !c.At.IsZero() {
		line += " — measured " + c.At.UTC().Format(time.DateOnly)
	}
	return line
}

// github asks the room list, whose X-Rooms-Access says whether the caller's GitHub link works. A
// local broker has no GitHub check at all: its one user is the port-forward's, and no bearer rides.
func (d Doctor) github(ctx context.Context, tok string, report func(bool, string, string), warn func(string, string)) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.Config.URL+"/api/rooms", nil)
	if err != nil {
		report(false, "github", err.Error())
		return
	}
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := d.HC.Do(req)
	if err != nil {
		report(false, "github", fmt.Sprint(Cause(err)))
		return
	}
	defer func() { _ = resp.Body.Close() }()
	access := resp.Header.Get("X-Rooms-Access")
	var rows []struct {
		ID         string `json:"id"`
		Repository string `json:"repository"`
	}
	if resp.StatusCode == http.StatusOK {
		body, _ := httpx.ReadBody(resp.Body, maxSetupBody)
		_ = json.Unmarshal(body, &rows)
	}
	switch {
	case d.Config.HumanMode == HumanModeLocal && resp.StatusCode == http.StatusOK:
		report(true, "github", "a local broker has no GitHub identity check")
	case resp.StatusCode == http.StatusUnauthorized:
		report(false, "github", "the broker refused the token: run maku login")
	case resp.StatusCode != http.StatusOK:
		report(false, "github", (&Refusal{Op: "rooms", Code: resp.StatusCode}).Error())
	case access == "unlinked":
		report(false, "github", d.unlinkedMsg())
	case access == "unverified":
		report(false, "github", "the broker cannot verify your GitHub access right now: retry in a minute, and if it persists ask an admin")
	default:
		// "ok" is no proof: an admin reads every room with no link, and a list with no room checks
		// nothing. task's canStart looks the link up, so ask it.
		d.linkProbe(ctx, tok, rows, report, warn)
	}
}

func (d Doctor) unlinkedMsg() string {
	return "your account has no linked GitHub identity: open " + strings.TrimRight(d.Config.URL, "/") + "/link/github to link it, or ask an admin to link GitHub to it at " + d.Config.Issuer
}

// maxProbes is how many repositories the link probe asks about.
const maxProbes = 3

// linkProbe checks the GitHub link the way task's canStart does, on the repositories the room list
// shows, up to maxProbes of them: a repository outside human.mcp.start cannot answer, another may.
// Only "linked" and "not linked" are answers; anything else is a warning.
func (d Doctor) linkProbe(ctx context.Context, tok string, rows []struct {
	ID         string `json:"id"`
	Repository string `json:"repository"`
}, report func(bool, string, string), warn func(string, string)) {
	type target struct{ id, repo string }
	var targets []target
	var seenRepos []string
	for _, r := range rows {
		if r.ID != "" && r.Repository != "" && !slices.Contains(seenRepos, r.Repository) && len(targets) < maxProbes {
			seenRepos = append(seenRepos, r.Repository)
			targets = append(targets, target{id: r.ID, repo: r.Repository})
		}
	}
	const unverified = "unverified: the room list does not say whether GitHub is linked to your account (an admin reads every room without one)"
	if len(targets) == 0 {
		warn("github", unverified+", and no room shows a repository to check against")
		return
	}
	rl := &Relay{URL: d.Config.URL, HC: d.HC, Token: func(context.Context) (string, error) { return tok, nil }}
	last := "task did not answer"
	for _, t := range targets {
		_, sc, isErr, err := rl.callBroker(ctx, mcpwire.Task, map[string]string{"task": t.id})
		var got draftShape
		if err != nil || isErr || json.Unmarshal(sc, &got) != nil {
			continue
		}
		switch {
		case got.CanStart:
			report(true, "github", "your GitHub identity is linked")
			return
		case got.CanStartWhy == "not_linked":
			report(false, "github", d.unlinkedMsg())
			return
		}
		last = "task: " + StartWhy(got.CanStartWhy)
	}
	warn("github", unverified+" ("+last+")")
}
