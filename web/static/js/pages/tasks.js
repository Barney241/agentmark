import { h, $, replace } from "../lib/dom.js";
import { money, pct, minutes } from "../lib/format.js";
import { getJSON } from "../lib/live.js";
import { initTheme, emptyState, errorState } from "../lib/ui.js";

initTheme();

const root = $("[data-root]");
const filtersEl = $("[data-filters]");
const banner = $("[data-banner]");
const state = { tasks: [], filters: { area: "all", stack: "all", tier: "all" }, loaded: false };

const STATUS = {
  ok: { label: "Calibrated", cls: "st-graded" },
  stale: { label: "Calibration out of date", cls: "st-flagged" },
  mismatch: { label: "Difficulty under review", cls: "st-flagged" },
  missing: { label: "Not calibrated yet", cls: "st-expired" },
};

function segmented(name, options) {
  return h("div", { class: "filter-group" },
    h("span", { class: "filter-label", id: `f-${name}` }, name),
    h("div", { class: "seg", role: "group", "aria-labelledby": `f-${name}` },
      ["all", ...options].map((value) => h("button", {
        type: "button",
        "aria-pressed": state.filters[name] === value ? "true" : "false",
        onclick: () => {
          state.filters[name] = value;
          renderFilters();
          renderCards();
        },
      }, value))));
}

function renderFilters() {
  const stacks = Array.from(new Set(state.tasks.flatMap((t) => t.stack || []))).sort();
  replace(filtersEl,
    segmented("area", ["frontend", "backend", "fullstack"]),
    stacks.length ? segmented("stack", stacks) : null,
    segmented("tier", ["easy", "medium", "hard"]));
}

function miniStat(label, value, ratio) {
  let meter = null;
  if (ratio !== undefined) {
    const fill = h("span");
    fill.style.width = Math.max(0, Math.min(1, ratio)) * 100 + "%";
    meter = h("div", { class: "meter", "aria-hidden": "true" }, fill);
  }
  return h("div", { class: "mini-stat" }, h("div", { class: "mini-stat-label" }, label), h("div", { class: "mini-stat-value" }, value), meter);
}

function card(task) {
  const cal = task.calibration || {};
  const status = STATUS[cal.status] || STATUS.missing;
  const calibrated = cal.status && cal.status !== "missing";
  return h("article", { class: "card task-card" },
    h("div", { class: "task-card-head" },
      h("div", null, h("h2", { class: "task-title" }, task.title || task.task_id), h("div", { class: "task-id" }, task.task_id)),
      h("span", { class: `pill tier tier-${task.tier}` }, task.tier || "—")),
    h("div", { class: "task-meta" },
      h("span", { class: "pill" }, task.area),
      (task.stack || []).map((s) => h("span", { class: "tag" }, s)),
      h("span", { class: "pill" }, `About ${task.minutes || "?"} min`)),
    h("div", { class: "task-stats" },
      miniStat("Median time", calibrated && cal.median_min ? minutes(cal.median_min) : "—"),
      miniStat("First-try pass", calibrated ? pct(cal.one_shot_pass_rate) : "—", calibrated ? cal.one_shot_pass_rate : undefined),
      miniStat("Median cost", calibrated && cal.median_cost_usd ? money(cal.median_cost_usd) : "—")),
    h("p", { class: `status task-cal ${status.cls}` }, status.label));
}

function renderCards() {
  const f = state.filters;
  const shown = state.tasks.filter((t) =>
    (f.area === "all" || t.area === f.area) &&
    (f.tier === "all" || t.tier === f.tier) &&
    (f.stack === "all" || (t.stack || []).includes(f.stack)));
  if (!state.tasks.length) {
    replace(root, emptyState({ title: "No public tasks yet", text: "The organizer has not published any tasks. They appear here once they are marked public." }));
    return;
  }
  if (!shown.length) {
    replace(root, emptyState({ title: "No tasks match these filters", action: h("button", { class: "btn btn-secondary", type: "button", onclick: () => { state.filters = { area: "all", stack: "all", tier: "all" }; renderFilters(); renderCards(); } }, "Clear filters") }));
    return;
  }
  replace(root, shown.map(card));
}

async function load() {
  try {
    state.tasks = await getJSON("/api/am/tasks");
    state.loaded = true;
    banner.hidden = true;
    renderFilters();
    renderCards();
  } catch (error) {
    if (state.loaded) {
      banner.hidden = false;
      banner.textContent = "Reconnecting… showing the last loaded tasks.";
    } else {
      replace(root, errorState({ title: "Reconnecting…", text: "The task registry is not reachable right now. Retrying in a few seconds." }));
    }
    setTimeout(load, 5000);
  }
}

load();
