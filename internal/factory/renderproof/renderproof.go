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
	"strconv"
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

// Report is proof.json. All six keys are there, once, in this case and not null.
//
// In an object's kind, namespace and name, "%2F" stands for "/", "%25" for "%" and "%5C" for "\",
// so that a name has at most four slashes. file/File/-/<path> is a file compared whole rather than
// as objects (not YAML, a document with no kind, a symbolic link), its path escaped the same way.
//
// Unseen is what the render does not show: a source whose version moved, a HelmRelease that changes
// and was not rendered on both sides, and, as file/File/-/<path>, a changed file that neither render
// holds. Past 200 entries the last one reads "and N more" and names no object. A chart whose version
// moves in Changes and is not in Unseen was rendered on both sides.
type Report struct {
	Version   int      `json:"version"`
	Head      string   `json:"head"`
	Base      string   `json:"base"`
	Truncated bool     `json:"truncated"`
	Changes   []Change `json:"changes"`
	Unseen    []string `json:"unseen"`
}

var shaRE = regexp.MustCompile(`^[0-9a-f]{40}$`)

// Why a report is not read. Each message is fixed: the report's own text reaches no error.
var (
	errJSON    = errors.New("renderproof: not valid JSON")
	errObject  = errors.New("renderproof: not an object")
	errTwice   = errors.New("renderproof: a key is there twice")
	errUnknown = errors.New("renderproof: unknown field")
	errNull    = errors.New("renderproof: a value is null")
	errType    = errors.New("renderproof: a value is of the wrong type")
	errMissing = errors.New("renderproof: a key is missing")
)

// Parse reads a report made for head. Anything it does not know, that is missing or repeated, or
// that is out of bounds, truncated or about another commit, is an error: an unread proof is no
// proof. No error holds text of the report, so a caller may log it.
func Parse(raw []byte, head string) (Report, error) {
	if len(raw) > MaxBytes {
		return Report{}, fmt.Errorf("renderproof: %d bytes, at most %d", len(raw), MaxBytes)
	}
	if !utf8.Valid(raw) {
		return Report{}, errors.New("renderproof: not valid UTF-8")
	}
	r, err := decode(raw)
	if err != nil {
		return Report{}, err
	}
	if undecodable(r) {
		return Report{}, errors.New("renderproof: undecodable text")
	}
	switch {
	case r.Version != 1:
		return Report{}, fmt.Errorf("renderproof: version %d is not 1", r.Version)
	case !shaRE.MatchString(r.Head) || !shaRE.MatchString(r.Base):
		return Report{}, errors.New("renderproof: head and base are 40 hex digits")
	case r.Head != head:
		return Report{}, errors.New("renderproof: the report is about another commit")
	case r.Base == r.Head:
		return Report{}, errors.New("renderproof: base and head are the same commit")
	case r.Truncated:
		return Report{}, errors.New("renderproof: the report is truncated")
	case len(r.Changes) > MaxChanges || len(r.Unseen) > maxUnseen:
		return Report{}, errors.New("renderproof: too many entries")
	}
	for i, c := range r.Changes {
		slashes := strings.Count(c.Object, "/")
		switch {
		case !text(c.Object) || !text(c.Field) || !text(c.From) || !text(c.To):
			return Report{}, fmt.Errorf("renderproof: changes[%d] is over %d bytes", i, maxText)
		case slashes < 3 || slashes > 4:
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

// undecodable reports whether a string of r holds U+FFFD. encoding/json writes it for an escaped
// lone surrogate, which would make two different names equal. A key that holds it is unknown.
func undecodable(r Report) bool {
	all := append([]string{r.Head, r.Base}, r.Unseen...)
	for _, c := range r.Changes {
		all = append(all, c.Object, c.Op, c.Field, c.From, c.To)
	}
	return slices.ContainsFunc(all, func(s string) bool { return strings.ContainsRune(s, utf8.RuneError) })
}

// decode reads the one JSON object of a report token by token: encoding/json alone keeps the last
// of a repeated key, matches a key in any case and leaves an absent one at its zero.
func decode(raw []byte) (Report, error) {
	var r Report
	dec := json.NewDecoder(bytes.NewReader(raw))
	into := map[string]any{
		"version": &r.Version, "head": &r.Head, "base": &r.Base,
		"truncated": &r.Truncated, "changes": &r.Changes, "unseen": &r.Unseen,
	}
	keys, err := object(dec, func(key string, v json.RawMessage) (err error) {
		dst, ok := into[key]
		switch {
		case !ok:
			return errUnknown
		case string(v) == "null":
			return errNull
		case key == "changes":
			r.Changes, err = changes(v)
			return err
		case json.Unmarshal(v, dst) != nil:
			return errType
		}
		return nil
	})
	if err != nil {
		return Report{}, err
	}
	if keys != len(into) {
		return Report{}, errMissing
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Report{}, errors.New("renderproof: more than one JSON value")
	}
	return r, nil
}

// changes reads the list of changes, each as strictly as the report; a key a change does not need
// may be absent.
func changes(raw json.RawMessage) ([]Change, error) {
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) != nil {
		return nil, errType
	}
	out := make([]Change, len(list))
	for i, entry := range list {
		c := &out[i]
		into := map[string]*string{"object": &c.Object, "op": &c.Op, "field": &c.Field, "from": &c.From, "to": &c.To}
		_, err := object(json.NewDecoder(bytes.NewReader(entry)), func(key string, v json.RawMessage) error {
			dst, ok := into[key]
			switch {
			case !ok:
				return errUnknown
			case v[0] != '"' || json.Unmarshal(v, dst) != nil:
				return errType
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// object reads one JSON object from dec, hands each member to member and returns how many there
// are. A key that is there twice is an error.
func object(dec *json.Decoder, member func(key string, v json.RawMessage) error) (int, error) {
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return 0, errObject
	}
	seen := map[string]bool{}
	for dec.More() {
		t, err := dec.Token()
		key, ok := t.(string)
		if err != nil || !ok {
			return 0, errJSON
		}
		if seen[key] {
			return 0, errTwice
		}
		seen[key] = true
		var v json.RawMessage
		if dec.Decode(&v) != nil {
			return 0, errJSON
		}
		if err := member(key, v); err != nil {
			return 0, err
		}
	}
	if _, err := dec.Token(); err != nil {
		return 0, errJSON
	}
	return len(seen), nil
}

func text(s string) bool { return len(s) <= maxText }

// Verdict is Judge's answer: Reason is "" when the report holds. Objects is how many objects the
// report touches, Refused the ones that refuse, each once, as Inert text; Allow is what they were
// held to.
type Verdict struct {
	Allow   string
	Reason  string
	Objects int
	Refused []string
	// unnamed counts the unseen sources the report only counted, -1 when its count cannot be read.
	unnamed int
}

// Judge holds r to allow (config.ProofAllowNone or ProofAllowVersions). Any other word refuses,
// whatever r holds. An unseen source refuses before any field does: what is behind it is unknown.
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
	if !known(allow) {
		v.Reason = ReasonFields
		return v
	}
	if len(r.Unseen) > 0 || allow == config.ProofAllowVersions && len(r.Changes) == 0 {
		v.Reason = ReasonUnseen
		sources, unnamed := countUnnamed(r.Unseen)
		v.unnamed = unnamed
		for _, s := range sources {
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

// moreRE is the entry the script ends unseen with when it names no more sources. An object holds
// slashes, so none reads like it.
var moreRE = regexp.MustCompile(`^and ([^/]*) more$`)

// maxUnnamed is the largest count read from that entry.
const maxUnnamed = 1_000_000

// countUnnamed splits unseen into the sources it names and the number it only counts: -1 when that
// entry's figure is not one from 1 to maxUnnamed. An entry alone is kept as a name.
func countUnnamed(unseen []string) ([]string, int) {
	if len(unseen) < 2 {
		return unseen, 0
	}
	m := moreRE.FindStringSubmatch(unseen[len(unseen)-1])
	if m == nil {
		return unseen, 0
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n < 1 || n > maxUnnamed {
		n = -1
	}
	return unseen[:len(unseen)-1], n
}

func known(allow string) bool {
	return allow == config.ProofAllowNone || allow == config.ProofAllowVersions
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

// The labels whose value names a version. A pod template's bare chart and version are not among its
// own: a Service or a mesh subset may select pods by them.
var (
	versionLabels    = []string{"app.kubernetes.io/version", "helm.sh/chart", "chart", "version"}
	podVersionLabels = versionLabels[:2]
)

// labelRE is a label under metadata.labels of the object or of a pod template, as the report
// writes it: the key in brackets, since a key holds dots. A selector's labels never match.
var labelRE = regexp.MustCompile(`^(|spec\.template\.|spec\.jobTemplate\.|spec\.jobTemplate\.spec\.template\.)metadata\.labels\[([^\]]+)\]$`)

// versionOnly reports whether c moves a version and nothing else. Which way it moves, and how far,
// is not asked: the diff shape says that.
func versionOnly(c Change) bool {
	if c.Op != OpChanged || c.From == "" || c.To == "" || c.From == c.To {
		return false
	}
	if m := labelRE.FindStringSubmatch(c.Field); m != nil {
		if m[1] != "" {
			return slices.Contains(podVersionLabels, m[2])
		}
		return slices.Contains(versionLabels, m[2])
	}
	kind := Kind(c.Object)
	switch {
	case kind == "HelmRelease" && strings.HasPrefix(c.Object, "helm.toolkit.fluxcd.io/") && c.Field == "spec.chart.spec.version",
		kind == "OCIRepository" && strings.HasPrefix(c.Object, "source.toolkit.fluxcd.io/") &&
			(c.Field == "spec.ref.tag" || c.Field == "spec.ref.digest"):
		return true // rendered on both sides, or Unseen would have refused
	case c.Field == "image" || strings.HasSuffix(c.Field, ".image"):
		from, okF := parseImage(c.From)
		to, okT := parseImage(c.To)
		return okF && okT && from.repository == to.repository && (to.digest || !from.digest)
	}
	return false
}

var (
	tagRE    = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,127}$`)
	digestRE = regexp.MustCompile(`^[a-z0-9]+(?:[+._-][a-z0-9]+)*:[0-9a-fA-F]+$`)
)

type image struct {
	repository string
	digest     bool
}

// parseImage reads an image reference; ok is false for one with neither tag nor digest, which names
// no version, and for one whose tag or digest is malformed.
func parseImage(ref string) (image, bool) {
	name, digest, pinned := strings.Cut(ref, "@")
	if pinned && !digestRE.MatchString(digest) {
		return image{}, false
	}
	tagged := false
	if i := strings.LastIndex(name, ":"); i > strings.LastIndex(name, "/") {
		if !tagRE.MatchString(name[i+1:]) {
			return image{}, false
		}
		name, tagged = name[:i], true
	}
	return image{repository: name, digest: pinned}, name != "" && (tagged || pinned)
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

// short is an object as a person reads it, its escapes undone; Inert comes after.
func short(object string) string {
	k, n := objectParts(object)
	return strings.TrimSpace(unescape.Replace(k + " " + n))
}

// unescape reads left to right, once: "%252F" is "%2F".
var unescape = strings.NewReplacer("%2F", "/", "%25", "%", "%5C", `\`)

// maxInert bounds one name on a surface.
const maxInert = 120

// Inert is s as a surface may print it inside backticks: no backtick, control, format or line
// character, at most 120 runes, and "(unprintable)" rather than nothing. "=", "<" and ">" read "_":
// the factory's comments carry their records as <!-- key=value --> lines, and no name may write one.
func Inert(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '`' || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r) {
			return -1
		}
		if r == '=' || r == '<' || r == '>' {
			return '_'
		}
		return r
	}, s)
	if s == "" {
		return "(unprintable)"
	}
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
	case v.Reason != "" && !known(v.Allow):
		return "the policy's proof allows a word Maku does not know"
	case v.Reason == ReasonUnseen && len(v.Refused) == 0:
		return "the rendered manifests show nothing of this update"
	case v.Reason == ReasonUnseen:
		return "the render cannot see behind " + named(v.Refused, v.unnamed)
	case v.Reason == ReasonFields && v.Allow == config.ProofAllowVersions:
		return "the rendered manifests change more than versions: " + named(v.Refused, 0)
	case v.Reason == ReasonFields:
		return "the rendered manifests are not identical: " + named(v.Refused, 0)
	case v.Objects == 0:
		return "rendered manifests: nothing changed"
	case v.Objects == 1:
		return "rendered manifests: 1 object changed, versions only"
	}
	return fmt.Sprintf("rendered manifests: %d objects changed, versions only", v.Objects)
}

// named joins the first names of list and counts the rest: those past maxNamed and the unnamed
// ones. With unnamed -1 it gives no figure rather than one that is too low.
func named(list []string, unnamed int) string {
	cut := max(len(list)-maxNamed, 0)
	out := strings.Join(list[:len(list)-cut], ", ")
	switch {
	case unnamed < 0:
		return out + " and more"
	case cut+unnamed > 0:
		return out + fmt.Sprintf(" and %d more", cut+unnamed)
	}
	return out
}
