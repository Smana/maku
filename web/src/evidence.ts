// SPDX-License-Identifier: Apache-2.0

// The room page's Evidence card (spec D12): sandbox check results and per-run screenshots for the
// pull request's head, rendered from summary/v1's status.evidence above Merge policy. Every string
// goes in as text; external links use safeLink (https only).

import { outLink } from "./links";
import { plural } from "./format";
import { el } from "./controls";
import { span } from "./duration";
import { type Evidence, type Summary } from "./summary";

function shortHead(head?: string): string {
  if (!head) return "";
  return head.length > 7 ? head.slice(0, 7) : head;
}

// seconds is a check's duration in the one rule (duration.ts span), with none under a second, as a
// step's line has none: "0 s" says nothing a reader can use.
function seconds(sec: number): string {
  return Number.isFinite(sec) && sec >= 1 ? span(sec * 1000) : "";
}

export function checksSummaryLine(ev: Evidence): string {
  const head = shortHead(ev.head);
  const suffix = head ? ` on ${head}` : "";
  if (ev.checks) {
    if (ev.checks.skipped) return `checks skipped (${ev.checks.skipped})${suffix}`;
    const counts = { pass: 0, fail: 0, timeout: 0, skip: 0 };
    for (const s of ev.checks.steps ?? []) {
      if (s.result === "pass") counts.pass++;
      else if (s.result === "fail") counts.fail++;
      else if (s.result === "timeout") counts.timeout++;
      else if (s.result === "skip") counts.skip++;
    }
    const parts: string[] = [];
    if (counts.pass) parts.push(`${counts.pass} pass`);
    if (counts.fail) parts.push(`${counts.fail} fail`);
    if (counts.timeout) parts.push(`${counts.timeout} timeout`);
    if (counts.skip) parts.push(`${counts.skip} skip`);
    return parts.length ? `checks ${parts.join(", ")}${suffix}` : `checks 0 steps${suffix}`;
  }
  if (ev.stale) return `checks stale${suffix}`;
  return "";
}

function headline(ev: Evidence): string {
  const parts = ["Evidence"];
  const checks = checksSummaryLine(ev);
  if (checks) parts.push(checks);
  const totalShots = (ev.shots ?? []).reduce((acc, s) => acc + s.count, 0);
  if (totalShots > 0) parts.push(plural(totalShots, "screenshot"));
  return parts.join(" · ");
}

// renderEvidence fills root with the Evidence fold, or empties it when status.evidence is absent.
export function renderEvidence(root: HTMLElement, s: Summary, onSelectShots?: (run: string) => void): void {
  const ev = s.status.evidence;
  if (!ev) {
    root.replaceChildren();
    return;
  }
  // Preserve open state across summary refreshes, matching policy.ts.
  const d = el("details", {
    className: "evidence",
    open: !!root.querySelector<HTMLDetailsElement>("details.evidence")?.open,
  });
  d.dataset.block = "evidence";
  d.append(el("summary", { textContent: headline(ev) }));

  if (ev.stale) {
    d.append(el("p", { className: "evidence-stale", textContent: ev.stale }));
  }

  if (ev.checks) {
    if (ev.checks.skipped) {
      const head = shortHead(ev.head);
      const text = head
        ? `Sandbox checks skipped (${ev.checks.skipped}) on ${head}.`
        : `Sandbox checks skipped (${ev.checks.skipped}).`;
      d.append(el("p", { className: "evidence-skipped", textContent: text }));
    } else {
      const metaParts = [`Sandbox checks`, `round ${ev.checks.round}`];
      const dur = seconds(ev.checks.seconds);
      if (dur) metaParts.push(dur);
      d.append(el("p", { className: "evidence-meta", textContent: metaParts.join(" · ") }));

      const steps = ev.checks.steps ?? [];
      if (steps.length > 0) {
        const table = el("table", { className: "evidence-steps" });
        const thead = el("thead");
        const hr = el("tr");
        for (const col of ["Step", "Result", "Time", "CI check"]) {
          hr.append(el("th", { textContent: col }));
        }
        thead.append(hr);
        const tbody = el("tbody");
        for (const step of steps) {
          const tr = el("tr");
          tr.append(el("td", { textContent: step.name }));
          const resTd = el("td");
          const badge = el("span", { className: `evidence-result evidence-result-${step.result}`, textContent: step.result });
          resTd.append(badge);
          tr.append(resTd);
          tr.append(el("td", { textContent: step.result === "skip" ? "" : seconds(step.seconds) }));
          const ciText = step.result === "skip" && step.reason ? `${step.ci} (${step.reason})` : step.ci;
          tr.append(el("td", { textContent: ciText }));
          tbody.append(tr);
        }
        table.append(thead, tbody);
        d.append(table);
      }
    }
  }

  if (ev.shots?.length) {
    const p = el("p", { className: "evidence-shots" });
    p.append("Screenshots: ");
    ev.shots.forEach((sh, idx) => {
      if (idx > 0) p.append(" · ");
      const a = el("a", {
        href: `#screenshots-${encodeURIComponent(sh.run)}`,
        textContent: `${sh.count} by ${sh.run}`,
      });
      if (onSelectShots) {
        a.onclick = (e) => {
          e.preventDefault();
          onSelectShots(sh.run);
        };
      }
      p.append(a);
    });
    d.append(p);
  }

  if (ev.comment) {
    const p = el("p", { className: "evidence-comment" });
    p.append(outLink("PR evidence comment", ev.comment));
    d.append(p);
  }

  d.append(el("p", { className: "hint evidence-disclaimer", textContent: "Evidence, not a gate: CI and the merge policy decide." }));
  root.replaceChildren(d);
}
