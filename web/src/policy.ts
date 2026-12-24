// SPDX-License-Identifier: Apache-2.0

// The room page's Merge policy fold (merge policy view D8): the class that governs the task, its
// mode and conditions, what it takes to merge, the gate's decision and the repository's classes,
// from summary/v1's status.policy. Read-only: the policy is the factory's GitOps config. Every
// string goes in as text.

import { el } from "./controls";
import { approvalRuleHref, repoPath, summaryRepository, type Summary } from "./summary";

type Policy = NonNullable<Summary["status"]["policy"]>;
type Conditions = NonNullable<Policy["conditions"]>;

function conditionWords(c: Conditions | undefined, approve: boolean): string[] {
  const out: string[] = [];
  const list = (label: string, l?: string[]) => { if (l?.length) out.push(`${label} ${l.join(", ")}`); };
  if (c?.diffShape) out.push(`diff shape ${c.diffShape}`);
  if (c?.maxPatchFiles) out.push(`at most ${c.maxPatchFiles} files`);
  if (c?.maxModifiedLines) out.push(`at most ${c.maxModifiedLines} changed lines`);
  if (c?.modifyOnly) out.push("modifies only");
  list("allowed files", c?.allowedFiles);
  list("protected files", c?.protectedFiles);
  list("holdout checks", c?.holdoutChecks);
  if (c?.maxPerDay) out.push(`at most ${c.maxPerDay} merges a day`);
  list("adopts", c?.adoptLogins);
  if (c?.requiredLabel) out.push(`needs label ${c.requiredLabel}`);
  if (c?.oracle) out.push("oracle-backed");
  if (approve) out.push("approve to merge");
  return out;
}

// mergeMode is the Now band's merge chip: the class and its mode, and who merges in a few words,
// the short form of the broker's sentence (internal/summary PolicyHow, which policy.how carries in
// full). mode keys the chip's colour: live, shadow, unarmed, or off when the gate is.
export function mergeMode(p: Policy): { mode: string; label: string; gloss: string } {
  if (p.gateOff) return { mode: "off", label: "gate off", gloss: "a maintainer merges" };
  const human = p.approveToMerge ? "a maintainer's approval merges" : "a maintainer merges";
  const gloss = p.mode === "live" ? `merges on its own once its conditions hold${p.approveToMerge ? ", or on a maintainer's approval" : ""}`
    : p.mode === "shadow" ? `the gate only records; ${human}` : human;
  return { mode: p.mode, label: `${p.class || "no class"} · ${p.mode}`, gloss };
}

function headline(p: Policy): string {
  return p.gateOff ? "Merge policy · gate off" : `Merge policy · ${p.class || "no class"} · ${p.mode}`;
}

// renderPolicy fills root with the fold, or empties it when the summary carries no policy.
export function renderPolicy(root: HTMLElement, s: Summary): void {
  const p = s.status.policy;
  if (!p) {
    root.replaceChildren();
    return;
  }
  const repo = summaryRepository(s);
  const prNumber = s.status.pr?.number;
  // A summary refresh rebuilds the fold: keep it open for someone reading it.
  const d = el("details", { className: "policy", open: !!root.querySelector<HTMLDetailsElement>("details.policy")?.open });
  d.dataset.block = "policy";
  const words = conditionWords(p.conditions, !!p.approveToMerge);
  d.append(el("summary", { textContent: headline(p) }),
    el("p", { className: "policy-conditions", textContent: `Conditions: ${words.length ? words.join(" · ") : "none declared"}` }),
    el("p", { className: "policy-how", textContent: `To merge: ${p.how}` }));
  if (p.decision) d.append(el("p", { className: "policy-decision", textContent: `Decision: ${p.decision}` }));
  if (repo) {
    const links = el("p", { className: "policy-links" });
    if (p.class) {
      links.append(el("a", {
        className: "policy-class-link",
        href: `/policies/${repoPath(repo)}#class-${encodeURIComponent(p.class)}`,
        textContent: `Policy: ${p.class}`,
      }));
    } else {
      links.append(el("a", {
        className: "policy-class-link",
        href: `/policies/${repoPath(repo)}`,
        textContent: "Repository policies",
      }));
    }
    if (prNumber && prNumber > 0) {
      links.append(el("a", {
        className: "policy-decision-link",
        href: `/policies/${repoPath(repo)}/decisions/${prNumber}`,
        textContent: `PR #${prNumber} decisions`,
      }));
      // A rule lets a live policy merge what it held: nothing to create one for otherwise.
      if (p.class && !p.gateOff && p.mode === "live" && s.status.phase === "AwaitingHuman") {
        links.append(el("a", {
          className: "policy-rule-link",
          href: approvalRuleHref(repo, p.class, prNumber),
          textContent: "Create approval rule",
        }));
      }
    }
    d.append(links);
  }
  if (p.classes?.length) {
    const ul = el("ul", { className: "policy-classes" });
    for (const c of p.classes) {
      const li = el("li");
      const rest = [c.mode, c.adopted ? "adopted" : ""].filter(Boolean).join(" · ");
      if (repo) {
        li.append(el("a", {
          href: `/policies/${repoPath(repo)}#class-${encodeURIComponent(c.name)}`,
          textContent: c.name,
        }));
        if (rest) li.append(` · ${rest}`);
      } else {
        li.textContent = [c.name, c.mode, c.adopted ? "adopted" : ""].filter(Boolean).join(" · ");
      }
      ul.append(li);
    }
    d.append(el("p", { className: "hint", textContent: "Repository classes" }), ul);
  }
  if (p.truncated) d.append(el("p", { className: "policy-truncated hint", textContent: "Some entries were left out: the list is longer than the room carries." }));
  root.replaceChildren(d);
}
