// SPDX-License-Identifier: Apache-2.0

package slackapp

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Smana/maku/internal/humanapi"
	lclient "github.com/Smana/maku/internal/learning/client"
)

// LearningActionClient posts closed learning actions through the broker's /api/learning/actions
// endpoint so Slack, Web, CLI, and MCP produce identical IDs and resulting state (PR 6 Task 12).
type LearningActionClient interface {
	LearningAct(ctx context.Context, req humanapi.LearningActionRequest) (humanapi.LearningActionResponse, error)
}

// LearningSlackAction is one structured button/slash action triggered from Slack.
type LearningSlackAction struct {
	Action              string
	Repository          string
	TargetID            string
	ScopeKey            string
	OriginalDisputeID   string
	SlackTeamUser       string // "T.../U..."
	Confirmed           bool
	BrokerVerifiedProof bool
}

// DispatchLearningAction validates closed action & confirmation rules and forwards to the broker.
// Natural-language claim editing is never accepted.
func DispatchLearningAction(ctx context.Context, cl LearningActionClient, in LearningSlackAction) (humanapi.LearningActionResponse, error) {
	if cl == nil {
		return humanapi.LearningActionResponse{}, errors.New("slackapp: learning client is nil")
	}
	if in.SlackTeamUser == "" {
		return humanapi.LearningActionResponse{}, errors.New("slackapp: linked Slack user is required")
	}
	switch in.Action {
	case lclient.ActionNotRelevantHere, lclient.ActionStopLesson, lclient.ActionRollbackAdaptation,
		lclient.ActionPauseLearning, lclient.ActionUndoDispute, lclient.ActionResumeLearning:
	default:
		return humanapi.LearningActionResponse{}, fmt.Errorf("slackapp: unsupported learning action %q", in.Action)
	}
	if (in.Action == lclient.ActionPauseLearning || in.Action == lclient.ActionRollbackAdaptation) && !in.Confirmed {
		return humanapi.LearningActionResponse{}, errors.New("slackapp: structured confirmation required")
	}
	return cl.LearningAct(ctx, humanapi.LearningActionRequest{
		Action:              in.Action,
		Repository:          in.Repository,
		TargetID:            in.TargetID,
		ScopeKey:            in.ScopeKey,
		Scope:               "run",
		OriginalDisputeID:   in.OriginalDisputeID,
		Confirmed:           in.Confirmed,
		OnBehalfOf:          "slack:" + in.SlackTeamUser,
		BrokerVerifiedProof: in.BrokerVerifiedProof,
	})
}

// FormatLearningExplainCard renders a bounded, sanitized Slack provenance summary carrying the
// exact same lesson, evidence, and evaluation IDs shown in Web and CLI (no chain-of-thought).
func FormatLearningExplainCard(res humanapi.LearningExplainResponse, baseURL string) string {
	var lines []string
	c := res.Claim
	lines = append(lines, fmt.Sprintf("*Lesson %s* (`%s` · `%s` · `%s`)", c.ID, c.Status, c.Kind, c.Stage))
	lines = append(lines, slackText(c.Lesson))
	if len(res.Evidence) > 0 {
		epIDs := make([]string, 0, len(res.Evidence))
		for _, e := range res.Evidence {
			epIDs = append(epIDs, e.EpisodeID)
		}
		lines = append(lines, fmt.Sprintf("Evidence: %s", strings.Join(epIDs, ", ")))
	}
	if res.Evaluation != nil {
		lines = append(lines, fmt.Sprintf("Evaluation %s (%s): effect %.1f%%, decision `%s`",
			res.Evaluation.ID, res.Evaluation.Phase, res.Evaluation.EffectEstimate*100, res.Evaluation.Decision))
	}
	if baseURL != "" {
		lines = append(lines, fmt.Sprintf("Inspect: %s/learning?repo=%s", strings.TrimRight(baseURL, "/"), c.Repository))
	}
	return capLines(lines)
}

// LearningWeeklyDigest aggregates ONLY high-signal weekly learning events. Per-memory reflection
// activity is deliberately omitted so Slack never becomes a noisy learning feed (Task 12 step 3).
type LearningWeeklyDigest struct {
	Repository                string
	Window                    string
	Promotions                []string // e.g. "eval_1: charts/implementer -> sha256:abc"
	Rollbacks                 []string
	BreakerTransitions        []string
	ConsequentialDisputes     []string
	MaterialValueBenefitDelta float64 // non-zero material rescue delta
	MaterialSpendUSD          float64 // material spend threshold >= $1.00
}

// FormatLearningWeeklyDigest formats a selective weekly digest. Returns ("", false) on an empty
// week so nothing is posted to Slack.
func FormatLearningWeeklyDigest(d LearningWeeklyDigest) (string, bool) {
	hasMaterialValue := d.MaterialValueBenefitDelta >= 0.05 || d.MaterialValueBenefitDelta <= -0.05 || d.MaterialSpendUSD >= 1.0
	if len(d.Promotions) == 0 && len(d.Rollbacks) == 0 && len(d.BreakerTransitions) == 0 &&
		len(d.ConsequentialDisputes) == 0 && !hasMaterialValue {
		return "", false
	}
	win := d.Window
	if win == "" {
		win = digestWindow
	}
	lines := []string{fmt.Sprintf("Weekly learning digest for %s (%s):", slackText(d.Repository), win)}
	for _, p := range d.Promotions {
		lines = append(lines, "• Promoted: "+slackText(p))
	}
	for _, rb := range d.Rollbacks {
		lines = append(lines, "• Rolled back: "+slackText(rb))
	}
	for _, br := range d.BreakerTransitions {
		lines = append(lines, "• Circuit breaker: "+slackText(br))
	}
	for _, dp := range d.ConsequentialDisputes {
		lines = append(lines, "• Unresolved dispute: "+slackText(dp))
	}
	if hasMaterialValue {
		lines = append(lines, fmt.Sprintf("• Value / spend (separate axes): rescue delta %+.1f%% · learning spend $%.2f",
			d.MaterialValueBenefitDelta*100, d.MaterialSpendUSD))
	}
	return capLines(lines), true
}
