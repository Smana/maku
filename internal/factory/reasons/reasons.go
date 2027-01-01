// SPDX-License-Identifier: Apache-2.0

// Package reasons is the one table of human-readable task and merge-policy reason wording.
package reasons

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// PrivateCodeSentence is v4 D3's sentence: what privateCode.acknowledged states. The Repository's
// PrivateCode condition, the docs and the banner say it; config re-exports it. It lives here so this
// table imports no factory config, and with it no Kubernetes package.
const PrivateCodeSentence = "A Repository serving private code needs spec.privateCode.acknowledged: true. " +
	"That field states the code is sent to the configured models, which are usually SaaS."

// Words are the short label, long explanation and next step for one reason.
type Words struct {
	Short, Long, Next string
}

var table = map[string]Words{
	"Disrupted":                {Short: "the sandbox's node was reclaimed or dra…", Long: "the sandbox's node was reclaimed or drained", Next: ""},
	"PodFailed":                {Short: "the sandbox failed on its own", Long: "the sandbox failed on its own", Next: ""},
	"PodLost":                  {Short: "the sandbox was lost (deleted, or its n…", Long: "the sandbox was lost (deleted, or its node disappeared)", Next: ""},
	"SandboxUnavailable":       {Short: "no sandbox node came up in time", Long: "no node of the sandbox class came up in time (the sandbox pool did not scale up, or its node did not start)", Next: "an operator checks the sandbox node pool and the cluster autoscaler's events, then comments `/factory retry`"},
	"adopt_ref_invalid":        {Short: "the adopted branch name is invalid", Long: "the adopted pull request's reference could not be read, so it was not adopted", Next: ""},
	"adopted_head_moved":       {Short: "the adopted branch moved", Long: "its author pushed a new head after the shadow decision, so it is decided again", Next: ""},
	"adoption_unread":          {Short: "the adopted pull request is unreadable", Long: "who authored its commits and pushed its branch could not be read", Next: ""},
	"agent_error":              {Short: "the agent stopped on an error", Long: "the agent stopped on an error", Next: ""},
	"agent_finished":           {Short: "the agent finished its work", Long: "the agent finished its work", Next: ""},
	"agent_stuck":              {Short: "the agent said it was stuck", Long: "the agent reported that it was stuck", Next: ""},
	"approval_required":        {Short: "a maintainer approves this change", Long: "it changes a file its policy asks a maintainer to approve", Next: ""},
	"approval_settling":        {Short: "an approval waits for GitHub's records", Long: "a maintainer approved the head less than two minutes ago, and GitHub records a push a little after it lands", Next: "nothing to do: the pull request merges about two minutes after the approval"},
	"approval_stale":           {Short: "the approval is of an older head", Long: "a maintainer's approval is of an older head: approve the current one", Next: ""},
	"approved_early":           {Short: "a maintainer approved before the review ended", Long: "a maintainer approved the head under review, so the reviewer was stopped to save its spend", Next: ""},
	"audit_pending":            {Short: "an audit of this policy waits for you", Long: "its policy waits for a maintainer's answer on an earlier pull request it asked about", Next: ""},
	"audit_sample":             {Short: "one in a few is yours to judge", Long: "its policy would have merged it, and Maku asks a maintainer about one in a few", Next: ""},
	"auto_merge_cap":           {Short: "today's auto-merge cap is reached", Long: "today's auto-merge cap is reached", Next: ""},
	"base_not_main":            {Short: "the pull request does not target main, …", Long: "the pull request does not target main, so the factory does not gate or merge it", Next: ""},
	"branch_not_allowed":       {Short: "the branch is not allowed", Long: "its branch is not one the class adopts", Next: ""},
	"budget-family":            {Short: "the task family is out of budget", Long: "the cap of the task and its parts has no room left for another part's run", Next: ""},
	"budget-fleet":             {Short: "the agent fleet's daily token budget is…", Long: "the agent fleet's daily token budget is spent", Next: ""},
	"budget-person":            {Short: "the daily budget in dollars of the pers…", Long: "the daily budget in dollars of the person its next run is charged to is spent", Next: "wait for the reset at 00:00 UTC, or ask a maintainer to start it on their own budget"},
	"budget-principal":         {Short: "the factory's daily budget in dollars i…", Long: "the factory's daily budget in dollars is spent", Next: ""},
	"budget-run":               {Short: "the run spent its budget", Long: "the run spent its budget", Next: "the run's work is saved on its branch: a maintainer comments `/factory retry` to continue from it; after a second stop at the budget, split the issue"},
	"budget-task":              {Short: "too little task budget left for a run", Long: "what is left of the task's budget, in tokens or dollars, is less than a whole run needs", Next: "split the issue into smaller ones, or start it again with a workflow whose budget is larger"},
	"budget-upkeep":            {Short: "the upkeep daily budget is spent", Long: "the upkeep routines' daily budget in dollars is spent", Next: "nothing to do: it resumes after 00:00 UTC"},
	"budget_calls":             {Short: "the scoper hit its tool-call limit", Long: "the scoper reached its tool-call limit before handing off", Next: ""},
	"cancelled":                {Short: "its owner or a maintainer cancelled it …", Long: "its owner or a maintainer cancelled it from its room", Next: ""},
	"changes_requested":        {Short: "changes were requested", Long: "a reviewer requested changes, and the factory does not merge over them", Next: "the agent revises after a Request changes review; to merge it as it stands, the reviewer approves; if that merges nothing, a maintainer merges it by hand"},
	"checks_truncated":         {Short: "the pull request's check rollup was tru…", Long: "the pull request's check rollup was truncated, so not every check could be read", Next: ""},
	"child_dropped":            {Short: "a part was dropped", Long: "a part of the split was dropped, or its merge was reverted", Next: "a maintainer goes on without it (`/factory retry`), or drops the task from its room"},
	"children_merged":          {Short: "its parts merged", Long: "the split's parts merged", Next: ""},
	"ci_cancelled":             {Short: "a check was cancelled", Long: "a required check was cancelled and re-running it did not settle it", Next: "re-run the cancelled check on the pull request in GitHub"},
	"ci_pending":               {Short: "CI is running", Long: "CI has not finished", Next: "nothing to do: the task goes on when CI finishes"},
	"ci_red":                   {Short: "CI is red", Long: "CI stayed red after the fix runs", Next: "read the failing check on the pull request; if the request was wrong, fix the issue, then a maintainer comments `/factory retry`"},
	"ci_wait_expired":          {Short: "CI took too long", Long: "a check it waits on never reported in time: within merge.awaitingCIFor, or 30 minutes for a policy in shadow", Next: ""},
	"class_mismatch":           {Short: "does not match the policy's diff shape", Long: "the diff is not the class the triage predicted", Next: ""},
	"class_paused":             {Short: "auto-merge under this policy is paused", Long: "auto-merge under this policy is paused after a revert, a follow-up fix or a regression in its recent merges", Next: ""},
	"class_unarmed":            {Short: "a maintainer merges this policy", Long: "the factory does not merge under this policy: a maintainer reviews and merges it", Next: ""},
	"closes_parent":            {Short: "it would close the parent issue", Long: "it would close the parent issue, which only the last part may", Next: ""},
	"committed_no_pr":          {Short: "committed, never pushed: work lost", Long: "the agent committed but never pushed, so its work was lost with the sandbox and no pull request was opened", Next: ""},
	"contract_check_not_run":   {Short: "the contract check did not run to a pas…", Long: "the contract check did not run to a passing conclusion (skipped or neutral)", Next: ""},
	"contract_check_unset":     {Short: "the contract has no check to prove it", Long: "the task has a test contract but the repository no longer names merge.contractCheck", Next: ""},
	"contract_disputed":        {Short: "the tests are disputed", Long: "the implementer says the tester's tests are wrong; a maintainer decides", Next: ""},
	"contract_invalid":         {Short: "the tester's branch is not valid", Long: "the tester's branch was not the tester's alone, or its contract commit was malformed", Next: ""},
	"contract_modified":        {Short: "the pull request changes the tests", Long: "the pull request changes a test the tester wrote as the task's contract", Next: ""},
	"contract_push_unrecorded": {Short: "waiting for GitHub to see the tests", Long: "GitHub has not yet recorded the tester's push", Next: "nothing to do: the task goes on when GitHub answers"},
	"contract_too_large":       {Short: "the contract is too big to record", Long: "the tester's contract names more files or test ids than a task records, or one of them is too long", Next: ""},
	"contract_unread":          {Short: "reading the changes to the tests", Long: "the factory has not yet read which files changed since the test contract", Next: "nothing to do: the task goes on when GitHub answers"},
	"daily_task_cap":           {Short: "the factory has reached its daily task …", Long: "the factory has reached its daily task cap", Next: ""},
	"deadline":                 {Short: "the run hit its time limit", Long: "the run hit its wall-clock limit", Next: "split the issue, or start it again on a workflow whose run is longer (`runMinutes`)"},
	"deleted":                  {Short: "the run's claim was deleted", Long: "the run's claim was deleted", Next: ""},
	"dependency_dropped":       {Short: "an issue it waited for was dropped", Long: "an issue this task waited for was closed as not planned, or Maku cannot find it any more", Next: "a maintainer starts the task anyway (`/factory retry`), or drops it from its room"},
	"diff_unreadable":          {Short: "a changed file could not be read, so th…", Long: "a changed file could not be read, so the gate cannot prove the diff", Next: "a maintainer inspects the unreadable file and merges by hand"},
	"diff_unrecorded":          {Short: "the recorded diff is unavailable", Long: "the pull request's immutable diff or original oracle findings were not recorded, so a backtest cannot re-decide it", Next: "inspect the pull request directly; unknown is not unchanged"},
	"discarded":                {Short: "its owner or a maintainer discarded it …", Long: "its owner or a maintainer discarded it, or a task it waited behind, from its room: its pull request is closed, its branch deleted, and this issue closed as not planned (a GitHub App cannot delete an issue; a repository admin can)", Next: ""},
	"draft_mode_mismatch":      {Short: "opened ready instead of as a draft", Long: "this draft-mode routine opened a ready pull request instead of a draft, so a maintainer reviews and merges it", Next: "a maintainer reviews the pull request and merges or closes it"},
	"draft_pr":                 {Short: "waiting on Ready for review", Long: "this pull request is a draft: the factory waits until a maintainer marks it Ready for review", Next: "a maintainer clicks Ready for review when the draft is ready for the merge gate"},
	"edited_after_label":       {Short: "the issue was edited after it was label…", Long: "the issue was edited after it was labelled", Next: "label the issue `factory/ready` again: the task reads the issue as it is then"},
	"edited_after_start":       {Short: "edited after its project was started", Long: "someone who may not start tasks here edited the issue after its project was started", Next: "read the issue as it is now, then start it again on the project page"},
	"skill_request_invalid": {Short: "the skill request does not parse",
		Long: "the issue starts with skill: but its first lines break the request grammar",
		Next: "fix the first line (skill: generate <one sentence>) and label the issue again"},
	"skill_request_not_maintainer": {Short: "only a maintainer may request a skill",
		Long: "a skill request is acted on only when a maintainer of the repository labels it",
		Next: "ask a maintainer to label the issue, or remove the skill: line to file an ordinary task"},
	"skill_request_unsupported": {Short: "this kind of skill request is not on yet",
		Long: "this factory acts on skill: generate and skill: remove requests",
		Next: "use skill: generate, or add the skill by a pull request of your own"},
	"skill_pr_opened": {Short: "the factory opened the skill's pull request",
		Long: "the factory made the change this skill request asked for with no run and no model, and opened a pull request",
		Next: "review and merge the pull request, or close it"},
	"skill_not_found": {Short: "no such run skill on the default branch",
		Long: "the skill: remove request names a skill the default branch does not have",
		Next: "check the name against the Skills tab and file the request again"},
	"skill_removal_branch_exists": {Short: "an earlier removal's branch is still there",
		Long: "the branch maku/skill-remove-<name> is left from a closed removal pull request, and the factory does not move it",
		Next: "a maintainer deletes the branch, then files the skill: remove request again"},
	"skill_removal_unsupported": {Short: "this skill cannot be removed this way",
		Long: "the skill's directory is a symlink or a file, holds a submodule or more than 500 files, or GitHub lists its tree only in part, so the factory builds no removal commit",
		Next: "a maintainer removes the directory by a pull request of their own"},
	"skill_removal_off": {Short: "skill removal is not wired on this factory",
		Long: "this factory has no connection that can open a removal pull request",
		Next: "an operator connects the merger App or the factory App with contents: write"},
	"escalation_expired":            {Short: "it waited past the escalation time limi…", Long: "it waited past the escalation time limit for a maintainer", Next: ""},
	"family_dropped":                {Short: "its parent task stopped", Long: "the task it is a part of stopped, and its open parts with it", Next: ""},
	"file_added_or_deleted":         {Short: "adds, deletes or renames a file", Long: "it changes a file in a way other than editing its content (an add, delete, rename, copy or mode change), which its policy does not allow", Next: ""},
	"file_not_allowed":              {Short: "changes a file outside the allowed files", Long: "it changes a file outside its policy's allowed files", Next: ""},
	"file_protected":                {Short: "touches a protected file", Long: "it changes a file its policy protects", Next: ""},
	"findings_posted":               {Short: "the findings were posted on the issue", Long: "the read-only investigation posted its findings on the issue", Next: ""},
	"foreign_room":                  {Short: "a room of the task's name exists and is…", Long: "a room of the task's name exists and is not the factory's", Next: ""},
	"foreign_trailer":               {Short: "its head commit comes from another task's run", Long: "its head commit comes from another task's run", Next: ""},
	"fork_pull_request":             {Short: "the pull request is from a fork", Long: "it comes from a fork, which the factory never adopts", Next: ""},
	"gate_path":                     {Short: "touches a gate path", Long: "it touches a gate path, so an agent can never merge it", Next: ""},
	"handoff_unconfirmed":           {Short: "the web start could not be confirmed", Long: "the web start could not be confirmed with the broker; a maintainer can label the issue factory/ready", Next: ""},
	"head_moved":                    {Short: "a new commit landed since the decision,…", Long: "a new commit landed since the decision, so the merge was refused and it is decided again", Next: "nothing: the new commit is decided again"},
	"head_unreported":               {Short: "no run reported the head", Long: "the task's implementer never reported its current head in the room: no handoff of its runs names that commit", Next: ""},
	"held":                          {Short: "on hold (factory/hold)", Long: "a maintainer put this pull request on hold (factory/hold)", Next: "a maintainer removes the `factory/hold` label, and the gate decides again"},
	"holdout_pending":               {Short: "waiting for holdout checks", Long: "a holdout check has not passed yet", Next: "nothing to do: the task goes on when the holdout checks report"},
	"holdout_red":                   {Short: "a holdout check failed", Long: "a holdout check its policy requires did not succeed (failed, cancelled, neutral, skipped, or not posted by GitHub Actions), or its checks could not all be read", Next: ""},
	"human_commit_in_pr":            {Short: "a human commit is in the pull request", Long: "it holds a commit no run of the task reported", Next: ""},
	"invalid_draft":                 {Short: "the proposal does not follow the issue …", Long: "the proposal does not follow the issue template (a title `<area>: <what is wrong>`, then the sections What is wrong, What it should be and Acceptance check)", Next: ""},
	"issue_closed":                  {Short: "its issue was closed on GitHub", Long: "its issue was closed on GitHub", Next: ""},
	"issue_deleted":                 {Short: "its issue was deleted on GitHub", Long: "its issue was deleted on GitHub", Next: ""},
	"issue_edited":                  {Short: "its issue was edited since the Start", Long: "someone who may not start tasks here edited the issue after its project was started", Next: "a maintainer reads the issue as it is now, then comments `/factory retry` on it: the task runs with that text"},
	"judge_impossible":              {Short: "the judge found it cannot be done", Long: "the completion judge found the task cannot be done as asked", Next: "read why in the room; rewrite the issue so it can be done, then a maintainer comments `/factory retry`"},
	"kill_switch":                   {Short: "the factory's kill switch is engaged", Long: "the factory's kill switch is engaged", Next: ""},
	"label_missing":                 {Short: "the required label is missing", Long: "it does not carry the label its policy requires", Next: ""},
	"label_not_adopted":             {Short: "the wrong login applied the label", Long: "its required label was not applied by a login the policy adopts", Next: ""},
	"labels_truncated":              {Short: "the pull request labels could not all b…", Long: "the pull request labels could not all be read, so the hold state is unknown", Next: "a maintainer checks `factory/hold` and merges by hand"},
	"ledger_truncated":              {Short: "the merge ledger read is incomplete", Long: "the merge ledger read is incomplete (a full page of 100 labelled pull requests), so the factory does not arm", Next: ""},
	"live_reference":                {Short: "the proposal holds a link, a mention or…", Long: "the proposal holds a link, a mention or a reference the factory cannot make inert, so it stays in the room; a multi-line code span, a table row with more cells than its header or an unclosed code fence is the usual cause", Next: ""},
	"loop_unsupported":              {Short: "the cluster lacks loop support", Long: "the cluster does not support the loop policy or repository checks yet, so no run started", Next: ""},
	"main_red":                      {Short: "main's CI went red after the merge", Long: "main's CI went red after the merge", Next: ""},
	"maintainer_approved":           {Short: "a maintainer approved it", Long: "a maintainer approved it", Next: ""},
	"merge_gate_off":                {Short: "the merge gate is off", Long: "no merge class is live, so the factory does not gate this pull request", Next: ""},
	"merged":                        {Short: "the pull request was merged", Long: "the pull request was merged", Next: ""},
	"merged_unverified":             {Short: "merged, and main's CI on the merge comm…", Long: "merged, and main's CI on the merge commit gave no result within twice merge.verifyFor (a check was cancelled or never finished)", Next: ""},
	"merged_verified":               {Short: "merged, and main stayed green for 30 mi…", Long: "merged, and main stayed green for 30 minutes", Next: ""},
	"model_unavailable_auth":        {Short: "the model provider refused: auth", Long: "the model provider refused: authentication (the API key was rejected)", Next: ""},
	"model_unavailable_billing":     {Short: "the model provider refused: billing", Long: "the model provider refused: billing (insufficient balance or no resource package)", Next: ""},
	"model_unavailable_quota":       {Short: "the model provider refused: quota", Long: "the model provider refused: quota or rate limit", Next: ""},
	"needs_author":                  {Short: "the issue's author must answer", Long: "the scoper needs an answer from the issue's author before any code is written", Next: "the issue author answers, then a maintainer re-applies `factory/ready`"},
	"no_action":                     {Short: "the triager found nothing to change", Long: "the triager found nothing to change", Next: ""},
	"no_approving_verdict":          {Short: "the reviewer did not approve it", Long: "the reviewer did not approve it", Next: ""},
	"no_change":                     {Short: "no change needed", Long: "the default branch already satisfies the task; the agent's last message says why", Next: ""},
	"no_policy_matched":             {Short: "no merge policy holds on this diff", Long: "no merge policy of the repository holds on this diff: a maintainer reviews and merges it", Next: ""},
	"no_pr":                         {Short: "the agent opened no pull request", Long: "the agent opened no pull request", Next: ""},
	"no_proposal":                   {Short: "the triager's run made no proposal to p…", Long: "the triager's run made no proposal to publish", Next: ""},
	"no_verdict":                    {Short: "the review gave no verdict", Long: "the last review ended without a verdict the factory can act on", Next: ""},
	"not_adopted_author":            {Short: "the pull request's author is not adopted", Long: "it is not authored by a login the policy adopts", Next: ""},
	"not_agent_authored":            {Short: "it is not the agents' pull request", Long: "it is not the agents' pull request", Next: ""},
	"not_mergeable":                 {Short: "the pull request is not mergeable", Long: "GitHub does not allow merging it as it stands", Next: "open the pull request and read why GitHub will not merge it; a maintainer resolves that, or closes it"},
	"not_met":                       {Short: "the acceptance checks are unmet", Long: "the completion judge still found the acceptance checks unmet after the last continuation, or a continuation did not finish within its time box", Next: "read the acceptance check in the issue; if it is wrong, fix it, then a maintainer comments `/factory retry`"},
	"not_owned":                     {Short: "the repository does not name this factory", Long: "this repository's policy file (.github/maku.yaml) does not name this factory", Next: ""},
	"oracle_finding_open":           {Short: "an oracle finding is still open", Long: "a link its task was opened to fix is still a link target in the head, or the file holding it was not changed", Next: ""},
	"oracle_unrequested":            {Short: "changes an unrequested link target", Long: "it moves a link target the task's findings did not ask to move, or moves one anywhere but the exact snapshot its finding gave", Next: ""},
	"outcome_conflict":              {Short: "two outcome labels applied at once", Long: "more than one outcome label was applied on the issue, so the task runs as change", Next: ""},
	"outside_declared_files":        {Short: "touched a file outside declared files", Long: "this split part modified a file outside its declared files; the family returns to one part at a time", Next: ""},
	"paused":                        {Short: "merge policies are paused", Long: "automatic policy decisions are paused by the repository operator", Next: "a maintainer reads the pause reason, then resumes or merges by hand"},
	"overlap_active_duplicate":      {Short: "an active task is already pursuing the …", Long: "an active task is already pursuing the same outcome", Next: ""},
	"parent_missing":                {Short: "the parent task is gone", Long: "its parent task no longer exists", Next: ""},
	"parent_not_split":              {Short: "the parent is no longer waiting", Long: "its parent task is no longer waiting on its parts", Next: ""},
	"patch_too_large":               {Short: "exceeds the file or line limit", Long: "it changes more files or lines than its policy allows", Next: ""},
	"plan_missing":                  {Short: "no plan was produced", Long: "no plan was produced, so no code was written", Next: "a maintainer comments `/factory retry` to plan again, or `/factory plan skip` to start without a plan"},
	"plan_review":                   {Short: "waiting on plan approval", Long: "the scoper proposed a plan and waits for the author or a maintainer to approve, revise, or split it", Next: "comment `/factory plan approve`, `/factory plan revise <comment>`, or `/factory plan split`"},
	"plan_revision_limit":           {Short: "plan revised once; maintainer decides", Long: "the plan was already revised once; a second revision goes to a maintainer", Next: "a maintainer comments `/factory retry` for one more plan with the last note, or `/factory plan skip` to start without a plan"},
	"pod_lost":                      {Short: "the sandbox was lost", Long: "the sandbox was lost (spot reclaim or eviction)", Next: ""},
	"policy_absent":                 {Short: "no merge policy evaluation reported", Long: "policy-bot has not evaluated the pull request", Next: ""},
	"policy_invalid":                {Short: "the merge policy is invalid", Long: "the repository's merge policy is invalid, so auto-merge is paused", Next: ""},
	"policy_pending":                {Short: "the merge policy is not ready", Long: "the policy needs a maintainer's approval", Next: ""},
	"policy_unavailable":            {Short: "waiting to read the merge policy", Long: "the repository's merge policy could not be read recently, so auto-merge waits", Next: ""},
	"pr_closed":                     {Short: "the pull request was closed", Long: "the pull request was closed", Next: ""},
	"principal_unknown":             {Short: "the API principal that requested it is …", Long: "the API principal that requested it is no longer in the factory's configuration", Next: ""},
	"private_code_unacknowledged":   {Short: "this repository is private code; a fact…", Long: "this repository is private code. " + PrivateCodeSentence + " A maintainer of the factory sets it on the Repository, then labels the issue again", Next: ""},
	"private_repository":            {Short: "This factory runs as a demo, which serv…", Long: "This factory runs as a demo, which serves public repositories only: in the demo, an agent can read the model key and the GitHub token", Next: ""},
	"project_stopped":               {Short: "its project was stopped", Long: "its project was stopped, or Maku doesn't follow it any more", Next: "someone who may start tasks here presses Start on the project's page"},
	"project_umbrella":              {Short: "this issue is a project's umbrella", Long: "this issue is a project's umbrella: it groups its sub-issues and never becomes a task", Next: "label the sub-issue that should become a task"},
	"prompt_invalid":                {Short: "the routine prompt failed validation", Long: "the repo-owned routine prompt failed validation or could not be read as a regular file", Next: "a maintainer fixes the routine prompt on the default branch and retries"},
	"proof_fields":                  {Short: "the rendered manifests change too much", Long: "the rendered manifests change more than the policy allows", Next: "a maintainer reviews the change and merges it by hand"},
	"proof_pending":                 {Short: "waiting for the rendered proof", Long: "the check that renders the manifests has not passed yet", Next: "nothing to do: the task goes on when the check reports"},
	"proof_red":                     {Short: "the rendered proof failed", Long: "the check that renders the manifests did not succeed or did not come from the policy's workflow, a pull_request event and the pull request's branch, or the pull request changes that workflow", Next: "a maintainer reads the workflow run and merges it by hand, or a new commit is judged (3 times at most); re-running the job on this commit is not enough"},
	"proof_unreadable":              {Short: "the rendered proof is unreadable", Long: "the report of the rendered manifests is missing, expired, truncated or about another commit", Next: "a maintainer reads the workflow run and merges it by hand, or a new commit is judged (3 times at most); re-running the job on this commit is not enough"},
	"proof_unseen":                  {Short: "the render cannot see behind a source", Long: "the version of a source moved and the rendered manifests do not show what is behind it", Next: "a maintainer reviews the change and merges it by hand"},
	"proposal_filed":                {Short: "the triager filed a public proposal", Long: "the triager filed a public proposal for a maintainer to review (factory/ready)", Next: ""},
	"proposal_ready":                {Short: "the triager proposed a change for a mai…", Long: "the triager proposed a change for a maintainer to publish (factory/publish)", Next: ""},
	"push_awaiting_approval":        {Short: "a push waits for a maintainer", Long: "the agent's push changes a protected path and waits for a maintainer's approval in the room or in Slack", Next: ""},
	"push_refused":                  {Short: "the factory refused the push", Long: "the factory refused the agent's push, so its work never reached the branch and no pull request was opened", Next: ""},
	"push_unrecorded":               {Short: "GitHub has not recorded the push", Long: "GitHub has not recorded the push of its head", Next: "nothing to do: the task goes on when GitHub records the push"},
	"pushed_no_pr":                  {Short: "pushed, but no pull request opened", Long: "the agent pushed its branch but opened no pull request", Next: ""},
	"redacted":                      {Short: "the proposal holds something that looks…", Long: "the proposal holds something that looks like a secret, so it stays in the room", Next: ""},
	"reentered_approved":            {Short: "approved, decided again", Long: "a maintainer approved the head it was handed off at, so the gate decides it again", Next: ""},
	"reentered_audit_answered":      {Short: "the audit was answered, decided again", Long: "a maintainer answered the audit its policy waited for, so the gate decides it again", Next: ""},
	"reentered_day_turned":          {Short: "a new day, decided again", Long: "the UTC day turned, so the cap is counted again", Next: ""},
	"reentered_head_reported":       {Short: "the room now reports its head as a comm…", Long: "the room now reports its head as a commit of the task's run", Next: ""},
	"reentered_new_head":            {Short: "its author pushed a new head, which is …", Long: "its author pushed a new head, which is decided from the start", Next: ""},
	"reentered_policy":              {Short: "policy-bot now passes the head it was h…", Long: "policy-bot now passes the head it was handed off at", Next: ""},
	"reentered_ready":               {Short: "marked Ready for review, decided again", Long: "a maintainer marked this draft pull request Ready for review, so the gate decides it again", Next: "nothing to do: the gate decides the pull request again"},
	"reentered_unheld":              {Short: "a maintainer removed factory/hold, so t…", Long: "a maintainer removed factory/hold, so the gate decides it again", Next: ""},
	"reentered_unpaused":            {Short: "the pause lifted, decided again", Long: "the class's pause lifted, so the gate decides it again", Next: ""},
	"release_age_pending":           {Short: "the release is too new", Long: "the release age check has not passed yet", Next: "nothing to do: the task goes on when the release age check passes"},
	"release_age_red":               {Short: "the release age check failed", Long: "the release age check failed, or was not posted by the adopted login", Next: ""},
	"required_stage_missing":        {Short: "a required stage did not pass", Long: "a stage the merge policy requires has no passing result on this commit", Next: ""},
	"rereview_verdict_stale":        {Short: "the factory moved its head after the ap…", Long: "the factory moved its head after the approval, so it is reviewed again", Next: ""},
	"resume_budget":                 {Short: "no budget to resume the task", Long: "the sandbox was lost and the task's token budget cannot cover another run", Next: ""},
	"resumes_exhausted":             {Short: "the sandbox was lost again and the auto…", Long: "the sandbox was lost again and the automatic resumes are used up", Next: ""},
	"revert_requested":              {Short: "a maintainer asked for a revert", Long: "a maintainer asked for a revert", Next: ""},
	"review_posted":                 {Short: "the review verdict was posted on the PR", Long: "the read-only reviewer posted its verdict on the pull request", Next: ""},
	"review_ref_invalid":            {Short: "the review pull request ref is invalid", Long: "the review task does not name a valid pull request number", Next: ""},
	"review_rounds_exhausted":       {Short: "the reviewer still wants changes", Long: "the reviewer still asked for changes after the last review round", Next: "read the reviewer's last verdict in the room; if it is right, a maintainer comments `/factory retry`, else review and merge it yourself"},
	"reviewer_verdict_missing":      {Short: "no reviewer read this change", Long: "no reviewer read this change, and the checks of its policy do not judge it", Next: ""},
	"revoked":                       {Short: "the run was stopped by hand", Long: "the run was stopped by hand", Next: ""},
	"room_log_too_long":             {Short: "the room's log was too long to read to …", Long: "the room's log was too long to read to its end", Next: ""},
	"room_log_unreadable":           {Short: "the room's log, which holds the review …", Long: "the room's log, which holds the review verdict, could not be read", Next: ""},
	"rooms_crd_outdated":            {Short: "the cluster's Rooms CRD is older than t…", Long: "the cluster's Rooms CRD is older than the factory and refuses a system: member; an operator must refresh the CRD", Next: ""},
	"run_lost":                      {Short: "the run disappeared", Long: "the run disappeared", Next: ""},
	"run_refused":                   {Short: "the cluster refused the run", Long: "the cluster refused the run's claim on a field other than the loop policy, so no run started; the factory log names the field", Next: ""},
	"run_unschedulable":             {Short: "the cluster never admitted the run", Long: "the cluster never admitted the task's run in time", Next: ""},
	"scope_changed":                 {Short: "the revision changed the task's scope", Long: "the revision took a path the task names out of the pull request: a maintainer must confirm the scope change", Next: "read the revision in the pull request; if dropping that path is right, a maintainer merges it, else submits Request changes again"},
	"scoper_failed":                 {Short: "the scope was not checked", Long: "the scoper failed before it checked the scope (scope not checked), so the implementer was not started", Next: ""},
	"secret_scan_red":               {Short: "the secret scan found a credential", Long: "the secret scan found a live credential in the pull request", Next: "a maintainer revokes the leaked key and closes the pull request; the factory does not retry"},
	"shadow_would_arm":              {Short: "it would merge, the gate is in shadow", Long: "it would auto-merge, and the merge gate is in shadow", Next: ""},
	"shadow_would_require_approval": {Short: "a shadow policy would merge, except a p…", Long: "a shadow policy would merge, except a path needs a maintainer approval", Next: ""},
	"skill_invalid":                 {Short: "the bound Agent Skill failed validation", Long: "the bound Agent Skill file failed validation or could not be read as a regular file", Next: "a maintainer fixes the skill file on the default branch and retries"},
	"skill_missing":                 {Short: "the bound Agent Skill was not found", Long: "the bound Agent Skill file is missing from the default branch", Next: "a maintainer restores the skill file on the default branch and retries"},
	"split_proposed":                {Short: "a split is proposed", Long: "the scoper proposes to split the task into parts, and a maintainer decides", Next: "a maintainer comments `/factory split` to approve the parts, or `/factory retry` to run the task whole"},
	"stale":                         {Short: "the pull request had no maintainer acti…", Long: "the pull request had no maintainer activity (a review, a comment or a push) for 14 days", Next: "label the issue `factory/ready` again to start over, if the change is still wanted"},
	"stalled":                       {Short: "the run made no commit", Long: "the run made no commit within its step limit, a judge continuation added none within its time box, or two continuations in a row added none", Next: "make the issue narrower (the file and the expected result), then a maintainer comments `/factory retry`"},
	"steering_path":                 {Short: "changes a steering note", Long: "it changes a steering note, which only a maintainer on the default branch may do", Next: ""},
	"stopped_by_annotation":         {Short: "an operator stopped it", Long: "an operator stopped it", Next: ""},
	"stopped_by_label":              {Short: "a maintainer applied factory/stop", Long: "a maintainer applied factory/stop", Next: ""},
	"stopped_by_slack":              {Short: "a maintainer stopped it from Slack", Long: "a maintainer stopped it from Slack", Next: ""},
	"stuck":                         {Short: "the run showed no activity", Long: "the run showed no activity for 10 minutes", Next: ""},
	"superseded":                    {Short: "a new factory/ready replaced it", Long: "a new factory/ready replaced it", Next: ""},
	"task_active":                   {Short: "a task for this issue is still running", Long: "a task for this issue is still running", Next: "wait for the running task to end, or stop it with the label `factory/stop`, then label the issue again"},
	"task_not_ended":                {Short: "the task is still running, and its prop…", Long: "the task is still running, and its proposal is final only once it ends", Next: ""},
	"text_too_long":                 {Short: "the issue text is longer than the facto…", Long: "the issue text is longer than the factory accepts (14 KiB)", Next: ""},
	"access_start_inactive":         {Short: "write access starts nothing here yet", Long: "this repository lets anyone with write access start a task, but the factory does not enforce per-person daily caps yet, so only its maintainers start tasks", Next: "ask a maintainer to label the issue, or your platform team to enforce per-person daily caps"},
	"unauthorised_labeller":         {Short: "only a maintainer's factory/ready start…", Long: "only a maintainer's factory/ready starts a task", Next: "ask a maintainer of the repository to label the issue `factory/ready`"},
	"unauthorised_stopper":          {Short: "only a maintainer's factory/stop stops …", Long: "only a maintainer's factory/stop stops a task", Next: ""},
	"unsanitisable":                 {Short: "the issue text could not be made safe f…", Long: "the issue text could not be made safe for an agent to read; simplify its markup", Next: "remove raw HTML and unusual markup from the issue, then label it `factory/ready` again"},
	"upkeep_path":                   {Short: "changes an upkeep prompt or skill", Long: "it changes an upkeep routine prompt or bound skill, which only a maintainer on the default branch may do", Next: ""},
	"skill_path":                    {Short: "changes a run skill", Long: "it changes a skill under .agents/skills/, which only a maintainer on the default branch may do", Next: ""},
	"skill_security":                {Short: "a skill security finding", Long: "the skill security scan found a high-severity issue or could not run at this head; a maintainer who has read it overrides with /factory skill-override <head> <reason>", Next: "read the scan comment, then override with /factory skill-override <head> <reason> or push a fix"},
	"verdict_missing":               {Short: "it recorded no verdict", Long: "it recorded no verdict", Next: ""},
	"unchecked_change":              {Short: "a changed file is not prose", Long: "it changes a file that is not prose, and nothing checks what the change means", Next: ""},
	"uncommitted_no_pr":             {Short: "edited, never committed: work lost", Long: "the agent edited files but never committed them, so its work was lost with the sandbox and no pull request was opened", Next: ""},
	"verdict_stale":                 {Short: "the review verdict is for an older head", Long: "the reviewer's approval was not for the pull request's current head", Next: "a maintainer reviews the current head, or the factory asks for a new review"},
	"waiting_active_tasks":          {Short: "waiting for other tasks to finish", Long: "the factory's cap on active tasks is reached", Next: ""},
	"waiting_broker_permission":     {Short: "waiting for the broker's permission", Long: "the broker does not let the factory write to rooms yet", Next: ""},
	"waiting_daily_budget":          {Short: "waiting for tomorrow's budget", Long: "a daily budget in dollars is spent: the factory's, or that of the person it is charged to", Next: "nothing to do: it resumes after 00:00 UTC"},
	"waiting_dependency":            {Short: "waiting for another issue", Long: "another issue comes first, and its work is not done yet", Next: "nothing to do: it starts once that issue is merged, or closed as completed"},
	"waiting_project_amount":        {Short: "waiting: its project's amount is used up", Long: "what is left of its project's amount does not cover a run", Next: "add to the amount on the project's page, or wait: a running task of the project may leave enough"},
	"waiting_project_paused":        {Short: "waiting: its project is paused", Long: "someone paused the project, or its umbrella issue is closed", Next: "nothing to do: it starts once someone resumes the project, on the project's page"},
	"waiting_task_limit":            {Short: "waiting: today's tasks are used", Long: "the factory started as many tasks today as it may", Next: "nothing to do: it starts after 00:00 UTC"},
	"waiting_human_driver":          {Short: "a person drives its room; the hold ends…", Long: "a person drives its room; the hold ends when they hand the driver back or their lease lapses", Next: ""},
	"waiting_human_priority":        {Short: "waiting behind a human task", Long: "a human task is waiting for the run slot ahead of this upkeep task", Next: "nothing to do: it starts once the queued human tasks clear"},
	"waiting_review_wip":            {Short: "waiting for a review slot", Long: "the reviewers are at their limit of pull requests in review", Next: ""},
	"waiting_revision_first":        {Short: "letting a revision run first", Long: "a revision of another task runs before new intake", Next: "nothing to do: it starts once no revision waits for the slot"},
	"waiting_room_busy":             {Short: "another run in its room is still going;…", Long: "another run in its room is still going; the hold ends when that run ends", Next: ""},
	"waiting_room_log":              {Short: "waiting for the room's log", Long: "the room's log is not open on the broker yet", Next: ""},
	"waiting_run_slot":              {Short: "waiting for a run slot", Long: "the factory runs its tasks one at a time and another one has the slot", Next: ""},
	"waiting_upkeep_review_wip":     {Short: "waiting for an upkeep review slot", Long: "upkeep pull requests are at their limit in review", Next: "nothing to do: it starts once an open upkeep pull request closes"},
}

var policyBotWords = map[string]string{
	"policy_absent":    "the merge policy has not evaluated the pull request",
	"policy_pending":   "the merge policy is not ready",
	"reentered_policy": "the merge policy now passes the head it was handed off at",
}

// DeveloperReasons are the reasons a developer meets most (developer review gap 8): each names a
// next step a developer or a maintainer takes on GitHub, in the room or with maku.
// The merge hand-offs (class_unarmed, shadow_would_arm, merge_gate_off, human_commit_in_pr) are left
// out: summary.Waiting words their next step for the pull request at hand.
var DeveloperReasons = []string{"ci_red", "not_mergeable", "budget-person", "budget-run", "budget-task", "stalled", "not_met",
	"unauthorised_labeller", "edited_after_label", "unsanitisable", "task_active", "judge_impossible", "scope_changed",
	"changes_requested", "review_rounds_exhausted", "stale", "split_proposed", "ci_cancelled", "policy_pending",
	"head_moved"}

// approvalMerges is when a maintainer's approval merges a refused pull request: merge.approveToMerge
// on, and never one the factory adopted.
const approvalMerges = "where `approveToMerge` is on, approving an agent's pull request merges it"

// reviewAndMerge is the step that holds in every repository.
const reviewAndMerge = "a maintainer reviews it and merges it by hand; " + approvalMerges

// policySteps are the next steps the reference and the web reasons list give for a merge hand-off. They
// are not the table's own Next: a live task's step is worded for its pull request (summary.Waiting),
// and a sentence in the table would replace it. Each step clears its reason
// (TestTheNextStepOfARefusalClearsIt in the reconciler).
var policySteps = map[string]string{
	"approval_required":             "a maintainer reads the files that need approval and merges it by hand; " + approvalMerges,
	"approval_stale":                "a maintainer approves the current head",
	"audit_pending":                 "a maintainer answers the open pull requests labelled `factory/audit:` and this policy's name, or merges this one by hand",
	"audit_sample":                  "a maintainer merges it unchanged if they agree; changing it first, or closing it, records a wrong call",
	"auto_merge_cap":                "a maintainer merges it by hand; where `approveToMerge` is on, an agent's pull request also merges on approval or after midnight UTC",
	"class_mismatch":                reviewAndMerge,
	"class_paused":                  "a maintainer reviews and merges it; merges without a revert lift the pause",
	"class_unarmed":                 reviewAndMerge,
	"closes_parent":                 "remove the parent issue's closing word from the pull request, then a maintainer merges it by hand; " + approvalMerges,
	"file_added_or_deleted":         reviewAndMerge,
	"file_not_allowed":              reviewAndMerge,
	"file_protected":                "a maintainer with the ruleset bypass reviews it and merges it by hand",
	"gate_path":                     "a maintainer with the ruleset bypass reviews it and merges it by hand; an approval does not merge it",
	"head_unreported":               "a maintainer reviews the current head and merges it by hand",
	"holdout_red":                   "run the failed check again, then a maintainer merges it by hand; " + approvalMerges,
	"label_missing":                 "a maintainer reviews it and merges it by hand",
	"label_not_adopted":             "a maintainer reviews it and merges it by hand",
	"no_policy_matched":             reviewAndMerge,
	"patch_too_large":               reviewAndMerge,
	"policy_absent":                 "get policy-bot to pass this head, or a maintainer merges it by hand; an adopted pull request also needs a new head",
	"policy_invalid":                "fix the policy file (`maku repo lint`), then a maintainer merges it by hand; " + approvalMerges,
	"policy_pending":                reviewAndMerge,
	"policy_unavailable":            "nothing at first: the factory reads it again; if it lasts, run `maku repo check owner/name`",
	"release_age_red":               "a maintainer merges it by hand once the release is old enough, or the bot's next push brings it back to the gate",
	"reviewer_verdict_missing":      reviewAndMerge,
	"shadow_would_arm":              "merge it unchanged if you agree, which counts toward promotion; request changes if you do not",
	"shadow_would_require_approval": "a maintainer reads the files that need approval and merges it by hand; this does not count as an agreed decision",
	"unchecked_change":              reviewAndMerge,
	"skill_path":                    "a maintainer with the ruleset bypass reviews it and merges it by hand; an approval does not merge it",
}

// PolicyReasons are the merge gate's policy reasons, in the order the reference lists them
// (hack/gen-reasons.go): each has its own next step.
var PolicyReasons = []string{
	"held", "policy_unavailable", "policy_invalid", "approval_required",
	"shadow_would_require_approval", "shadow_would_arm", "no_policy_matched",
	"reviewer_verdict_missing", "file_not_allowed", "file_protected", "file_added_or_deleted",
	"patch_too_large", "class_mismatch", "holdout_red", "holdout_pending", "proof_fields",
	"proof_unseen", "proof_red", "proof_unreadable", "proof_pending", "release_age_red",
	"release_age_pending", "label_missing", "label_not_adopted", "approval_stale",
	"head_unreported", "changes_requested", "policy_pending", "policy_absent", "gate_path",
	"class_paused", "auto_merge_cap", "audit_sample", "audit_pending", "unchecked_change", "skill_path", "skill_security",
}

// For returns a reason's words. policyBot enables legacy policy-bot wording; it is off by default.
func For(code string, policyBot ...bool) Words {
	w, ok := table[code]
	if !ok {
		w.Long, w.Short = code, code
	}
	if w.Short == "" {
		w.Short = w.Long
	}
	if short := []rune(w.Short); len(short) > 40 {
		w.Short = string(short[:39]) + "…"
	}
	if w.Next == "" {
		w.Next = cmp.Or(policySteps[code], "a maintainer reviews the task and chooses the next step")
	}
	if replacement, legacy := policyBotWords[code]; legacy && (len(policyBot) == 0 || !policyBot[0]) {
		w.Long = replacement
	}
	return w
}

// Next returns the table's own next step, or false when the phase supplies its default.
func Next(code string) (string, bool) {
	w, ok := table[code]
	return w.Next, ok && w.Next != ""
}

// Codes lists every known reason, sorted.
func Codes() []string {
	out := make([]string, 0, len(table))
	for code := range table {
		out = append(out, code)
	}
	slices.Sort(out)
	return out
}

// Longs returns the long wording for codes that this table knows.
func Longs(codes ...string) map[string]string {
	out := make(map[string]string, len(codes))
	for _, code := range codes {
		if words, ok := table[code]; ok {
			out[code] = words.Long
		}
	}
	return out
}

// Markdown renders a documentation table from the same words the product serves.
func Markdown(codes ...string) string {
	var b strings.Builder
	b.WriteString("| Reason | Means | Next step |\n|---|---|---|\n")
	for _, code := range codes {
		w := For(code)
		fmt.Fprintf(&b, "| `%s` | %s | %s |\n", code, w.Long, w.Next)
	}
	return b.String()
}
