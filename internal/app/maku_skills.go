// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/Smana/maku/internal/maku"
)

func (r Maku) resolveRepo(ctx context.Context, flagRepo string) (string, error) {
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

func (r Maku) learningSkills(ctx context.Context, c maku.Client, args []string) error {
	fs := flag.NewFlagSet("skills", flag.ContinueOnError)
	repoFlag := fs.String("repo", "", "repository, owner/name (default: git origin remote)")
	asJSON := fs.Bool("json", false, "print the broker's JSON as is")
	pos, err := flags(fs, args)
	if err != nil || len(pos) != 0 {
		return &maku.ExitError{Code: 2, Err: fmt.Errorf("skills [--repo owner/name] [--json]: %w", errors.Join(err, errors.New("no arguments")))}
	}
	repo, err := r.resolveRepo(ctx, *repoFlag)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, makuTimeout)
	defer cancel()
	l, err := c.ListSkills(ctx, repo)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeRawJSON(r.Out, l.Raw())
	}
	if !l.Enabled {
		_, err := fmt.Fprintln(r.Out, "Skills need the factory: ask an operator to set the broker's factoryURL.")
		return err
	}
	if len(l.Skills) == 0 {
		_, err := fmt.Fprintf(r.Out, "No run skills in %s. Add one under .agents/skills/ with maku-roles in its SKILL.md metadata.\n", maku.SafeText(repo))
		return err
	}
	tw := tabwriter.NewWriter(r.Out, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "SKILL\tSTATE\tOFFERED\tLOADED\tLAST LOAD\tFLAG\t")
	for _, s := range l.Skills {
		state := s.State
		switch s.State {
		case "stopped":
			state = "stopped by " + maku.OneLine(s.StoppedBy) + ": " + maku.OneLine(s.StopReason)
		case "refused":
			state = "refused: " + maku.OneLine(s.Refusal)
		}
		last := "never"
		if s.LastLoad != nil {
			last = s.LastLoad.Format(time.DateOnly)
		}
		flagText := ""
		if s.NeverLoaded { // its own column: a stopped or refused skill keeps the flag
			flagText = "never loaded"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\toffered %d\tloaded %d\t%s\t%s\t\n",
			maku.OneLine(s.Name), maku.OneLine(state), s.Offered, s.Loaded, last, flagText)
	}
	return tw.Flush()
}

func (r Maku) learningSkill(ctx context.Context, c maku.Client, args []string) error {
	fs := flag.NewFlagSet("skill", flag.ContinueOnError)
	repoFlag := fs.String("repo", "", "repository, owner/name (default: git origin remote)")
	reason := fs.String("reason", "", "why the skill is stopped (required for stop)")
	asJSON := fs.Bool("json", false, "print the broker's JSON as is")
	pos, err := flags(fs, args)
	usage := "skill <name> [stop --reason R | resume] [--repo owner/name] [--json]"
	if err != nil || len(pos) < 1 || len(pos) > 2 {
		return &maku.ExitError{Code: 2, Err: fmt.Errorf("%s: %w", usage, errors.Join(err, errors.New("one skill name and an optional stop or resume")))}
	}
	name, action := pos[0], ""
	if len(pos) == 2 {
		action = pos[1]
	}
	if action != "" && action != "stop" && action != "resume" {
		return &maku.ExitError{Code: 2, Err: fmt.Errorf("%s: unknown action %q", usage, maku.SafeText(action))}
	}
	if action == "stop" && *reason == "" {
		return &maku.ExitError{Code: 2, Err: fmt.Errorf("%s: stop needs --reason, shown to everyone who sees the skill stopped", usage)}
	}
	repo, err := r.resolveRepo(ctx, *repoFlag)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, makuTimeout)
	defer cancel()
	var raw json.RawMessage
	if action == "" {
		raw, err = c.GetSkill(ctx, repo, name)
	} else {
		raw, err = c.ActOnSkill(ctx, repo, name, action, *reason)
	}
	if err != nil {
		return err
	}
	if *asJSON {
		return writeRawJSON(r.Out, raw)
	}
	if action != "" {
		var out struct {
			Skill struct {
				Name  string `json:"name"`
				State string `json:"state"`
			} `json:"skill"`
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			return fmt.Errorf("skill %s: %w", action, err)
		}
		_, err := fmt.Fprintf(r.Out, "%s %s\n", maku.SafeText(out.Skill.Name), maku.SafeText(out.Skill.State))
		return err
	}
	var d struct {
		Skill   maku.SkillItem `json:"skill"`
		Text    string         `json:"text"`
		History []struct {
			Action string    `json:"action"`
			Actor  string    `json:"actor"`
			Reason string    `json:"reason"`
			At     time.Time `json:"at"`
		} `json:"history"`
		Links struct {
			File string `json:"file"`
		} `json:"links"`
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		return fmt.Errorf("skill: %w", err)
	}
	sk := d.Skill
	out := fmt.Sprintf("%s (%s): %s\noffered %d · loaded %d\n", maku.OneLine(sk.Name), maku.OneLine(sk.State), maku.OneLine(sk.Description), sk.Offered, sk.Loaded)
	switch sk.State {
	case "stopped":
		out += fmt.Sprintf("stopped by %s: %s\n", maku.OneLine(sk.StoppedBy), maku.OneLine(sk.StopReason))
	case "refused":
		out += fmt.Sprintf("refused: %s\n", maku.OneLine(sk.Refusal))
	}
	out += maku.SafeText(d.Links.File) + "\n"
	if len(sk.Files) > 0 {
		out += "\nfiles:\n"
		for _, f := range sk.Files {
			out += fmt.Sprintf("  %s (%d bytes)\n", maku.OneLine(f.Path), f.Size)
		}
	}
	if len(d.History) > 0 {
		out += "\nstop history:\n"
		for _, h := range d.History {
			out += fmt.Sprintf("  %s %s by %s", h.At.Format(time.DateOnly), maku.OneLine(h.Action), maku.OneLine(h.Actor))
			if reason := maku.OneLine(h.Reason); reason != "" {
				out += ": " + reason
			}
			out += "\n"
		}
	}
	_, err = fmt.Fprintf(r.Out, "%s\n%s\n", out, maku.SafeText(d.Text))
	return err
}
