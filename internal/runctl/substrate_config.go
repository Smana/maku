// SPDX-License-Identifier: Apache-2.0

package runctl

import (
	"cmp"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/Smana/maku/internal/runwatch"
)

const (
	// DefaultTagTTL is the hard retention ceiling for Substrate VOLUMES snapshot tags (7 days).
	DefaultTagTTL = 7 * 24 * time.Hour
	minTagTTL     = time.Hour
	maxTagTTL     = 720 * time.Hour

	// DefaultCredentialProviderName is the Substrate CredentialProvider name for GitHub tokens.
	DefaultCredentialProviderName = "maku-github" //nolint:gosec // provider identifier, not a credential

	// StorageBackendGCS selects Google Cloud Storage for Substrate snapshots.
	StorageBackendGCS = "gcs"
	// StorageBackendS3 selects Amazon S3 for Substrate snapshots.
	StorageBackendS3 = "s3"
	// StorageBackendRustFS selects RustFS (S3-compatible) for local Substrate snapshots.
	StorageBackendRustFS = "rustfs"

	// UnsafeSubstrateS3SharedSnapshotRole is the warning code emitted when Substrate snapshots
	// use S3 or RustFS (which currently rely on atelet's shared pod role).
	UnsafeSubstrateS3SharedSnapshotRole = "substrate_s3_shared_snapshot_role"
)

var atespaceNameRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// SubstrateConfig configures maku-run-controller when RuntimeMode == RuntimeModeSubstrate.
type SubstrateConfig struct {
	// APIEndpoint is the gRPC target for ate-api-server (e.g. "dns:///api.ate-system.svc:443").
	APIEndpoint string `json:"apiEndpoint,omitempty"`
	// RouterURL is the HTTPS base URL of atenet-router (e.g. "https://atenet-router.ate-system.svc:8444").
	RouterURL string `json:"routerURL,omitempty"`
	// IDPIssuer is the OIDC issuer URL of ate-idp-server (used by preflight to verify JWKS).
	IDPIssuer string `json:"idpIssuer,omitempty"`
	// IDPJWKSURL optionally overrides the JWKS URL derived from IDPIssuer discovery.
	IDPJWKSURL string `json:"idpJWKSURL,omitempty"`
	// CAFile is the PEM root CA bundle verifying ate-api-server, atenet-router, and ate-idp-server.
	CAFile string `json:"caFile,omitempty"`
	// ClientCertFile is the PEM client certificate (or combined cert+key bundle from PodCertificateRequest).
	ClientCertFile string `json:"clientCertFile,omitempty"`
	// ClientKeyFile is the PEM client private key; when empty, ClientCertFile is read as a combined bundle.
	ClientKeyFile string `json:"clientKeyFile,omitempty"`
	// CredProviderEndpoint is the optional host:port (or https:// URL) of maku-factory's :8083
	// CredentialProvider server, verified during preflight when set.
	CredProviderEndpoint string `json:"credProviderEndpoint,omitempty"`
	// CredentialProviderName names the Substrate CredentialProvider for GitHub tokens.
	// Defaults to "maku-github".
	CredentialProviderName string `json:"credentialProviderName,omitempty"`
	// StorageBackend is the Substrate snapshot object-storage backend: "gcs", "s3", or "rustfs".
	StorageBackend string `json:"storageBackend,omitempty"`
	// Atespaces configures the distinct public and internal Substrate Atespaces.
	Atespaces SubstrateAtespaces `json:"atespaces,omitzero"`
	// MaxConcurrentActors caps the number of active (non-terminal, non-suspended) runs per Atespace.
	MaxConcurrentActors int `json:"maxConcurrentActors,omitempty"`
	// TagTTL is the hard lifetime of VOLUMES snapshot tags (duration string, e.g. "168h").
	// Defaults to 168h (7 days), bounded to [1h, 720h].
	TagTTL string `json:"tagTTL,omitempty"`
}

// SubstrateAtespaces holds the per-data-class Atespace configuration.
type SubstrateAtespaces struct {
	Public   SubstrateAtespaceConfig `json:"public,omitzero"`
	Internal SubstrateAtespaceConfig `json:"internal,omitzero"`
}

// SubstrateAtespaceConfig configures one Substrate Atespace and its worker placement.
type SubstrateAtespaceConfig struct {
	// Name is the Substrate Atespace name (defaults to maku-public / maku-internal).
	Name string `json:"name,omitempty"`
	// WorkerSelector selects the Substrate WorkerPool(s) for Actors in this Atespace.
	WorkerSelector map[string]string `json:"workerSelector,omitempty"`
	// RequireMicroVM enforces that Actors in this Atespace land only on microvm-capable workers.
	// Defaults to true on internal and false on public.
	RequireMicroVM *bool `json:"requireMicroVM,omitempty"`
}

// IsRequireMicroVM returns whether microvm isolation is required for this Atespace.
func (a SubstrateAtespaceConfig) IsRequireMicroVM() bool {
	return a.RequireMicroVM != nil && *a.RequireMicroVM
}

func (s *SubstrateConfig) applyDefaults() {
	s.Atespaces.Public.Name = cmp.Or(s.Atespaces.Public.Name, runwatch.DefaultPublicAtespace)
	s.Atespaces.Internal.Name = cmp.Or(s.Atespaces.Internal.Name, runwatch.DefaultInternalAtespace)
	if s.Atespaces.Public.RequireMicroVM == nil {
		f := false
		s.Atespaces.Public.RequireMicroVM = &f
	}
	if s.Atespaces.Internal.RequireMicroVM == nil {
		t := true
		s.Atespaces.Internal.RequireMicroVM = &t
	}
	s.TagTTL = cmp.Or(s.TagTTL, DefaultTagTTL.String())
	s.CredentialProviderName = cmp.Or(s.CredentialProviderName, DefaultCredentialProviderName)
}

// ParsedTagTTL returns the validated TagTTL duration, or DefaultTagTTL if unset/unparseable.
func (s SubstrateConfig) ParsedTagTTL() time.Duration {
	if s.TagTTL == "" {
		return DefaultTagTTL
	}
	d, err := time.ParseDuration(s.TagTTL)
	if err != nil || d <= 0 {
		return DefaultTagTTL
	}
	return d
}

// EffectiveCredentialProviderName returns the configured CredentialProvider name or "maku-github".
func (s SubstrateConfig) EffectiveCredentialProviderName() string {
	return cmp.Or(s.CredentialProviderName, DefaultCredentialProviderName)
}

// S3SharedSnapshotRole reports whether snapshots run on S3 or RustFS (shared atelet role).
func (s SubstrateConfig) S3SharedSnapshotRole() bool {
	return s.StorageBackend == StorageBackendS3 || s.StorageBackend == StorageBackendRustFS
}

// AtespaceFor returns the Substrate Atespace configuration for dataClass ("public" or "internal").
func (s SubstrateConfig) AtespaceFor(dataClass string) (SubstrateAtespaceConfig, bool) {
	switch dataClass {
	case "public":
		return s.Atespaces.Public, true
	case "internal":
		return s.Atespaces.Internal, true
	default:
		return SubstrateAtespaceConfig{}, false
	}
}

// AtespaceClassOf maps an Atespace name back to its closed metric class ("public" or "internal").
func (s SubstrateConfig) AtespaceClassOf(atespace string) string {
	if atespace == s.Atespaces.Internal.Name {
		return "internal"
	}
	return "public"
}

func (c Config) validateSubstrate() []error {
	var errs []error
	s := c.Substrate
	if c.AllowUnsandboxed {
		errs = append(errs, errors.New("allowUnsandboxed is not supported under runtimeMode substrate"))
	}
	if c.Model.Mode != ModelModeGateway {
		errs = append(errs, errors.New("runtimeMode substrate requires model.mode gateway (provider API keys never enter sandboxes)"))
	}
	if strings.TrimSpace(s.APIEndpoint) == "" {
		errs = append(errs, errors.New("substrate.apiEndpoint is required"))
	}
	if u, err := url.Parse(s.RouterURL); err != nil || u.Scheme != "https" || u.Host == "" {
		errs = append(errs, fmt.Errorf("substrate.routerURL %q must be an https URL with host", s.RouterURL))
	}
	if u, err := url.Parse(s.IDPIssuer); err != nil || u.Scheme != "https" || u.Host == "" {
		errs = append(errs, fmt.Errorf("substrate.idpIssuer %q must be an https URL", s.IDPIssuer))
	}
	if s.IDPJWKSURL != "" {
		if u, err := url.Parse(s.IDPJWKSURL); err != nil || u.Scheme != "https" || u.Host == "" {
			errs = append(errs, fmt.Errorf("substrate.idpJWKSURL %q must be an https URL", s.IDPJWKSURL))
		}
	}
	if s.CAFile == "" {
		errs = append(errs, errors.New("substrate.caFile is required"))
	}
	if s.ClientCertFile == "" {
		errs = append(errs, errors.New("substrate.clientCertFile is required"))
	}
	if !atespaceNameRE.MatchString(s.Atespaces.Public.Name) {
		errs = append(errs, fmt.Errorf("substrate.atespaces.public.name %q is not a DNS label", s.Atespaces.Public.Name))
	}
	if !atespaceNameRE.MatchString(s.Atespaces.Internal.Name) {
		errs = append(errs, fmt.Errorf("substrate.atespaces.internal.name %q is not a DNS label", s.Atespaces.Internal.Name))
	}
	if s.Atespaces.Public.Name != "" && s.Atespaces.Public.Name == s.Atespaces.Internal.Name {
		errs = append(errs, fmt.Errorf("substrate.atespaces: public and internal must differ (%q)", s.Atespaces.Public.Name))
	}
	if len(s.Atespaces.Public.WorkerSelector) == 0 {
		errs = append(errs, errors.New("substrate.atespaces.public.workerSelector is required"))
	}
	if len(s.Atespaces.Internal.WorkerSelector) == 0 {
		errs = append(errs, errors.New("substrate.atespaces.internal.workerSelector is required"))
	}
	if s.MaxConcurrentActors < 1 {
		errs = append(errs, fmt.Errorf("substrate.maxConcurrentActors %d must be >= 1", s.MaxConcurrentActors))
	}
	switch s.StorageBackend {
	case StorageBackendGCS, StorageBackendS3, StorageBackendRustFS:
	default:
		errs = append(errs, fmt.Errorf("substrate.storageBackend %q must be %q, %q or %q", s.StorageBackend, StorageBackendGCS, StorageBackendS3, StorageBackendRustFS))
	}
	d, err := time.ParseDuration(s.TagTTL)
	if err != nil {
		errs = append(errs, fmt.Errorf("substrate.tagTTL %q is not a valid duration: %w", s.TagTTL, err))
	} else if d < minTagTTL || d > maxTagTTL {
		errs = append(errs, fmt.Errorf("substrate.tagTTL %s must be between %s and %s", d, minTagTTL, maxTagTTL))
	}
	return errs
}

func (c Config) substrateRoomToolsURL() []error {
	if c.RoomToolsURL == "" {
		return nil
	}
	u, err := url.Parse(c.RoomToolsURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || (u.Port() != "" && !validPort(u.Port())) || u.User != nil || u.Path == "" || u.Path == "/" ||
		!brokerHostRE.MatchString(u.Hostname()) {
		return []error{fmt.Errorf("roomToolsURL %q must be an http(s) URL with a path on an in-cluster Service FQDN", c.RoomToolsURL)}
	}
	return nil
}

func (c Config) substrateWarnings() []string {
	var out []string
	if c.Substrate.Atespaces.Internal.RequireMicroVM != nil && !*c.Substrate.Atespaces.Internal.RequireMicroVM {
		out = append(out, "substrate.atespaces.internal.requireMicroVM is false: internal runs are not pinned to hardware microVM isolation")
	}
	if c.Substrate.S3SharedSnapshotRole() {
		out = append(out, fmt.Sprintf("%s: substrate.storageBackend %q uses atelet's shared pod role for snapshot uploads", UnsafeSubstrateS3SharedSnapshotRole, c.Substrate.StorageBackend))
	}
	return out
}
