// SPDX-License-Identifier: Apache-2.0

// The room page's recalled lessons section: lists every lesson recalled for each run,
// lets any room reader mark one "Not relevant here", and lets repository writers stop
// an active lesson in one click. Every untrusted string enters the DOM as text.

import { SignInRequired } from "./api";
import { button, el } from "./controls";
import { actOnLesson, fetchRoomLessons, type Lesson, type RoomLessonRun, type RoomLessonsResponse } from "./lessons-api";
import { when } from "./summary";

function safeSourceLink(source: string): Node | null {
  if (!source) return null;
  if (source.startsWith("/r/")) {
    return el("a", { href: source, textContent: source });
  }
  try {
    const u = new URL(source);
    if (u.protocol === "https:" || u.protocol === "http:") {
      return el("a", { href: u.href, textContent: source, rel: "noopener noreferrer", target: "_blank" });
    }
  } catch {
    // Plain text fallback.
  }
  return document.createTextNode(source);
}

export function mountRoomLessons(
  host: HTMLElement,
  roomID: string,
  get: typeof fetch = fetch,
  onLoaded?: (data: RoomLessonsResponse) => void,
): { refresh(): Promise<void> } {
  let reqSeq = 0;
  let busy = false;

  const setDisabled = (disabled: boolean) => {
    for (const b of host.querySelectorAll<HTMLButtonElement>("button")) {
      b.disabled = disabled;
    }
  };

  const render = (data: RoomLessonsResponse) => {
    if (!data.enabled) {
      host.replaceChildren();
      return;
    }
    // A run that recalled nothing says nothing: "No lessons recalled", once per run, was the run
    // setup's loudest line about an absence. A skipped or unavailable recall is a fact and stays.
    const runs = (data.runs ?? []).filter((r) => r.lessons.length > 0 || r.outcome === "skipped" || r.outcome === "unavailable");
    if (runs.length === 0) {
      host.replaceChildren();
      return;
    }

    const section = el("section", { className: "room-lessons" });
    section.setAttribute("aria-label", "Repository lessons");
    const repo = data.repository ?? "";
    const learningHref = repo ? `/learning?repo=${encodeURIComponent(repo)}` : "";
    if (learningHref) {
      const header = el("div", { className: "room-lessons-header" });
      header.append(
        el("span", { className: "room-lessons-title", textContent: "Repository lessons" }),
        el("a", { className: "room-lessons-manage", href: learningHref, textContent: "Manage lessons" }),
      );
      section.append(header);
    }
    const notice = el("p", { className: "room-lessons-notice" });
    notice.setAttribute("role", "status");
    section.append(notice);

    const canStop = !!data.viewer?.canStop;

    const runAction = (fn: () => Promise<unknown>) => {
      if (busy) return;
      busy = true;
      setDisabled(true);
      notice.textContent = "";
      void fn()
        .then(async () => {
          busy = false;
          await refresh();
        })
        .catch((err) => {
          busy = false;
          setDisabled(false);
          if (!(err instanceof SignInRequired)) {
            notice.textContent = err instanceof Error ? err.message : String(err);
          }
        });
    };

    const renderLessonItem = (run: RoomLessonRun, lesson: Lesson): HTMLLIElement => {
      const li = el("li", { className: "room-lesson-item" });
      if (lesson.state === "suspended") {
        li.dataset.attention = "suspended";
      }
      const head = el("div", { className: "room-lesson-head" });
      head.append(
        el("span", { className: "lesson-id", textContent: lesson.id }),
        el("span", { className: "lesson-state", textContent: lesson.state }),
      );
      if (lesson.state === "suspended") {
        const count = lesson.notRelevantCount > 0 ? lesson.notRelevantCount : 3;
        const people = count === 1 ? "person" : "people";
        head.append(
          el("span", {
            className: "lesson-attention",
            textContent: `Suspended: ${count} ${people} marked it not relevant`,
          }),
        );
      }
      const scope = lesson.class || "All tasks";
      const paths = lesson.paths?.length ? ` · ${lesson.paths.join(", ")}` : "";
      head.append(el("span", { className: "room-lesson-scope", textContent: `${scope}${paths}` }));

      const text = el("p", { className: "room-lesson-text", textContent: lesson.text });

      const meta = el("div", { className: "room-lesson-meta" });
      meta.append(el("span", { textContent: `Taught by ${lesson.taughtBy}` }));
      const src = safeSourceLink(lesson.source);
      if (src) {
        meta.append(" · ", src);
      }
      if (lesson.createdAt) {
        const t = document.createElement("time");
        t.setAttribute("datetime", lesson.createdAt);
        t.textContent = when(lesson.createdAt);
        meta.append(" · ", t);
      }

      const actions = el("div", { className: "room-lesson-actions" });
      if (repo && lesson.state === "active") {
        const voteBtn = button("Not relevant here", "not-relevant", () => {
          runAction(() =>
            actOnLesson(repo, lesson.number, { action: "not_relevant", roomID, runID: run.runID }, get),
          );
        });
        actions.append(voteBtn);
        if (canStop) {
          const stopBtn = button("Stop", "stop-lesson", () => {
            runAction(() => actOnLesson(repo, lesson.number, { action: "stop" }, get));
          });
          actions.append(stopBtn);
        }
      }

      li.append(head, text, meta);
      if (actions.childElementCount > 0) li.append(actions);
      return li;
    };

    for (const run of runs) {
      const runBox = el("div", { className: "room-lessons-run" });
      const rolePrefix = run.role ? `${run.role} · ` : "";
      if (run.outcome === "skipped") {
        runBox.append(el("p", { className: "room-lessons-status", textContent: `${rolePrefix}Lessons skipped for this task` }));
      } else if (run.outcome === "unavailable") {
        runBox.append(el("p", { className: "room-lessons-status", textContent: `${rolePrefix}Lessons unavailable when this run started` }));
      } else {
        const countWord = `${run.lessons.length} ${run.lessons.length === 1 ? "lesson" : "lessons"}`;
        const details = el("details", { className: "room-lessons-details", open: true });
        const sum = el("summary", { textContent: `${rolePrefix}${countWord}` });
        if (run.omitted && run.omitted > 0) {
          if (learningHref) {
            const omittedLink = el("a", {
              className: "room-lessons-omitted",
              href: learningHref,
              textContent: `${run.omitted} omitted by cap`,
            });
            omittedLink.onclick = (ev) => ev.stopPropagation();
            sum.append(" · ", omittedLink);
          } else {
            sum.append(` · ${run.omitted} omitted by cap`);
          }
        }
        const list = el("ul", { className: "room-lessons-list" });
        for (const lesson of run.lessons) {
          list.append(renderLessonItem(run, lesson));
        }
        details.append(sum, list);
        runBox.append(details);
      }
      section.append(runBox);
    }

    host.replaceChildren(section);
  };

  const refresh = async (): Promise<void> => {
    const seq = ++reqSeq;
    try {
      const data = await fetchRoomLessons(roomID, get);
      if (seq !== reqSeq) return;
      onLoaded?.(data);
      render(data);
    } catch {
      if (seq !== reqSeq) return;
      host.replaceChildren();
    }
  };

  return { refresh };
}
