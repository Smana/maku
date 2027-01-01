// SPDX-License-Identifier: Apache-2.0

package project

import (
	"context"
	"fmt"
	"strings"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
)

// changeTries is how often Change writes before it gives up: a pass writes a project once a minute.
const changeTries = 5

// Change applies change to pr's status and writes it. When someone else wrote the project meanwhile, it reads it
// again and applies change to that: the poller's mirror and the record the factory's API writes share one object,
// and neither loses the other's. A change that changes nothing writes nothing. An error of change is returned as
// it is, and nothing is written.
func Change(ctx context.Context, c client.Client, pr *v1alpha1.Project, change func(*v1alpha1.Project) error) error {
	for try := 1; ; try++ {
		before := pr.Status.DeepCopy()
		if err := change(pr); err != nil {
			return err
		}
		if apiequality.Semantic.DeepEqual(*before, pr.Status) {
			return nil
		}
		err := c.Status().Update(ctx, pr)
		if err == nil || !apierrors.IsConflict(err) || try == changeTries {
			return err
		}
		var fresh v1alpha1.Project // never read over the old one: a field the server left out would stay
		if err := c.Get(ctx, client.ObjectKeyFromObject(pr), &fresh); err != nil {
			return fmt.Errorf("read the project again: %w", err)
		}
		*pr = fresh
	}
}

// ceiling is the most a task on an issue of repository with these labels may spend, in micro-dollars: under the
// workflow a label names, else its repository's. A label its workflow refuses at triage changes what the task
// gets, never what its project may spend.
func ceiling(cfg *config.Config, repository string, labels []string) int64 {
	rc := cfg.RepositoryFor(repository)
	workflow := rc.DefaultWorkflow()
	for _, l := range labels {
		if name, ok := strings.CutPrefix(strings.ToLower(l), "workflow:"); ok && cfg.IsWorkflow(name) {
			workflow = name
		}
	}
	return config.MicroUSD(cfg.Tiers[cfg.TaskTier(rc, workflow, "standard")].TaskUSD)
}
