// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/roomview"
	"github.com/Smana/maku/internal/summary"
)

// blockResult is an everyday tool's three-part MCP result: a Markdown block for the developer
// (audience: ["user"]), an optional one-sentence instruction for the agent (audience: ["assistant"]),
// and structuredContent.
type blockResult struct {
	state   roomview.BlockState
	block   string
	agent   string
	data    any
	isError bool
}

// otherWaitingCount returns how many other tasks are currently waiting on p, excluding excludeRoom.
// A failure to count returns 0 so the footer never fails a tool call (Speak human D12).
func (s *Server) otherWaitingCount(ctx context.Context, p authn.Principal, excludeRoom string) int {
	if !s.Needs || p.Sponsored {
		return 0
	}
	res, err := s.needsScan(ctx, p, needsFilter{})
	if err != nil {
		return 0
	}
	n := 0
	for _, it := range res.items {
		if it.Room != excludeRoom {
			n++
		}
	}
	return n
}

// taskBlock builds the developer Markdown block and optional assistant instruction for a taskEnvelope.
// cond is non-empty when called from wait (condEnded, condPROpened, condNeedsYou).
func (s *Server) taskBlock(ctx context.Context, p authn.Principal, env taskEnvelope, cond string) (roomview.BlockState, string, string) {
	in := roomview.BlockIn{
		Author:       env.Author,
		TeamComments: env.TeamComments,
		Repo:         env.sum.Status.Repository,
		PageURL:      env.URL,
		Waiting:      s.otherWaitingCount(ctx, p, env.Room),
	}
	if env.sum.Status.Issue != nil {
		in.Issue = env.sum.Status.Issue.Number
		in.Title = env.sum.Status.Issue.Title
	}
	if in.Title == "" && in.Issue == 0 {
		in.Title = "Task " + env.Room
	}
	if env.sum.Status.PR != nil && envelope.GitHubURL(env.sum.Status.PR.URL) {
		in.PRURL = env.sum.Status.PR.URL
	}
	if len(env.Runs) > 0 && !env.Runs[0].StartedAt.IsZero() {
		if d := s.now().Sub(env.Runs[0].StartedAt); d > 0 {
			in.Elapsed = d
		}
	}
	if env.sum.Status.Spend != nil && env.sum.Status.Spend.UsedMicroUSD > 0 {
		in.MicroUSD = env.sum.Status.Spend.UsedMicroUSD
	}

	var agent string
	phase := env.sum.Status.Phase
	coarse := env.sum.Status.State
	switch {
	case cond == condEnded || coarse == summary.StateDone || coarse == summary.StateFailed || phase == "Done" || phase == "Failed" || phase == "Closed":
		in.State = roomview.BlockFinished
		switch {
		case phase == "Done" && env.sum.Status.PR != nil && env.sum.Status.PR.Number > 0:
			in.Outcome = "merged"
		case phase == "Closed" || env.sum.Status.ReasonCode == "cancelled" || env.sum.Status.ReasonCode == "stopped":
			in.Outcome = "stopped"
		case coarse == summary.StateFailed || phase == "Failed":
			in.Outcome = "failed"
		default:
			in.Outcome = "finished"
		}
		if cond != "" {
			agent = "Tell the developer how the task ended."
		}
	case cond == condMentioned:
		in.State = roomview.BlockNeedsYou
		in.Status = "Mentioned in Team"
		in.Need = &summary.Need{Kind: summary.NeedMention, What: "you were mentioned in Team"}
		in.Next = "open the Team tab on the task page to reply."
		agent = "Tell the developer they were mentioned in Team and show the task page link; never reply into Team for them."
	case env.Question != nil:
		in.State = roomview.BlockNeedsYou
		in.Status = "Waiting on your answer"
		in.Need = &summary.Need{Kind: "question", What: env.Question.Text}
		in.Next = "answer here, or on the task page."
		agent = "Call answer with this task; its form shows the question."
	case len(env.NeedsYou) > 0:
		in.State = roomview.BlockNeedsYou
		need := env.NeedsYou[0]
		in.Need = &need
		switch need.Kind {
		case "approval":
			in.Next = "decide this approval on the task page."
			agent = "Show the developer the task page link: approvals stay on the task page."
		case "question":
			in.Status = "Waiting on your answer"
			in.Next = "answer here, or on the task page."
			agent = "Call answer with this task; its form shows the question."
		default:
			in.Next = "review on the task page."
		}
	case cond == condPROpened || (env.sum.Status.PR != nil && env.sum.Status.PR.Number > 0):
		in.State = roomview.BlockPROpened
		in.Next = "review the pull request when ready."
	case env.sum.Status.WaitsFor != nil, phase == "Triaged" && env.sum.Status.Next != "": // nobody works on it yet
		in.State = roomview.BlockRunning
		in.Status, in.Next = summary.StatusOf(env.sum, s.now()).Words, env.sum.Status.Next+"."
	default:
		in.State = roomview.BlockRunning
		if phase != "" {
			in.Status = phase
		}
		in.Next = "Maku is working on it. You are asked only if it needs you."
	}
	return in.State, roomview.Block(in), agent
}
