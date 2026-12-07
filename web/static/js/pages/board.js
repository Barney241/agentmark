import { h, $, meta, replace, icon } from "../lib/dom.js";
import { money, score as fmtScore, relTime, plural } from "../lib/format.js";
import { client, LiveView } from "../lib/live.js";
import { initTheme, emptyState, errorState, flip, statusPill, badge, bindCopy } from "../lib/ui.js";
import { histogram } from "../lib/charts.js";
import { loadBoardMeta, loadBoard, subscribeBoard, sortRows, taskChip, feedSentence, feedIcon, eventTime, countdownText, remaining, joinCommand } from "../lib/session.js";

initTheme();

const code = meta("code");
const root = $("[data-root]");
const pb = client();
const state = { meta: null, rows: new Map(), feed: [], rendered: false, changed: new Set() };
const view = { rows: null, feed: null, stats: null, countdown: null, foot: null };

function renderPrivate(info) {
  replace(root, h("div", { class: "private-board card" },
    h("div", { class: "state" },
      h("div", { class: "lock" }, icon("lock")),
      h("h1", { class: "state-title" }, "This leaderboard is private"),
      h("p", { class: "state-text" }, info.title ? `The organizer of “${info.title}” keeps the board private. Participants still get their own report link.` : "The organizer keeps this board private. Participants still get their own report link."),
      h("div", { class: "state-actions" }, h("a", { class: "btn btn-secondary", href: "/" }, "Go to the start page")))));
}

function statCard(label, value, extra) {
  return h("div", { class: "stat" }, h("div", { class: "stat-label" }, label), value, extra || null);
}

function renderShell() {
  const m = state.meta;
  view.countdown = h("div", { class: "stat-value countdown", "aria-live": "off" }, countdownText(m));
  view.stats = h("div", { class: "stat-row" });
  view.rows = h("div", { class: "board-rows", role: "list", "aria-label": "Leaderboard" });
  view.feed = h("ol", { class: "feed-list", "aria-label": "Event feed", tabindex: "0" });
  view.foot = h("div", { class: "board-foot" });
  const projector = h("a", { class: "btn btn-ghost btn-sm", href: `/s/${encodeURIComponent(m.session.code)}/projector` }, icon("external"), "Projector view");
  replace(root,
    h("div", { class: "board-head" },
      h("div", { class: "board-title-row" },
        h("div", null,
          h("p", { class: "eyebrow" }, `Leaderboard · ${m.session.code}`),
          h("h1", null, m.session.title || m.session.code),
          h("div", { class: "board-sub" }, statusPill(m.session.status), h("span", null, `${plural(m.session.n_tasks || 0, "task")} · ${m.session.time_box_min || 0} min time box`))),
        projector),
      view.stats),
    h("div", { class: "board-layout" },
      view.card = h("section", { class: "card board-card no-agents", "aria-label": "Standings" },
        h("div", { class: "board-table-head", "aria-hidden": "true" },
          h("span", null, "#"), h("span", null, "Participant"), h("span", null, "Tasks"), h("span", { class: "num" }, "Total"), h("span", { class: "num" }, "Cost"), h("span", { class: "num" }, "Agents")),
        view.rows,
        view.foot),
      h("aside", { class: "card feed-card", "aria-label": "Event feed" },
        h("div", { class: "feed-head" }, h("h2", { class: "card-title" }, "Feed"), h("span", { class: "card-sub" }, "newest first")),
        view.feed)));
  state.rendered = true;
}

function renderStats() {
  const m = state.meta;
  const rows = Array.from(state.rows.values());
  const totals = rows.filter((r) => (r.tasks || []).some((t) => t.score !== undefined && t.score !== null)).map((r) => r.total || 0);
  const top = totals.length ? Math.max(...totals) : null;
  const ms = remaining(m);
  view.countdown.classList.toggle("countdown-urgent", ms !== null && ms > 0 && ms < 5 * 60 * 1000);
  replace(view.stats,
    statCard("Time remaining", view.countdown),
    statCard("Participants", h("div", { class: "stat-value num" }, String(m.counts.joined), h("small", null, "joined")),
      h("div", { class: "stat-label" }, `${m.counts.started} started · ${m.counts.finished} finished`)),
    statCard("Median cost", h("div", { class: "stat-value num" }, m.median_cost_usd ? money(m.median_cost_usd) : "—"),
      h("div", { class: "stat-label" }, "per participant, list price")),
    statCard("Scores", h("div", { class: "stat-value num" }, top === null ? "—" : fmtScore(top), top === null ? null : h("small", null, "top")),
      totals.length ? h("div", { class: "stat-chart" }, histogram(totals, { width: 160, height: 24 })) : h("div", { class: "stat-label" }, "distribution appears after grading")));
}

function rowElement(row) {
  const nameNode = row.report_id
    ? h("a", { href: `/r/${encodeURIComponent(row.report_id)}` }, row.display_name)
    : row.display_name;
  const badges = (row.badges || []).filter((b) => b !== "provisional");
  const hasLive = typeof row.live_cost_usd === "number" && row.live_cost_usd > 0;
  const activeAgents = typeof row.active_agents === "number" ? row.active_agents : null;
  const rank = row.rank || 0;
  const scored = Number(row.total) > 0 || (row.tasks || []).some((t) => t.score !== undefined && t.score !== null);
  const cost = hasLive ? Math.max(row.live_cost_usd, row.cost_usd || 0) : row.cost_usd || 0;
  const unpriced = !cost && (row.badges || []).includes("cost_incomplete");
  return h("div", { class: "board-row", role: "listitem", "data-key": row.id, "aria-label": `Rank ${rank || "unranked"}, ${row.display_name}, total ${fmtScore(row.total)}` },
    h("span", { class: `rank num rank-${rank}` }, rank ? String(rank) : "–"),
    h("div", { class: "who" },
      h("span", { class: "who-name" }, nameNode),
      badges.length || row.report_id ? h("span", { class: "who-meta" }, badges.map(badge), row.report_id ? h("a", { class: "report-link", href: `/r/${encodeURIComponent(row.report_id)}` }, "Report →") : null) : null),
    h("div", { class: "chips" }, (row.tasks || []).map(taskChip)),
    h("span", { class: ["total", scored ? "" : "total-none"] }, scored ? fmtScore(row.total || 0) : "—"),
    h("span", { class: "cost" },
      h("span", { class: unpriced || !cost ? "muted" : null, title: unpriced ? "Some agents report no usage" : null }, unpriced ? "unpriced" : cost ? money(cost) : "—"),
      hasLive ? h("span", { class: "cost-live", title: "Live cost from agentmark watch" }, "live") : null),
    h("span", { class: ["agents", activeAgents ? "agents-on" : ""] }, activeAgents === null ? "—" : activeAgents ? `● ${activeAgents}` : "0"));
}

function renderRows() {
  const rows = sortRows(Array.from(state.rows.values()));
  if (!rows.length) {
    replace(view.rows, emptyState({
      title: "Waiting for participants",
      text: "Rows appear here as people join. Run this to join:",
      action: joinBlock(),
    }));
    renderFoot();
    return;
  }
  if (view.rows.querySelector(".state")) replace(view.rows);
  view.card.classList.toggle("no-agents", !rows.some((r) => typeof r.active_agents === "number"));
  flip(view.rows, "data-key", () => {
    replace(view.rows, rows.map((row) => {
      const el = rowElement(row);
      if (state.changed.has(row.id)) el.classList.add("flash");
      return el;
    }));
  });
  state.changed.clear();
  renderFoot();
}

function joinBlock() {
  const cmd = joinCommand(state.meta.session.code);
  const button = h("button", { class: "btn btn-secondary btn-sm", type: "button" }, "Copy");
  bindCopy(button, () => cmd, "Join command copied");
  return h("div", { class: "codeline join-cmd" }, h("code", null, cmd), button);
}

function renderFoot() {
  const closed = ["closed", "archived"].includes(state.meta.session.status);
  replace(view.foot,
    h("span", null, closed ? "Session closed: scores are final and every row links to its report." : "Report links appear when the session closes. Scores marked judging are partial."),
    h("span", null, `${state.rows.size} on the board`));
}

function renderFeed() {
  if (!state.feed.length) {
    replace(view.feed, h("li", { class: "state state-inline" }, h("p", { class: "state-text" }, "Joins, submissions, grades and flags show up here.")));
    return;
  }
  const now = Date.now();
  replace(view.feed, state.feed.map((event) =>
    h("li", { class: ["feed-item", event.fresh ? "enter" : ""], "data-key": event.id },
      feedIcon(event.kind),
      h("span", { class: "feed-text" }, feedSentence(event)),
      h("time", { class: "feed-time", datetime: new Date(eventTime(event)).toISOString() }, relTime(eventTime(event), now)))));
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
    replace(root, emptyState({ title: "No session with that code", text: "Check the join code and try again." }));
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
