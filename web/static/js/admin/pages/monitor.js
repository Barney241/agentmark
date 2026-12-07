import { h, icon } from "../../lib/dom.js";
import { emptyState, statusPill } from "../../lib/ui.js";
import { money, score, relTime, humanize } from "../../lib/format.js";
import { initAdmin, get, post, listOf, loadSession, sessionNav, sessionCrumb, table, select, button, busy, notify, errorMessage, poller } from "../admin.js";

const page = initAdmin();
const indicator = h("span", { class: "updated", "aria-live": "off" }, "Loading…");
const body = h("div", { class: "stack-4" });
let session = null;

const TASK_TONE = { graded: "chip-graded", grading: "chip-judging", submitted: "chip-judging", started: "chip-working", assigned: "", expired: "chip-expired" };

function deviceCount(p) {
  return (p.devices || []).filter((d) => !d.revoked).length;
}

function taskCell(t) {
  const flags = (t.flags || []).filter((f) => f.status !== "dismissed");
  return h("div", { class: ["mchip", TASK_TONE[t.status] || ""], title: `${t.task_id}: ${humanize(t.status)}` },
    h("span", { class: "mchip-task mono" }, t.task_id),
    h("span", { class: "mchip-line" },
      h("span", { class: "mchip-status" }, t.score !== undefined && t.score !== null ? score(t.score) : humanize(t.status)),
      t.cost_usd ? h("span", { class: "muted" }, money(t.cost_usd)) : null,
      t.active_agents ? h("span", { class: "agents-dot", title: `${t.active_agents} active agent${t.active_agents === 1 ? "" : "s"}` }, `${t.active_agents}●`) : null,
      flags.length ? h("span", { class: "flag-dot", title: flags.map((f) => `${f.kind} ${f.status}`).join(", ") }, icon("alert")) : null));
}

function runPill(status) {
  const tone = { running: "pill-good pill-live", finished: "pill-accent", expired: "pill-warn" }[status] || "";
  return h("span", { class: `pill pill-dot ${tone}` }, humanize(status || "not_started"));
}

function summary(people) {
  const running = people.filter((p) => p.run_status === "running").length;
  const tasks = people.flatMap((p) => p.tasks || []);
  const submitted = tasks.filter((t) => ["submitted", "grading", "graded"].includes(t.status)).length;
  const cost = tasks.reduce((sum, t) => sum + (t.cost_usd || 0), 0);
  const agents = tasks.reduce((sum, t) => sum + (t.active_agents || 0), 0);
  const flagged = tasks.filter((t) => (t.flags || []).some((f) => f.status !== "dismissed")).length;
  const stat = (label, value) => h("div", { class: "stat" }, h("div", { class: "stat-label" }, label), h("div", { class: "stat-value" }, value));
  return h("div", { class: "stat-row stat-row-compact" },
    stat("Running", String(running)), stat("Submissions", String(submitted)), stat("Active agents", String(agents)), stat("Spend so far", money(cost)), stat("Open flags", String(flagged)));
}

async function load() {
  const data = await get(`/sessions/${session.id}/monitor`);
  const people = listOf(data, "participants");
  const now = Date.now();
  body.replaceChildren(summary(people), table({
    caption: "Live monitor",
    rows: people,
    empty: emptyState({ title: "Nobody has joined yet", text: "Participants appear here as soon as they join with the session code." }),
    columns: [
      { label: "Participant", render: (p) => h("div", { class: "cell-main" }, p.display_name || "—", h("span", { class: "muted" }, `${p.claimed ? "joined" : "invited"} · ${deviceCount(p)} device${deviceCount(p) === 1 ? "" : "s"}`)) },
      { label: "Run", render: (p) => runPill(p.run_status) },
      { label: "Tasks", render: (p) => ((p.tasks || []).length ? h("div", { class: "mchips" }, p.tasks.map(taskCell)) : h("span", { class: "muted" }, "not started")) },
      { label: "Last activity", render: (p) => (p.last_event_at ? relTime(new Date(p.last_event_at), now) : "—") },
    ],
  }));
}

function interruptControl() {
  const ids = [...new Set((session.interrupts || []).map((i) => i.task_id))];
  const task = select([["", "Interrupt task…"], ...ids.map((id) => [id, id])], "", { "aria-label": "Task to interrupt", class: "select select-sm" });
  const send = button("Send interrupt", { size: "sm", onClick: async (ev) => {
    if (!task.value) return notify("Choose a task first", "bad");
    await busy(ev.currentTarget, async () => {
      try {
        const res = await post(`/sessions/${session.id}/interrupt`, { task_id: task.value });
        const delivered = (res && res.delivered || []).length;
        notify(`Interrupt delivered to ${delivered} running participant${delivered === 1 ? "" : "s"}`);
      } catch (err) {
        notify(errorMessage(err), "bad");
      }
    });
  } });
  return ids.length ? [task, send] : [];
}

async function start() {
  try {
    session = await loadSession(page.id);
  } catch (err) {
    return page.fail(err, start);
  }
  page.setTitle("Live monitor");
  page.setCrumb(...sessionCrumb(session));
  page.setActions(statusPill(session.status), ...interruptControl());
  page.render(sessionNav(session.id, "monitor"), h("div", { class: "toolbar" }, h("p", { class: "muted" }, "Refreshes every 5 seconds while this tab is visible."), h("div", { class: "toolbar-end" }, indicator)), body);
  let first = true;
  poller(async () => {
    try {
      await load();
      page.banner("");
    } catch (err) {
      if (first) page.fail(err, start);
      else page.banner(`Live data paused: ${errorMessage(err)} Retrying.`, "bad");
      throw err;
    } finally {
      first = false;
    }
  }, { interval: 5000, indicator }).start();
}

start();
