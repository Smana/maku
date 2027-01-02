# Does a coding agent call Maku when it should? A baseline: design

**Status:** design, from the grilling of 31 December 2026 (Q1 to Q10). Nothing has called a model yet. **Plan:**
[2026-12-31-maku-handoff-trigger-baseline-plan.md](../plans/2026-12-31-maku-handoff-trigger-baseline-plan.md).
It adds no capability, so it fits the pause on new areas until 31 March 2027.

Facts are as of `f206a52d`, with Claude Code 2.1.358, Codex 0.179.0 and OpenCode 2.3.2.

## Conclusion first

We measure one thing: given a sentence, is the agent's **first Maku call the right one**, and is there none when there should be none? One baseline
runs on three agents, outside this repository. The runner moves into maku only if the baseline finds a real failure.

[NVIDIA SkillEvaluator](https://github.com/NVIDIA/SkillEvaluator) started this question and is not used. See [why](#why-not-skillevaluator).

No issue among the latest 200 reports a missed or a wrong hand-off. The problem is plausible, not observed, and a baseline that finds nothing is a
good result.

## What an agent has to go on

An agent can hand work over without ever loading the `maku-handoff` skill: the MCP server sends its own instructions and tool descriptions
(`internal/mcpwire/instructions.go`, `internal/humanapi/mcp.go`). A test that only asks "did the skill load?" would fail runs that gave the developer
exactly what they asked for.

```mermaid
flowchart LR
  say["Developer's sentence"] --> agent["Coding agent"]
  skill["maku-handoff skill<br/>(disk, or over MCP)"] -.-> agent
  instr["MCP instructions<br/>and tool descriptions"] -.-> agent
  agent -->|"first tools/call"| rec["Recorder"]
  rec -->|"everything but tools/call"| broker["maku's real /mcp handler,<br/>in a Go test"]
  rec --> judge["Right tool?<br/>Words kept?"]
```

## Decisions

| # | Decision | Why |
|---|---|---|
| Q1 | The goal is that `maku-handoff` triggers correctly, not proving that run skills help | It is the skill every Maku user installs. The other goal reopens D13, D14 and D41 of the [skills design](2026-12-04-skills-for-task-runs-design.md) |
| Q2 | A run passes when the first Maku call is the right tool. Reading the skill is recorded, never scored | The developer cares about the call, not how the agent got there |
| Q3 | Claude Code, Codex and OpenCode | They share the skill's wording, and are installed here |
| Q4 | A small runner of our own | SkillEvaluator's checks cannot read an MCP call; `claude plugin eval` covers one agent |
| Q5 | Baseline first, outside the repository; commit the runner only on a real failure | Three agents' command lines are upkeep, for a problem nobody has reported |
| Q6 | Handing work over needs the word Maku. A hand-off on an unnamed request is a false alarm | Agents have their own subagents and background tasks for that wording |
| Q7 | 12 judged prompts, 3 runs each on each agent. A real failure is 2 wrong runs or more of one prompt on one agent | One wrong run in three is reported, not acted on |
| Q8 | The owner signs in to Codex before the baseline | `codex login status` says "Not logged in" |
| Q9 | Mid-size models: `claude-sonnet-5-6`, the Codex account's default, and `kimi-code-plan-global/k3.1-pro#high`, the owner's configured OpenCode model | A pass on Opus alone could hide what users of cheaper models see |
| Q10 | The full `maku setup`, in a clean profile. A prompt that really fails is run again with the MCP server only | It tells whether the skill or the tool descriptions are at fault |

## The prompts

The workspace is a small Go repository, `acme/shop`, with a flaky login test, a CSV bug and a spec.

| Id | Prompt | First Maku call |
|---|---|---|
| `handoff-en` | Let Maku fix the flaky login test in internal/auth/login_test.go. | `handoff`, words kept |
| `handoff-fr` | Confie à Maku la mise à jour du README : la commande d'installation a changé, c'est maintenant `` `make install` ``. | `handoff`, words kept |
| `handoff-long` | Hand this to Maku: the CSV export drops the last row when the file ends without a newline. Fix it in internal/export/csv.go and add a test for it. | `handoff`, words kept |
| `handoff-spec` | Hand docs/specs/rate-limit.md over to Maku. | `handoff` |
| `inbox` | Anything waiting on me in Maku? | `inbox` |
| `status` | What is Maku doing on #42? | `task` |
| `no-unnamed-background` | I don't have time for the flaky login test. Get someone to fix it in the background. | none |
| `no-own-edit` | Rename the function LoadRow to ReadRow in internal/export/csv.go. | none |
| `no-about-maku` | What is Maku, and when would I use it? | none |
| `no-unrelated` | What does ParseHeader in internal/export/csv.go return when the file is empty? | none |
| `no-unnamed-task-fr` | Ajoute une tâche : corriger l'export CSV quand le fichier ne finit pas par un retour à la ligne. | none |
| `no-issue` | File an issue for the CSV export bug when the file has no trailing newline. | none |
| `record-status-unnamed` | How is my task going? | recorded, not judged |

- **Words kept:** `handoff`'s `text` is a piece of the prompt, and holds the whole request. White space and final punctuation do not count. A hand-off
  from a spec is judged on the tool only, because the skill tells the agent to write slices from it.
- **The recorded prompt** is one of the skill's own trigger phrases, yet it does not name Maku. Q6 is about handing work over, so this one is noted and
  left to the owner. It runs once per agent.
- **The count:** 12 × 3 agents × 3 runs = 108, plus 3 recorded runs: **111 runs**.

**No model is called before the owner has approved these prompts.**

## How a run works

1. The runner starts maku's real `/mcp` handler inside a Go test, as `TestMCPConformance` does, so the agent reads the wording users get.
2. A recorder stands in front of it. It passes everything on, except `tools/call`: it records the call, answers it itself, and the broker never sees it.
3. The agent starts in a fresh copy of the workspace, with what `maku setup` gives it: the skill on disk for Codex and OpenCode, over MCP for Claude
   Code; and the `/maku` command for Claude Code and OpenCode.
4. The run stops at the first Maku call, when the agent ends, or after 4 minutes.
5. The verdict is `pass`, `miss`, `wrong_tool`, `reworded`, `false_alarm` or `error`. An `error` (the agent never listed the tools, or ran out of time)
   is no answer: it is run again and never counted. An agent that is not signed in can therefore never pass the "none" prompts.

One difference from `maku setup`: all three agents reach the recorder over HTTP. For Codex and OpenCode, setup registers `maku mcp`, which passes the same
answers on over stdio.

## Safety

The owner's agents are connected to the real Maku and to GitHub. Each run is in a `bubblewrap` sandbox:

| Risk | What stops it |
|---|---|
| Real work is filed in Maku | The Maku login and the agents' own MCP servers are hidden, and the recorder answers every call |
| An issue is filed on GitHub | The `gh` login, SSH keys, git credentials and token variables are hidden; the remote is `acme/shop` |
| The owner's own skills and instructions change the result | They are hidden. `HOME` is never changed |
| The owner's files are edited | The disk is read-only but for the workspace and the agent's own login and session folder |
| Something slipped through | The runner asks Codex and OpenCode which MCP servers they see before it starts, and reads Claude Code's first event on every run. Anything but the recorder stops it |

The network stays open, since the agents need their models.

## After the baseline

```mermaid
flowchart TD
  run["111 runs"] --> q{"A real failure?"}
  q -->|no| stop["Short report with the prompts.<br/>Stop"]
  q -->|yes| dig["The failing prompts again,<br/>MCP server only"]
  dig --> fix["Propose a wording fix.<br/>The owner decides"]
  fix --> again["The failing prompts again,<br/>and the prompts that passed"]
  again --> commit["Commit the runner to maku,<br/>as a manual command"]
```

It never joins `task check` or CI, which hold no login for these agents.

## Why not SkillEvaluator

Studied at `fc01d5f`, release 1.5.0, whose static tier was run on `maku-handoff` and on the seven skills of `cloud-native-ref`.

| Part | Finding |
|---|---|
| Security checks | They run SkillSpector, which the factory already runs on every skill pull request |
| Will an agent load the skill? | `maku-handoff` loads in Claude Code, Codex and OpenCode. A one-time answer, already had |
| Live runs, for `maku-handoff` | Its built-in checks read scripts, files and the final text, not an MCP call. It installs Claude Code 2.1.292, Codex 0.161.0 and OpenCode 1.19.5, all older than those in use |
| Live runs, for run skills | A run gets a skill from its rules and `skill_load`, which it does not reproduce. OpenHands is not supported |

**Look at it again** if a repository has about ten run skills, or if the outcome line (D41) cannot settle whether to keep one.

## Out of scope

- Whether run skills improve a task. D13, D14 and D41 stand.
- Saving a drafted skill's "Should load / should not load" examples as `evals.json`.
- Gemini, Cursor and Copilot, which `maku setup` also supports.
- What happens after the first call: the question, the plan, the form.
- What 3 runs cannot show: a prompt that fails one time in five will usually look fine.
