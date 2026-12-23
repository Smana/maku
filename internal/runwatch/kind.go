// SPDX-License-Identifier: Apache-2.0

package runwatch

import (
	"errors"
	"fmt"
	"regexp"

	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/Smana/maku/api/v1alpha1"
)

// How a run's JWT subject names it. An empty mode is serviceaccount, so existing configs need no edit.
const (
	// SubjectModeServiceAccount is the Kubernetes ServiceAccount subject
	// (system:serviceaccount:<namespace>:<namePrefix><runID>).
	SubjectModeServiceAccount = "serviceaccount"
	// SubjectModeSubstrate is the Agent Substrate ActorJwt subject
	// (actor/<atespace>/<namePrefix><runID>).
	SubjectModeSubstrate = "substrate"

	// DefaultPublicAtespace is the Substrate Atespace for public-class runs.
	DefaultPublicAtespace = "maku-public"
	// DefaultInternalAtespace is the Substrate Atespace for internal-class runs.
	DefaultInternalAtespace = "maku-internal"
)

// Atespaces names the Substrate Atespaces for public and internal runs. The two must remain
// distinct so public and internal workloads never share an identity boundary.
type Atespaces struct {
	Public   string `json:"public,omitempty"`
	Internal string `json:"internal,omitempty"`
}

// Kind is where AgentRuns live and how they are named: the run-controller's CRD (maku.ogenki.io,
// v4 D5), in a namespace and under a name prefix each install chooses. It is a value each binary
// builds from its config and hands to every reader of a claim (D9): there is no process-wide kind,
// so two kinds can share a process, as the tests do.
type Kind struct {
	Group       string    `json:"group,omitempty"`
	Namespace   string    `json:"namespace,omitempty"`
	NamePrefix  string    `json:"namePrefix,omitempty"`
	SubjectMode string    `json:"subjectMode,omitempty"`
	Atespaces   Atespaces `json:"atespaces,omitzero"`
}

// DefaultKind is the run-controller's, as the chart renders it: run-<C2 id> in agents (C2).
var DefaultKind = Kind{Group: v1alpha1.GroupVersion.Group, Namespace: "agents", NamePrefix: "run-"}

// removedXRGroup is cloud-native-ref's Crossplane AgentRun, removed in v4 step 8 (D5).
const removedXRGroup = "cloud.ogenki.io"

var (
	nsRE     = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	prefixRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,40}-$`) // + 8 id characters stays a DNS label
)

// EffectiveSubjectMode returns k's subject mode, defaulting empty to SubjectModeServiceAccount.
func (k Kind) EffectiveSubjectMode() string {
	if k.SubjectMode == "" {
		return SubjectModeServiceAccount
	}
	return k.SubjectMode
}

// AtespaceFor maps a run's data class ("public" or "internal") to its Substrate Atespace name,
// using DefaultPublicAtespace / DefaultInternalAtespace when unset.
func (k Kind) AtespaceFor(dataClass string) (string, bool) {
	switch dataClass {
	case "public":
		if k.Atespaces.Public != "" {
			return k.Atespaces.Public, true
		}
		return DefaultPublicAtespace, true
	case "internal":
		if k.Atespaces.Internal != "" {
			return k.Atespaces.Internal, true
		}
		return DefaultInternalAtespace, true
	default:
		return "", false
	}
}

// WithDefaults fills each empty field from DefaultKind.
func (k Kind) WithDefaults() Kind {
	if k.Group == "" {
		k.Group = DefaultKind.Group
	}
	if k.Namespace == "" {
		k.Namespace = DefaultKind.Namespace
	}
	if k.NamePrefix == "" {
		k.NamePrefix = DefaultKind.NamePrefix
	}
	if k.SubjectMode == SubjectModeSubstrate {
		if k.Atespaces.Public == "" {
			k.Atespaces.Public = DefaultPublicAtespace
		}
		if k.Atespaces.Internal == "" {
			k.Atespaces.Internal = DefaultInternalAtespace
		}
	}
	return k
}

// Validate reports every malformed field at once.
func (k Kind) Validate() error {
	var errs []error
	switch k.Group {
	case DefaultKind.Group:
	case removedXRGroup:
		errs = append(errs, fmt.Errorf("group %s, cloud-native-ref's Crossplane AgentRun, was removed in v4 step 8 (D5): "+
			"runs are the run-controller's, group %s (https://maku.build/docs/operate/upgrading/#the-xr-run-kind-and-octo-sts)", removedXRGroup, DefaultKind.Group))
	default:
		errs = append(errs, fmt.Errorf("group %q: runs are the run-controller's AgentRuns, group %s (D5)", k.Group, DefaultKind.Group))
	}
	if !nsRE.MatchString(k.Namespace) {
		errs = append(errs, fmt.Errorf("namespace %q is not a DNS label", k.Namespace))
	}
	if err := ValidatePrefix(k.NamePrefix); err != nil {
		errs = append(errs, err)
	}
	switch k.EffectiveSubjectMode() {
	case SubjectModeServiceAccount:
		if k.Atespaces.Public != "" && !nsRE.MatchString(k.Atespaces.Public) {
			errs = append(errs, fmt.Errorf("atespaces.public %q is not a DNS label", k.Atespaces.Public))
		}
		if k.Atespaces.Internal != "" && !nsRE.MatchString(k.Atespaces.Internal) {
			errs = append(errs, fmt.Errorf("atespaces.internal %q is not a DNS label", k.Atespaces.Internal))
		}
		if k.Atespaces.Public != "" && k.Atespaces.Public == k.Atespaces.Internal {
			errs = append(errs, fmt.Errorf("atespaces: public and internal must differ (%q)", k.Atespaces.Public))
		}
	case SubjectModeSubstrate:
		if !nsRE.MatchString(k.Atespaces.Public) {
			errs = append(errs, fmt.Errorf("atespaces.public %q is not a DNS label", k.Atespaces.Public))
		}
		if !nsRE.MatchString(k.Atespaces.Internal) {
			errs = append(errs, fmt.Errorf("atespaces.internal %q is not a DNS label", k.Atespaces.Internal))
		}
		if k.Atespaces.Public != "" && k.Atespaces.Public == k.Atespaces.Internal {
			errs = append(errs, fmt.Errorf("atespaces: public and internal must differ (%q)", k.Atespaces.Public))
		}
	default:
		errs = append(errs, fmt.Errorf("subjectMode %q is not %q or %q", k.SubjectMode, SubjectModeServiceAccount, SubjectModeSubstrate))
	}
	return errors.Join(errs...)
}

// ValidatePrefix refuses a run-name prefix that, with 8 id characters, is not a DNS label.
func ValidatePrefix(p string) error {
	if !prefixRE.MatchString(p) {
		return fmt.Errorf("namePrefix %q must match %s", p, prefixRE)
	}
	return nil
}

// GVK is k's AgentRun kind (C3).
func (k Kind) GVK() schema.GroupVersionKind {
	return schema.GroupVersionKind{Group: k.Group, Version: "v1alpha1", Kind: "AgentRun"}
}

// ClaimName is the name of run id's claim under k: <prefix><C2 id>.
func (k Kind) ClaimName(id string) string { return k.NamePrefix + id }

// RunSubject matches a run's JWT subject under k, capturing the run id: a ServiceAccount subject
// in serviceaccount mode, or a Substrate ActorJwt subject (actor/<atespace>/<namePrefix><runID>)
// in substrate mode. It compiles on each call, so a caller that matches many subjects keeps the
// result.
func (k Kind) RunSubject() *regexp.Regexp {
	if k.EffectiveSubjectMode() == SubjectModeSubstrate {
		pub, _ := k.AtespaceFor("public")
		priv, _ := k.AtespaceFor("internal")
		return regexp.MustCompile("^actor/(?:" + regexp.QuoteMeta(pub) + "|" + regexp.QuoteMeta(priv) + ")/" +
			regexp.QuoteMeta(k.NamePrefix) + "([a-z2-7]{8})$")
	}
	return regexp.MustCompile("^system:serviceaccount:" + regexp.QuoteMeta(k.Namespace) + ":" +
		regexp.QuoteMeta(k.NamePrefix) + "([a-z2-7]{8})$")
}
