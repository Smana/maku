// SPDX-License-Identifier: Apache-2.0

package config

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
)

// UnsafeChatUnsignedDeputy is the broker's own install code, never the chart's: a chat provider
// runs over an unsigned transport (Slack Socket Mode) with allowUnsignedDecisions set, so a
// compromised adapter could forge forge.push decisions. GET /api/install derives it, see
// Config.EffectiveUnsafe.
const UnsafeChatUnsignedDeputy = "chat_unsigned_deputy"

// The chat transports of a provider: socket is outbound-only and unsigned, events is a signed
// HTTP edge the broker verifies itself.
const (
	ChatTransportSocket = "socket"
	ChatTransportEvents = "events"
)

// The intent classifier's modes.
const (
	ChatIntentsOn     = "on"
	ChatIntentsShadow = "shadow"
	ChatIntentsOff    = "off"
)

// legacyChatWarning is the deprecation sentence a legacy human.slack* file earns. The broker serves
// native human.chat in full (the link page, the classifier and every chat route), but a human.chat
// file serves no /api/slack/* route, so the move goes with a Slack App that calls /api/chat/*.
const legacyChatWarning = "human.slackLink, slackDecide, slackStop, slackRetry, slackAnswer and slackIntents are deprecated: " +
	"move to human.chat together with a Slack App that calls /api/chat/* (a human.chat file serves no /api/slack/* route); " +
	"until then these blocks keep working"

// ChatConfig is human.chat: every chat provider and the Tier-1 intent classifier they share. It
// replaces the six human.slack* blocks, which stay accepted for one release (see applyLegacyChat).
type ChatConfig struct {
	// Intents enables intent_classify for all chat providers. Absent, classification is off.
	Intents   *ChatIntentsConfig `json:"intents,omitempty"`
	Providers ChatProviders      `json:"providers,omitzero"`
}

// ChatProviders names the providers a broker serves; each is off unless declared and enabled.
type ChatProviders struct {
	Slack *ChatSlackConfig `json:"slack,omitempty"`
}

// ChatSlackConfig is human.chat.providers.slack. The defaults are the safe ones: Socket Mode, no
// private repository (Lock 3) and no decision over an unsigned transport (SS4).
type ChatSlackConfig struct {
	Enabled bool `json:"enabled,omitempty"`
	// Principal is the sponsored principal (one of human.mcp.sponsored) the Slack adapter acts as.
	Principal string `json:"principal,omitempty"`
	// WorkspaceID is the one Slack team whose users are this broker's.
	WorkspaceID string `json:"workspaceID,omitempty"`
	// Transport is socket (default) or events.
	Transport string `json:"transport,omitempty"`
	// SigningSecretFile is Slack's signing secret, read at use so a rotation needs no restart:
	// required under events, forbidden under socket (Slack signs nothing there).
	SigningSecretFile string `json:"signingSecretFile,omitempty"`
	// AllowPrivateRepos admits a private repository to chat intake. Default false.
	AllowPrivateRepos bool `json:"allowPrivateRepos,omitempty"`
	// AllowUnsignedDecisions lets Approve/Deny buttons decide a forge.push over an unsigned
	// transport. Default false; true under socket raises chat_unsigned_deputy.
	AllowUnsignedDecisions bool `json:"allowUnsignedDecisions,omitempty"`
	// LinkRepository (owner/name) is the repository whose GitHub App installation names the
	// account's login on the link page. Optional.
	LinkRepository string `json:"linkRepository,omitempty"`
}

// ChatIntentsConfig is human.chat.intents: the route to the model gateway and the bounds of a
// classification, shared by every provider. InternalURL and InternalAPIKeyFile name a second,
// internal gateway that private repositories' text may go to; they are set together or not at all.
type ChatIntentsConfig struct {
	URL                string   `json:"url,omitempty"`
	APIKeyFile         string   `json:"apiKeyFile,omitempty"`
	InternalURL        string   `json:"internalURL,omitempty"`
	InternalAPIKeyFile string   `json:"internalAPIKeyFile,omitempty"`
	Mode               string   `json:"mode,omitempty"`
	MinConfidence      float64  `json:"minConfidence,omitempty"`
	ConfirmTTL         Duration `json:"confirmTTL,omitzero"`
	MaxInputChars      int      `json:"maxInputChars,omitempty"`
	DailyCalls         int      `json:"dailyCalls,omitempty"`
	PerUserPerHour     int      `json:"perUserPerHour,omitempty"`
	RetentionDays      int      `json:"retentionDays,omitempty"`
}

// withDefaults fills only the absent values, as SlackIntentsConfig's does, so a negative stays
// negative and is refused. Mode defaults to on (the block exists to classify). YAML 1.1 reads a
// bare on or off as a boolean, which the decode hands over as "true" or "false": the switch means
// what the operator wrote, so it is read back as on or off before it is checked.
func (c ChatIntentsConfig) withDefaults() ChatIntentsConfig {
	switch c.Mode {
	case "", "true":
		c.Mode = ChatIntentsOn
	case "false":
		c.Mode = ChatIntentsOff
	}
	if c.MinConfidence == 0 {
		c.MinConfidence = DefaultMinConfidence
	}
	if c.ConfirmTTL.Duration == 0 {
		c.ConfirmTTL.Duration = DefaultConfirmTTL
	}
	if c.MaxInputChars == 0 {
		c.MaxInputChars = DefaultMaxInputChars
	}
	if c.DailyCalls == 0 {
		c.DailyCalls = DefaultIntentDailyCalls
	}
	if c.PerUserPerHour == 0 {
		c.PerUserPerHour = DefaultIntentPerUserPerHour
	}
	if c.RetentionDays == 0 {
		c.RetentionDays = DefaultIntentRetentionDays
	}
	return c
}

// ChatIntents is human.chat.intents with its defaults applied, and whether the block is set.
func (c Config) ChatIntents() (ChatIntentsConfig, bool) {
	if c.Human.Chat.Intents == nil {
		return ChatIntentsConfig{}, false
	}
	return c.Human.Chat.Intents.withDefaults(), true
}

// EffectiveUnsafe is Install.Unsafe plus the codes the broker derives from its own config: today
// chat_unsigned_deputy, when an enabled provider is on the unsigned socket transport and allows
// unsigned decisions. GET /api/install serves it. It never aliases Install.Unsafe.
func (c Config) EffectiveUnsafe() []string {
	out := slices.Clone(c.Install.Unsafe)
	if s := c.Human.Chat.Providers.Slack; s != nil && s.Enabled &&
		s.Transport == ChatTransportSocket && s.AllowUnsignedDecisions &&
		!slices.Contains(out, UnsafeChatUnsignedDeputy) {
		out = append(out, UnsafeChatUnsignedDeputy)
	}
	return out
}

// legacySlackBlocks names the human.slack* blocks a file sets, in the order the docs list them.
func (h HumanConfig) legacySlackBlocks() []string {
	var set []string
	for _, b := range []struct {
		name string
		set  bool
	}{
		{"human.slackLink", h.SlackLink != nil},
		{"human.slackDecide", h.SlackDecide != nil},
		{"human.slackStop", h.SlackStop != nil},
		{"human.slackRetry", h.SlackRetry != nil},
		{"human.slackAnswer", h.SlackAnswer != nil},
		{"human.slackIntents", h.SlackIntents != nil},
	} {
		if b.set {
			set = append(set, b.name)
		}
	}
	return set
}

// ChatSynthesized reports whether human.chat.providers.slack was built by the legacy shim from the
// human.slack* blocks rather than declared: such a provider serves an /api/chat/* act route only
// where the matching legacy block is set.
func (c Config) ChatSynthesized() bool { return c.chatSynthesized }

// chatDeclared reports whether the file itself sets anything under human.chat, as opposed to a
// provider the legacy shim synthesized.
func (c Config) chatDeclared() bool {
	return !c.chatSynthesized && (c.Human.Chat.Providers.Slack != nil || c.Human.Chat.Intents != nil)
}

// applyChatDefaults fills a declared provider's transport and, when the file sets no human.chat but
// does set a legacy human.slack* block, synthesizes human.chat from it (the one-release shim). The
// legacy blocks stay as they are: the legacy routes keep working from them, the synthesized
// provider is additive. The shim's transport is always socket (no legacy block carries a signing
// secret), allowPrivateRepos false and allowUnsignedDecisions false: the legacy /api/slack/*
// routes never consult the synthesized provider, so a legacy slackDecide install keeps deciding
// as before and raises no chat_unsigned_deputy banner.
func (c *Config) applyChatDefaults() {
	h := &c.Human
	if len(h.legacySlackBlocks()) > 0 && h.Chat.Providers.Slack == nil && h.Chat.Intents == nil {
		c.chatSynthesized = true
		var principal, team string
		for _, p := range []struct{ principal, team string }{
			legacyPair(h.SlackLink), legacyPair(h.SlackDecide), legacyPair(h.SlackStop),
			legacyPair(h.SlackRetry), legacyPair(h.SlackAnswer),
		} {
			if principal == "" && p.principal != "" {
				principal, team = p.principal, p.team
			}
		}
		if i := h.SlackIntents; i != nil && principal == "" {
			principal, team = i.Principal, i.TeamID
		}
		s := &ChatSlackConfig{
			Enabled: true, Principal: principal, WorkspaceID: team,
			Transport: ChatTransportSocket,
		}
		if l := h.SlackLink; l != nil {
			s.LinkRepository = l.Repository
		}
		h.Chat.Providers.Slack = s
		// Once per load: a provider is synthesized only while human.chat is empty, so a second
		// ApplyDefaults finds it set and adds nothing.
		c.Warnings = append(c.Warnings, legacyChatWarning)
		if i := h.SlackIntents; i != nil {
			h.Chat.Intents = &ChatIntentsConfig{
				URL: i.URL, APIKeyFile: i.APIKeyFile, MinConfidence: i.MinConfidence, ConfirmTTL: i.ConfirmTTL,
				MaxInputChars: i.MaxInputChars, DailyCalls: i.DailyCalls, PerUserPerHour: i.PerUserPerHour,
				RetentionDays: i.RetentionDays,
			}
		}
	}
	if s := h.Chat.Providers.Slack; s != nil && s.Transport == "" {
		s.Transport = ChatTransportSocket
	}
}

// legacyPair is a legacy block's principal and team, empty when the block is unset.
func legacyPair[T interface {
	*SlackLinkConfig | *SlackDecideConfig
}](b T) (p struct{ principal, team string }) {
	switch v := any(b).(type) {
	case *SlackLinkConfig:
		if v != nil {
			p.principal, p.team = v.Principal, v.TeamID
		}
	case *SlackDecideConfig:
		if v != nil {
			p.principal, p.team = v.Principal, v.TeamID
		}
	}
	return p
}

// validateChat checks what the file declares under human.chat, and the conflict with the legacy
// blocks. A synthesized provider is not re-checked: the legacy validation already covered its
// source, and its errors would name a block the file does not have.
func (c *Config) validateChat() []error {
	h := c.Human
	var errs []error
	if c.chatSynthesized {
		return nil
	}
	if h.EffectiveMode() == HumanModeLocal {
		if c.chatDeclared() {
			errs = append(errs, errors.New("human.chat: mode local takes no chat: a chat provider names a sponsored principal and a GitHub link, neither of which mode local has"))
		}
		return errs
	}
	if legacy := h.legacySlackBlocks(); len(legacy) > 0 && c.chatDeclared() {
		errs = append(errs, fmt.Errorf("human.chat.providers.slack: declared together with %s: use one or the other, human.chat replaces the human.slack* blocks",
			strings.Join(legacy, ", ")))
	}
	if s := h.Chat.Providers.Slack; s != nil && s.Enabled {
		errs = append(errs, s.validate(h)...)
	}
	errs = append(errs, chatPrincipalsUnique(c.chatProviders())...)
	if i := h.Chat.Intents; i != nil {
		errs = append(errs, i.withDefaults().validate()...)
	}
	return errs
}

// chatProvider is one enabled provider's key and the sponsored principal its adapter acts as.
type chatProvider struct{ name, principal string }

// chatProviders lists the enabled providers in key order. Only slack decodes today: a provider key
// needs a registered ProofVerifier, so the strict decode refuses any other (v5 §7.1).
func (c Config) chatProviders() []chatProvider {
	var out []chatProvider
	if s := c.Human.Chat.Providers.Slack; s != nil && s.Enabled {
		out = append(out, chatProvider{name: "slack", principal: s.Principal})
	}
	return out
}

// chatPrincipalsUnique refuses a principal named by two providers: the broker scopes a caller to
// the one provider and workspace its principal is the adapter of (v5 §1.2), which a shared
// principal would make ambiguous.
func chatPrincipalsUnique(ps []chatProvider) []error {
	var errs []error
	first := map[string]string{}
	for _, p := range ps {
		if prev, ok := first[p.principal]; ok {
			errs = append(errs, fmt.Errorf("human.chat.providers.%s.principal: %q is already human.chat.providers.%s's: one principal per provider", p.name, p.principal, prev))
			continue
		}
		first[p.principal] = p.name
	}
	return errs
}

func (s ChatSlackConfig) validate(h HumanConfig) []error {
	const p = "human.chat.providers.slack"
	var errs []error
	if !slices.ContainsFunc(h.MCP.Sponsored, func(sp SponsoredConfig) bool { return sp.Name == s.Principal }) {
		errs = append(errs, fmt.Errorf("%s.principal: %q is not one of human.mcp.sponsored", p, s.Principal))
	}
	if !slackTeamRE.MatchString(s.WorkspaceID) {
		errs = append(errs, fmt.Errorf("%s.workspaceID: %q is not a Slack workspace id", p, s.WorkspaceID))
	}
	switch s.Transport {
	case ChatTransportEvents:
		if s.SigningSecretFile == "" {
			errs = append(errs, fmt.Errorf("%s.signingSecretFile: is required under transport events: the broker verifies Slack's signature", p))
		}
	case ChatTransportSocket:
		if s.SigningSecretFile != "" {
			errs = append(errs, fmt.Errorf("%s.signingSecretFile: is refused under transport socket: Slack signs nothing there", p))
		}
	default:
		errs = append(errs, fmt.Errorf("%s.transport: %q is not %s or %s", p, s.Transport, ChatTransportSocket, ChatTransportEvents))
	}
	if s.LinkRepository != "" && !repositoryRE.MatchString(s.LinkRepository) {
		errs = append(errs, fmt.Errorf("%s.linkRepository: %q is not owner/name", p, s.LinkRepository))
	}
	// A link is to the account's GitHub link, and every route resolves the human's login through it.
	if h.Access == nil {
		errs = append(errs, errors.New(p+" needs human.access: a link and every chat write resolve the human's GitHub login"))
	}
	return errs
}

// absoluteHTTP reports whether u is an absolute http(s) URL with a host and no userinfo.
func absoluteHTTP(u string) bool {
	p, err := url.Parse(u)
	return err == nil && p.Host != "" && p.User == nil && (p.Scheme == "http" || p.Scheme == "https")
}

// validate reads the defaulted values and reports every problem at once.
func (c ChatIntentsConfig) validate() []error {
	const p = "human.chat.intents"
	var errs []error
	switch c.Mode {
	case ChatIntentsOn, ChatIntentsShadow, ChatIntentsOff:
	default:
		errs = append(errs, fmt.Errorf("%s.mode: %q is not %s, %s or %s", p, c.Mode, ChatIntentsOn, ChatIntentsShadow, ChatIntentsOff))
	}
	if c.URL == "" {
		errs = append(errs, errors.New(p+".url: is required: the route is named, never guessed"))
	} else if !absoluteHTTP(c.URL) {
		errs = append(errs, fmt.Errorf("%s.url: %q must be an absolute http(s)://host[:port]/ URL with no userinfo", p, c.URL))
	}
	if c.APIKeyFile == "" {
		errs = append(errs, errors.New(p+".apiKeyFile: is required: a classifier with no key would 401 every call"))
	}
	switch {
	case c.InternalURL == "" && c.InternalAPIKeyFile != "":
		errs = append(errs, errors.New(p+".internalURL: is required with internalAPIKeyFile: set both or neither"))
	case c.InternalURL != "" && c.InternalAPIKeyFile == "":
		errs = append(errs, errors.New(p+".internalAPIKeyFile: is required with internalURL: set both or neither"))
	case c.InternalURL != "" && !absoluteHTTP(c.InternalURL):
		errs = append(errs, fmt.Errorf("%s.internalURL: %q must be an absolute http(s)://host[:port]/ URL with no userinfo", p, c.InternalURL))
	}
	if c.MinConfidence <= 0 || c.MinConfidence > 1 {
		errs = append(errs, fmt.Errorf("%s.minConfidence: %g must be above 0 and at most 1", p, c.MinConfidence))
	}
	if c.ConfirmTTL.Duration < time.Minute || c.ConfirmTTL.Duration > time.Hour {
		errs = append(errs, fmt.Errorf("%s.confirmTTL: %s must be between 1m and 1h", p, c.ConfirmTTL.Duration))
	}
	if c.MaxInputChars < 200 {
		errs = append(errs, fmt.Errorf("%s.maxInputChars: %d must be at least 200", p, c.MaxInputChars))
	}
	if c.DailyCalls < 1 {
		errs = append(errs, fmt.Errorf("%s.dailyCalls: %d must be at least 1", p, c.DailyCalls))
	}
	if c.PerUserPerHour < 1 {
		errs = append(errs, fmt.Errorf("%s.perUserPerHour: %d must be at least 1", p, c.PerUserPerHour))
	}
	if c.RetentionDays < 1 {
		errs = append(errs, fmt.Errorf("%s.retentionDays: %d must be at least 1", p, c.RetentionDays))
	}
	return errs
}
