import { h, $, replace } from "./dom.js";
import { getJSON } from "./live.js";
import { timeOfDay } from "./format.js";
import { viewerOwnsReport } from "./viewer.js";

const REFRESH_MS = 30000;
const TICK_MS = 1000;

export function showsNextPanel(progress) {
  return viewerOwnsReport() && Boolean(progress && progress.active);
}

function timeLeft(ms) {
  const total = Math.max(0, Math.floor(ms / 1000));
  const hours = Math.floor(total / 3600);
  const mins = Math.floor((total % 3600) / 60);
  const secs = total % 60;
  if (hours > 0) return `${hours}h ${String(mins).padStart(2, "0")}m`;
  return `${mins}m ${String(secs).padStart(2, "0")}s`;
}

function taskItem(task) {
  return h("li", { class: ["next-task", task.submitted && "next-task-done"] },
    h("code", {}, task.folder),
    h("span", { class: "next-task-title" }, task.title),
    h("span", { class: "next-task-state" }, task.submitted ? "Submitted" : "Not submitted yet"));
}

export function initNextPanel(slug) {
  const panel = $("[data-next-panel]");
  if (!panel || !slug) return;
  const clockEl = $("[data-next-clock]", panel);
  const tasksEl = $("[data-next-tasks]", panel);
  const state = { progress: null, offset: 0, refresh: null, tick: null };

  function stop() {
    clearTimeout(state.refresh);
    clearInterval(state.tick);
    panel.hidden = true;
  }

  function renderClock() {
    const progress = state.progress;
    if (!progress || !progress.deadline) return;
    if (progress.setting_up) {
      clockEl.textContent = "Task setup is still running. Your clock starts when it finishes.";
      return;
    }
    const left = Date.parse(progress.deadline) - (Date.now() + state.offset);
    if (left <= 0) {
      stop();
      return;
    }
    const localDeadline = new Date(Date.parse(progress.deadline) - state.offset).toISOString();
    clockEl.textContent = `Time left: ${timeLeft(left)} (deadline ${timeOfDay(localDeadline)} your time).`;
  }

  async function load() {
    try {
      const progress = await getJSON(`/api/am/reports/${encodeURIComponent(slug)}/progress`);
      if (!showsNextPanel(progress)) {
        stop();
        return;
      }
      state.progress = progress;
      state.offset = Date.parse(progress.server_now) - Date.now();
      replace(tasksEl, (progress.tasks || []).map(taskItem));
      panel.hidden = false;
      renderClock();
      if (!state.tick) state.tick = setInterval(renderClock, TICK_MS);
    } catch {
      if (!state.progress) panel.hidden = true;
    }
    state.refresh = setTimeout(load, REFRESH_MS);
  }

  load();
}
