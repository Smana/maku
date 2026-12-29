// SPDX-License-Identifier: Apache-2.0

// Package advice turns a task that went badly into one tip for the person who asked for it: when to ask
// what went wrong, and which entry of a built-in catalogue answers it. Pure functions over a room's
// facts: no model, no Kubernetes, no storage.
package advice

import (
	"bytes"
	"embed"
	"fmt"
	"io/fs"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"
)

// Pains: what went wrong, as a person answers it. Stopped is never asked: Maku knows it.
const (
	OffCourse    = "off_course"
	NotDone      = "not_done"
	HardToReview = "hard_to_review"
	Other        = "other"
	Fine         = "fine" // nothing went wrong: the signal was
	Stopped      = "stopped"
)

// Answers are the pains a person may give, in the order the question shows them.
func Answers() []string { return []string{OffCourse, NotDone, HardToReview, Other, Fine} }

const (
	maxLine   = 120
	maxInsert = 60
)

// Entry is one tip of the catalogue. Insert is the words it adds to a request: without them, keeping or
// using the tip would change nothing.
type Entry struct {
	ID     string `yaml:"id"`
	Pain   string `yaml:"pain"`
	When   string `yaml:"when"`
	Line   string `yaml:"line"`
	Insert string `yaml:"insert"`
	Source string `yaml:"source"`
}

//go:embed catalogue/*.yaml
var files embed.FS

var entryID = regexp.MustCompile(`^[a-z][a-z0-9-]{1,38}[a-z0-9]$`)

// repeatedPrefix starts the entries RepeatedEntry makes: no catalogue entry may take one.
const repeatedPrefix = "repeated-"

// RepeatedEntry is the entry under which a person's bell keeps its line about a problem that repeats:
// seen and hidden as a tip is, and never offered as one.
func RepeatedEntry(pain string) string {
	return repeatedPrefix + strings.ReplaceAll(pain, "_", "-")
}

// IsRepeatedEntry reports whether entry names a bell line for a repeated problem rather than a tip.
func IsRepeatedEntry(entry string) bool {
	return strings.HasPrefix(entry, repeatedPrefix)
}

// Catalogue is the built-in entries in file order, without the ids in disabled.
func Catalogue(disabled []string) ([]Entry, error) { return CatalogueFrom(nil, disabled) }

// CatalogueFrom loads the built-in entries, optionally overlays extra *.yaml files (for example
// os.DirFS from a mounted Kubernetes ConfigMap in a future release), rejects duplicate ids, and
// removes the ids in disabled.
func CatalogueFrom(extra fs.FS, disabled []string) ([]Entry, error) {
	all, err := load(files)
	if err != nil {
		return nil, err
	}
	if extra != nil {
		more, err := loadPattern(extra, "*.yaml")
		if err != nil {
			return nil, err
		}
		for _, e := range more {
			if slices.ContainsFunc(all, func(o Entry) bool { return o.ID == e.ID }) {
				return nil, fmt.Errorf("advice: extra: the id %q is taken", e.ID)
			}
			all = append(all, e)
		}
	}
	for _, id := range disabled {
		if !slices.ContainsFunc(all, func(e Entry) bool { return e.ID == id }) {
			return nil, fmt.Errorf("advice: no catalogue entry is called %q", id)
		}
	}
	return slices.DeleteFunc(all, func(e Entry) bool { return slices.Contains(disabled, e.ID) }), nil
}

func load(from fs.FS) ([]Entry, error) { return loadPattern(from, "catalogue/*.yaml") }

func loadPattern(from fs.FS, pattern string) ([]Entry, error) {
	names, err := fs.Glob(from, pattern) // sorted: file order is the order of choice
	if err != nil {
		return nil, fmt.Errorf("advice: %w", err)
	}
	var out []Entry
	for _, name := range names {
		raw, err := fs.ReadFile(from, name)
		if err != nil {
			return nil, fmt.Errorf("advice: %w", err)
		}
		dec := yaml.NewDecoder(bytes.NewReader(raw))
		dec.KnownFields(true)
		var e Entry
		if err := dec.Decode(&e); err != nil {
			return nil, fmt.Errorf("advice: %s: %w", name, err)
		}
		if err := e.validate(); err != nil {
			return nil, fmt.Errorf("advice: %s: %w", name, err)
		}
		if slices.ContainsFunc(out, func(o Entry) bool { return o.ID == e.ID }) {
			return nil, fmt.Errorf("advice: %s: the id %q is taken", name, e.ID)
		}
		out = append(out, e)
	}
	return out, nil
}

func (e Entry) validate() error {
	u, err := url.Parse(e.Source)
	switch {
	case !entryID.MatchString(e.ID):
		return fmt.Errorf("id %q is not 3 to 40 lower-case letters, digits and dashes", e.ID)
	case strings.HasPrefix(e.ID, repeatedPrefix):
		return fmt.Errorf("id %q: Maku keeps %q for itself", e.ID, repeatedPrefix)
	case e.Pain == Other || e.Pain == Fine || e.Pain != Stopped && !slices.Contains(Answers(), e.Pain):
		return fmt.Errorf("pain %q has no tips", e.Pain)
	case conditions[e.When] == nil:
		return fmt.Errorf("when %q is not a known condition", e.When)
	case e.Line == "" || len([]rune(e.Line)) > maxLine || !plain(e.Line):
		return fmt.Errorf("line is one plain line of 1 to %d characters", maxLine)
	case e.Insert == "" || len([]rune(e.Insert)) > maxInsert || !plain(e.Insert):
		return fmt.Errorf("insert is one plain line of 1 to %d characters", maxInsert)
	case err != nil || u.Scheme != "https" || u.Host == "":
		return fmt.Errorf("source %q is not an https address", e.Source)
	}
	return nil
}

func plain(s string) bool {
	return !strings.ContainsAny(s, "<>`*[]") && !strings.ContainsFunc(s, unicode.IsControl)
}
