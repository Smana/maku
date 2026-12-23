// SPDX-License-Identifier: Apache-2.0

// Package renderproof reads the report of a rendered proof (proof.json, version 1) and judges it:
// what a change does to the rendered manifests, and whether that is more than a class allows.
// Pure and Kubernetes-free. The report's text comes from charts somebody else wrote: it is
// untrusted, so Parse bounds it and Inert is the only form a surface may print.
package renderproof

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Smana/maku/internal/factory/config"
)

// The report's bounds: past one of them it is refused, never read in part.
const (
	MaxBytes   = 1 << 20
	MaxChanges = 2000
	maxUnseen  = 200
	maxText    = 1024
)

// The operations a change reports.
const (
	OpAdded   = "added"
	OpRemoved = "removed"
	OpChanged = "changed"
)

// The reasons a proof refuses with; "" is a proof that holds.
const (
	ReasonFields = "proof_fields"
	ReasonUnseen = "proof_unseen"
)

// Change is one object added or removed, or one field of an object that differs. Object is
// <apiVersion>/<Kind>/<namespace or ->/<name>. From and To are set only for the fields Judge can
// allow, which of a Secret are its version labels: no other value is ever in the report.
type Change struct {
	Object string `json:"object"`
	Op     string `json:"op"`
	Field  string `json:"field,omitempty"`
	From   string `json:"from,omitempty"`
	To     string `json:"to,omitempty"`
}

// Report is proof.json. Unseen are the sources whose version moved and whose content the render
// does not show; a chart whose version moves in Changes and is not there was rendered on both sides.
type Report struct {
	Version   int      `json:"version"`
	Head      string   `json:"head"`
	Base      string   `json:"base"`
	Truncated bool     `json:"truncated"`
	Changes   []Change `json:"changes"`
	Unseen    []string `json:"unseen"`
}

var shaRE = regexp.MustCompile(`^[0-9a-f]{40}$`)

// Parse reads a report made for head. Anything it does not know, or that is out of bounds,
// truncated or about another commit, is an error: an unread proof is no proof.
func Parse(raw []byte, head string) (Report, error) {
	var r Report
	if len(raw) > MaxBytes {
		return Report{}, fmt.Errorf("renderproof: %d bytes, at most %d", len(raw), MaxBytes)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&r); err != nil {
		return Report{}, fmt.Errorf("renderproof: decode: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Report{}, errors.New("renderproof: more than one JSON value")
	}
	switch {
	case r.Version != 1:
		return Report{}, fmt.Errorf("renderproof: version %d is not 1", r.Version)
	case !shaRE.MatchString(r.Head) || !shaRE.MatchString(r.Base):
		return Report{}, errors.New("renderproof: head and base are 40 hex digits")
	case r.Head != head:
		return Report{}, errors.New("renderproof: the report is about another commit")
	case r.Truncated:
		return Report{}, errors.New("renderproof: the report is truncated")
	case len(r.Changes) > MaxChanges || len(r.Unseen) > maxUnseen:
		return Report{}, errors.New("renderproof: too many entries")
	}
	for i, c := range r.Changes {
		switch {
		case !text(c.Object) || !text(c.Field) || !text(c.From) || !text(c.To):
			return Report{}, fmt.Errorf("renderproof: changes[%d] is over %d bytes or not UTF-8", i, maxText)
		case strings.Count(c.Object, "/") < 3:
			return Report{}, fmt.Errorf("renderproof: changes[%d] names no object", i)
		case c.Op == OpChanged && c.Field == "", c.Op != OpChanged && c.Op != OpAdded && c.Op != OpRemoved:
			return Report{}, fmt.Errorf("renderproof: changes[%d] is no change", i)
		}
	}
	for _, s := range r.Unseen {
		if s == "" || !text(s) {
			return Report{}, errors.New("renderproof: a source is empty or out of bounds")
		}
	}
	return r, nil
}

func text(s string) bool { return len(s) <= maxText && utf8.ValidString(s) }

// Verdict is Judge's answer: Reason is "" when the report holds. Objects is how many objects the
// report touches, Refused the ones that refuse, each once, as Inert text; Allow is what they were
// held to.
type Verdict struct {
	Allow   string
	Reason  string
	Objects int
	Refused []string
}

// Judge holds r to allow (config.ProofAllowNone or ProofAllowVersions). An unknown allow lets
// nothing through. An unseen source refuses before any field does: what is behind it is unknown.
// Under versions, a report with no change refuses too: the pull request moved a version, so the
// render did not cover the file that holds it.
func Judge(r Report, allow string) Verdict {
	v := Verdict{Allow: allow}
	var refused []string // the objects that refuse, permissions first
	fields := map[string][]string{}
	objects := map[string]bool{}
	for _, c := range r.Changes {
		objects[c.Object] = true
		if allow == config.ProofAllowVersions && versionOnly(c) {
			continue
		}
		if len(fields[c.Object]) == 0 {
			refused = append(refused, c.Object)
		}
		what := c.Op
		if c.Op == OpChanged {
			what = "`" + Inert(c.Field) + "`"
		}
		fields[c.Object] = append(fields[c.Object], what)
	}
	v.Objects = len(objects)
	if len(r.Unseen) > 0 || allow == config.ProofAllowVersions && len(r.Changes) == 0 {
		v.Reason = ReasonUnseen
		for _, s := range r.Unseen {
			v.Refused = append(v.Refused, "`"+Inert(short(s))+"`")
		}
		return v
	}
	if len(refused) == 0 {
		return v
	}
	v.Reason = ReasonFields
	slices.SortStableFunc(refused, func(a, b string) int { return rank(a) - rank(b) })
	for _, o := range refused {
		what := fields[o][0]
		if n := len(fields[o]) - 1; n > 0 {
			what += fmt.Sprintf(" and %d more", n)
		}
		v.Refused = append(v.Refused, "`"+Inert(short(o))+"` ("+what+")")
	}
	return v
}

// Permission reports whether an object grants permissions: a role or a binding of one.
func Permission(object string) bool {
	return slices.Contains([]string{"Role", "ClusterRole", "RoleBinding", "ClusterRoleBinding"}, Kind(object))
}

// rank puts the permissions first: a sentence names five objects, and a chart moves many.
func rank(object string) int {
	if Permission(object) {
		return 0
	}
	return 1
}

// versionLabels are the labels whose value names a version.
var versionLabels = []string{"app.kubernetes.io/version", "helm.sh/chart", "chart", "version"}

// labelRE is a label under metadata.labels of the object or of a pod template, as the report
// writes it: the key in brackets, since a key holds dots. A selector's labels never match.
var labelRE = regexp.MustCompile(`^(?:|spec\.template\.|spec\.jobTemplate\.|spec\.jobTemplate\.spec\.template\.)metadata\.labels\[([^\]]+)\]$`)

// versionOnly reports whether c moves a version and nothing else.
func versionOnly(c Change) bool {
	if c.Op != OpChanged || c.From == "" || c.To == "" {
		return false
	}
	if m := labelRE.FindStringSubmatch(c.Field); m != nil {
		return slices.Contains(versionLabels, m[1])
	}
	kind := Kind(c.Object)
	switch {
	case kind == "HelmRelease" && c.Field == "spec.chart.spec.version",
		kind == "OCIRepository" && (c.Field == "spec.ref.tag" || c.Field == "spec.ref.digest"):
		return true // rendered on both sides, or Unseen would have refused
	case c.Field == "image" || strings.HasSuffix(c.Field, ".image"):
		from, okF := repository(c.From)
		to, okT := repository(c.To)
		return okF && okT && from == to
	}
	return false
}

// repository is an image reference without its tag and digest; ok is false for a reference with
// neither, which names no version.
func repository(ref string) (string, bool) {
	name, _, digest := strings.Cut(ref, "@")
	tag := false
	if i := strings.LastIndex(name, ":"); i > strings.LastIndex(name, "/") {
		name, tag = name[:i], true
	}
	return name, name != "" && (tag || digest)
}

// objectParts splits <apiVersion>/<Kind>/<namespace>/<name>; an apiVersion holds at most one "/".
func objectParts(s string) (kind, name string) {
	p := strings.Split(s, "/")
	if len(p) < 4 {
		return "", s
	}
	return p[len(p)-3], p[len(p)-1]
}

// Kind is an object's kind, "" for a name it does not know.
func Kind(object string) string { k, _ := objectParts(object); return k }

func short(object string) string {
	k, n := objectParts(object)
	return strings.TrimSpace(k + " " + n)
}

// maxInert bounds one name on a surface.
const maxInert = 120

// Inert is s as a surface may print it inside backticks: no backtick, control, format or line
// character, at most 120 runes.
func Inert(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '`' || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r) {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > maxInert {
		return string(r[:maxInert-1]) + "…"
	}
	return s
}

// maxNamed is how many refused objects Detail names.
const maxNamed = 5

// Detail is v in one readable clause, for a decision's details: what held, or what refused.
func (v Verdict) Detail() string {
	switch {
	case v.Reason == ReasonUnseen && len(v.Refused) == 0:
		return "the rendered manifests show nothing of this update"
	case v.Reason == ReasonUnseen:
		return "the render cannot see behind " + named(v.Refused)
	case v.Reason == ReasonFields && v.Allow == config.ProofAllowVersions:
		return "the rendered manifests change more than versions: " + named(v.Refused)
	case v.Reason == ReasonFields:
		return "the rendered manifests are not identical: " + named(v.Refused)
	case v.Objects == 0:
		return "rendered manifests: nothing changed"
	case v.Objects == 1:
		return "rendered manifests: 1 object changed, versions only"
	}
	return fmt.Sprintf("rendered manifests: %d objects changed, versions only", v.Objects)
}

func named(list []string) string {
	if n := len(list) - maxNamed; n > 0 {
		return strings.Join(list[:maxNamed], ", ") + fmt.Sprintf(" and %d more", n)
	}
	return strings.Join(list, ", ")
}
