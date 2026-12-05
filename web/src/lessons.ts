// SPDX-License-Identifier: Apache-2.0

// The /learning page: lists repository lessons, lets maintainers teach, stop,
// and resume lessons, and explains how to enable learning when it is off.
// Every untrusted string enters the DOM via textContent only.

import { SignInRequired } from "./api";
import { mountBrand } from "./brand";
import { button, el, labelled, named } from "./controls";
import {
  actOnLesson,
  codifyLesson,
  editLesson,
  fetchLessonRepositories,
  fetchLessons,
  teachLesson,
  type Lesson,
  type LessonsResponse,
} from "./lessons-api";
import { cachedCapabilities, fetchInstall } from "./install-banner";
import { ensureSkipLink, mountPrimaryNav, mountSystemLink } from "./settingslink";
import { maxLessons, skillRequestForm } from "./skill-request";
import { learningErrorCard, renderSkillsTab } from "./skills";
import { when } from "./summary";
import { mountThemeButton, type ThemeController } from "./theme";

const LESSON_STATES = ["all", "active", "stopped", "suspended", "dormant", "codified", "dismissed"];

function timeNode(iso: string): HTMLTimeElement {
  const t = document.createElement("time");
  t.setAttribute("datetime", iso);
  t.textContent = when(iso);
  return t;
}

function safeSourceNode(source: string): Node {
  if (!source) return document.createTextNode("Web UI or CLI");
  if (source.startsWith("/r/")) {
    return el("a", { href: source, textContent: source });
  }
  try {
    const u = new URL(source);
    if (u.protocol === "https:" || u.protocol === "http:") {
      return el("a", { href: u.href, textContent: source, rel: "noopener noreferrer", target: "_blank" });
    }
  } catch {
    // Fall back to plain text.
  }
  return document.createTextNode(source);
}

function metaItem(label: string, value: Node | string): HTMLElement {
  const wrap = el("div", { className: "lesson-meta-item" });
  wrap.append(
    el("dt", { textContent: label }),
    el("dd", {}),
  );
  wrap.querySelector("dd")!.append(value);
  return wrap;
}

function copyableExample(title: string, text: string, onCopied: (msg: string) => void): HTMLElement {
  const box = el("div", { className: "lesson-example" });
  const head = el("div", { className: "lesson-example-head" });
  head.append(el("strong", { textContent: title }));
  const copyBtn = button("Copy", "copy-example", () => {
    void navigator.clipboard?.writeText(text).catch(() => {});
    onCopied(`Copied example: ${title}`);
  });
  head.append(copyBtn);
  const code = el("pre", { className: "lesson-example-code" });
  code.append(el("code", { textContent: text }));
  box.append(head, code);
  return box;
}

function sortAttentionFirst(items: Lesson[]): Lesson[] {
  const attention = (s: string) => (s === "suspended" ? 0 : s === "proposed" ? 1 : 2);
  return [...items].sort((a, b) => attention(a.state) - attention(b.state));
}

function safePullRequestLink(repo: string, prNumber: number, explicitURL?: string): HTMLAnchorElement | null {
  let href = "";
  if (explicitURL) {
    try {
      const u = new URL(explicitURL);
      if (u.protocol === "https:" || u.protocol === "http:") href = u.href;
    } catch {
      // Fall back below.
    }
  }
  if (!href && /^[^/\s]+\/[^/\s]+$/.test(repo)) {
    const [owner, name] = repo.split("/");
    href = `https://github.com/${encodeURIComponent(owner)}/${encodeURIComponent(name)}/pull/${prNumber}`;
  }
  if (!href) return null;
  return el("a", {
    className: "lesson-pr-link",
    href,
    textContent: `PR #${prNumber}`,
    rel: "noopener noreferrer",
    target: "_blank",
  });
}

export async function mountLessonsPage(
  app: HTMLElement,
  get: typeof fetch = fetch,
  search: string = location.search,
  theme?: ThemeController,
): Promise<void> {
  document.title = "Learning · Maku";
  ensureSkipLink("main");

  const header = el("header", { className: "page-header" });
  mountBrand(header);
  header.append(el("h1", { className: "page-title", textContent: "Learning" }));
  const headerActions = el("div", { className: "header-actions" });
  mountPrimaryNav(headerActions, "learning", get);
  mountSystemLink(headerActions, "/system", false);
  if (theme) mountThemeButton(headerActions, theme);
  header.append(headerActions);

  const main = el("main", { className: "settings lessons-page", id: "main" });

  const params = new URLSearchParams(search);
  let currentRepo = (params.get("repo") ?? "").trim();
  let currentState = (params.get("state") ?? "all").trim() || "all";
  // Lessons and Skills have their own switches: with no tab asked for, an install whose lessons
  // are off but whose skills are on opens on Skills rather than on the Lessons-off card.
  const tabParam = params.get("tab");
  const skillsOnly = (caps: { learning?: boolean; skills?: boolean } | null | undefined) => caps?.learning === false && caps.skills === true;
  let currentTab: "lessons" | "skills" =
    tabParam === "skills" || (tabParam === null && skillsOnly(cachedCapabilities(get))) ? "skills" : "lessons";
  let currentSkill = (params.get("skill") ?? "").trim();
  // The section's tabs sit on the header band, as Policies' and Routines' do (DESIGN.md › Section nav).
  const tabs = el("nav", { className: "section-nav" });
  tabs.setAttribute("aria-label", "Learning");
  const tabLink = (id: "lessons" | "skills", label: string) => {
    const q = new URLSearchParams();
    if (currentRepo) q.set("repo", currentRepo);
    q.set("tab", id);
    const a = el("a", { href: `/learning?${q}`, textContent: label });
    if (id === currentTab) a.setAttribute("aria-current", "page");
    return a;
  };
  const renderTabs = () => tabs.replaceChildren(tabLink("lessons", "Lessons"), tabLink("skills", "Skills"));

  const controls = el("div", { className: "lessons-controls" });
  const repoSelect = named(el("select", { name: "repository" }), "Repository");
  const stateSelect = named(el("select", { name: "state" }), "State");
  for (const st of LESSON_STATES) {
    stateSelect.append(el("option", { value: st, textContent: st === "all" ? "All states" : st }));
  }
  stateSelect.value = LESSON_STATES.includes(currentState) ? currentState : "all";

  const manualForm = el("form", { className: "lessons-repo-manual" });
  const manualInput = el("input", { type: "text", name: "repoManual", placeholder: "owner/name" });
  const manualBtn = el("button", { type: "submit", textContent: "Open" });
  manualForm.append(labelled("Other repository", manualInput), manualBtn);

  const stateField = labelled("State", stateSelect);
  stateField.hidden = currentTab === "skills";
  controls.append(labelled("Repository", repoSelect), stateField, manualForm);

  const notice = el("p", { className: "lessons-notice" });
  notice.setAttribute("role", "status");

  const content = el("div", { className: "lessons-content" });
  main.append(controls, notice, content);
  app.replaceChildren(header, tabs, main);

  let inFlight = false;
  let loadSeq = 0;
  // The lessons picked for "Codify into a skill"; a redraw clears them with the cards.
  const selected = new Set<number>();
  let onSelection = () => {};
  const codifyPRUrls = new Map<number, string>();

  const setNotice = (msg: string, tone: "ok" | "bad" | "" = "") => {
    notice.textContent = msg;
    if (tone) notice.dataset.tone = tone;
    else delete notice.dataset.tone;
  };

  const populateRepos = (repos: string[]) => {
    const seen = new Map<string, string>();
    for (const r of repos) {
      if (r && !seen.has(r.toLowerCase())) seen.set(r.toLowerCase(), r);
    }
    repoSelect.replaceChildren();
    if (seen.size === 0) {
      repoSelect.append(el("option", { value: "", textContent: "Select repository…" }));
    }
    for (const key of [...seen.keys()].sort()) {
      const r = seen.get(key)!;
      repoSelect.append(el("option", { value: r, textContent: r }));
    }
    if (!currentRepo && seen.size > 0) {
      const firstKey = [...seen.keys()].sort()[0];
      currentRepo = seen.get(firstKey)!;
    }
    // GitHub repository names are case-insensitive: select the listed option whatever the case in ?repo=.
    repoSelect.value = seen.get(currentRepo.toLowerCase()) ?? currentRepo;
  };

  // A repository typed by hand, or one ?repo= names outside the discovered list, joins the select
  // only once it loaded: a typo never becomes a permanent option.
  const keepRepoOption = (repo: string) => {
    if (!repo) return;
    const listed = [...repoSelect.options].map((o) => o.value).filter(Boolean);
    if (listed.some((r) => r.toLowerCase() === repo.toLowerCase())) return;
    populateRepos([...listed, repo]);
  };

  const pickRepoCard = (): HTMLElement => {
    const card = el("section", { className: "lessons-empty" });
    card.append(
      el("h2", { textContent: "Pick a repository" }),
      el("p", { textContent: "Choose one above, or type owner/name under Other repository to see its run skills." }),
    );
    return card;
  };
  const setActionButtonsDisabled = (disabled: boolean) => {
    for (const btn of content.querySelectorAll<HTMLButtonElement | HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement>(
      "button, input, textarea, select",
    )) {
      btn.disabled = disabled;
    }
  };

  const renderDisabled = () => {
    controls.hidden = true;
    const card = el("section", { className: "lessons-off" });
    const skillsQuery = new URLSearchParams();
    if (currentRepo) skillsQuery.set("repo", currentRepo);
    skillsQuery.set("tab", "skills");
    const enable = el("p", {});
    const skillsLine = el("p", {});
    skillsLine.append(
      "Lessons are off on this install. Run skills don't need them: see the ",
      el("a", { href: `/learning?${skillsQuery}`, textContent: "Skills" }),
      " tab.",
    );
    // The line points at the Skills tab, so it shows only once the install says skills are on.
    void fetchInstall(get).then((info) => {
      if (info?.capabilities?.skills === true && content.contains(card)) enable.before(skillsLine);
    });
    card.append(
      el("h2", { textContent: "Lessons are off" }),
      el("p", {
        textContent:
          "Maintainers can teach repository-scoped lessons that are recalled into implementer and reviewer briefs on the next run. Every use stays visible in the room and can be stopped in one step.",
      }),
    );
    enable.append("Turn lessons on with ", el("code", { textContent: "learning.enabled: true" }), " in the broker chart values.");
    card.append(enable);
    content.replaceChildren(card);
  };

  const renderTeachForm = (repo: string): HTMLFormElement => {
    const form = el("form", { className: "lessons-teach-form" });
    form.dataset.act = "teach-lesson";
    form.append(el("h2", { textContent: "Teach a lesson" }));

    const textField = named(
      el("textarea", {
        name: "text",
        rows: 2,
        maxLength: 500,
        required: true,
        placeholder: "Run task chart:check before handoff when a chart changes.",
      }),
      "Lesson rule",
    );
    const classField = named(
      el("input", { type: "text", name: "class", placeholder: "All tasks (optional)" }),
      "Task class",
    );
    const pathsField = named(
      el("input", { type: "text", name: "paths", placeholder: "charts/**, docs/** (optional)" }),
      "Path globs",
    );
    const dataClassField = named(el("select", { name: "dataClass" }), "Data class");
    dataClassField.append(
      el("option", { value: "public", textContent: "public" }),
      el("option", { value: "internal", textContent: "internal" }),
    );
    const submitBtn = el("button", { type: "submit", className: "primary", textContent: "Teach a lesson" });

    const fields = el("div", { className: "lessons-teach-grid" });
    fields.append(
      labelled("Rule", textField),
      labelled("Task class", classField),
      labelled("Paths", pathsField),
      labelled("Data class", dataClassField),
    );
    form.append(fields, submitBtn);

    form.onsubmit = (ev) => {
      ev.preventDefault();
      if (inFlight) return;
      const text = textField.value.trim();
      if (!text) {
        setNotice("Write the lesson text before saving it.", "bad");
        return;
      }
      const paths = pathsField.value
        .split(",")
        .map((p) => p.trim())
        .filter(Boolean);
      inFlight = true;
      setActionButtonsDisabled(true);
      setNotice("");
      void teachLesson(
        {
          repository: repo,
          text,
          class: classField.value.trim(),
          paths,
          dataClass: dataClassField.value,
        },
        get,
      )
        .then(async () => {
          await load({ msg: "Lesson saved.", tone: "ok" });
        })
        .catch((err) => {
          if (!(err instanceof SignInRequired)) {
            setNotice(err instanceof Error ? err.message : String(err), "bad");
          }
        })
        .finally(() => {
          inFlight = false;
          setActionButtonsDisabled(false);
        });
    };
    return form;
  };

  const renderEditForm = (repo: string, lesson: Lesson, onCancel: () => void): HTMLFormElement => {
    const form = el("form", { className: "lesson-edit-form" });
    form.dataset.act = "edit-lesson-form";

    const textField = named(
      el("textarea", {
        name: "text",
        rows: 2,
        maxLength: 500,
        required: true,
        value: lesson.text,
      }),
      "Lesson rule",
    );
    const classField = named(
      el("input", { type: "text", name: "class", value: lesson.class, placeholder: "All tasks (optional)" }),
      "Task class",
    );
    const pathsField = named(
      el("input", {
        type: "text",
        name: "paths",
        value: (lesson.paths ?? []).join(", "),
        placeholder: "charts/**, docs/** (optional)",
      }),
      "Path globs",
    );
    const fields = el("div", { className: "lessons-teach-grid" });
    fields.append(
      labelled("Rule", textField),
      labelled("Task class", classField),
      labelled("Paths", pathsField),
    );

    const formActions = el("div", { className: "lesson-actions" });
    const saveBtn = el("button", { type: "submit", className: "primary", textContent: "Save" });
    const cancelBtn = button("Cancel", "cancel-edit-lesson", onCancel);
    formActions.append(saveBtn, cancelBtn);
    form.append(fields, formActions);

    form.onsubmit = (ev) => {
      ev.preventDefault();
      if (inFlight) return;
      const text = textField.value.trim();
      if (!text) {
        setNotice("Write the lesson text before saving it.", "bad");
        return;
      }
      const paths = pathsField.value
        .split(",")
        .map((p) => p.trim())
        .filter(Boolean);
      inFlight = true;
      setActionButtonsDisabled(true);
      setNotice("");
      void editLesson(
        repo,
        lesson.number,
        {
          version: lesson.version,
          text,
          class: classField.value.trim(),
          paths,
        },
        get,
      )
        .then(async () => {
          await load({ msg: "Lesson updated.", tone: "ok" });
        })
        .catch((err) => {
          if (!(err instanceof SignInRequired)) {
            setNotice(err instanceof Error ? err.message : String(err), "bad");
          }
        })
        .finally(() => {
          inFlight = false;
          setActionButtonsDisabled(false);
        });
    };
    return form;
  };

  const renderLessonCard = (
    repo: string,
    lesson: Lesson,
    canStop: boolean,
    canResume: boolean,
    canEdit: boolean,
    canCodify: boolean,
  ): HTMLElement => {
    const card = el("article", { className: "lesson-card" });
    if (lesson.state === "suspended" || lesson.state === "proposed") {
      card.dataset.attention = lesson.state;
    }

    const head = el("div", { className: "lesson-card-head" });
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
    } else if (lesson.state === "proposed") {
      head.append(el("span", { className: "lesson-attention", textContent: "Proposed" }));
    }
    if (lesson.readyToCodify) {
      head.append(el("span", { className: "lesson-ready", textContent: "ready to codify" }));
    }

    const body = el("p", { className: "lesson-text", textContent: lesson.text });

    const meta = el("dl", { className: "lesson-meta" });
    const scopeParts = [lesson.class || "All tasks"];
    if (lesson.paths?.length) scopeParts.push(`paths: ${lesson.paths.join(", ")}`);
    meta.append(
      metaItem("Scope", scopeParts.join(" · ")),
      metaItem("Taught by", lesson.taughtBy),
      metaItem("Source", safeSourceNode(lesson.source)),
      metaItem("Times used", String(lesson.recallCount)),
      metaItem("Last used", lesson.lastRecalledAt ? timeNode(lesson.lastRecalledAt) : "Never"),
      metaItem("Not relevant votes", String(lesson.notRelevantCount)),
      metaItem("Taught", timeNode(lesson.createdAt)),
      metaItem("Updated", timeNode(lesson.updatedAt)),
    );

    card.append(head, body, meta);

    if (canEdit && lesson.votes?.length) {
      const summary = lesson.votes
        .map((v) => (v.roomID ? `${v.actor} (${v.roomID})` : v.actor))
        .join(", ");
      card.append(
        el("p", {
          className: "lesson-votes",
          textContent: `Marked not relevant by: ${summary}`,
        }),
      );
    }

    const editHost = el("div", { className: "lesson-edit-host" });
    card.append(editHost);

    const actions = el("div", { className: "lesson-actions" });
    if (canEdit && lesson.state !== "codified" && lesson.state !== "dismissed") {
      const editBtn = button("Edit", "edit-lesson", () => {
        if (editHost.childElementCount > 0) {
          editHost.replaceChildren();
          return;
        }
        editHost.replaceChildren(
          renderEditForm(repo, lesson, () => {
            editHost.replaceChildren();
          }),
        );
      });
      actions.append(editBtn);
    }
    if (canStop && lesson.state === "active") {
      const stopBtn = button("Stop", "stop-lesson", () => {
        if (inFlight) return;
        inFlight = true;
        setActionButtonsDisabled(true);
        setNotice("");
        void actOnLesson(repo, lesson.number, { action: "stop" }, get)
          .then(async () => {
            await load();
          })
          .catch((err) => {
            if (!(err instanceof SignInRequired)) {
              setNotice(err instanceof Error ? err.message : String(err), "bad");
            }
          })
          .finally(() => {
            inFlight = false;
            setActionButtonsDisabled(false);
          });
      });
      actions.append(stopBtn);
    }
    if (canResume && (lesson.state === "stopped" || lesson.state === "suspended" || lesson.state === "dormant")) {
      const resumeBtn = button("Resume", "resume-lesson", () => {
        if (inFlight) return;
        inFlight = true;
        setActionButtonsDisabled(true);
        setNotice("");
        void actOnLesson(repo, lesson.number, { action: "resume" }, get)
          .then(async () => {
            await load();
          })
          .catch((err) => {
            if (!(err instanceof SignInRequired)) {
              setNotice(err instanceof Error ? err.message : String(err), "bad");
            }
          })
          .finally(() => {
            inFlight = false;
            setActionButtonsDisabled(false);
          });
      });
      actions.append(resumeBtn);
    }
    if (lesson.codifyPR) {
      const prLink = safePullRequestLink(repo, lesson.codifyPR, codifyPRUrls.get(lesson.number));
      if (prLink) actions.append(prLink);
      else actions.append(el("span", { className: "lesson-pr-link", textContent: `PR #${lesson.codifyPR}` }));
    } else if (canCodify && lesson.state === "active") {
      const pick = el("input", { type: "checkbox" });
      pick.dataset.act = "select-lesson";
      // click, not change: it fires for a mouse, the keyboard and the label alike, and a detached
      // page (the tests') fires no change event.
      pick.onclick = () => {
        if (pick.checked) selected.add(lesson.number);
        else selected.delete(lesson.number);
        onSelection();
      };
      const pickLabel = el("label", { className: "lesson-select" });
      pickLabel.append(pick, "Add to a skill");
      actions.append(pickLabel);
      const codifyBtn = button("Codify", "codify-lesson", () => {
        if (inFlight) return;
        inFlight = true;
        setActionButtonsDisabled(true);
        setNotice("");
        void codifyLesson(repo, lesson.number, get)
          .then(async (res) => {
            if (res.pullRequest?.url) {
              codifyPRUrls.set(lesson.number, res.pullRequest.url);
            }
            const msg = res.pullRequest?.created
              ? `Opened pull request #${res.pullRequest.number}.`
              : `Pull request #${res.pullRequest.number} is already open.`;
            await load({ msg, tone: "ok" });
          })
          .catch((err) => {
            if (!(err instanceof SignInRequired)) {
              setNotice(err instanceof Error ? err.message : String(err), "bad");
            }
          })
          .finally(() => {
            inFlight = false;
            setActionButtonsDisabled(false);
          });
      });
      actions.append(codifyBtn);
    }
    if (actions.childElementCount > 0) card.append(actions);
    return card;
  };

  // renderCodifySkill is "Codify into a skill": the lessons ticked on their cards become one skill
  // request (plan 3), filed through the hand-off. Up to maxLessons, the factory's recall cap.
  const renderCodifySkill = (repo: string): HTMLElement => {
    const box = el("section", { className: "lessons-skill-actions" });
    const slot = el("div", { className: "skill-request-slot" });
    const hint = el("p", { className: "hint", textContent: "Tick the lessons a skill should hold, then codify them together." });
    const codifySkill = button("Codify into a skill", "codify-into-skill", () => {
      if (slot.firstChild) return;
      const form = skillRequestForm(repo, get, [...selected].sort((a, b) => a - b), (msg) => setNotice(msg, "ok"));
      slot.replaceChildren(form);
      form.querySelector("textarea")?.focus();
    });
    codifySkill.disabled = true;
    onSelection = () => {
      codifySkill.disabled = selected.size === 0 || selected.size > maxLessons;
      hint.textContent = selected.size > maxLessons
        ? `A skill codifies at most ${maxLessons} lessons; ${selected.size} are ticked.`
        : "Tick the lessons a skill should hold, then codify them together.";
    };
    box.append(codifySkill, hint, slot);
    return box;
  };

  const renderEnabled = (data: LessonsResponse) => {
    controls.hidden = false;
    const repo = data.repository || currentRepo;
    const viewer = data.viewer ?? { canTeach: false, canStop: false, canResume: false };
    const canEdit = viewer.canEdit ?? viewer.canTeach;
    const canCodify = viewer.canCodify ?? viewer.canStop;
    const lessons = sortAttentionFirst(data.lessons ?? []);
    const nodes: HTMLElement[] = [];
    selected.clear();
    onSelection = () => {};

    if ((data.omittedLastRun ?? 0) > 0) {
      nodes.push(
        el("p", {
          className: "lessons-cap-notice",
          textContent: `${data.omittedLastRun} active lessons did not fit in the last run. Stop or codify some.`,
        }),
      );
    }

    if (lessons.length === 0) {
      const empty = el("section", { className: "lessons-empty" });
      empty.append(el("h2", { textContent: "No lessons yet" }));
      if (currentState !== "all") {
        empty.append(el("p", { textContent: `No ${currentState} lessons in ${repo}.` }));
      } else {
        empty.append(
          el("p", { textContent: `Teach ${repo} a rule using any of these three ways:` }),
          copyableExample(
            "Pull request or issue comment",
            "/factory remember Run `task chart:check` before handoff when a chart changes.",
            (msg) => setNotice(msg, "ok"),
          ),
          copyableExample(
            "Room steering message",
            'Click "Remember this" on any human steering message in a room.',
            (msg) => setNotice(msg, "ok"),
          ),
          copyableExample(
            "CLI",
            `maku learning teach --repo ${repo} "Run task chart:check before handoff when a chart changes."`,
            (msg) => setNotice(msg, "ok"),
          ),
        );
      }
      nodes.push(empty);
    } else {
      const list = el("div", { className: "lessons-list" });
      for (const l of lessons) {
        list.append(renderLessonCard(repo, l, viewer.canStop, viewer.canResume, canEdit, canCodify));
      }
      nodes.push(list);
      if (canCodify && repo && lessons.some((l) => l.state === "active" && !l.codifyPR)) {
        nodes.push(renderCodifySkill(repo));
      }
    }

    if (viewer.canTeach && repo) {
      nodes.push(renderTeachForm(repo));
    }
    content.replaceChildren(...nodes);
  };

  const renderLessonsSkeleton = (rows = 3): HTMLElement => {
    const wrap = el("div", { className: "skeleton" });
    wrap.setAttribute("role", "status");
    wrap.setAttribute("aria-label", "Loading lessons");
    for (let i = 0; i < rows; i++) wrap.append(el("div", { className: "sk-msg" }));
    return wrap;
  };

  const showTab = (tab: "lessons" | "skills") => {
    currentTab = tab;
    stateField.hidden = tab === "skills";
    renderTabs();
  };

  const applyLoaded = (data: LessonsResponse, preserveNotice?: { msg: string; tone: "ok" | "bad" }) => {
    if (!data.enabled) {
      renderDisabled();
      // The capability probe can land after the first paint: once it says lessons are off but
      // skills are on, a page opened with no tab moves to Skills.
      if (tabParam === null) {
        const seq = loadSeq;
        void fetchInstall(get).then((info) => {
          if (seq !== loadSeq || currentTab !== "lessons" || !skillsOnly(info?.capabilities)) return;
          controls.hidden = false;
          showTab("skills");
          void load();
        });
      }
      return;
    }
    renderEnabled(data);
    keepRepoOption(currentRepo);
    if (preserveNotice) setNotice(preserveNotice.msg, preserveNotice.tone);
  };

  // After a failed load of a repository the select does not list, the select shows none rather
  // than the previous repository above the error.
  const unselectUnlisted = () => {
    if ([...repoSelect.options].every((o) => o.value.toLowerCase() !== currentRepo.toLowerCase())) {
      if (![...repoSelect.options].some((o) => o.value === "")) {
        const none = el("option", { value: "", textContent: "Select a repository…" });
        none.disabled = true;
        repoSelect.prepend(none);
      }
      repoSelect.value = "";
    }
  };

  const renderLoadError = (err: unknown) => {
    if (err instanceof SignInRequired) {
      content.replaceChildren();
      return;
    }
    unselectUnlisted();
    const title = currentRepo ? `Couldn't load lessons for ${currentRepo}` : "Couldn't load lessons";
    content.replaceChildren(learningErrorCard(title, err instanceof Error ? err.message : String(err), () => void load()));
  };

  const load = async (preserveNotice?: { msg: string; tone: "ok" | "bad" }) => {
    const seq = ++loadSeq;
    if (!preserveNotice) setNotice("");
    if (currentTab === "skills") {
      if (!currentRepo) {
        content.replaceChildren(pickRepoCard());
        return;
      }
      content.replaceChildren(renderLessonsSkeleton(3));
      const ok = await renderSkillsTab(content, currentRepo, get, setNotice, currentSkill || undefined, () => seq === loadSeq,
        () => void load());
      if (seq !== loadSeq) return;
      if (ok) keepRepoOption(currentRepo);
      else unselectUnlisted();
      return;
    }
    // Clear previous repository state immediately on reload/switch so stale data or actions never linger.
    content.replaceChildren(renderLessonsSkeleton(3));
    try {
      const data = await fetchLessons(currentRepo, currentState, get);
      if (seq !== loadSeq) return;
      applyLoaded(data, preserveNotice);
    } catch (err) {
      if (seq !== loadSeq) return;
      renderLoadError(err);
    }
  };

  repoSelect.onchange = () => {
    currentRepo = repoSelect.value;
    codifyPRUrls.clear();
    currentSkill = ""; renderTabs();
    void load();
  };
  stateSelect.onchange = () => {
    currentState = stateSelect.value;
    void load();
  };
  manualForm.onsubmit = (ev) => {
    ev.preventDefault();
    const val = manualInput.value.trim();
    if (!val) return;
    currentRepo = val;
    codifyPRUrls.clear();
    manualInput.value = "";
    currentSkill = ""; renderTabs();
    void load();
  };

  renderTabs();
  if (currentTab === "skills") {
    populateRepos(await fetchLessonRepositories(get));
    await load();
    return;
  }
  content.replaceChildren(renderLessonsSkeleton(3));
  if (currentRepo) {
    const seq = ++loadSeq;
    const [discovered, lessonsResult] = await Promise.all([
      fetchLessonRepositories(get),
      fetchLessons(currentRepo, currentState, get)
        .then((data) => ({ ok: true as const, data }))
        .catch((err: unknown) => ({ ok: false as const, err })),
    ]);
    populateRepos(discovered);
    if (seq !== loadSeq) return;
    if (lessonsResult.ok) {
      applyLoaded(lessonsResult.data);
    } else {
      renderLoadError(lessonsResult.err);
    }
    return;
  }
  const discovered = await fetchLessonRepositories(get);
  populateRepos(discovered);
  await load();
}
