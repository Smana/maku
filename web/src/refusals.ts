// SPDX-License-Identifier: Apache-2.0

// What the broker and the factory refuse with, in words: every bounded code an API answer or an act's
// ack can carry. The task and policy reasons are reasons.ts's, generated from the factory's own table.
// test/refusals.test.ts reads the Go that sends them and fails on a code with no words here.

export const REFUSALS: Record<string, string> = {
  // A room's acts.
  not_permitted: "Not allowed: your role in this room, or this client, does not permit it; or the factory refused you a run.",
  stale_epoch: "Someone else holds the driver token now. The page shows the new holder; try again if it still applies.",
  rate_limited: "Too many actions at once (10 a second), or forks (3, then one a minute). Wait and retry.",
  no_running_run: "No run is running, so there is nothing to steer or interrupt. Queue it for the next run instead.",
  room_busy: "A run is already running here, or one was just requested and has not joined yet.",
  reviewer_needs_pr: "A reviewer needs a pull request: give its URL, since no agent handoff or verdict names one.",
  over_budget: "The factory refused the run: you are over your budget.",
  factory_unavailable: "The run could not be requested right now. Retry.",
  bad_action: "The broker refused the request as malformed. Check its fields, then retry.",
  not_queued: "That message was already delivered or removed.",
  sealed: "This room is sealed: it takes no more actions, and only its owner or an admin may fork it.",
  conflict: "The room changed at the same moment. Retry.",
  log_unavailable: "The room's log is unavailable right now. Retry.",
  already_decided: "Another approver decided first.",
  approval_expired: "The request expired before your decision reached the broker. The agent was told no.",
  four_eyes: "This room needs an approver who did not prompt the turn.",
  access_unverified: "GitHub could not confirm you write to this room's repository, which a protected-path push needs. Retry.",
  too_large: "Forking here copies over 5,000 events or 32 MiB. Fork from an earlier message.",
  not_maintainer: "Only the task's owner or a maintainer of its repository, with write on it, cancels it.",
  not_linked: "Your account is not linked to GitHub: link it, then retry.",
  not_running: "The task has already ended.",
  not_escalated: "The task is not waiting for a retry.",
  no_deeper_workflow: "This task has no deeper workflow to step up to.",
  deeper_over_cap: "This task's cap leaves no room for the deeper workflow. To run it, start a new task with it (New task, or maku start --workflow <name>), which shows its cost before you confirm.",
  task_cap_holds: "The task's cap leaves less than a whole run, so a retry would only stop again: raise the cap on a new task.",
  unknown_task: "The factory has no task for this room.",
  act_not_enabled: "This action is not enabled on this broker.",
  steer_cap: "You have reached the steer limit for this run (10). Your note was queued for the next run instead.",
  unsigned_steer_disabled: "Live steering from chat requires a signed transport.",

  // Policies, promotions and exceptions.
  not_a_maintainer: "Only a maintainer of the repository (write on GitHub) may do this.",
  not_an_operator: "Only a platform operator may decide an exception.",
  not_eligible: "Fewer agreed decisions than the minimum since the last wrong call, or no passed drill: the lines under the policy say what to do next.",
  not_promotable: "The policy is neither in shadow nor a demoted one of the repository's own policy file, or is not served from a Repository.",
  promotion_open: "The policy already has an open promotion. Merge or close it first.",
  // The factory's promotion refusals the broker forwards (RP5, RP12, RP13), as the reference's refusal table says them.
  policy_moving: "The factory has not read the latest policy file yet. Try again after its next read, within five minutes.",
  no_write_connection: "The factory has no connection that can write to this repository, so it cannot open the promotion pull request. Connect a merger App and set its login (merge.mergerLogin), or connect the factory App.",
  promotion_superseded: "Another request or the factory moved this promotion on while it was opening, or its pull request was closed or pushed to. Read the policy's promotion with maku policy explain, then promote again once none is open.",
  promotion_branch_exists: "A promotion branch for this policy is left on the repository. Delete it, then promote again.",
  no_repository_object: "This repository has no Repository object to record the promotion on. Serve the repository from a Repository.",
  requester_too_long: "Your principal is longer than the 64 characters a promotion records. Promote from an account with a shorter principal.",
  promotion_unavailable: "The factory could not be reached, or refused for a reason that is not about the promotion. Retry later; if it persists, check the factory's logs and its connection to the broker.",
  exception_unusable: "The exception is not an approved, unexpired one of this policy.",
  minimum_not_below: "An exception's minimum is below the configured one, and at least 1.",
  justification_length: "A justification is 20 to 2,000 characters.",
  already_moved: "That record has already moved.",
  evidence_unavailable: "The evidence could not be read from GitHub. Retry.",
  evidence_pending: "The evidence is still being read from GitHub. Wait for it, then retry.",
  not_found: "Not found, or not readable with your GitHub access.",
  bad_decision: "An exception is approved or refused, nothing else.",
  bad_state: "Unknown status filter.",
  kind_unknown: "Say whether it was wrong or fine.",
  no_such_class: "This repository has no policy of that name.",
  pr_and_reason_required: "Give the pull request and why.",
  pr_required: "Give the pull request.",
  records_unavailable: "The promotions and exceptions cannot be read right now. Retry.",
  snapshot: "The policies cannot be read right now. Retry.",
  self_approval: "Someone else must decide an exception you asked for.",

  // Any write from this page.
  bad_json: "The broker could not read the request. Reload the page, then retry.",
  cross_origin: "The request did not come from this site. Reload the page, then retry.",
  human_only: "Only a person signed in here may do this.",
  unsupported_media_type: "The broker could not read the request. Reload the page, then retry.",
  web_only: "This is done from this site only.",
  link_unverified: "Your GitHub link could not be checked right now. Retry.",
  on_behalf_of_is_sponsored_only: "Only a chat app acts for someone else.",

  // A policy's last decision, when nothing held it.
  armed: "nothing held it",
  clean: "nothing held it",

  // Approval rules, cluster access, stages and routines.
  bad_predicate: "A field of the rule is not valid. Check them, then retry.",
  bad_status: "Unknown status filter.",
  export_failed: "The export could not be written. Retry.",
  grant_state: "The rule changed. Reload, then retry.",
  grants_unavailable: "Approval rules cannot be read right now. Retry.",
  no_grant: "No such rule, or you may not read it.",
  capabilities_unavailable: "Cluster access cannot be read right now. Retry.",
  bad_last: "Give how many pull requests to try, as a number.",
  changes_or_definition: "Give changes or a definition, not both.",
  dry_run_unavailable: "The trial cannot run right now. Retry.",
  invalid_definition: "Your platform's config would refuse this.",
  repository_required: "Choose a repository.",
  stages_unavailable: "The workflows cannot be read right now. Retry.",
  tasks_unavailable: "The past tasks cannot be read right now. Retry.",
  unknown_workflow: "The factory has no workflow of that name. Reload the page.",
  workflow_required: "Choose a workflow.",
  bad_repository: "That is not a repository name.",
  bad_routine: "That is not a routine name.",
  bad_window: "The digest covers 1 to 30 days.",
  routines_unavailable: "Routines cannot be read right now. Retry.",

  // Why a workflow asked for was not applied.
  catalogue_unavailable: "The list of workflows could not be read.",
  class_no_profiles: "The policy it ran under took no workflow.",
  class_profile_fixed: "The policy it ran under fixed the workflow.",
  profile_conflict: "Two labels ask for different workflows. Keep one.",
  profile_internal: "The factory keeps that workflow for its own use.",
  profile_no_tests_paths: "That workflow needs to know where the repository's tests are.",
  profile_not_allowed: "The policy it ran under did not allow that workflow.",
  profile_not_offered: "This repository does not offer that workflow.",
  profile_unknown: "The factory has no workflow of that name.",

  // A repository the factory cannot work in, and a plan it cannot read.
  repository_not_allowed: "This factory does not work in that repository.",
  repository_not_owned: "This factory does not work in that repository.",
  repository_permission: "You need write access to the repository.",
  private_repository_unsupported: "Maku cannot plan work in a private repository here.",
  invalid_plan: "The plan is not valid. Revise it.",

  // the output check's (internal/hardening/outputs.go), read after "stopped it:"
  output_type: "a run may not write this kind of output",
  output_schema: "the request was malformed",
  output_cap: "the run had written its limit of these",
  output_text: "its text was too long or held characters it may not",
  output_target: "the task has no issue or open pull request to write to",
  output_unavailable: "GitHub refused it",
  output_expired: "it was not answered before the run ended",
  output_superseded: "a later push of the same run replaced it",
  secret_found: "it holds a secret",
  canary_leaked: "it holds a marker that must never leave the sandbox",
  protected_path_needs_approval: "it changes a file that needs a maintainer's approval",
  protected_path_blocked: "it changes a file no run may change",
  injection_suspected: "its text looks like an attempt to instruct an agent",
  classifier_unavailable: "the injection check did not answer",
  diff_unavailable: "its list of changed files could not be read whole",
  push_ref: "the push names another branch, or a tag",
  push_history: "the push does not build on the task's branch or its base",
  push_tree: "the push holds a submodule, a link out of the repository or a broken object",
  push_size: "the change is over its policy's size limits",
  approval_denied: "a maintainer denied it",
  would_wait: "it waits for a maintainer's approval",
};

// The model provider's errors, by the exception the harness names. The raw text folds beside it.
const PROVIDER: [RegExp, string][] = [
  [/RateLimit/, "The model provider refused a call: too many requests"],
  [/Authentication|PermissionDenied/, "The model provider refused the key"],
  [/ContextWindow/, "The conversation outgrew what the model can read"],
  [/ContentPolicy/, "The model provider refused the content"],
  [/Timeout/, "The model provider did not answer in time"],
  [/ServiceUnavailable|InternalServer|APIConnection|APIError|BadGateway/, "The model provider failed"],
  [/BadRequest|NotFound|UnprocessableEntity/, "The model provider could not use the request"],
];

export const providerText = (code: string): string =>
  PROVIDER.find(([re]) => re.test(code))?.[1] ?? "The agent's harness reported an error";
