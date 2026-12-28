// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"

	"github.com/Smana/maku/internal/maku"
)

const learningUsage = "usage: maku learning <teach|skills|skill> ..."

func (r Maku) learning(ctx context.Context, c maku.Client, args []string) error {
	if len(args) == 0 {
		h, _ := commandHelp([]string{"learning"})
		return &maku.ExitError{Code: 2, Err: fmt.Errorf("%s\n%s", learningUsage, h)}
	}
	verb, rest := args[0], args[1:]
	switch verb {
	case "teach":
		return r.learningTeach(ctx, c, rest)
	case "skills":
		return r.learningSkills(ctx, c, rest)
	case "skill":
		return r.learningSkill(ctx, c, rest)
	default:
		h, _ := commandHelp([]string{"learning"})
		return &maku.ExitError{Code: 2, Err: fmt.Errorf("learning: unknown subcommand %q\n%s", verb, h)}
	}
}

func (r Maku) learningTeach(ctx context.Context, c maku.Client, args []string) error {
	fs := flag.NewFlagSet("teach", flag.ContinueOnError)
	repoFlag := fs.String("repo", "", "repository, owner/name (default: git origin remote)")
	asJSON := fs.Bool("json", false, "print the broker's JSON as is")
	pos, err := flags(fs, args)
	if err != nil {
		return &maku.ExitError{Code: 2, Err: err}
	}
	text := strings.TrimSpace(strings.Join(pos, " "))
	if text == "" {
		return &maku.ExitError{Code: 2, Err: errors.New("teach <text>: the rule's text is required")}
	}
	repo, err := r.resolveRepo(ctx, *repoFlag)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, makuTimeout)
	defer cancel()
	res, err := c.ProposeRule(ctx, repo, text)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeRawJSON(r.Out, res.Raw())
	}
	out := maku.SafeText(res.Message)
	if res.URL != "" {
		out += "\n" + maku.SafeText(res.URL)
	}
	_, err = fmt.Fprintln(r.Out, out)
	return err
}
