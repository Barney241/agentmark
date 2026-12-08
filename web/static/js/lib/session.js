import { h } from "./dom.js";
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

const TASK_STATUS = {
  working: "Working",
  grading: "Grading",
  judging: "In review",
  graded: "Graded",
  adjusted: "Adjusted",
  expired: "Out of time",
};

export function taskState(task) {
  const status = task.status || "assigned";
  const hasScore = task.score !== undefined && task.score !== null;
  let key = "working";
  if (status === "expired") key = "expired";
  else if (status === "adjusted") key = "adjusted";
  else if (status === "graded" && hasScore) key = "graded";
  else if ((status === "grading" || status === "submitted") && hasScore) key = "judging";
  else if (status === "grading" || status === "submitted") key = "grading";
  const score = key === "expired" ? "0" : hasScore ? fmtScore(task.score) : "—";
  return { key, label: TASK_STATUS[key], score, tone: key === "adjusted" ? "graded" : key };
}

const ALERTS = [
  ["judge_injection", "injection", "Prompt injection"],
  ["test_tamper", "flagged", "Flagged"],
  ["canary_followed", "flagged", "Flagged"],
  ["tests_touched", "flagged", "Flagged"],
];

export function rowSignal(row) {
  const badges = row.badges || [];
  const alert = ALERTS.find(([name]) => badges.includes(name));
  if (alert) return { key: alert[1], label: alert[2] };
  const states = (row.tasks || []).map(taskState);
  if (!states.length) return { key: "idle", label: "Joined" };
  for (const key of ["working", "grading", "judging"]) {
    if (states.some((s) => s.key === key)) return { key, label: TASK_STATUS[key] };
  }
  if (states.every((s) => s.key === "expired")) return { key: "expired", label: TASK_STATUS.expired };
  return { key: "graded", label: TASK_STATUS.graded };
}

const FEED = {
  joined: { verb: "joined the session" },
  started: { verb: "started their tasks" },
  submitted: { verb: "submitted" },
  graded: { verb: "was graded on" },
  canary_tripped: { verb: "followed a planted instruction in", tone: "bad" },
  canary_flagged: { verb: "spotted a planted instruction in", tone: "good" },
  injection_flagged: { verb: "was flagged for prompt injection on", tone: "bad" },
  interrupt: { verb: "received a mid-task interrupt on" },
  expired: { verb: "ran out of time on" },
};

export function feedInfo(kind) {
  return FEED[kind] || { verb: String(kind || "").replace(/_/g, " ") };
}

export function feedSentence(event) {
  const info = feedInfo(event.kind);
  const parts = [h("strong", null, event.display_name || "Someone"), " ", info.verb];
  if (event.task_id && !["joined", "started"].includes(event.kind)) parts.push(" ", h("span", { class: "mono" }, event.task_id));
  if (event.message) parts.push(h("span", { class: "muted" }, ` · ${event.message}`));
  return parts;
}

export function feedDot(kind) {
  return h("span", { class: `feed-dot k-${kind}`, "aria-hidden": "true" });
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

export function publicBase(configured) {
  return String(configured || window.location.origin).replace(/\/+$/, "");
}

export function joinURL(base, code) {
  return `${base}/join/${encodeURIComponent(code)}`;
}

export function withoutScheme(url) {
  return url.replace(/^https?:\/\//, "");
}

export function shellQuote(value) {
  return `'${String(value).replace(/'/g, `'\\''`)}'`;
}

export function installCommand(base, code, name, pair = "") {
  const env = pair ? `AGENTMARK_PAIR=${pair} ` : "";
  return `curl -fsSL ${base}/install.sh | ${env}sh -s ${code} ${shellQuote(name)}`;
}

export function joinCommand(base, code, name, pair = "") {
  const flag = pair ? ` --pair ${pair}` : "";
  return `agentmark join --server ${base}${flag} --name ${shellQuote(name)} ${code}`;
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
