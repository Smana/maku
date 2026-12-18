// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/mergepolicy"
	"github.com/Smana/maku/internal/factory/policyview"
	makucli "github.com/Smana/maku/internal/maku"
)

const policyInitPrePushHook = "maku policy check --committed"

var (
	policyInitCatalog = []string{"docs-links", "docs", "deps-patch"}
	policyInitNameRE  = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,38}[a-z0-9])?$`)
)

// patternList is a repeatable --files flag.
type patternList []string

func (p *patternList) String() string     { return strings.Join(*p, ",") }
func (p *patternList) Set(v string) error { *p = append(*p, v); return nil }

type policyInitResult struct {
	Repository  string               `json:"repository,omitempty"`
	Factory     string               `json:"factory"`
	Binding     config.Binding       `json:"binding"`
	YAML        string               `json:"yaml"`
	Backtest    *policyview.Backtest `json:"backtest,omitempty"`
	Summary     string               `json:"summary,omitempty"`
	PrePushHook string               `json:"prePushHook"`
}

// policyInit is `maku policy init`: prints one shadow binding from a catalogue policy or a
// --name/--files skeleton and replays it against recent pull requests via the broker's binding
// backtest. It never commits, pushes, or applies.
func (r Maku) policyInit(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("policy init", flag.ContinueOnError)
	repoFlag := fs.String("repo", "", "repository, owner/name (default: git origin remote)")
	from := fs.String("from", "", "catalogue policy: docs-links, docs or deps-patch")
	name := fs.String("name", "", "policy name for a custom --files skeleton")
	var files patternList
	fs.Var(&files, "files", "RE2 path pattern (^...$) for a custom skeleton; repeatable")
	asJSON := fs.Bool("json", false, "print JSON")
	pos, err := flags(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 0 {
		return errors.New("policy init takes no positional arguments")
	}

	binding, err := buildInitBinding(*from, *name, files)
	if err != nil {
		return err
	}

	repo, err := r.optionalPolicyRepo(ctx, *repoFlag)
	if err != nil {
		return err
	}

	factoryName := "factory"
	var bt *policyview.Backtest
	var summary string
	if repo != "" {
		if client, cerr := r.policyClient(ctx); cerr == nil {
			if rep, rerr := client.PolicyRepository(ctx, repo); rerr == nil && rep.Factory != "" {
				factoryName = rep.Factory
			}
			got, berr := client.PolicyBacktestBindings(ctx, repo, []config.Binding{binding}, "30d")
			if berr != nil {
				_, _ = fmt.Fprintf(r.Err, "maku: backtest unavailable (%v)\n", berr)
			} else {
				bt = &got
				if got.Valid {
					summary = fmt.Sprintf("would have held on %d of %d recent pull requests", got.Counts.Matched, got.Counts.Considered)
				} else if len(got.Errors) > 0 {
					_, _ = fmt.Fprintf(r.Err, "maku: backtest invalid: %s\n", strings.Join(got.Errors, "; "))
				}
			}
		}
	}

	raw, err := mergepolicy.Marshal(&mergepolicy.File{
		Factory:       factoryName,
		MergePolicies: []config.Binding{binding},
	})
	if err != nil {
		return err
	}

	if *asJSON {
		return writePolicyJSON(r.Out, policyInitResult{
			Repository:  repo,
			Factory:     factoryName,
			Binding:     binding,
			YAML:        string(raw),
			Backtest:    bt,
			Summary:     summary,
			PrePushHook: policyInitPrePushHook,
		})
	}

	if _, err := r.Out.Write(raw); err != nil {
		return err
	}
	if summary != "" {
		if _, err := fmt.Fprintf(r.Out, "# Backtest (%s): %s.\n", repo, summary); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintf(r.Out, "# Pre-push hook: %s\n", policyInitPrePushHook)
	return err
}

func buildInitBinding(from, name string, files []string) (config.Binding, error) {
	from = strings.TrimSpace(from)
	name = strings.TrimSpace(name)
	if from != "" && (name != "" || len(files) > 0) {
		return config.Binding{}, errors.New("policy init: use either --from or --name with --files, not both")
	}
	if from != "" {
		if !slices.Contains(policyInitCatalog, from) {
			return config.Binding{}, fmt.Errorf("policy init: unknown catalogue policy %q (choose one of %s)", from, strings.Join(policyInitCatalog, ", "))
		}
		return config.Binding{Name: from, Mode: config.ModeShadow}, nil
	}
	if name == "" {
		return config.Binding{}, errors.New("policy init: pass --from docs-links|docs|deps-patch or --name NAME --files RE")
	}
	if !policyInitNameRE.MatchString(name) {
		return config.Binding{}, fmt.Errorf("policy init: %q is not a valid policy name", name)
	}
	if len(files) == 0 {
		return config.Binding{}, errors.New("policy init: --files is required with --name")
	}
	for _, pat := range files {
		if !strings.HasPrefix(pat, "^") || !strings.HasSuffix(pat, "$") {
			return config.Binding{}, fmt.Errorf("policy init: --files pattern %q must be anchored (^...$)", pat)
		}
		if _, err := regexp.Compile(pat); err != nil {
			return config.Binding{}, fmt.Errorf("policy init: invalid --files pattern %q: %w", pat, err)
		}
	}
	return config.Binding{
		Name:         name,
		Mode:         config.ModeShadow,
		AllowedFiles: slices.Clone(files),
	}, nil
}

func (r Maku) optionalPolicyRepo(ctx context.Context, flagRepo string) (string, error) {
	repo := strings.TrimSpace(flagRepo)
	if repo != "" {
		if !makucli.ValidRepository(repo) {
			return "", fmt.Errorf("policy init: invalid --repo %q (expected owner/name)", makucli.SafeText(repo))
		}
		return repo, nil
	}
	dir := r.Cwd
	if dir == "" {
		dir = "."
	}
	out, err := makucli.RunGit(ctx, dir, "remote", "get-url", "origin")
	if err == nil {
		if parsed := makucli.RepositoryFromRemote(out); parsed != "" {
			return parsed, nil
		}
	}
	return "", nil
}
