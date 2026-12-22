# Codex, then Claude Code, as run harnesses: design

**Status:** design; carries decision A10 of the [adoption programme](2026-12-22-adoption-programme-design.md). **Scope:** two new values for a run's
harness, the gateway route Codex needs, and the decision record that allows an agent that is not open source. **Two plans:** Codex first; Claude Code
starts only after Codex is live and the owner has settled H7. **Not here:** Codex and Claude Code as *clients* that hand work to Maku, which exist.

Facts are as of `0249a9b3`, 2026-12-22. While the plans were written, both drivers ran offline against the real programs and a stub provider. Nothing
ran through the gateway, on a cluster or with a real model, so H1's proofs are still to do.

## Conclusion first

| | Codex | Claude Code |
|---|---|---|
| Licence | Apache-2.0 | Proprietary, under Anthropic's Commercial Terms |
| Model format | Responses only; Chat Completions is a hard error | Messages |
| Gateway today | **Not routed** | Routed, for `anthropic` aliases |
| Models it can use through the gateway | OpenAI at first | Claude only; other models are unsupported by the vendor |
| Who builds the image | Maku publishes it | **The user**, from a Dockerfile Maku publishes |
| Default | Off; opt-in like OpenCode | Off; opt-in |

Neither works with the open or self-hosted models that Maku's current users run. OpenCode stays the answer there, and the docs say so.

## H1. The cap comes first

A harness that can reach a model without passing through `maku-gateway`, or whose calls the meter cannot price, breaks the product's promise. So the first
slice of each harness is a proof, before any adapter:

1. A scripted session against a stub provider, through the real gateway, ends with a cost in the ledger that matches the stub's token counts within 1 %.
2. The run stops when it passes its dollar cap.
3. With egress limited to the gateway and the run's allow-list, the session completes: nothing else is needed, and every refused host is listed in the docs.

If any of the three fails, the harness stops there and the Compare page keeps showing the gap.

## H2. A Responses route on the gateway

- `maku-gateway` routes `/v1/responses` beside `/v1/chat/completions`, with the same identity check, model rewrite, price and metrics.
- **Only aliases backed by the `openai` provider get it.** There agentgateway passes Responses through unchanged. For any other provider, v1.8.1, the version pinned
  today and the latest stable, converts to Chat Completions and drops every tool that is not a function, Codex's `apply_patch` among them.
- Widening it needs an agentgateway release with the upstream fixes (pull requests 3482 and 5008, both open) **and** the contract tests passing on that provider.

## H3. How Maku drives Codex

**`codex app-server` over stdio.** It is the only surface with everything a room needs: streaming, a message in mid-turn, interrupt, approval requests and resume.
`codex exec --json` cannot be steered or interrupted, and rejects approvals.

OpenAI documents app-server as not supported for production. **Decision:** accept that, with the version pinned by digest, and an upgrade only through
contract tests that run the pinned program itself.

- The driver is a Python `HarnessDriver`, beside OpenCode's. It holds the stdio connection and offers the bridge the same loopback HTTP the bridge already reads,
  so the bridge needs neither a new transport nor a new mapping: the driver translates the events.
- Codex's own sandbox is off (`danger-full-access`): the run's sandbox is the boundary, and nesting two breaks under gVisor.
- Approvals go to the room, as for the other harnesses. With `danger-full-access` alone Codex asks for nothing, so the driver also sets the approval policy
  `untrusted`, and refuses to run if Codex answers with another. Roles map to tool permissions; an unknown role gets none.
- A Codex run cannot be suspended: its state dies with the pod. The same holds for Claude Code.
- Analytics, metrics export, feedback, update checks and web search are off in the image's configuration, and the first proof confirms it.
- The gateway token is read from its mounted file by a command, so it never appears in an argument or in the configuration file.

## H4. One list of harnesses

`openhands` and `opencode` are written out in more than sixty places, in Go, Python, charts, CRDs, CI and docs. Adding two values by hand would miss some, and a
missed one fails quietly: a metric counted under `openhands`, a tool shown as unknown.

**Decision:** before Codex, one Kubernetes-free Go package holds the list: name, image key, the providers it may use, whether it is open source. Go code asks it. Where a value must
stay literal (CRD markers, Python, chart templates, dashboards, CI matrices), a test compares it with the list. This slice changes no behaviour and ships alone.

## H5. Choosing a harness

Unchanged: the maintainer's `harness:<name>` label or the API field, then the evaluation cohort, then the factory's default. Three rules are added or extended:

| Case | Result |
|---|---|
| The harness cannot use the task's model alias | The whole task moves to the default harness, and says why. This is what happens today for OpenCode on Vertex. A new key, `runs.aliasPresets`, tells the factory which provider is behind an alias |
| The harness's image is not configured | The configuration is refused at startup, not at the first run |
| Several images are configured, none chosen | Today's order stays: OpenCode when its image is set, else OpenHands. A new harness is never chosen by the mere presence of its image |

## H6. When the docs may call Codex available

In order: unit and contract tests; the four roles against the provider matrix with no skipped cell; a run under gVisor; then ten live tasks through the evaluation cohort, compared with
OpenCode on merged pull requests, cost and stalls. The result is published whichever way it falls. The Compare page changes only after that.

## H7. Claude Code: what the owner settles first

These are legal questions that reading documentation does not answer. The Claude Code plan does not start before the owner has an answer to each:

1. **May Maku publish an image that contains the binary?** The [vendor's page](https://code.claude.com/docs/en/legal-and-compliance) sets conditions for preinstalling
   Claude Code in a product, and says nothing about a public registry. **Assumed: no.**
2. **Does Maku count as a competing product** under Anthropic's Commercial Terms, whose use restrictions bar building one? This also concerns the users who would accept those terms.
3. **Is one organisation key held by the gateway acceptable**, when the terms ask that each end user authenticates with their own? The same page lets a customer
   provision its own key for its own authorised users, which points to yes. It is not an answer.

A written answer from Anthropic settles them; the owner asks. If the answer is no, Claude Code stays out and the Compare page says why in one line.

## H8. Claude Code: how, if H7 allows it

- **The user brings it.** Maku publishes a Dockerfile and a base image without the binary. The user builds it, accepts the vendor's terms, pushes it to their own registry and sets
  `runController.images.claudeCode`. That key is empty in every values file Maku ships. The base image is `maku-byo`: the vendor bars its names from product
  names, and allows saying in plain text that a product runs Claude Code.
- **Claude models only**, on `anthropic` aliases, with an API key held by the gateway. Never a personal subscription.
- The gateway forwards the two Anthropic headers that Claude Code requires; today's in-pod proxy drops them.
- Non-essential traffic is off, and the WebFetch tool is not offered.
- H1's proofs run on the owner's machine, never in public CI, which may not hold the binary. CI runs the driver's unit tests.
- Prefer the vendor's Agent SDK to the raw command-line protocol, whose stability is undocumented. The plan checks the SDK's licence before relying on it.

## H9. The decision record

ADR-0041 rejected headless Claude Code because it is not open source. A new record, ADR-0065, amends that part only:

> Open source stays the rule for what Maku ships and for its defaults. A user may add a harness that is not open source when Maku does not distribute it, it is off by default, and its model
> calls pass through the gateway with the same budget as any other run.

It lands with the Codex work, so the rule is settled before anyone asks. It records that the Kubernetes images Maku publishes stay fully open source.

## Acceptance

1. H1's three proofs pass for Codex in CI, against the stub provider.
2. A Codex run is steered, interrupted, approved, resumed after a bridge restart, and ends with a reviewed pull request.
3. A task labelled `harness:codex` on a non-OpenAI alias runs on the default harness and says so.
4. Removing a name from the list in H4 makes a test fail for each literal copy.
5. No image, chart or script published by Maku contains or downloads Claude Code by default.

## Out of scope

Gemini CLI, Copilot CLI and Pi; Codex with ChatGPT sign-in; Claude Code with a subscription; a harness per role within one task.
