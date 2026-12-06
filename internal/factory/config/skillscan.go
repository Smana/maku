// SPDX-License-Identifier: Apache-2.0

package config

import (
	"regexp"
	"time"
)

// The skill scan's isolation modes (plan 4, R15): how the scan Job's network is denied.
const (
	// SkillScanIsolationCilium denies it with a CiliumNetworkPolicy; the default.
	SkillScanIsolationCilium = "cilium"
	// SkillScanIsolationNetworkPolicy denies it with a Kubernetes NetworkPolicy that selects the scan
	// label and has no rules; enforcement depends on the cluster's CNI.
	SkillScanIsolationNetworkPolicy = "networkpolicy"
)

// The skill scan's defaults and bounds.
const (
	defaultSkillScanConcurrent  = 2
	maxSkillScanConcurrent      = 4
	defaultSkillScanTimeout     = 180 * time.Second
	minSkillScanTimeout         = 30 * time.Second
	maxSkillScanTimeout         = 10 * time.Minute
	defaultSkillScanInputBytes  = int64(4 << 20)
	maxSkillScanInputBytes      = int64(8 << 20)
	defaultSkillScanServiceAcct = "maku-skill-scan"
)

var (
	skillScanImageRE = regexp.MustCompile(`^[^@\s]+@sha256:[0-9a-f]{64}$`)
	dns1123LabelRE   = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)
)

// SkillScan configures the static scan of a skill pull request (plan 4): a one-shot Job running a
// digest-pinned scanner image with no network. There is no model key: the scan is static only, so
// skillScan.model is refused as unknown. Off unless Enabled.
type SkillScan struct {
	// Enabled turns the scan on; the image is then required.
	Enabled bool `json:"enabled,omitempty"`
	// Image is the scanner image, pinned by sha256 digest.
	Image string `json:"image,omitempty"`
	// Namespace is where scan Jobs run; empty means the factory's own (POD_NAMESPACE).
	Namespace string `json:"namespace,omitempty"`
	// ServiceAccount is the Jobs' account; default maku-skill-scan.
	ServiceAccount string `json:"serviceAccount,omitempty"`
	// RuntimeClassName is the Jobs' RuntimeClass, when the cluster offers a sandboxed one.
	RuntimeClassName string `json:"runtimeClassName,omitempty"`
	// MaxConcurrent bounds scans in flight: 1 to 4, default 2.
	MaxConcurrent int `json:"maxConcurrent,omitempty"`
	// Timeout bounds one scan: 30 s to 10 min, default 180 s.
	Timeout Duration `json:"timeout,omitempty"`
	// MaxInputBytes bounds the skill input a scan reads, up to 8 MiB, default 4 MiB.
	MaxInputBytes int64 `json:"maxInputBytes,omitempty"`
	// Isolation is cilium (default) or networkpolicy: which deny policy the runner requires.
	Isolation string `json:"isolation,omitempty"`
}

// Effective returns the scan configuration with its defaults filled in. Namespace stays empty
// when unset: the caller resolves it to the factory's own.
func (s SkillScan) Effective() SkillScan {
	if s.MaxConcurrent == 0 {
		s.MaxConcurrent = defaultSkillScanConcurrent
	}
	if s.Timeout.Duration == 0 {
		s.Timeout = Duration{defaultSkillScanTimeout}
	}
	if s.MaxInputBytes == 0 {
		s.MaxInputBytes = defaultSkillScanInputBytes
	}
	if s.ServiceAccount == "" {
		s.ServiceAccount = defaultSkillScanServiceAcct
	}
	if s.Isolation == "" {
		s.Isolation = SkillScanIsolationCilium
	}
	return s
}

func (c *Config) validateSkillScan(bad func(string, ...any)) {
	s := c.SkillScan
	switch s.Isolation {
	case "", SkillScanIsolationCilium, SkillScanIsolationNetworkPolicy:
	default:
		bad("skillScan.isolation %q: use %s or %s", s.Isolation, SkillScanIsolationCilium, SkillScanIsolationNetworkPolicy)
	}
	if s.Namespace != "" && !dns1123LabelRE.MatchString(s.Namespace) {
		bad("skillScan.namespace %q is not a DNS-1123 label", s.Namespace)
	}
	if s.ServiceAccount != "" && !dns1123LabelRE.MatchString(s.ServiceAccount) {
		bad("skillScan.serviceAccount %q is not a DNS-1123 label", s.ServiceAccount)
	}
	if !s.Enabled {
		return
	}
	if !skillScanImageRE.MatchString(s.Image) {
		bad("skillScan.image %q: pin the scanner by digest, name@sha256:<64 hex>", s.Image)
	}
	if s.MaxConcurrent < 0 || s.MaxConcurrent > maxSkillScanConcurrent {
		bad("skillScan.maxConcurrent %d: use 1 to %d", s.MaxConcurrent, maxSkillScanConcurrent)
	}
	if t := s.Timeout.Duration; t != 0 && (t < minSkillScanTimeout || t > maxSkillScanTimeout) {
		bad("skillScan.timeout %s: use %s to %s", t, minSkillScanTimeout, maxSkillScanTimeout)
	}
	if s.MaxInputBytes < 0 || s.MaxInputBytes > maxSkillScanInputBytes {
		bad("skillScan.maxInputBytes %d: use at most %d", s.MaxInputBytes, maxSkillScanInputBytes)
	}
}
