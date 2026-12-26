// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"errors"
	"slices"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/ghidentity"
	"github.com/Smana/maku/internal/runrequest"
)

const (
	slackNotAllowed    = "not_allowed"
	slackAnswerMaxText = 2 << 10
)

var slackAnswerFactoryResults = []string{
	"answered_restarted",
	"answered",
	slackNotLinked,
	slackNotAllowed,
	"no_question",
	"unknown_task",
}

// answerAs is an answer for a person already resolved to sub, sent to the factory on behalf of
// onBehalfOf with the App's token. proof is as actAs's.
func (a *SlackActor) answerAs(ctx context.Context, s *Server, token, sub, onBehalfOf, task, text, proof string) string {
	if a.Tasks == nil {
		return slackUnavailable
	}
	var room *v1alpha1.Room
	if a.Rooms != nil {
		r := &v1alpha1.Room{}
		err := a.Rooms.Get(ctx, client.ObjectKey{Namespace: a.Namespace, Name: task}, r)
		switch {
		case err == nil:
			room = r
		case apierrors.IsNotFound(err):
			if s != nil {
				closed, cerr := s.closedRoom(ctx, task)
				if cerr != nil {
					return a.failed(ctx, "answer", "closed room", cerr)
				}
				room = closed
			}
		default:
			return a.failed(ctx, "answer", "room", err)
		}
	}
	if room != nil {
		if room.Spec.Repository == "" || a.Identity == nil {
			return slackNotAllowed
		}
		rctx, cancel := context.WithTimeout(ctx, accessWait)
		defer cancel()
		login, err := a.Identity.Login(rctx, sub, room.Spec.Repository)
		switch {
		case errors.Is(err, ghidentity.ErrInactive):
			return slackNotLinked
		case err != nil:
			return slackLinkUnverified
		case login == "":
			return slackNotLinked
		}
	}

	r, err := a.Tasks.ChatAct(ctx, runrequest.ChatTaskAct{Kind: "answer", Task: task, OnBehalfOf: onBehalfOf,
		Text: text, Proof: proof}, token)
	if err != nil {
		var refused runrequest.ErrRefused
		if errors.As(err, &refused) {
			switch refused.Reason {
			case "not_linked":
				return slackNotLinked
			case "link_unverified", "access_unverified":
				return slackLinkUnverified
			case "not_a_maintainer", "repository_not_allowed":
				return slackNotAllowed
			case "invalid_draft", "invalid_decisions":
				return refused.Reason
			}
		}
		return a.failed(ctx, "answer", "factory", err)
	}
	res := r.Result
	if !slices.Contains(slackAnswerFactoryResults, res) {
		return a.failed(ctx, "answer", "factory result", errors.New(res))
	}
	if (res == "answered" || res == "answered_restarted") && s != nil && s.Actor != nil {
		s.Actor.RecordAnswer(ctx, task, "human:"+sub, "slack-"+runrequest.NewID(), SourceSlack)
	}
	return res
}
