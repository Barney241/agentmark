import { h, $, meta, replace, icon } from "../lib/dom.js";
import { money, score as fmtScore, clock, minutes, timeOfDay, plural } from "../lib/format.js";
import { getJSON } from "../lib/live.js";
import { initTheme, Connection, emptyState } from "../lib/ui.js";
import { FOCUS_AFTER_PAIRING } from "../lib/pairing.js";

initTheme();

const REFRESH_MS = 5000;
const URGENT_MS = 10 * 60 * 1000;
const STATUS = {
  assigned: { label: "Not started", tone: "idle" },
  started: { label: "In progress", tone: "working" },
  submitted: { label: "Submitted", tone: "grading" },
  grading: { label: "Grading", tone: "grading" },
  graded: { label: "Graded", tone: "graded" },
  expired: { label: "Out of time", tone: "expired" },
};
const ACTIVE = new Set(["assigned", "started"]);

const view = {
  sessionEl: $("[data-me-session]"),
  links: $("[data-me-links]"),
  clockLabel: $("[data-me-clock-label]"),
  clockValue: $("[data-me-clock-value]"),
  clockNote: $("[data-me-clock-note]"),
  progress: $("[data-me-progress]"),
  next: $("[data-me-next]"),
  active: $("[data-me-active]"),
  activeSection: $("[data-me-active-section]"),
  done: $("[data-me-done]"),
  doneSection: $("[data-me-done-section]"),
  cards: new Map(),
};
const state = { data: null, offset: 0, timer: null, ticker: null, loaded: false };
const conn = new Connection();

function serverNow() {
  return Date.now() + state.offset;
}

function statusOf(task) {
  return STATUS[task.status] || { label: task.status, tone: "idle" };
}

function renderHeader(data) {
  const session = data.session;
  view.sessionEl.textContent = session.title ? `${session.title} · ${session.code}` : session.code;
  const links = [h("a", { class: "btn btn-secondary btn-sm", href: session.board_url }, "Leaderboard")];
  if (data.run && data.run.report_url) links.unshift(h("a", { class: "btn btn-primary btn-sm", href: data.run.report_url }, "My report", icon("arrow")));
  replace(view.links, links);
}

function sessionClosed(session) {
  return session.status === "closed" || session.status === "archived";
}

function timeIsUp(run) {
  return run.status === "expired" || (run.status === "running" && Date.parse(run.deadline) <= serverNow());
}

function waitingText(session) {
  if (sessionClosed(session)) return "This session has closed.";
  if (session.status === "draft" || session.status === "stopped") return "Waiting for the organizer to open the session. Keep this page open.";
  return "When the organizer says go, run agentmark start in your terminal. Your tasks appear here.";
}

function renderClock() {
  const data = state.data;
  if (!data) return;
  const run = data.run;
  const total = data.tasks.length || data.session.n_tasks;
  view.progress.textContent = run ? `Submitted ${data.submitted} of ${total}` : "";
  if (!run) {
    view.clockLabel.textContent = "Not started";
    view.clockValue.textContent = data.session.time_box_min ? minutes(data.session.time_box_min) : "—";
    view.clockValue.classList.remove("countdown-urgent");
    view.clockNote.textContent = data.session.time_box_min ? "on the clock once you start" : "";
    return;
  }
  const now = serverNow();
  const starts = Date.parse(run.started_at);
  const deadline = Date.parse(run.deadline);
  if (run.setting_up || now < starts) {
    view.clockLabel.textContent = "Setting up";
    view.clockValue.textContent = clock(starts - now);
    view.clockValue.classList.remove("countdown-urgent");
    view.clockNote.textContent = `The clock starts at ${timeOfDay(starts)}`;
    return;
  }
  if (run.status === "finished") {
    view.clockLabel.textContent = "Finished";
    view.clockValue.textContent = "Done";
    view.clockValue.classList.remove("countdown-urgent");
    view.clockNote.textContent = "Everything is submitted";
    return;
  }
  const left = deadline - now;
  const over = left <= 0 || run.status !== "running";
  view.clockLabel.textContent = over ? "Time is up" : "Time left";
  view.clockValue.textContent = over ? "00:00" : clock(left);
  view.clockValue.classList.toggle("countdown-urgent", !over && left < URGENT_MS);
  view.clockNote.textContent = `Deadline ${timeOfDay(deadline)}`;
}

function nextStep(data) {
  if (!data.run) return waitingText(data.session);
  const scores = data.run.report_url ? "Scores appear here and in your report as grading finishes." : "Scores appear here as grading finishes.";
  const left = data.tasks.filter((t) => ACTIVE.has(t.status));
  if (!left.length) return `${handedIn(data)} ${scores}`;
  if (sessionClosed(data.session)) return `This session has closed. Tasks you did not submit count as out of time. ${scores}`;
  if (timeIsUp(data.run)) return `Time is up. Tasks you did not submit count as out of time. ${scores}`;
  if (data.run.setting_up) return "Setup time is not counted. Get your environment ready, then work through the tasks below.";
  const working = left.find((t) => t.status === "started") || left[0];
  return `Next: task ${working.position}, ${working.title}. Run agentmark submit in its folder when you are done.`;
}

function handedIn(data) {
  const total = data.tasks.length;
  const missed = data.tasks.filter((t) => t.status === "expired").length;
  if (!missed) return "Everything is submitted.";
  if (missed === total) return total === 1 ? "Time ran out before the task was submitted, so it counts as out of time." : `Time ran out before any task was submitted, so all ${total} count as out of time.`;
  return `You submitted ${total - missed} of ${total}. ${missed === 1 ? "The other task counts" : `The other ${missed} tasks count`} as out of time.`;
}

function briefLoader(task, body) {
  let loading = false;
  let shown = false;
  return async (event) => {
    if (!event.target.open || loading) return;
    loading = true;
    if (!shown) replace(body, h("p", { class: "muted" }, "Loading the brief…"));
    try {
      const brief = await getJSON(`/api/am/web/tasks/${encodeURIComponent(task.assignment_task_id)}/brief`);
      replace(body,
        h("pre", { class: "pre pre-wrap me-brief" }, brief.brief || "This task has no written brief."),
        brief.update ? h("div", { class: "me-update" }, h("h4", null, `Update at ${timeOfDay(brief.updated_at)}`), h("pre", { class: "pre pre-wrap" }, brief.update)) : null);
      shown = true;
    } catch (error) {
      shown = false;
      replace(body, h("p", { class: "muted" }, "We could not load the brief. Close and open this section to try again. It is also in TASK.md in the task folder."));
    } finally {
      loading = false;
    }
  };
}

function createCard(task) {
  const titleId = `task-${task.assignment_task_id}-title`;
  const parts = {
    status: h("span", { class: "status" }),
    score: h("span", { class: "me-score" }),
    live: h("p", { class: "me-live" }),
    update: h("p", { class: "me-flag" }),
    report: h("span", { class: "me-report" }),
  };
  const briefBody = h("div", { class: "disclosure-body" });
  const details = h("details", { class: "disclosure me-brief-toggle" },
    h("summary", null, h("span", { class: "disclosure-title" }, "Task brief"), h("span", { class: "disclosure-hint" }, "same as TASK.md")),
    briefBody);
  details.addEventListener("toggle", briefLoader(task, briefBody));
  const tier = task.tier ? h("span", { class: `pill tier tier-${task.tier}` }, task.tier) : null;
  const card = h("article", { class: "card me-task", "aria-labelledby": titleId, "data-key": task.assignment_task_id },
    h("div", { class: "me-task-head" },
      h("div", { class: "me-task-name" },
        h("h3", { id: titleId, class: "me-task-title" }, h("span", { class: "me-task-num" }, `Task ${task.position}`), " ", task.title || task.task_id),
        h("p", { class: "task-id me-folder" }, task.folder)),
      h("div", { class: "me-task-side" }, parts.score, parts.status)),
    h("div", { class: "me-task-meta" }, tier, task.minutes ? h("span", { class: "muted" }, `about ${minutes(task.minutes)}`) : null, parts.report),
    parts.live,
    parts.update,
    details);
  card._parts = parts;
  return card;
}

function updateCard(card, task) {
  const parts = card._parts;
  const st = statusOf(task);
  parts.status.className = `status st-${st.tone}`;
  parts.status.textContent = st.label;
  const scored = task.score !== undefined && task.score !== null;
  parts.score.textContent = scored ? fmtScore(task.score) : "";
  parts.score.hidden = !scored;
  const live = task.status === "started" && task.live && (task.live.active_agents > 0 || task.live.cost_usd > 0) ? task.live : null;
  parts.live.hidden = !live;
  if (live) {
    replace(parts.live,
      h("span", { class: ["agents", live.active_agents ? "agents-on" : ""] }, plural(live.active_agents, "active agent")),
      h("span", { class: "muted" }, ` · cost so far ${money(live.cost_usd)}`));
  }
  parts.update.hidden = !task.updated;
  parts.update.textContent = task.updated ? "The organizer added an update to this task. Open the brief to read it." : "";
  replace(parts.report, task.report_url ? h("a", { href: task.report_url }, "See it in your report") : null);
}

function renderTasks(data) {
  if (!data.run) {
    view.cards.clear();
    replace(view.active, h("div", { class: "card" }, emptyState({ title: "Your tasks appear here", text: waitingText(data.session) })));
    view.doneSection.hidden = true;
    return;
  }
  const active = data.tasks.filter((t) => ACTIVE.has(t.status));
  const done = data.tasks.filter((t) => !ACTIVE.has(t.status));
  const keep = new Set(data.tasks.map((t) => t.assignment_task_id));
  for (const [key, card] of view.cards) {
    if (!keep.has(key)) {
      card.remove();
      view.cards.delete(key);
    }
  }
  const place = (list, container) => {
    list.forEach((task, i) => {
      let card = view.cards.get(task.assignment_task_id);
      if (!card) {
        card = createCard(task);
        view.cards.set(task.assignment_task_id, card);
      }
      updateCard(card, task);
      if (container.children[i] !== card) container.insertBefore(card, container.children[i] || null);
    });
    Array.from(container.children).filter((el) => !list.some((t) => t.assignment_task_id === el.dataset.key)).forEach((el) => el.remove());
  };
  if (active.length) place(active, view.active);
  else {
    const missed = data.tasks.some((t) => t.status === "expired");
    replace(view.active, h("p", { class: "muted me-empty" }, missed ? "No tasks left to work on." : "Nothing left to do. Well done."));
  }
  place(done, view.done);
  view.doneSection.hidden = !done.length;
}

function render() {
  const data = state.data;
  renderHeader(data);
  renderTasks(data);
  const next = nextStep(data);
  if (view.next.textContent !== next) view.next.textContent = next;
  renderClock();
}

async function refresh() {
  clearTimeout(state.timer);
  const started = Date.now();
  try {
    const data = await getJSON("/api/am/web/me");
    state.offset = Date.parse(data.server_now) + (Date.now() - started) / 2 - Date.now();
    state.data = data;
    state.loaded = true;
    conn.set(document.visibilityState === "visible" ? "live" : "idle");
    render();
  } catch (error) {
    if (error.status === 401) {
      window.location.reload();
      return;
    }
    conn.set("down");
  }
  if (document.visibilityState === "visible") state.timer = setTimeout(refresh, REFRESH_MS);
}

if (meta("signed-in") === "true") {
  state.ticker = setInterval(renderClock, 1000);
  document.addEventListener("visibilitychange", () => {
    if (document.visibilityState === "visible") refresh();
    else clearTimeout(state.timer);
  });
  window.addEventListener("online", refresh);
  refresh();
}

function measureTopbar() {
  const bar = $(".topbar");
  if (bar) document.documentElement.style.setProperty("--topbar-h", `${bar.offsetHeight}px`);
}

function focusAfterPairing() {
  try {
    if (!sessionStorage.getItem(FOCUS_AFTER_PAIRING)) return;
    sessionStorage.removeItem(FOCUS_AFTER_PAIRING);
  } catch (error) {
    return;
  }
  const main = $("main");
  if (main) main.focus();
}

measureTopbar();
focusAfterPairing();
window.addEventListener("resize", measureTopbar);
