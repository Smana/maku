// SPDX-License-Identifier: Apache-2.0

// Package config is agent-factory's one config file (§4): templates, tiers, caps and
// maintainers, parsed strictly at startup so that a bad config fails its rollout. The file is
// a gate path (§5.3): only a human-authored PR changes it. It carries the platform's facts
// (repository, logins, endpoints), so no factory package hard-codes them.
package config

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
	yamlv3 "go.yaml.in/yaml/v3"
	"sigs.k8s.io/yaml"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/factory/repopath"
	"github.com/Smana/maku/internal/harness"
	"github.com/Smana/maku/internal/runwatch"
	"github.com/Smana/maku/internal/sponsored"
)

const (
	// RunTokenCeiling is the gateway's per-run ceiling and SP1's XRD maximum (C3, C5).
	RunTokenCeiling = 5_000_000
	// RefUSDPerMToken is design D11's reference token, $1.70 per million: a tier that sets no
	// runUSD or taskUSD while meter.prices is set caps at its runTokens or taskTokens of it, so
	// the standard tier's 1.5 M and 3 M become $2.55 and $5.10 (OD-6 (b), J-AC1).
	RefUSDPerMToken = 1.70
	// MaxTextCeiling leaves room for the preamble in AgentRun task.text (16384, R6).
	MaxTextCeiling = 14336
	// maxRunMinutes is SP1's XRD maximum for budget.maxMinutes.
	maxRunMinutes = 480
	// defaultMaxPendingMinutes bounds a Pending run when the config omits its own (P).
	defaultMaxPendingMinutes = 30
	// minMaxPendingMinutes keeps the Pending bound meaningful: under five minutes a busy cluster
	// would escalate healthy tasks.
	minMaxPendingMinutes = 5
	// defaultEscalatedHours: a week is long enough for a maintainer to come back from leave.
	defaultEscalatedHours = 168
	// OD-10's daily budgets, when the config omits them: R3 wants a week of shadow numbers first,
	// so the ceilings exist even before an operator writes them down. OD-10's 25 M and 5 M tokens
	// at the reference $1.70 per million (truthful costs TC5).
	defaultFactoryDailyUSD = 42.50
	defaultHumanDailyUSD   = 8.50
	// Disruption design §4: how many runs of one task the factory resumes on its own by default,
	// and the most a config may ask for.
	defaultResumesPerTask = 2
	maxResumesPerTask     = 5
	// The platform's values for the deployment facts an older file omits.
	defaultAdminGroup  = "agents-admin"
	defaultMemberGroup = "agents-member"
	defaultProbeAuthor = "renovate[bot]"
	// D2: a wait verdict in AwaitingCI is bounded unless the config writes 0s.
	defaultAwaitingCIFor = 24 * time.Hour
)

// Duration is a time.Duration written as a string such as "30s".
// +kubebuilder:object:generate=true
// +kubebuilder:validation:Type=string
// +kubebuilder:validation:MaxLength=32
// +kubebuilder:validation:Pattern=`^([0-9]+(\.[0-9]+)?(ns|us|µs|ms|s|m|h))+$`
type Duration struct{ time.Duration }

// UnmarshalJSON parses a Go duration string; a bare number is refused, since its unit is a guess.
func (d *Duration) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("a duration is a string such as \"30s\": %w", err)
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("duration %q: %w", s, err)
	}
	d.Duration = v
	return nil
}

// MarshalJSON writes the form UnmarshalJSON reads.
func (d Duration) MarshalJSON() ([]byte, error) { return json.Marshal(d.String()) }

// Sandbox is how the factory's runs are sandboxed (v2 warm-sandboxes design §6).
type Sandbox struct {
	Suspend SandboxSuspend `json:"suspend,omitzero"`
}

// SandboxSuspend makes a run in an attended room suspendable (spec.suspendable), so the room
// broker may suspend it while its approval waits. The broker owns the idle threshold. Off by
// default: the flag is fixed on the claim at create.
type SandboxSuspend struct {
	Enabled bool `json:"enabled,omitempty"`
}

// Config is the factory's configuration.
type Config struct {
	// Demo labels a factory on a laptop cluster: no OIDC issuer, no metrics backend, an http broker,
	// one GitHub App. It relaxes the rules Validate marks "demo" and refuses what needs the pieces
	// it lacks; absent, every rule is production's.
	Demo bool `json:"demo,omitempty"`
	// Repositories are the repositories the factory takes issues from, each with its own
	// maintainers, label, classes, merge gate and schedules (v2 D1).
	Repositories []Repository `json:"repositories,omitempty"`
	// Control is the global kill switch's issue (§6.1, v2 D2): one issue stops every repository.
	Control Control `json:"control,omitzero"`
	// Intake configures behavior shared by every intake source. Overlap evaluation is off unless set.
	Intake Intake `json:"intake,omitzero"`

	FactoryLogin string `json:"factoryLogin"`
	AgentsLogin  string `json:"agentsLogin"`
	// Factory is this factory's name (v2 D7): a repository is acted on only when its default
	// branch's .github/maku.yaml gives this name. A DNS label, e.g. the cluster's, aws-0.
	Factory   string              `json:"factory"`
	RoomsURL  string              `json:"roomsURL"`
	Broker    Broker              `json:"broker"`
	GitHub    GitHub              `json:"github"`
	Poll      Poll                `json:"poll"`
	Unserved  Unserved            `json:"unserved,omitzero"`
	Projects  Projects            `json:"projects,omitzero"`
	Defaults  Defaults            `json:"defaults"`
	Triage    Triage              `json:"triage"`
	Tiers     map[string]Tier     `json:"tiers"`
	Templates map[string]Template `json:"templates"`
	Caps      Caps                `json:"caps"`
	Facts     Facts               `json:"facts,omitzero"`
	Brief     Brief               `json:"brief,omitzero"`
	Budgets   Budgets             `json:"budgets"`
	Resume    Resume              `json:"resume"`
	Scoper    Scoper              `json:"scoper,omitzero"`
	Meter     Meter               `json:"meter"`
	Tracing   Tracing             `json:"tracing"`
	API       API                 `json:"api"`
	RunLore   RunLore             `json:"runlore"`
	Sandbox   Sandbox             `json:"sandbox,omitzero"`
	// EgressProfiles are extra platform-defined egress profiles beyond the built-in run and install
	// profiles (toolchain egress design D1), mapping profile name -> "run" or "install".
	EgressProfiles map[string]string `json:"egressProfiles,omitempty"`
	// Coordination is the multi-repository coordination switch (v4 MR16): off unless set.
	Coordination Coordination `json:"coordination,omitzero"`
	// Hardening is the untrusted-input hardening track (hardening design): off unless set.
	Hardening Hardening `json:"hardening,omitzero"`
	// CapabilityTargets registers isolated cloud diagnostic provider targets (v1).
	CapabilityTargets map[string]CapabilityTarget `json:"capabilityTargets,omitempty"`
	// Capabilities binds listed repositories to versioned read-only cloud operations (v1).
	Capabilities map[string]CapabilityBinding `json:"capabilities,omitempty"`
	// CapabilityServer configures the optional mTLS listener for provider redemption and preview signing.
	CapabilityServer CapabilityServer `json:"capabilityServer,omitzero"`
	// CapabilityEvents maps allowlisted automated event senders (e.g. RunLore) to pre-authorized read-only diagnostics.
	CapabilityEvents []CapabilityEventRule `json:"capabilityEvents,omitempty"`
	// CapabilityAuditExport configures optional outbound HTTPS export of capability audit records.
	CapabilityAuditExport CapabilityAuditExport `json:"capabilityAuditExport,omitzero"`
	// SkillScan is the static scan of a skill pull request (plan 4): off unless enabled.
	SkillScan SkillScan `json:"skillScan,omitzero"`
	// Skills is the run-skills settings: the trusted sources a skill draft may adapt (plan 4, D48).
	Skills SkillsConfig `json:"skills,omitzero"`
	// Runs is where AgentRuns live (adoption 3a): the run-controller's kind, runwatch.DefaultKind's
	// fields where omitted.
	Runs Runs `json:"runs,omitzero"`
	// RunTokens has the factory write the run-controller's two git Secrets (v4 step 2, PR3): off
	// unless set, and implied by demo.
	RunTokens RunTokens `json:"runTokens,omitzero"`
	// CredProvider serves the Agent Substrate mTLS gRPC CredentialProvider on every replica when
	// listen is non-empty; empty disables the listener.
	CredProvider CredProvider `json:"credProvider,omitzero"`
	// Loops is the loop policy per workflow (loops design L2, L3), keyed by a workflow or default
	// (WF10, stage B). A workflow with no row reads default's, and a row inherits default's key by
	// key: each key the row sets is its own (rowOf).
	Loops map[string]Loop `json:"loops,omitempty"`
	// HarnessProfiles are the workflows (WF1), the shipped ones filled in, under the name every
	// reader reads; Parse fills it from workflows, the file's only spelling (WF9, WF13).
	HarnessProfiles map[string]HarnessProfile `json:"-"`
	// Workflows is the file's workflows: Parse moves it into HarnessProfiles.
	Workflows map[string]HarnessProfile `json:"workflows,omitempty"`
	// Roles are custom roles declared by the platform (WR11), each bound to a closed capability
	// profile and a brief file under the factory's configuration directory.
	Roles map[string]RoleDef `json:"roles,omitempty"`
	// Outcomes are the task outcomes this factory offers (phase F): change by default.
	Outcomes         []string         `json:"outcomes,omitempty"`
	MergeGuardrails  MergeGuardrails  `json:"mergeGuardrails,omitzero"`
	PolicyManagement PolicyManagement `json:"policyManagement,omitzero"`
	// Routines controls opt-in routine UI writes into ConfigMap agent-factory-routine-bindings.
	Routines RoutinesConfig `json:"routines,omitzero"`
	// Evaluation is the team evaluation's cohort and mode: observe unless set.
	Evaluation Evaluation `json:"evaluation,omitzero"`
	// MergeDefaults are the merge settings a repository omits, key by key (Q8): each top-level key
	// is taken whole, so a set breaker or list replaces the default's. Parse applies them.
	MergeDefaults *Merge `json:"mergeDefaults,omitempty"`
	// GitOps is Factory.spec.gitops, retained as written for policy-change pull requests.
	GitOps json.RawMessage `json:"gitops,omitempty"`
	// Policies are the accepted class-shape MergePolicies, by name, set by resources.Assemble: the
	// stage-4 file and the settings pages resolve against the definitions the factory serves (PR17).
	Policies map[string]ServedPolicy `json:"-"`
	// ServedRoutines are the accepted Routine definitions, by name, set by resources.Assemble.
	ServedRoutines map[string]ServedRoutine `json:"-"`
	// Hash is the sha256 of the parsed file; tasks carry it (status.configHash).
	Hash string `json:"-"`
	// Generations are the object generations this config was served under (Live.Publish); Parse
	// leaves them zero.
	Generations Generations `json:"-"`
	// Ignored are the keys the file sets that this release accepts and ignores, for the binary
	// to warn about: Parse has no logger.
	Ignored []Ignored `json:"-"`
	// Warnings are sentences about a file that loads and that a later release refuses, or that
	// runs otherwise than under the release before (WF10), for the binary to log: Parse has no logger.
	Warnings []string `json:"-"`
	// classSource is a cut-over repository's classes (SetClassSource).
	classSource func(repository string) (map[string]Class, bool)
	// privateRefused reports a private repository whose acknowledgement is absent (SetPrivateRefused).
	privateRefused func(repository string) bool
	// configDir is the directory containing the config file (for loading role briefs, WR11).
	configDir string
	// roleBriefs holds each declared custom role's brief text, loaded at Parse/Load time (WR11).
	roleBriefs map[string]string
}

// The coordination modes (v4 MR16): off serves nothing, plan drafts and confirms only, and
// execute alone may file issues or start runs, each admission still gated on the prerequisites.
const (
	CoordinationOff     = "off"
	CoordinationPlan    = "plan"
	CoordinationExecute = "execute"
)

// coordinationMaxChildren is the only family size this release accepts (MR1).
const coordinationMaxChildren = 2

// Coordination is the one logical switch for multi-repository coordination (MR16). Parse defaults
// it to off, public only and two children. execute loads: whether it may act is the capability
// gate's answer at every admission (coordination.ReadyForExecute), not a startup fact.
type Coordination struct {
	Mode string `json:"mode,omitempty"`
	// PublicOnly refuses private and mixed families; false is refused in this release.
	PublicOnly  *bool `json:"publicOnly,omitempty"`
	MaxChildren int32 `json:"maxChildren,omitempty"`
}

// UnmarshalJSON decodes the block strictly. YAML 1.1 reads an unquoted mode: off as the boolean
// false, so false reads as off; any other non-string mode is refused.
func (c *Coordination) UnmarshalJSON(b []byte) error {
	var raw struct {
		Mode        json.RawMessage `json:"mode,omitempty"`
		PublicOnly  *bool           `json:"publicOnly,omitempty"`
		MaxChildren int32           `json:"maxChildren,omitempty"`
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil {
		return fmt.Errorf("coordination: %w", err)
	}
	*c = Coordination{PublicOnly: raw.PublicOnly, MaxChildren: raw.MaxChildren}
	switch m := string(raw.Mode); m {
	case "", "null":
	case "false":
		c.Mode = CoordinationOff
	default:
		if err := json.Unmarshal(raw.Mode, &c.Mode); err != nil {
			return fmt.Errorf("coordination.mode %s is none of off, plan, execute (MR16)", m)
		}
	}
	return nil
}

// blockOnce refuses a switch block (coordination, hardening), or a key inside it, written twice:
// YAMLToJSON keeps the last silently, and a switch must never read differently from what its author
// sees. The rest of the file keeps its last-key-wins reading.
func blockOnce(raw []byte, name string) error {
	var doc yamlv3.Node
	if err := yamlv3.Unmarshal(raw, &doc); err != nil || len(doc.Content) == 0 || doc.Content[0].Kind != yamlv3.MappingNode {
		return nil //nolint:nilerr // YAMLToJSON reports the malformed file; this check reads only a well-formed one
	}
	top := doc.Content[0].Content
	var block *yamlv3.Node
	for i := 0; i+1 < len(top); i += 2 {
		if top[i].Value != name {
			continue
		}
		if block != nil {
			return fmt.Errorf("%s is written twice", name)
		}
		block = top[i+1]
	}
	if block == nil || block.Kind != yamlv3.MappingNode {
		return nil
	}
	seen := map[string]bool{}
	for i := 0; i+1 < len(block.Content); i += 2 {
		k := block.Content[i].Value
		if seen[k] {
			return fmt.Errorf("%s.%s is written twice", name, k)
		}
		seen[k] = true
	}
	return nil
}

// EffectivePublicOnly is PublicOnly with its default, true.
func (c Coordination) EffectivePublicOnly() bool { return c.PublicOnly == nil || *c.PublicOnly }

// ApplyDefaults fills what a file may leave out: off and two children. The broker's config applies
// the same, so both strict decoders read one switch (MR16).
func (c *Coordination) ApplyDefaults() {
	if c.Mode == "" {
		c.Mode = CoordinationOff
	}
	if c.MaxChildren == 0 {
		c.MaxChildren = coordinationMaxChildren
	}
}

// Validate reports the block's problems through bad, the same rules for the factory and the broker.
func (c Coordination) Validate(bad func(string, ...any)) {
	switch c.Mode {
	case CoordinationOff, CoordinationPlan, CoordinationExecute:
	default:
		bad("coordination.mode %q is none of off, plan, execute (MR16)", c.Mode)
	}
	if c.MaxChildren != coordinationMaxChildren {
		bad("coordination.maxChildren is %d: this release coordinates exactly %d (MR1)", c.MaxChildren, coordinationMaxChildren)
	}
	if !c.EffectivePublicOnly() {
		bad("coordination.publicOnly: false is refused: this release coordinates public repositories only (MR16)")
	}
}

// Broker is SP2's room-broker system API. Its :8443 is TLS (GP-18): the URL is https and the
// server certificate is verified against CAFile. Files are read at use, so rotations need no restart.
type Broker struct {
	URL       string `json:"url"`
	CAFile    string `json:"caFile"`
	TokenFile string `json:"tokenFile"`
}

// GitHub names the factory App's mounted credentials, and the merger App's (R16): merge-side
// calls — checks, merges, reverts — go through the merger's key, which no other workload holds.
type GitHub struct {
	AppIDFile      string `json:"appIDFile"`
	PrivateKeyFile string `json:"privateKeyFile"`
	// The merger App's pair: both files or neither, and both required once any class is live
	// or shadow, because deciding that class reads checks and arms through the merger.
	MergerAppIDFile string `json:"mergerAppIDFile,omitempty"`
	MergerKeyFile   string `json:"mergerKeyFile,omitempty"`
	// The agents App's pair (v4 D12): both files or neither. It mints the runs' tokens and, with
	// hardening's minter, the publisher's.
	AgentsAppIDFile string `json:"agentsAppIDFile,omitempty"`
	AgentsKeyFile   string `json:"agentsKeyFile,omitempty"`
}

// MergerFolded reports whether the merger signs with the factory App's own key (D12, plan PR9):
// one App then arms, merges and handles issues, so its login is the merge actor.
func (c *Config) MergerFolded() bool {
	return c.GitHub.MergerAppIDFile != "" && c.GitHub.MergerAppIDFile == c.GitHub.AppIDFile
}

// RunTokens has the factory mint each run's git token from the agents App (v4 D10). Enabled names
// the agents App outside the demo; PerRun is required with it, since v4 step 8 removed the shared
// agent-git writer.
type RunTokens struct {
	Enabled bool `json:"enabled,omitempty"`
	// PerRun mints one token per run (v4 D10): each run's own <run name>-git, for its repository and
	// role from the minter's role table, which the run-controller mounts unless a demo names a
	// laptop's PAT (runController.gitSecret).
	PerRun bool `json:"perRun,omitempty"`
}

// RunTokenApp is the App the run token writer mints from: the agents App when runTokens is
// enabled, else the factory's own in the demo. ok is false when the factory writes no run token.
func (c *Config) RunTokenApp() (appIDFile, keyFile string, ok bool) {
	switch {
	case c.RunTokens.Enabled:
		return c.GitHub.AgentsAppIDFile, c.GitHub.AgentsKeyFile, true
	case c.Demo:
		return c.GitHub.AppIDFile, c.GitHub.PrivateKeyFile, true
	}
	return "", "", false
}

// validateRunTokens: the agents App's pair and its aliases name one App, and per-run tokens keep
// it apart from the factory's (D12).
func (c *Config) validateRunTokens(bad func(string, ...any)) {
	t, g := c.RunTokens, c.GitHub
	// D12: the agents App's pair names one App or none.
	if (g.AgentsAppIDFile == "") != (g.AgentsKeyFile == "") {
		bad("github.agentsAppIDFile and github.agentsKeyFile are both set or both empty")
	}
	if c.Demo && !t.Enabled && g.AgentsAppIDFile != "" { // RunTokenApp would mint from the factory's
		bad("demo: github.agentsAppIDFile names an agents App the demo would not mint from: set runTokens.enabled, or leave it unset")
	}
	if t.PerRun {
		// v4 D10: the demo mints from its factory App, as RunTokenApp says; elsewhere the agents App.
		if !t.Enabled && !c.Demo {
			bad("runTokens.perRun needs runTokens.enabled: the agents App it names mints each run's token")
		}
		// D12 (plan PR9): an agent token must never be the factory's. Refused only under the new
		// key, so no existing config breaks; the demo serves one App for both.
		if !c.Demo && c.AgentsLogin != "" && strings.EqualFold(c.AgentsLogin, c.FactoryLogin) {
			bad("runTokens.perRun: agentsLogin and factoryLogin name one App; D12 needs two")
		}
		if id := g.AgentsAppIDFile; !c.Demo && id != "" && id == g.AppIDFile {
			bad("runTokens.perRun: the agents App is the factory App; D12 needs two")
		}
	}
	if !t.Enabled {
		return
	}
	if !t.PerRun {
		bad("runTokens.enabled needs runTokens.perRun: the shared agent-git writer was removed in v4 step 8 (https://maku.build/docs/operate/upgrading/#the-shared-git-token)")
	}
	if g.AgentsAppIDFile == "" || g.AgentsKeyFile == "" {
		bad("runTokens.enabled needs github.agentsAppIDFile and github.agentsKeyFile")
	}
}

// MaxRepositories bounds repositories (v2 D1): a repository metric label keeps at most this many
// values, and every entry is polled on the GitHub budget the whole factory shares.
const MaxRepositories = 20

// Repository is one repository the factory works on, with the settings that are its own (v2 D2).
type Repository struct {
	// +kubebuilder:validation:MaxLength=253
	Name         string           `json:"name"` // owner/name
	Maintainers  []string         `json:"maintainers"`
	TriggerLabel string           `json:"triggerLabel"`
	Classes      map[string]Class `json:"classes"`
	Merge        Merge            `json:"merge"`
	Schedules    []Schedule       `json:"schedules,omitempty"`
	Routines     []RoutineBinding `json:"routines,omitempty"`
	Checks       Checks           `json:"checks,omitzero"`
	// ClassAuthority is central (the default) or repository: its classes are then its
	// .github/maku.yaml's, with policyManagement.repositoryAuthority on (stage 4, MP15).
	ClassAuthority string `json:"classAuthority,omitempty"`
	// PrivateCode is v4 D3's opt-in for a private or internal repository: nil acknowledges nothing.
	PrivateCode *PrivateCode `json:"privateCode,omitempty"`
	// Screenshots is the repository's opt-in to the browser sidecar (v5 Q16): nil is off.
	Screenshots *Screenshots `json:"screenshots,omitempty"`
	// Access is who may start a task (developer review gap 1): maintainers unless it says write.
	Access RepositoryAccess `json:"access,omitzero"`
	// Runtime is the run image and size of its implementer, tester and reviewer runs (developer
	// review gap 2): empty is the harness image, small.
	Runtime Runtime `json:"runtime,omitzero"`
	// Workflow is the workflow a task runs when nothing else names one, and the tester's opt-in (WF3, WF7).
	Workflow RepositoryWorkflow `json:"workflow,omitzero"`
	// Bound and Bindings are a Repository object's mergePolicies, written by resources.Assemble
	// alone (a config file setting them is refused): every binding's name, resolved or not, and the
	// bindings as written. Classes holds the ones that resolved (B9), so the rules that name a class
	// read Bound, and a dropped binding never refuses its repository (plan PR7).
	Bound    []string  `json:"bound,omitempty"`
	Bindings []Binding `json:"bindings,omitempty"`
	// ResolvedRoutines holds the repository's resolved Routine bindings, populated by resources.Assemble.
	ResolvedRoutines map[string]ResolvedRoutine `json:"-"`
	// UIRoutines records which routine names came from the UI ConfigMap rather than GitOps.
	UIRoutines map[string]bool `json:"-"`
	// MergeDefaulted are the merge keys taken from mergeDefaults (Q8), sorted.
	MergeDefaulted []string `json:"-"`
	// Unchecked are the classes written live that the parse serves in shadow (CS2, Serve), sorted.
	Unchecked []string `json:"-"`
}

// declares reports whether the repository declares class name: for a bound repository, a bound
// name, resolved or not (B9, plan PR7); otherwise a declared class.
func (r *Repository) declares(name string) bool {
	if len(r.Bound) > 0 {
		return slices.Contains(r.Bound, name)
	}
	_, ok := r.Classes[name]
	return ok
}

// Class is the repository's class name, and whether it declares it. A nil repository (one the
// config does not serve, RepositoryFor) declares none.
func (r *Repository) Class(name string) (Class, bool) {
	if r == nil {
		return Class{}, false
	}
	cl, ok := r.Classes[name]
	return cl, ok
}

// EgressProfiles are the built-in run-kind registry profiles a run may request on top of github.
var EgressProfiles = []string{"pypi", "npm", "golang", "crates", "maven", "node"}

// InstallEgressProfiles are the built-in install-only profiles (toolchain egress design D2):
// reachable only during the install window in kubernetes mode, never by the agent.
var InstallEgressProfiles = []string{"terraform", "opentofu", "jsdelivr"}

// Egress profile kinds and caps (toolchain egress design D1).
const (
	EgressProfileRun       = "run"
	EgressProfileInstall   = "install"
	MaxRunEgressProfiles   = 4
	MaxTotalEgressProfiles = 8
)

var egressProfileNameRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// EgressProfileKind returns the kind ("run" or "install") of a named egress profile and whether
// the platform defines it. A nil Config checks only the built-in run and install profiles.
func (c *Config) EgressProfileKind(name string) (string, bool) {
	if c != nil {
		if k, ok := c.EgressProfiles[name]; ok {
			return k, true
		}
	}
	if slices.Contains(EgressProfiles, name) {
		return EgressProfileRun, true
	}
	if slices.Contains(InstallEgressProfiles, name) {
		return EgressProfileInstall, true
	}
	return "", false
}

// Checks is what a check-enabled run of the repository requests beyond github (v3 feature 3,
// RC7): the platform names the egress, never the repository's own file.
// +kubebuilder:object:generate=true
type Checks struct {
	// +kubebuilder:validation:MaxItems=64
	// +kubebuilder:validation:items:MaxLength=1024
	Egress []string `json:"egress,omitempty"`
}

// Control is the pinned issue whose factory/stop label is the global stop (§6.1). Issue 0: none,
// and only the stop object stops the factory.
// +kubebuilder:object:generate=true
type Control struct {
	// +kubebuilder:validation:MaxLength=253
	Repository string `json:"repository,omitempty"`
	Issue      int    `json:"issue,omitempty"`
}

// IsMaintainer is whether login is one of the repository's maintainers; GitHub logins are
// case-insensitive.
func (r *Repository) IsMaintainer(login string) bool {
	if r == nil {
		return false // not served: nobody maintains it here
	}
	return slices.ContainsFunc(r.Maintainers, func(m string) bool { return strings.EqualFold(m, login) })
}

// NeedsMerger reports whether a class of the repository is live, in shadow or monitored: a
// monitor reads main's checks and writes labels through the merger App.
func (r *Repository) NeedsMerger() bool {
	if r == nil {
		return false
	}
	if r.ClassAuthority == ClassAuthorityRepository {
		return true // its classes arrive at run time, from its file
	}
	for _, cl := range r.Classes {
		if cl.Live || cl.Shadow || cl.Monitor != nil {
			return true
		}
	}
	return false
}

// AnyMonitored reports whether a class of the repository declares a monitor, whose outcome
// labels the merger writes in shadow too (merge gate R30).
func (r *Repository) AnyMonitored() bool {
	if r == nil {
		return false
	}
	if r.ClassAuthority == ClassAuthorityRepository {
		return true
	}
	for _, cl := range r.Classes {
		if cl.Monitor != nil {
			return true
		}
	}
	return false
}

// AwaitsVerification reports whether a class of the repository waits, after a merge, for an internal
// principal's verdict (monitor.verification).
func (r *Repository) AwaitsVerification() bool {
	if r == nil {
		return false
	}
	for _, cl := range r.Classes {
		if cl.Monitor != nil && cl.Monitor.Verification != nil {
			return true
		}
	}
	return false
}

// AnyLive reports whether a class of the repository is live.
func (r *Repository) AnyLive() bool {
	if r == nil {
		return false
	}
	for _, cl := range r.Classes {
		if cl.Live {
			return true
		}
	}
	return false
}

// Repos is the repository list, each cut-over repository's classes read from its source.
func (c *Config) Repos() []Repository { return c.withSource(c.Repositories) }

// withSource is rs with each cut-over repository's classes read from the source, on a copy: the
// config itself is never written. Without a cut-over repository it is rs.
func (c *Config) withSource(rs []Repository) []Repository {
	if c.classSource == nil || !c.PolicyManagement.Manages() ||
		!slices.ContainsFunc(rs, func(r Repository) bool { return r.ClassAuthority == ClassAuthorityRepository }) {
		return rs
	}
	out := slices.Clone(rs)
	for i := range out {
		if out[i].ClassAuthority == ClassAuthorityRepository {
			out[i].Classes, _ = c.classSource(out[i].Name)
		}
	}
	return out
}

// Primary is the first repository's name: RunLore's, until its config names one (v2 D6).
func (c *Config) Primary() string {
	if rs := c.Repos(); len(rs) > 0 {
		return rs[0].Name
	}
	return ""
}

// RepositoryFor is name's entry, matched case-insensitively as GitHub matches it, nil when the
// config does not serve name. An empty name with one entry is that entry, as one set of settings
// governed every task before the list (v2 D1). A name not listed is never given another
// repository's entry: after a publish removes it (factory resources D12), its tasks would be
// decided under the remaining repository's classes. Every caller handles nil by standing down.
func (c *Config) RepositoryFor(name string) *Repository {
	rs := c.Repos()
	if i := slices.IndexFunc(rs, func(r Repository) bool { return strings.EqualFold(r.Name, name) }); i >= 0 {
		return &rs[i]
	}
	if name == "" && len(rs) == 1 {
		return &rs[0]
	}
	return nil
}

// listed is name's entry, nil when the list does not name it (whatever its length).
func (c *Config) listed(name string) *Repository {
	rs := c.Repos()
	if i := slices.IndexFunc(rs, func(r Repository) bool { return strings.EqualFold(r.Name, name) }); i >= 0 {
		return &rs[i]
	}
	return nil
}

// ControlFor is the kill switch's issue; Issue 0 when there is none.
func (c *Config) ControlFor() Control { return c.Control }

// NeedsMerger reports whether a class of any repository is live or in shadow: deciding it reads
// checks through the merger App, so its key is then mandatory. With every class off it is optional.
func (c *Config) NeedsMerger() bool {
	return slices.ContainsFunc(c.Repos(), func(r Repository) bool { return r.NeedsMerger() })
}

// AnyFlux reports whether a class of any repository declares monitor.flux, so the factory reads
// Flux's objects on its cluster (MC7). None: no reader is built and nothing is read.
func (c *Config) AnyFlux() bool {
	for _, r := range c.Repos() {
		if r.ClassAuthority == ClassAuthorityRepository {
			return true // its file may declare monitor.flux
		}
		for _, cl := range r.Classes {
			if cl.Monitor != nil && cl.Monitor.Flux != nil {
				return true
			}
		}
	}
	return false
}

// AnyMonitored reports whether a class of any repository declares a monitor, so the merger App
// labels its merges' outcomes (merge gate R30, MC13) before any class is live.
func (c *Config) AnyMonitored() bool {
	return slices.ContainsFunc(c.Repos(), func(r Repository) bool { return r.AnyMonitored() })
}

// AnyLive reports whether a class of any repository is live, so the merger App merges and labels (v2 D1).
func (c *Config) AnyLive() bool {
	return slices.ContainsFunc(c.Repos(), func(r Repository) bool { return r.AnyLive() })
}

// AnyCheckReruns reports whether any repository re-runs a cancelled check, which needs the
// merger App's actions: write.
func (c *Config) AnyCheckReruns() bool {
	return slices.ContainsFunc(c.Repos(), func(r Repository) bool { return r.Merge.CheckReruns > 0 })
}

// AnyGateStatus reports whether any repository posts the gate's commit status, which needs the
// merger App's statuses: write.
func (c *Config) AnyGateStatus() bool {
	return slices.ContainsFunc(c.Repos(), func(r Repository) bool { return r.Merge.PostsGateStatus() })
}

// Defaults for the unserved-label poller (#784, D11).
const (
	defaultPollUnserved            = 10 * time.Minute
	defaultUnservedLabel           = "factory/ready"
	defaultUnservedMaxRepositories = 50
)

// Poll is how often each loop runs.
type Poll struct {
	Issues   Duration  `json:"issues"`
	Tasks    Duration  `json:"tasks"`
	Meter    Duration  `json:"meter"`
	Unserved *Duration `json:"unserved,omitempty"`
	// Projects is the project poller's period; unset, 60s.
	Projects *Duration `json:"projects,omitempty"`
}

// UnservedInterval returns how often the unserved-label poller runs, or 0 when disabled (D11).
func (p Poll) UnservedInterval() time.Duration {
	if p.Unserved == nil {
		return defaultPollUnserved
	}
	return p.Unserved.Duration
}

// Unserved configures the leader-only poller that answers factory/ready on repositories the
// factory App is installed on but does not serve (#784, D11).
type Unserved struct {
	// Label is the single factory-wide label watched on unserved repositories (A4).
	Label string `json:"label,omitempty"`
	// MaxRepositories caps how many installation repositories the poller scans before turning
	// itself off with one warning (an org-wide install).
	MaxRepositories int `json:"maxRepositories,omitempty"`
}

// Harness names accepted by AgentRun, factory config, intake, and API requests.
const (
	HarnessOpenHands = harness.OpenHands
	HarnessOpenCode  = harness.OpenCode
	HarnessCodex     = harness.Codex
)

// ValidHarness reports whether h is a supported harness name.
func ValidHarness(h string) bool { return harness.Valid(h) }

// Defaults apply when triage leaves a value open. A workflow names the template and the tier: the
// two keys that did were removed (WF9, WF13).
// +kubebuilder:object:generate=true
type Defaults struct {
	// +kubebuilder:validation:MaxLength=253
	DataClass string `json:"dataClass"`
	// +kubebuilder:validation:MaxLength=253
	PredictedClass string `json:"predictedClass"`
	// Harness is the default harness for new tasks when no maintainer label or treatment arm overrides it.
	// Empty defaults to openhands.
	// +kubebuilder:validation:Enum=openhands;opencode;codex
	// +optional
	Harness string `json:"harness,omitempty"`
}

// DefaultHarness returns the configured default harness, or openhands when unset.
func (c *Config) DefaultHarness() string {
	if c != nil && c.Defaults.Harness != "" {
		return c.Defaults.Harness
	}
	return HarnessOpenHands
}

// Triage is phase 4's classification config (§2, §5.2). The task classifier's classifierURL was
// removed (WF9): every task takes the static standard tier.
type Triage struct {
	// OD-14: this share of tasks runs at tier-frontier whatever C7 says.
	ControlPercent int `json:"controlPercent"`
}

// MergePause stops automatic policy decisions with a maintainer-visible reason.
type MergePause struct {
	// Reason is the operator's short explanation of the pause.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=200
	Reason string `json:"reason"`
}

// Merge is §5.1's merge actor and §6.4's rollback.
// +kubebuilder:object:generate=true
type Merge struct {
	// The 8 contexts classic protection requires, by name (GitHub Actions, app 15368).
	// +kubebuilder:validation:MaxItems=64
	// +kubebuilder:validation:items:MaxLength=1024
	// +optional
	RequiredChecks []string `json:"requiredChecks"`
	// The checks main's CI runs on push, watched on the merge commit. Not RequiredChecks: a
	// path-filtered push workflow never reports there, and absent must not mean pending (§6.4).
	// +kubebuilder:validation:MaxItems=64
	// +kubebuilder:validation:items:MaxLength=1024
	// +optional
	VerifyChecks []string `json:"verifyChecks"`
	// ContractCheck is the check run that proves a task's test contract (R21, TF7): required on
	// a task with a contract (row 2b), only reported on one without.
	// +kubebuilder:validation:MaxLength=1024
	// +optional
	ContractCheck string `json:"contractCheck,omitempty"`
	// +kubebuilder:validation:MaxLength=1024
	// +optional
	LeakScanCheck string `json:"leakScanCheck"` // R42: TruffleHog's check run, "Security scanning 🔒"
	// +kubebuilder:validation:MaxLength=253
	// +optional
	PolicyBotLogin string `json:"policyBotLogin"` // the status's expected creator
	// GateStatus makes the factory post the gate's verdict as a commit status on the pull request,
	// maku/merge-gate; nil means true (v4 step 8). Read it through PostsGateStatus.
	// +optional
	GateStatus *bool `json:"gateStatus,omitempty"`
	// PolicyBot true routes the gate through policy-bot, an opt-in (D11); nil means false (v4 step
	// 8). Without it maku/merge-gate is the status branch protection requires, which needs
	// gateStatus. Read it through UsesPolicyBot.
	// +optional
	PolicyBot *bool `json:"policyBot,omitempty"`
	// +kubebuilder:validation:MaxLength=253
	// +optional
	MergerLogin string `json:"mergerLogin"` // the arming actor, so the merge actor (R16)
	// MaxPerDay caps the repository's auto-merges a day, every live policy together (MR9): the
	// name a policy's own cap has. Read it through PerDay.
	// +kubebuilder:validation:Minimum=0
	// +optional
	MaxPerDay int `json:"maxPerDay,omitempty"`
	// +optional
	FixRuns int32 `json:"fixRuns"`
	// CheckReruns caps the re-runs of a cancelled required check per task; 0 hands it to a human
	// instead. Above 0 the merger App must hold actions: write.
	// +optional
	CheckReruns int32 `json:"checkReruns"`
	// +optional
	VerifyFor Duration `json:"verifyFor"` // 30m of main's CI after an auto-merge
	// AutoRevert merges the factory's own revert pull request at the original head GitHub created.
	// It replaces the deprecated live `revert` policy binding; unset is false.
	// +optional
	AutoRevert bool `json:"autoRevert,omitempty"`
	// Paused stops every automatic policy decision with a human-readable reason. A maintainer's
	// approve-to-merge review still arms; resume by removing this block.
	// +optional
	Paused *MergePause `json:"paused,omitempty"`
	// +optional
	RevertWindow Duration `json:"revertWindow"` // 7 days for a maintainer's factory/revert
	// AwaitingCIFor bounds a pull request's stay in AwaitingCI on a wait verdict (#182): past it,
	// a human is told which checks never reported. Omitted or 0s, Parse sets 24h (D2).
	// Read it through AwaitingCIBound.
	// +optional
	AwaitingCIFor *Duration `json:"awaitingCIFor,omitempty"`
	// +optional
	Breaker Breaker `json:"breaker"`
	// ApproveToMerge: a maintainer's APPROVED review of the current head arms the merger on an
	// agents pull request (human path AM1). Off, the approval hands off to a human merge.
	// +optional
	ApproveToMerge bool `json:"approveToMerge,omitempty"`
	// ApprovalReuse carries a bound maintainer approval from head A to a descendant head B when
	// deterministic path, ancestry and size rules all hold. Absent: no reuse.
	// +optional
	ApprovalReuse *ApprovalReuse `json:"approvalReuse,omitempty"`
	// FluxSource is the GitRepository that delivers the repository to the factory's cluster,
	// namespace/name: the source every monitor.flux of a bound MergePolicy watches (B2, Q14).
	// +optional
	// +kubebuilder:validation:MaxLength=1024
	FluxSource string `json:"fluxSource,omitempty"`
	// ConfigCheck controls the maku/config commit status on pull requests: advisory (the default
	// when unset) posts only when a factory configuration file changes; required posts on every
	// pull request head so a repository ruleset can require it.
	// +kubebuilder:validation:Enum=advisory;required
	// +optional
	ConfigCheck string `json:"configCheck,omitempty"`
}

const (
	// ConfigCheckAdvisory posts maku/config only on pull requests that touch a factory file.
	ConfigCheckAdvisory = "advisory"
	// ConfigCheckRequired posts maku/config on every pull request head so a ruleset can require it.
	ConfigCheckRequired = "required"
)

// Breaker is the circuit breaker's outcome window (R41, review G5): a class whose last Window
// merges hold MaxReverts reverts is demoted to human review, whatever the config.
// +kubebuilder:object:generate=true
type Breaker struct {
	Window     int `json:"window"`
	MaxReverts int `json:"maxReverts"`
	// MaxFollowUps: follow-up fixes and monitor regressions in the last Window merges that demote
	// a class (MC8); 0 counts none.
	MaxFollowUps int `json:"maxFollowUps,omitempty"`
	// RecoverAfter: a tripped class resumes once this many of its newest merges, all newer than the
	// newest bad one, are clean and mature (human path AM7); 0 keeps the window rule alone.
	RecoverAfter int `json:"recoverAfter,omitempty"`
}

// UsesPolicyBot reports whether the gate goes through policy-bot: only when policyBot is true (D11).
func (m Merge) UsesPolicyBot() bool { return m.PolicyBot != nil && *m.PolicyBot }

// PostsGateStatus reports whether the factory posts maku/merge-gate: unless gateStatus is false.
func (m Merge) PostsGateStatus() bool { return m.GateStatus == nil || *m.GateStatus }

// ConfigCheckMode returns the effective maku/config mode: "required" when set to required, else
// "advisory".
func (m Merge) ConfigCheckMode() string {
	if m.ConfigCheck == ConfigCheckRequired {
		return ConfigCheckRequired
	}
	return ConfigCheckAdvisory
}

// Tier is a model and its budgets. RunUSD and TaskUSD cap a run and a task in USD, priced by
// meter.prices, in place of RunTokens and TaskTokens; 0 keeps the token cap. With meter.prices
// set each defaults to RefUSD of its token cap.
// +kubebuilder:object:generate=true
type Tier struct {
	// +kubebuilder:validation:MaxLength=253
	Model      string  `json:"model"`
	RunTokens  int64   `json:"runTokens"`
	TaskTokens int64   `json:"taskTokens"`
	RunMinutes int64   `json:"runMinutes"`
	RunUSD     float64 `json:"runUSD,omitempty"`
	TaskUSD    float64 `json:"taskUSD,omitempty"`
}

// RefUSD is tokens reference tokens, in USD to the cent.
func RefUSD(tokens int64) float64 {
	return math.Round(float64(tokens)*RefUSDPerMToken/1e4) / 100
}

// MicroUSD is usd in the micro-dollars the Task CRD and the meter count in.
func MicroUSD(usd float64) int64 { return int64(math.Round(usd * 1e6)) }

// RefMicroUSD is tokens reference tokens in micro-USD, 1.7 a token: what the day ledger charges a
// run the meter cannot price, and reserves for a run capped in tokens (truthful costs TC7). Never
// $0 for an unknown model.
func RefMicroUSD(tokens int64) int64 { return int64(math.Round(float64(tokens) * RefUSDPerMToken)) }

// Price is a model's list price in USD per million tokens of each type the gateway reports.
// The gateway's input count includes the cache reads and writes, so each is priced once.
// +kubebuilder:object:generate=true
type Price struct {
	Input     float64 `json:"input"`
	CacheRead float64 `json:"cacheRead"`
	// CacheWrite prices cache_creation_input; omitted, the input rate (Z.ai bills no write).
	CacheWrite float64 `json:"cacheWrite,omitempty"`
	Output     float64 `json:"output"`
	// Source is the provider page the row was read from, an https URL, and CheckedAt the day it
	// was read, YYYY-MM-DD: provenance for the human who confirms a drift finding (truthful costs
	// TC1). Validated when present; the meter never reads them.
	// +kubebuilder:validation:MaxLength=1024
	Source string `json:"source,omitempty"`
	// +kubebuilder:validation:MaxLength=1024
	CheckedAt string `json:"checkedAt,omitempty"`
}

// Template is a team: the roles run in order on one branch.
// +kubebuilder:object:generate=true
type Template struct {
	// +kubebuilder:validation:MaxItems=64
	// +kubebuilder:validation:items:MaxLength=253
	Roles           []string `json:"roles"`
	MaxReviewRounds int32    `json:"maxReviewRounds,omitempty"`
	// ReviewerModel is the reviewer's gateway name whatever the implementer's tier; empty keeps
	// the other tier's model. The run keeps the other tier's caps.
	// +kubebuilder:validation:MaxLength=253
	ReviewerModel string `json:"reviewerModel,omitempty"`
}

// Caps bound the factory's throughput (§6.2).
// +kubebuilder:object:generate=true
type Caps struct {
	ActiveTasks    int `json:"activeTasks"`
	ConcurrentRuns int `json:"concurrentRuns"`
	TasksPerDay    int `json:"tasksPerDay"`
	MaxTextBytes   int `json:"maxTextBytes"`
	// How long a run that never started may sit Pending before the task escalates as
	// run_unschedulable (P): no other layer bounds it — activeDeadlineSeconds counts from the
	// pod's start, and the runs quota holds a run back forever. Defaulted when omitted, never left
	// open.
	MaxPendingMinutes int `json:"maxPendingMinutes"`
	// EscalatedHours is how long a task may wait Escalated for a maintainer before it is
	// Stopped (#61); otherwise it polls GitHub until its issue or pull request closes.
	// Omitted: 168. An explicit 0: no limit. A pointer tells the two apart.
	EscalatedHours *int `json:"escalatedHours,omitempty"`
	// AwaitingHumanWIP bounds the tasks waiting on a human review before the factory queues
	// more of the review-class work that produces them (§6.2's back-pressure on reviewers).
	// Required, never defaulted: a config that omits it fails its rollout (§4).
	AwaitingHumanWIP int `json:"awaitingHumanWIP"`
	// UpkeepAwaitingHumanWIP bounds routine tasks waiting on a human review; defaults to
	// max(1, AwaitingHumanWIP/2).
	// +kubebuilder:validation:Minimum=0
	// +optional
	UpkeepAwaitingHumanWIP int `json:"upkeepAwaitingHumanWIP,omitempty"`
	// PreferRevisions is CD22: while any task in the factory waits for a slot to run a revision
	// (a run that continues a task which already has one), a task whose next run is its first
	// waits with the reason waiting_revision_first. Caps still bind: this priority never overrides
	// a limit, and nothing is reserved — a first run gives up one slot-time. Off by default.
	PreferRevisions bool `json:"preferRevisions,omitempty"`
}

// UpkeepWIP returns the configured upkeep awaiting-human WIP cap, or max(1, AwaitingHumanWIP/2).
func (c Caps) UpkeepWIP() int {
	if c.UpkeepAwaitingHumanWIP > 0 {
		return c.UpkeepAwaitingHumanWIP
	}
	if c.AwaitingHumanWIP <= 0 {
		return 0
	}
	return max(1, c.AwaitingHumanWIP/2)
}

// Facts are what a terminal task tells its room about its dollars (CD23). A switch here lands with
// the code that reads it: both decoders refuse a key they do not know, so a file written for a
// later release fails this one's rollout instead of silently changing nothing.
// +kubebuilder:object:generate=true
type Facts struct {
	// FinalSpend is CD23: a terminal task requeues once at its last run's end plus the settle
	// window plus a margin, prices its runs again, and posts one fact whose dollars it will not
	// change — the facts key stops bucketing dollars for it. On unless the file says false (#279):
	// without it a status keeps the cost of the run's last read, short of its final calls.
	FinalSpend *bool `json:"finalSpend,omitempty"`
}

// Brief is what a revision brief quotes from GitHub beyond the room's own log (CD12). A switch here
// lands with the code that reads it: both decoders refuse a key they do not know, so a file written
// for a later release fails this one's rollout instead of silently changing nothing.
// +kubebuilder:object:generate=true
type Brief struct {
	// CIEvidence is CD12: a revision brief carries, fenced as untrusted data, what the open change
	// requests asked for and what the failing checks annotated — the reviewer's comments and the
	// failing job are the cheapest context a revision can have. Each is bounded by its read and
	// cleaned where it is rendered, and a source the merger App cannot read leaves one sentence.
	// Off by default: a room that reads it needs the release that writes it.
	CIEvidence bool `json:"ciEvidence,omitempty"`
}

// Budgets are the admission-time caps SP3 owns (C5). The task cap is enforced unless the config
// writes enforceTask: false (owner, 2026-10-07: a shadow cap let a task run to 3.35 M of its 3 M);
// the principal's starts false, a week of shadow numbers first (OD-10, R3). The run cap is always
// enforced by the meter. The days are in USD (truthful costs TC5): the day ledger counts each
// run's priced cost, a cache read at its own rate.
// +kubebuilder:object:generate=true
type Budgets struct {
	EnforceTask      bool    `json:"enforceTask"`
	EnforcePrincipal bool    `json:"enforcePrincipal"`
	FactoryDailyUSD  float64 `json:"factoryDailyUSD"`
	HumanDailyUSD    float64 `json:"humanDailyUSD"`
	// UpkeepDailyUSD bounds cron routine spend under system:upkeep (Q15). Omitted:
	// min(10.00, 0.25*FactoryDailyUSD). Explicit 0 disables cron routine spend.
	// +kubebuilder:validation:Minimum=0
	// +optional
	UpkeepDailyUSD *float64 `json:"upkeepDailyUSD,omitempty"`
	// PerPerson is v2's per-person caps: off, every run is admitted as before.
	PerPerson PerPerson `json:"perPerson"`
	// The token days the USD days replaced (#155), accepted for one release so that a file
	// written for the previous one still loads: Parse names each in Config.Ignored and clears it.
	IgnoredFactoryDaily *int64 `json:"factoryDaily,omitempty"`
	IgnoredHumanDaily   *int64 `json:"humanDaily,omitempty"`
	// sponsoredDays is each sponsored principal's day in micro-USD, set by Parse (R7).
	sponsoredDays map[string]int64 `json:"-"`
}

// PerPerson charges each run to the person who caused it as well as to the fleet, in one ledger
// write (v2 per-person caps D2, D3). Enabled alone attributes and counts (shadow); a refusal also
// needs EnforcePrincipal (D8).
// +kubebuilder:object:generate=true
type PerPerson struct {
	Enabled bool `json:"enabled"`
	// DailyUSD is every person's day (D7: one value, no per-person override). Omitted: humanDailyUSD.
	DailyUSD float64 `json:"dailyUSD"`
	// IgnoredDailyTokens is the token day DailyUSD replaced, accepted for one release (Budgets).
	IgnoredDailyTokens *int64 `json:"dailyTokens,omitempty"`
}

// PrincipalFactory is the fleet's ledger key: the factory's own principal.
const PrincipalFactory = "system:factory"

// addSponsoredDay records a principal's day, a sponsored or an internal one's (R7).
func (b *Budgets) addSponsoredDay(s Sponsored) {
	if b.sponsoredDays == nil {
		b.sponsoredDays = map[string]int64{}
	}
	b.sponsoredDays[s.Principal()] = MicroUSD(s.DailyUSD)
}

// Sponsored is whether key is a declared sponsored or internal principal's: its day is a bound,
// never a shadow (F4, R7).
func (b Budgets) Sponsored(key string) bool { _, ok := b.sponsoredDays[key]; return ok }

// UpkeepDaily returns the cron upkeep daily budget in USD: the explicit value when set, else
// min(10.00, 0.25*FactoryDailyUSD).
func (b Budgets) UpkeepDaily() float64 {
	if b.UpkeepDailyUSD != nil {
		return *b.UpkeepDailyUSD
	}
	if b.FactoryDailyUSD <= 0 {
		return 0
	}
	return min(DefaultUpkeepDailyMaxUSD, 0.25*b.FactoryDailyUSD)
}

// DailyMicroUSD is the day of a ledger key, in the ledger's micro-USD: the fleet's for
// PrincipalFactory, the upkeep slice for PrincipalUpkeep, the person day for any other key while
// per-person caps are on, else humanDailyUSD.
func (b Budgets) DailyMicroUSD(principal string) int64 {
	switch principal {
	case PrincipalFactory:
		return MicroUSD(b.FactoryDailyUSD)
	case PrincipalUpkeep:
		return MicroUSD(b.UpkeepDaily())
	}
	if d, ok := b.sponsoredDays[principal]; ok {
		return d
	}
	if b.PerPerson.Enabled {
		return MicroUSD(b.PerPerson.DailyUSD)
	}
	return MicroUSD(b.HumanDailyUSD)
}

// Ignored is a key the file sets that this release accepts and ignores, and the key to use.
type Ignored struct{ Key, Use string }

// dropTokenDays clears the token days and names each one the file set.
func (b *Budgets) dropTokenDays() []Ignored {
	var out []Ignored
	for _, k := range []struct {
		v        **int64
		key, use string
	}{
		{&b.IgnoredFactoryDaily, "budgets.factoryDaily", "budgets.factoryDailyUSD"},
		{&b.IgnoredHumanDaily, "budgets.humanDaily", "budgets.humanDailyUSD"},
		{&b.PerPerson.IgnoredDailyTokens, "budgets.perPerson.dailyTokens", "budgets.perPerson.dailyUSD"},
	} {
		if *k.v != nil {
			out = append(out, Ignored{Key: k.key, Use: k.use})
			*k.v = nil
		}
	}
	return out
}

// Resume bounds the automatic resume of a run lost to its infrastructure (disruption design §4).
// +kubebuilder:object:generate=true
type Resume struct {
	// MaxPerTask is how many runs of one task the factory resumes on its own; past it the task
	// escalates as before. Defaulted when omitted.
	MaxPerTask int `json:"maxPerTask"`
}

// Scoper bounds a scoping run's exploration (harness roles HR2): the harness nudges the scoper to
// hand off at NudgeAt tool calls and ends the run at MaxToolCalls, as budget_calls. The factory
// writes both into the scoper brief's first line, which the harness reads. Each is defaulted alone
// when omitted. PlanTier picks the tier (model and run caps) the scoper runs at; unset is light.
// +kubebuilder:object:generate=true
type Scoper struct {
	NudgeAt      int `json:"nudgeAt,omitempty"`
	MaxToolCalls int `json:"maxToolCalls,omitempty"`
	// PlanTier is the tier whose model and run caps the scoper runs at (WR6): light, standard or
	// frontier; unset is light.
	// +kubebuilder:validation:Enum=light;standard;frontier
	PlanTier string `json:"planTier,omitempty"`
}

// PlanTierOr is the tier the scoper runs at: PlanTier when set, else light.
func (s Scoper) PlanTierOr() string {
	if s.PlanTier != "" {
		return s.PlanTier
	}
	return "light"
}

// The scoper's bounds when the config omits them (HR2), and the most a config may ask for.
const (
	DefaultScoperNudgeAt      = 25
	DefaultScoperMaxToolCalls = 40
	maxScoperToolCalls        = 200
)

// WithDefaults is s with each omitted bound at its default: Parse applies it, and so does a reader
// of a Config built without Parse, so a zero bound never reaches the harness.
func (s Scoper) WithDefaults() Scoper {
	if s.NudgeAt == 0 {
		s.NudgeAt = DefaultScoperNudgeAt
	}
	if s.MaxToolCalls == 0 {
		s.MaxToolCalls = DefaultScoperMaxToolCalls
	}
	return s
}

// Meter is where the run meter reads token usage (R12) and the gateway's 429s (R13).
type Meter struct {
	URL   string `json:"url"`
	Query string `json:"query"`
	// LogsURL is VictoriaLogs', where VL looks up which runs agent-router throttled.
	LogsURL string `json:"logsURL"`
	// ThrottleQuery is the LogsQL that names them: the last minutes of 429s with Envoy's RL
	// flag on agent-router, grouped by the verified identity header.
	ThrottleQuery string `json:"throttleQuery"`
	// Throttle is the other source of the gateway's 429s: a PromQL query on URL (GW10). Outside the
	// demo, it or the pair LogsURL and ThrottleQuery is required, never both.
	Throttle MeterThrottle `json:"throttle,omitzero"`
	// Prices are by the model that served the tokens (gen_ai_request_model, once Query groups by
	// it: ByModel), else by the tier's logical model (C5), which the run's claim names. Pricing a
	// run also needs Query grouped by gen_ai_token_type; an untyped reply meters in tokens.
	Prices map[string]Price `json:"prices,omitempty"`
}

// Runs is the runs kind, plus whether its runs call the model gateway with their own token.
type Runs struct {
	runwatch.Kind
	// GatewayIdentity states that each run calls the model gateway with
	// its own projected token, whose subject the gateway records as ar_agent, so the meter prices
	// it (GW10). It lifts the refusals of loops.<class>.models and loops.<class>.split there. The
	// run-controller's model.mode gateway is what makes it true; the umbrella checks they agree.
	GatewayIdentity bool `json:"gatewayIdentity,omitempty"`
	// Harnesses are the harnesses whose image the run-controller has (runController.images): a label,
	// a config key or a request naming another is refused. Unset, the two that came before this key.
	Harnesses []string `json:"harnesses,omitempty"`
	// AliasPresets is the gateway provider preset behind each alias, by data class, for a harness that
	// cannot call every provider. The umbrella checks it against maku-gateway's aliases. An alias it
	// omits has the preset ProviderOf knows, or none.
	AliasPresets map[string]map[string]string `json:"aliasPresets,omitempty"`
}

// MeterThrottle reads the gateway's 429s from meter.url (GW10).
type MeterThrottle struct {
	// PromQuery is an instant query on meter.url whose series name the runs the gateway answered
	// with a 429 lately, labelled ar_agent: the verified identity, never a client-supplied one.
	PromQuery string `json:"promQuery,omitempty"`
}

// Tracing is where task spans go (R46): the trace collector's platform port. Empty: tracing off.
type Tracing struct {
	OTLPEndpoint string `json:"otlpEndpoint"`
}

// Schedule starts a task from config (§1). The config is a gate path, so its text is trusted.
// +kubebuilder:object:generate=true
type Schedule struct {
	// +kubebuilder:validation:MaxLength=253
	Name string `json:"name"`
	// +kubebuilder:validation:MaxLength=1024
	Cron string `json:"cron"` // 5 fields, UTC
	// Class names the oracle policy that judges a probe schedule's tasks; unset otherwise (WF6).
	// +optional
	// +kubebuilder:validation:MaxLength=253
	Class string `json:"class,omitempty"`
	// Workflow is the workflow the schedule's tasks run; unset is quick (WF3).
	// +kubebuilder:validation:MaxLength=253
	Workflow string `json:"workflow,omitempty"`
	// +kubebuilder:validation:MaxLength=14336
	Text string `json:"text"`
	// +kubebuilder:validation:MaxLength=253
	DataClass string `json:"dataClass,omitempty"`
	// +kubebuilder:validation:MaxLength=1024
	Probe string `json:"probe,omitempty"` // "" or renovate-red
	// ProbeAuthor is the login whose open PRs the probe looks at; omitted: renovate[bot].
	// +kubebuilder:validation:MaxLength=253
	ProbeAuthor string `json:"probeAuthor,omitempty"`
}

// Groups names the two agents groups the run-request API admits (R23): the broker's config
// carries the same two values.
type Groups struct {
	Admin  string `json:"admin"`
	Member string `json:"member"`
}

// The two ways api.systemIssuerMode verifies a system token.
const (
	SystemIssuerJWKS        = "jwks"
	SystemIssuerTokenReview = "tokenreview"
)

// API is the run-request API's configuration (§4): what it binds, which repositories it
// accepts (OD-6), and how it authenticates callers (Task 5.1's Authenticator).
type API struct {
	Listen string `json:"listen"`
	// TLS serves the API over TLS 1.3 from this pair, re-read when it is renewed (S-1, D6): the
	// broker forwards each human's bearer token here. Absent, the API serves plaintext.
	TLS          *ServerTLS `json:"tls,omitempty"`
	Repositories []string   `json:"repositories"` // OD-6: cloud-native-ref only
	HumanIssuer  string     `json:"humanIssuer"`
	// HumanJWKS is optional when HumanIssuer is https: its discovery document names jwks_uri.
	HumanJWKS string `json:"humanJWKS"`
	// Files holding the rooms-proxy and maku client ids (from agents-secrets).
	ClientIDFiles []string `json:"clientIDFiles"`
	// ProjectIDFile holds the ZITADEL project id a sponsored token's aud must hold, as the broker's
	// human.projectIDFile pins the human path; required while api.sponsored is non-empty. It is
	// the zitadel preset's audience file.
	ProjectIDFile string `json:"projectIDFile,omitempty"`
	// Preset is "" or "zitadel" (today's token rules), or "generic": any OIDC issuer, its groups
	// read from RolesClaim (v4 D8). It mirrors the broker's human.preset.
	Preset string `json:"preset,omitempty"`
	// TokenUse is what the broker forwards and maku sends: "id", an ID token whose aud holds a
	// client of ClientIDFiles (generic's default), or "access" (zitadel's only one).
	TokenUse string `json:"tokenUse,omitempty"`
	// Audience, or AudienceFile read at use, is the aud value a human access token (token use
	// access) and a sponsored token must hold under preset generic.
	Audience     string `json:"audience,omitempty"`
	AudienceFile string `json:"audienceFile,omitempty"`
	// RolesClaim names the claim holding Groups' values, or an RFC 6901 pointer to it: required
	// with preset generic.
	RolesClaim string `json:"rolesClaim,omitempty"`
	// SponsoredClientClaim names the claim holding a sponsored token's client id under preset
	// generic, for an IdP that puts it elsewhere than azp or client_id: cid (Okta) or appid (Entra).
	SponsoredClientClaim string `json:"sponsoredClientClaim,omitempty"`
	// Groups defaults to agents-admin and agents-member.
	Groups Groups `json:"groups"`
	// Empty today (R23): no system caller of POST /v1/runs exists.
	SystemIssuer string `json:"systemIssuer,omitempty"`
	SystemJWKS   string `json:"systemJWKS,omitempty"`
	// SystemIssuerMode is how a system token is verified: "" or "jwks", against systemIssuer and
	// systemJWKS; "tokenreview", the apiserver reviews it (a cluster whose issuer is unreachable, such
	// as kind or k3d: the demo, D33), with neither set.
	SystemIssuerMode string            `json:"systemIssuerMode,omitempty"`
	SystemPrincipals map[string]string `json:"systemPrincipals,omitempty"`
	// Access is v2 D4's lookup: the broker's GitHub account links that resolve a caller to their
	// GitHub login (v4 D8), and how long an answer is trusted. Without it the
	// API refuses every human run: write on the repository is checked, never assumed.
	Access *Access `json:"access,omitempty"`
	// SystemRepositories is v2 D6: the repositories each system principal (a systemPrincipals
	// value) may start runs on. A principal it does not list may start none.
	SystemRepositories map[string][]string `json:"systemRepositories,omitempty"`
	// Sponsored is factory interfaces F4: the service accounts that may start tasks through
	// POST /v1/tasks, each bound to a maintainer. Empty ships: the route is a 404 (D4).
	Sponsored []Sponsored `json:"sponsored,omitempty"`
	// InternalPrincipals are sponsored principals allowed internal data (RunLore agent-to-agent
	// RA2): empty ships, and POST /v1/tasks stays a 404 while this and Sponsored are both empty (D4).
	InternalPrincipals []InternalPrincipal `json:"internalPrincipals,omitempty"`
}

// The api block's presets (v4 D8), as the broker's human block names them.
const (
	PresetZITADEL = "zitadel"
	PresetGeneric = "generic"
)

// The token uses (v4 D8, PR3).
const (
	TokenUseID     = authn.TokenUseID
	TokenUseAccess = authn.TokenUseAccess
)

// EffectivePreset is the configured preset; an empty one is zitadel.
func (a API) EffectivePreset() string {
	if a.Preset == "" {
		return PresetZITADEL
	}
	return a.Preset
}

// EffectiveTokenUse is the configured token use, else the preset's: zitadel's access, generic's id.
func (a API) EffectiveTokenUse() string {
	switch {
	case a.TokenUse != "":
		return a.TokenUse
	case a.EffectivePreset() == PresetGeneric:
		return TokenUseID
	}
	return TokenUseAccess
}

// validatePreset checks the keys each preset reads, naming both keys where an old and a new one
// conflict (D25).
func (a API) validatePreset(bad func(string, ...any)) {
	if !authn.ValidRolesClaim(a.RolesClaim) {
		bad("api.rolesClaim: not a claim name or an RFC 6901 pointer (~0 and ~1 are its only escapes)")
	}
	if cc := a.SponsoredClientClaim; cc != "" && !authn.ValidClientClaim(cc) {
		bad("api.sponsoredClientClaim: %q is not cid, azp, client_id or appid", cc)
	}
	switch a.EffectivePreset() {
	case PresetZITADEL:
		if a.SponsoredClientClaim != "" {
			bad("api.sponsoredClientClaim: the zitadel preset names the client in azp or client_id")
		}
		if a.Audience != "" {
			bad("api.audience: the zitadel preset's audience is api.projectIDFile")
		}
		if a.AudienceFile != "" {
			bad("api.audienceFile: the zitadel preset's audience is api.projectIDFile")
		}
		if a.TokenUse != "" && a.TokenUse != TokenUseAccess {
			bad("api.tokenUse: the zitadel preset uses access")
		}
	case PresetGeneric:
		if a.RolesClaim == "" {
			bad("api.rolesClaim is required with preset generic (the claim holding groups.admin and groups.member)")
		}
		if a.ProjectIDFile != "" {
			bad("api.projectIDFile: the zitadel preset's; use api.audienceFile with tokenUse access")
		}
		if a.Audience != "" && a.AudienceFile != "" {
			bad("api.audience, api.audienceFile: set one, not both")
		}
		switch a.EffectiveTokenUse() {
		case TokenUseAccess:
			if a.Audience == "" && a.AudienceFile == "" {
				bad("api.audience, api.audienceFile: tokenUse access needs exactly one (an aud value every human token must hold)")
			}
		case TokenUseID:
		default:
			bad("api.tokenUse: %q is not id or access", a.TokenUse)
		}
	default:
		bad("api.preset: %q is not zitadel or generic", a.Preset)
	}
}

// ServerTLS is a listener's key pair: two mounted files, re-read on renewal. Both are set, or the
// block is absent.
type ServerTLS struct {
	CertFile string `json:"certFile"`
	KeyFile  string `json:"keyFile"`
}

// Access is api.access (v2 D4). The caller's GitHub login comes from the broker's GitHub account
// links (Links: broker, GET /v1/links/github), the only identity source (v4 D8).
type Access struct {
	Links string   `json:"links,omitempty"`
	TTL   Duration `json:"ttl"`
}

// LinksBroker is api.access.links' one value: the broker's GitHub account links.
const LinksBroker = "broker"

// Sponsored is one sponsored principal (F4, R1): a ZITADEL service account, recognised by its
// client id, whose tasks are charged to system:<name> and bounded by a day, a per-request ceiling
// in USD, and how many of its tasks may be open at once. Sponsor is the maintainer accountable
// for it; a link names who may sponsor one request instead (R9).
type Sponsored struct {
	// +kubebuilder:validation:MaxLength=253
	Name         string   `json:"name"`
	ClientIDFile string   `json:"clientIDFile"`
	Sponsor      string   `json:"sponsor"`
	Repositories []string `json:"repositories"`
	DailyUSD     float64  `json:"dailyUSD"`
	MaxCostUSD   float64  `json:"maxCostUSD"`
	// MaxOpenTasks bounds the principal's api tasks not yet ended: each one files an issue and
	// takes a slot of caps.tasksPerDay, which humans share (C21). Omitted: 3.
	MaxOpenTasks int        `json:"maxOpenTasks,omitempty"`
	OnBehalfOf   OnBehalfOf `json:"onBehalfOf,omitzero"`
}

// DefaultSponsoredOpenTasks is maxOpenTasks when the config omits it.
const DefaultSponsoredOpenTasks = 3

// OnBehalfOf maps an external user to the maintainer login who sponsors their request (R9).
type OnBehalfOf struct {
	// Slack maps "<team id>/<user id>" to a maintainer's GitHub login.
	Slack map[string]string `json:"slack,omitempty"`
	// SlackLinks also reads a Slack user the map does not list from the broker's self-serve link
	// records: the linked account's current GitHub login sponsors, still held to the maintainers.
	// The map wins over a link. Needs api.access, which resolves the login.
	SlackLinks bool `json:"slackLinks,omitempty"`
}

// Principal is the ledger key and requestedBy of the principal's tasks.
func (s Sponsored) Principal() string { return "system:" + s.Name }

// OpenTaskCap is how many of the principal's tasks may be open at once; a hand-built config reads
// the default too.
func (s Sponsored) OpenTaskCap() int {
	if s.MaxOpenTasks == 0 {
		return DefaultSponsoredOpenTasks
	}
	return s.MaxOpenTasks
}

// SponsoredBy is principal's declaration, nil when the config declares none.
func (c *Config) SponsoredBy(principal string) *Sponsored {
	for i := range c.API.Sponsored {
		if c.API.Sponsored[i].Principal() == principal {
			return &c.API.Sponsored[i]
		}
	}
	return nil
}

// InternalPrincipal is an internal principal (RunLore agent-to-agent RA2): a sponsored principal
// allowed dataClass internal, whose tasks take the investigate template, gated by the finding's
// confidence and a count of tasks a day (RA3). Its other keys are a sponsored principal's.
type InternalPrincipal struct {
	Sponsored
	MinConfidence float64 `json:"minConfidence"`
	DailyTasks    int     `json:"dailyTasks"`
	// Verification admits POST /v1/tasks/{task}/verification for this principal (RA11).
	Verification bool `json:"verification,omitempty"`
	// PublishStarts lets a maintainer's factory/publish on the stub of this principal's api task
	// also start the fix task (K6).
	PublishStarts bool `json:"publishStarts,omitempty"`
}

// InternalBy is principal's internal declaration, nil when the config declares none.
func (c *Config) InternalBy(principal string) *InternalPrincipal {
	for i := range c.API.InternalPrincipals {
		if c.API.InternalPrincipals[i].Principal() == principal {
			return &c.API.InternalPrincipals[i]
		}
	}
	return nil
}

// PublishStarts reports whether factory/publish on the stub of a kind task requested by
// requestedBy also starts the fix: only an api task of an internal principal declaring it (K6, K9).
func (c *Config) PublishStarts(kind, requestedBy string) bool {
	if kind != "api" {
		return false
	}
	ip := c.InternalBy(requestedBy)
	return ip != nil && ip.PublishStarts
}

// PrincipalBy is the bounds of principal, sponsored or internal: every charge and cap reads it, so
// neither list is skipped.
func (c *Config) PrincipalBy(principal string) *Sponsored {
	if s := c.SponsoredBy(principal); s != nil {
		return s
	}
	if ip := c.InternalBy(principal); ip != nil {
		return &ip.Sponsored
	}
	return nil
}

// MaxTaskMicroUSD is the largest task cap any tier holds: no request's max_cost may exceed what a
// class could ever hold (R5); triage then applies the class's own.
func (c *Config) MaxTaskMicroUSD() int64 {
	var m int64
	for _, t := range c.Tiers {
		m = max(m, MicroUSD(t.TaskUSD))
	}
	return m
}

var (
	// slackLinkRE is a Slack team and user id pair.
	slackLinkRE = regexp.MustCompile(`^T[A-Z0-9]{2,20}/[UW][A-Z0-9]{2,20}$`)
	// githubLoginRE is a GitHub login the Task CRD's source.sponsor takes once lowercased: an
	// EMU login (an underscore) or one past 39 characters would load here and fail admission.
	githubLoginRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}$`)
)

func (c *Config) validateSponsored(bad func(string, ...any)) {
	which := "api.sponsored"
	if len(c.API.Sponsored) == 0 {
		which = "api.internalPrincipals"
	}
	declared := len(c.API.Sponsored)+len(c.API.InternalPrincipals) > 0
	switch {
	case !declared:
	case c.API.EffectivePreset() == PresetGeneric:
		if c.API.Audience == "" && c.API.AudienceFile == "" {
			bad("%s needs api.audience or api.audienceFile with preset generic: a token's audience is pinned", which)
		}
	case c.API.ProjectIDFile == "":
		bad("%s needs api.projectIDFile: a token's audience is pinned to the project", which)
	}
	if declared && len(c.Meter.Prices) == 0 {
		// Without prices a tier is capped in tokens and usdCapped never holds: a ceiling in dollars
		// would silently be a ceiling in nothing (C13).
		bad("%s needs meter.prices: a ceiling in USD needs priced runs", which)
	}
	system := slices.Collect(maps.Values(c.API.SystemPrincipals))
	seen, files := map[string]bool{}, map[string]string{}
	for _, s := range c.API.Sponsored {
		c.validatePrincipal(bad, "api.sponsored", s, seen, files, sponsored.IsReserved(s.Name) || slices.Contains(system, s.Principal()))
	}
	for _, ip := range c.API.InternalPrincipals {
		// R2: the name runlore is an internal principal's, and no other's.
		reserved := slices.Contains(system, ip.Principal()) || (sponsored.IsReserved(ip.Name) && ip.Name != "runlore")
		if !c.validatePrincipal(bad, "api.internalPrincipals", ip.Sponsored, seen, files, reserved) {
			continue
		}
		if len(ip.OnBehalfOf.Slack) > 0 || ip.OnBehalfOf.SlackLinks {
			bad("api.internalPrincipals.%s: onBehalfOf is not allowed: an internal principal speaks for its sponsor only", ip.Name)
		}
		if !finite(ip.MinConfidence) || ip.MinConfidence <= 0 || ip.MinConfidence > 1 {
			bad("api.internalPrincipals.%s: minConfidence must be in (0, 1]", ip.Name)
		}
		if ip.DailyTasks < 1 {
			bad("api.internalPrincipals.%s: dailyTasks must be 1 or more", ip.Name)
		}
	}
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// validatePrincipal checks the keys a sponsored and an internal principal share, under list; seen
// and files are shared across both lists, so a name and a client id file are one principal's. It
// reports whether the principal's identity was usable.
func (c *Config) validatePrincipal(bad func(string, ...any), list string, s Sponsored, seen map[string]bool, files map[string]string, isReserved bool) bool {
	switch {
	case !factoryRE.MatchString(s.Name):
		bad("%s: %q is not a DNS label", list, s.Name)
		return false
	case isReserved:
		bad("%s: %q is reserved", list, s.Name)
		return false
	case seen[s.Name]:
		bad("%s: %q is declared twice", list, s.Name)
		return false
	}
	seen[s.Name] = true
	if s.ClientIDFile == "" {
		bad("%s.%s: clientIDFile is required", list, s.Name)
	} else if other, ok := files[s.ClientIDFile]; ok {
		bad("%s.%s: clientIDFile %q is already used by %s", list, s.Name, s.ClientIDFile, other)
	} else {
		files[s.ClientIDFile] = s.Name
	}
	if !githubLoginRE.MatchString(s.Sponsor) {
		bad("%s.%s: sponsor %q is not a GitHub login", list, s.Name, s.Sponsor)
	}
	if s.OnBehalfOf.SlackLinks && c.API.Access == nil {
		bad("%s.%s: onBehalfOf.slackLinks needs api.access, which resolves a linked account's GitHub login", list, s.Name)
	}
	if len(s.Repositories) == 0 {
		bad("%s.%s: repositories is empty", list, s.Name)
	}
	for i, name := range s.Repositories {
		if slices.Contains(s.Repositories[:i], name) {
			bad("%s.%s: %q is listed twice", list, s.Name, name)
			continue
		}
		// Exact: admission matches the request's repository against this list as written, and
		// spec.repository becomes the repository the run's token is minted for (C22).
		r := c.listed(name)
		if r == nil || r.Name != name {
			bad("%s.%s: %q is not a listed repository, spelled as listed", list, s.Name, name)
			continue
		}
		if !r.IsMaintainer(s.Sponsor) {
			bad("%s.%s: sponsor %q is not a maintainer of %s", list, s.Name, s.Sponsor, r.Name)
		}
		for _, id := range slices.Sorted(maps.Keys(s.OnBehalfOf.Slack)) {
			login := s.OnBehalfOf.Slack[id]
			if !r.IsMaintainer(login) {
				bad("%s.%s: onBehalfOf.slack links %q to %q, not a maintainer of %s", list, s.Name, id, login, r.Name)
			}
		}
	}
	for _, id := range slices.Sorted(maps.Keys(s.OnBehalfOf.Slack)) {
		login := s.OnBehalfOf.Slack[id]
		if !slackLinkRE.MatchString(id) {
			bad("%s.%s: onBehalfOf.slack %q is not <team>/<user>", list, s.Name, id)
		}
		if !githubLoginRE.MatchString(login) {
			bad("%s.%s: onBehalfOf.slack links %q to %q, not a GitHub login", list, s.Name, id, login)
		}
	}
	if !finite(s.DailyUSD) || s.DailyUSD <= 0 || s.DailyUSD > c.Budgets.FactoryDailyUSD {
		bad("%s.%s: dailyUSD must be above 0 and at most factoryDailyUSD", list, s.Name)
	}
	if !finite(s.MaxCostUSD) || s.MaxCostUSD <= 0 || s.MaxCostUSD > s.DailyUSD {
		bad("%s.%s: maxCostUSD must be above 0 and at most dailyUSD", list, s.Name)
	}
	if s.MaxOpenTasks < 0 {
		bad("%s.%s: maxOpenTasks must be 1 or more (omitted: %d)", list, s.Name, DefaultSponsoredOpenTasks)
	}
	return true
}

// MaxAccessTTL is the longest a GitHub permission answer is trusted, and the default: the
// broker's room-visibility bound, so a revoked collaborator loses both within the same window.
const MaxAccessTTL = 5 * time.Minute

// RunLore is the intake of §1: findings become tasks when actionable, 5 a day (OD-9). Optional
// (R14): the zero value turns the intake off.
type RunLore struct {
	Listen        string  `json:"listen"`
	TokenFile     string  `json:"tokenFile"`
	MinConfidence float64 `json:"minConfidence"`
	DailyCap      int     `json:"dailyCap"`
	// Repository is where RunLore's issues are filed (v2 D6); omitted, the first listed.
	// +kubebuilder:validation:MaxLength=253
	Repository string `json:"repository,omitempty"`
}

// RunLoreRepository is the repository RunLore's findings become issues on: a system caller
// files where the config says, never where it asks (v2 D6).
func (c *Config) RunLoreRepository() string {
	if c.RunLore.Repository != "" {
		return c.RunLore.Repository
	}
	return c.Primary()
}

var (
	repoRE      = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)
	hostPortRE  = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?:[0-9]{1,5}$`)
	hostRE      = regexp.MustCompile(`^[A-Za-z0-9.-]+(:[0-9]{1,5})?$`) // a DNS name, an optional port
	schedNameRE = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)
	// factoryRE is the fence package's name syntax: a DNS label.
	factoryRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
)

// templateRoles are the AgentRun run roles accepted in legacy templates.<name>.roles.
func templateRoles() []string { return []string{"implementer", "reviewer", "tester", "triager"} }

// roles returns the built-in five roles (implementer, reviewer, tester, triager, scoper) plus any
// custom roles declared under Roles, sorted (WR11).
func (c *Config) roles() []string {
	out := []string{"implementer", "reviewer", "tester", "triager", "scoper"}
	if c == nil || len(c.Roles) == 0 {
		return out
	}
	for _, name := range slices.Sorted(maps.Keys(c.Roles)) {
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// Investigates reports whether template is R38's investigate path: its team starts with the
// triager, which only proposes. A missing template is no team, so it is not one.
func (c *Config) Investigates(template string) bool {
	roles := c.Templates[template].Roles
	return len(roles) > 0 && roles[0] == "triager"
}

// ReviewsOnly reports whether template is a lone read-only reviewer (phase F4): it posts one
// verdict comment on an existing pull request and never writes, pushes, or merges.
func (c *Config) ReviewsOnly(template string) bool {
	return slices.Equal(c.Templates[template].Roles, []string{"reviewer"})
}

// modelRE is a model name as meter.prices keys it: a C5 logical name or the model a gateway backend
// pins, written as its provider writes it (glm-5.3, deepseek/deepseek-chat, Qwen/Qwen3-Coder, llama3:8b).
var modelRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:@/-]{0,127}$`)

// ByModel is true when the meter's query groups by gen_ai_request_model, the model that served
// each token: meter.prices is then read by that model, and only a series without the label by
// the claim's logical model.
func (m Meter) ByModel() bool { return strings.Contains(m.Query, "gen_ai_request_model") }

// replicaBy matches a by (...) clause of the meter's query.
var replicaBy = regexp.MustCompile(`\bby\s*\(([^)]*)\)`)

// ByReplica is true when the meter's query has exactly one by (...) clause and it names pod or
// instance, as a whole word: the label that tells the gateway's replicas apart. The meter folds one
// baseline per series (D10) only then, since a series is exact only as one replica's counter. A
// second clause (an inner or outer aggregation that may sum the replicas again), a without clause,
// a matcher or a longer name (agent-pods) does not keep the replicas apart.
func (m Meter) ByReplica() bool {
	cs := replicaBy.FindAllStringSubmatch(m.Query, -1)
	if len(cs) != 1 {
		return false
	}
	for _, l := range strings.FieldsFunc(cs[0][1], func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' }) {
		if l == "pod" || l == "instance" {
			return true
		}
	}
	return false
}

// models are C5's logical names: the only names a tier's model or a template's reviewerModel may
// take, since both reach internal tasks too.
func models() []string {
	return []string{"agent-default", "tier-light", "tier-standard", "tier-frontier"}
}

// providerModel is a provider alias's one tier (v3 F15, F2: the run caps stay the tier's, and the
// gateway's local limit holds only at that tier) and the model its gateway backend pins
// (ai-native-ref's agent-gateway moonshot.yaml and mistral.yaml), which a by-model meter prices.
type providerModel struct{ tier, served, provider string }

// providerModels are the provider aliases (v3 F15, D9). Moonshot and DeepSeek process in China,
// Mistral in the EU and Gemini on Google's terms: each serves public data only, so loops models,
// workflows models and a judge name them, and only a public task is given one.
func providerModels() map[string]providerModel {
	// The served ids are ai-native-ref's agent-gateway model aliases (moonshot, mistral, gcp-0's
	// vertex, and deepseek), copied: when a backend pins another model, change both together.
	return map[string]providerModel{
		"kimi-frontier":     {"frontier", "k3.1-pro", "moonshot"},
		"mistral-standard":  {"standard", "mistral-medium-2604", "mistral"},
		"mistral-light":     {"light", "mistral-small-2603", "mistral"},
		"gemini-standard":   {"standard", "gemini-4-neon", "vertex"},
		"gemini-light":      {"light", "gemini-4-hydrogen", "vertex"},
		"deepseek-standard": {"standard", "deepseek-v4-pro", "deepseek"},
		"deepseek-light":    {"light", "deepseek-flash", "deepseek"},
	}
}

// IsAlias reports whether model is a gateway alias a run may name: C5's or a provider alias.
func IsAlias(model string) bool {
	return slices.Contains(models(), model) || PublicOnly(model)
}

// ProviderOf is the gateway provider preset a provider alias's backend uses (ai-native-ref's
// agent-gateway: moonshot, mistral, vertex); "" for a C5 name or an unknown alias.
func ProviderOf(model string) string { return providerModels()[model].provider }

// ServesHarness reports whether a task may run on the harness called name here: its image is
// configured (runs.harnesses).
func (c *Config) ServesHarness(name string) bool {
	if len(c.Runs.Harnesses) == 0 {
		return name == HarnessOpenHands || name == HarnessOpenCode
	}
	return slices.Contains(c.Runs.Harnesses, name)
}

// HarnessCannot reports whether the harness called name cannot call model for dataClass
// (harness.All says why); "" is the claim's own default, which this cannot judge.
func (c *Config) HarnessCannot(name, dataClass, model string) bool {
	h, ok := harness.ByName(name)
	return ok && !h.CanCall(cmp.Or(c.Runs.AliasPresets[dataClass][model], ProviderOf(model)))
}

// HarnessInstead is the harness of a task whose own cannot call model: the default, else OpenHands,
// which calls every provider.
func (c *Config) HarnessInstead(dataClass, model string) string {
	if d := c.DefaultHarness(); !c.HarnessCannot(d, dataClass, model) {
		return d
	}
	return HarnessOpenHands
}

// validateHarnesses: a harness the config names has its image, and an alias preset names an alias.
func (c *Config) validateHarnesses(bad func(string, ...any)) {
	for _, name := range c.Runs.Harnesses {
		if !ValidHarness(name) {
			bad("runs.harnesses: %q is not %s", name, harness.OneOf())
		}
	}
	if len(c.Runs.Harnesses) > 0 && !slices.Contains(c.Runs.Harnesses, HarnessOpenHands) {
		bad("runs.harnesses must hold %s, which runs what another harness cannot", HarnessOpenHands)
	}
	for _, f := range []struct{ key, name string }{
		{"defaults.harness", c.Defaults.Harness}, {"evaluation.treatmentHarness", c.Evaluation.TreatmentHarness},
	} {
		if h, ok := harness.ByName(f.name); ok && !c.ServesHarness(f.name) {
			bad("%s %s needs its image: set maku's runController.images.%s and add %s to runs.harnesses", f.key, f.name, h.ImageKey, f.name)
		}
	}
	for _, class := range slices.Sorted(maps.Keys(c.Runs.AliasPresets)) {
		if class != "public" && class != "internal" {
			bad("runs.aliasPresets: %q is not public or internal", class)
		}
		for _, alias := range slices.Sorted(maps.Keys(c.Runs.AliasPresets[class])) {
			if !IsAlias(alias) {
				bad("runs.aliasPresets.%s: %q is not a gateway alias", class, alias)
			}
		}
	}
}

// PublicOnly reports whether model is a provider alias, which only a public run may name.
func PublicOnly(model string) bool {
	_, ok := providerModels()[model]
	return ok
}

// judges are the names loops.<class>.judge may take: C5's, or a light provider alias (F3).
func judges() []string {
	j := models()
	for _, alias := range slices.Sorted(maps.Keys(providerModels())) {
		if providerModels()[alias].tier == "light" {
			j = append(j, alias)
		}
	}
	return j
}

// validateDemoMeter: a demo without a metrics backend (meter.url empty) meters nothing, so a cap in USD
// would silently be a cap in nothing. With meter.url set, the production rules apply unchanged.
func (c *Config) validateDemoMeter(bad func(string, ...any)) {
	if !c.Demo || c.Meter.URL != "" {
		return
	}
	const msg = "demo: %s needs a meter, and the demo has none"
	if len(c.Meter.Prices) > 0 {
		bad(msg, "meter.prices")
	}
	if len(c.API.Sponsored)+len(c.API.InternalPrincipals) > 0 {
		bad(msg, "api.sponsored and api.internalPrincipals ceilings in USD")
	}
	for _, name := range tiers() {
		if t := c.Tiers[name]; t.TaskUSD > 0 || t.RunUSD > 0 {
			bad(msg, "tier "+name+" runUSD and taskUSD")
		}
	}
	for _, name := range slices.Sorted(maps.Keys(c.Loops)) {
		if s := c.Loops[name].Split; s != nil && s.FamilyUSD != 0 {
			bad(msg, "loops."+name+".split.familyUSD")
		}
	}
}

// needsPrice: with meter.prices set, a provider alias must be priced: under the model its backend
// pins for a meter that prices by served model, else under its own name. An unpriced run would
// fall back to its token caps (F3, F8).
func (c *Config) needsPrice(bad func(string, ...any), key, alias string) {
	if len(c.Meter.Prices) == 0 {
		return
	}
	// A by-model meter reads the served model's row only: a row under the alias never prices a run.
	want := alias
	if c.Meter.ByModel() {
		want = providerModels()[alias].served
	}
	if _, ok := c.Meter.Prices[want]; !ok {
		bad("%s: %s needs meter.prices.%s", key, alias, want)
	}
}
func tiers() []string { return []string{"light", "standard", "frontier"} }

// templates is the Task CRD's template enum (api/factory/v1alpha1).
func templates() []string { return []string{"solo", "pair", "investigate", "review"} }

// The task outcomes a factory may offer (phase F). Unset is change.
const (
	OutcomeChange    = "change"
	OutcomePlanFirst = "plan-first"
	OutcomeReview    = "review"
	OutcomeReport    = "report"
)

// AllOutcomes returns the closed list of task outcomes.
func AllOutcomes() []string {
	return []string{OutcomeChange, OutcomePlanFirst, OutcomeReview, OutcomeReport}
}

// ValidOutcome reports whether s is a valid outcome name.
func ValidOutcome(s string) bool {
	return slices.Contains(AllOutcomes(), s)
}

// NormalizeOutcome maps an empty outcome to change.
func NormalizeOutcome(s string) string {
	if s == "" {
		return OutcomeChange
	}
	return s
}

// OutcomesOr returns the outcomes this factory offers, defaulting to [change].
func (c *Config) OutcomesOr() []string {
	if c == nil || len(c.Outcomes) == 0 {
		return []string{OutcomeChange}
	}
	return slices.Clone(c.Outcomes)
}

// OffersOutcome reports whether this factory offers outcome (empty is change).
func (c *Config) OffersOutcome(outcome string) bool {
	o := NormalizeOutcome(outcome)
	if o == OutcomeChange {
		return true
	}
	return slices.Contains(c.OutcomesOr(), o)
}

// Load reads and parses the file at path, resolving relative role briefs under path's directory.
func Load(path string) (*Config, error) {
	clean := filepath.Clean(path)
	raw, err := os.ReadFile(clean)
	if err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	return parse(raw, false, filepath.Dir(clean))
}

// CheckBlocks refuses a switch block (coordination, hardening, intake overlap), or a key inside
// it, written twice in raw. A caller that decodes raw into a map before Parse runs it first: the
// map has kept the last block silently by then (factory resources: Assemble).
func CheckBlocks(raw []byte) error {
	for _, block := range []string{"coordination", "hardening", "routines"} {
		if err := blockOnce(raw, block); err != nil {
			return fmt.Errorf("config: %w", err)
		}
	}
	if err := checkOverlapBlocks(raw); err != nil {
		return fmt.Errorf("config: %w", err)
	}
	if err := checkCapabilityBlocks(raw); err != nil {
		return err
	}
	return nil
}

// CheckShape refuses a file no resource can make servable: empty, not YAML, a key Config does not
// know, or a switch block written twice. It decodes strictly and does not validate, as the
// factory's resources may still supply what the file lacks (factory resources: D14).
func CheckShape(raw []byte) error {
	if err := CheckBlocks(raw); err != nil {
		return err
	}
	j, err := yaml.YAMLToJSON(raw)
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	if t := bytes.TrimSpace(j); len(t) == 0 || bytes.Equal(t, []byte("null")) {
		return errors.New("config: the file is empty")
	}
	if err := refuseLegacy(j); err != nil {
		return fmt.Errorf("config: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(j))
	dec.DisallowUnknownFields()
	var c Config
	if err := dec.Decode(&c); err != nil {
		return fmt.Errorf("config: %w", err)
	}
	return nil
}

// Parse decodes raw strictly, refusing unknown keys, then validates it and stamps its hash.
func Parse(raw []byte) (*Config, error) { return parse(raw, false, "") }

// ParseInDir is Parse with dir as the configuration directory for loading custom role briefs.
func ParseInDir(raw []byte, dir string) (*Config, error) { return parse(raw, false, dir) }

// ParseAssembled is Parse for resources.Assemble alone: a repository entry may carry the bound
// names and the bindings of its Repository object, which a config file never sets.
func ParseAssembled(raw []byte) (*Config, error) { return parse(raw, true, "") }

// ParseAssembledInDir is ParseAssembled with dir as the configuration directory for role briefs.
func ParseAssembledInDir(raw []byte, dir string) (*Config, error) { return parse(raw, true, dir) }

func parse(raw []byte, assembled bool, configDir string) (*Config, error) {
	if err := CheckBlocks(raw); err != nil {
		return nil, err
	}
	j, err := yaml.YAMLToJSON(raw)
	if err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	if err := refuseLegacy(j); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	// PR6: mergeDefaults fill each repository's merge at map level, before decoding, so a key
	// the entry omits and a key it sets are told apart. The hash stays the file's own.
	defaulted, taken, err := applyMergeDefaults(j)
	if err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(defaulted))
	dec.DisallowUnknownFields()
	c := Config{Budgets: Budgets{EnforceTask: true}} // decoding keeps a default the file omits
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	if err := c.normalize(); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	c.readWorkflows()
	c.applyCapabilityDefaults()
	for i := range c.Repositories {
		r := &c.Repositories[i]
		if !assembled && (r.Bound != nil || r.Bindings != nil) {
			return nil, fmt.Errorf("config: %s: bound and bindings are set by the factory from Repository objects: bind policies in a Repository's mergePolicies", r.Name)
		}
		if i < len(taken) {
			r.MergeDefaulted = taken[i]
		}
	}
	c.Runs.Kind = c.Runs.WithDefaults()
	if err := c.Runs.Validate(); err != nil {
		return nil, fmt.Errorf("config: runs: %w", err)
	}
	if c.Caps.MaxPendingMinutes == 0 {
		c.Caps.MaxPendingMinutes = defaultMaxPendingMinutes // the Pending bound never stays open (P)
	}
	if c.Caps.EscalatedHours == nil {
		c.Caps.EscalatedHours = new(defaultEscalatedHours)
	}
	if c.Caps.UpkeepAwaitingHumanWIP == 0 && c.Caps.AwaitingHumanWIP > 0 {
		c.Caps.UpkeepAwaitingHumanWIP = max(1, c.Caps.AwaitingHumanWIP/2)
	}
	if c.Facts.FinalSpend == nil {
		c.Facts.FinalSpend = new(true) // a room's cost is the ledger's, not a mid-run value (#279)
	}
	c.Ignored = c.Budgets.dropTokenDays()
	if c.Budgets.FactoryDailyUSD == 0 {
		c.Budgets.FactoryDailyUSD = defaultFactoryDailyUSD // OD-10
	}
	if c.Budgets.UpkeepDailyUSD == nil {
		v := c.Budgets.UpkeepDaily()
		c.Budgets.UpkeepDailyUSD = &v
	}
	if c.Budgets.HumanDailyUSD == 0 {
		c.Budgets.HumanDailyUSD = defaultHumanDailyUSD
	}
	if c.Budgets.PerPerson.DailyUSD == 0 {
		c.Budgets.PerPerson.DailyUSD = c.Budgets.HumanDailyUSD // D7: one day for every person
	}
	if c.Resume.MaxPerTask == 0 {
		c.Resume.MaxPerTask = defaultResumesPerTask
	}
	if c.Poll.Unserved == nil {
		c.Poll.Unserved = &Duration{Duration: defaultPollUnserved}
	}
	if c.Unserved.Label == "" {
		c.Unserved.Label = defaultUnservedLabel
	}
	if c.Poll.Projects == nil {
		c.Poll.Projects = &Duration{Duration: defaultPollProjects}
	}
	if c.Unserved.MaxRepositories == 0 {
		c.Unserved.MaxRepositories = defaultUnservedMaxRepositories
	}
	c.Scoper = c.Scoper.WithDefaults()
	c.Coordination.ApplyDefaults()
	c.Intake.Overlap.ApplyDefaults()
	c.CredProvider.ApplyDefaults()
	if c.Hardening.Mode == "" { // the block is absent: its UnmarshalJSON applied them otherwise
		c.Hardening.ApplyDefaults()
	}
	if len(c.Meter.Prices) > 0 { // without prices, a tier keeps its token cap (one release of compatibility)
		for name, t := range c.Tiers {
			if t.RunUSD == 0 {
				t.RunUSD = RefUSD(t.RunTokens)
			}
			if t.TaskUSD == 0 {
				t.TaskUSD = RefUSD(t.TaskTokens)
			}
			c.Tiers[name] = t
		}
	}
	if a := c.API.Access; a != nil && a.TTL.Duration == 0 {
		a.TTL.Duration = MaxAccessTTL
	}
	// demo: no identity provider, so no groups to default; Validate refuses a set one.
	if c.API.Groups.Admin == "" && !c.Demo {
		c.API.Groups.Admin = defaultAdminGroup
	}
	if c.API.Groups.Member == "" && !c.Demo {
		c.API.Groups.Member = defaultMemberGroup
	}
	for i := range c.Repositories {
		if m := &c.Repositories[i].Merge; m.AwaitingCIBound() == 0 { // D2: an unbounded wait holds a slot forever
			if m.AwaitingCIFor != nil {
				c.Warnings = append(c.Warnings, fmt.Sprintf("%s: merge.awaitingCIFor: 0s no longer means no bound: %s applies", c.Repositories[i].Name, defaultAwaitingCIFor))
			}
			m.AwaitingCIFor = &Duration{Duration: defaultAwaitingCIFor}
		}
		for j := range c.Repositories[i].Schedules {
			if s := &c.Repositories[i].Schedules[j]; s.ProbeAuthor == "" {
				s.ProbeAuthor = defaultProbeAuthor
			}
		}
	}
	c.configDir = configDir
	hadUserTemplates := len(c.Templates) > 0
	inherits := c.inheritanceWarnings() // the file's rows, before the shipped ones join them
	// A platform's own careful row that sets no tests key keeps the tester in the release that
	// adds the key, with a warning (WF13); the next minor reads tests by key only.
	var carefulTestsWarn string
	if row, ok := c.Loops[WorkflowCareful]; ok && !row.testsSet && !row.Tests && len(c.HarnessProfiles[WorkflowCareful].Stages) == 0 {
		row.Tests = true
		c.Loops[WorkflowCareful] = row
		carefulTestsWarn = "loops.careful: set tests: true to keep the tester; read by key from the next minor"
	}
	c.applyShippedWorkflows() // WF2: before Validate, so a profile may name a shipped template or row
	perDay := c.MergeGuardrails.WithDefaults().MaxPerDay
	for i := range c.Repositories {
		if c.Repositories[i].Merge.MaxPerDay == 0 {
			c.Repositories[i].Merge.MaxPerDay = perDay
		}
	}
	c.guardClasses()
	c.dropReservedLabels()
	c.holdUnprovenClasses() // before Validate, which refuses a live minor class with no proof
	if err := c.Validate(); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	c.serveUnchecked() // after Validate, which checks each class as written
	for _, s := range c.API.Sponsored {
		c.Budgets.addSponsoredDay(s)
	}
	for _, ip := range c.API.InternalPrincipals {
		c.Budgets.addSponsoredDay(ip.Sponsored)
	}
	if hadUserTemplates {
		c.Warnings = append(c.Warnings, "templates is deprecated: define each workflow with workflows.<name>.stages instead; refused from the next minor (WR11)")
	}
	for _, name := range slices.Sorted(maps.Keys(c.Templates)) {
		t := c.Templates[name]
		if i := slices.Index(t.Roles, "tester"); i >= 0 {
			t.Roles = slices.Delete(slices.Clone(t.Roles), i, i+1)
			c.Templates[name] = t
			c.Warnings = append(c.Warnings, fmt.Sprintf("template %s: tester is the test writer since v3 feature 4; dropped from the template, refused from the next minor (TO1)", name))
		}
	}
	c.Warnings = append(c.Warnings, inherits...)
	c.Warnings = append(c.Warnings, c.runLoreRoutineWarnings()...)
	if carefulTestsWarn != "" {
		c.Warnings = append(c.Warnings, carefulTestsWarn)
	}
	if !c.Meter.ByReplica() && (!c.Demo || c.Meter.Query != "") {
		c.Warnings = append(c.Warnings, "meter.query sums the gateway replicas into one series: the meter keeps its per-run reading, so a stale replica's return charges "+
			"its counter again (an over-count that can revoke a run under budget) and a replica restart loses that tick's growth, until the query keeps the replica label in its grouping, "+
			"e.g. sum by (ar_agent, gen_ai_request_model, gen_ai_token_type, pod) (D10)")
	}
	// GW10: a run without a gateway identity never reaches the meter's ar_agent.
	if c.Meter.URL != "" && !c.Runs.GatewayIdentity {
		c.Warnings = append(c.Warnings, "the meter prices no run of this runtime: its runs carry no gateway identity (runs.gatewayIdentity)")
	}
	// HR13 (the owner's ruling, 2026-11-12): an enforced repository whose runs hold a shared token
	// could still write directly, so enforcement would be advisory. Refused unless the runs get
	// per-run tokens (runTokens.perRun, v4 D10: each from the minter's role table).
	if c.Hardening.Enforcing() && !c.RunTokens.PerRun {
		return nil, fmt.Errorf("hardening.enforceOutputs needs per-run tokens: without runTokens.perRun the runs hold a shared token that can still write directly; " +
			"set runTokens.perRun (each run's token from the minter's role table), or leave enforceOutputs empty (HR13)")
	}
	sum := sha256.Sum256(j)
	c.Hash = hex.EncodeToString(sum[:])
	return &c, nil
}

// legacyKeys are the single-repository shape's top-level keys (v2 D1), removed in v4 step 8 (R7).
var legacyKeys = []string{"repository", "maintainers", "triggerLabel", "controlIssue", "classes", "merge", "schedules"}

// removedRunTokenKeys are runTokens' aliases of the agents App's pair, removed in v4 step 8 (D12),
// with the key that replaced each.
var removedRunTokenKeys = [][2]string{{"appIDFile", "github.agentsAppIDFile"}, {"privateKeyFile", "github.agentsKeyFile"}}

// ErrLearningRemoved is returned when a Factory or Repository config carries the removed spec.learning block (ADR-0063).
var ErrLearningRemoved = errors.New("spec.learning was removed (ADR-0063)")

// refuseLegacy names each single-repository key j holds at its top level, with the Repository
// object that replaced it, each removed runTokens alias, with its github.agents* key, and the ZITADEL
// reader's api.access.readerFile, with the broker's links, so the file fails on what it means rather
// than on an unknown field.
func refuseLegacy(j []byte) error {
	var top map[string]json.RawMessage
	if json.Unmarshal(j, &top) != nil {
		return nil // not an object: the strict decode reports it
	}
	var errs []error
	for _, k := range legacyKeys {
		if _, ok := top[k]; ok {
			errs = append(errs, fmt.Errorf("%s is the single-repository shape, removed (v2 D1): serve the repository from a Repository object, "+
				"which maku config migrate writes from this file (https://maku.build/docs/operate/upgrading/#the-single-repository-config)", k))
		}
	}
	var api struct {
		Access map[string]json.RawMessage `json:"access"`
	}
	if raw, ok := top["api"]; ok && json.Unmarshal(raw, &api) == nil {
		if _, ok := api.Access["readerFile"]; ok {
			errs = append(errs, errors.New("api.access.readerFile was removed in v4 step 8 (D8): the broker's GitHub account links are the only identity source; "+
				"set api.access.links: broker and remove readerFile (https://maku.build/docs/operate/upgrading/#the-zitadel-reader)"))
		}
	}
	var rt map[string]json.RawMessage
	if raw, ok := top["runTokens"]; ok && json.Unmarshal(raw, &rt) == nil {
		for _, k := range removedRunTokenKeys {
			if _, ok := rt[k[0]]; ok {
				errs = append(errs, fmt.Errorf("runTokens.%s was removed in v4 step 8: set %s (https://maku.build/docs/operate/upgrading/#the-old-app-keys)", k[0], k[1]))
			}
		}
	}
	errs = append(errs, refuseRemoved(top)...)
	if _, ok := top["learning"]; ok {
		var factoryName string
		if raw, ok := top["factory"]; ok {
			_ = json.Unmarshal(raw, &factoryName)
		}
		if factoryName == "" {
			factoryName = "config"
		}
		errs = append(errs, fmt.Errorf("%w: delete it from Factory/%s", ErrLearningRemoved, factoryName))
	}
	var repos []map[string]json.RawMessage
	if raw, ok := top["repositories"]; ok && json.Unmarshal(raw, &repos) == nil {
		for i, r := range repos {
			if _, ok := r["learning"]; ok {
				var repoName string
				if nr, ok := r["name"]; ok {
					_ = json.Unmarshal(nr, &repoName)
				}
				if repoName == "" {
					repoName = fmt.Sprintf("repositories[%d]", i)
				}
				errs = append(errs, fmt.Errorf("%w: delete it from Repository/%s", ErrLearningRemoved, repoName))
			}
		}
	}
	return errors.Join(errs...)
}

// normalize derives api.repositories from the repositories' names, so it is never written twice.
func (c *Config) normalize() error {
	if c.API.Repositories != nil {
		return errors.New("api.repositories is derived from repositories (v2 D1): remove it")
	}
	c.API.Repositories = make([]string, 0, len(c.Repositories))
	for _, r := range c.Repositories {
		c.API.Repositories = append(c.API.Repositories, r.Name)
	}
	return nil
}

// EscalatedLimit is how long a task may wait Escalated; 0 is no limit, which is also what a
// Config built without Parse means.
func (c *Config) EscalatedLimit() time.Duration {
	if c.Caps.EscalatedHours == nil {
		return 0
	}
	return time.Duration(*c.Caps.EscalatedHours) * time.Hour
}

// serveUnchecked serves in shadow every live class nothing checks (CS2): the classes a file
// declares itself reach the gate through no binding. A bound one is already served so.
func (c *Config) serveUnchecked() {
	for i := range c.Repositories {
		r := &c.Repositories[i]
		for _, name := range slices.Sorted(maps.Keys(r.Classes)) {
			cl, held := Serve(name, r.Classes[name])
			if held == nil {
				continue
			}
			r.Classes[name] = cl
			r.Unchecked = append(r.Unchecked, name)
			c.Warnings = append(c.Warnings, r.Name+": "+held.Reason+": "+held.Message)
		}
	}
}

// Validate reports every problem at once, so one rollout shows them all.
func (c *Config) Validate() error {
	var errs []error
	bad := func(f string, a ...any) { errs = append(errs, fmt.Errorf(f, a...)) }
	c.Coordination.Validate(bad)
	c.validateHardening(bad)
	c.validateSkillScan(bad)
	c.validateSkills(bad)
	c.validateRunTokens(bad)
	c.Intake.Overlap.Validate(bad)
	rs := c.Repos()
	switch {
	case len(rs) == 0:
		bad("repositories is empty: the factory has no repository to work on")
	case len(rs) > MaxRepositories:
		bad("this factory serves %d repositories, its limit: %d are listed", MaxRepositories, len(rs))
	}
	seenRepo, seenSchedule := map[string]bool{}, map[string]bool{}
	for i := range rs {
		if k := strings.ToLower(rs[i].Name); seenRepo[k] {
			bad("repository %s is listed twice", rs[i].Name)
		} else {
			seenRepo[k] = true
		}
		c.validateRepository(&rs[i], seenSchedule, bad)
	}
	c.validateCapabilities(seenRepo, bad)
	switch {
	case c.Factory == "":
		bad("factory is required: the name repositories' .github/maku.yaml give this factory (v2 D7)")
	case !factoryRE.MatchString(c.Factory):
		bad("factory %q is not a DNS label", c.Factory)
	}
	if ctl := c.ControlFor(); ctl.Issue < 0 {
		bad("control.issue must be 0 or more")
	} else if ctl.Issue > 0 && !seenRepo[strings.ToLower(ctl.Repository)] {
		bad("control.repository %q is not a listed repository", ctl.Repository)
	}
	logsSet := c.Meter.LogsURL != "" || c.Meter.ThrottleQuery != ""
	promSet := c.Meter.Throttle.PromQuery != ""
	demoMeterSet := c.Meter.URL != "" || c.Meter.Query != "" || logsSet || promSet
	meterRequired := !c.Demo || demoMeterSet // demo: a meter is all its keys or none; any one set brings the production rules
	for _, f := range []struct {
		key, value   string
		demoOptional bool // demo: the laptop has no metrics backend
	}{
		{"factoryLogin", c.FactoryLogin, false}, {"agentsLogin", c.AgentsLogin, false},
		{"roomsURL", c.RoomsURL, false}, {"broker.url", c.Broker.URL, false}, {"broker.caFile", c.Broker.CAFile, false},
		{"broker.tokenFile", c.Broker.TokenFile, false}, {"github.appIDFile", c.GitHub.AppIDFile, false},
		{"github.privateKeyFile", c.GitHub.PrivateKeyFile, false}, {"meter.url", c.Meter.URL, true}, {"meter.query", c.Meter.Query, true},
	} {
		if f.value == "" && (!f.demoOptional || meterRequired) {
			bad("%s is required", f.key)
		}
	}
	// GW10: the gateway's 429s come from one source, PromQL on meter.url or VictoriaLogs.
	switch {
	case !meterRequired:
	case promSet && logsSet:
		bad("meter.throttle.promQuery and meter.logsURL with meter.throttleQuery: choose one")
	case promSet:
	case !logsSet:
		bad("meter.throttle.promQuery, or meter.logsURL with meter.throttleQuery, is required")
	case c.Meter.LogsURL == "":
		bad("meter.logsURL is required")
	case c.Meter.ThrottleQuery == "":
		bad("meter.throttleQuery is required")
	}
	// GP-18: the broker serves TLS only, and the factory never talks to it in the clear; the demo too
	// (its chart generates the broker's CA).
	if u, err := url.Parse(c.Broker.URL); c.Broker.URL != "" && (err != nil || u.Host == "" || u.Scheme != "https") {
		bad("broker.url %q must be an https:// URL", c.Broker.URL)
	}
	if u, err := url.Parse(c.Meter.LogsURL); c.Meter.LogsURL != "" && (err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil) {
		bad("meter.logsURL %q must be an http:// or https:// URL without credentials", c.Meter.LogsURL)
	}
	c.validateDemoMeter(bad)
	// Narration posts roomsURL on public issues as the watch link: the rooms UI's origin over TLS,
	// with nothing a reader could be sent elsewhere by, and nothing that could break the markdown.
	// url.Parse accepts "(", ")", "<" and ">" in a host name; hostRE does not.
	// demo: http://localhost and http://127.0.0.1 also, the laptop's own port-forward.
	if u, err := url.Parse(c.RoomsURL); c.RoomsURL != "" && (err != nil || (u.Scheme != "https" &&
		(!c.Demo || u.Scheme != "http" || (u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1"))) || !hostRE.MatchString(u.Host) ||
		u.User != nil || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "") {
		bad("roomsURL must be https://<host>, without credentials, path or query: %q", c.RoomsURL)
	}
	for _, p := range []struct {
		key string
		d   Duration
	}{{"poll.issues", c.Poll.Issues}, {"poll.tasks", c.Poll.Tasks}, {"poll.meter", c.Poll.Meter}} {
		if p.d.Duration <= 0 {
			bad("%s must be positive", p.key)
		}
	}
	if c.Poll.Unserved != nil && c.Poll.Unserved.Duration < 0 {
		bad("poll.unserved must be >= 0")
	}
	if c.Unserved.MaxRepositories < 0 {
		bad("unserved.maxRepositories must be >= 0")
	}
	if c.Poll.Projects != nil && c.Poll.Projects.Duration <= 0 {
		bad("poll.projects must be positive")
	}
	c.Projects.validate(c.Repositories, bad)
	finite := func(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
	for _, name := range tiers() {
		t, ok := c.Tiers[name]
		switch {
		case !ok:
			bad("tier %s is missing", name)
		case !slices.Contains(models(), t.Model):
			bad("tier %s: model %q is not a C5 logical name", name, t.Model)
		case t.RunTokens < 1 || t.RunTokens > RunTokenCeiling:
			bad("tier %s: runTokens must be 1..%d", name, RunTokenCeiling)
		case t.TaskTokens < t.RunTokens:
			bad("tier %s: taskTokens below runTokens", name)
		case t.RunMinutes < 1 || t.RunMinutes > maxRunMinutes:
			bad("tier %s: runMinutes must be 1..%d", name, maxRunMinutes)
		case !finite(t.RunUSD) || t.RunUSD < 0:
			bad("tier %s: runUSD must be a positive amount", name)
		case !finite(t.TaskUSD) || t.TaskUSD < 0:
			bad("tier %s: taskUSD must be a positive amount", name)
		case t.TaskUSD > 0 && t.TaskUSD < t.RunUSD:
			bad("tier %s: taskUSD below runUSD", name)
		case t.RunUSD > 0 || t.TaskUSD > 0:
			// Refused rather than metered at $0: a cap nothing reaches. Priced by served model,
			// a run of a model the table lacks is capped in tokens and named at run time.
			if _, ok := c.Meter.Prices[t.Model]; !ok && !c.Meter.ByModel() {
				bad("tier %s: runUSD and taskUSD need meter.prices.%s", name, t.Model)
			}
		}
	}
	for model, p := range c.Meter.Prices {
		switch {
		case !modelRE.MatchString(model):
			bad("meter.prices: %q is not a model name", model)
		case !slices.Contains(models(), model) && !PublicOnly(model) && !c.Meter.ByModel():
			bad("meter.prices.%s: a served model's price needs meter.query grouped by gen_ai_request_model", model)
		case !finite(p.Input) || !finite(p.CacheRead) || !finite(p.Output) || !finite(p.CacheWrite) ||
			p.Input <= 0 || p.CacheRead <= 0 || p.Output <= 0 || p.CacheWrite < 0:
			bad("meter.prices.%s: input, cacheRead and output must be positive, cacheWrite 0 or more", model)
		}
		if u, err := url.Parse(p.Source); p.Source != "" && (err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil) {
			bad("meter.prices.%s: source %q is not an https:// URL", model, p.Source)
		}
		if _, err := time.Parse(time.DateOnly, p.CheckedAt); p.CheckedAt != "" && err != nil {
			bad("meter.prices.%s: checkedAt %q is not a YYYY-MM-DD date", model, p.CheckedAt)
		}
	}
	if len(c.Tiers) != len(tiers()) {
		bad("tiers are exactly light, standard and frontier")
	}
	for _, name := range slices.Sorted(maps.Keys(c.EgressProfiles)) {
		kind := c.EgressProfiles[name]
		if !egressProfileNameRE.MatchString(name) || name == "github" {
			bad("egressProfiles.%s: name must match %s and not be github", name, egressProfileNameRE.String())
		}
		if kind != EgressProfileRun && kind != EgressProfileInstall {
			bad("egressProfiles.%s: kind %q must be %q or %q", name, kind, EgressProfileRun, EgressProfileInstall)
		}
	}
	seenOutcome := map[string]bool{}
	for _, o := range c.Outcomes {
		if !ValidOutcome(o) {
			bad("outcomes: %q is not one of change, plan-first, review, report", o)
		} else if seenOutcome[o] {
			bad("outcomes: %q is listed more than once", o)
		}
		seenOutcome[o] = true
	}
	for name, t := range c.Templates {
		// The reconciler creates Tasks from these names, and the Task CRD's enum refuses any other.
		if !slices.Contains(templates(), name) {
			bad("template %s is not one of solo, pair, investigate, review", name)
		}
		if len(t.Roles) == 0 {
			bad("template %s has no roles", name)
		}
		for _, r := range t.Roles {
			if !slices.Contains(templateRoles(), r) {
				bad("template %s: unknown role %q", name, r)
			}
		}
		switch {
		case t.ReviewerModel == "":
		case !slices.Contains(t.Roles, "reviewer"):
			bad("template %s: reviewerModel needs a reviewer role", name)
		case !slices.Contains(models(), t.ReviewerModel):
			bad("template %s: reviewerModel %q is not a C5 logical name", name, t.ReviewerModel)
		}
		// R38 (owner default, 2026-09-27): a lone triager only proposes, and template review's lone
		// reviewer only posts a verdict (phase F4); every other template writes.
		if !slices.Contains(t.Roles, "implementer") && !slices.Equal(t.Roles, []string{"triager"}) &&
			(name != "review" || !slices.Equal(t.Roles, []string{"reviewer"})) {
			bad("template %s: only an implementer writes, so every template but a lone triager or review's lone reviewer has one", name)
		}
	}
	c.validateTriageTemplates(bad)
	if c.Defaults.DataClass != "public" && c.Defaults.DataClass != "internal" {
		bad("defaults.dataClass is public or internal")
	}
	if c.Defaults.PredictedClass == "" {
		bad("defaults.predictedClass is required")
	}
	if c.Defaults.Harness != "" && !ValidHarness(c.Defaults.Harness) {
		bad("defaults.harness %q is not %s", c.Defaults.Harness, harness.OneOf())
	}
	c.validateHarnesses(bad)
	if c.Triage.ControlPercent < 0 || c.Triage.ControlPercent > 100 {
		bad("triage.controlPercent must be 0..100")
	}
	// R16: the merger App's key is both files or neither — a half pair cannot mint a token —
	// and both are required once any class is live or shadow, whose decision reads checks
	// through it.
	anyMerge := c.NeedsMerger()
	switch {
	case (c.GitHub.MergerAppIDFile == "") != (c.GitHub.MergerKeyFile == ""):
		bad("github.mergerAppIDFile and github.mergerKeyFile are both set or both empty")
	case anyMerge && c.GitHub.MergerAppIDFile == "":
		bad("github.mergerAppIDFile: required by a live or shadow class")
	}
	if c.Caps.ActiveTasks < 1 || c.Caps.ConcurrentRuns < 1 || c.Caps.TasksPerDay < 1 {
		bad("caps must be positive")
	}
	if c.Caps.MaxTextBytes < 1 || c.Caps.MaxTextBytes > MaxTextCeiling {
		bad("caps.maxTextBytes must be 1..%d (R6)", MaxTextCeiling)
	}
	if c.Caps.MaxPendingMinutes < minMaxPendingMinutes || c.Caps.MaxPendingMinutes > maxRunMinutes {
		bad("caps.maxPendingMinutes must be %d..%d (P)", minMaxPendingMinutes, maxRunMinutes)
	}
	if c.Caps.EscalatedHours != nil && *c.Caps.EscalatedHours < 0 {
		bad("caps.escalatedHours must be 0 (no limit) or more (#61)")
	}
	if c.Caps.AwaitingHumanWIP < 1 {
		bad("caps.awaitingHumanWIP must be positive")
	}
	if c.Caps.UpkeepAwaitingHumanWIP < 0 || (c.Caps.AwaitingHumanWIP > 0 && c.Caps.UpkeepAwaitingHumanWIP > c.Caps.AwaitingHumanWIP) {
		bad("caps.upkeepAwaitingHumanWIP must be 0..caps.awaitingHumanWIP")
	}
	if c.Budgets.UpkeepDailyUSD != nil && (!finite(*c.Budgets.UpkeepDailyUSD) || *c.Budgets.UpkeepDailyUSD < 0 || *c.Budgets.UpkeepDailyUSD > c.Budgets.FactoryDailyUSD) {
		bad("budgets.upkeepDailyUSD must be 0..budgets.factoryDailyUSD")
	}
	for _, d := range []struct {
		key string
		usd float64
	}{
		{"budgets.factoryDailyUSD", c.Budgets.FactoryDailyUSD}, {"budgets.humanDailyUSD", c.Budgets.HumanDailyUSD},
		{"budgets.perPerson.dailyUSD", c.Budgets.PerPerson.DailyUSD},
	} {
		if !finite(d.usd) || MicroUSD(d.usd) < 1 { // the ledger counts micro-USD: less is no day at all
			bad("%s must be a positive amount", d.key)
		}
	}
	if c.Resume.MaxPerTask < 1 || c.Resume.MaxPerTask > maxResumesPerTask {
		bad("resume.maxPerTask must be 1..%d (disruption design §4)", maxResumesPerTask)
	}
	if s := c.Scoper; s.NudgeAt < 1 || s.NudgeAt >= s.MaxToolCalls || s.MaxToolCalls > maxScoperToolCalls {
		bad("scoper: 1 <= nudgeAt < maxToolCalls <= %d, got nudgeAt %d maxToolCalls %d (harness roles HR2)",
			maxScoperToolCalls, s.NudgeAt, s.MaxToolCalls)
	}
	if pt := c.Scoper.PlanTier; pt != "" && !slices.Contains(tiers(), pt) {
		bad("scoper.planTier %q is light, standard or frontier", pt)
	}
	// The run-request API (§4): the factory binary serves it from Task 5.4's wiring, so its
	// block is as required as the rest of this file. A human caller is verified against the
	// ZITADEL issuer and one of the rooms client ids; a system caller pairs issuer with JWKS.
	// demo: the factory API takes no human tokens, so none of the identity provider's keys are set.
	for _, f := range []struct {
		key, value string
		human      bool
	}{
		{"api.listen", c.API.Listen, false}, {"api.humanIssuer", c.API.HumanIssuer, true},
	} {
		if f.value == "" && (!c.Demo || !f.human) {
			bad("%s is required", f.key)
		}
	}
	// Without humanJWKS, an https issuer's discovery document names jwks_uri.
	if c.API.HumanJWKS == "" && !c.Demo && !httpsURL(c.API.HumanIssuer) {
		bad("api.humanJWKS is required unless api.humanIssuer is https:// (its discovery document names jwks_uri)")
	}
	a := c.API
	if c.Demo && (a.HumanIssuer != "" || a.HumanJWKS != "" || len(a.ClientIDFiles) > 0 || a.Groups.Admin != "" || a.Groups.Member != "" ||
		a.Preset != "" || a.TokenUse != "" || a.Audience != "" || a.AudienceFile != "" || a.RolesClaim != "" || a.SponsoredClientClaim != "") {
		bad("demo: the factory API takes no human tokens")
	}
	if !c.Demo {
		c.API.validatePreset(bad)
	}
	if c.Demo && c.API.Access != nil {
		bad("demo: api.access needs an identity provider")
	}
	if t := c.API.TLS; t != nil && (t.CertFile == "" || t.KeyFile == "") {
		bad("api.tls needs certFile and keyFile both: set both, or drop the block to serve plaintext")
	}
	if c.API.Groups.Admin == "" && !c.Demo {
		bad("api.groups.admin is required")
	}
	if c.API.Groups.Member == "" && !c.Demo {
		bad("api.groups.member is required")
	}
	if len(c.API.Repositories) == 0 {
		bad("api.repositories is empty: with none listed the API admits no repository")
	}
	for _, r := range c.API.Repositories {
		if !repoRE.MatchString(r) {
			bad("api.repository %q is not owner/name", r)
		}
	}
	if len(c.API.ClientIDFiles) == 0 && !c.Demo {
		bad("api.clientIDFiles is empty: the rooms-proxy and maku client ids name the human callers")
	}
	switch c.API.SystemIssuerMode {
	case SystemIssuerTokenReview:
		if c.API.SystemIssuer != "" || c.API.SystemJWKS != "" {
			bad("api.systemIssuerMode tokenreview takes no api.systemIssuer or api.systemJWKS: the apiserver is the issuer")
		}
		if len(c.API.SystemPrincipals) == 0 {
			bad("api.systemIssuerMode tokenreview needs api.systemPrincipals: with none, every reviewed ServiceAccount is refused")
		}
	case "", SystemIssuerJWKS:
		if (c.API.SystemIssuer == "") != (c.API.SystemJWKS == "") {
			bad("api.systemIssuer and api.systemJWKS are both set or both empty (R23)")
		}
	default:
		bad("api.systemIssuerMode %q is jwks or tokenreview", c.API.SystemIssuerMode)
	}
	if a := c.API.Access; a != nil {
		if a.Links != LinksBroker {
			bad("api.access.links must be broker: the broker's GitHub account links are the only identity source (v4 D8)")
		}
		if a.Links == LinksBroker && c.Broker.URL == "" {
			bad("api.access.links broker needs broker.url: the links are read from the broker's system API")
		}
		if a.TTL.Duration <= 0 || a.TTL.Duration > MaxAccessTTL {
			bad("api.access.ttl must be above 0 and at most %s (v2 D4)", MaxAccessTTL)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(c.API.SystemRepositories)) {
		if !slices.Contains(slices.Collect(maps.Values(c.API.SystemPrincipals)), id) {
			bad("api.systemRepositories: %q is not a systemPrincipals value", id)
		}
		for _, r := range c.API.SystemRepositories[id] {
			if c.listed(r) == nil {
				bad("api.systemRepositories.%s: %q is not a listed repository", id, r)
			}
		}
	}
	c.validateSponsored(bad)
	c.CredProvider.validate(bad)
	// §1's RunLore intake (FA-8): every replica serves it, like the API, so its block is as
	// required as api's once it is there. OD-9: the bar is real and the cap is stated; 0 admits
	// nothing. R14: absent altogether, the intake is off and serves nothing (RunLore reaches the
	// factory through api.internalPrincipals instead).
	if c.RunLore != (RunLore{}) {
		if c.RunLore.Listen == "" {
			bad("runlore.listen is required")
		}
		if c.RunLore.TokenFile == "" {
			bad("runlore.tokenFile is required")
		}
		if c.RunLore.MinConfidence <= 0 || c.RunLore.MinConfidence > 1 {
			bad("runlore.minConfidence must be in (0, 1] (OD-9)")
		}
		if c.RunLore.DailyCap < 0 {
			bad("runlore.dailyCap must be 0 or more")
		}
		if r := c.RunLore.Repository; r != "" && c.listed(r) == nil {
			bad("runlore.repository %q is not a listed repository", r)
		}
	}
	if c.Tracing.OTLPEndpoint != "" && !hostPortRE.MatchString(c.Tracing.OTLPEndpoint) {
		bad("tracing.otlpEndpoint %q is not host:port", c.Tracing.OTLPEndpoint)
	}
	c.validateRoles(bad)
	c.validateLoops(bad)
	c.validateMergePolicy(bad)
	c.validateEvaluation(bad)
	return errors.Join(errs...)
}

// validateRepository reports one entry's problems, each prefixed with its name.
func (c *Config) validateRepository(r *Repository, seenSchedule map[string]bool, report func(string, ...any)) {
	if !repoRE.MatchString(r.Name) {
		report("repository %q is not owner/name", r.Name)
	}
	bad := func(f string, a ...any) { report("%s: %s", r.Name, fmt.Sprintf(f, a...)) }
	if len(r.Maintainers) == 0 {
		bad("maintainers is empty: nobody could start a task")
	}
	// A maintainer starts tasks and revisions (Δ5): an App listed here could drive the factory
	// with its own output. The merger App joins this list when it is configured (phase 7).
	for _, m := range r.Maintainers {
		if strings.HasSuffix(strings.ToLower(m), "[bot]") || strings.EqualFold(m, c.FactoryLogin) || strings.EqualFold(m, c.AgentsLogin) ||
			strings.EqualFold(m+"[bot]", c.FactoryLogin) || strings.EqualFold(m+"[bot]", c.AgentsLogin) {
			bad("maintainer %q is an App: a bot never starts or revises a task", m)
		}
	}
	if r.TriggerLabel == "" {
		bad("triggerLabel is required")
	}
	c.validateAuthority(r, bad)
	if r.PrivateCode != nil && !r.PrivateCode.Acknowledged {
		bad("privateCode.acknowledged: false says nothing: set it to true, or remove privateCode (D3)")
	}
	if r.Screenshots != nil {
		r.Screenshots.validate(bad)
	}
	r.Access.validate(bad)
	r.Runtime.validate(bad)
	cutOver := r.ClassAuthority == ClassAuthorityRepository // its file declares the classes, read at run time
	for _, name := range slices.Sorted(maps.Keys(r.Classes)) {
		validateClass(name, r.Classes[name], bad)
	}
	if len(r.Checks.Egress) > MaxTotalEgressProfiles {
		bad("checks.egress: at most %d profiles, as the claim takes", MaxTotalEgressProfiles)
	}
	runProfiles := 0
	for i, p := range r.Checks.Egress {
		kind, ok := c.EgressProfileKind(p)
		if !ok || slices.Index(r.Checks.Egress, p) != i {
			bad("checks.egress: %q is not a configured egress profile, or is listed twice", p)
			continue
		}
		if kind == EgressProfileRun {
			runProfiles++
		}
	}
	if runProfiles > MaxRunEgressProfiles {
		bad("checks.egress: at most %d run profiles, as the claim takes", MaxRunEgressProfiles)
	}
	c.validateWorkflow(r, bad)
	if m := r.Merge; m.ContractCheck != "" && slices.Contains(m.RequiredChecks, m.ContractCheck) {
		bad("merge.contractCheck %q must not be one of merge.requiredChecks: it only reports on a task without a contract (TF7)", m.ContractCheck)
	}
	// §1 schedules. The name keys every task it starts, so names are unique across every
	// repository and C2-shaped;
	// the cron must parse to have slots at all.
	schedNames := map[string]bool{}
	for _, e := range r.Schedules {
		switch {
		case !schedNameRE.MatchString(e.Name):
			bad("schedule name %q must match ^[a-z0-9-]{1,40}$", e.Name)
		case seenSchedule[e.Name]:
			bad("schedule name %q is used twice", e.Name)
		}
		seenSchedule[e.Name] = true
		schedNames[e.Name] = true
		if _, err := cron.ParseStandard(e.Cron); err != nil {
			bad("schedule %s: cron %q does not parse", e.Name, e.Cron)
		}
		if e.Class != "" && !cutOver {
			if !r.declares(e.Class) {
				bad("schedule %s: class %q is not a declared policy", e.Name, e.Class)
			} else if cl, ok := r.Classes[e.Class]; ok && (cl.Oracle == nil || cl.Oracle.Probe == "") {
				bad("schedule %s: class %q has no oracle.probe: a schedule sets workflow, and names class only for an oracle policy", e.Name, e.Class)
			}
		}
		if e.Text == "" || len(e.Text) > c.Caps.MaxTextBytes {
			bad("schedule %s: text must be 1..%d bytes", e.Name, c.Caps.MaxTextBytes)
		}
		switch e.Probe {
		case "", "renovate-red":
		case "dead-links":
			if e.Class == "" {
				bad("schedule %s: probe dead-links needs class to name an oracle policy", e.Name)
			} else if cl, ok := r.Classes[e.Class]; !cutOver && (ok || !slices.Contains(r.Bound, e.Class)) && (cl.Oracle == nil || cl.Oracle.Probe != "dead-links") {
				bad("schedule %s: probe dead-links needs class %q to declare oracle.probe dead-links", e.Name, e.Class)
			}
		default:
			bad("schedule %s: probe %q is not renovate-red or dead-links", e.Name, e.Probe)
		}
		if e.Probe != "" && e.ProbeAuthor == "" {
			bad("schedule %s: probeAuthor is required with a probe", e.Name)
		}
		if e.DataClass != "" && e.DataClass != "public" && e.DataClass != "internal" {
			bad("schedule %s: dataClass %q is public or internal", e.Name, e.DataClass)
		}
	}
	seenRoutine := map[string]bool{}
	for _, b := range r.Routines {
		switch {
		case !routineNameRE.MatchString(b.Name):
			bad("routine name %q must match ^[a-z0-9]([-a-z0-9]{0,38}[a-z0-9])?$", b.Name)
		case seenRoutine[b.Name]:
			bad("routine %q is defined twice (%s)", b.Name, ReasonDefinedTwice)
		case schedNames[b.Name]:
			bad("routine %q is also a schedule (%s)", b.Name, ReasonDefinedTwice)
		}
		seenRoutine[b.Name] = true
		if b.Workflow != "" && !c.IsWorkflow(b.Workflow) {
			bad("routine %s: workflow %q is not a workflow", b.Name, b.Workflow)
		}
		for i, p := range b.Egress {
			if _, ok := c.EgressProfileKind(p); !ok || slices.Index(b.Egress, p) != i {
				bad("routine %s: egress %q is not a configured egress profile, or is listed twice", b.Name, p)
			} else if !slices.Contains(r.Checks.Egress, p) {
				bad("routine %s: egress %q is not in repository checks.egress", b.Name, p)
			}
		}
	}
	// §5.1's arming and §6.4's rollback. The merge gate is as required as the rest of the
	// file: a config that cannot say which checks gate the arming or who arms fails its rollout.
	if len(r.Merge.RequiredChecks) == 0 {
		bad("merge.requiredChecks is empty: arming waits for every context classic protection requires")
	}
	if len(r.Merge.VerifyChecks) == 0 {
		bad("merge.verifyChecks is empty: §6.4 watches these on the merge commit")
	}
	if m := r.Merge; !slices.Contains(m.RequiredChecks, m.LeakScanCheck) || !slices.Contains(m.VerifyChecks, m.LeakScanCheck) {
		bad("merge.leakScanCheck %q must be in merge.requiredChecks and merge.verifyChecks (R42)", r.Merge.LeakScanCheck)
	}
	if c.Demo && !r.Merge.PostsGateStatus() {
		bad("demo: merge.gateStatus must be true, or no gate verdict reaches the pull request")
	}
	if !r.Merge.UsesPolicyBot() && !r.Merge.PostsGateStatus() && !c.Demo { // the demo's own rule above names it
		bad("merge.policyBot: false needs merge.gateStatus: true: without policy-bot, maku/merge-gate is the status branch protection requires")
	}
	// MR6 on a class the config file declares; a bound class met it in finish, which drops the
	// binding rather than the repository.
	for _, name := range slices.Sorted(maps.Keys(r.Classes)) {
		if cl := r.Classes[name]; name != "revert" && (cl.Live || cl.Shadow) && !cl.Bounded(name) {
			bad("class %s: an evaluated policy needs allowedFiles or a diffShape (MR6)", name)
		}
	}
	for _, f := range []struct{ key, value string }{
		{"merge.policyBotLogin", r.Merge.PolicyBotLogin}, {"merge.mergerLogin", r.Merge.MergerLogin},
	} {
		if f.key == "merge.policyBotLogin" && !r.Merge.UsesPolicyBot() && f.value == "" {
			continue // no policy-bot, so no status creator to expect
		}
		if !strings.HasSuffix(strings.ToLower(f.value), "[bot]") {
			bad("%s %q must be a bot login", f.key, f.value)
		}
	}
	// D12, plan PR9: the merge actor is the App that signs the merge. Folded into the factory App,
	// any other login makes the gate read the factory's own merges as a human's.
	if c.MergerFolded() && !strings.EqualFold(r.Merge.MergerLogin, c.FactoryLogin) {
		bad("merge.mergerLogin must be factoryLogin when the merger signs with the factory App: %q is not %q", r.Merge.MergerLogin, c.FactoryLogin)
	}
	// RP3: the merger writes the promotion pull requests the recognizer accepts by their author, so
	// the agents App must never be it. The demo serves one App for every role.
	if !c.Demo && c.AgentsLogin != "" && strings.EqualFold(r.Merge.MergerLogin, c.AgentsLogin) {
		bad("merge.mergerLogin must not be agentsLogin: %q is the agents App, which never writes a promotion (RP3)", r.Merge.MergerLogin)
	}
	if s := r.Merge.FluxSource; s != "" && !sourceRE.MatchString(s) {
		bad("merge.fluxSource %q is not namespace/name", s)
	}
	switch r.Merge.ConfigCheck {
	case "", ConfigCheckAdvisory, ConfigCheckRequired:
	default:
		bad("merge.configCheck %q must be %q or %q", r.Merge.ConfigCheck, ConfigCheckAdvisory, ConfigCheckRequired)
	}
	r.Merge.validatePerDay(bad)
	if p := r.Merge.Paused; p != nil {
		if n := len([]rune(p.Reason)); n == 0 || n > 200 || strings.ContainsAny(p.Reason, "\r\n\x00") {
			bad("merge.paused.reason must be one printable line of 1..200 characters")
		}
	}
	if r.Merge.FixRuns < 0 {
		bad("merge.fixRuns must be 0 or more")
	}
	if r.Merge.CheckReruns < 0 {
		bad("merge.checkReruns must be 0 or more")
	}
	if r.Merge.VerifyFor.Duration <= 0 {
		bad("merge.verifyFor must be positive")
	}
	if r.Merge.RevertWindow.Duration <= 0 {
		bad("merge.revertWindow must be positive")
	}
	if r.Merge.AwaitingCIBound() < 0 {
		bad("merge.awaitingCIFor must be 0 (the default) or positive")
	}
	if b := r.Merge.Breaker; b.Window < 1 || b.MaxReverts < 1 || b.MaxReverts > b.Window {
		bad("merge.breaker needs 1 ≤ maxReverts ≤ window (R41)")
	}
	if b := r.Merge.Breaker; b.MaxFollowUps < 0 || b.MaxFollowUps > b.Window {
		bad("merge.breaker needs 0 ≤ maxFollowUps ≤ window (MC8)")
	}
	if b := r.Merge.Breaker; b.RecoverAfter < 0 || b.RecoverAfter >= b.Window {
		// At window or more, the bad merge leaves the window before recovery could lift the pause.
		bad("merge.breaker needs 0 ≤ recoverAfter < window (AM7)")
	}
	if ar := r.Merge.ApprovalReuse; ar != nil {
		validateApprovalReuse(bad, r.Merge.ApproveToMerge, ar)
	}
}

// ApprovalReuse carries a bound maintainer approval from head A to a descendant head B when
// deterministic path, ancestry and size rules all hold.
// +kubebuilder:object:generate=true
type ApprovalReuse struct {
	// SameFiles allows reuse when every path changed in A..B was already changed in base..A.
	// +optional
	SameFiles bool `json:"sameFiles,omitempty"`
	// CIFixPaths allows reuse after a CI-triggered fix run when every path changed in A..B matches
	// one of these RE2 regular expressions.
	// +kubebuilder:validation:MaxItems=32
	// +kubebuilder:validation:items:MaxLength=256
	// +optional
	CIFixPaths []string `json:"ciFixPaths,omitempty"`
	// MaxLines caps added+deleted lines in A..B (1..400).
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=400
	MaxLines int `json:"maxLines"`
	// MaxPushes caps how many times one bound approval may carry forward (1..5).
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=5
	MaxPushes int `json:"maxPushes"`
}

// approvalReuseGatePaths are canonical gate and guarded paths that ciFixPaths must never match.
var approvalReuseGatePaths = []string{
	".policy.yml",
	repopath.File, repopath.OldFile,
	".github/workflows/ci.yml",
	".github/workflows/ci.yaml",
	".github/CODEOWNERS",
	".agents/skills/example/SKILL.md",
	repopath.Dir + "steering/example.md", repopath.OldDir + "steering/example.md",
	repopath.Dir + "upkeep/example.md", repopath.OldDir + "upkeep/example.md",
}

func validateApprovalReuse(bad func(string, ...any), approveToMerge bool, ar *ApprovalReuse) {
	if !approveToMerge {
		bad("merge.approvalReuse requires merge.approveToMerge")
	}
	if !ar.SameFiles && len(ar.CIFixPaths) == 0 {
		bad("merge.approvalReuse needs sameFiles: true or at least one ciFixPaths pattern")
	}
	if ar.MaxLines < 1 || ar.MaxLines > 400 {
		bad("merge.approvalReuse.maxLines must be 1..400")
	}
	if ar.MaxPushes < 1 || ar.MaxPushes > 5 {
		bad("merge.approvalReuse.maxPushes must be 1..5")
	}
	for _, p := range ar.CIFixPaths {
		re, err := regexp.Compile(p)
		if err != nil || p == "" {
			bad("merge.approvalReuse.ciFixPaths %q is not a regular expression", p)
			continue
		}
		for _, gp := range approvalReuseGatePaths {
			if re.MatchString(gp) {
				bad("merge.approvalReuse.ciFixPaths %q matches a gate path (%s)", p, gp)
				break
			}
		}
	}
}

// Loop is one row of loops. A row switches its class's loop on when it sets any of the three
// keys (D4: no row, or a row without them, is today's run); an unset key then takes the
// design's default. Rows are keyed by class so the scoper's switch (scoper design SC2,
// loops.<class>.scope) joins them as one more key. A row inherits each key it leaves unset from
// default's row (WF10, rowOf).
// +kubebuilder:object:generate=true
type Loop struct {
	// Ask checks whether an issue states acceptance before any run starts (WR6); absent inherits
	// default's, or falls back to the scoper's forced question on legacy rows. Never switches the loop on.
	Ask *bool `json:"ask,omitempty"`
	// Plan runs the scoper before the implementer (WR6): plan: true is scope: scoper, plan: false
	// is scope: off. Contradicting scope on the same row is refused. Never switches the loop on.
	Plan *bool `json:"plan,omitempty"`
	// Review resolves the template for a workflow that names none (pair when true, solo when
	// false), and must agree with a workflow's explicit template (WR6). Never switches the loop on.
	Review *bool `json:"review,omitempty"`
	// StallSteps ends a run with no commit by this many steps (L3): 1 to 500, default 80.
	StallSteps *int32 `json:"stallSteps,omitempty"`
	// Continuations is how many not_yet verdicts continue the conversation (L2): 0 to 5, default 2.
	Continuations *int32 `json:"continuations,omitempty"`
	// Judge is the completion judge's alias, or none for no judge (L2): default tier-light.
	// +kubebuilder:validation:MaxLength=253
	Judge string `json:"judge,omitempty"`
	// Scope is the class's scope mode (scoper design SC2): off, steering or scoper; unset is off.
	// It never switches the loop on: On reads the loop's three keys only.
	// +kubebuilder:validation:MaxLength=253
	Scope ScopeMode `json:"scope,omitempty"`
	// Search offers the class's implementer runs the search tool (v3 feature 5, ST9); absent is off.
	// It never switches the loop on: On reads the loop's three keys only.
	Search bool `json:"search,omitempty"`
	// searchSet is whether the row writes search, false included: an absent key inherits
	// default's (WF10), and search: false does not. UnmarshalJSON sets it.
	searchSet bool `json:"-"`
	// Tests starts a public task of the row with the tester when its repository opts in
	// (Repository.spec.workflow.testFirst); absent is off. It never switches the loop on.
	Tests bool `json:"tests,omitempty"`
	// testsSet is whether the row writes tests, false included: an absent key inherits
	// default's (WF10), and tests: false does not. UnmarshalJSON sets it.
	testsSet bool `json:"-"`
	// Split offers the scoper a split of the class's hard tasks (splitter design SL3): absent, off.
	// It needs scope: scoper on the same row, and never switches the loop on.
	Split *SplitPolicy `json:"split,omitempty"`
	// Models is the loops row's public fallback: role → tier → provider alias (F3). A role or tier
	// without an entry keeps today's model; a workflow's models override takes precedence, including
	// a tier alias on an internal task (CP10). It never switches the loop on.
	// +kubebuilder:validation:MaxProperties=32
	Models map[string]ModelAliases `json:"models,omitempty"`
}

// ModelAliases is tier → provider alias, one role's row of Loop.Models. It is a named type so the
// CRD can bound the inner map.
// +kubebuilder:validation:MaxProperties=32
type ModelAliases map[string]ModelAlias

// ModelAlias is a provider alias, a named type for the same reason.
// +kubebuilder:validation:MaxLength=253
type ModelAlias string

// EffortFor is the effort workflow names for role, "" for the harness's default (CP9). The
// implementer's effort is deliberately not configurable.
func (c *Config) EffortFor(workflow, role string) string {
	if role == "implementer" {
		return ""
	}
	return string(c.HarnessProfiles[workflow].Effort[role])
}

// ModelFor is the model alias workflow names for a non-implementer role (CP10), else the provider
// alias its loops row names for that role and tier (F3). Internal runs take only a tier alias; an
// unset or unusable override keeps the tier's model.
func (c *Config) ModelFor(workflow, dataClass, role, tier string) string {
	p := c.HarnessProfiles[workflow]
	if alias := string(p.Models[role]); alias != "" {
		if role == "implementer" {
			return ""
		}
		if dataClass == "public" || dataClass == "internal" && slices.Contains([]string{"tier-light", "tier-standard", "tier-frontier"}, alias) {
			return alias
		}
		return ""
	}
	if dataClass != "public" {
		return ""
	}
	r := c.rowOf(c.RowFor(workflow, p))
	return string(r.Models[role][tier])
}

// ScopeMode is a row's scope. The config is YAML 1.1, where a bare off is the boolean false: it
// reads as off, so `scope: off` means what it says. true is refused.
type ScopeMode string

// The scope modes (SC2).
const (
	ScopeOff      ScopeMode = "off"
	ScopeSteering ScopeMode = "steering"
	ScopeScoper   ScopeMode = "scoper"
)

// UnmarshalJSON reads a string, or false as off.
func (m *ScopeMode) UnmarshalJSON(b []byte) error {
	if string(b) == "false" {
		*m = ScopeOff
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("scope is off, steering or scoper: %s", b)
	}
	*m = ScopeMode(s)
	return nil
}

// scopeMode resolves a row's scope from its Scope and Plan keys; "" when neither is set.
func (l Loop) scopeMode() ScopeMode {
	if l.Scope != "" {
		return l.Scope
	}
	if l.Plan != nil {
		if *l.Plan {
			return ScopeScoper
		}
		return ScopeOff
	}
	return ""
}

// ScopeFor is class's scope mode: its compiled stages' when class names a list-form workflow,
// else its row's, else default's (WF10), off when neither sets one.
func (c *Config) ScopeFor(class string) ScopeMode {
	if p, ok := c.HarnessProfiles[class]; ok && len(p.Stages) > 0 {
		return compiledScope(p)
	}
	row := c.rowOf(class)
	if m := row.scopeMode(); m != "" {
		return m
	}
	return ScopeOff
}

// SearchFor reports whether class's implementer runs get the search tool (v3 feature 5, ST9): its
// compiled stages' when class names a list-form workflow, else its row's search, else default's
// (WF10): a row's search: false is its own.
func (c *Config) SearchFor(class string) bool {
	if p, ok := c.HarnessProfiles[class]; ok && len(p.Stages) > 0 {
		return compiledSearch(p)
	}
	row := c.rowOf(class)
	return row.Search
}

// SteeringOn reports whether any class's scope is not off: the merge gate then reads the diff of
// every pull request, to refuse one that changes a steering note.
func (c *Config) SteeringOn() bool {
	for _, row := range c.Loops {
		if m := row.scopeMode(); m != "" && m != ScopeOff {
			return true
		}
	}
	for _, p := range c.HarnessProfiles {
		if len(p.Stages) > 0 && compiledScope(p) != ScopeOff {
			return true
		}
	}
	return false
}

// scopeModes are the modes this release honours: a mode it cannot run must fail the start, never
// run as another (scoper plan S1).
func scopeModes() []ScopeMode { return []ScopeMode{ScopeOff, ScopeSteering, ScopeScoper} }

// SplitPolicy is a row's split (splitter design SL3, SL9, SL10).
// +kubebuilder:object:generate=true
type SplitPolicy struct {
	// MaxChildren is the most parts a split may hold: 2 to 5, required.
	MaxChildren int32 `json:"maxChildren"`
	// FamilyUSD caps the parent's and every child's runs together; omitted, four of the child
	// tier's tasks (SP3: $20.40 on standard's $5.10).
	FamilyUSD float64 `json:"familyUSD,omitempty"`
	// ChildTier is every child's tier (SP5): omitted, standard.
	// +kubebuilder:validation:MaxLength=253
	ChildTier string `json:"childTier,omitempty"`
	// AnyTier offers the split to every task of the class, whatever tier C7 rated it (SP1's
	// option (b), an explicit opt-in); omitted, only a task C7 rated frontier is offered one.
	AnyTier bool `json:"anyTier,omitempty"`
	// Parallel is how many independent parts of a split may be open at once: 1 (default) or 2
	// (MaxParallelParts, phase H3). Two parts run together only when their declared files do not
	// overlap, each names at least one check, and neither depends on the other.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=2
	Parallel int `json:"parallel,omitempty"`
}

// MaxParallelParts is the most parts of one split that may be open at once (phase H1/H3).
const MaxParallelParts = 2

// ParallelOr returns the configured parallel part limit, defaulting to 1 when unset.
func (s SplitPolicy) ParallelOr() int {
	if s.Parallel > 0 {
		return s.Parallel
	}
	return 1
}

// MaxFamilyUSD bounds familyUSD so its conversion to micro-dollars stays in range.
const MaxFamilyUSD = 1000

// DefaultChildTier is a child's tier when the row names none (SP5).
const DefaultChildTier = "standard"

// neverSplit: docs-links, revert and an oracle class's tasks are never split (SL3), whatever row
// reaches them.
func (c *Config) neverSplit(class string) bool {
	return class == "docs-links" || class == "revert" || slices.ContainsFunc(c.Repos(), func(r Repository) bool {
		return r.Classes[class].Oracle != nil
	})
}

// SplitFor is the split offered to a task of class on repository that reads loops row row (RowFor),
// every value resolved, nil when none is offered: the compiled stages' when row names a list-form
// workflow, else the row's, else default's (WF10), each split taken whole, only beside
// scope: scoper, and never for a class whose tasks are never split.
func (c *Config) SplitFor(repository, class, row string) *SplitPolicy {
	if cl, _ := c.RepositoryFor(repository).Class(class); c.neverSplit(class) || cl.Oracle != nil {
		return nil
	}
	if p, ok := c.HarnessProfiles[row]; ok && len(p.Stages) > 0 {
		return c.compiledSplit(p)
	}
	r := c.rowOf(row)
	if r.Split == nil || r.scopeMode() != ScopeScoper {
		return nil
	}
	p := *r.Split
	if p.ChildTier == "" {
		p.ChildTier = DefaultChildTier
	}
	if p.FamilyUSD == 0 {
		p.FamilyUSD = 4 * c.Tiers[p.ChildTier].TaskUSD
	}
	return &p
}

// The loop policy's defaults (loops design, "The policy, in the factory config") and the
// harness's bounds (loop policy harness R16), which the XRD repeats.
const (
	DefaultStallSteps    = 80
	DefaultContinuations = 2
	DefaultJudge         = "tier-light"
	NoJudge              = "none"
	MaxStallSteps        = 500
	MaxContinuations     = 5
)

// On reports whether the row switches the loop policy on.
func (l Loop) On() bool { return l.StallSteps != nil || l.Continuations != nil || l.Judge != "" }

// LoopPolicy is a class's loop policy, every value resolved; JudgeModel "" is no judge.
type LoopPolicy struct {
	StallSteps, Continuations int32
	JudgeModel                string
}

// LoopFor is class's loop policy, nil when its loop is off: its compiled stages' when class names
// a list-form workflow, else its row over default's (WF10).
func (c *Config) LoopFor(class string) *LoopPolicy {
	if p, ok := c.HarnessProfiles[class]; ok && len(p.Stages) > 0 {
		return compiledLoop(p)
	}
	row := c.rowOf(class)
	if !row.On() {
		return nil
	}
	p := &LoopPolicy{StallSteps: DefaultStallSteps, Continuations: DefaultContinuations, JudgeModel: DefaultJudge}
	if row.StallSteps != nil {
		p.StallSteps = *row.StallSteps
	}
	if row.Continuations != nil {
		p.Continuations = *row.Continuations
	}
	switch row.Judge {
	case "":
	case NoJudge:
		p.JudgeModel = ""
	default:
		p.JudgeModel = row.Judge
	}
	return p
}

// validateModels: each role is SP1's (or a declared custom role), each tier is one of the three,
// and each alias is a provider alias of that very tier (F2), priced while meter.prices is set (F3).
func (c *Config) validateModels(bad func(string, ...any), name string, byRole map[string]ModelAliases) {
	allRoles := c.roles()
	for _, role := range slices.Sorted(maps.Keys(byRole)) {
		if !slices.Contains(allRoles, role) {
			bad("loops.%s.models: unknown role %q", name, role)
			continue
		}
		for _, tier := range slices.Sorted(maps.Keys(byRole[role])) {
			alias, key := string(byRole[role][tier]), "loops."+name+".models."+role+"."+tier
			p, ok := providerModels()[alias]
			switch {
			case !slices.Contains(tiers(), tier):
				bad("loops.%s.models.%s: %q is light, standard or frontier", name, role, tier)
			case !ok:
				bad("%s: %q is not a provider alias (%v)", key, alias, slices.Sorted(maps.Keys(providerModels())))
			case p.tier != tier:
				bad("%s: %s serves the %s tier only", key, alias, p.tier)
			default:
				c.needsPrice(bad, key, alias)
			}
		}
	}
}

// validateLoops: a row's key is default, review, a class some repository declares or a harness
// profile's loop (TE6), never off; its values
// are within the harness's bounds.
func (c *Config) validateLoops(bad func(string, ...any)) {
	for _, name := range slices.Sorted(maps.Keys(c.Loops)) {
		row := c.Loops[name]
		if _, ok := c.HarnessProfiles[name]; name != "default" && !ok {
			bad("loops.%s: a row is named default or a workflow: rename it after a workflow and set that workflow's loop (%s)", name, upgradeNotes)
		}
		if problem := c.ignoredRow(name); problem != "" {
			bad("%s", problem)
		}
		if s := row.StallSteps; s != nil && (*s < 1 || *s > MaxStallSteps) {
			bad("loops.%s.stallSteps must be 1..%d", name, MaxStallSteps)
		}
		if n := row.Continuations; n != nil && (*n < 0 || *n > MaxContinuations) {
			bad("loops.%s.continuations must be 0..%d", name, MaxContinuations)
		}
		switch j := row.Judge; {
		case j == "" || j == NoJudge:
		case !slices.Contains(judges(), j):
			bad("loops.%s.judge %q is none or one of %v", name, j, judges())
		case PublicOnly(j):
			c.needsPrice(bad, "loops."+name+".judge", j)
		}
		c.validateModels(bad, name, row.Models)
		switch m := row.Scope; {
		case m == "" || slices.Contains(scopeModes(), m):
		default:
			bad("loops.%s.scope %q is off, steering or scoper", name, m)
		}
		if row.Plan != nil && row.Scope != "" {
			if *row.Plan && row.Scope != ScopeScoper {
				bad("loops.%s: plan: true contradicts scope: %s", name, row.Scope)
			}
			if !*row.Plan && row.Scope == ScopeScoper {
				bad("loops.%s: plan: false contradicts scope: scoper", name)
			}
		}
		if s := row.Split; s != nil {
			tier := cmp.Or(s.ChildTier, DefaultChildTier)
			switch {
			case row.scopeMode() != ScopeScoper:
				bad("loops.%s.split needs scope: scoper on the same row: a split is the scoper's second answer", name)
			case s.MaxChildren < 2 || s.MaxChildren > 5:
				bad("loops.%s.split.maxChildren must be 2..5", name)
			case !slices.Contains(tiers(), tier):
				bad("loops.%s.split.childTier %q is light, standard or frontier", name, s.ChildTier)
			case c.Meter.URL == "" || c.Meter.Query == "":
				bad("loops.%s.split needs a meter: a family's cap is in USD", name)
			case len(c.Meter.Prices) == 0:
				bad("loops.%s.split needs meter.prices: a family's cap is in USD", name)
			case math.IsNaN(s.FamilyUSD) || s.FamilyUSD < 0 || s.FamilyUSD > MaxFamilyUSD:
				bad("loops.%s.split.familyUSD must be 0 (the default) or positive and at most %d", name, MaxFamilyUSD)
			case s.FamilyUSD != 0 && s.FamilyUSD < c.Tiers[tier].TaskUSD:
				bad("loops.%s.split.familyUSD %.2f is below the %s tier's taskUSD %.2f: no part would fit", name, s.FamilyUSD, tier, c.Tiers[tier].TaskUSD)
			case s.Parallel < 0 || s.Parallel > MaxParallelParts:
				bad("loops.%s.split.parallel must be 1..%d", name, MaxParallelParts)
			}
		}
		// D5: the scoper and the loop policy run on the run-controller too, which enforces the
		// scoper's read-only token and its room_handoff path where the token is chosen. Without a
		// gateway identity (GW10) its runs carry no model alias: every role runs on modelSecret's model.
		noIdentity := !c.Runs.GatewayIdentity
		if len(row.Models) > 0 && noIdentity {
			bad("loops.%s.models needs runs.gatewayIdentity (a model gateway, rollout step 4): this runtime runs every role on modelSecret's model", name)
		}
		// Runs without a gateway identity reach no meter: a split's familyUSD would never
		// decrease. Refused there, as models is; with the identity, the split rules above hold.
		if row.Split != nil && noIdentity {
			bad("loops.%s.split needs runs.gatewayIdentity (a model gateway, rollout step 4): this runtime meters no USD, so familyUSD would never be spent", name)
		}
	}
}

// validateTriageTemplates (S-7): every template triage can choose is defined. solo and pair are
// chosen by a task's class and tier (triage.Matrix, an oracle class's solo); a missing one is
// a team with no roles, which no reviewer ever joins. investigate is chosen for a RunLore finding
// and an internal principal's api task: wherever one can arrive it must be the lone triager,
// since the reconciler starts the triager only for a [triager] template and an implementer
// otherwise, on internal data (R38).
func (c *Config) validateTriageTemplates(bad func(string, ...any)) {
	for _, name := range []string{"solo", "pair"} {
		if _, ok := c.Templates[name]; !ok {
			bad("templates.%s is missing: triage chooses it by class and tier", name)
		}
	}
	if c.OffersOutcome(OutcomeReview) {
		if roles := c.Templates["review"].Roles; !slices.Equal(roles, []string{"reviewer"}) {
			bad("templates.review.roles must be [reviewer] while outcome review is offered: its tasks review read-only, got %v", roles)
		}
	}
	internalInvestigate := c.RunLore != (RunLore{}) || len(c.API.InternalPrincipals) > 0
	if !internalInvestigate && !c.OffersOutcome(OutcomeReport) {
		return // no investigate task can arrive
	}
	if roles := c.Templates["investigate"].Roles; !slices.Equal(roles, []string{"triager"}) {
		if internalInvestigate {
			bad("templates.investigate.roles must be [triager] while runlore or api.internalPrincipals is set: its tasks read internal data and must not write (R38), got %v", roles)
		} else {
			bad("templates.investigate.roles must be [triager] while outcome report is offered: its tasks must not write, got %v", roles)
		}
	}
}

// AwaitingCIBound is AwaitingCIFor as a bound: 0 is none, on a Config built without Parse only.
func (m Merge) AwaitingCIBound() time.Duration {
	if m.AwaitingCIFor == nil {
		return 0
	}
	return m.AwaitingCIFor.Duration
}

func httpsURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil
}
