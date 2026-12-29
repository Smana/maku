// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
	"go.yaml.in/yaml/v3"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/webhook"
)

// minMaxCost is the factory's floor: it refuses a max_cost under one cent.
const minMaxCost = 0.01

var repoRE = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)

// Config is the App's config file, loaded strictly as the broker's config is.
type Config struct {
	TeamID        string `json:"teamID" yaml:"teamID"`
	BotUserIDFile string `json:"botUserIDFile" yaml:"botUserIDFile"`
	BotTokenFile  string `json:"botTokenFile" yaml:"botTokenFile"`
	// AppTokenFile is the app-level token (xapp-) Socket Mode opens its connection with: required
	// under transport socket, unused under events.
	AppTokenFile string `json:"appTokenFile,omitempty" yaml:"appTokenFile,omitempty"`
	// Transport is how Slack's events reach the App: socket (Socket Mode, the default, no public
	// ingress) or events (the Events API, whose every request the broker verifies).
	Transport string `json:"transport,omitempty" yaml:"transport,omitempty"`
	// AllowUnsignedDecisions mirrors the broker's provider setting (R5): under socket, a forge.push
	// card shows its decide buttons only when it is true. Default false.
	AllowUnsignedDecisions bool `json:"allowUnsignedDecisions,omitempty" yaml:"allowUnsignedDecisions,omitempty"`
	// ConfirmTTL is how long a Confirm card stays clickable: the broker's human.chat confirmTTL, which
	// the adapter cannot read, so the operator sets the same value here. Absent is 10m, the broker's
	// default.
	ConfirmTTL time.Duration `json:"confirmTTL,omitempty" yaml:"confirmTTL,omitempty"`
	// DMFeedChannel is the channel a DM-filed task's lifecycle line is posted in; "" posts none.
	DMFeedChannel string `json:"dmFeedChannel,omitempty" yaml:"dmFeedChannel,omitempty"`
	// SigningSecretFile is decoded only to be refused (v5): Slack's signing secret lives in maku-broker,
	// which verifies every signed request; the adapter never holds it.
	SigningSecretFile string `json:"signingSecretFile,omitempty" yaml:"signingSecretFile,omitempty"`
	WebhookKeyFile    string `json:"webhookKeyFile" yaml:"webhookKeyFile"`
	BrokerURL         string `json:"brokerURL" yaml:"brokerURL"`
	RoomsURL          string `json:"roomsURL" yaml:"roomsURL"`
	IssuerURL         string `json:"issuerURL" yaml:"issuerURL"`
	ClientIDFile      string `json:"clientIDFile" yaml:"clientIDFile"`
	ClientSecretFile  string `json:"clientSecretFile" yaml:"clientSecretFile"`
	ProjectIDFile     string `json:"projectIDFile" yaml:"projectIDFile"`
	// EscalatedHours is the factory's caps.escalatedHours (its Factory's spec.caps.escalatedHours):
	// how long a task waits escalated for a maintainer before the factory stops it. The App cannot
	// read it, so the operator sets the same value here; it only words a needs_you line's "if nothing
	// is done". Omitted is the factory's default, 168; 0 is no limit.
	EscalatedHours *int `json:"escalatedHours,omitempty" yaml:"escalatedHours,omitempty"`
	// Preset is "" or "zitadel" (today's token request: ZITADEL's fixed path, the project's
	// audience scope, ProjectIDFile required), or "generic": any OIDC issuer (v4 D8).
	Preset string `json:"preset,omitempty" yaml:"preset,omitempty"`
	// TokenURL is the token endpoint under generic; empty, the issuer's discovery document names it.
	TokenURL string `json:"tokenURL,omitempty" yaml:"tokenURL,omitempty"`
	// Scopes and Audience are the generic client-credentials request's: the audience is sent as a
	// parameter (Auth0), and is the value the broker's and the factory's audience pin.
	Scopes   []string `json:"scopes,omitempty" yaml:"scopes,omitempty"`
	Audience string   `json:"audience,omitempty" yaml:"audience,omitempty"`
	// Namespace is accepted and unused: the thread map it named is the broker's now (Phase 2), and an
	// older chart's config still carries it.
	Namespace string             `json:"namespace,omitempty" yaml:"namespace,omitempty"`
	Channels  map[string]Channel `json:"channels" yaml:"channels"`
	// The three listeners (M11): Slack's events (public), the broker's webhooks (cluster only),
	// and metrics with the probes. Defaults :8080, :8081 and :9090; a test passes 127.0.0.1:0.
	// APIBaseURL is Slack's Web API base, a test seam (the e2e stub): empty is https://slack.com/api/.
	APIBaseURL   string `json:"apiBaseURL,omitempty" yaml:"apiBaseURL,omitempty"`
	EventsAddr   string `json:"eventsAddr,omitempty" yaml:"eventsAddr,omitempty"`
	WebhooksAddr string `json:"webhooksAddr,omitempty" yaml:"webhooksAddr,omitempty"`
	OpsAddr      string `json:"opsAddr,omitempty" yaml:"opsAddr,omitempty"`
}

// Channel is a channel the App serves: the repositories a proposal there may name, the max_cost a
// there sends, whether its forge.push approvals are drawn as a card, and which webhook transitions
// post a line there (CD11, CD24 — declared once in ai-native-ref's slack-bindings.yaml).
type Channel struct {
	Repositories []string `json:"repositories" yaml:"repositories"`
	MaxCostUSD   float64  `json:"maxCostUSD" yaml:"maxCostUSD"`
	// Approvals draws this channel's forge.push approvals as a card with two buttons (v3.x Slack push
	// approval D14). Off, the thread keeps today's line and a press answers not_enabled.
	Approvals bool `json:"approvals,omitempty" yaml:"approvals,omitempty"`
	// FeedMode controls universal repository channel feed threads (D8): "all" (default, opens at
	// room.task_triaged or later meaningful events), "quiet" (opens at PR opened, waiting for human,
	// or escalated end), or "off".
	FeedMode string `json:"feedMode,omitempty" yaml:"feedMode,omitempty"`
	// SyncTeamComments mirrors human Team comments bidirectionally with bound non-DM threads in this
	// channel (D9). Defaults to true when FeedMode != "off", false when FeedMode == "off".
	SyncTeamComments *bool `json:"syncTeamComments,omitempty" yaml:"syncTeamComments,omitempty"`
	// ProjectCards maintains one live-edited Project card per umbrella repository served by this
	// channel (D11). Defaults to true when FeedMode != "off", false when FeedMode == "off".
	ProjectCards *bool `json:"projectCards,omitempty" yaml:"projectCards,omitempty"`
	// Intents is deprecated (D7): Tier-1 LLM classification is retired. Accepted for one release
	// cycle with a startup deprecation warning and no-op behavior.
	Intents string `json:"intents,omitempty" yaml:"intents,omitempty"`
	// CollectReplies is deprecated (D7): Tier-1 reply collection is retired. Accepted for one
	// release cycle with a startup deprecation warning and no-op behavior.
	CollectReplies bool `json:"collectReplies,omitempty" yaml:"collectReplies,omitempty"`
	// IntentActions is the App's per-action switch for the write intents (SI21): any of stop, retry,
	// answer, steer, amend, plan and split, each once. Each turns on its tier 0 phrase or capture and
	// its Confirm without needing intents: on; a tier 1 label needs both.
	IntentActions []string `json:"intentActions,omitempty" yaml:"intentActions,omitempty"`
	// Notify is which webhook transitions post a line in this channel (UX8, CD11). Absent means
	// defaultNotify — the four transitions a person is told about by default; an explicit empty list
	// means none, which is a choice, not an omission.
	Notify []string `json:"notify,omitempty" yaml:"notify,omitempty"`
	// Upkeep subscribes this channel to scheduled routine threads, breaker alerts, and optional
	// periodic digest scorecards without requiring interactive @factory proposal settings.
	Upkeep *UpkeepChannel `json:"upkeep,omitempty" yaml:"upkeep,omitempty"`
	// AdviceDigest enables an optional weekly aggregate-only recommendations digest for maintainers
	// in this channel. Off by default (nil or enabled: false).
	AdviceDigest *AdviceDigestConfig `json:"adviceDigest,omitempty" yaml:"adviceDigest,omitempty"`
}

// UpkeepChannel configures routine notifications and scheduled digest scorecards for a Slack channel.
type UpkeepChannel struct {
	Repositories []string        `json:"repositories" yaml:"repositories"`
	Routines     []string        `json:"routines,omitempty" yaml:"routines,omitempty"`
	Notify       []string        `json:"notify,omitempty" yaml:"notify,omitempty"`
	Digest       *DigestSchedule `json:"digest,omitempty" yaml:"digest,omitempty"`
}

// DigestSchedule configures when an upkeep channel receives its periodic routine scorecard.
type DigestSchedule struct {
	Cron string `json:"cron" yaml:"cron"`
}

var (
	defaultUpkeepNotify = []string{"room.pr_opened", "room.waiting_for_human", "room.ended", "routine.paused"}
	upkeepAllowedNotify = []string{"room.pr_opened", "room.waiting_for_human", "room.ended", "room.merged", "room.reverted", "routine.paused"}
)

func (u UpkeepChannel) notifies(t string) bool {
	if u.Notify != nil {
		return slices.Contains(u.Notify, t)
	}
	return slices.Contains(defaultUpkeepNotify, t)
}

// defaultNotify are the four transitions a channel with no notify list posts (UX8). room.merged and
// room.reverted edit the thread's one end line rather than posting a separate line by default.
var defaultNotify = []string{"room.task_triaged", "room.waiting_for_human", "room.pr_opened", "room.stepped_up", "room.ended"}

// The deprecated values of a channel's intents switch (retired in D7, accepted for one cycle).
const (
	IntentsOff    = "off"
	IntentsShadow = "shadow"
	IntentsOn     = "on"
)

// The values of a channel's universal repository feed mode (D8).
const (
	FeedModeAll   = "all"
	FeedModeQuiet = "quiet"
	FeedModeOff   = "off"
)

func (c Channel) feedMode() string {
	if c.FeedMode != "" {
		return c.FeedMode
	}
	if c.Upkeep != nil && len(c.Repositories) == 0 {
		return FeedModeOff
	}
	return FeedModeAll
}

func (c Channel) syncTeamComments() bool {
	if c.SyncTeamComments != nil {
		return *c.SyncTeamComments
	}
	return c.feedMode() != FeedModeOff
}

func (c Channel) projectCards() bool {
	if c.ProjectCards != nil {
		return *c.ProjectCards
	}
	return c.feedMode() != FeedModeOff
}

// actsOn reports whether act (one of intentActionNames) is turned on in this channel's
// intentActions, independent of the channel's intents switch.
func (c Channel) actsOn(act string) bool { return slices.Contains(c.IntentActions, act) }

// intentActionNames are the write intents a channel may list (SI21); plan and split turn on the pause
// cards and their Confirms (Phase 3, R4).
var intentActionNames = []string{"stop", "retry", "answer", "steer", "amend", "plan", "split"}

// notifies reports whether t posts a line in this channel. nil and empty are different answers: nil
// is a deployment that said nothing (defaultNotify), empty is a channel where nothing is news.
// Validation reads the decoded slice, so a declared list is checked, never the default.
func (c Channel) notifies(t string) bool {
	if c.Notify != nil {
		return slices.Contains(c.Notify, t)
	}
	return slices.Contains(defaultNotify, t)
}

// LoadConfig reads, strictly decodes (an unknown key fails), defaults and validates the file at path.
func LoadConfig(path string) (Config, error) {
	var c Config
	raw, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return c, fmt.Errorf("config: %w", err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return c, fmt.Errorf("config %s: %w", path, err)
	}
	if err := errors.Join(shapeErrors(&doc)...); err != nil {
		return c, fmt.Errorf("config %s: %w", path, err)
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil && !errors.Is(err, io.EOF) {
		return c, fmt.Errorf("config %s: %w", path, err)
	}
	c.ApplyDefaults()
	if err := c.Validate(); err != nil {
		return c, fmt.Errorf("config %s: %w", path, err)
	}
	return c, nil
}

// The keys whose value must be a YAML boolean, and those that must be a list. yaml.v3 reads a
// quoted "yes" into a bool and names no key when a scalar stands where a list belongs, so both are
// checked on the document first: the error names the key, and nothing but true or false is a switch.
var (
	boolKeys = map[string]bool{
		"approvals":              true,
		"collectReplies":         true,
		"allowUnsignedDecisions": true,
		"syncTeamComments":       true,
		"projectCards":           true,
		"enabled":                true,
	}
	listKeys = map[string]bool{"repositories": true, "routines": true, "notify": true, "intentActions": true, "scopes": true}
)

// shapeErrors walks the document for the keys above.
func shapeErrors(n *yaml.Node) []error {
	var errs []error
	if n.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			switch {
			case boolKeys[k.Value] && (v.Kind != yaml.ScalarNode || v.ShortTag() != "!!bool"):
				errs = append(errs, fmt.Errorf("line %d: %s must be true or false", v.Line, k.Value))
			case listKeys[k.Value] && v.Kind != yaml.SequenceNode && v.ShortTag() != "!!null":
				errs = append(errs, fmt.Errorf("line %d: %s must be a list", v.Line, k.Value))
			}
		}
	}
	for _, c := range n.Content {
		errs = append(errs, shapeErrors(c)...)
	}
	return errs
}

// ApplyDefaults fills what an operator may leave out: the transport (socket) and the three listener
// addresses. It also reads a channel's intents switch back as written: YAML 1.1 tooling (a chart, a
// generator) turns a bare on or off into true or false, and the switch means what the operator wrote.
func (c *Config) ApplyDefaults() {
	for addr, def := range map[*string]string{&c.EventsAddr: ":8080", &c.WebhooksAddr: ":8081", &c.OpsAddr: ":9090",
		&c.Transport: transportSocket} {
		if *addr == "" {
			*addr = def
		}
	}
	for id, ch := range c.Channels {
		switch ch.Intents {
		case "false":
			ch.Intents = IntentsOff
		case "true":
			ch.Intents = IntentsOn
		}
		switch ch.FeedMode {
		case "":
			if ch.Upkeep != nil && len(ch.Repositories) == 0 {
				ch.FeedMode = FeedModeOff
			} else {
				ch.FeedMode = FeedModeAll
			}
		case "false":
			ch.FeedMode = FeedModeOff
		}
		if ch.SyncTeamComments == nil {
			v := ch.FeedMode != FeedModeOff
			ch.SyncTeamComments = &v
		}
		if ch.ProjectCards == nil {
			v := ch.FeedMode != FeedModeOff
			ch.ProjectCards = &v
		}
		if ch.AdviceDigest != nil && ch.AdviceDigest.Enabled && strings.TrimSpace(ch.AdviceDigest.Cron) == "" {
			ch.AdviceDigest.Cron = DefaultAdviceDigestCron
		}
		c.Channels[id] = ch
	}
}

// WarnDeprecated logs structured deprecation warnings for retired Tier-1 config keys
// (channels.<id>.intents and channels.<id>.collectReplies, D7). Both keys remain accepted for one
// release cycle as no-ops so existing Helm configs do not fail strict decoding on upgrade.
func (c Config) WarnDeprecated(log *slog.Logger) {
	if log == nil {
		return
	}
	ids := make([]string, 0, len(c.Channels))
	for id := range c.Channels {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		ch := c.Channels[id]
		if ch.Intents != "" {
			log.Warn("channels.<id>.intents is deprecated and ignored: Tier-1 intent classification is retired (D7); remove intents from Slack config",
				"channel", id, "key", "intents")
		}
		if ch.CollectReplies {
			log.Warn("channels.<id>.collectReplies is deprecated and ignored: Tier-1 intent classification is retired (D7); remove collectReplies from Slack config",
				"channel", id, "key", "collectReplies")
		}
	}
}

// The two transports, as chat names them; config cannot import chat's constants into a YAML default
// without the same words, so they are spelled once here.
const (
	transportSocket = "socket"
	transportEvents = "events"
)

// feedChannelRE is a public or private channel, never a DM: a channels: key, or the DM feed.
var feedChannelRE = regexp.MustCompile(`^[CG][A-Z0-9]{2,20}$`)

// Validate checks a defaulted config, joining every problem it finds.
func (c Config) Validate() error {
	var errs []error
	for name, v := range map[string]string{"botUserIDFile": c.BotUserIDFile, "botTokenFile": c.BotTokenFile,
		"webhookKeyFile": c.WebhookKeyFile, "brokerURL": c.BrokerURL, "roomsURL": c.RoomsURL} {
		if v == "" {
			errs = append(errs, fmt.Errorf("%s is required", name))
		}
	}
	if c.SigningSecretFile != "" {
		errs = append(errs, errors.New("signingSecretFile is refused: Slack's signing secret belongs to maku-broker, which verifies every signed request (human.chat); remove it from the adapter's config"))
	}
	switch c.Transport {
	case transportSocket:
		if c.AppTokenFile == "" {
			errs = append(errs, errors.New("appTokenFile is required under transport socket"))
		}
	case transportEvents:
	default:
		errs = append(errs, fmt.Errorf("transport %q is not socket or events", c.Transport))
	}
	if c.ConfirmTTL < 0 || c.ConfirmTTL > time.Hour {
		errs = append(errs, fmt.Errorf("confirmTTL %v must be between 0 (the default, 10m) and 1h", c.ConfirmTTL))
	}
	if c.DMFeedChannel != "" && !feedChannelRE.MatchString(c.DMFeedChannel) {
		errs = append(errs, fmt.Errorf("dmFeedChannel %q is not a Slack channel id", c.DMFeedChannel))
	}
	for name, v := range map[string]string{"brokerURL": c.BrokerURL, "roomsURL": c.RoomsURL, "apiBaseURL": c.APIBaseURL} {
		if u, err := url.Parse(v); v != "" && (err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Hostname() == "") {
			errs = append(errs, fmt.Errorf("%s %q must be an http(s) URL", name, v))
		}
	}
	errs = append(errs, c.validatePreset()...)
	if c.EscalatedHours != nil && *c.EscalatedHours < 0 {
		errs = append(errs, errors.New("escalatedHours must be 0 (no limit) or more"))
	}
	if !teamRE.MatchString(c.TeamID) {
		errs = append(errs, fmt.Errorf("teamID %q is not a Slack workspace id", c.TeamID))
	}
	ids := make([]string, 0, len(c.Channels))
	for id := range c.Channels {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	feedRepoOwner := map[string]string{}
	for _, id := range ids {
		ch := c.Channels[id]
		if !feedChannelRE.MatchString(id) {
			// A DM is no served channel: DMs are served without a channels: entry.
			errs = append(errs, fmt.Errorf("channels: %q is not a Slack channel id", id))
		}
		if ch.Upkeep == nil {
			if len(ch.Repositories) == 0 {
				errs = append(errs, fmt.Errorf("channels.%s: repositories is empty", id))
			}
			if ch.MaxCostUSD < minMaxCost {
				errs = append(errs, fmt.Errorf("channels.%s: maxCostUSD %v is below %v", id, ch.MaxCostUSD, minMaxCost))
			}
		} else {
			if ch.MaxCostUSD < 0 || (ch.MaxCostUSD > 0 && ch.MaxCostUSD < minMaxCost) {
				errs = append(errs, fmt.Errorf("channels.%s: maxCostUSD %v is below %v", id, ch.MaxCostUSD, minMaxCost))
			}
			errs = append(errs, validateUpkeepChannel(id, ch.Upkeep)...)
		}
		for _, r := range ch.Repositories {
			if !repoRE.MatchString(r) {
				errs = append(errs, fmt.Errorf("channels.%s: repository %q is not owner/name", id, r))
				continue
			}
			if ch.feedMode() != FeedModeOff {
				key := strings.ToLower(r)
				if prev, dup := feedRepoOwner[key]; dup && prev != id {
					errs = append(errs, fmt.Errorf("channels.%s: repository %q already has an active feed in channels.%s: set feedMode: off on one channel", id, r, prev))
				} else {
					feedRepoOwner[key] = id
				}
			}
		}
		switch ch.FeedMode {
		case "", FeedModeAll, FeedModeQuiet, FeedModeOff:
		default:
			errs = append(errs, fmt.Errorf("channels.%s: feedMode %q is not all, quiet or off", id, ch.FeedMode))
		}
		switch ch.Intents {
		case "", IntentsOff, IntentsShadow, IntentsOn:
		default:
			errs = append(errs, fmt.Errorf("channels.%s: intents %q is not off, shadow or on", id, ch.Intents))
		}
		listedActions := make(map[string]struct{}, len(ch.IntentActions))
		for _, act := range ch.IntentActions {
			if !slices.Contains(intentActionNames, act) {
				errs = append(errs, fmt.Errorf("channels.%s: intentActions %q is not one of %s", id, act, strings.Join(intentActionNames, ", ")))
				continue
			}
			if _, twice := listedActions[act]; twice {
				errs = append(errs, fmt.Errorf("channels.%s: intentActions lists %q more than once", id, act))
			}
			listedActions[act] = struct{}{}
		}
		// CD11: a notify list is a closed vocabulary, and a name given twice is a generated
		// declaration that disagrees with itself: both are refused here, not at the renderer.
		notified := make(map[string]struct{}, len(ch.Notify))
		for _, typ := range ch.Notify {
			if !slices.Contains(webhook.Types(), typ) {
				errs = append(errs, fmt.Errorf("channels.%s: notify %q is not a webhook event", id, typ))
				continue
			}
			// A type the App draws no line for (room.task_received, room.run_ended,
			// room.monitor_verdict) would be accepted and never post: line is the one table of what
			// renders, so it is asked rather than copied here.
			if _, renders := (&App{}).line(webhook.Event{Type: typ}, Thread{}); !renders {
				errs = append(errs, fmt.Errorf("channels.%s: notify %q has no line the App posts", id, typ))
				continue
			}
			if _, twice := notified[typ]; twice {
				errs = append(errs, fmt.Errorf("channels.%s: notify lists %q more than once", id, typ))
			}
			notified[typ] = struct{}{}
		}
		if ch.AdviceDigest != nil {
			errs = append(errs, validateAdviceDigestConfig(id, ch)...)
		}
	}
	return errors.Join(errs...)
}

func validateAdviceDigestConfig(id string, ch Channel) []error {
	var errs []error
	d := ch.AdviceDigest
	for _, r := range d.Repositories {
		if !repoRE.MatchString(r) {
			errs = append(errs, fmt.Errorf("channels.%s.adviceDigest: repository %q is not owner/name", id, r))
		}
	}
	if strings.TrimSpace(d.Cron) != "" {
		if _, err := cron.ParseStandard(d.Cron); err != nil {
			errs = append(errs, fmt.Errorf("channels.%s.adviceDigest: cron %q does not parse: %w", id, d.Cron, err))
		}
	}
	if d.Enabled && len(d.Repositories) == 0 && len(ch.Repositories) == 0 {
		errs = append(errs, fmt.Errorf("channels.%s.adviceDigest: repositories is empty", id))
	}
	return errs
}

func validateUpkeepChannel(id string, u *UpkeepChannel) []error {
	var errs []error
	if len(u.Repositories) == 0 {
		errs = append(errs, fmt.Errorf("channels.%s.upkeep: repositories is empty", id))
	}
	for _, r := range u.Repositories {
		if !repoRE.MatchString(r) {
			errs = append(errs, fmt.Errorf("channels.%s.upkeep: repository %q is not owner/name", id, r))
		}
	}
	seenRoutines := make(map[string]struct{}, len(u.Routines))
	for _, rn := range u.Routines {
		if !envelope.ValidRoutineName(rn) {
			errs = append(errs, fmt.Errorf("channels.%s.upkeep: routine %q is not a valid routine name", id, rn))
			continue
		}
		if _, dup := seenRoutines[rn]; dup {
			errs = append(errs, fmt.Errorf("channels.%s.upkeep: routines lists %q more than once", id, rn))
		}
		seenRoutines[rn] = struct{}{}
	}
	seenNotify := make(map[string]struct{}, len(u.Notify))
	for _, typ := range u.Notify {
		if !slices.Contains(upkeepAllowedNotify, typ) {
			errs = append(errs, fmt.Errorf("channels.%s.upkeep: notify %q is not an allowed upkeep webhook event", id, typ))
			continue
		}
		if _, dup := seenNotify[typ]; dup {
			errs = append(errs, fmt.Errorf("channels.%s.upkeep: notify lists %q more than once", id, typ))
		}
		seenNotify[typ] = struct{}{}
	}
	if u.Digest != nil {
		if strings.TrimSpace(u.Digest.Cron) == "" {
			errs = append(errs, fmt.Errorf("channels.%s.upkeep.digest: cron is required", id))
		} else if _, err := cron.ParseStandard(u.Digest.Cron); err != nil {
			errs = append(errs, fmt.Errorf("channels.%s.upkeep.digest: cron %q does not parse: %w", id, u.Digest.Cron, err))
		}
	}
	return errs
}

// canonicalRepo is the channel's own spelling of repo and whether the channel serves it. GitHub's
// owner and repository names are case-insensitive and the planner lowercases the one it names, so a
// plan's repository is matched with EqualFold; what is filed, drawn and marked is the spelling the
// operator wrote (the factory's run tokens take only that one).
func canonicalRepo(listed []string, repo string) (string, bool) {
	for _, r := range listed {
		if strings.EqualFold(r, repo) {
			return r, true
		}
	}
	return "", false
}

// servesRepo is whether the list names repo, whatever its case.
func servesRepo(listed []string, repo string) bool {
	_, ok := canonicalRepo(listed, repo)
	return ok
}

// The presets of the App's token request (v4 D8), as the broker's human block names them.
const (
	PresetZITADEL = "zitadel"
	PresetGeneric = "generic"
)

// EffectivePreset is the configured preset; an empty one is zitadel.
func (c Config) EffectivePreset() string {
	if c.Preset == "" {
		return PresetZITADEL
	}
	return c.Preset
}

// validatePreset checks the keys each preset reads, naming both where they conflict (D25).
func (c Config) validatePreset() []error {
	var errs []error
	if c.TokenURL != "" {
		if u, err := url.Parse(c.TokenURL); err != nil || u.Hostname() == "" || u.Scheme != "https" {
			errs = append(errs, errors.New("tokenURL must be an absolute https URL"))
		}
	}
	switch c.EffectivePreset() {
	case PresetZITADEL:
		for name, set := range map[string]bool{"audience": c.Audience != "", "scopes": len(c.Scopes) > 0, "tokenURL": c.TokenURL != ""} {
			if set {
				errs = append(errs, fmt.Errorf("%s: the zitadel preset's audience is projectIDFile, at ZITADEL's token endpoint", name))
			}
		}
	case PresetGeneric:
		if c.ProjectIDFile != "" {
			errs = append(errs, errors.New("projectIDFile: the zitadel preset's; set audience under preset generic"))
		}
	default:
		errs = append(errs, fmt.Errorf("preset %q is not zitadel or generic", c.Preset))
	}
	sort.Slice(errs, func(i, j int) bool { return errs[i].Error() < errs[j].Error() })
	return errs
}
