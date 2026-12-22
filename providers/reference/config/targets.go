// SPDX-License-Identifier: Apache-2.0

// Package config loads and validates the isolated capability provider's immutable target registry.
// Each provider instance serves exactly one environment (sandbox, staging, or production) and a
// finite set of registered targets.
package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"sigs.k8s.io/yaml"

	"github.com/Smana/maku/internal/capwire"
)

// Cloud providers supported by the reference diagnostic gateway.
const (
	CloudAWS = "aws"
	CloudGCP = "gcp"
)

// Config is the reference provider's configuration file.
type Config struct {
	ProviderID    string                  `json:"providerID"`
	Environment   string                  `json:"environment"`
	Listen        string                  `json:"listen"`
	FactoryOrigin string                  `json:"factoryOrigin"`
	FactoryPeer   string                  `json:"factoryPeer"`
	CertFile      string                  `json:"certFile"`
	KeyFile       string                  `json:"keyFile"`
	ClientCAFile  string                  `json:"clientCAFile"`
	FactoryCAFile string                  `json:"factoryCAFile"`
	Validation    ValidationConfig        `json:"validation,omitzero"`
	Targets       map[string]TargetConfig `json:"targets"`
}

// ValidationConfig enables the v2 isolated Kubernetes Job runner for infra.plan and integration.test.
type ValidationConfig struct {
	Namespace   string `json:"namespace,omitempty"`
	RunnerImage string `json:"runnerImage,omitempty"`
}

// TargetConfig maps one logical target name to one cloud resource and read-only identity.
// Threshold is intentionally excluded from MappingDigest so routine threshold tuning never breaks
// an enrolled capability version.
type TargetConfig struct {
	Cloud                string  `json:"cloud"`
	Environment          string  `json:"environment"`
	AccountOrProject     string  `json:"accountOrProject"`
	Resource             string  `json:"resource"`
	Region               string  `json:"region"`
	Threshold            float64 `json:"threshold"`
	EvidenceTTLSeconds   int     `json:"evidenceTTLSeconds,omitempty"`
	RoleOrServiceAccount string  `json:"roleOrServiceAccount"`
}

// EvidenceTTL returns the target's mandatory raw-evidence expiration window.
func (t TargetConfig) EvidenceTTL() time.Duration {
	if t.EvidenceTTLSeconds <= 0 {
		return capwire.DefaultEvidenceRetention
	}
	return time.Duration(t.EvidenceTTLSeconds) * time.Second
}

// MappingDigest hashes the immutable resource and identity binding for targetName (excluding the
// tunable metric threshold so alert threshold edits do not force version bumps).
func (t TargetConfig) MappingDigest(targetName string) string {
	type canonical struct {
		Name                 string `json:"name"`
		Cloud                string `json:"cloud"`
		Environment          string `json:"environment"`
		AccountOrProject     string `json:"accountOrProject"`
		Resource             string `json:"resource"`
		Region               string `json:"region"`
		RoleOrServiceAccount string `json:"roleOrServiceAccount"`
	}
	raw, _ := json.Marshal(canonical{
		Name:                 targetName,
		Cloud:                t.Cloud,
		Environment:          t.Environment,
		AccountOrProject:     t.AccountOrProject,
		Resource:             t.Resource,
		Region:               t.Region,
		RoleOrServiceAccount: t.RoleOrServiceAccount,
	})
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// Load reads, strictly decodes, and validates a provider YAML configuration file.
func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return nil, fmt.Errorf("provider config: %w", err)
	}
	return Parse(raw)
}

// Parse strictly decodes and validates provider configuration YAML.
func Parse(raw []byte) (*Config, error) {
	j, err := yaml.YAMLToJSONStrict(raw)
	if err != nil {
		return nil, fmt.Errorf("provider config: invalid YAML: %w", err)
	}
	dec := json.NewDecoder(strings.NewReader(string(j)))
	dec.DisallowUnknownFields()
	var cfg Config
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("provider config: %w", err)
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// Validate enforces single-environment isolation, bounded retention, and non-wildcard registrations.
func (c *Config) Validate() error {
	if !capwire.ValidName(c.ProviderID) {
		return fmt.Errorf("provider config: invalid providerID %q", c.ProviderID)
	}
	if !capwire.ValidEnvironment(c.Environment) {
		return fmt.Errorf("provider config: invalid environment %q", c.Environment)
	}
	if len(c.Targets) == 0 {
		return errors.New("provider config: at least one target is required")
	}
	for name, t := range c.Targets {
		if !capwire.ValidName(name) || strings.Contains(name, "*") {
			return fmt.Errorf("provider config: invalid target name %q", name)
		}
		if t.Cloud != CloudAWS && t.Cloud != CloudGCP {
			return fmt.Errorf("provider config: target %s: unsupported cloud %q", name, t.Cloud)
		}
		if t.Environment != c.Environment {
			return fmt.Errorf("provider config: target %s environment %q != provider environment %q (cross-environment isolation)", name, t.Environment, c.Environment)
		}
		if strings.TrimSpace(t.AccountOrProject) == "" || strings.Contains(t.AccountOrProject, "*") {
			return fmt.Errorf("provider config: target %s: accountOrProject required", name)
		}
		if strings.TrimSpace(t.Resource) == "" || strings.Contains(t.Resource, "*") {
			return fmt.Errorf("provider config: target %s: resource required", name)
		}
		if strings.TrimSpace(t.RoleOrServiceAccount) == "" {
			return fmt.Errorf("provider config: target %s: roleOrServiceAccount required", name)
		}
		if math.IsNaN(t.Threshold) || math.IsInf(t.Threshold, 0) || t.Threshold <= 0 {
			return fmt.Errorf("provider config: target %s: threshold must be finite and positive", name)
		}
		if ttl := t.EvidenceTTL(); ttl <= 0 || ttl > capwire.MaxEvidenceRetention {
			return fmt.Errorf("provider config: target %s: evidenceTTL %s out of range", name, ttl)
		}
	}
	return nil
}

// Lookup resolves a registered target only when environment and mappingDigest match exactly.
func (c *Config) Lookup(targetName, environment, mappingDigest string) (TargetConfig, error) {
	if c == nil {
		return TargetConfig{}, errors.New("provider config: not loaded")
	}
	if environment != c.Environment {
		return TargetConfig{}, fmt.Errorf("provider config: environment %q does not match provider %q", environment, c.Environment)
	}
	t, ok := c.Targets[targetName]
	if !ok {
		return TargetConfig{}, fmt.Errorf("provider config: unknown target %q", targetName)
	}
	if t.Environment != environment {
		return TargetConfig{}, errors.New("provider config: target environment mismatch")
	}
	if mappingDigest != "" && t.MappingDigest(targetName) != mappingDigest {
		return TargetConfig{}, errors.New("provider config: mappingDigest mismatch")
	}
	return t, nil
}
