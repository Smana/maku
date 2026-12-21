// SPDX-License-Identifier: Apache-2.0

package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"

	yamlv3 "go.yaml.in/yaml/v3"

	"github.com/Smana/maku/internal/capwire"
)

// CapabilityTarget registers one isolated cloud capability provider target in the platform config.
type CapabilityTarget struct {
	Provider          string   `json:"provider"`
	Origin            string   `json:"origin"`
	PeerIdentity      string   `json:"peerIdentity"`
	Environment       string   `json:"environment"`
	MappingDigest     string   `json:"mappingDigest"`
	MaxConcurrent     int      `json:"maxConcurrent,omitempty"`
	EvidenceRetention Duration `json:"evidenceRetention,omitzero"`
}

// CapabilityBinding lets one listed repository request one bounded operation on a registered target.
// Built-in operations supply safe defaults for approval, output, audience, and limits.
type CapabilityBinding struct {
	Repository        string   `json:"repository"`
	Target            string   `json:"target"`
	Operation         string   `json:"operation"`
	Allow             []string `json:"allow,omitempty"`
	AllowUsers        []string `json:"allowUsers,omitempty"`
	Approval          string   `json:"approval,omitempty"`
	Review            []string `json:"review,omitempty"`
	IndependentReview []string `json:"independentReview,omitempty"`
	Outcomes          []string `json:"outcomes,omitempty"`
	Workflows         []string `json:"workflows,omitempty"`
	Output            string   `json:"output,omitempty"`
	Audience          string   `json:"audience,omitempty"`
	MaxDuration       Duration `json:"maxDuration,omitzero"`
	MaxCalls          int      `json:"maxCalls,omitempty"`
	MaxConcurrent     int      `json:"maxConcurrent,omitempty"`
	MaxResultBytes    int      `json:"maxResultBytes,omitempty"`
}

// CapabilityEventRule maps an allowlisted automated event sender (e.g. RunLore) to a
// pre-authorized, read-only diagnostic binding.
type CapabilityEventRule struct {
	Principal  string   `json:"principal"`
	BindingID  string   `json:"bindingID"`
	AlertNames []string `json:"alertNames,omitempty"`
}

// CapabilityAuditExport configures the optional HTTPS sink for external capability audit export.
type CapabilityAuditExport struct {
	Endpoint          string   `json:"endpoint,omitempty"`
	CAFile            string   `json:"caFile,omitempty"`
	ClientCertFile    string   `json:"clientCertFile,omitempty"`
	ClientKeyFile     string   `json:"clientKeyFile,omitempty"`
	SigningSecretFile string   `json:"signingSecretFile,omitempty"`
	Interval          Duration `json:"interval,omitzero"`
	BatchSize         int      `json:"batchSize,omitempty"`
}

// CapabilityServer configures the optional factory mTLS listener for provider redemption and
// renewal, plus the mounted HMAC key used to sign web preview tokens.
type CapabilityServer struct {
	Listen         string     `json:"listen,omitempty"`
	TLS            *ServerTLS `json:"tls,omitempty"`
	ClientCAFile   string     `json:"clientCAFile,omitempty"`
	ProviderCAFile string     `json:"providerCAFile,omitempty"`
	ClientCertFile string     `json:"clientCertFile,omitempty"`
	ClientKeyFile  string     `json:"clientKeyFile,omitempty"`
	PreviewKeyFile string     `json:"previewKeyFile,omitempty"`
}

var (
	validTargetKeys = map[string]bool{
		"provider": true, "origin": true, "peerIdentity": true,
		"environment": true, "mappingDigest": true, "maxConcurrent": true, "evidenceRetention": true,
	}
	validBindingKeys = map[string]bool{
		"repository": true, "target": true, "operation": true,
		"allow": true, "allowUsers": true, "approval": true, "review": true, "independentReview": true,
		"outcomes": true, "workflows": true, "output": true, "audience": true,
		"maxDuration": true, "maxCalls": true, "maxConcurrent": true, "maxResultBytes": true,
	}
	validCapServerKeys = map[string]bool{
		"listen": true, "tls": true, "clientCAFile": true,
		"providerCAFile": true, "clientCertFile": true, "clientKeyFile": true, "previewKeyFile": true,
	}
)

// checkCapabilityBlocks validates raw YAML for capabilityTargets, capabilities, and
// capabilityServer before JSON conversion can fold duplicate or differently cased keys.
// It also forbids trailing YAML documents whenever any capability block is present.
func checkCapabilityBlocks(raw []byte) error {
	dec := yamlv3.NewDecoder(bytes.NewReader(raw))
	var first yamlv3.Node
	if err := dec.Decode(&first); err != nil {
		return nil //nolint:nilerr // YAMLToJSON reports malformed YAML
	}
	if len(first.Content) == 0 || first.Content[0].Kind != yamlv3.MappingNode {
		return nil
	}
	var second yamlv3.Node
	hasSecondDoc := !errors.Is(dec.Decode(&second), io.EOF)

	top := first.Content[0].Content
	seenBlock := map[string]bool{}
	hasCap := false
	for i := 0; i+1 < len(top); i += 2 {
		k := top[i].Value
		v := top[i+1]
		low := strings.ToLower(k)
		switch low {
		case "capabilitytargets":
			if k != "capabilityTargets" {
				return fmt.Errorf("config: %q must be spelled capabilityTargets", k)
			}
			hasCap = true
			if seenBlock[k] {
				return errors.New("config: capabilityTargets is written twice")
			}
			seenBlock[k] = true
			if err := checkStrictNestedMap(v, "capabilityTargets", validTargetKeys); err != nil {
				return err
			}
		case "capabilities":
			if k != "capabilities" {
				return fmt.Errorf("config: %q must be spelled capabilities", k)
			}
			hasCap = true
			if seenBlock[k] {
				return errors.New("config: capabilities is written twice")
			}
			seenBlock[k] = true
			if err := checkStrictNestedMap(v, "capabilities", validBindingKeys); err != nil {
				return err
			}
		case "capabilityserver":
			if k != "capabilityServer" {
				return fmt.Errorf("config: %q must be spelled capabilityServer", k)
			}
			hasCap = true
			if seenBlock[k] {
				return errors.New("config: capabilityServer is written twice")
			}
			seenBlock[k] = true
			if err := checkStrictMapKeys(v, "capabilityServer", validCapServerKeys); err != nil {
				return err
			}
		}
	}
	if hasCap && hasSecondDoc {
		return errors.New("config: trailing YAML document is not allowed with capability configuration")
	}
	return nil
}

func checkStrictNestedMap(node *yamlv3.Node, prefix string, allowed map[string]bool) error {
	if node.Kind == yamlv3.ScalarNode && node.Tag == "!!null" {
		return nil
	}
	if node.Kind != yamlv3.MappingNode {
		return fmt.Errorf("config: %s must be a mapping", prefix)
	}
	seenOuter := map[string]bool{}
	for i := 0; i+1 < len(node.Content); i += 2 {
		id := node.Content[i].Value
		if seenOuter[id] {
			return fmt.Errorf("config: %s.%s is written twice", prefix, id)
		}
		seenOuter[id] = true
		if err := checkStrictMapKeys(node.Content[i+1], prefix+"."+id, allowed); err != nil {
			return err
		}
	}
	return nil
}

func checkStrictMapKeys(node *yamlv3.Node, prefix string, allowed map[string]bool) error {
	if node.Kind == yamlv3.ScalarNode && node.Tag == "!!null" {
		return nil
	}
	if node.Kind != yamlv3.MappingNode {
		return fmt.Errorf("config: %s must be a mapping", prefix)
	}
	seen := map[string]bool{}
	for i := 0; i+1 < len(node.Content); i += 2 {
		k := node.Content[i].Value
		if seen[k] {
			return fmt.Errorf("config: %s.%s is written twice", prefix, k)
		}
		seen[k] = true
		if !allowed[k] {
			return fmt.Errorf("config: %s.%s is not a supported field (keys are exact lower camel case)", prefix, k)
		}
	}
	return nil
}

// applyCapabilityDefaults fills built-in safe defaults for target concurrency/retention and
// operation-implied output, audience, approval mode, and limits.
func (c *Config) applyCapabilityDefaults() {
	for name, t := range c.CapabilityTargets {
		if t.MaxConcurrent == 0 {
			t.MaxConcurrent = capwire.DefaultMaxConcurrent
		}
		if t.EvidenceRetention.Duration == 0 {
			t.EvidenceRetention = Duration{Duration: capwire.DefaultEvidenceRetention}
		}
		c.CapabilityTargets[name] = t
	}
	for id, b := range c.Capabilities {
		spec, ok := capwire.LookupOperation(b.Operation)
		if !ok {
			continue
		}
		if b.Approval == "" {
			t := c.CapabilityTargets[b.Target]
			switch {
			case b.Operation == capwire.OpInfraPlan && t.Environment == capwire.EnvProduction:
				b.Approval = capwire.ApprovalIndependentReview
			case (b.Operation == capwire.OpInfraPlan || b.Operation == capwire.OpIntegrationTest) && t.Environment == capwire.EnvStaging:
				b.Approval = capwire.ApprovalReview
			case b.Operation == capwire.OpLogsRead && t.Environment == capwire.EnvProduction:
				b.Approval = capwire.ApprovalReview
			default:
				b.Approval = capwire.ApprovalPreauthorized
			}
		}
		if b.Output == "" {
			b.Output = spec.DefaultOutput
		}
		if b.Audience == "" {
			b.Audience = capwire.AudienceRoomHistoryV1
		}
		if b.MaxDuration.Duration == 0 {
			b.MaxDuration = Duration{Duration: spec.DefaultMaxDuration}
		}
		if b.MaxCalls == 0 {
			b.MaxCalls = spec.DefaultMaxCalls
		}
		if b.MaxConcurrent == 0 {
			b.MaxConcurrent = spec.DefaultMaxConcurrent
		}
		if b.MaxResultBytes == 0 {
			b.MaxResultBytes = spec.MaxResultBytes
		}
		c.Capabilities[id] = b
	}
}

func (c *Config) validateCapabilities(seenRepo map[string]bool, bad func(string, ...any)) {
	if len(c.Capabilities) > capwire.MaxBindings {
		bad("capabilities holds %d entries, at most %d", len(c.Capabilities), capwire.MaxBindings)
	}

	targetNames := make([]string, 0, len(c.CapabilityTargets))
	for name := range c.CapabilityTargets {
		targetNames = append(targetNames, name)
	}
	slices.Sort(targetNames)

	for _, name := range targetNames {
		t := c.CapabilityTargets[name]
		if !capwire.ValidName(name) || strings.Contains(name, "*") {
			bad("capabilityTargets.%s: target name must be a DNS label", name)
		}
		if !capwire.ValidName(t.Provider) {
			bad("capabilityTargets.%s.provider: %q must be a DNS label", name, t.Provider)
		}
		if u, err := url.Parse(t.Origin); err != nil || u.Scheme != "https" || u.Host == "" ||
			u.User != nil || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" ||
			strings.Contains(u.Host, "*") {
			bad("capabilityTargets.%s.origin: %q must be an https://<host> origin without credentials, path, query, or wildcards", name, t.Origin)
		}
		if strings.TrimSpace(t.PeerIdentity) == "" || strings.Contains(t.PeerIdentity, "*") {
			bad("capabilityTargets.%s.peerIdentity: exact non-empty peer identity is required", name)
		}
		if !capwire.ValidEnvironment(t.Environment) {
			bad("capabilityTargets.%s.environment: %q must be sandbox, staging, or production", name, t.Environment)
		}
		if !capwire.ValidDigest(t.MappingDigest) {
			bad("capabilityTargets.%s.mappingDigest: %q must be sha256:<64 hex>", name, t.MappingDigest)
		}
		if t.MaxConcurrent < 1 || t.MaxConcurrent > capwire.CeilingMaxConcurrent {
			bad("capabilityTargets.%s.maxConcurrent: %d must be between 1 and %d", name, t.MaxConcurrent, capwire.CeilingMaxConcurrent)
		}
		if t.EvidenceRetention.Duration <= 0 || t.EvidenceRetention.Duration > capwire.MaxEvidenceRetention {
			bad("capabilityTargets.%s.evidenceRetention: %s must be > 0 and <= %s", name, t.EvidenceRetention.Duration, capwire.MaxEvidenceRetention)
		}
	}

	ids := make([]string, 0, len(c.Capabilities))
	for id := range c.Capabilities {
		ids = append(ids, id)
	}
	slices.Sort(ids)

	for _, id := range ids {
		b := c.Capabilities[id]
		if !capwire.ValidID(id) {
			bad("capabilities.%s: ID must be a DNS label ending in -v<N> (e.g. payments-health-v1)", id)
		}
		if b.Repository == "" || !seenRepo[strings.ToLower(b.Repository)] {
			bad("capabilities.%s.repository: %q is not a listed repository", id, b.Repository)
		}
		if _, ok := c.CapabilityTargets[b.Target]; !ok {
			bad("capabilities.%s.target: unknown target %q", id, b.Target)
		}
		spec, ok := capwire.LookupOperation(b.Operation)
		if !ok {
			bad("capabilities.%s.operation: unsupported operation %q", id, b.Operation)
			continue
		}
		if t, hasTarget := c.CapabilityTargets[b.Target]; hasTarget {
			if t.Environment == capwire.EnvProduction && !spec.AllowProduction {
				bad("capabilities.%s: operation %s is not permitted in production", id, b.Operation)
			}
			if t.Environment == capwire.EnvProduction && b.Operation == capwire.OpInfraPlan && b.Approval != capwire.ApprovalIndependentReview {
				bad("capabilities.%s: production infra.plan requires approval: independent_review", id)
			}
			if t.Environment == capwire.EnvProduction && b.Operation == capwire.OpLogsRead && b.Approval == capwire.ApprovalPreauthorized {
				bad("capabilities.%s: production logs.read requires approval: review or independent_review", id)
			}
		}
		if len(b.Allow) == 0 && len(b.AllowUsers) == 0 {
			bad("capabilities.%s: allow or allowUsers must name at least one group or user", id)
		}
		for _, g := range b.Allow {
			if strings.TrimSpace(g) == "" {
				bad("capabilities.%s.allow: empty group name", id)
			}
		}
		for _, u := range b.AllowUsers {
			if strings.TrimSpace(u) == "" {
				bad("capabilities.%s.allowUsers: empty user identifier", id)
			}
		}
		switch b.Approval {
		case capwire.ApprovalPreauthorized:
		case capwire.ApprovalReview:
			if len(b.Review) == 0 {
				bad("capabilities.%s.review: required when approval is review", id)
			}
			for _, g := range b.Review {
				if strings.TrimSpace(g) == "" {
					bad("capabilities.%s.review: empty group name", id)
				}
			}
		case capwire.ApprovalIndependentReview:
			if len(b.IndependentReview) == 0 {
				bad("capabilities.%s.independentReview: required when approval is independent_review", id)
			}
			for _, g := range b.IndependentReview {
				if strings.TrimSpace(g) == "" {
					bad("capabilities.%s.independentReview: empty group name", id)
				}
			}
		default:
			bad("capabilities.%s.approval: %q must be preauthorized, review, or independent_review", id, b.Approval)
		}
		for _, o := range b.Outcomes {
			if !ValidOutcome(o) {
				bad("capabilities.%s.outcomes: unknown outcome %q", id, o)
			}
		}
		for _, wf := range b.Workflows {
			if _, exists := c.HarnessProfiles[wf]; !exists {
				bad("capabilities.%s.workflows: unknown workflow %q", id, wf)
			}
		}
		if b.Output != spec.DefaultOutput {
			bad("capabilities.%s.output: %q does not match operation %s (%s)", id, b.Output, b.Operation, spec.DefaultOutput)
		}
		if b.Audience != capwire.AudienceRoomHistoryV1 {
			bad("capabilities.%s.audience: %q must be %s", id, b.Audience, capwire.AudienceRoomHistoryV1)
		}
		if b.MaxDuration.Duration <= 0 || b.MaxDuration.Duration > spec.MaxDurationCeiling {
			bad("capabilities.%s.maxDuration: %s must be > 0 and <= %s", id, b.MaxDuration.Duration, spec.MaxDurationCeiling)
		}
		if b.MaxCalls < 1 || b.MaxCalls > spec.MaxCallsCeiling {
			bad("capabilities.%s.maxCalls: %d must be between 1 and %d", id, b.MaxCalls, spec.MaxCallsCeiling)
		}
		if b.MaxConcurrent < 1 || b.MaxConcurrent > spec.MaxConcurrentCeiling {
			bad("capabilities.%s.maxConcurrent: %d must be between 1 and %d", id, b.MaxConcurrent, spec.MaxConcurrentCeiling)
		}
		if b.MaxResultBytes < 1 || b.MaxResultBytes > spec.MaxResultBytes {
			bad("capabilities.%s.maxResultBytes: %d must be between 1 and %d", id, b.MaxResultBytes, spec.MaxResultBytes)
		}
	}

	if c.CapabilityServer.Listen != "" {
		if c.CapabilityServer.TLS == nil || c.CapabilityServer.TLS.CertFile == "" || c.CapabilityServer.TLS.KeyFile == "" {
			bad("capabilityServer.tls.certFile and keyFile are required when capabilityServer.listen is set")
		}
		if c.CapabilityServer.ClientCAFile == "" {
			bad("capabilityServer.clientCAFile is required when capabilityServer.listen is set")
		}
	}

	for i, ev := range c.CapabilityEvents {
		if strings.TrimSpace(ev.Principal) == "" {
			bad("capabilityEvents[%d].principal: required", i)
		}
		b, ok := c.Capabilities[ev.BindingID]
		if !ok {
			bad("capabilityEvents[%d].bindingID: unknown binding %q", i, ev.BindingID)
			continue
		}
		if b.Approval != capwire.ApprovalPreauthorized {
			bad("capabilityEvents[%d].bindingID: %q must use approval: preauthorized", i, ev.BindingID)
		}
		if spec, ok := capwire.LookupOperation(b.Operation); !ok || spec.RequiresCommit {
			bad("capabilityEvents[%d].bindingID: %q must be a read-only diagnostic operation", i, ev.BindingID)
		}
	}

	if c.CapabilityAuditExport.Endpoint != "" {
		u, err := url.Parse(c.CapabilityAuditExport.Endpoint)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			bad("capabilityAuditExport.endpoint: %q must be an https:// URL without embedded credentials", c.CapabilityAuditExport.Endpoint)
		}
		if c.CapabilityAuditExport.BatchSize < 0 || c.CapabilityAuditExport.BatchSize > 500 {
			bad("capabilityAuditExport.batchSize: %d must be between 0 and 500", c.CapabilityAuditExport.BatchSize)
		}
	}
}

// Capability resolves a single configured capability binding by versioned ID.
func (c *Config) Capability(id string) (capwire.Binding, bool) {
	if c == nil {
		return capwire.Binding{}, false
	}
	b, ok := c.Capabilities[id]
	if !ok {
		return capwire.Binding{}, false
	}
	t, ok := c.CapabilityTargets[b.Target]
	if !ok {
		return capwire.Binding{}, false
	}
	repo := b.Repository
	if r := c.RepositoryFor(b.Repository); r != nil {
		repo = r.Name
	}
	return capwire.Binding{
		ID:         id,
		Repository: repo,
		Target:     b.Target,
		TargetSpec: capwire.Target{
			Name:              b.Target,
			Provider:          t.Provider,
			Origin:            strings.TrimRight(t.Origin, "/"),
			PeerIdentity:      t.PeerIdentity,
			Environment:       t.Environment,
			MappingDigest:     t.MappingDigest,
			MaxConcurrent:     t.MaxConcurrent,
			EvidenceRetention: t.EvidenceRetention.Duration,
		},
		Operation:         b.Operation,
		Allow:             slices.Clone(b.Allow),
		AllowUsers:        slices.Clone(b.AllowUsers),
		Approval:          b.Approval,
		Review:            slices.Clone(b.Review),
		IndependentReview: slices.Clone(b.IndependentReview),
		Outcomes:          slices.Clone(b.Outcomes),
		Workflows:         slices.Clone(b.Workflows),
		Output:            b.Output,
		Audience:          b.Audience,
		MaxDuration:       b.MaxDuration.Duration,
		MaxCalls:          b.MaxCalls,
		MaxConcurrent:     b.MaxConcurrent,
		MaxResultBytes:    b.MaxResultBytes,
	}, true
}

// CapabilitiesForRepo returns all configured capability bindings for repo, sorted by ID.
func (c *Config) CapabilitiesForRepo(repo string) []capwire.Binding {
	if c == nil || len(c.Capabilities) == 0 {
		return nil
	}
	ids := make([]string, 0, len(c.Capabilities))
	for id, b := range c.Capabilities {
		if strings.EqualFold(b.Repository, repo) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	out := make([]capwire.Binding, 0, len(ids))
	for _, id := range ids {
		if b, ok := c.Capability(id); ok {
			out = append(out, b)
		}
	}
	return out
}
