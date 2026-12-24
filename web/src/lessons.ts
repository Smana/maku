// SPDX-License-Identifier: Apache-2.0

// The /learning page: teach a lesson, then the repository's lessons (lesson-rows.ts), and how to turn
// learning on when it is off.
// Every untrusted string enters the DOM via textContent only.

import { syncQuery } from "./query";
import { SignInRequired } from "./api";
import { el, labelled, named } from "./controls";
import { LESSON_STATES, LessonList, rightsOf, teachForm } from "./lesson-rows";
import { fetchLessonRepositories, fetchLessons, type Lesson, type LessonsResponse } from "./lessons-api";
import { copyButton } from "./copy";
import { plural } from "./format";
import { cachedCapabilities, fetchInstall } from "./install-banner";
import { INTROS } from "./intros";
import { mountShell } from "./shell";
import { loadingSkeleton } from "./states";
import { learningErrorCard, renderSkillsTab } from "./skills";
import type { ThemeController } from "./theme";
import { canonicalRepository, uniqueRepositories } from "./repository";

function copyableExample(title: string, text: string): HTMLElement {
  const box = el("div", { className: "lesson-example" });
  const head = el("div", { className: "lesson-example-head" });
  head.append(el("strong", { textContent: title }));
  const copyBtn = copyButton("Copy", text);
  copyBtn.dataset.act = "copy-example";
  copyBtn.setAttribute("aria-label", `Copy the example: ${title}`);
  head.append(copyBtn);
  const code = el("pre", { className: "lesson-example-code" });
  code.append(el("code", { textContent: text }));
  box.append(head, code);
  return box;
}

export async function mountLessonsPage(
  app: HTMLElement,
  get: typeof fetch = fetch,
  search: string = location.search,
  theme?: ThemeController,
): Promise<void> {
  const params = new URLSearchParams(search);
  let currentRepo = canonicalRepository(params.get("repo"));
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
  for (const st of ["all", ...LESSON_STATES]) {
    stateSelect.append(el("option", { value: st, textContent: st === "all" ? "All states" : st.charAt(0).toUpperCase() + st.slice(1) }));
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
  const { main } = mountShell(app, { section: "learning", title: "Learning", intro: INTROS.learning, tabs, get, theme });
  main.className = "settings lessons-page";
  main.append(controls, notice, content);

  let loadSeq = 0;

  const setNotice = (msg: string, tone: "ok" | "bad" | "" = "") => {
    notice.textContent = msg;
    if (tone) notice.dataset.tone = tone;
    else delete notice.dataset.tone;
  };

  // The select's repositories, each once and in its canonical spelling (repository.ts): the served
  // list, a room and ?repo= spell an owner their own way (#877).
  const listedRepos = () => uniqueRepositories([...repoSelect.options].map((o) => o.value));
  const populateRepos = (repos: string[]) => {
    const listed = uniqueRepositories(repos);
    repoSelect.replaceChildren();
    if (listed.length === 0) {
      repoSelect.append(el("option", { value: "", textContent: "Select repository…" }));
    }
    for (const r of listed) {
      repoSelect.append(el("option", { value: r, textContent: r }));
    }
    if (!currentRepo && listed.length > 0) currentRepo = listed[0];
    repoSelect.value = listed.includes(currentRepo) ? currentRepo : "";
  };

  // A repository typed by hand, or one ?repo= names outside the discovered list, joins the select
  // only once it loaded: a typo never becomes a permanent option.
  const keepRepoOption = (repo: string) => {
    if (!repo) return;
    const listed = listedRepos();
    if (listed.includes(canonicalRepository(repo))) return;
    populateRepos([...listed, repo]);
  };

  const pickRepoCard = (tab: "lessons" | "skills"): HTMLElement => {
    const card = el("section", { className: "lessons-empty" });
    const what = tab === "skills" ? "run skills" : "lessons";
    card.append(
      el("h2", { textContent: "Pick a repository" }),
      el("p", { textContent: `Choose one above, or type owner/name under Other repository to see its ${what}.` }),
    );
    return card;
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

  // The teach form outlives a change of filter, with what is typed in it.
  let teach: { repo: string; form: HTMLFormElement } | undefined;
  let taught: (l: Lesson) => void = () => {};

  const noLessons = (repo: string): HTMLElement => {
    const empty = el("section", { className: "lessons-empty" });
    if (currentState !== "all") {
      empty.append(el("h2", { textContent: `No ${currentState} lessons` }), el("p", { textContent: `${repo} has none. Pick All states to see the others.` }));
      return empty;
    }
    empty.append(
      el("h2", { textContent: "No lessons yet" }),
      el("p", { textContent: `Teach ${repo} a rule here, or in any of these three ways:` }),
      copyableExample("Pull request or issue comment", "/factory remember Run `task chart:check` before handoff when a chart changes."),
      copyableExample("Room steering message", 'Click "Remember this" on any human steering message in a room.'),
      copyableExample("CLI", `maku learning teach --repo ${repo} "Run task chart:check before handoff when a chart changes."`),
    );
    return empty;
  };

  const renderEnabled = (data: LessonsResponse) => {
    controls.hidden = false;
    const repo = data.repository || currentRepo;
    const nodes: HTMLElement[] = [];
    const list = new LessonList(repo, rightsOf(data.viewer), get, currentState !== "all");
    list.show(data.lessons ?? []);
    const empty = noLessons(repo);
    empty.hidden = list.size > 0;
    if (data.viewer?.canTeach && repo) {
      taught = (l) => {
        if (currentState !== "all" && currentState !== l.state) return; // the form says it is saved; this list is of another state
        empty.hidden = true;
        list.add(l);
      };
      if (teach?.repo !== repo) teach = { repo, form: teachForm(repo, get, (l) => taught(l)) };
      nodes.push(teach.form);
    }
    if ((data.omittedLastRun ?? 0) > 0) {
      nodes.push(el("p", { className: "lessons-cap-notice",
        textContent: `${plural(data.omittedLastRun!, "active lesson")} did not fit in the last run. Stop or codify some.` }));
    }
    content.replaceChildren(...nodes, empty, list.host);
  };

  const showTab = (tab: "lessons" | "skills") => {
    currentTab = tab;
    stateField.hidden = tab === "skills";
    renderTabs();
  };

  const applyLoaded = (data: LessonsResponse) => {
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
  };

  // After a failed load of a repository the select does not list, the select shows none rather
  // than the previous repository above the error.
  const unselectUnlisted = () => {
    if (!listedRepos().includes(currentRepo)) {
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

  const load = async () => {
    const seq = ++loadSeq;
    setNotice("");
    if (currentTab === "skills") {
      if (!currentRepo) {
        content.replaceChildren(pickRepoCard("skills"));
        return;
      }
      content.replaceChildren(loadingSkeleton("Loading lessons", 3));
      const ok = await renderSkillsTab(content, currentRepo, get, setNotice, currentSkill || undefined, () => seq === loadSeq,
        () => void load());
      if (seq !== loadSeq) return;
      if (ok) keepRepoOption(currentRepo);
      else unselectUnlisted();
      return;
    }
    if (!currentRepo) {
      content.replaceChildren(pickRepoCard("lessons"));
      return;
    }
    // Clear previous repository state immediately on reload/switch so stale data or actions never linger.
    content.replaceChildren(loadingSkeleton("Loading lessons", 3));
    try {
      const data = await fetchLessons(currentRepo, currentState, get);
      if (seq !== loadSeq) return;
      applyLoaded(data);
    } catch (err) {
      if (seq !== loadSeq) return;
      renderLoadError(err);
    }
  };

  const sync = () => syncQuery({ repo: currentRepo, state: currentState === "all" ? "" : currentState, skill: currentSkill });
  repoSelect.onchange = () => {
    currentRepo = repoSelect.value;
    currentSkill = ""; sync(); renderTabs();
    void load();
  };
  stateSelect.onchange = () => {
    currentState = stateSelect.value;
    sync();
    void load();
  };
  manualForm.onsubmit = (ev) => {
    ev.preventDefault();
    const val = canonicalRepository(manualInput.value);
    if (!val) return;
    currentRepo = val;
    manualInput.value = "";
    currentSkill = ""; sync(); renderTabs();
    void load();
  };

  renderTabs();
  if (currentTab === "skills") {
    populateRepos(await fetchLessonRepositories(get));
    await load();
    return;
  }
  content.replaceChildren(loadingSkeleton("Loading lessons", 3));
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
