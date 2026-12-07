import { h } from "../../lib/dom.js";
import { emptyState, badge } from "../../lib/ui.js";
import { score, dateTime, humanize } from "../../lib/format.js";
import { initAdmin, get, listOf, loadSession, sessionNav, sessionCrumb, table, select } from "../admin.js";

const page = initAdmin();
const STAGES = ["rules", "tests", "metrics", "judge", "score"];

function stageDots(stage) {
  const s = stage || {};
  return h("span", { class: "stage-dots", "aria-label": STAGES.map((k) => `${k} ${s[k] || "pending"}`).join(", ") },
    STAGES.map((k) => h("span", { class: `sdot sdot-${s[k] || "pending"}`, title: `${k}: ${s[k] || "pending"}` })));
}

function statusPill(row) {
  const tone = { graded: "pill-accent", grading: "pill-info", submitted: "pill-info" }[row.status] || "";
  return h("span", { class: `pill pill-dot ${tone}` }, humanize(row.status));
}

let session = null;
let rows = [];
const filters = { task: "", status: "" };
const results = h("div");

function paint() {
  const shown = rows.filter((r) => (!filters.task || r.task_id === filters.task) && (!filters.status || r.status === filters.status));
  results.replaceChildren(table({
    caption: "Submissions",
    rows: shown,
    empty: emptyState({ title: rows.length ? "No submissions match" : "No submissions yet", text: rows.length ? "Clear a filter to see more." : "Submissions show up here as participants finish tasks." }),
    columns: [
      { label: "Participant", render: (r) => h("a", { class: "row-link", href: `/admin/sub/${r.assignment_task_id}` }, r.display_name || "—") },
      { label: "Task", render: (r) => h("span", { class: "mono nowrap" }, r.task_id) },
      { label: "Status", render: statusPill },
      { label: "Stages", render: (r) => stageDots(r.stage) },
      { label: "Score", num: true, render: (r) => h("span", { class: "score-cell" }, r.status === "graded" || r.total ? score(r.total) : "—", r.provisional ? h("span", { class: "prov", title: "Provisional" }, "*") : null) },
      { label: "Signals", render: (r) => h("div", { class: "badges" }, (r.badges || []).map(badge), (r.flags || []).filter((f) => f.status !== "dismissed").map((f) => h("span", { class: "badge badge-bad" }, `${f.kind} ${f.status}`))) },
      { label: "Received", render: (r) => h("span", { class: "nowrap num" }, r.received_at ? dateTime(r.received_at) : "—") },
    ],
  }));
}

async function start() {
  try {
    session = await loadSession(page.id);
    page.setTitle("Submissions");
    page.setCrumb(...sessionCrumb(session));
    rows = listOf(await get(`/submissions?session=${encodeURIComponent(session.id)}`), "submissions");
  } catch (err) {
    return page.fail(err, start);
  }
  const tasks = [...new Set(rows.map((r) => r.task_id))].sort();
  const taskSel = select([["", "All tasks"], ...tasks.map((t) => [t, t])], filters.task, { "aria-label": "Filter by task" });
  const statusSel = select([["", "Any status"], ["submitted", "Submitted"], ["grading", "Grading"], ["graded", "Graded"]], filters.status, { "aria-label": "Filter by status" });
  taskSel.addEventListener("change", () => { filters.task = taskSel.value; paint(); });
  statusSel.addEventListener("change", () => { filters.status = statusSel.value; paint(); });
  page.render(sessionNav(session.id, "submissions"), h("div", { class: "toolbar" }, taskSel, statusSel, h("span", { class: "toolbar-end muted" }, `${rows.length} total`)), results);
  paint();
}

start();
