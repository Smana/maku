// SPDX-License-Identifier: Apache-2.0

// Package skillpin reads the run skills a role is offered on a repository's default branch (skills
// for task runs, D8): the head commit, each skill under .agents/skills validated once per git tree,
// the role's marked skills, at most skills.MaxOffered by name. The factory reads with its own App;
// a run never reads its own edit of a skill (P2).
package skillpin

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/skills"
)

// cacheEntries bounds the validated skills kept by tree sha; a full cache is emptied.
const cacheEntries = 256

// maxEntries is skills.Pin's bound on listed entries: the rest are not listed.
const maxEntries = 256

// memoTTL is how long MarkedSkills reuses a repository's head and directory listing: the Skills tab
// polls, and each read costs GitHub App budget the whole factory shares. Pin never uses it.
const memoTTL = 30 * time.Second

// ErrTruncated is a skills directory listing GitHub cut short.
var ErrTruncated = errors.New("skillpin: the skills directory listing is truncated")

// ErrNoSource is a repository the factory holds no GitHub reader for.
var ErrNoSource = errors.New("skillpin: no reader for the repository")

// ErrNotMarked is CheckAt's skill directory that runs would never see: absent at the commit, not a
// skill name, without a SKILL.md, or not marked for any run role.
var ErrNotMarked = errors.New("skillpin: no skill marked for runs")

// Source is the factory App's read of one repository; *forge.GitHub implements it.
type Source interface {
	DefaultBranchHead(ctx context.Context) (string, error)
	SubtreeSHA(ctx context.Context, commit, dir string) (string, bool, error)
	Tree(ctx context.Context, sha string, recursive bool) ([]forge.TreeEntry, bool, error)
	Blob(ctx context.Context, sha string) ([]byte, error)
}

var _ Source = (*forge.GitHub)(nil)

// Reader pins run skills. Safe for concurrent use.
type Reader struct {
	// Sources is the reader for one repository; false when the factory holds none.
	Sources func(repository string) (Source, bool)

	// Now is the clock the memo ages by; nil means time.Now.
	Now func() time.Time

	mu    sync.Mutex
	cache map[string]checked
	memo  map[string]dirsMemo
}

// dirsMemo is one repository's skillDirs result and when it was read.
type dirsMemo struct {
	at     time.Time
	src    Source
	commit string
	dirs   []forge.TreeEntry
}

// memoDirs is skillDirs, reused for memoTTL per repository. A failure is never kept. The memo is
// bounded by cacheEntries; a full one is emptied.
func (r *Reader) memoDirs(ctx context.Context, repository string) (Source, string, []forge.TreeEntry, error) {
	now := time.Now
	if r.Now != nil {
		now = r.Now
	}
	r.mu.Lock()
	m, ok := r.memo[repository]
	r.mu.Unlock()
	if ok && now().Sub(m.at) < memoTTL {
		return m.src, m.commit, slices.Clone(m.dirs), nil
	}
	src, commit, dirs, err := r.skillDirs(ctx, repository)
	if err != nil {
		return nil, "", nil, err
	}
	r.mu.Lock()
	if r.memo == nil || len(r.memo) >= cacheEntries {
		r.memo = map[string]dirsMemo{}
	}
	r.memo[repository] = dirsMemo{at: now(), src: src, commit: commit, dirs: slices.Clone(dirs)}
	r.mu.Unlock()
	return src, commit, dirs, nil
}

// checked is one skill directory's verdict, keyed by its tree sha: skip (no SKILL.md, or not marked
// for runs), refused with a code, or valid with its text and files.
type checked struct {
	skip    bool
	fm      skills.Frontmatter
	refusal string
	text    string
	sha     string
	files   []skills.File
}

// skillDirs is repository's default-branch head commit and its .agents/skills directories in name
// order; dirs is nil when the directory does not exist.
func (r *Reader) skillDirs(ctx context.Context, repository string) (Source, string, []forge.TreeEntry, error) {
	src, ok := r.Sources(repository)
	if !ok || src == nil {
		return nil, "", nil, ErrNoSource
	}
	commit, err := src.DefaultBranchHead(ctx)
	if err != nil {
		return nil, "", nil, fmt.Errorf("skillpin: %w", err)
	}
	dirSHA, found, err := src.SubtreeSHA(ctx, commit, skills.Dir)
	if err != nil {
		return nil, "", nil, fmt.Errorf("skillpin: %w", err)
	}
	if !found {
		return src, commit, nil, nil
	}
	dirs, truncated, err := src.Tree(ctx, dirSHA, false)
	if err != nil {
		return nil, "", nil, fmt.Errorf("skillpin: %w", err)
	}
	if truncated {
		// A listing that lost entries would drop skills silently: the caller records unavailable.
		return nil, "", nil, ErrTruncated
	}
	slices.SortFunc(dirs, func(a, b forge.TreeEntry) int { return cmp.Compare(a.Path, b.Path) })
	return src, commit, dirs, nil
}

// Pin reads the skills role is offered on repository's default branch now. An error is the
// caller's to record as unavailable: the run starts without skills.
func (r *Reader) Pin(ctx context.Context, repository, role string) (skills.Pin, error) {
	if !slices.Contains(skills.RunRoles, role) {
		return skills.Pin{Outcome: skills.OutcomeEmpty}, nil
	}
	src, commit, dirs, err := r.skillDirs(ctx, repository)
	if err != nil {
		return skills.Pin{}, err
	}
	if dirs == nil {
		return skills.Pin{Commit: commit, Outcome: skills.OutcomeEmpty}, nil
	}
	var entries []skills.Entry
	offered := 0
	for _, d := range dirs {
		if d.Type != "tree" || !skills.ValidName(d.Path) {
			continue
		}
		c, err := r.check(ctx, src, d.Path, d.SHA)
		if err != nil {
			return skills.Pin{}, err
		}
		if c.skip || (len(c.fm.Roles) > 0 && !slices.Contains(c.fm.Roles, role)) {
			continue
		}
		e := skills.Entry{Name: d.Path, Description: c.fm.Description}
		switch {
		case c.refusal != "":
			e.Refusal = c.refusal
		case offered >= skills.MaxOffered:
			e.Refusal = skills.RefusedOverLimit
		default:
			e.Offered, e.SHA256, e.Text, e.Files = true, c.sha, c.text, slices.Clone(c.files)
			offered++
		}
		entries = append(entries, e)
		if len(entries) == maxEntries {
			break
		}
	}
	out := skills.Pin{Commit: commit, Outcome: skills.OutcomeEmpty, Entries: entries}
	if offered > 0 {
		out.Outcome = skills.OutcomePinned
	}
	return out, nil
}

// Marked is one marked skill on the default branch, before any role's selection, with its
// SKILL.md text when valid. Text never leaves the factory except on the one-skill read.
type Marked struct {
	skills.Listed
	Text string
}

// MarkedSkills is every skill under .agents/skills marked for runs, valid or refused, in name order,
// with the roles whose 20-skill cap a valid one falls past, counted as Pin counts. Same reads and
// cache as Pin, but the head and listing are reused for 30 s per repository; it records nothing.
func (r *Reader) MarkedSkills(ctx context.Context, repository string) (string, []Marked, error) {
	src, commit, dirs, err := r.memoDirs(ctx, repository)
	if err != nil {
		return "", nil, err
	}
	var out []Marked
	offered := map[string]int{}
	for _, d := range dirs {
		if d.Type != "tree" || !skills.ValidName(d.Path) {
			continue
		}
		c, err := r.check(ctx, src, d.Path, d.SHA)
		if err != nil {
			return "", nil, err
		}
		if c.skip {
			continue
		}
		m := Marked{Listed: skills.Listed{Name: d.Path, Description: c.fm.Description, Roles: slices.Clone(c.fm.Roles),
			Refusal: c.refusal, Files: []skills.File{}, Source: maps.Clone(c.fm.Source)}}
		if m.Roles == nil {
			m.Roles = []string{}
		}
		if c.refusal == "" {
			m.SkillMDSize, m.Text = int64(len(c.text)), c.text
			m.Files = append(m.Files, c.files...)
			for _, role := range m.Roles {
				if offered[role] >= skills.MaxOffered {
					m.OverLimit = append(m.OverLimit, role)
					continue
				}
				offered[role]++
			}
		}
		out = append(out, m)
		if len(out) == maxEntries {
			break
		}
	}
	return commit, out, nil
}

// CheckAt validates skill directory name at commit as Pin would read it on the default branch: ""
// when runs would be offered it, else the refusal code. It reads without the cache: a skill
// request's pull request head is checked once (skills design D14). It informs and never blocks.
func CheckAt(ctx context.Context, src Source, commit, name string) (string, error) {
	if !skills.ValidName(name) {
		return "", ErrNotMarked
	}
	sha, found, err := src.SubtreeSHA(ctx, commit, skills.Dir+"/"+name)
	if err != nil {
		return "", fmt.Errorf("skillpin: %w", err)
	}
	if !found {
		return "", ErrNotMarked
	}
	c, err := read(ctx, src, name, sha)
	if err != nil {
		return "", err
	}
	if c.skip {
		return "", ErrNotMarked
	}
	return c.refusal, nil
}

func (r *Reader) check(ctx context.Context, src Source, name, treeSHA string) (checked, error) {
	r.mu.Lock()
	// A git tree sha covers the children only, not the directory's own name, which the verdict
	// depends on (the frontmatter name must equal it): the key carries both.
	key := name + "\x00" + treeSHA
	c, ok := r.cache[key]
	r.mu.Unlock()
	if ok {
		return c, nil
	}
	c, err := read(ctx, src, name, treeSHA)
	if err != nil {
		return checked{}, err
	}
	r.mu.Lock()
	if r.cache == nil || len(r.cache) >= cacheEntries {
		r.cache = map[string]checked{}
	}
	r.cache[key] = c
	r.mu.Unlock()
	return c, nil
}

// read validates one skill directory: the tree's shape before any file, then SKILL.md, then each
// file's bytes. An unmarked skill costs one tree and one blob read.
func read(ctx context.Context, src Source, name, treeSHA string) (checked, error) {
	files, truncated, err := src.Tree(ctx, treeSHA, true)
	if err != nil {
		return checked{}, fmt.Errorf("skillpin: %s: %w", name, err)
	}
	if truncated {
		return checked{refusal: skills.RefusedFiles}, nil
	}
	i := slices.IndexFunc(files, func(f forge.TreeEntry) bool { return f.Path == skills.SkillFile && f.Type == "blob" })
	if i < 0 {
		return checked{skip: true}, nil
	}
	// From the tree's metadata alone, before SKILL.md is downloaded: a linked or over-1-MiB SKILL.md
	// can never be a valid skill and its marking is unknowable, so the directory is invisible, as an
	// unmarked skill is. A marked one between 32 KiB and 1 MiB is read, then refused by shape.
	if files[i].Mode == "120000" || files[i].Size > skills.MaxSkillBytes {
		return checked{skip: true}, nil
	}
	raw, err := src.Blob(ctx, files[i].SHA)
	if err != nil {
		return checked{}, fmt.Errorf("skillpin: %s: %w", name, err)
	}
	text := string(raw)
	fm, perr := skills.Parse(text)
	switch {
	case perr != nil && !skills.Marked(text):
		return checked{skip: true}, nil
	case errors.Is(perr, skills.ErrRoles):
		return checked{fm: skills.Frontmatter{Description: fm.Description}, refusal: skills.RefusedRoles}, nil
	case perr != nil:
		return checked{refusal: skills.RefusedFrontmatter}, nil
	case len(fm.Roles) == 0:
		return checked{skip: true}, nil
	case fm.Name != name:
		return checked{fm: fm, refusal: skills.RefusedFrontmatter}, nil
	}
	c := checked{fm: fm}
	if c.refusal = shape(files, truncated); c.refusal != "" {
		return c, nil
	}
	if c.refusal = skills.CheckText(raw); c.refusal != "" {
		return c, nil
	}
	var out []skills.File
	for _, f := range files {
		if f.Type != "blob" || f.Path == skills.SkillFile {
			continue
		}
		b, err := src.Blob(ctx, f.SHA)
		if err != nil {
			return checked{}, fmt.Errorf("skillpin: %s: %w", name, err)
		}
		if code := skills.CheckText(b); code != "" {
			return checked{fm: fm, refusal: code}, nil
		}
		out = append(out, skills.File{Path: f.Path, Size: int64(len(b)), SHA256: skills.SHA256Hex(b), Executable: f.Mode == "100755"})
	}
	c.text, c.sha, c.files = text, skills.SHA256Hex(raw), out
	return c, nil
}

// shape refuses a skill from its tree alone: a symlink or submodule, a refused file type, too many
// files, a file or the whole over its limit.
func shape(files []forge.TreeEntry, truncated bool) string {
	if truncated {
		return skills.RefusedFiles
	}
	n, total := 0, int64(0)
	for _, f := range files {
		if f.Type == "tree" {
			continue
		}
		if f.Type != "blob" || f.Mode == "120000" {
			return skills.RefusedNotAFile
		}
		if n++; n > skills.MaxFiles {
			return skills.RefusedFiles
		}
		switch {
		case f.Path == skills.SkillFile && f.Size > skills.MaxSkillMD:
			return skills.RefusedSkillMD
		case f.Path != skills.SkillFile && f.Size > skills.MaxFileBytes:
			return skills.RefusedFile
		case f.Path != skills.SkillFile && (skills.RefusedName(f.Path) || !skills.CleanPath(f.Path)):
			return skills.RefusedType
		}
		total += f.Size
	}
	if total > skills.MaxSkillBytes {
		return skills.RefusedSize
	}
	return ""
}
