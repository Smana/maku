// SPDX-License-Identifier: Apache-2.0

// Run now, Pause and Resume for one routine: the overview's row menu and the routine's own page both
// draw these. The question and its answer stay beside the routine that was asked about.

import { SignInRequired } from "./api";
import { modeBadge } from "./badges";
import { busy } from "./busy";
import { confirmBox, type ConfirmBox } from "./confirm-box";
import { button, el, labelled, named } from "./controls";
import { explainRoutineError, formatUSD, link, newIdempotencyKey, pauseRoutine, resumeRoutine, triggerRoutineRun, type RoutineOverview } from "./routines";

const MODE_RANK: Record<string, number> = { propose: 1, draft: 2, pr: 3 };

export interface RoutineActsHost {
  ask: HTMLElement; // where the question opens
  say: HTMLElement; // role=status: what came of it
  // changed redraws this routine alone; patch is what the answer already told.
  changed(patch: Partial<RoutineOverview>): Promise<void>;
  back(): void; // the keyboard goes back to the routine's own controls
}

const said = (e: unknown) => explainRoutineError(e instanceof Error ? e.message : String(e));

export const routinePath = (r: Pick<RoutineOverview, "repository" | "routine">): string =>
  `/routines/${[...r.repository.split("/"), r.routine].map(encodeURIComponent).join("/")}`;

export function routineActs(r: RoutineOverview, get: typeof fetch, h: RoutineActsHost): HTMLElement[] {
  const [owner = "", name = ""] = r.repository.split("/");
  const which = `${r.routine} in ${r.repository}`;
  const configure = named(link(`${routinePath(r)}/edit`, r.canWrite ? "Configure" : "View configuration", "routine-configure-link"),
    `${r.canWrite ? "Configure" : "View configuration of"} ${which}`);
  if (!r.canWrite) return [configure];

  const say = (tone: "ok" | "bad", ...words: (string | Node)[]) => {
    h.say.dataset.tone = tone;
    h.say.replaceChildren(...words);
  };
  const close = () => { h.ask.replaceChildren(); h.back(); };
  const open = (o: Omit<ConfirmBox, "onConfirm" | "onCancel">, act: () => Promise<void>) => {
    h.say.replaceChildren();
    const box = confirmBox({
      ...o,
      onCancel: close,
      onConfirm: async () => {
        try { await act(); } catch (e) { throw e instanceof SignInRequired ? e : new Error(said(e)); }
        close();
      },
    });
    h.ask.replaceChildren(box);
    (box.querySelector<HTMLElement>("input, select") ?? box).focus();
  };

  const run = () => {
    const mode = el("select", { name: "mode" });
    const most = MODE_RANK[r.mode] ?? 3;
    for (const m of Object.keys(MODE_RANK).filter((m) => MODE_RANK[m] <= most).reverse()) {
      const o = el("option", { value: m === r.mode ? "" : m, textContent: modeBadge(m).textContent });
      mode.append(o);
    }
    // One key per mode for as long as the question is open: a second press after a lost answer starts nothing twice.
    const keys: Record<string, string> = {};
    const tripped = r.breakerState === "tripped" || r.breakerState === "paused";
    open({
      title: `Run ${r.routine} now?`,
      consequence: `It checks ${r.repository} once, outside its schedule.${
        tripped ? " It was paused after too many runs that did not merge; this run starts anyway."
          : r.paused ? " It stays paused afterwards." : ""}`,
      cost: r.maxCostUSD > 0 ? `This run may cost up to ${formatUSD(r.maxCostUSD)}.` : undefined,
      confirmLabel: "Run now",
      fields: labelled("Run as", mode),
    }, async () => {
      const key = keys[mode.value] ??= newIdempotencyKey();
      const made = await triggerRoutineRun(owner, name, r.routine, mode.value, get, key);
      await h.changed({});
      say("ok", "Started: ", link(`/r/${encodeURIComponent(made.room)}`, "open the task"), ".");
    });
  };

  const pause = () => {
    const reason = el("input", { type: "text", name: "pauseReason", maxLength: 200, autocomplete: "off" });
    open({
      title: `Pause ${r.routine}?`,
      consequence: "It starts nothing on its schedule until someone resumes it. A task already at work goes on.",
      confirmLabel: "Pause",
      fields: labelled("Reason (optional)", reason),
    }, async () => {
      const now = await pauseRoutine(owner, name, r.routine, reason.value.trim(), get);
      await h.changed({ paused: true, pausedReason: reason.value.trim(), nextRunAt: null, ...now });
      say("ok", `Paused ${r.routine}.`);
    });
    h.ask.querySelector("input")!.onkeydown = (e) => {
      if (e.key === "Enter") { e.preventDefault(); h.ask.querySelector<HTMLButtonElement>('[data-act="confirm-box-confirm"]')?.click(); }
    };
  };

  const out: HTMLElement[] = [];
  const note = (text: string) => el("span", { className: "routine-act-note", textContent: text });
  if (r.mode === "disabled") out.push(note("Disabled in its configuration, so it does not run."));
  else out.push(named(button("Run now", "run-now", run), `Run now: ${which}`));
  if (!r.paused) out.push(named(button("Pause", "pause", pause), `Pause ${which}`));
  else if (r.declarativePaused) out.push(note("Paused in its configuration: resume it there."));
  else {
    const resume = named(button("Resume", "resume", () => {
      h.say.replaceChildren();
      busy(resume, "Resuming…", async () => {
        const now = await resumeRoutine(owner, name, r.routine, get);
        await h.changed({ paused: false, pausedReason: "", ...now });
        say("ok", `Resumed ${r.routine}.`);
      }).then(h.back, (e: unknown) => { if (!(e instanceof SignInRequired)) say("bad", said(e)); });
    }), `Resume ${which}`);
    out.push(resume);
  }
  out.push(configure);
  return out;
}

// readersNote says once who may run or pause what the reader can only look at; "" when they may do it all.
export function readersNote(list: RoutineOverview[]): string {
  const repos = [...new Set(list.filter((r) => !r.canWrite).map((r) => r.repository))];
  if (repos.length === 0) return "";
  const where = repos.length > 3 ? `${repos.length} of these repositories` : repos.join(", ");
  return `You can look, not run or pause, in ${where}: that takes a maintainer with write access.`;
}
