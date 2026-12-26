// SPDX-License-Identifier: Apache-2.0

// Package skillref checks what a skill cites against a repository (skills design D14): every
// repository path written in backticks, and every task or make target in backticks or a fenced code
// block, found or missing at one commit. It informs a reviewer and never blocks. It reads only through
// Source, so it is Kubernetes-free and pure.
package skillref

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Kind is what a citation names.
type Kind string

// The citation kinds.
const (
	KindPath Kind = "path"
	KindTask Kind = "task"
	KindMake Kind = "make"
)

// MaxCites bounds the citations one check reads, and so its forge calls.
const MaxCites = 64

// MaxOutside bounds the files outside a skill directory one comment lists; maxShown clips each, so
// the comment stays far below GitHub's 65,536 characters whatever the pull request changes.
const (
	MaxOutside = 20
	maxShown   = 200
)

// Cite is one citation.
type Cite struct {
	Kind  Kind
	Value string
}

// Source reads the repository at the commit being checked.
type Source interface {
	// Exists reports whether path is a file or a directory at the commit.
	Exists(ctx context.Context, path string) (bool, error)
	// Text is path's text at the commit; found is false when it is absent.
	Text(ctx context.Context, path string) (text string, found bool, err error)
}

// Result is one citation's outcome. Unchecked: the read failed, or nothing defines targets of its
// kind (no Taskfile, no Makefile).
type Result struct {
	Cite      Cite
	Found     bool
	Unchecked bool
}

var (
	spanRE    = regexp.MustCompile("`([^`\n]{1,200})`")
	taskRE    = regexp.MustCompile(`(?:^|[\s;&|(])task\s+([A-Za-z0-9][A-Za-z0-9:_.-]{0,99})`)
	makeRE    = regexp.MustCompile(`(?:^|[\s;&|(])make\s+([A-Za-z0-9][A-Za-z0-9_.-]{0,99})`)
	pathRE    = regexp.MustCompile(`^[A-Za-z0-9_.][A-Za-z0-9_./-]*$`)
	extRE     = regexp.MustCompile(`\.[A-Za-z][A-Za-z0-9]*$`)
	versionRE = regexp.MustCompile(`^v?(?:[0-9]+|[A-Z])(?:\.(?:[0-9]+|[A-Z]))+(?:[-+][A-Za-z0-9.-]+)?$`)
	// rootExts are the extensions a missing root file is still reported by.
	rootExts = []string{".cfg", ".conf", ".css", ".env", ".go", ".html", ".ini", ".java", ".js", ".json", ".jsx", ".lock", ".md", ".mdx",
		".mjs", ".mod", ".nix", ".proto", ".py", ".rb", ".rs", ".sh", ".sql", ".sum", ".svg", ".tf", ".toml", ".ts", ".tsx", ".txt", ".xml", ".yaml", ".yml"}
	taskfiles = []string{"Taskfile.yml", "Taskfile.yaml", "taskfile.yml", "taskfile.yaml"}
)

// Cites are texts' citations in order of first appearance, without duplicates, at most MaxCites.
// Paths come from backtick spans outside fenced blocks; targets from spans and fenced lines.
func Cites(texts ...string) []Cite {
	var out []Cite
	add := func(c Cite) {
		if len(out) < MaxCites && !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	commands := func(s string) {
		for _, m := range taskRE.FindAllStringSubmatch(s, -1) {
			add(Cite{KindTask, m[1]})
		}
		for _, m := range makeRE.FindAllStringSubmatch(s, -1) {
			add(Cite{KindMake, m[1]})
		}
	}
	for _, text := range texts {
		inFence := false
		for _, line := range strings.Split(text, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "```") {
				inFence = !inFence
				continue
			}
			if inFence {
				commands(line)
				continue
			}
			for _, m := range spanRE.FindAllStringSubmatch(line, -1) {
				span := strings.TrimSpace(m[1])
				if p, ok := repoPath(span); ok {
					add(Cite{KindPath, p})
					continue
				}
				commands(span)
			}
		}
	}
	return out
}

// repoPath is span as a repository-relative path, when it reads as one: no scheme, no flag, not
// absolute (a sandbox path such as /workspace/skills is not the repository's), no "..", not a
// version or its placeholder (v1.2.3, vX.Y.Z), and a directory separator or a file extension.
func repoPath(span string) (string, bool) {
	p := strings.TrimPrefix(span, "./")
	if strings.Contains(p, "://") || !pathRE.MatchString(p) || strings.HasPrefix(p, "-") || versionRE.MatchString(p) {
		return "", false
	}
	clean := path.Clean(p)
	if clean != strings.TrimSuffix(p, "/") || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", false
	}
	if !strings.Contains(clean, "/") && !extRE.MatchString(clean) {
		return "", false
	}
	return clean, true
}

// isSkillLocal reports whether p is under one of the Agent Skills standard subdirectories
// (scripts/, references/, assets/) that authors cite relative to their skill directory.
func isSkillLocal(p string) bool {
	return strings.HasPrefix(p, "scripts/") || strings.HasPrefix(p, "references/") || strings.HasPrefix(p, "assets/")
}

// Check resolves each citation through src, in order. When a skill-local path citation
// (scripts/..., references/..., assets/...) is absent at the repository root, each prefix in
// skillDirs (such as ".agents/skills/<name>") is checked before reporting it missing. A missing
// path citation with no file extension whose first segment is absent too, such as the annotation
// key headlamp/plugin/archive-url, or an identifier such as metadata.namespace, is not a repository path: it has no result.
func Check(ctx context.Context, src Source, cites []Cite, skillDirs ...string) []Result {
	var tasks, includes map[string]bool
	tops := map[string]bool{}
	tasksRead := false
	var makefile string
	makeRead, makeFound := false, false
	out := make([]Result, 0, len(cites))
	for _, c := range cites {
		r := Result{Cite: c}
		switch c.Kind {
		case KindPath:
			ok, err := src.Exists(ctx, c.Value)
			if err != nil {
				r.Unchecked = true
				break
			}
			if ok {
				r.Found = true
				break
			}
			if isSkillLocal(c.Value) {
				for _, dir := range skillDirs {
					if dir == "" {
						continue
					}
					lok, lerr := src.Exists(ctx, path.Join(dir, c.Value))
					if lerr != nil {
						r.Unchecked = true
						continue
					}
					if lok {
						r.Found, r.Unchecked = true, false
						break
					}
				}
				break
			}
			if !notAPath(ctx, src, c.Value, tops) {
				break
			}
			continue
		case KindTask:
			if !tasksRead {
				tasks, includes = readTaskfile(ctx, src)
				tasksRead = true
			}
			if tasks == nil {
				r.Unchecked = true
				break
			}
			prefix, _, namespaced := strings.Cut(c.Value, ":")
			r.Found = tasks[c.Value] || (namespaced && includes[prefix])
		case KindMake:
			if !makeRead {
				text, found, err := src.Text(ctx, "Makefile")
				makefile, makeFound, makeRead = text, found && err == nil, true
			}
			if !makeFound {
				r.Unchecked = true
				break
			}
			r.Found = hasMakeTarget(makefile, c.Value)
		}
		out = append(out, r)
	}
	return out
}

// notAPath reports whether p, absent at the head, reads as something other than a repository
// path: its last segment has no file extension and its first segment is absent as well, or it has no
// directory and ends in no extension a repository's root file has, as metadata.namespace. tops
// caches each first segment's presence; a failed read keeps p as a path.
func notAPath(ctx context.Context, src Source, p string, tops map[string]bool) bool {
	top, _, _ := strings.Cut(p, "/")
	if top == p {
		return !strings.HasPrefix(p, ".") && !slices.Contains(rootExts, path.Ext(p))
	}
	if extRE.MatchString(path.Base(p)) {
		return false
	}
	present, seen := tops[top]
	if !seen {
		ok, err := src.Exists(ctx, top)
		if err != nil {
			return false
		}
		present, tops[top] = ok, ok
	}
	return !present
}

// hasMakeTarget reports whether makefile defines a rule named name. The pattern is built from a
// quoted literal, so it cannot fail to compile.
func hasMakeTarget(makefile, name string) bool {
	return regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(name) + `\s*:`).MatchString(makefile)
}

// readTaskfile is the root Taskfile's task names and include names; nil tasks when there is none or
// it does not parse.
func readTaskfile(ctx context.Context, src Source) (tasks, includes map[string]bool) {
	for _, name := range taskfiles {
		text, found, err := src.Text(ctx, name)
		if err != nil || !found {
			continue
		}
		var tf struct {
			Tasks    map[string]yaml.Node `yaml:"tasks"`
			Includes map[string]yaml.Node `yaml:"includes"`
		}
		if yaml.Unmarshal([]byte(text), &tf) != nil {
			return nil, nil
		}
		tasks, includes = map[string]bool{}, map[string]bool{}
		for k := range tf.Tasks {
			tasks[k] = true
		}
		for k := range tf.Includes {
			includes[k] = true
		}
		return tasks, includes
	}
	return nil, nil
}

// inert keeps an untrusted citation inside its code span and its table cell, clipped to maxShown
// runes.
func inert(s string) string {
	s = strings.NewReplacer("`", "'", "|", "/", "\n", " ", "\r", " ").Replace(s)
	if r := []rune(s); len(r) > maxShown {
		s = string(r[:maxShown-1]) + "…"
	}
	return s
}

// Render is the pull request comment for results at head. outside lists files the pull request
// changes outside a skill directory, under .agents/skills/ or not: a skill request changes only its
// skill's directory. The first MaxOutside are named, then how many more.
func Render(head string, results []Result, outside []string) string {
	short := head
	if len(short) > 12 {
		short = short[:12]
	}
	var b strings.Builder
	fmt.Fprintf(&b, "**Skill references** at `%s`: each repository path and `task` or `make` target the skill cites, "+
		"checked at this head. This informs the review; it does not block the merge.\n\n", inert(short))
	if len(results) == 0 {
		b.WriteString("The skill cites no repository path or command.\n")
	} else {
		b.WriteString("| Cited | Kind | At this head |\n|---|---|---|\n")
		for _, r := range results {
			shown := r.Cite.Value
			if r.Cite.Kind != KindPath {
				shown = string(r.Cite.Kind) + " " + shown
			}
			state := "missing"
			switch {
			case r.Unchecked:
				state = "not checked"
			case r.Found:
				state = "found"
			}
			fmt.Fprintf(&b, "| `%s` | %s | %s |\n", inert(shown), r.Cite.Kind, state)
		}
	}
	if len(outside) > 0 {
		quoted := make([]string, 0, min(len(outside), MaxOutside))
		for _, p := range outside[:min(len(outside), MaxOutside)] {
			quoted = append(quoted, "`"+inert(p)+"`")
		}
		more := ""
		if n := len(outside) - len(quoted); n > 0 {
			more = fmt.Sprintf(" and %d more", n)
		}
		fmt.Fprintf(&b, "\nFiles outside a skill directory under `.agents/skills/`: %s%s. A skill request changes only its skill's directory.\n",
			strings.Join(quoted, ", "), more)
	}
	return b.String()
}
