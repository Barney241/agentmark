import { h, $, meta, replace, icon } from "../lib/dom.js";
import { money, score as fmtScore, relTime, plural } from "../lib/format.js";
import { client, LiveView } from "../lib/live.js";
import { initTheme, emptyState, errorState, flip, statusPill, noteItem, bindCopy } from "../lib/ui.js";
import { histogram } from "../lib/charts.js";
import { isViewerRow } from "../lib/viewer.js";
import { loadBoardMeta, loadBoard, subscribeBoard, sortRows, taskState, rowSignal, feedSentence, feedDot, eventTime, countdownText, remaining, publicBase, joinURL, withoutScheme, liveSpend, spendLabel } from "../lib/session.js";

initTheme();

const code = meta("code");
const root = $("[data-root]");
const pb = client();
const state = { meta: null, rows: new Map(), feed: [], rendered: false, changed: new Set(), open: new Set() };
const view = { rows: null, feed: null, stats: null, countdown: null, foot: null, card: null, els: new Map(), empty: null };
const wide = window.matchMedia("(min-width: 1081px)");

function renderPrivate(info) {
  replace(root, h("div", { class: "private-board card" },
    h("div", { class: "state" },
      h("div", { class: "lock" }, icon("lock")),
      h("h1", { class: "state-title" }, "This leaderboard is private"),
      h("p", { class: "state-text" }, info.title ? `The organizer of “${info.title}” keeps this leaderboard private. You still get your own report link when the session closes.` : "The organizer keeps this leaderboard private. You still get your own report link when the session closes."),
      h("div", { class: "state-actions" }, h("a", { class: "btn btn-secondary", href: "/" }, "Go to the start page")))));
}

function statTile(label, value, note) {
  return h("div", { class: "stat" }, h("div", { class: "stat-label" }, label), value, note || null);
}

function subtitle(session) {
  const parts = [plural(session.n_tasks || 0, "task")];
  if (session.time_box_min) parts.push(`${session.time_box_min}-minute time box`);
  const closed = ["closed", "archived"].includes(session.status);
  parts.push(closed ? "Scores are final" : "Scores update as submissions are graded");
  return parts.join(" · ") + ".";
}

function renderShell() {
  const m = state.meta;
  view.countdown = h("div", { class: "stat-value countdown", "aria-live": "off" }, countdownText(m));
  view.stats = h("div", { class: "stat-row" });
  view.rows = h("div", { class: "board-rows", role: "list", "aria-label": "Leaderboard" });
  view.feed = h("ol", { class: "feed-list", "aria-label": "Recent activity", tabindex: "0" });
  view.foot = h("div", { class: "board-foot" });
  view.sub = h("span", null, subtitle(m.session));
  view.pill = h("span", null, statusPill(m.session.status));
  const projector = h("a", { class: "btn btn-secondary btn-sm", href: `/s/${encodeURIComponent(m.session.code)}/projector` }, icon("external"), "Projector view");
  const feed = h("details", { class: "feed", open: wide.matches },
    h("summary", null, h("span", { class: "feed-title" }, "Recent activity"), h("span", { class: "feed-sub" }, "Newest first")),
    view.feed);
  replace(root,
    h("div", { class: "board-head" },
      h("div", { class: "board-title-row" },
        h("div", null,
          h("p", { class: "eyebrow" }, `Leaderboard · ${m.session.code}`),
          h("h1", null, m.session.title || m.session.code),
          h("p", { class: "board-sub" }, view.pill, view.sub)),
        projector),
      view.stats),
    h("div", { class: "board-layout" },
      view.card = h("section", { class: "card board-card", "aria-labelledby": "standings-title" },
        h("h2", { class: "sr-only", id: "standings-title" }, "Standings"),
        h("div", { class: "board-table-head", "aria-hidden": "true" },
          h("div", { class: "head-main" }, h("span", { class: "num" }, "#"), h("span", null, "Participant"), h("span", null, "Status"), h("span", { class: "num" }, "Score"), h("span", { class: "num" }, "Cost"), h("span")),
          h("span", { class: "row-report" })),
        view.rows,
        view.foot),
      h("aside", { "aria-label": "Recent activity" }, feed)));
  state.rendered = true;
}

function renderStats() {
  const m = state.meta;
  replace(view.pill, statusPill(m.session.status));
  view.sub.textContent = subtitle(m.session);
  const rows = Array.from(state.rows.values());
  const totals = rows.filter((r) => (r.tasks || []).some((t) => t.score !== undefined && t.score !== null)).map((r) => r.total || 0);
  const top = totals.length ? Math.max(...totals) : null;
  const ms = remaining(m);
  view.countdown.classList.toggle("countdown-urgent", ms !== null && ms > 0 && ms < 5 * 60 * 1000);
  replace(view.stats,
    statTile("Time left", view.countdown, h("div", { class: "stat-note" }, m.session.time_box_min ? `${m.session.time_box_min} min per participant` : "Session clock")),
    statTile("Participants", h("div", { class: "stat-value num" }, String(m.counts.joined), h("small", null, "joined")),
      h("div", { class: "stat-note" }, `${m.counts.started} started · ${m.counts.finished} finished`)),
    statTile("Median cost", h("div", { class: "stat-value num" }, m.median_cost_usd ? money(m.median_cost_usd) : "—"),
      h("div", { class: "stat-note" }, "Per participant, at API list price")),
    statTile("Top score", h("div", { class: "stat-value num" }, top === null ? "—" : fmtScore(top), top === null ? null : h("small", null, "/ 100")),
      totals.length ? h("div", { class: "stat-chart" }, histogram(totals, { width: 160, height: 22 })) : h("div", { class: "stat-note" }, "Distribution appears after grading")));
}

function rowLabel(row, spend) {
  return `Rank ${row.rank || "unranked"}, ${row.display_name}${isViewerRow(row) ? " (you)" : ""}, total ${fmtScore(row.total)}${spendLabel(spend)}`;
}

function summaryCells(row, spend) {
  const rank = row.rank || 0;
  const scored = Number(row.total) > 0 || (row.tasks || []).some((t) => t.score !== undefined && t.score !== null);
  const signal = rowSignal(row);
  const costText = spend.unpriced ? "Not priced" : spend.cost ? money(spend.cost) : "—";
  return [
    h("span", { class: `rank num rank-${rank}` }, rank ? String(rank) : "–"),
    h("span", { class: "who" }, h("span", { class: "who-name" }, row.display_name), isViewerRow(row) ? h("span", { class: "you-tag" }, "You") : null),
    h("span", { class: `status st-${signal.key}` }, signal.label),
    h("span", { class: ["total", "num", scored ? "" : "total-none"] }, scored ? fmtScore(row.total || 0) : "—"),
    h("span", { class: "cost" },
      h("span", { class: spend.unpriced || !spend.cost ? "muted" : null, title: spend.unpriced ? "Some agents report no usage" : null }, costText),
      spend.live ? h("span", { class: "cost-live", title: "Streaming from agentmark watch" }, "live") : null),
    h("span", { class: "row-chevron", "aria-hidden": "true" }, icon("chevron")),
  ];
}

function detailContent(row, spend) {
  const tasks = row.tasks || [];
  const badges = (row.badges || []).filter((b) => b !== "provisional");
  const provisional = (row.badges || []).includes("provisional");
  const agents = spend.agents ? `● ${spend.agents}` : "—";
  return [
    h("div", null,
      h("h3", { class: "detail-label" }, "Tasks"),
      tasks.length
        ? h("ul", { class: "task-tiles" }, tasks.map((task) => {
          const st = taskState(task);
          return h("li", { class: "task-tile" },
            h("span", { class: "task-tile-id", title: task.task_id }, task.task_id),
            h("span", { class: `status st-${st.tone}` }, st.label),
            h("span", { class: "task-tile-score" }, st.score));
        }))
        : h("p", { class: "muted" }, "No tasks started yet.")),
    h("div", { class: "detail-side" },
      badges.length || provisional ? h("div", null, h("h3", { class: "detail-label" }, "Notes"), h("ul", { class: "notes" }, badges.map(noteItem), provisional ? noteItem("provisional") : null)) : null,
      h("div", null,
        h("h3", { class: "detail-label" }, "Agents and cost"),
        h("dl", { class: "facts" },
          h("dt", null, "Active agents"), h("dd", { class: ["agents", spend.agents ? "agents-on" : ""] }, agents),
          h("dt", null, "Cost so far"), h("dd", null, spend.unpriced ? "Not priced: some agents report no usage" : spend.cost ? money(spend.cost) : "—"))),
      row.report_id ? h("div", null, h("a", { class: "btn btn-secondary btn-sm", href: `/r/${encodeURIComponent(row.report_id)}`, "data-focus": "open-report" }, "Open report", icon("arrow"))) : null),
  ];
}

function createRow(row) {
  const detailId = `row-detail-${row.id}`;
  const main = h("button", { class: "row-main", type: "button", "aria-expanded": "false", "aria-controls": detailId });
  const report = h("span", { class: "row-report" });
  const detail = h("div", { class: "row-detail", id: detailId, hidden: true });
  const el = h("div", { class: "board-row", role: "listitem", "data-key": row.id }, main, report, detail);
  main.addEventListener("click", () => {
    const key = el.getAttribute("data-key");
    if (state.open.has(key)) state.open.delete(key);
    else state.open.add(key);
    applyOpen(el, state.open.has(key));
  });
  el._parts = { main, detail, report };
  return el;
}

function applyOpen(el, open) {
  el.classList.toggle("is-open", open);
  el._parts.main.setAttribute("aria-expanded", open ? "true" : "false");
  el._parts.detail.hidden = !open;
}

function updateRow(el, row) {
  const spend = liveSpend(row);
  el.setAttribute("aria-label", rowLabel(row, spend));
  el.classList.toggle("is-you", isViewerRow(row));
  replace(el._parts.main, summaryCells(row, spend));
  replace(el._parts.report, row.report_id ? h("a", { href: `/r/${encodeURIComponent(row.report_id)}`, "aria-label": `Report for ${row.display_name}`, "data-focus": "report" }, "Report") : null);
  replace(el._parts.detail, detailContent(row, spend));
  applyOpen(el, state.open.has(row.id));
}

function restoreFocus(focused, focusRow, focusSlot) {
  if (!focused || focused === document.activeElement) return;
  if (view.rows.contains(focused)) {
    focused.focus({ preventScroll: true });
    return;
  }
  if (!focusRow || !focusSlot || !view.rows.contains(focusRow)) return;
  const target = focusRow.querySelector(`[data-focus="${focusSlot}"]`);
  if (target) target.focus({ preventScroll: true });
}

function renderRows() {
  const rows = sortRows(Array.from(state.rows.values()));
  if (!rows.length) {
    view.els.clear();
    replace(view.rows, emptyState({
      title: "No one has joined yet",
      text: "Share this link. People open it, add their name and copy one command into their terminal.",
      action: joinBlock(),
    }));
    renderFoot();
    return;
  }
  if (view.rows.querySelector(".state")) replace(view.rows);
  view.card.classList.toggle("has-reports", rows.some((r) => r.report_id));
  const focused = document.activeElement;
  const focusRow = focused && view.rows.contains(focused) ? focused.closest(".board-row") : null;
  const focusSlot = focused && focused.getAttribute ? focused.getAttribute("data-focus") : null;
  flip(view.rows, "data-key", () => {
    const keep = new Set(rows.map((r) => r.id));
    for (const [key, el] of view.els) {
      if (!keep.has(key)) {
        el.remove();
        view.els.delete(key);
        state.open.delete(key);
      }
    }
    rows.forEach((row, i) => {
      let el = view.els.get(row.id);
      if (!el) {
        el = createRow(row);
        view.els.set(row.id, el);
      }
      updateRow(el, row);
      el.classList.remove("flash");
      if (state.changed.has(row.id)) {
        void el.offsetWidth;
        el.classList.add("flash");
      }
      if (view.rows.children[i] !== el) view.rows.insertBefore(el, view.rows.children[i] || null);
    });
  });
  restoreFocus(focused, focusRow, focusSlot);
  state.changed.clear();
  renderFoot();
}

function joinBlock() {
  const url = joinURL(publicBase(meta("public-url")), state.meta.session.code);
  const button = h("button", { class: "btn btn-secondary btn-sm", type: "button" }, "Copy");
  bindCopy(button, () => url, "Join link copied");
  return h("div", { class: "codeline join-cmd" }, h("a", { class: "join-url", href: url }, withoutScheme(url)), button);
}

function renderFoot() {
  const closed = ["closed", "archived"].includes(state.meta.session.status);
  replace(view.foot,
    h("span", null, closed ? "The session is closed. Scores are final, and every row links to its report." : "Select a row for task scores and notes. Reports open when the session closes; “In review” scores are partial."),
    h("span", null, plural(state.rows.size, "participant")));
}

function renderFeed() {
  if (!state.feed.length) {
    replace(view.feed, h("li", { class: "state state-inline" }, h("p", { class: "state-text" }, "Joins, submissions, grades and flags will appear here.")));
    return;
  }
  const now = Date.now();
  replace(view.feed, state.feed.map((event) =>
    h("li", { class: ["feed-item", event.fresh ? "enter" : ""], "data-key": event.id },
      feedDot(event.kind),
      h("span", { class: "feed-text" }, feedSentence(event),
        h("time", { class: "feed-time", datetime: new Date(eventTime(event)).toISOString() }, relTime(eventTime(event), now))))));
  state.feed.forEach((event) => delete event.fresh);
}

async function load() {
  const metaInfo = await loadBoardMeta(code);
  if (metaInfo.private) {
    state.meta = null;
    renderPrivate(metaInfo);
    return;
  }
  state.meta = metaInfo;
  const data = await loadBoard(pb, metaInfo.session.id);
  state.rows = new Map(data.rows.map((r) => [r.id, r]));
  state.feed = data.feed;
  if (!state.rendered) renderShell();
  renderStats();
  renderRows();
  renderFeed();
}

function onRow(event) {
  if (event.action === "delete") state.rows.delete(event.record.id);
  else {
    state.rows.set(event.record.id, event.record);
    state.changed.add(event.record.id);
  }
  renderRows();
  renderStats();
}

let metaTimer = null;
function refreshMetaSoon() {
  clearTimeout(metaTimer);
  metaTimer = setTimeout(async () => {
    try {
      const fresh = await loadBoardMeta(code);
      if (!fresh.private) {
        state.meta = fresh;
        renderStats();
      }
    } catch (e) {}
  }, 800);
}

function onFeed(event) {
  if (event.action !== "create") return;
  event.record.fresh = true;
  state.feed = [event.record, ...state.feed.filter((e) => e.id !== event.record.id)].slice(0, 40);
  renderFeed();
  refreshMetaSoon();
}

function showError(error) {
  if (state.rendered) return;
  if (error && error.status === 404) {
    replace(root, emptyState({ title: "No session with that code", text: "Check the code on the organizer's screen and try again." }));
    return;
  }
  replace(root, errorState({ title: "Reconnecting…", text: "The server is not reachable right now. This page retries every few seconds." }));
}

const live = new LiveView({
  pb,
  load,
  onError: showError,
  subscribe: async () => {
    if (!state.meta) return;
    await subscribeBoard(pb, state.meta.session.id, { onRow, onFeed });
  },
});

live.start();

setInterval(() => {
  if (!state.meta || !view.countdown) return;
  view.countdown.textContent = countdownText(state.meta);
  const ms = remaining(state.meta);
  view.countdown.classList.toggle("countdown-urgent", ms !== null && ms > 0 && ms < 5 * 60 * 1000);
}, 1000);

setInterval(() => {
  if (state.meta) renderFeed();
}, 30000);

setInterval(refreshMetaSoon, 30000);
