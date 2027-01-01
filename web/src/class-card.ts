// SPDX-License-Identifier: Apache-2.0

// One policy on its repository's page: a row saying what it merges, its mode, its progress and its next
// step, which opens to its binding, its evidence, its promotion and its exceptions. What holds for every
// policy of the repository is the page's to say, once. The broker decides every write: a button here is
// only a convenience it would also refuse.
// Runtime values come from settings-api.ts; settings.ts is imported for its types only, as it
// imports this module.

import { busy } from "./busy";
import { SignInRequired } from "./api";
import { labelled } from "./controls";
import { commandText } from "./commands";
import { askInPlace } from "./confirm-box";
import { reasonText } from "./reasons";
import { bindingAnchor } from "./binding-editor";
import { repositoryHref } from "./repository-page";
import { modeBadge } from "./badges";
import { copyButton } from "./copy";
import { grouped, plural, usd } from "./format";
import { outLink } from "./links";
import { personOf } from "./person";
import { modeMeaning } from "./policy-describe";
import { patternDetails } from "./policy-words";
import { meaningNode, sentenceNode } from "./sentence";
import { nextStep, stepNode } from "./policy-progress";
import { blockerLine, blockerLines, blockerList } from "./promote-blockers";
import { explain, explainRefusal, LADDER_LEGEND, policyState, post, timeText, trackRecord } from "./settings-api";
import type { Catalogue, CatalogueProfile, ClassReport, Evidence, Exception, Promotion, PromotionIntent, Proposal, RepositoryPage, WrongCall } from "./settings";
import { nextWorkflow, stageDoes, stageName, type WorkflowStage } from "./workflow-words";

export const READING = "Reading evidence from GitHub…";

// refresh reads the page again after an act on a class and redraws its card, what the act answered kept.
// now is the clock a card reads relative times against; Date.now when unset.
export interface CardContext { page: RepositoryPage; get: typeof fetch; refresh: (cls: string) => Promise<void>; now?: () => number }

function el<K extends keyof HTMLElementTagNameMap>(tag: K, text?: string, cls?: string): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (text !== undefined) e.textContent = text;
  if (cls) e.className = cls;
  return e;
}

// The factory's unproposed codes, in words; an unknown code is shown with spaces.
const unproposedWords: Record<string, string> = {
  not_shadow: "the policy is not in shadow",
  unchecked: "nothing checks what its changes mean: require a plan and tests, or a diffShape, or keep every path to .md, .mdx, .adoc or .rst",
  not_in_repository_policy: "the policy is not declared in the repository's policy file",
  lift_refused: "maku cannot annotate this policy's mode line safely; restore the version last served live in the file instead",
  // The factory's lift_refused, on a policy with no version to restore: neverLive below.
  lift_refused_never_live: "maku cannot annotate this policy's mode line safely; set it back to mode: shadow in the file, then promote it",
};

// evidenceBar is a class's agreed decisions (the wire's clean) toward the minimum; eligible says whether it may promote
// (an approved exception can make it so where the evidence alone does not). short is a table cell's.
export function evidenceBar(e: Evidence, eligible = e.eligible, short = false): HTMLElement {
  const box = el("div", undefined, "evidence-bar");
  box.setAttribute("role", "meter");
  box.setAttribute("aria-valuemin", "0");
  box.setAttribute("aria-valuenow", String(Math.min(e.clean, e.minimum)));
  box.setAttribute("aria-valuemax", String(e.minimum));
  box.setAttribute("aria-label", "agreed decisions toward promotion");
  // A blocked class is not one step from promotion, however many agreed decisions it has: its bar
  // never reads as full.
  const blocked = !eligible && (e.blockers ?? []).length > 0;
  if (blocked) box.dataset.blocked = "true";
  const fill = el("span", undefined, "evidence-fill");
  fill.style.width = `${Math.min(blocked ? 95 : 100, Math.round((100 * e.clean) / Math.max(1, e.minimum)))}%`;
  const track = el("span", undefined, "evidence-track");
  track.append(fill);
  let countText: string;
  if (short) {
    countText = e.clean > e.minimum ? `${e.clean}, ${e.minimum} needed` : `${e.clean} of ${e.minimum}`;
  } else if (e.clean > e.minimum) {
    countText = `${e.minimum} of ${e.minimum} agreed (${e.clean} recorded)`;
  } else if (e.clean < e.minimum && e.etaWeeks && e.etaWeeks > 0) {
    countText = `${e.clean} of ${e.minimum} agreed \u00b7 about ${plural(e.etaWeeks, "week", "weeks")} at the last 28 days' pace`;
  } else if (e.clean < e.minimum && e.pace === 0) {
    countText = `${e.clean} of ${e.minimum} agreed \u00b7 no agreed merge in 28 days`;
  } else {
    countText = `${e.clean} of ${e.minimum} agreed to promote`;
  }
  box.append(track, el("span", countText, "evidence-count"));
  return box;
}

// generationLine is the shadow decisions merged unchanged per policy generation (Q6, PR13):
// "gen 4: 3 agreed · gen 3: 17 agreed · before the binding: 12"; empty without a split. Promotion
// counts them all.
export function generationLine(e: Evidence): string {
  return (e.shadow.byGeneration ?? []).map((g) => {
    const counts = `${g.mergedUnchanged} agreed${g.changed ? `, ${g.changed} changed` : ""}`;
    return g.before ? `before the binding: ${counts}` : `gen ${g.generation}: ${counts}`;
  }).join(" \u00b7 ");
}

// bindingRows links the reusable definition, and the binding on the Edit tab where the page can edit it.
// The page's header reports a refusal once.
function bindingRows(card: HTMLElement, c: ClassReport, ctx: CardContext) {
  const r = ctx.page.report;
  const inObject = !!r.bindings?.some((x) => x.name === c.class);
  if (!inObject && !(policyState(r) === "repository" && r.policy?.mergePolicies?.some((x) => x.name === c.class))) return;
  const line = el("p", undefined, "binding-policy");
  const link = (href: string, text: string) => { const a = el("a", text); a.href = href; return a; };
  line.append("Definition: ", link(`/policies/policies/${encodeURIComponent(c.class)}`, c.class));
  if (inObject && policyState(r) === "central") line.append(" \u00b7 ", link(`${repositoryHref(r.repository, "edit")}#${bindingAnchor(c.class)}`, "Edit its binding"));
  card.append(line);
}

// detail is a class's track record as one line of words.
const detail = (e: Evidence) => {
  const p = el("p", undefined, "evidence-detail");
  p.append(trackRecord(e));
  return p;
};

const ladder = (e: Evidence) => {
  const ol = el("ol", undefined, "evidence-ladder");
  ol.setAttribute("aria-label", "quiet merges in a row, and the wrong-call rate each proves");
  ol.title = LADDER_LEGEND;
  for (const s of e.ladder) {
    const li = el("li", `${s.merges} merges${s.reached ? ", reached" : ""}`);
    li.dataset.reached = String(s.reached);
    ol.append(li);
  }
  return ol;
};

// lastDecisionWords reads the factory's "shadow:shadow_would_arm": the outcome, and the reason in words.
function lastDecisionWords(code: string): string {
  const [what, why] = code.split(":", 2);
  return `${what.replaceAll("_", " ")}${why ? ` (${reasonText(why)})` : ""}`;
}

// stagesOf is a workflow's stages in run order: the factory's own list, else, from one that predates it, the roles it
// names (its path without CI and the merge gate, or its template's), with nothing said of what each does.
function stagesOf(p: CatalogueProfile): WorkflowStage[] {
  const roles = p.path?.length ? p.path.filter((r) => r !== "CI" && r !== "merge gate") : p.roles ?? [];
  return p.stages ?? roles.map((role) => ({ role }));
}

// workflowItem is one workflow: its name and ceiling, what it is for, its stages with what each does here, and where a
// failed task goes next. A description and a role are a maintainer's words, set as text, never as markup.
function workflowItem(cat: Catalogue, name: string): DocumentFragment {
  const item = document.createDocumentFragment();
  const p = cat.profiles[name];
  const head = el("p");
  const words = !p ? ": not in the factory's list of workflows" : p.ceilingUSD ? ` \u00b7 up to ${usd(p.ceilingUSD * 1e6)}` : "";
  head.append(el("strong", name), `${name === cat.defaultWorkflow ? " (default)" : ""}${words}`);
  item.append(head);
  if (!p) return item;
  if (p.description) item.append(el("p", p.description));
  const stages = stagesOf(p);
  if (p.offered && stages.length) {
    const list = el("ol", undefined, "workflow-stages");
    list.append(...stages.map((s) => {
      const does = stageDoes(s).join(", ");
      return el("li", `${stageName(s.role)}${does && `: ${does}`}`);
    }));
    item.append(list);
  } else item.append(el("p", "Triage chooses its stages for each task."));
  const next = nextWorkflow(p);
  if (next) item.append(el("p", next));
  return item;
}

// workflowLines are the workflows a repository's tasks may run, its default first, then every other one a maintainer may
// pin, the same for every policy (WF4). Read-only (factory resources D9); empty without a catalogue.
export function workflowLines(cat: Catalogue | null | undefined): DocumentFragment[] {
  if (!cat) return [];
  const def = cat.defaultWorkflow;
  return [...(def ? [def] : []), ...Object.keys(cat.profiles).sort().filter((name) => name !== def)].map((name) => workflowItem(cat, name));
}

// defaultWorkflowLine says where the repository's default workflow comes from, and how to pick another when it is the
// platform's. It is empty when the factory does not say: that one would refuse a workflow in the repository's file.
export function defaultWorkflowLine(cat: Catalogue | null | undefined): HTMLElement[] {
  if (!cat?.defaultFrom) return [];
  const p = el("p");
  if (cat.defaultFrom !== "platform") p.append(`Default workflow: ${cat.defaultWorkflow}, from ${cat.defaultFrom}`);
  else {
    p.append(`Default workflow: ${cat.defaultWorkflow}, from the platform. This repository can pick another in .github/maku.yaml. `,
      outLink("How to pick one", "https://maku.build/docs/reference/config/#a-repository-picks-its-workflow"));
  }
  return [p];
}

const drillWords = (d: string) => d === "passed" ? "done" : !d || d === "none" ? "not done" : d.replaceAll("_", " ");

// progressWords is a policy's progress, each number with its judge (correctness signals CS7): in
// shadow the decisions a maintainer agreed with; once live the merges with what checked them.
export function progressWords(c: ClassReport): string {
  const e = c.evidence;
  if (!e) return "";
  const wrong = plural(e.bad, "wrong call", "wrong calls");
  if (c.mode === "live") {
    // Maku's own merges and the quiet ones among them. A factory that predates the count does not
    // say which those are: all that merged, a maintainer's included.
    const o = e.outcomes, alone = o?.alone;
    const merged = alone === undefined ? `${o?.merges ?? 0} merged` : `${alone} merged alone`;
    const quiet = alone === undefined ? Math.max(0, (o?.conclusive ?? 0) - (o?.bad ?? 0)) : o?.unattended?.quiet ?? 0;
    const m = c.meaning;
    if (m?.prose && m.signal === "none") { // CS4: audited, so the checked and the unchecked are told apart
      const audited = e.shadow.audited ? ` ${e.shadow.audited} audited and agreed.` : "";
      return `Live. ${merged}, unchecked.${audited} ${quiet} quiet. ${wrong}.`;
    }
    const by = !m ? "" : m.signal && m.signal !== "none" ? `, all signal-checked by ${m.signal}`
      : ", unchecked: nothing checks their meaning";
    return `Live. ${merged}${by}. ${quiet} quiet. ${wrong}.`;
  }
  // Past the minimum the count says what was needed: "9 of 5" reads as a fraction (#629).
  const agreed = e.clean > e.minimum ? `${e.clean} agreed (${e.minimum} needed)` : `${e.clean} of ${e.minimum} agreed`;
  const tail = `unchanged, changed ${e.shadow.changed}${e.shadow.closed ? `, closed ${e.shadow.closed}` : ""}. ${wrong}. Rollback drill: ${drillWords(e.drill)}.`;
  if (e.wrong) return `${agreed} since the wrong call on #${e.wrong.pullRequest}: in all, you merged or approved ${e.shadow.mergedUnchanged + e.shadow.reverted + (e.shadow.reported ?? 0)} ${tail}`;
  return `${agreed}: you merged or approved ${e.clean} ${tail}`;
}

const wrongKinds: Record<string, string> = {
  reverted: "its merge was reverted",
  changes_requested: "a maintainer requested changes on the commit it would have merged",
  regression: "main regressed after it merged",
  follow_up: "a later fix corrected it",
  reported: "a maintainer reported it as wrong",
  audit: "a maintainer closed or changed the pull request Maku asked them about",
};

// wrongLine is the wrong call that restarted the count, linked.
function wrongLine(w: WrongCall, repository: string): HTMLElement {
  const p = el("p", undefined, "evidence-wrong");
  p.append("Last wrong call: ", outLink(`#${w.pullRequest}`, `https://github.com/${repository}/pull/${w.pullRequest}`), `, ${wrongKinds[w.kind] ?? w.kind.replaceAll("_", " ")}.`);
  return p;
}

type Done = (...answer: Node[]) => Promise<void>;

// exceptionOf is the approved exception that lets a class promote below the minimum, while it holds.
function exceptionOf(c: ClassReport, ctx: CardContext): Exception | undefined {
  return ctx.page.exceptions.find((x) => x.class === c.class && x.state === "approved" && Date.parse(x.expiresAt ?? "") > Date.now());
}

// mayPromote is whether the evidence, alone or under an approved exception, lets the class go live.
function mayPromote(e: Evidence, exc: Exception | undefined): boolean {
  return e.eligible || (!!exc && e.clean >= exc.minimum && e.drill === "passed" && !e.unread?.length && !e.refusal && !e.blockers?.includes("Unchecked"));
}

// cardRow is a policy in one row: its name, what it merges, its mode, its progress and its next step.
function cardRow(c: ClassReport, ctx: CardContext): HTMLElement {
  const r = ctx.page.report, e = c.evidence, m = c.meaning;
  const row = el("summary", undefined, "class-card-head");
  const badge = modeBadge(c.mode);
  badge.title = modeMeaning(c.mode).meaning; // what it means is the page's legend, and this tooltip
  const short = m?.lead && m.when ? sentenceNode(`${m.lead} ${m.when}`, "class-short", "span") : m?.text ? sentenceNode(m.text, "class-short", "span") : el("span", "", "class-short");
  const eligible = !!e && mayPromote(e, exceptionOf(c, ctx));
  const progress = el("span", undefined, "class-progress");
  if (e && c.mode === "shadow") progress.append(evidenceBar(e, eligible, true));
  else if (e && c.mode === "live") progress.append(`${grouped(e.outcomes?.merges ?? 0)} merged`);
  row.append(el("h3", c.class), badge, short, progress, stepNode(nextStep(r, c, eligible)));
  return row;
}

// classCard is one policy: a row, and under it, folded, everything else about it.
export function classCard(c: ClassReport, ctx: CardContext): HTMLElement {
  const now = () => (ctx.now ?? Date.now)();
  const article = el("article", undefined, "class-card");
  article.id = `class-${c.class}`;
  const fold = el("details", undefined, "class-fold");
  const card = el("div", undefined, "class-body");
  fold.append(cardRow(c, ctx), card);
  // What the last act on this policy answered. The page moves it to the card that replaces this one.
  const outcome = el("div", undefined, "class-outcome");
  outcome.setAttribute("aria-live", "polite");
  outcome.tabIndex = -1;
  card.append(outcome);
  const done = async (...answer: Node[]) => {
    outcome.replaceChildren(...answer);
    await ctx.refresh(c.class);
  };
  article.append(fold);
  const r = ctx.page.report;
  const at = { repository: r.repository, policy: c.class };
  const binding = r.bindings?.find((x) => x.name === c.class)?.parameters;
  const spec = ctx.page.policySpecs?.[c.class] ?? {};
  // The factory's sentence for this repository's binding (correctness signals CS7), never rebuilt.
  card.append(meaningNode(c.meaning));
  // The factory's promotion pull request for this class, if it opened one (RP11); while it is open,
  // the card says how to promote nowhere (R11): the pull request is the way.
  const intent = r.repositoryStatus?.status.promotions?.find((x) => x.class === c.class);
  const intentOpen = intent?.state === "open";
  const last = r.repositoryStatus?.status.classes?.find((x) => x.name === c.class);
  // D10, RP7: the file says live and the factory serves shadow until maku's promotion merges, or an
  // edit restores the version last served live; where maku cannot annotate the mode line (lift_refused), only that.
  // A policy raised by hand has no such version: only a promotion takes it live.
  const neverLive = !last?.liveClass;
  if (c.reason === "relaxed") {
    const why = last?.message;
    const next = intentOpen ? "It runs in shadow until maku's promotion pull request is merged unchanged."
      : c.unproposed === "lift_refused" ? (neverLive ? "Set it back to mode: shadow in the file, then promote it." : "Restore the version last served live in the file.")
      : neverLive ? "Promote it to serve it live as written."
      : "Promote it to serve it live as written, or restore the version last served live in the file.";
    card.append(el("p", `Demoted: no promotion covers this live policy as written${why ? ` (${why})` : ""}. ${next}`, "class-demoted"));
  }
  const patterns = binding?.allowedFiles?.length ? binding.allowedFiles : (Array.isArray(spec.allowedFiles) ? spec.allowedFiles as string[] : []);
  if (patterns.length) card.append(patternDetails(patterns));
  bindingRows(card, c, ctx);
  if (last?.lastDecision) {
    const p = el("p", `Last decision: ${lastDecisionWords(last.lastDecision)}`, "class-last");
    if (last.lastDecisionAt) p.append(", ", timeText(last.lastDecisionAt, now()));
    card.append(p);
  }

  const e = c.evidence;
  const act = el("div", undefined, "class-actions");
  const certainty = (e: Evidence, extras: Node[] = []) => {
    const fold = el("details", undefined, "policy-certainty");
    fold.append(el("summary", "How sure is this?"), ladder(e), detail(e), ...extras);
    return fold;
  };
  const words = (code: string) => code === "unchecked" && c.meaning?.adopted
    ? "nothing checks what its changes mean: add a shape, or keep every path to .md, .mdx, .adoc or .rst"
    : unproposedWords[code] ?? reasonText(code);
  const notPromotable = () => {
    if (c.mode !== "shadow" || !c.unproposed) return;
    act.textContent = `Not promotable here: ${words(c.unproposed === "lift_refused" && neverLive ? "lift_refused_never_live" : c.unproposed)}.`;
  };
  if (!e) {
    if (r.evidenceAt) card.append(el("p", "Evidence for this policy is still being read.", "evidence-reading"));
    notPromotable();
  } else if (c.mode === "live") {
    card.append(el("p", progressWords(c), "evidence-live"), certainty(e));
    if (e.wrong) card.append(wrongLine(e.wrong, r.repository));
  } else if (c.mode === "off" || c.mode === "disabled") {
    card.append(e.clean === 0 ? el("p", "Off: no decisions recorded.", "evidence-detail") : certainty(e));
  } else {
    const exc = exceptionOf(c, ctx);
    const eligible = mayPromote(e, exc);
    const extras: Node[] = [];
    const gens = generationLine(e);
    if (gens) extras.push(el("p", gens, "evidence-generations"));
    const reviewers = (e.shadow.reviewers ?? []).map((x) => `${x.model} ${x.mergedUnchanged}/${x.mergedUnchanged + x.changed}`).join(", ");
    if (reviewers) extras.push(el("p", `Reviewers: ${reviewers}`, "evidence-reviewers"));
    card.append(el("p", progressWords(c), "evidence-progress"), certainty(e, extras));
    if (e.wrong) card.append(wrongLine(e.wrong, r.repository));
    // A repository-held class is promoted by maku's pull request: editing mode by hand demotes it (RP7).
    // A held class's file already says live (CS2): notPromotable says what to add instead.
    if (r.repositoryObject && c.reason !== "relaxed" && c.reason !== "Unchecked" && !intentOpen) {
      card.append(el("p", policyState(r) === "repository"
        ? "Promotion opens a one-line pull request on this repository; merge it to take the policy live. Editing mode by hand runs it in shadow."
        : `To promote, set mode: live on the binding in ${r.repositoryManifestPath ?? "the Repository manifest"} and merge the change.`, "promote-where"));
    }
    card.append(el("p", eligible
      ? (e.eligible ? "Eligible to promote: enough agreed decisions, rollback drill done." : `Eligible to promote under exception ${exc!.id} (${exc!.minimum} agreed decisions required).`)
      : (e.blockers ?? []).length ? "Blocks promotion:" : "Blocks promotion: no reason given.", "evidence-eligibility"));
    // W6: one line per blocker, each with its next step.
    if (!eligible && (e.blockers ?? []).length) card.append(blockerList(blockerLines(e, { uncheckedStaysShadow: true, adopted: c.meaning?.adopted, ...at })));
    // The broker refuses a second request while one is open (promotion_open), and so does the
    // factory while its pull request is (RP13): offer neither then.
    const open = intentOpen || ctx.page.promotions.some((p) => p.class === c.class && (p.state === "requested" || p.state === "pr_opened"));
    if (open) act.textContent = "";
    else if (c.proposal && ctx.page.you.maintainer && eligible) {
      const b = el("button", "Promote to live", "primary");
      b.type = "button";
      const result = el("span", "", "class-result");
      result.setAttribute("role", "status");
      b.onclick = async () => {
        result.textContent = "";
        try {
          const out = (await busy(b, "Requesting\u2026", () => post("/api/policy/promotions", { repository: r.repository, class: c.class, ...(exc && !e.eligible ? { exceptionId: exc.id } : {}) }, ctx.get))) as { promotion: Promotion; proposal: Proposal; command?: string };
          b.remove(); // the broker refuses a second request while this one is open
          // A demoted class's file already says live: only maku's pull request lifts it, so it is
          // held whatever the authority reads.
          await done(out.promotion.pullRequestURL ? promotionPR(out.promotion.pullRequestURL)
            : proposalBox(out.proposal, out.command, policyState(r) === "repository" || c.reason === "relaxed"));
        } catch (err) {
          result.replaceChildren(commandText(explainRefusal(err, e, at), "class-refusal", "span"));
        }
      };
      act.append(b, result);
    } else if (c.proposal && ctx.page.you.maintainer && !eligible) {
      // The button stays, disabled: the lines above say why and what to do next.
      const off = el("button", "Promote to live", "primary");
      off.type = "button";
      off.disabled = true;
      off.title = "Promotion is blocked: see the lines above.";
      act.append(off);
      if (!e.blockers?.includes("Unchecked")) { // an exception lowers the minimum, never this
        const b = el("button", "Ask an operator for an exception");
        b.type = "button";
        b.onclick = () => askException(b, r.repository, c.class, e.minimum, ctx, done);
        act.append(b);
      }
    } else notPromotable();
  }
  card.append(act);
  const il = intentLine(intent, c, r.repository);
  if (il) card.append(il);
  const ps = promotionsOf(c.class, ctx);
  if (ps) card.append(ps);
  const xs = exceptionsOf(c.class, ctx, done);
  if (xs) card.append(xs);
  return article;
}

// intentLine is the factory's promotion pull request for the class, in words (RP8): its state is
// the factory's own, read from the Repository's status. Its branch is never shown: it is a name
// on the repository, and the link is built from the number alone.
export function intentLine(i: PromotionIntent | undefined, c: ClassReport, repository: string): HTMLElement | undefined {
  if (!i?.pullRequest) return undefined;
  const n = `#${i.pullRequest}`;
  let words: string;
  switch (i.state) {
    case "open": words = `Pull request ${n} open: merge it unchanged.`; break;
    case "changed": words = `${n} changed after maku opened it: merging it will not promote. Close it and promote again.`; break;
    case "class_changed": words = `${n} merged, but the policy changed on the default branch since: it runs in shadow. Promote again.`; break;
    case "vetoed":
      if (i.reason === "merged_by_other") words = `${n} was merged by someone who is not a maintainer here: the policy runs in shadow.`;
      else {
        const l = i.reason ? blockerLine(i.reason, c.evidence, { uncheckedStaysShadow: true, adopted: c.meaning?.adopted }) : undefined;
        words = `${n} merged but did not promote${!l ? "." : l.unknown ? ` (${l.code}).` : `. ${l.says}`}`;
      }
      break;
    case "recognized": words = `Live since ${n}.`; break;
    default: return undefined;
  }
  const p = el("p", undefined, "promotion-intent");
  p.dataset.state = i.state;
  p.append(outLink(words, `https://github.com/${repository}/pull/${i.pullRequest}`));
  return p;
}

function promotionsOf(cls: string, ctx: CardContext): HTMLElement | undefined {
  const box = el("div", undefined, "class-promotions");
  const ps = ctx.page.promotions.filter((p) => p.class === cls);
  if (ps.length === 0) return undefined;
  for (const p of ps) {
    const line = el("p", `Promotion requested by ${personOf(p.requestedBy)} `);
    line.append(timeText(p.requestedAt, (ctx.now ?? Date.now)()), `: ${p.state === "pr_opened" ? "pull request opened" : p.state.replaceAll("_", " ")}`);
    if (p.pullRequest) {
      line.append(" ", outLink(`#${p.pullRequest}`, p.pullRequestURL || `https://github.com/${p.repository}/pull/${p.pullRequest}`));
    }
    line.append(` (${p.exceptionId ? `under exception ${p.exceptionId}, ` : ""}threshold ${p.threshold})`);
    box.append(line);
  }
  return box;
}

function exceptionsOf(cls: string, ctx: CardContext, done: Done): HTMLElement | undefined {
  const box = el("div", undefined, "class-exceptions");
  const xs = ctx.page.exceptions.filter((y) => y.class === cls);
  if (xs.length === 0) return undefined;
  for (const x of xs) {
    const line = el("p", `Exception: ${x.minimum} agreed decisions instead of ${ctx.page.report.minimum}, ${x.state}` + (x.decidedBy ? ` by ${x.decidedBy}` : ""));
    const now = (ctx.now ?? Date.now)();
    if (x.expiresAt) line.append(Date.parse(x.expiresAt) < now ? ", expired " : " until ", timeText(x.expiresAt, now));
    line.append(`. \u201c${x.justification}\u201d`);
    box.append(line);
    if (ctx.page.you.operator && x.state === "requested") {
      const act = el("span", undefined, "class-actions");
      for (const d of ["approved", "refused"]) {
        const b = el("button", d === "approved" ? "Approve" : "Refuse");
        b.type = "button";
        b.onclick = () => askInPlace(b, {
          title: d === "approved" ? "Approve this exception?" : "Refuse this exception?",
          consequence: d === "approved"
            ? `${cls} may go live on ${plural(x.minimum, "agreed decision")} instead of ${ctx.page.report.minimum}. Going live still takes a pull request.`
            : `${cls} still needs ${plural(ctx.page.report.minimum, "agreed decision")} before it can go live.`,
          confirmLabel: d === "approved" ? "Approve" : "Refuse",
          tone: d === "approved" ? "primary" : "destructive",
          onConfirm: () => sayWhy(async () => {
            await post(`/api/policy/exceptions/${x.id}`, { decision: d }, ctx.get);
            await done(el("p", `Exception ${d}.`));
          }),
        });
        act.append(b);
      }
      box.append(act);
    }
  }
  return box;
}

// proposalBox shows the one-line change and, without gitops, the command that opens it. A
// repository-held class (held) has neither: maku opens its pull request, a hand edit demotes it
// (RP7, RP12), and a lift's file already says live.
export function proposalBox(p: Proposal, command = "", held = false): HTMLElement {
  const box = el("section", undefined, "proposal");
  box.append(el("h4", "Your promotion pull request"));
  if (held) {
    box.append(el("p", `The policy runs in shadow until a promotion pull request maku opens on ${p.path} is merged unchanged. Editing mode by hand keeps it in shadow.`));
    return box;
  }
  const lead = el("p", `Change line ${p.line} of ${p.path} from mode: shadow to mode: live, as below, then propose it as a pull request`);
  if (p.editURL) lead.append(": ", outLink("edit the file on GitHub", p.editURL));
  else lead.append(" to the repository Flux applies it from.");
  box.append(lead, el("pre", p.file, "proposal-file"));
  if (command) box.append(el("pre", command, "proposal-command"), copyButton("Copy the command", command));
  box.append(copyButton("Copy the file", p.file));
  return box;
}

function promotionPR(url: string): HTMLElement {
  const box = el("section", undefined, "proposal");
  const lead = el("p");
  lead.append(outLink("Open the promotion pull request", url), ". The factory opened it with the one-line mode change and its supporting decisions. A maintainer still merges it.");
  box.append(el("h4", "Your promotion pull request"), lead);
  return box;
}

// sayWhy gives a refusal the box shows its words: the broker answers with a code.
async function sayWhy(run: () => Promise<void>): Promise<void> {
  try { await run(); } catch (err) {
    if (err instanceof SignInRequired) throw err;
    throw new Error(explain(err instanceof Error ? err.message : String(err)));
  }
}

function askException(b: HTMLElement, repository: string, cls: string, minimum: number, ctx: CardContext, done: Done) {
  const min = el("input");
  min.type = "number";
  min.name = "minimum";
  min.min = "1";
  min.max = String(minimum - 1);
  const why = el("textarea");
  why.name = "justification";
  why.maxLength = 2000;
  why.rows = 3;
  const fields = el("div", undefined, "confirm-box-fields");
  fields.append(labelled(`Agreed decisions to ask for (fewer than ${minimum})`, min), labelled("Why fewer are enough (20 to 2,000 characters)", why));
  askInPlace(b, {
    title: `Ask for an exception for ${cls}?`,
    consequence: "An operator decides. Nothing changes until they approve it.",
    confirmLabel: "Ask",
    fields,
    onConfirm: () => sayWhy(async () => {
      await post("/api/policy/exceptions", { repository, class: cls, minimum: Number(min.value), justification: why.value }, ctx.get);
      await done(el("p", "Exception asked for. An operator decides."));
    }),
  });
}
