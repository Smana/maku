// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/meaning"
	"github.com/Smana/maku/internal/factory/narrate"
	"github.com/Smana/maku/internal/factory/policyview"
	"github.com/Smana/maku/internal/factory/reasons"
	makucli "github.com/Smana/maku/internal/maku"
)

func (r Maku) policyOnline(ctx context.Context, verb string, args []string) error {
	fs := flag.NewFlagSet("policy "+verb, flag.ContinueOnError)
	repository := fs.String("repository", "", "owner/name")
	since := fs.String("since", "", "merged since a YYYY-MM-DD or RFC3339 date")
	output := fs.String("output", "", "json")
	exception := fs.String("exception", "", "promote under this approved exception's minimum")
	reason := fs.String("reason", "", "why the merge was wrong, posted on the pull request")
	pos, err := flags(fs, args)
	if err != nil {
		return err
	}
	client, err := r.policyClient(ctx)
	if err != nil {
		return err
	}
	switch verb {
	case "list":
		if *repository == "" || len(pos) != 0 {
			return errors.New("policy list needs --repository owner/name")
		}
		recent, err := client.PolicyRecent(ctx, *repository, *since)
		if err != nil {
			return err
		}
		// Each policy first (correctness signals CS7): what checks it and how far it is. A broker
		// that cannot answer leaves the decisions alone, as before.
		rep, rerr := client.PolicyRepository(ctx, *repository)
		if rerr != nil {
			_, _ = fmt.Fprintf(r.Err, "maku: the policies of %s are unavailable (%v): only the decisions follow\n", *repository, rerr)
		}
		rows := policyRows(rep)
		if *output == "json" {
			return writePolicyJSON(r.Out, struct {
				policyview.Recent
				Policies []policyRow `json:"policies,omitempty"`
			}{recent, rows})
		}
		if len(rows) > 0 {
			if err := printPolicies(r.Out, rows); err != nil {
				return err
			}
			_, _ = fmt.Fprintln(r.Out)
		}
		return printRecent(r.Out, recent)
	case "explain":
		if *repository == "" && len(pos) == 2 {
			return r.explainPolicy(ctx, client, pos[0], pos[1], *output)
		}
		if *repository != "" || len(pos) != 1 {
			return errors.New("policy explain takes owner/name#PR, or owner/name and a policy name")
		}
		repo, pr, err := policyPR(verb, pos[0])
		if err != nil {
			return err
		}
		timeline, err := client.PolicyTimeline(ctx, repo, pr)
		if err != nil {
			return err
		}
		if *output == "json" {
			return writePolicyJSON(r.Out, timeline)
		}
		return printTimeline(r.Out, timeline)
	case "backtest":
		if *repository == "" || len(pos) != 1 {
			return errors.New("policy backtest takes a policy file and --repository owner/name")
		}
		raw, err := os.ReadFile(filepath.Clean(pos[0]))
		if err != nil {
			return err
		}
		bt, err := client.PolicyBacktest(ctx, *repository, string(raw), *since)
		if err != nil {
			return err
		}
		if *output == "json" {
			return writePolicyJSON(r.Out, bt)
		}
		return printBacktest(r.Out, bt)
	case "promote":
		if *repository == "" || len(pos) != 1 {
			return errors.New("policy promote takes a policy name and --repository owner/name")
		}
		reply, err := client.PolicyPromote(ctx, *repository, pos[0], *exception)
		if err != nil {
			return promoteRefusal(err)
		}
		if *output == "json" {
			return writePolicyJSON(r.Out, reply)
		}
		// Only the link or the broker's own command reach the terminal, on one line: never a pull
		// request's text.
		if reply.Promotion.PullRequestURL != "" {
			_, err = fmt.Fprintln(r.Out, oneLine(reply.Promotion.PullRequestURL))
		} else {
			_, err = fmt.Fprintln(r.Out, oneLine(reply.Command))
		}
		return err
	case "drill":
		if *repository != "" || len(pos) != 1 {
			return errors.New("policy drill takes owner/name#PR")
		}
		repo, pr, err := policyPR(verb, pos[0])
		if err != nil {
			return err
		}
		result, err := client.PolicyDrill(ctx, repo, pr)
		if err != nil {
			return err
		}
		if *output == "json" {
			return writePolicyJSON(r.Out, result)
		}
		_, err = fmt.Fprintln(r.Out, result.URL)
		return err
	case "wrong":
		if *repository != "" || len(pos) != 1 || strings.TrimSpace(*reason) == "" {
			return errors.New("policy wrong takes owner/name#PR and --reason")
		}
		repo, pr, err := policyPR(verb, pos[0])
		if err != nil {
			return err
		}
		if refusal := narrate.ReasonRefusal(*reason); refusal != "" {
			return errors.New("policy wrong: " + makucli.Explain(refusal))
		}
		result, err := client.PolicyWrong(ctx, repo, pr, *reason)
		if err != nil {
			return err
		}
		if *output == "json" {
			return writePolicyJSON(r.Out, result)
		}
		_, err = fmt.Fprintln(r.Out, oneLine(result.URL))
		return err
	}
	return fmt.Errorf("policy: unknown online verb %q", verb)
}

func (r Maku) policyClient(_ context.Context) (makucli.Client, error) {
	var cfg makucli.Config
	if err := makucli.LoadJSON(filepath.Join(r.Dir, "config.json"), &cfg); err != nil {
		return makucli.Client{}, errors.New("not configured: run maku configure --url https://rooms.<your private domain>")
	}
	if err := cfg.Validate(); err != nil {
		return makucli.Client{}, fmt.Errorf("maku config: %w", err)
	}
	tokPath := filepath.Join(r.Dir, "token.json")
	return makucli.Client{URL: cfg.URL, HC: r.HC, Stream: r.Stream, Issuer: cfg.Issuer, Err: r.Err,
		Token: func(ctx context.Context) (string, error) { return makucli.Token(ctx, r.HC, cfg, tokPath) }}, nil
}

func policyPR(verb, value string) (string, int, error) {
	repo, raw, ok := strings.Cut(value, "#")
	parts := strings.Split(repo, "/")
	n, err := strconv.Atoi(raw)
	if !ok || len(parts) != 2 || parts[0] == "" || parts[1] == "" || err != nil || n < 1 {
		return "", 0, fmt.Errorf("policy %s: %q is not owner/name#PR", verb, value)
	}
	return repo, n, nil
}

func writePolicyJSON(out interface{ Write([]byte) (int, error) }, value any) error {
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

func printRecent(out interface{ Write([]byte) (int, error) }, recent policyview.Recent) error {
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "PR\tOUTCOME\tPOLICY\tMEASUREMENT\tDECIDED")
	for _, d := range recent.Decisions {
		_, _ = fmt.Fprintf(w, "#%d\t%s\t%s\t%s\t%s\n", d.PullRequest, d.Outcome+":"+d.Reason, d.Policy, recentMeasurement(d.Rows), d.At.Format("2006-01-02 15:04 UTC"))
	}
	for _, n := range recent.Unread {
		_, _ = fmt.Fprintf(w, "#%d\tunread\t-\tsome of its comments cannot be read\t-\n", n)
	}
	return w.Flush()
}

func recentMeasurement(rows policyview.DecisionRows) string {
	if !rows.Counted {
		return "not read"
	}
	return fmt.Sprintf("%d/%d files, %d/%d lines", rows.Files, rows.MaxFiles, rows.Lines, rows.MaxLines)
}

func printTimeline(out interface{ Write([]byte) (int, error) }, timeline policyview.Timeline) error {
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "WHEN\tHEAD\tPOLICY\tDECISION\tDETAIL")
	for _, url := range timeline.Unread {
		_, _ = fmt.Fprintf(w, "-\t-\t-\tunread\tsomebody edited this comment, and what the factory wrote cannot be read: %s\n", url)
	}
	for _, d := range timeline.Decisions {
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s:%s\t%s\n", d.At.Format("2006-01-02 15:04 UTC"), d.Head, d.Class, d.Verdict, d.Reason, d.CommentURL)
		for _, line := range explainLines(d, timeline.Meanings) {
			_, _ = fmt.Fprintf(w, "\t\t\t\t%s\n", line)
		}
		for _, step := range d.Steps {
			_, _ = fmt.Fprintf(w, "\t\t\t%s: %s\t%s\n", step.Row, step.Status, step.Detail)
		}
	}
	return w.Flush()
}

// explainLines is one decision in words (correctness signals CS7, W8): whether the policy held,
// what checked the meaning, how to add a signal when nothing does, and what was recorded.
func explainLines(d policyview.Decision, meanings map[string]meaning.Sentence) []string {
	held := (d.Verdict == "arm" && d.Reason == "armed") || d.Reason == "shadow_would_arm"
	var out []string
	if held {
		out = append(out, "holds")
	} else {
		out = append(out, "does not hold: "+reasons.For(d.Reason).Long)
	}
	if m, ok := meanings[d.Class]; ok {
		out = append(out, "meaning checked by: "+m.CheckedBy)
		if m.WayOut != "" {
			out = append(out, strings.Replace(m.WayOut, ", ", ": ", 1))
		}
	}
	switch {
	case d.Reason == "shadow_would_arm":
		out = append(out, "recorded as: would have merged. Merge it unchanged if you agree: that is an agreed decision")
	case held:
		out = append(out, "recorded as: merged by the policy")
	}
	return out
}

// policyRow is one policy of a repository on `maku policy list`.
type policyRow struct {
	Policy     string `json:"policy"`
	Mode       string `json:"mode"`
	CheckedBy  string `json:"checkedBy"`
	Progress   string `json:"progress"`
	WrongCalls int    `json:"wrongCalls"`
}

func countsOf(e *evidence.Evidence) meaning.Counts {
	if e == nil {
		return meaning.Counts{}
	}
	c := meaning.Counts{Agreed: e.Clean, Minimum: e.Minimum, Changed: e.Shadow.Changed, WrongCalls: e.Bad,
		Merged: e.Shadow.MergedUnchanged + e.Shadow.Reverted + e.Shadow.Reported, Closed: e.Shadow.Closed,
		Merges: e.Outcomes.Merges, Quiet: max(0, e.Outcomes.Conclusive-e.Outcomes.Bad), Drill: e.Drill,
		Audited: e.Shadow.Audited,
		Unread:  e.Unread, Refusal: oneLine(e.Refusal)}
	if n := e.Outcomes.Alone; n != nil { // quiet is then of those alone, not of a maintainer's merges
		c.Alone, c.AloneKnown, c.Quiet = *n, true, e.Outcomes.Unattended.Quiet
	}
	if e.Wrong != nil {
		c.RestartedBy = e.Wrong.PullRequest
	}
	return c
}

// wrongLine is the wrong call that restarted a policy's count, with its link.
func wrongLine(w *evidence.WrongCall, repository string) string {
	return fmt.Sprintf("Last wrong call: %s. https://github.com/%s/pull/%d", oneLine(meaning.WrongKind(w.Kind)), oneLine(repository), w.PullRequest)
}

func checkedByWord(m *meaning.Sentence) string {
	switch {
	case m == nil:
		return "-"
	case m.Signal != meaning.None:
		return string(m.Signal)
	case m.Prose:
		return "nothing (prose)"
	}
	return "nothing"
}

func policyRows(rep evidence.Report) []policyRow {
	var out []policyRow
	for _, c := range rep.Classes {
		row := policyRow{Policy: c.Class, Mode: c.Mode, CheckedBy: checkedByWord(c.Meaning), Progress: "-"}
		if c.Reason != "" { // served below the written mode: shadow (relaxed)
			row.Mode += " (" + c.Reason + ")"
		}
		if e := c.Evidence; e != nil {
			k := countsOf(e)
			row.WrongCalls = e.Bad
			switch c.Mode {
			case "live":
				merged := fmt.Sprintf("%d merged", k.Merges)
				if k.AloneKnown {
					merged = fmt.Sprintf("%d merged alone", k.Alone)
				}
				row.Progress = fmt.Sprintf("%s, %d quiet", merged, k.Quiet)
				if m := c.Meaning; m != nil && m.Prose && m.Signal == meaning.None {
					row.Progress = fmt.Sprintf("%s. %d quiet", meaning.Audit(k), k.Quiet)
				}
			case "shadow":
				row.Progress = shadowProgress(e)
			}
		}
		out = append(out, row)
	}
	return out
}

func shadowProgress(e *evidence.Evidence) string {
	base := fmt.Sprintf("%d of %d agreed", e.Clean, e.Minimum)
	if e.Wrong != nil {
		base += fmt.Sprintf(" since the wrong call on #%d", e.Wrong.PullRequest)
	}
	if e.Clean >= e.Minimum {
		return base
	}
	if e.ETAWeeks > 0 {
		unit := "weeks"
		if e.ETAWeeks == 1 {
			unit = "week"
		}
		return fmt.Sprintf("%s · about %d %s at the last 28 days' pace", base, e.ETAWeeks, unit)
	}
	return base + " · no agreed merge in 28 days"
}

func printPolicies(out interface{ Write([]byte) (int, error) }, rows []policyRow) error {
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "POLICY\tMODE\tCHECKED BY\tPROGRESS\tWRONG CALLS")
	for _, r := range rows {
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%d\n", r.Policy, r.Mode, r.CheckedBy, r.Progress, r.WrongCalls)
	}
	return w.Flush()
}

// demotedLine says why a policy its file writes live runs in shadow, and what serves it live
// (D10, RP7): with maku's promotion pull request open, its merge; where maku cannot annotate the
// mode line (lift_refused), the version last served live only; else either. A policy raised by hand
// has no such version (no liveClass on row): only a promotion takes it live. The web class card
// says the same.
func demotedLine(row factoryv1.BindingStatus, promotionOpen, liftRefused bool) string {
	why := oneLine(row.Message)
	if why != "" {
		why = " (" + why + ")"
	}
	next := "Promote it to serve it live as written, or restore the version last served live in the file."
	neverLive := row.LiveClass == ""
	switch {
	case promotionOpen:
		next = "It runs in shadow until maku's promotion pull request is merged unchanged."
	case liftRefused && neverLive:
		next = "Set it back to mode: shadow in the file, then promote it."
	case liftRefused:
		next = "Restore the version last served live in the file."
	case neverLive:
		next = "Promote it to serve it live as written."
	}
	return "Demoted: no promotion covers this live policy as written" + why + ". " + next
}

// promoteLine is the command that promotes class on repository, under exception when one is
// named, on one inert line.
func promoteLine(class, repository, exception string) string {
	line := "Promote: maku policy promote " + oneLine(class) + " --repository " + oneLine(repository)
	if exception = oneLine(exception); exception != "" {
		line += " --exception " + exception
	}
	return line
}

// usableException is the approved, unexpired exception of class whose minimum e meets, as the class
// card reads it: under it an ineligible policy may be promoted.
func usableException(es []makucli.Exception, class string, e *evidence.Evidence, now time.Time) (makucli.Exception, bool) {
	if e == nil || e.Drill != evidence.DrillPassed || len(e.Unread) > 0 || e.Refusal != "" {
		return makucli.Exception{}, false
	}
	for _, x := range es {
		if x.Class == class && x.State == "approved" && x.ExpiresAt != nil && x.ExpiresAt.After(now) && e.Clean >= x.Minimum {
			return x, true
		}
	}
	return makucli.Exception{}, false
}

// recordOpen is whether the broker holds an open promotion record of class: requested, or with its
// pull request opened. The broker refuses a second request then (promotion_open).
func recordOpen(ps []makucli.PromotionRecord, class string) bool {
	return slices.ContainsFunc(ps, func(p makucli.PromotionRecord) bool {
		return p.Class == class && (p.State == "requested" || p.State == "pr_opened")
	})
}

// heldWords is the class card's promotion sentence for a policy the repository's own file holds.
const heldWords = "Promotion opens a one-line pull request on this repository; merge it to take the policy live. Editing mode by hand runs it in shadow."

// statusRow is class's row of Repository.status.classes[], empty when there is none.
func statusRow(rep evidence.Report, class string) factoryv1.BindingStatus {
	if rep.RepositoryStatus == nil {
		return factoryv1.BindingStatus{}
	}
	for _, b := range rep.RepositoryStatus.Status.Classes {
		if b.Name == class {
			return b
		}
	}
	return factoryv1.BindingStatus{}
}

// intentOf is the factory's promotion intent of class on the repository, if it records one.
func intentOf(rep evidence.Report, class string) (factoryv1.PromotionIntent, bool) {
	if rep.RepositoryStatus == nil {
		return factoryv1.PromotionIntent{}, false
	}
	i := slices.IndexFunc(rep.RepositoryStatus.Status.Promotions, func(p factoryv1.PromotionIntent) bool { return p.Class == class })
	if i < 0 {
		return factoryv1.PromotionIntent{}, false
	}
	return rep.RepositoryStatus.Status.Promotions[i], true
}

// intentWords is the factory's promotion pull request of class in words, as the class card says
// it, with its link; empty before the pull request exists. Only its number reaches the terminal.
func intentWords(rep evidence.Report, class string) string {
	i, ok := intentOf(rep, class)
	if !ok || i.PullRequest == 0 {
		return ""
	}
	n := "#" + strconv.Itoa(i.PullRequest)
	url := "https://github.com/" + oneLine(rep.Repository) + "/pull/" + strconv.Itoa(i.PullRequest)
	switch i.State {
	case factoryv1.PromotionOpen:
		return "Pull request " + n + " open: merge it unchanged. " + url
	case factoryv1.PromotionChanged:
		return n + " changed after maku opened it: merging it will not promote. Close it and promote again. " + url
	case factoryv1.PromotionClassChanged:
		return n + " merged, but the policy changed on the default branch since: it runs in shadow. Promote again. " + url
	case factoryv1.PromotionVetoed:
		if i.Reason == "merged_by_other" {
			return n + " was merged by someone who is not a maintainer here: the policy runs in shadow. " + url
		}
		says, _, known := meaning.UncountedBlocker(i.Reason, meaning.InForce)
		switch {
		case known:
			return n + " merged but did not promote. " + says + " " + url
		case vetoCodeRE.MatchString(i.Reason):
			return n + " merged but did not promote (" + i.Reason + "). " + url
		}
		return n + " merged but did not promote. " + url
	case factoryv1.PromotionRecognized:
		return "Live since " + n + ". " + url
	}
	return ""
}

// promoteWords are the factory's promotion refusals in words, the cause then the next step, as the
// reference page's refusal table says them (RP5, RP12, RP13).
var promoteWords = map[string]string{
	"policy_moving":           "the factory has not read the latest policy file on the default branch: retry after its next read, within five minutes",
	"no_write_connection":     "neither the merger App nor the factory App can write to the repository: connect a merger App and set its login (merge.mergerLogin), or connect the factory App",
	"promotion_open":          "the policy already has an open promotion: merge or close it",
	"promotion_superseded":    "another request or the factory moved the promotion on while this one opened it, or the branch's pull request is closed or was pushed to: read the policy's promotion with maku policy explain, then promote again once none is open",
	"promotion_branch_exists": "a branch of that name is left on the repository: delete it, then promote again",
	"no_repository_object":    "no Repository object records the promotion: serve the repository from a Repository",
	"requester_too_long":      "your principal is longer than the 64 characters a promotion records: promote from an account with a shorter principal",
	"promotion_unavailable":   "the factory could not be reached, or refused for a reason that is not about the promotion: retry later; if it persists, check the factory's logs and its connection to the broker",
	"not_promotable":          "only a served shadow policy, or a demoted one on a repository that keeps its own file, is promotable: read the policy with maku policy explain",
	"evidence_pending":        "the evidence is still being read from GitHub: wait for it, then retry",
}

// vetoCodeRE is a veto reason the terminal may show as it is: a code, never free text.
var vetoCodeRE = regexp.MustCompile(`^[a-z][a-z_]{0,47}$`)

// promoteRefusal is err in words when the broker refused with a promotion code: the cause, the
// next step and, for not_eligible, each blocker. Any other error is left as it is.
func promoteRefusal(err error) error {
	var ref *makucli.Refusal
	if !errors.As(err, &ref) {
		return err
	}
	if ref.Refused == "not_eligible" {
		words := make([]string, 0, len(ref.Blockers))
		for _, b := range ref.Blockers { // bounded codes: the client drops anything else
			says, next, _ := meaning.UncountedBlocker(b, meaning.InForce)
			if b == evidence.BlockLiveRefused && ref.Refusal != "" {
				says, next = meaning.Blocker(b, meaning.Counts{Refusal: oneLine(ref.Refusal)}, meaning.InForce)
			}
			words = append(words, strings.TrimSpace(says+" "+next))
		}
		if len(words) == 0 {
			words = append(words, "Read what blocks it with maku policy explain.")
		}
		return fmt.Errorf("policy promote: the policy is not eligible for promotion yet. %s", strings.Join(words, " "))
	}
	if words, ok := promoteWords[ref.Refused]; ok {
		return fmt.Errorf("policy promote: %s", words)
	}
	return err
}

// oneLine is s with control, zero-width and bidi runes dropped and its whitespace on one line: a
// value the broker relays reaches the terminal inert.
func oneLine(s string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if envelope.Control(r) {
			return -1
		}
		return r
	}, s)), " ")
}

// explainPolicy is one policy of a repository: its sentence, its progress and what blocks its
// promotion with the next step, the settings card in a terminal (correctness signals CS7).
func (r Maku) explainPolicy(ctx context.Context, client makucli.Client, repository, policy, output string) error {
	if strings.Count(repository, "/") != 1 {
		return fmt.Errorf("policy explain: %q is not owner/name", repository)
	}
	page, err := client.PolicyRepositoryPage(ctx, repository)
	if err != nil {
		return err
	}
	rep := page.Report
	i := slices.IndexFunc(rep.Classes, func(c evidence.ClassReport) bool { return c.Class == policy })
	if i < 0 {
		return fmt.Errorf("policy explain: %s has no policy %q", repository, policy)
	}
	c := rep.Classes[i]
	if output == "json" {
		return writePolicyJSON(r.Out, c)
	}
	var lines []string
	if c.Meaning != nil {
		lines = append(lines, c.Meaning.Plain())
	} else {
		lines = append(lines, "This factory does not say what checks this policy's meaning.")
	}
	held := c.Source == "repository" // under classAuthority: repository every class is the file's
	// One promotion at a time (R11): with the factory's open, the card offers no second.
	intent, ok := intentOf(rep, c.Class)
	promotionOpen := ok && intent.State == factoryv1.PromotionOpen
	switch {
	case c.Reason == "relaxed":
		lines = append(lines, demotedLine(statusRow(rep, c.Class), promotionOpen, c.Unproposed == "lift_refused"))
	case held && c.Mode == "shadow":
		lines = append(lines, heldWords)
	}
	// Eligible under an approved exception, as the card counts it: its blockers are the default
	// minimum's, so they give way to the exception's line.
	var exc makucli.Exception
	underException := false
	if c.Evidence != nil && !c.Evidence.Eligible {
		exc, underException = usableException(page.Exceptions, c.Class, c.Evidence, time.Now())
	}
	if e := c.Evidence; e != nil && c.Meaning != nil {
		lines = append(lines, meaning.Progress(c.Mode, *c.Meaning, countsOf(e)))
		if e.Wrong != nil {
			lines = append(lines, wrongLine(e.Wrong, repository))
		}
		if underException {
			lines = append(lines, fmt.Sprintf("Eligible to promote under exception %s (%d agreed decisions required).", oneLine(exc.ID), exc.Minimum))
		}
		for _, code := range e.Blockers {
			if underException {
				break
			}
			k := countsOf(e)
			k.Adopted = c.Meaning != nil && c.Meaning.Adopted
			says, next := meaning.Blocker(code, k, meaning.InForce)
			if next != "" {
				says += " " + next
			}
			lines = append(lines, "Blocks promotion: "+says)
		}
	}
	if words := intentWords(rep, c.Class); words != "" {
		lines = append(lines, words)
	}
	// The command is offered where the card offers its button: a proposal maku can open (the file
	// binds the class and maku can write its line), evidence that is eligible or meets an approved
	// exception, and no open promotion, the factory's or the broker's own record.
	eligible := c.Evidence != nil && (c.Evidence.Eligible || underException)
	if held && c.Mode == "shadow" && !promotionOpen && !recordOpen(page.Promotions, c.Class) && c.Proposal != nil && eligible {
		id := ""
		if underException {
			id = exc.ID
		}
		lines = append(lines, promoteLine(c.Class, repository, id))
	}
	lines = append(lines, "The words: https://maku.build/docs/use/automation/merge-policies/#holds-agreed-signal-checked")
	_, err = fmt.Fprintln(r.Out, strings.Join(lines, "\n"))
	return err
}

func printBacktest(out interface{ Write([]byte) (int, error) }, bt policyview.Backtest) error {
	if !bt.Valid {
		return fmt.Errorf("policy backtest: %s", strings.Join(bt.Errors, "; "))
	}
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "PR\tPOLICY\tBEFORE\tAFTER\tCHANGE")
	for _, row := range bt.Rows {
		_, _ = fmt.Fprintf(w, "#%d\t%s\t%s\t%s\t%s\n", row.PullRequest, row.Policy, show(row.Before), show(row.After), row.Change)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if bt.Counts.Matched == 0 && bt.Counts.Considered > 0 {
		_, _ = fmt.Fprintln(out, "warning: the edited rule matched none of these pull requests")
	}
	_, err := fmt.Fprintf(out, "%d considered: %d changed, %d unchanged, %d unknown\n", bt.Counts.Considered, bt.Counts.Changed, bt.Counts.Unchanged, bt.Counts.Unknown)
	return err
}
