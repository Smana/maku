// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"

	"github.com/Smana/maku/internal/humanapi"
	lclient "github.com/Smana/maku/internal/learning/client"
	"github.com/Smana/maku/internal/maku"
)

const learningUsage = `usage: maku learning <subcommand>
  list [--repo owner/name] [--status s] [--stage st] [--scope repository|personal] [--json]
  explain <lesson-id> --repo owner/name [--json]
  search <query> --repo owner/name [--json]
  dispute <lesson-id> --repo owner/name [--not-relevant-here] [--scope run|path|lesson] [--json]
  rollback <scope-key> --repo owner/name [--yes] [--json]`

func (r Maku) learning(ctx context.Context, c maku.Client, args []string) error {
	if len(args) == 0 {
		return errors.New(learningUsage)
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "list":
		fs := flag.NewFlagSet("learning list", flag.ContinueOnError)
		repo := fs.String("repo", "", "repository owner/name")
		status := fs.String("status", "", "lesson status filter")
		stage := fs.String("stage", "", "run stage filter")
		scope := fs.String("scope", "repository", "repository or personal")
		asJSON := fs.Bool("json", false, "machine-readable JSON output")
		if _, err := flags(fs, rest); err != nil {
			return err
		}
		res, err := c.LearningList(ctx, *repo, *status, *stage, *scope)
		if err != nil {
			return err
		}
		if *asJSON {
			return json.NewEncoder(r.Out).Encode(res)
		}
		_, _ = fmt.Fprintf(r.Out, "Repository: %s (mode: %s)\n", res.Repository, res.Mode)
		for _, cl := range res.Claims {
			_, _ = fmt.Fprintf(r.Out, "- [%s] %s (%s/%s): %s\n", cl.Status, cl.ID, cl.Kind, cl.Stage, cl.Lesson)
		}
		return nil

	case "explain":
		fs := flag.NewFlagSet("learning explain", flag.ContinueOnError)
		repo := fs.String("repo", "", "repository owner/name")
		asJSON := fs.Bool("json", false, "machine-readable JSON output")
		pos, err := flags(fs, rest)
		if err != nil || len(pos) != 1 || *repo == "" {
			return errors.New("usage: maku learning explain <lesson-id> --repo owner/name [--json]")
		}
		res, err := c.LearningExplain(ctx, *repo, pos[0])
		if err != nil {
			return err
		}
		if *asJSON {
			return json.NewEncoder(r.Out).Encode(res)
		}
		_, _ = fmt.Fprintf(r.Out, "%s [%s] (%s/%s)\n%s\n", res.Claim.ID, res.Claim.Status, res.Claim.Kind, res.Claim.Stage, res.Claim.Lesson)
		for _, ev := range res.Evidence {
			_, _ = fmt.Fprintf(r.Out, "  evidence %s (%s/%s): %s\n", ev.EpisodeID, ev.Relation, ev.ActorStanding, ev.Summary)
		}
		if res.Evaluation != nil {
			_, _ = fmt.Fprintf(r.Out, "  evaluation %s (%s): effect %.1f%% decision=%s\n",
				res.Evaluation.ID, res.Evaluation.Phase, res.Evaluation.EffectEstimate*100, res.Evaluation.Decision)
		}
		return nil

	case "search":
		fs := flag.NewFlagSet("learning search", flag.ContinueOnError)
		repo := fs.String("repo", "", "repository owner/name")
		asJSON := fs.Bool("json", false, "machine-readable JSON output")
		pos, err := flags(fs, rest)
		if err != nil || len(pos) != 1 || *repo == "" {
			return errors.New("usage: maku learning search <query> --repo owner/name [--json]")
		}
		res, err := c.LearningSearch(ctx, *repo, pos[0])
		if err != nil {
			return err
		}
		if *asJSON {
			return json.NewEncoder(r.Out).Encode(res)
		}
		for _, cl := range res.Claims {
			_, _ = fmt.Fprintf(r.Out, "- [%s] %s: %s\n", cl.Status, cl.ID, cl.Lesson)
		}
		return nil

	case "dispute":
		fs := flag.NewFlagSet("learning dispute", flag.ContinueOnError)
		repo := fs.String("repo", "", "repository owner/name")
		notRel := fs.Bool("not-relevant-here", false, "narrowest-scope exclusion only")
		scope := fs.String("scope", "run", "scope: run, path, or lesson")
		asJSON := fs.Bool("json", false, "machine-readable JSON output")
		pos, err := flags(fs, rest)
		if err != nil || len(pos) != 1 || *repo == "" {
			return errors.New("usage: maku learning dispute <lesson-id> --repo owner/name [--not-relevant-here] [--scope run|path|lesson] [--json]")
		}
		action := lclient.ActionStopLesson
		if *notRel {
			action = lclient.ActionNotRelevantHere
		}
		res, err := c.LearningAct(ctx, humanapi.LearningActionRequest{
			Action:     action,
			Repository: *repo,
			TargetID:   pos[0],
			Scope:      *scope,
			Severity:   "ambiguous",
		})
		if err != nil {
			return err
		}
		if *asJSON {
			return json.NewEncoder(r.Out).Encode(res)
		}
		_, _ = fmt.Fprintf(r.Out, "%s %s: %s (dispute %s)\n", res.Action, res.TargetID, res.ContainmentApplied, res.DisputeID)
		return nil

	case "rollback":
		fs := flag.NewFlagSet("learning rollback", flag.ContinueOnError)
		repo := fs.String("repo", "", "repository owner/name")
		yes := fs.Bool("yes", false, "confirm variant rollback")
		asJSON := fs.Bool("json", false, "machine-readable JSON output")
		pos, err := flags(fs, rest)
		if err != nil || len(pos) != 1 || *repo == "" {
			return errors.New("usage: maku learning rollback <scope-key> --repo owner/name --yes [--json]")
		}
		if !*yes {
			return errors.New("learning rollback requires --yes confirmation")
		}
		res, err := c.LearningAct(ctx, humanapi.LearningActionRequest{
			Action:     lclient.ActionRollbackAdaptation,
			Repository: *repo,
			TargetID:   pos[0],
			ScopeKey:   pos[0],
			Confirmed:  true,
		})
		if err != nil {
			return err
		}
		if *asJSON {
			return json.NewEncoder(r.Out).Encode(res)
		}
		_, _ = fmt.Fprintf(r.Out, "rolled back %s: %s (dispute %s)\n", res.TargetID, res.ContainmentApplied, res.DisputeID)
		return nil

	default:
		return errors.New(learningUsage)
	}
}
