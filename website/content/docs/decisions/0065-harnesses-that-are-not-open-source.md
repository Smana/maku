---
title: A harness that is not open source may be added by a user, never shipped by Maku
linkTitle: 0065 · Harnesses that are not open source
weight: 650
description: Accepted. Amends the harness part of ADR-0041. Open source stays the rule for what Maku ships and for its defaults. A user may add a harness that is not open source when Maku does not distribute it, it is off by default, and its model calls pass through the gateway with the same budget as any other run. OpenAI's Codex CLI is open source and is shipped as an opt-in harness.
lastVerified: 2026-12-23
---

**Status**: Accepted\
**Date**: 2026-12-22\
**Deciders**: Smana (Platform Owner)\
**Amends**: the harness part of [ADR-0041]({{< relref "/docs/decisions/0041-agent-sandbox-gvisor-al2023.md" >}}). Its runtime decision is unchanged\
**Related**: [Codex and Claude Code harness design](https://github.com/Smana/maku/blob/main/docs/superpowers/specs/2026-12-22-codex-and-claude-code-harness-design.md), [Codex harness]({{< relref "/docs/use/repositories/codex-harness.md" >}})

---

## Context

ADR-0041 chose OpenHands over headless Claude Code because Claude Code is not open source. OpenCode
came later as a second open source harness. Many teams already work with Codex or Claude Code, and a
factory that runs neither asks them to change agents before they can try it.

The two are not in the same position. The Codex CLI is Apache-2.0: Maku can build it into an image and
publish that image. Claude Code is under its vendor's commercial terms: whether an image that contains
it may be published is the vendor's answer to give.

ADR-0041's rule says nothing about a harness that a user adds to their own installation.

---

## Decision Drivers

- What Maku publishes can be read, rebuilt and redistributed by anyone
- A user's choice of agent is theirs, in their own cluster and under their own licence
- A dollar cap holds for every run, whichever agent makes the model calls

---

## Decision Outcome

> Open source stays the rule for what Maku ships and for its defaults. A user may add a harness that is not open source when Maku does not distribute it, it is off by default, and its model calls pass through the gateway with the same budget as any other run.

The images Maku publishes for Kubernetes stay fully open source: every program in them has an open
source licence. A test holds this: a harness that the code lists as not open source may be in no list
of published images.

Codex ships under this rule as an ordinary opt-in harness. It is never a default, and it runs only on
a model alias the gateway serves from the `openai` preset, because it speaks the Responses API only.

### Claude Code decision (2026-12-23)

**Decided by**: Smana (Platform Owner)

Maku will **not** add or maintain a Claude Code run harness.

Anthropic's [Claude Code legal and compliance terms](https://code.claude.com/docs/en/legal-and-compliance)
place running or packaging Claude Code in hosted sandboxes or other agent infrastructure under its
Commercial Terms of Service and require commercial clearance through Anthropic rather than a public
open-source grant. Maku will not pursue proprietary commercial licensing negotiations for a closed
harness binary.

- **Claude models remain supported** through Maku's open-source harnesses (OpenCode and OpenHands)
  calling Anthropic's standard Messages API through `maku-gateway`, with the same sandboxing and hard
  dollar caps.
- **Claude Code remains supported as an external client** that hands tasks to Maku through `/mcp`
  and `maku-handoff`.
- **Reconsider only if** Anthropic releases Claude Code under an open-source licence or publishes
  general public terms permitting open-source cluster/sandbox runners without commercial clearance.

---

## Consequences

**Positive**:
- A team can keep the agent it knows, with Maku's rooms, approvals and budgets around it
- The rule for what Maku publishes is now checked by a test instead of by memory

**Negative**:
- Each harness adds an image to build, a protocol to follow and a row in the test matrix
- Codex reaches one provider's models only, until the gateway serves the Responses API for others

**Reconsider when** a harness that is not open source changes its licence, or its vendor allows an
image that contains it to be published.
