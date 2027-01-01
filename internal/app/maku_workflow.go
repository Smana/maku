// SPDX-License-Identifier: Apache-2.0

package app

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/roomview"
)

// workflowShow is `maku workflow show`: offline, each setting of the workflows with where it comes from, the
// platform's config or Maku (WS1), or with --since only what changed in the settings that come from Maku (WS2).
func (r Maku) workflowShow(args []string) error {
	fs := flag.NewFlagSet("workflow show", flag.ContinueOnError)
	cfgPath := fs.String("config", "", "the factory's config file")
	since := fs.String("since", "", "the release you upgrade from, such as v0.67.0: print only what changed in the settings you take from Maku")
	pos, err := flags(fs, args)
	if err != nil {
		return err
	}
	if *cfgPath == "" {
		return errors.New("workflow show: --config is required, the factory's config file")
	}
	var name string
	if len(pos) > 0 && !strings.ContainsAny(pos[0], "./") { // a manifest's path has one of the two, or exists on disk
		if _, statErr := os.Stat(pos[0]); statErr != nil {
			name, pos = pos[0], pos[1:]
		}
	}
	cfg, err := loadServed(*cfgPath, pos)
	if err != nil {
		return fmt.Errorf("workflow show: %w", err)
	}
	names := cfg.WorkflowNames()
	if name != "" {
		if !slices.Contains(names, name) {
			return fmt.Errorf("workflow show: no workflow is called %q: %s", name, strings.Join(names, ", "))
		}
		names = []string{name}
	}
	if *since != "" {
		return r.workflowChanges(cfg, names, *since)
	}
	for _, name := range names {
		if warning := cfg.ReplacedWarning(name); warning != "" {
			_, _ = fmt.Fprintln(r.Err, "warning:", warning)
		}
	}
	w := tabwriter.NewWriter(r.Out, 0, 4, 3, ' ', 0) // buffered: Flush returns the write error
	for i, name := range names {
		if i > 0 {
			_, _ = fmt.Fprintln(w)
		}
		_, _ = fmt.Fprint(w, name)
		// As the catalogue says it: a task that no classifier rated is at standard, and a workflow's budget only raises that.
		if usd := cfg.Tiers[cfg.TaskTier(nil, name, "standard")].TaskUSD; usd > 0 {
			_, _ = fmt.Fprint(w, ", up to ", roomview.Dollars(usd))
		}
		_, _ = fmt.Fprintln(w)
		for _, s := range cfg.WorkflowSettings(name) {
			from := "yours"
			if s.Shipped {
				from = "shipped"
			}
			_, _ = fmt.Fprintf(w, "  %s\t%s%s%s\n", s.Key, s.Value, afterValue(s.Key), from)
		}
	}
	return w.Flush()
}

// workflowChanges prints what changed since a release in the settings the workflows called names take from Maku.
func (r Maku) workflowChanges(cfg *config.Config, names []string, since string) error {
	changes, err := cfg.ShippedChanges(since)
	if err != nil {
		return fmt.Errorf("workflow show: %w", err)
	}
	changes = slices.DeleteFunc(changes, func(ch config.ShippedChange) bool { return !slices.Contains(names, ch.Workflow) })
	if len(changes) == 0 {
		_, err := fmt.Fprintf(r.Out, "Nothing you take from the shipped workflows changed since %s.\n", since)
		return err
	}
	w := tabwriter.NewWriter(r.Out, 0, 4, 3, ' ', 0)
	for _, ch := range changes {
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s -> %s%sshipped, changed in %s\n", ch.Workflow, ch.Key, ch.From, ch.To, afterValue(ch.Key), ch.Release)
	}
	return w.Flush()
}

// afterValue ends a value's column, but a description's: a sentence there would push every other line's last column away.
func afterValue(key string) string {
	if key == "description" {
		return "   "
	}
	return "\t"
}
