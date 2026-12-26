// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"golang.org/x/time/rate"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/ghidentity"
	"github.com/Smana/maku/internal/metrics"
	"github.com/Smana/maku/internal/repoaccess"
	"github.com/Smana/maku/internal/runrequest"
)

const slackNotMaintainer = "not_maintainer"

var slackActFactoryResults = []string{
	"stopped",
	"retried",
	"stepped_up",
	"no_deeper_workflow",
	"deeper_over_cap",
	"task_cap_holds",
	slackNotLinked,
	slackNotMaintainer,
	"not_running",
	"not_escalated",
	"unknown_task",
}

// TaskActor is the factory call a chat act makes for a linked chat user: one act carrying its proof
// word, which the factory records on the task. runrequest.Factory has it.
type TaskActor interface {
	ChatAct(ctx context.Context, a runrequest.ChatTaskAct, accessToken string) (runrequest.RetryResult, error)
}

// SlackActor is the act core behind /api/chat/{stops,retries,answers} and the loop's routes, for
// every chat provider; ChatProof has already named the caller and its workspace.
type SlackActor struct {
	Rooms     client.Reader
	Namespace string
	Identity  *ghidentity.Resolver
	Access    *repoaccess.Checker
	Tasks     TaskActor
	Metrics   *metrics.Set
	Logger    *slog.Logger

	mu     sync.Mutex
	limits map[string]*rate.Limiter // (team,user) -> 10/min, burst 5, per replica
}

func (a *SlackActor) allow(key string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return takeBounded(&a.limits, key, rate.Every(6*time.Second), 5, time.Now())
}

func (a *SlackActor) log() *slog.Logger {
	if a.Logger == nil {
		return slog.New(slog.DiscardHandler)
	}
	return a.Logger
}

func (a *SlackActor) failed(ctx context.Context, action, what string, err error) string {
	a.log().WarnContext(ctx, "slack "+action+" unreadable", "read", what, "err", err)
	return slackUnavailable
}

// actAs is a stop or a retry for a person already resolved to sub, sent to the factory on behalf
// of onBehalfOf with the App's token. proof is the route's proof word, which the factory records on
// the task.
func (a *SlackActor) actAs(ctx context.Context, s *Server, token, sub, onBehalfOf, action, task string, deeper bool, proof string) string {
	if a.Tasks == nil {
		return slackUnavailable
	}
	// Early standing check when the room (live or closed) names a repository; the factory re-resolves
	// the login and enforces maintainer + repository write + task phase as the authority (SI7, SI23).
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
					return a.failed(ctx, action, "closed room", cerr)
				}
				room = closed
			}
		default:
			return a.failed(ctx, action, "room", err)
		}
	}
	if room != nil {
		if room.Spec.Repository == "" || a.Identity == nil || a.Access == nil {
			return slackNotMaintainer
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
		writes, err := a.Access.CanWrite(rctx, room.Spec.Repository, login)
		switch {
		case err != nil:
			return slackLinkUnverified
		case !writes:
			return slackNotMaintainer
		}
	}

	r, err := a.Tasks.ChatAct(ctx, runrequest.ChatTaskAct{Kind: action, Task: task, OnBehalfOf: onBehalfOf,
		Deeper: deeper, Proof: proof}, token)
	if err != nil {
		var refused runrequest.ErrRefused
		if errors.As(err, &refused) {
			switch refused.Reason {
			case "not_linked":
				return slackNotLinked
			case "link_unverified", "access_unverified":
				return slackLinkUnverified
			case "not_a_maintainer", "repository_not_allowed":
				return slackNotMaintainer
			}
		}
		return a.failed(ctx, action, "factory", err)
	}
	if !slices.Contains(slackActFactoryResults, r.Result) {
		return a.failed(ctx, action, "factory result", errors.New(r.Result))
	}
	return r.Result
}
