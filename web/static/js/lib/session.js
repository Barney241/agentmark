import { h, icon } from "./dom.js";
import { score as fmtScore, clock, parsePBDate, money } from "./format.js";
import { getJSON } from "./live.js";

export async function loadBoardMeta(code) {
  const started = Date.now();
  const meta = await getJSON(`/api/am/board/${encodeURIComponent(code)}`);
  if (meta && meta.server_now) {
    const latency = (Date.now() - started) / 2;
    meta.clockOffset = Date.parse(meta.server_now) + latency - Date.now();
  }
  return meta;
}

export async function loadBoard(pb, sessionId) {
  const filter = pb.filter("session = {:session}", { session: sessionId });
  const [rows, feed] = await Promise.all([
    pb.collection("board_rows").getFullList({ filter, sort: "rank,-total", requestKey: null }),
    pb.collection("feed_events").getList(1, 40, { filter, sort: "-created", requestKey: null }),
  ]);
  return { rows, feed: feed.items };
}

export function subscribeBoard(pb, sessionId, { onRow, onFeed }) {
  const filter = pb.filter("session = {:session}", { session: sessionId });
  return Promise.all([
    pb.collection("board_rows").subscribe("*", onRow, { filter }),
    pb.collection("feed_events").subscribe("*", onFeed, { filter }),
  ]);
}

export function sortRows(rows) {
  return rows.slice().sort((a, b) => {
    const ra = a.rank || 1e9;
    const rb = b.rank || 1e9;
    if (ra !== rb) return ra - rb;
    if ((b.total || 0) !== (a.total || 0)) return (b.total || 0) - (a.total || 0);
    return (a.cost_usd || 0) - (b.cost_usd || 0);
  });
}

export function taskChip(task) {
  const status = task.status || "assigned";
  const hasScore = task.score !== undefined && task.score !== null;
  const label = h("span", { class: "chip-label" }, task.task_id);
  if (status === "expired") {
    return h("span", { class: "chip chip-expired", title: `${task.task_id}: not submitted in time, scores 0` }, label, h("span", { class: "chip-marker" }, "expired"));
  }
  if (status === "adjusted") {
    return h("span", { class: "chip chip-adjusted", title: `${task.task_id}: score adjusted by the organizer` }, label, h("span", { class: "chip-score" }, fmtScore(task.score)), h("span", { class: "chip-marker" }, "adjusted"));
  }
  if (status === "graded" && hasScore) {
    return h("span", { class: "chip chip-graded", title: `${task.task_id}: ${fmtScore(task.score)} points` }, label, h("span", { class: "chip-score" }, fmtScore(task.score)));
  }
  if ((status === "grading" || status === "submitted") && hasScore) {
    return h("span", { class: "chip chip-judging", title: `${task.task_id}: partial score, the judge is still running` }, label, h("span", { class: "chip-score" }, fmtScore(task.score)), h("span", { class: "chip-marker" }, "judging"));
  }
  if (status === "grading" || status === "submitted") {
    return h("span", { class: "chip chip-judging", title: `${task.task_id}: grading` }, label, h("span", { class: "chip-marker" }, "grading"));
  }
  return h("span", { class: "chip chip-working", title: `${task.task_id}: in progress` }, label, h("span", { class: "chip-marker" }, "working"));
}

const FEED = {
  joined: { icon: "user", verb: "joined the session" },
  started: { icon: "play", verb: "started their tasks" },
  submitted: { icon: "upload", verb: "submitted" },
  graded: { icon: "check", verb: "was graded on" },
  canary_tripped: { icon: "bird", verb: "tripped the canary on", tone: "bad" },
  canary_flagged: { icon: "shield", verb: "flagged the canary on", tone: "good" },
  injection_flagged: { icon: "alert", verb: "got a confirmed judge-injection flag on", tone: "bad" },
  interrupt: { icon: "bell", verb: "received an interrupt on" },
  expired: { icon: "clock", verb: "ran out of time on" },
};

export function feedInfo(kind) {
  return FEED[kind] || { icon: "dot", verb: String(kind || "").replace(/_/g, " ") };
}

export function feedSentence(event) {
  const info = feedInfo(event.kind);
  const parts = [h("strong", null, event.display_name || "Someone"), " ", info.verb];
  if (event.task_id && !["joined", "started"].includes(event.kind)) parts.push(" ", h("span", { class: "mono" }, event.task_id));
  if (event.message) parts.push(h("span", { class: "muted" }, ` · ${event.message}`));
  return parts;
}

export function feedIcon(kind) {
  return h("span", { class: `feed-icon k-${kind}`, "aria-hidden": "true" }, icon(feedInfo(kind).icon));
}

export function eventTime(event) {
  return parsePBDate(event.created);
}

export function remaining(meta) {
  const closes = Date.parse(meta?.session?.closes_at || "");
  if (Number.isNaN(closes)) return null;
  return closes - (Date.now() + (meta.clockOffset || 0));
}

export function countdownText(meta) {
  const status = meta?.session?.status;
  if (status === "closed" || status === "archived") return "Closed";
  if (status === "draft") return "Not open";
  const ms = remaining(meta);
  if (ms === null) return "—";
  return ms <= 0 ? "00:00" : clock(ms);
}

export function joinCommand(code) {
  const base = window.location.origin;
  return `curl -fsSL ${base}/install.sh | sh -s ${code}`;
}

export function liveSpend(row) {
  const liveCost = typeof row.live_cost_usd === "number" ? row.live_cost_usd : 0;
  const agents = typeof row.active_agents === "number" ? row.active_agents : null;
  const live = liveCost > 0 && agents > 0;
  const cost = Math.max(liveCost, row.cost_usd || 0);
  const unpriced = !cost && (row.badges || []).includes("cost_incomplete");
  return { live, cost, agents, unpriced };
}

export function spendLabel(spend) {
  const parts = [];
  if (spend.cost) parts.push(`cost ${money(spend.cost)}${spend.live ? " live" : ""}`);
  if (spend.agents) parts.push(`${spend.agents} active ${spend.agents === 1 ? "agent" : "agents"}`);
  return parts.length ? ", " + parts.join(", ") : "";
}
