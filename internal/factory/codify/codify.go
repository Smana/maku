// SPDX-License-Identifier: Apache-2.0

// Package codify opens pull requests that graduate repository lessons into steering notes.
// It never merges one.
package codify

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/promote"
	"github.com/Smana/maku/internal/factory/repopath"
	"github.com/Smana/maku/internal/factory/steering"
	"github.com/Smana/maku/internal/lessons"
)

var (
	// ErrNoClass reports an attempt to codify a lesson that has no task class.
	ErrNoClass = errors.New("codify: a lesson needs a task class before it can be codified")
	// ErrInvalidNote reports a steering note or class name that fails steering.Validate.
	ErrInvalidNote = errors.New("codify: steering note failed validation")
	// ErrNoConnection reports a repository without a factory GitHub App connection.
	ErrNoConnection = errors.New("codify: the repository has no factory connection")
)

// ErrTooLarge reports that appending the codified lesson would push the steering note past
// steering.MaxBytes.
type ErrTooLarge struct {
	Current   int
	Resulting int
}

// Error implements error.
func (e ErrTooLarge) Error() string {
	return fmt.Sprintf("codify: steering note would be %d bytes (current %d, limit %d)", e.Resulting, e.Current, steering.MaxBytes)
}

// Result describes the pull request opened or reused for a codified lesson.
type Result struct {
	Number  int    `json:"number"`
	URL     string `json:"url"`
	Created bool   `json:"created"`
}

// Meta carries optional provenance metadata included in the pull request body.
type Meta struct {
	Source      string `json:"source,omitempty"`
	RecallCount int    `json:"recallCount,omitempty"`
}

// Service opens steering-note pull requests for repository lessons using the factory App.
type Service struct {
	Git func(repository string) (promote.Git, bool)
}

// Open opens a pull request on repository that appends lessonID/text to the steering note for
// class, idempotently reusing an already-open pull request on the codify branch.
func (s *Service) Open(ctx context.Context, repository, class, lessonID, text string, meta ...Meta) (Result, error) {
	if class == "" {
		return Result{}, ErrNoClass
	}
	notePath := steering.Path(class)
	if notePath == "" {
		return Result{}, fmt.Errorf("%w: invalid task class %q", ErrInvalidNote, class)
	}
	if _, ok := lessons.ParseID(lessonID); !ok {
		return Result{}, fmt.Errorf("%w: invalid lesson id %q", ErrInvalidNote, lessonID)
	}
	if strings.TrimSpace(text) == "" {
		return Result{}, fmt.Errorf("%w: lesson text is empty", ErrInvalidNote)
	}
	if s.Git == nil {
		return Result{}, ErrNoConnection
	}
	git, ok := s.Git(repository)
	if !ok || git == nil {
		return Result{}, ErrNoConnection
	}

	base, err := defaultBranch(ctx, git)
	if err != nil {
		return Result{}, err
	}
	type note struct{ text, blob string }
	notePath, got, found, err := repopath.Read(notePath, func(p string) (note, bool, error) {
		text, blob, found, err := git.BranchFile(ctx, p, base)
		return note{text, blob}, found, err
	})
	raw, blob := got.text, got.blob
	if err != nil {
		return Result{}, fmt.Errorf("codify: read steering note %s: %w", notePath, err)
	}
	if !found {
		raw, blob = "", ""
	}
	updated, err := appendLesson(raw, class, lessonID, text)
	if err != nil {
		return Result{}, err
	}

	branch := branchName(class, lessonID)
	if n, err := prForBranch(ctx, git, branch, base); err != nil {
		return Result{}, fmt.Errorf("codify: check existing pull request: %w", err)
	} else if n > 0 {
		pr, err := git.PullRequest(ctx, n)
		if err != nil {
			return Result{}, fmt.Errorf("codify: read pull request #%d: %w", n, err)
		}
		if pr.State == "OPEN" || pr.State == "" {
			return Result{Number: n, URL: pr.URL, Created: false}, nil
		}
	}

	if err := git.CreateBranch(ctx, branch, base); err != nil {
		if !errors.Is(err, forge.ErrBranchExists) {
			return Result{}, fmt.Errorf("codify: create branch %s: %w", branch, err)
		}
		// A closed unmerged codify PR may have left the branch behind; read its blob SHA if present.
		_, branchBlob, branchFound, berr := git.BranchFile(ctx, notePath, branch)
		if berr != nil {
			return Result{}, fmt.Errorf("codify: read steering note on branch %s: %w", branch, berr)
		}
		if branchFound {
			blob = branchBlob
		} else {
			blob = ""
		}
	}

	title := titleFor(class, lessonID)
	if err := git.UpdateFile(ctx, notePath, branch, title, []byte(updated), blob); err != nil {
		return Result{}, fmt.Errorf("codify: update steering note %s: %w", notePath, err)
	}
	var m Meta
	if len(meta) > 0 {
		m = meta[0]
	}
	pr, err := git.CreatePR(ctx, base, branch, title, bodyFor(class, lessonID, text, notePath, !found, m), false)
	if err != nil {
		return Result{}, fmt.Errorf("codify: open pull request: %w", err)
	}
	return Result{Number: pr.Number, URL: pr.URL, Created: true}, nil
}

// defaultBrancher is the repository read *forge.GitHub offers beside promote.Git: the default
// branch codify's pull request targets.
type defaultBrancher interface {
	RepositoryInfo(ctx context.Context) (forge.RepositoryInfo, error)
}

// basedPRFinder is the pull request lookup *forge.GitHub offers beside promote.Git, for a base other
// than main.
type basedPRFinder interface {
	PullRequestForBranchInto(ctx context.Context, branch, base string) (int, error)
}

// defaultBranch is the repository's default branch when git can read it, else main.
func defaultBranch(ctx context.Context, git promote.Git) (string, error) {
	d, ok := git.(defaultBrancher)
	if !ok {
		return "main", nil
	}
	info, err := d.RepositoryInfo(ctx)
	if err != nil {
		return "", fmt.Errorf("codify: read the default branch: %w", err)
	}
	if info.DefaultBranch == "" {
		return "", errors.New("codify: the repository names no default branch")
	}
	return info.DefaultBranch, nil
}

// prForBranch is branch's newest pull request into base.
func prForBranch(ctx context.Context, git promote.Git, branch, base string) (int, error) {
	if f, ok := git.(basedPRFinder); ok {
		return f.PullRequestForBranchInto(ctx, branch, base)
	}
	if base != "main" {
		return 0, fmt.Errorf("codify: no pull request lookup into %s", base)
	}
	return git.PullRequestForBranch(ctx, branch)
}

func appendLesson(note, class, lessonID, text string) (string, error) {
	if strings.ContainsAny(text, "\r\n") {
		return "", fmt.Errorf("%w: lesson text must be a single line", ErrInvalidNote)
	}
	bullet := fmt.Sprintf("- %s (codified from %s)", text, lessonID)

	var updated string
	if note == "" {
		updated = fmt.Sprintf("# Steering: %s\n\n## Verify\n%s\n", class, bullet)
	} else {
		lines := strings.Split(note, "\n")
		verifyIdx := -1
		for i, line := range lines {
			if strings.TrimRight(line, " \t") == "## Verify" {
				verifyIdx = i
				break
			}
		}
		if verifyIdx >= 0 {
			end := verifyIdx + 1
			for end < len(lines) && !strings.HasPrefix(lines[end], "## ") {
				end++
			}
			insertAt := end
			for insertAt > verifyIdx+1 && strings.TrimSpace(lines[insertAt-1]) == "" {
				insertAt--
			}
			out := make([]string, 0, len(lines)+1)
			out = append(out, lines[:insertAt]...)
			out = append(out, bullet)
			out = append(out, lines[insertAt:]...)
			updated = strings.Join(out, "\n")
			if !strings.HasSuffix(updated, "\n") {
				updated += "\n"
			}
		} else {
			updated = strings.TrimRight(note, "\n") + "\n\n## Verify\n" + bullet + "\n"
		}
	}

	if len(updated) > steering.MaxBytes {
		return "", ErrTooLarge{Current: len(note), Resulting: len(updated)}
	}
	if err := steering.Validate(updated); err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidNote, err)
	}
	return updated, nil
}

func branchName(class, lessonID string) string {
	return fmt.Sprintf("maku/codify-%s-%s", class, lessonID)
}

func titleFor(class, lessonID string) string {
	return fmt.Sprintf("steering(%s): codify lesson %s", class, lessonID)
}

func bodyFor(class, lessonID, text, notePath string, createdNote bool, m Meta) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Codify lesson **%s** for `%s` tasks:\n\n", lessonID, class)
	fmt.Fprintf(&b, "> %s\n\n", text)
	if m.Source != "" {
		fmt.Fprintf(&b, "- Source: %s\n", m.Source)
	} else {
		b.WriteString("- Source: taught directly\n")
	}
	fmt.Fprintf(&b, "- Recalled: %d times\n", m.RecallCount)
	if createdNote {
		fmt.Fprintf(&b, "\nCreates `%s` with `# Steering: %s` and a `## Verify` module.\n", notePath, class)
	} else {
		fmt.Fprintf(&b, "\nAppends this rule to `## Verify` in `%s`.\n", notePath)
	}
	b.WriteString("\nThe factory opens this pull request and never merges it. A maintainer reviews and merges it.")
	return b.String()
}
