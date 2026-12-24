// SPDX-License-Identifier: Apache-2.0

// The coordination panel: a parent's family (flow.coordination, already filtered for this viewer
// by the broker) drawn beside the run rail, never inside it. It reuses the rail's glyphs, persona
// labels and tones but none of the splitter's part vocabulary: a family is not a split. Every
// string goes in as text; only a C2 room id or a GitHub issue/PR URL becomes a link.

import { reasonText } from "./reasons";
import { explain } from "./settings-api";
import { plural, usd } from "./format";
import { outLink } from "./links";
import { SignInRequired } from "./api";
import { askInPlace, type ConfirmBox } from "./confirm-box";
import { button, el } from "./controls";
import { personaLabel, tone } from "./flow";
import { glyph, glyphFor } from "./glyphs";
import type { CoordinationConfirmation, CoordinationEdge, CoordinationFlow, CoordinationNode, CoordinationView } from "./summary";

const roomId = /^[a-z2-7]{8}$/;
const githubURL = /^https:\/\/github\.com\/[A-Za-z0-9._-]+\/[A-Za-z0-9._-]+\/(issues|pull)\/\d+$/;

function link(text: string, href: string, ok: boolean): HTMLElement {
  return ok ? el("a", { href, textContent: text, rel: "noopener noreferrer" }) : el("span", { textContent: text });
}

function label(n: CoordinationNode): string {
  return n.kind === "integration" ? `${n.id.replace(/^integration:/, "")} integration` : n.childID ?? n.id;
}

function state(n: CoordinationNode): string {
  if (n.phase) return n.phase;
  if (n.requiredConfirmation) return `awaiting ${n.requiredConfirmation} confirmation`;
  return n.kind === "integration" ? "not started" : "planned";
}

// renderCoordinationNode is one child or integration: its name, its state, and links to its own room and
// its GitHub issue or PR once filed. One that cannot start yet is drawn muted, and its state says why.
export function renderCoordinationNode(n: CoordinationNode): HTMLLIElement {
  const li = el("li", { className: "rail-coordination-node" });
  li.dataset.node = n.id;
  li.dataset.kind = n.kind;
  const role = n.roles[0] ?? "";
  li.dataset.tone = tone(role);
  const head = el("div", { className: "rail-coordination-head" });
  if (n.disabled) head.dataset.waiting = "";
  head.append(glyph(glyphFor(role, role)), el("span", { className: "rail-coordination-name", textContent: label(n) }));
  li.append(head);
  const meta = el("div", { className: "rail-coordination-meta" });
  if (n.repository) meta.append(el("span", { className: "rail-coordination-repo", textContent: n.repository }));
  meta.append(el("span", { className: "rail-coordination-state", textContent: [state(n), n.reason && reasonText(n.reason)].filter(Boolean).join(" · ") }));
  meta.append(el("span", { className: "rail-coordination-roles", textContent: n.roles.map(personaLabel).join(" → ") }));
  li.append(meta);
  const links = el("div", { className: "rail-coordination-links" });
  if (n.room) links.append(link("room", `/r/${n.room}`, roomId.test(n.room)));
  if (n.issueURL) links.append(githubURL.test(n.issueURL) ? outLink("issue", n.issueURL) : link("issue", "", false));
  if (n.prURL) links.append(githubURL.test(n.prURL) ? outLink("PR", n.prURL) : link("PR", "", false));
  if (links.childElementCount) li.append(links);
  return li;
}

function renderEdge(e: CoordinationEdge, names: Map<string, string>): HTMLLIElement {
  const li = el("li", { className: "rail-coordination-edge" });
  li.dataset.kind = e.kind;
  li.dataset.state = e.state;
  const what = e.kind === "artifact" ? e.name ?? "" : "integration";
  li.textContent = `${names.get(e.from) ?? e.from} → ${names.get(e.to) ?? e.to}: ${what} · ${e.state}`;
  return li;
}

export interface CoordinationPanel { el: HTMLElement; set(f?: CoordinationFlow, v?: CoordinationView): HTMLElement }

// The page's two hands: confirm posts one confirmation, refresh reads the summary again. A
// confirmation's answer is never applied here: the next summary is what the page shows.
export interface CoordinationControls {
  confirm(c: CoordinationConfirmation): Promise<void>;
  // recover performs the parent's one proposed recovery; absent, the panel offers none.
  recover?(r: { code: string; planVersion: number }): Promise<void>;
  refresh(): void;
}

function confirmation(v: CoordinationView, part: Pick<CoordinationConfirmation, "parent" | "child">): CoordinationConfirmation {
  return { plan: v.plan, planHash: v.planHash, ...part, planning: { attemptID: "", effectiveRequester: "",
    reservedMicroUSD: v.budget.planningReservedMicroUSD ?? 0, settledMicroUSD: v.budget.planningSettledMicroUSD ?? 0 } };
}

// A plan's own figures, as the factory's plan carries them; anything else is not a number to show.
const upTo = (micro: unknown) => (typeof micro === "number" && micro > 0 ? `Costs up to ${usd(micro)}.` : undefined);
const childBudget = (v: CoordinationView, id: string) =>
  (v.plan.children as { id?: string; budgetMicroUSD?: unknown }[] | undefined)?.find((c) => c.id === id)?.budgetMicroUSD;

// mountCoordinationPanel appends a hidden panel to root; set draws a family, or hides the panel
// when the room is not a coordination parent. With controls and a fully readable view, a node that
// waits for a confirmation offers it, bound to the exact plan, hash and fingerprint shown.
export function mountCoordinationPanel(root: HTMLElement, controls?: CoordinationControls): CoordinationPanel {
  const section = el("section", { className: "rail-coordination", hidden: true });
  section.setAttribute("aria-label", "Coordination");
  root.append(section);
  let drawn = ""; // what the panel shows, to skip a summary that moved something else
  let acts = new Map<string, HTMLElement>(); // the acts on show, by what each is bound to
  return {
    el: section,
    set(f, v) {
      section.hidden = !f;
      if (!f) { section.replaceChildren(); acts = new Map(); drawn = ""; return section; }
      const now = JSON.stringify([f, v]);
      if (now === drawn) return section; // nothing moved: the reader's focus and open box stay
      drawn = now;
      const had = section.contains(document.activeElement) ? document.activeElement as HTMLElement : null;
      const kept = new Map<string, HTMLElement>();
      const decide = controls && v && v.restrictedChildren === 0 && f.restrictedChildren === 0 && v.planHash === f.planHash ? controls : undefined;
      // An act keeps its place across summaries while what it is bound to is the same: a box the reader
      // opened stays open, and one whose plan, hash or fingerprint moved goes with its button.
      const press = (ask: Omit<ConfirmBox, "onCancel">, label: string, name: string, bound: unknown): HTMLElement => {
        const key = `${name} ${JSON.stringify(bound)}`;
        let host = acts.get(key);
        if (!host) {
          host = el("div", { className: "rail-coordination-act" });
          const b = button(label, name, () => askInPlace(b, ask));
          host.append(b);
        }
        kept.set(key, host);
        return host;
      };
      const say = (run: () => Promise<void>) => async () => {
        try { await run(); } catch (e) {
          if (e instanceof SignInRequired) throw e;
          throw new Error(`Not recorded. ${explain(e instanceof Error ? e.message : String(e))}`);
        } finally { decide!.refresh(); }
      };
      const head = el("h2", { className: "rail-coordination-title", textContent: `Coordination · plan v${f.planVersion} ${f.planHash.slice(0, 7)}` });
      const nodes = el("ol", { className: "rail-coordination-nodes" });
      nodes.append(...f.nodes.map((n) => {
        const li = renderCoordinationNode(n);
        const fp = v?.children.find((c) => c.id === n.childID)?.fingerprint;
        if (decide && v && n.requiredConfirmation === "child" && n.childID && fp) {
          const c = confirmation(v, { child: { childID: n.childID, childFingerprint: fp, planVersion: v.plan.version } });
          li.append(press({ title: `Authorize ${n.childID}?`,
            consequence: `Maku may open an issue in ${n.repository ?? "its repository"} and run agents there for this part of the plan.`,
            cost: upTo(childBudget(v, n.childID)), confirmLabel: "Authorize", onConfirm: say(() => decide.confirm(c)) },
          `Authorize ${n.childID}`, "coordination-authorize", c));
        }
        return li;
      }));
      const names = new Map(f.nodes.map((n) => [n.id, label(n)]));
      const edges = el("ul", { className: "rail-coordination-edges" });
      edges.append(...f.edges.map((e) => renderEdge(e, names)));
      section.replaceChildren(head);
      if (decide && v && f.nodes.some((n) => n.requiredConfirmation === "parent")) {
        const c = confirmation(v, { parent: { planHash: v.planHash } });
        section.append(press({ title: `Confirm plan v${v.plan.version}?`,
          consequence: `The plan becomes work: ${plural(v.children.length, "child", "children")}, each with its own pull request, once its repository's maintainer authorizes it.`,
          cost: upTo((v.plan.budget as { totalMicroUSD?: unknown } | undefined)?.totalMicroUSD), confirmLabel: "Confirm the plan",
          onConfirm: say(() => decide.confirm(c)) }, `Confirm plan v${v.plan.version}`, "coordination-confirm", c));
      }
      const rec = v?.recovery;
      if (decide?.recover && rec && /^[a-z][a-z_]{0,47}$/.test(rec.code)) {
        const r = { code: rec.code, planVersion: rec.planVersion };
        const what = reasonText(rec.code).replace(/\.$/, "");
        // The factory refuses these two here: they are a new version of the plan, and its confirmations.
        if (rec.code === "revise_plan" || rec.code === "increase_budget") {
          section.append(el("p", { className: "rail-coordination-next", textContent: `Next: ${reasonText(rec.code)} That takes a new version of the plan.` }));
        } else section.append(press({ title: `${what}?`, consequence: "Maku takes this one step on the plan shown here, and nothing else.",
          cost: "It may start another agent run, within the plan's budget.", confirmLabel: "Go ahead",
          onConfirm: say(() => decide.recover!(r)) }, what, "coordination-recover", r));
      }
      section.append(nodes);
      if (f.edges.length) section.append(edges);
      if (f.restrictedChildren > 0) {
        const n = f.restrictedChildren;
        section.append(el("p", { className: "rail-coordination-restricted", textContent: `${plural(n, "child", "children")} you cannot read` }));
      }
      acts = kept;
      if (had?.isConnected) had.focus();
      return section;
    },
  };
}
