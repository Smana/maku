// SPDX-License-Identifier: Apache-2.0

// Package config loads, defaults, and validates maku-learning's runtime configuration strictly.
// Every role (api, reflect, evaluate, promote, retention, migrate) receives only its own database
// credential reference (env var or mounted file, never argv) and its own projected token audience.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"sigs.k8s.io/yaml"

	"github.com/Smana/maku/internal/store"
)

// Process role subcommands for maku-learning (A3, A13).
const (
	RoleAPI       = "api"
	RoleReflect   = "reflect"
	RoleEvaluate  = "evaluate"
	RolePromote   = "promote"
	RoleRetention = "retention"
	RoleMigrate   = "migrate"
)

// Projected ServiceAccount token audiences per role (Task 4).
const (
	AudienceAPI      = "maku-learning-api"
	AudienceReflect  = "maku-learning-reflect"
	AudienceEvaluate = "maku-learning-evaluate"
	AudiencePromote  = "maku-learning-promote"
)

// Default addresses and timeouts.
const (
	DefaultListen        = ":8083"
	DefaultMetricsListen = ":9090"
	DefaultPollInterval  = 15 * time.Second
)

// Config is the strict runtime configuration for one maku-learning role instance.
type Config struct {
	// Listen is the HTTP/TLS bind address for the api role (default :8083).
	Listen string `json:"listen,omitempty"`
	// MetricsListen is the Prometheus /metrics bind address (default :9090; empty disables).
	MetricsListen string `json:"metricsListen,omitempty"`
	// TLS configures optional TLS 1.3 serving via tlsreload on the api listener.
	TLS *TLSConfig `json:"tls,omitempty"`
	// Database configures where the role's PostgreSQL DSN is read from (env var or file, never argv).
	Database DatabaseConfig `json:"database,omitzero"`
	// Auth configures caller verification on the api role.
	Auth AuthConfig `json:"auth,omitzero"`
	// Broker configures authenticated evidence reads from maku-broker.
	Broker BrokerConfig `json:"broker,omitzero"`
	// Models configures logical model aliases and gateway URLs for reflect/evaluate.
	Models ModelsConfig `json:"models,omitzero"`
	// Repositories bounds the repositories this deployment serves.
	Repositories []string `json:"repositories,omitempty"`
	// PollIntervalSeconds bounds worker polling cadence (reflect/evaluate/promote).
	PollIntervalSeconds int `json:"pollIntervalSeconds,omitempty"`
}

// TLSConfig points at cert-manager-managed PEM files for tlsreload.
type TLSConfig struct {
	CertFile string `json:"certFile"`
	KeyFile  string `json:"keyFile"`
}

// DatabaseConfig references one role's PostgreSQL DSN by env var or mounted file.
type DatabaseConfig struct {
	URLEnv  string `json:"urlEnv,omitempty"`
	URLFile string `json:"urlFile,omitempty"`
}

// AuthConfig bounds accepted caller audiences and optional static bearer token file (for tests/local).
type AuthConfig struct {
	Audience         string   `json:"audience,omitempty"`
	AllowedCallers   []string `json:"allowedCallers,omitempty"`
	SharedSecretFile string   `json:"sharedSecretFile,omitempty"`
}

// BrokerConfig points reflect/evaluate at maku-broker's system API over TLS.
type BrokerConfig struct {
	URL       string `json:"url,omitempty"`
	CAFile    string `json:"caFile,omitempty"`
	TokenFile string `json:"tokenFile,omitempty"`
}

// ModelsConfig names the gateway routes and logical aliases used by learning workers.
type ModelsConfig struct {
	PublicGatewayURL    string `json:"publicGatewayURL,omitempty"`
	InternalGatewayURL  string `json:"internalGatewayURL,omitempty"`
	APIKeyFile          string `json:"apiKeyFile,omitempty"`
	ReflectAlias        string `json:"reflectAlias,omitempty"`
	ReflectFamily       string `json:"reflectFamily,omitempty"`
	SemanticJudgeAlias  string `json:"semanticJudgeAlias,omitempty"`
	SemanticJudgeFamily string `json:"semanticJudgeFamily,omitempty"`
}

// DBEnvVarForRole returns the default environment variable holding a role's DSN.
func DBEnvVarForRole(role string) string {
	switch role {
	case RoleAPI:
		return "LEARNING_API_DATABASE_URL"
	case RoleReflect:
		return "LEARNING_REFLECT_DATABASE_URL"
	case RoleEvaluate:
		return "LEARNING_EVALUATE_DATABASE_URL"
	case RolePromote:
		return "LEARNING_PROMOTE_DATABASE_URL"
	case RoleRetention:
		return "LEARNING_RETENTION_DATABASE_URL"
	case RoleMigrate:
		return "LEARNING_MIGRATION_DATABASE_URL"
	default:
		return ""
	}
}

// StoreRoleForSubcommand maps a maku-learning subcommand to its required PostgreSQL login role.
func StoreRoleForSubcommand(role string) (store.Role, error) {
	switch role {
	case RoleAPI:
		return store.RoleLearningAPI, nil
	case RoleReflect:
		return store.RoleLearningReflect, nil
	case RoleEvaluate:
		return store.RoleLearningEvaluate, nil
	case RolePromote:
		return store.RoleLearningPromote, nil
	case RoleRetention:
		return store.RoleLearningRetention, nil
	case RoleMigrate:
		return store.RoleLearningOwner, nil
	default:
		return "", fmt.Errorf("unknown learning role %q", role)
	}
}

// AudienceForRole returns the projected token audience for long-running role.
func AudienceForRole(role string) string {
	switch role {
	case RoleAPI:
		return AudienceAPI
	case RoleReflect:
		return AudienceReflect
	case RoleEvaluate:
		return AudienceEvaluate
	case RolePromote:
		return AudiencePromote
	default:
		return ""
	}
}

// Parse strictly decodes YAML/JSON config bytes, applies defaults for role, and validates it.
func Parse(raw []byte, role string) (*Config, error) {
	j, err := yaml.YAMLToJSON(raw)
	if err != nil {
		return nil, fmt.Errorf("learning config: %w", err)
	}
	var c Config
	if len(bytes.TrimSpace(j)) > 0 && string(bytes.TrimSpace(j)) != "null" {
		dec := json.NewDecoder(bytes.NewReader(j))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&c); err != nil {
			return nil, fmt.Errorf("learning config: %w", err)
		}
	}
	c.ApplyDefaults(role)
	if err := c.Validate(role); err != nil {
		return nil, fmt.Errorf("learning config: %w", err)
	}
	return &c, nil
}

// Load reads path and parses it strictly for role.
func Load(path, role string) (*Config, error) {
	raw, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return nil, fmt.Errorf("learning config: read %s: %w", path, err)
	}
	return Parse(raw, role)
}

// ApplyDefaults fills omitted defaults for role.
func (c *Config) ApplyDefaults(role string) {
	if role == RoleAPI && c.Listen == "" {
		c.Listen = DefaultListen
	}
	if role != RoleMigrate && role != RoleRetention && c.MetricsListen == "" {
		c.MetricsListen = DefaultMetricsListen
	}
	if c.Database.URLEnv == "" && c.Database.URLFile == "" {
		c.Database.URLEnv = DBEnvVarForRole(role)
	}
	if c.Auth.Audience == "" {
		c.Auth.Audience = AudienceForRole(role)
	}
	if c.PollIntervalSeconds == 0 {
		c.PollIntervalSeconds = int(DefaultPollInterval.Seconds())
	}
}

// Validate checks every role-specific invariant.
func (c *Config) Validate(role string) error {
	if _, err := StoreRoleForSubcommand(role); err != nil {
		return err
	}
	var errs []error
	if c.TLS != nil && (c.TLS.CertFile == "" || c.TLS.KeyFile == "") {
		errs = append(errs, errors.New("tls requires both certFile and keyFile"))
	}
	if c.Database.URLEnv == "" && c.Database.URLFile == "" {
		errs = append(errs, errors.New("database.urlEnv or database.urlFile is required"))
	}
	if c.Broker.URL != "" {
		if u, err := url.Parse(c.Broker.URL); err != nil || u.Host == "" || u.Scheme != "https" {
			errs = append(errs, fmt.Errorf("broker.url %q must be an https:// URL", c.Broker.URL))
		}
	}
	if c.Models.ReflectFamily != "" && c.Models.SemanticJudgeFamily != "" &&
		strings.EqualFold(c.Models.ReflectFamily, c.Models.SemanticJudgeFamily) {
		errs = append(errs, errors.New("models.semanticJudgeFamily must differ from models.reflectFamily (Q27)"))
	}
	if c.PollIntervalSeconds < 1 || c.PollIntervalSeconds > 3600 {
		errs = append(errs, errors.New("pollIntervalSeconds must be 1..3600"))
	}
	return errors.Join(errs...)
}

// ResolveDSN reads the role's PostgreSQL DSN from its configured file or env var (never argv).
func (c *Config) ResolveDSN(getenv func(string) string) (string, error) {
	if c.Database.URLFile != "" {
		b, err := os.ReadFile(c.Database.URLFile)
		if err != nil {
			return "", fmt.Errorf("read database url file: %w", err)
		}
		if dsn := strings.TrimSpace(string(b)); dsn != "" {
			return dsn, nil
		}
		return "", errors.New("database url file is empty")
	}
	if getenv == nil {
		getenv = os.Getenv
	}
	dsn := strings.TrimSpace(getenv(c.Database.URLEnv))
	if dsn == "" {
		return "", fmt.Errorf("environment variable %s is empty", c.Database.URLEnv)
	}
	return dsn, nil
}
