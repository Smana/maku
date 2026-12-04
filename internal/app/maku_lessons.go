// SPDX-License-Identifier: Apache-2.0

package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/Smana/maku/internal/lessons"
	"github.com/Smana/maku/internal/maku"
)

const learningUsage = "usage: maku learning <teach|list|show|edit|stop|resume|codify|skills|skill> ..."

func (r Maku) learning(ctx context.Context, c maku.Client, args []string) error {
	if len(args) == 0 {
		h, _ := commandHelp([]string{"learning"})
		return &maku.ExitError{Code: 2, Err: fmt.Errorf("%s\n%s", learningUsage, h)}
	}
	verb, rest := args[0], args[1:]
	switch verb {
	case "teach":
		return r.learningTeach(ctx, c, rest)
	case "list":
		return r.learningList(ctx, c, rest)
	case "show":
		return r.learningShow(ctx, c, rest)
	case "edit":
		return r.learningEdit(ctx, c, rest)
	case "stop":
		return r.learningAct(ctx, c, "stop", rest)
	case "resume":
		return r.learningAct(ctx, c, "resume", rest)
	case "skills":
		return r.learningSkills(ctx, c, rest)
	case "skill":
		return r.learningSkill(ctx, c, rest)
	case "codify":
		return r.learningCodify(ctx, c, rest)
	default:
		h, _ := commandHelp([]string{"learning"})
		return &maku.ExitError{Code: 2, Err: fmt.Errorf("learning: unknown subcommand %q\n%s", verb, h)}
	}
}

func (r Maku) resolveLessonRepo(ctx context.Context, flagRepo string) (string, error) {
	repo := strings.TrimSpace(flagRepo)
	if repo != "" {
		if !maku.ValidRepository(repo) {
			return "", &maku.ExitError{Code: 2, Err: fmt.Errorf("invalid --repo %q (expected owner/name)", maku.SafeText(repo))}
		}
		return repo, nil
	}
	dir := r.Cwd
	if dir == "" {
		dir = "."
	}
	out, err := maku.RunGit(ctx, dir, "remote", "get-url", "origin")
	if err == nil {
		if parsed := maku.RepositoryFromRemote(out); parsed != "" {
			return parsed, nil
		}
	}
	return "", &maku.ExitError{Code: 2, Err: errors.New("pass --repo owner/name")}
}

func (r Maku) learningTeach(ctx context.Context, c maku.Client, args []string) error {
	fs := flag.NewFlagSet("learning teach", flag.ContinueOnError)
	class := fs.String("class", "", "task class (optional; default applies to all tasks)")
	repoFlag := fs.String("repo", "", "repository, owner/name (default: git origin remote)")
	asJSON := fs.Bool("json", false, "print the broker's JSON as is")
	var paths []string
	fs.Func("paths", "path glob (repeatable)", func(v string) error {
		v = strings.TrimSpace(v)
		if v == "" {
			return errors.New("--paths cannot be empty")
		}
		paths = append(paths, v)
		return nil
	})
	pos, err := flags(fs, args)
	if err != nil {
		return &maku.ExitError{Code: 2, Err: err}
	}
	text := strings.TrimSpace(strings.Join(pos, " "))
	if text == "" {
		return &maku.ExitError{Code: 2, Err: errors.New("learning teach <text>: lesson text is required")}
	}
	repo, err := r.resolveLessonRepo(ctx, *repoFlag)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, makuTimeout)
	defer cancel()
	res, err := c.TeachLesson(ctx, maku.TeachLessonRequest{
		Repository: repo,
		Text:       text,
		Class:      strings.TrimSpace(*class),
		Paths:      paths,
	})
	if err != nil {
		return err
	}
	if *asJSON {
		return writeRawJSON(r.Out, res.Raw())
	}
	scope := "all tasks"
	if res.Lesson.Class != "" {
		scope = maku.SafeText(res.Lesson.Class) + " tasks"
	}
	_, err = fmt.Fprintf(r.Out, "Learned %s for %s: %q\n",
		maku.SafeText(res.Lesson.ID),
		scope,
		maku.SafeText(res.Lesson.Text),
	)
	return err
}

func (r Maku) learningList(ctx context.Context, c maku.Client, args []string) error {
	fs := flag.NewFlagSet("learning list", flag.ContinueOnError)
	state := fs.String("state", "", "filter by state (active, stopped, suspended, dormant, codified, dismissed)")
	repoFlag := fs.String("repo", "", "repository, owner/name (default: git origin remote)")
	asJSON := fs.Bool("json", false, "print the broker's JSON as is")
	pos, err := flags(fs, args)
	if err != nil || len(pos) != 0 {
		return &maku.ExitError{Code: 2, Err: fmt.Errorf("learning list [--state S] [--repo owner/name] [--json]: %w", errors.Join(err, errors.New("no positional arguments")))}
	}
	repo, err := r.resolveLessonRepo(ctx, *repoFlag)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, makuTimeout)
	defer cancel()
	list, err := c.ListLessons(ctx, repo, strings.TrimSpace(*state))
	if err != nil {
		return err
	}
	if *asJSON {
		return writeRawJSON(r.Out, list.Raw())
	}
	if !list.Enabled {
		_, err = fmt.Fprintln(r.Out, "Learning is off for this Maku install.")
		return err
	}
	if len(list.Lessons) == 0 {
		_, err = fmt.Fprintf(r.Out, "No lessons in %s. Teach one: maku learning teach \"…\"\n", maku.SafeText(repo))
		return err
	}
	w := tabwriter.NewWriter(r.Out, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "ID\tSTATE\tCLASS\tUSED\tLAST USED\tTEXT")
	for _, l := range list.Lessons {
		lastUsed := "never"
		if l.LastRecalledAt != nil {
			lastUsed = l.LastRecalledAt.UTC().Format(time.RFC3339)
		}
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%s\t%s\n",
			maku.SafeText(l.ID),
			maku.SafeText(l.State),
			cmp.Or(maku.SafeText(l.Class), "all"),
			l.RecallCount,
			lastUsed,
			maku.SafeText(l.Text),
		)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if list.OmittedLastRun > 0 {
		_, err = fmt.Fprintf(r.Out, "%d active lessons did not fit in the last run. Stop or codify some.\n", list.OmittedLastRun)
		return err
	}
	return nil
}

func (r Maku) learningShow(ctx context.Context, c maku.Client, args []string) error {
	fs := flag.NewFlagSet("learning show", flag.ContinueOnError)
	repoFlag := fs.String("repo", "", "repository, owner/name (default: git origin remote)")
	asJSON := fs.Bool("json", false, "print the lesson JSON as is")
	pos, err := flags(fs, args)
	if err != nil || len(pos) != 1 {
		return &maku.ExitError{Code: 2, Err: fmt.Errorf("learning show <L-n> [--repo owner/name] [--json]: %w", errors.Join(err, errors.New("one lesson ID (L-n)")))}
	}
	num, ok := lessons.ParseID(pos[0])
	if !ok {
		return &maku.ExitError{Code: 2, Err: fmt.Errorf("learning show: invalid lesson ID %q (expected L-<n>)", maku.SafeText(pos[0]))}
	}
	repo, err := r.resolveLessonRepo(ctx, *repoFlag)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, makuTimeout)
	defer cancel()
	list, err := c.ListLessons(ctx, repo, "")
	if err != nil {
		return err
	}
	if !list.Enabled {
		return errors.New("learning is off for this Maku install")
	}
	for _, l := range list.Lessons {
		if l.Number != num {
			continue
		}
		if *asJSON {
			raw, merr := json.Marshal(l)
			if merr != nil {
				return merr
			}
			return writeRawJSON(r.Out, raw)
		}
		lastUsed := "never"
		if l.LastRecalledAt != nil {
			lastUsed = l.LastRecalledAt.UTC().Format(time.RFC3339)
		}
		paths := "—"
		if len(l.Paths) > 0 {
			paths = maku.SafeText(strings.Join(l.Paths, ", "))
		}
		w := tabwriter.NewWriter(r.Out, 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintf(w, "ID:\t%s\n", maku.SafeText(l.ID))
		_, _ = fmt.Fprintf(w, "Version:\tv%d\n", l.Version)
		_, _ = fmt.Fprintf(w, "State:\t%s\n", maku.SafeText(l.State))
		_, _ = fmt.Fprintf(w, "Class:\t%s\n", cmp.Or(maku.SafeText(l.Class), "all"))
		_, _ = fmt.Fprintf(w, "Paths:\t%s\n", paths)
		_, _ = fmt.Fprintf(w, "Taught by:\t%s\n", maku.SafeText(l.TaughtBy))
		_, _ = fmt.Fprintf(w, "Source:\t%s\n", cmp.Or(maku.SafeText(l.Source), "—"))
		_, _ = fmt.Fprintf(w, "Used:\t%d\n", l.RecallCount)
		_, _ = fmt.Fprintf(w, "Last used:\t%s\n", lastUsed)
		_, _ = fmt.Fprintf(w, "Votes:\t%d\n", l.NotRelevantCount)
		if l.ReadyToCodify {
			_, _ = fmt.Fprintln(w, "Ready to codify:\tyes")
		}
		if l.CodifyPR != nil {
			_, _ = fmt.Fprintf(w, "Codify PR:\t#%d\n", *l.CodifyPR)
		}
		_, _ = fmt.Fprintf(w, "Created:\t%s\n", l.CreatedAt.UTC().Format(time.RFC3339))
		_, _ = fmt.Fprintf(w, "Updated:\t%s\n", l.UpdatedAt.UTC().Format(time.RFC3339))
		_, _ = fmt.Fprintf(w, "Text:\t%s\n", maku.SafeText(l.Text))
		return w.Flush()
	}
	return fmt.Errorf("lesson %s was not found in %s", lessons.ID(num), maku.SafeText(repo))
}

func (r Maku) learningEdit(ctx context.Context, c maku.Client, args []string) error {
	fs := flag.NewFlagSet("learning edit", flag.ContinueOnError)
	repoFlag := fs.String("repo", "", "repository, owner/name (default: git origin remote)")
	asJSON := fs.Bool("json", false, "print the broker's JSON as is")
	var (
		hasText  bool
		textVal  string
		hasClass bool
		classVal string
		hasPaths bool
		paths    []string
	)
	fs.Func("text", "updated lesson text", func(v string) error {
		hasText = true
		textVal = strings.TrimSpace(v)
		return nil
	})
	fs.Func("class", "updated task class", func(v string) error {
		hasClass = true
		classVal = strings.TrimSpace(v)
		return nil
	})
	fs.Func("paths", "path glob (repeatable)", func(v string) error {
		v = strings.TrimSpace(v)
		if v == "" {
			return errors.New("--paths cannot be empty")
		}
		hasPaths = true
		paths = append(paths, v)
		return nil
	})
	pos, err := flags(fs, args)
	if err != nil || len(pos) != 1 {
		return &maku.ExitError{Code: 2, Err: fmt.Errorf("learning edit <L-n> [--text T] [--class C] [--paths G]... [--repo owner/name] [--json]: %w", errors.Join(err, errors.New("one lesson ID (L-n)")))}
	}
	num, ok := lessons.ParseID(pos[0])
	if !ok {
		return &maku.ExitError{Code: 2, Err: fmt.Errorf("learning edit: invalid lesson ID %q (expected L-<n>)", maku.SafeText(pos[0]))}
	}
	if !hasText && !hasClass && !hasPaths {
		return &maku.ExitError{Code: 2, Err: errors.New("learning edit: pass at least one of --text, --class, or --paths")}
	}
	repo, err := r.resolveLessonRepo(ctx, *repoFlag)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, makuTimeout)
	defer cancel()
	list, err := c.ListLessons(ctx, repo, "")
	if err != nil {
		return err
	}
	if !list.Enabled {
		return errors.New("learning is off for this Maku install")
	}
	var cur *maku.Lesson
	for i := range list.Lessons {
		if list.Lessons[i].Number == num {
			cur = &list.Lessons[i]
			break
		}
	}
	if cur == nil {
		return fmt.Errorf("lesson %s was not found in %s", lessons.ID(num), maku.SafeText(repo))
	}
	req := maku.EditLessonRequest{Version: cur.Version}
	if hasText {
		req.Text = &textVal
	}
	if hasClass {
		req.Class = &classVal
	}
	if hasPaths {
		req.Paths = &paths
	}
	res, err := c.EditLesson(ctx, repo, num, req)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeRawJSON(r.Out, res.Raw())
	}
	_, err = fmt.Fprintf(r.Out, "%s (v%d): %s\n",
		maku.SafeText(res.Lesson.ID),
		res.Lesson.Version,
		maku.SafeText(res.Lesson.Text),
	)
	return err
}

func (r Maku) learningCodify(ctx context.Context, c maku.Client, args []string) error {
	fs := flag.NewFlagSet("learning codify", flag.ContinueOnError)
	repoFlag := fs.String("repo", "", "repository, owner/name (default: git origin remote)")
	asJSON := fs.Bool("json", false, "print the broker's JSON as is")
	pos, err := flags(fs, args)
	if err != nil || len(pos) != 1 {
		return &maku.ExitError{Code: 2, Err: fmt.Errorf("learning codify <L-n> [--repo owner/name] [--json]: %w", errors.Join(err, errors.New("one lesson ID (L-n)")))}
	}
	num, ok := lessons.ParseID(pos[0])
	if !ok {
		return &maku.ExitError{Code: 2, Err: fmt.Errorf("learning codify: invalid lesson ID %q (expected L-<n>)", maku.SafeText(pos[0]))}
	}
	repo, err := r.resolveLessonRepo(ctx, *repoFlag)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, makuTimeout)
	defer cancel()
	res, err := c.CodifyLesson(ctx, repo, num)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeRawJSON(r.Out, res.Raw())
	}
	_, err = fmt.Fprintln(r.Out, maku.SafeText(res.PullRequest.URL))
	return err
}

func (r Maku) learningAct(ctx context.Context, c maku.Client, action string, args []string) error {
	fs := flag.NewFlagSet("learning "+action, flag.ContinueOnError)
	repoFlag := fs.String("repo", "", "repository, owner/name (default: git origin remote)")
	asJSON := fs.Bool("json", false, "print the broker's JSON as is")
	pos, err := flags(fs, args)
	if err != nil || len(pos) != 1 {
		return &maku.ExitError{Code: 2, Err: fmt.Errorf("learning %s <L-n> [--repo owner/name] [--json]: %w", action, errors.Join(err, errors.New("one lesson ID (L-n)")))}
	}
	num, ok := lessons.ParseID(pos[0])
	if !ok {
		return &maku.ExitError{Code: 2, Err: fmt.Errorf("learning %s: invalid lesson ID %q (expected L-<n>)", action, maku.SafeText(pos[0]))}
	}
	repo, err := r.resolveLessonRepo(ctx, *repoFlag)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, makuTimeout)
	defer cancel()
	res, err := c.ActOnLesson(ctx, repo, num, action)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeRawJSON(r.Out, res.Raw())
	}
	_, err = fmt.Fprintf(r.Out, "%s (%s): %s\n",
		maku.SafeText(res.Lesson.ID),
		maku.SafeText(res.Lesson.State),
		maku.SafeText(res.Lesson.Text),
	)
	return err
}
