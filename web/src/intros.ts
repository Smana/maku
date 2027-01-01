// SPDX-License-Identifier: Apache-2.0

// The one sentence under each page's title, and the page of the docs that says the rest.

const DOCS = "https://maku.build/docs/";

export interface Intro { text: string; docs: string }

export const INTROS = {
  rooms: { text: "Each room is one task: what the agent does, what it cost, and what it needs from you.", docs: `${DOCS}use/interfaces/web-ui/` },
  projects: { text: "A project follows one umbrella issue and the tasks under it.", docs: `${DOCS}use/repositories/projects/` },
  plan: { text: "Read the plan, then start it. To change an issue's text, ask your coding agent.", docs: `${DOCS}use/workflow/plans-and-splits/` },
  policies: { text: "A policy says which pull requests Maku may merge on its own, and which wait for you.", docs: `${DOCS}use/automation/policies-pages/` },
  approvalMemory: { text: "A rule lets Maku merge a change like one you already approved.", docs: `${DOCS}use/automation/policies-pages/` },
  repository: { text: "How this repository's pull requests are merged, and what Maku decided lately.", docs: `${DOCS}use/automation/policies-pages/` },
  policy: { text: "What this policy lets through, and the repositories that use it.", docs: `${DOCS}use/automation/merge-policies/` },
  decisions: { text: "Every decision Maku recorded on this pull request, with what it read.", docs: `${DOCS}use/automation/merge-policies/` },
  routines: { text: "A routine looks for one kind of upkeep on a schedule and opens the pull request that does it.", docs: `${DOCS}use/automation/routines-web-ui/` },
  catalog: { text: "The routines this install offers. Set one up on a repository to start it.", docs: `${DOCS}use/automation/routines-web-ui/` },
  routine: { text: "When this routine runs, what it did, and what it cost.", docs: `${DOCS}use/automation/routines-web-ui/` },
  routineEditor: { text: "When this routine runs, what it may do and how much it may spend.", docs: `${DOCS}use/automation/routines-web-ui/` },
  system: { text: "How this install is set up, and who you are on it.", docs: `${DOCS}install/` },
  workflows: { text: "What runs when you start a task. When a task fails, it moves on to the next workflow once.", docs: `${DOCS}use/workflow/writing-a-good-task/` },
} satisfies Record<string, Intro>;
