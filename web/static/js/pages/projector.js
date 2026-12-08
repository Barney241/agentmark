import { h, $, meta, replace, s } from "../lib/dom.js";
import { score as fmtScore, money } from "../lib/format.js";
import { client, LiveView } from "../lib/live.js";
import { initTheme, flip, reducedMotion } from "../lib/ui.js";
import { loadBoardMeta, loadBoard, subscribeBoard, sortRows, rowSignal, feedSentence, feedInfo, countdownText, remaining, joinCommand, liveSpend, spendLabel } from "../lib/session.js";

initTheme({ shortcut: true });

const code = meta("code");
const root = $("[data-root]");
const pb = client();
const state = { meta: null, rows: new Map(), feed: [], rendered: false, changed: new Set() };
const view = {};

function markSvg() {
  return s("svg", { class: "mark", viewBox: "0 0 24 24", "aria-hidden": "true" },
    s("rect", { x: 1.5, y: 1.5, width: 21, height: 21, rx: 6, class: "mark-bg" }),
    s("path", { d: "M6.5 15.5l3.2-7 3.1 5.2 1.6-2.6 3.1 4.4", class: "mark-line" }));
}

const TOP = 10;
const ALERT_KEYS = new Set(["injection", "flagged"]);

function renderShell() {
  const m = state.meta;
  view.countdown = h("div", { class: "countdown" }, countdownText(m));
  view.board = h("div", { class: "proj-board", role: "list", "aria-label": `Top ${TOP}` });
  view.more = h("p", { class: "proj-more" });
  view.ticker = h("div", { class: "ticker", "aria-label": "Latest events" });
  replace(root,
    h("header", { class: "proj-head" },
      h("div", null,
        h("div", { class: "proj-brand" }, markSvg(), "agentmark leaderboard"),
        h("h1", { class: "proj-title" }, m.session.title || m.session.code),
        h("p", { class: "proj-join" }, "Join with code", h("code", null, m.session.code), h("span", null, `at ${window.location.host}`))),
      h("div", { class: "proj-clock" }, h("div", { class: "proj-clock-label" }, "Time left"), view.countdown)),
    view.board,
    view.more,
    view.ticker);
  state.rendered = true;
}

function renderPrivate(info) {
  replace(root, h("div", { class: "proj-empty" }, h("div", null, h("h2", null, "This leaderboard is private"), h("p", null, info.title || ""))));
}

function renderBoard() {
  const all = sortRows(Array.from(state.rows.values()));
  const rows = all.slice(0, TOP);
  const hidden = all.length - rows.length;
  view.more.textContent = hidden > 0 ? `and ${hidden} more on the full leaderboard` : "";
  view.more.hidden = hidden <= 0;
  if (!rows.length) {
    replace(view.board, h("div", { class: "proj-empty" },
      h("div", null, h("h2", null, "Waiting for participants"), h("p", null, "Run this in your terminal to join:"), h("p", null, h("code", null, joinCommand(state.meta.session.code))))));
    return;
  }
  flip(view.board, "data-key", () => {
    replace(view.board, rows.map((row, i) => {
      const spend = liveSpend(row);
      const signal = rowSignal(row);
      const alert = ALERT_KEYS.has(signal.key);
      return h("div", { class: ["proj-row", i < 3 ? "top" : "", state.changed.has(row.id) ? "flash" : ""], role: "listitem", "data-key": row.id, "aria-label": `Rank ${row.rank || i + 1}, ${row.display_name}, total ${fmtScore(row.total || 0)}${spendLabel(spend)}${alert ? `, ${signal.label}` : ""}` },
        h("span", { class: `rank num rank-${row.rank || 0}` }, String(row.rank || i + 1)),
        h("span", { class: "proj-name" }, h("span", null, row.display_name), alert ? h("span", { class: `proj-flag st-${signal.key}` }, signal.label) : null),
        spendCell(spend),
        h("span", { class: "proj-total" }, fmtScore(row.total || 0)));
    }));
  });
  state.changed.clear();
}

function renderTicker() {
  const items = state.feed.slice(0, 12).map((event) => {
    const tone = feedInfo(event.kind).tone || "";
    return h("span", { class: "ticker-item" }, h("span", { class: `dot ${tone}`, "aria-hidden": "true" }), feedSentence(event));
  });
  if (!items.length) items.push(h("span", { class: "ticker-item" }, "Joins, submissions and grades will appear here."));
  const track = h("div", { class: "ticker-track" }, items);
  if (!reducedMotion()) track.style.animationDuration = Math.max(30, items.length * 7) + "s";
  replace(view.ticker, track);
}

async function load() {
  const metaInfo = await loadBoardMeta(code);
  if (metaInfo.private) {
    renderPrivate(metaInfo);
    return;
  }
  state.meta = metaInfo;
  const data = await loadBoard(pb, metaInfo.session.id);
  state.rows = new Map(data.rows.map((r) => [r.id, r]));
  state.feed = data.feed;
  if (!state.rendered) renderShell();
  renderBoard();
  renderTicker();
}

const live = new LiveView({
  pb,
  load,
  subscribe: async () => {
    if (!state.meta) return;
    await subscribeBoard(pb, state.meta.session.id, {
      onRow: (event) => {
        if (event.action === "delete") state.rows.delete(event.record.id);
        else {
          state.rows.set(event.record.id, event.record);
          state.changed.add(event.record.id);
        }
        renderBoard();
      },
      onFeed: (event) => {
        if (event.action !== "create") return;
        state.feed = [event.record, ...state.feed].slice(0, 40);
        renderTicker();
      },
    });
  },
});

live.start();

setInterval(() => {
  if (!state.meta || !view.countdown) return;
  view.countdown.textContent = countdownText(state.meta);
  const ms = remaining(state.meta);
  view.countdown.classList.toggle("countdown-urgent", ms !== null && ms > 0 && ms < 5 * 60 * 1000);
}, 1000);

function spendCell(spend) {
  return h("span", { class: "proj-spend" },
    h("span", { class: ["proj-cost", spend.cost ? "" : "muted"] }, spend.unpriced ? "Not priced" : spend.cost ? money(spend.cost) : "—",
      spend.live ? h("span", { class: "cost-live" }, "live") : null),
    spend.agents ? h("span", { class: "proj-agents" }, `● ${spend.agents} ${spend.agents === 1 ? "agent" : "agents"}`) : null);
}
