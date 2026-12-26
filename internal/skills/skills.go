// SPDX-License-Identifier: Apache-2.0

// Package skills is a repository's Agent Skills as task runs are offered them (skills for task
// runs, design 2026-12-04): the marker that opts a skill in, the limits it must meet, and the pin
// one run is given. It is Kubernetes-free: the factory reads skills with it, the broker stores and
// serves pins with it, and a routine's bound skill shares its text check.
package skills

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	yaml "go.yaml.in/yaml/v3"
)

// The layout and the limits (spec D9, D10).
const (
	Dir            = ".agents/skills"
	SkillFile      = "SKILL.md"
	RolesKey       = "maku-roles"
	MaxSkillMD     = 32 << 10
	MaxFiles       = 64
	MaxFileBytes   = 256 << 10
	MaxSkillBytes  = 1 << 20
	MaxOffered     = 20
	MaxDescription = 512
	// MaxStopped bounds a repository's stopped skill names the broker serves the factory (D34): past
	// it the broker answers an error, never a cut list, so the scoper's brief names no skill.
	MaxStopped = 256
)

// The refusal codes a pin entry carries; the Skills tab shows them (spec, Validation).
const (
	RefusedSkillMD     = "skill_md_too_large"
	RefusedFiles       = "too_many_files"
	RefusedFile        = "file_too_large"
	RefusedSize        = "skill_too_large"
	RefusedNotText     = "not_text"
	RefusedInvisible   = "invisible_characters"
	RefusedNotAFile    = "not_a_file"
	RefusedType        = "refused_type"
	RefusedFrontmatter = "bad_frontmatter"
	RefusedRoles       = "bad_roles"
	RefusedOverLimit   = "over_limit"
	RefusedSecret      = "secret_found"
	RefusedStopped     = "stopped"
)

// Refusals is every refusal code, the store's CHECK in the same order.
var Refusals = []string{RefusedSkillMD, RefusedFiles, RefusedFile, RefusedSize, RefusedNotText, RefusedInvisible,
	RefusedNotAFile, RefusedType, RefusedFrontmatter, RefusedRoles, RefusedOverLimit, RefusedSecret, RefusedStopped}

// A pin's outcomes.
const (
	OutcomePinned      = "pinned"
	OutcomeEmpty       = "empty"
	OutcomeUnavailable = "unavailable"
)

// RunRoles are the run roles a skill may name (D5).
var RunRoles = []string{"implementer", "tester", "reviewer"}

// noSkillPersonas run under a skill role and still get none: they decide or act for the gate (D5).
var noSkillPersonas = []string{"triager", "scoper", "judge", "publisher"}

// ForRun reports whether a run of role, under persona, is offered skills at all.
func ForRun(role, persona string) bool {
	return slices.Contains(RunRoles, role) && !slices.Contains(noSkillPersonas, persona)
}

var (
	nameRE   = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	commitRE = regexp.MustCompile(`^[0-9a-f]{40}$`)
	sha256RE = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// ValidName is the Agent Skills name rule: lowercase letters, digits and single hyphens, 1 to 64.
func ValidName(name string) bool { return len(name) <= 64 && nameRE.MatchString(name) }

var refRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,127}$`)

// ValidRef is a branch or tag name a factory may resolve on another repository: 1 to 128 of letters,
// digits, ".", "_", "-" and "/", starting with a letter or digit, with no "..", no empty segment
// and no trailing slash. The one rule the config and the forge share.
func ValidRef(ref string) bool {
	return refRE.MatchString(ref) && !strings.Contains(ref, "..") && !strings.Contains(ref, "//") &&
		!strings.HasSuffix(ref, "/")
}

// ValidCommit is a full lowercase commit id.
func ValidCommit(c string) bool { return commitRE.MatchString(c) }

// CleanPath reports whether p is a file path inside a skill directory a run may be given: relative,
// slash-separated, with no empty, "." or ".." segment, at most 512 bytes, and not SKILL.md itself
// (its text reaches a run through skill_load only).
func CleanPath(p string) bool {
	if p == "" || p == SkillFile || len(p) > 512 || strings.HasPrefix(p, "/") || strings.Contains(p, `\`) {
		return false
	}
	if CheckText([]byte(p)) != "" || strings.ContainsAny(p, "\n\t") {
		return false
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

var refusedExt = []string{".pyc", ".zip", ".tar", ".gz", ".tgz", ".docx", ".pdf", ".so", ".exe"}

// RefusedName reports a file whose name marks a type no skill may carry: bytecode, an archive, a
// document a reviewer cannot read in a diff, a binary.
func RefusedName(path string) bool {
	lower := strings.ToLower(path)
	return slices.ContainsFunc(refusedExt, func(ext string) bool { return strings.HasSuffix(lower, ext) })
}

// CheckText is "" for bytes a run may read as text, else the refusal: not UTF-8, or a control or
// invisible character (Unicode Cf) other than tab, newline and CRLF (bare CR is refused).
func CheckText(b []byte) string {
	if !utf8.Valid(b) {
		return RefusedNotText
	}
	for _, c := range strings.ReplaceAll(string(b), "\r\n", "\n") {
		if hiddenRune(c) {
			return RefusedInvisible
		}
	}
	return ""
}

// hiddenRune reports a character a reader cannot see or that reorders or hides text: control (other
// than tab and newline), format (Cf), variation selectors other than U+FE0F, line and paragraph
// separators, private use, Hangul fillers and the braille blank.
func hiddenRune(c rune) bool {
	switch {
	case c == '\n' || c == '\t':
		return false
	case unicode.IsControl(c) || unicode.Is(unicode.Cf, c) || unicode.Is(unicode.Co, c):
		return true
	case c >= 0xFE00 && c <= 0xFE0E, c >= 0xE0100 && c <= 0xE01EF:
		return true
	}
	switch c {
	case 0x2028, 0x2029, 0x115F, 0x1160, 0x3164, 0xFFA0, 0x2800:
		return true
	}
	return false
}

// SHA256Hex is b's SHA-256 in lowercase hex.
func SHA256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Frontmatter is what a run's offer reads of SKILL.md: Roles is empty for a skill not marked for
// runs; Source holds the github-* metadata keys `gh skill` writes on import, when present.
type Frontmatter struct {
	Name, Description string
	Roles             []string
	Source            map[string]string
}

var (
	// ErrFrontmatter marks a SKILL.md whose frontmatter is absent, does not decode, or breaks the
	// name or description rule.
	ErrFrontmatter = errors.New("skills: bad frontmatter")
	// ErrRoles marks a maku-roles value naming a role outside RunRoles.
	ErrRoles = errors.New("skills: bad roles")
)

// Parse reads SKILL.md's frontmatter. Keys it does not use (license, allowed-tools, compatibility)
// are allowed and ignored; metadata must map strings to strings, as the standard says. Standard
// CRLF line endings are accepted while bare CR is refused. Errors never quote the text.
func Parse(text string) (Frontmatter, error) {
	norm := strings.ReplaceAll(text, "\r\n", "\n")
	rest, ok := strings.CutPrefix(norm, "---\n")
	if !ok {
		return Frontmatter{}, fmt.Errorf("%w: no opening ---", ErrFrontmatter)
	}
	head, _, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		if head, ok = strings.CutSuffix(rest, "\n---"); !ok {
			return Frontmatter{}, fmt.Errorf("%w: no closing ---", ErrFrontmatter)
		}
	}
	if strings.ContainsRune(head, '\r') {
		return Frontmatter{}, fmt.Errorf("%w: unreadable or invisible characters", ErrFrontmatter)
	}
	var raw struct {
		Name        string            `yaml:"name"`
		Description string            `yaml:"description"`
		Metadata    map[string]string `yaml:"metadata"`
	}
	if err := yaml.Unmarshal([]byte(head), &raw); err != nil {
		return Frontmatter{}, fmt.Errorf("%w: the YAML does not decode", ErrFrontmatter)
	}
	if CheckText([]byte(raw.Name+"\n"+raw.Description+"\n"+raw.Metadata[RolesKey])) != "" {
		return Frontmatter{}, fmt.Errorf("%w: unreadable or invisible characters", ErrFrontmatter)
	}
	desc := strings.Join(strings.Fields(raw.Description), " ")
	switch {
	case !ValidName(raw.Name):
		return Frontmatter{}, fmt.Errorf("%w: name", ErrFrontmatter)
	case desc == "" || len(desc) > MaxDescription:
		return Frontmatter{}, fmt.Errorf("%w: description is 1 to %d bytes", ErrFrontmatter, MaxDescription)
	}
	var roles []string
	for _, r := range strings.FieldsFunc(raw.Metadata[RolesKey],
		func(c rune) bool { return c == ',' || unicode.IsSpace(c) }) {
		if !slices.Contains(RunRoles, r) {
			return Frontmatter{Name: raw.Name, Description: desc}, fmt.Errorf("%w: a role is none of %s", ErrRoles, strings.Join(RunRoles, ", "))
		}
		if !slices.Contains(roles, r) {
			roles = append(roles, r)
		}
	}
	var source map[string]string
	for k, v := range raw.Metadata {
		if strings.HasPrefix(k, "github-") && len(k) <= 64 && len(v) <= 256 && CheckText([]byte(k+v)) == "" {
			if source == nil {
				source = map[string]string{}
			}
			source[k] = v
		}
	}
	return Frontmatter{Name: raw.Name, Description: desc, Roles: roles, Source: source}, nil
}

// Marked reports whether text's YAML frontmatter block names the marker key. A skill meant for
// runs whose frontmatter does not parse is then shown refused rather than ignored, while an
// unmarked skill mentioning maku-roles: in its Markdown body is left alone.
func Marked(text string) bool {
	norm := strings.ReplaceAll(text, "\r\n", "\n")
	rest, ok := strings.CutPrefix(norm, "---\n")
	if !ok || rest == "---" || strings.HasPrefix(rest, "---\n") {
		return false
	}
	if head, _, closed := strings.Cut(rest, "\n---\n"); closed {
		return strings.Contains(head, RolesKey+":")
	}
	if head, closed := strings.CutSuffix(rest, "\n---"); closed {
		return strings.Contains(head, RolesKey+":")
	}
	return strings.Contains(rest, RolesKey+":")
}

// File is one file of an offered skill other than SKILL.md, as the bootstrap checks it.
type File struct {
	Path       string `json:"path"`
	Size       int64  `json:"size"`
	SHA256     string `json:"sha256"`
	Executable bool   `json:"executable,omitempty"`
}

// Entry is one skill in a run's pin: offered, with its SKILL.md text and its files, or refused with
// a code. Text never enters an event.
type Entry struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Offered     bool   `json:"offered"`
	Refusal     string `json:"refusal,omitempty"`
	SHA256      string `json:"sha256,omitempty"`
	Text        string `json:"text,omitempty"`
	Files       []File `json:"files,omitempty"`
}

// Pin is the skills one run is offered, read from one commit (D23: kept for the run's life).
type Pin struct {
	Commit  string  `json:"commit,omitempty"`
	Outcome string  `json:"outcome"`
	Entries []Entry `json:"entries,omitempty"`
}

// Offered is the pin's offered entries, in their order.
func (p Pin) Offered() []Entry {
	var out []Entry
	for _, e := range p.Entries {
		if e.Offered {
			out = append(out, e)
		}
	}
	return out
}

// maxEntries bounds a pin's entries, offered and refused: a directory of thousands of skills is
// refused whole rather than stored.
const maxEntries = 256

// Validate holds a pin to the shape the broker stores: the outcome agrees with the entries, every
// name is valid and unique, at most MaxOffered are offered, every offered text and file is within
// the limits and matches its hash, and every refused entry carries a known code and no content.
func (p Pin) Validate() error {
	offered := len(p.Offered())
	switch p.Outcome {
	case OutcomePinned:
		if !ValidCommit(p.Commit) || offered == 0 {
			return errors.New("skills: a pinned pin has a commit and an offered skill")
		}
	case OutcomeEmpty:
		if (p.Commit != "" && !ValidCommit(p.Commit)) || offered > 0 {
			return errors.New("skills: an empty pin offers nothing")
		}
	case OutcomeUnavailable:
		if p.Commit != "" || len(p.Entries) > 0 {
			return errors.New("skills: an unavailable pin is bare")
		}
	default:
		return errors.New("skills: unknown outcome")
	}
	if len(p.Entries) > maxEntries || offered > MaxOffered {
		return errors.New("skills: too many entries")
	}
	seen := map[string]bool{}
	for _, e := range p.Entries {
		if !ValidName(e.Name) || seen[e.Name] || len(e.Description) > MaxDescription || CheckText([]byte(e.Description)) != "" {
			return errors.New("skills: an entry's name or description")
		}
		seen[e.Name] = true
		if !e.Offered {
			if !slices.Contains(Refusals, e.Refusal) || e.Text != "" || e.SHA256 != "" || len(e.Files) > 0 {
				return errors.New("skills: a refused entry has a known code and no content")
			}
			continue
		}
		if e.Refusal != "" || len(e.Text) > MaxSkillMD || CheckText([]byte(e.Text)) != "" || SHA256Hex([]byte(e.Text)) != e.SHA256 {
			return errors.New("skills: an offered entry's text")
		}
		if len(e.Files) > MaxFiles-1 {
			return errors.New("skills: an offered entry's files")
		}
		total := int64(len(e.Text))
		for _, f := range e.Files {
			if !CleanPath(f.Path) || RefusedName(f.Path) || f.Size < 0 || f.Size > MaxFileBytes || !sha256RE.MatchString(f.SHA256) {
				return errors.New("skills: an offered entry's file")
			}
			total += f.Size
		}
		if total > MaxSkillBytes {
			return errors.New("skills: an offered entry's size")
		}
	}
	return nil
}
