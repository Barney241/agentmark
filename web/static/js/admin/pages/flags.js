import { h, icon } from "../../lib/dom.js";
import { emptyState } from "../../lib/ui.js";
import { dateTime, humanize } from "../../lib/format.js";
import { initAdmin, get, post, listOf, table, select, textarea, field, button, dialog, notify, card } from "../admin.js";

const page = initAdmin();
const filters = { kind: "", status: "" };
const results = h("div", { class: "stack-4" });

const KIND_TEXT = {
  canary: "Planted instruction followed or flagged",
  injection: "Text aimed at the grader",
  tamper: "Tests edited, shadowed or faked",
};

function statusPill(status) {
  const tone = { suspected: "pill-warn", confirmed: "pill-bad", dismissed: "" }[status] || "";
  return h("span", { class: `pill pill-dot ${tone}` }, status);
}

function dismissDialog(flag) {
  const reason = textarea({ rows: 3, placeholder: "Why is this not a real problem?" });
  return dialog({
    title: `Dismiss ${flag.kind} flag for ${flag.display_name || "participant"}?`,
    confirmLabel: "Dismiss flag",
    body: h("div", { class: "form" }, h("p", { class: "muted" }, flag.status === "confirmed" ? "The penalty is removed and the task is re-scored." : "The flag is closed with no penalty."), field("Reason", reason, "At least 10 characters, kept in the audit log.")),
    validate: () => reason.value.trim().length >= 10,
    submit: () => post(`/flags/${flag.id}/dismiss`, { reason: reason.value.trim() }),
  });
}

function evidence(flag) {
  const items = (flag.evidence || []).map((e) => (typeof e === "string" ? e : JSON.stringify(e)));
  return h("div", { class: "evidence" },
    items.length ? h("ul", { class: "plain-list" }, items.map((e) => h("li", { class: "mono small" }, e))) : h("span", { class: "muted" }, "No evidence attached"),
    (flag.refs || []).length ? h("p", { class: "muted small" }, `Refs: ${flag.refs.join(", ")}`) : null,
    flag.reason ? h("p", { class: "small" }, flag.reason, flag.actor ? h("span", { class: "muted" }, ` · ${flag.actor}`) : null) : null);
}

async function load() {
  const params = new URLSearchParams(Object.entries(filters).filter(([, v]) => v));
  const data = await get(`/flags${params.toString() ? `?${params}` : ""}`);
  const flags = listOf(data, "flags");
  const hits = listOf(data && data.canary_hits);
  results.replaceChildren(
    table({
      caption: "Flags",
      rows: flags,
      empty: emptyState({ title: filters.kind || filters.status ? "No flags match" : "No flags", text: "Canary, injection and tamper checks raise flags here for review." }),
      columns: [
        { label: "Participant", render: (f) => h("div", { class: "cell-main" }, f.display_name || "—", h("a", { class: "mono small", href: `/admin/sub/${f.assignment_task_id}` }, f.task_id || f.assignment_task_id)) },
        { label: "Kind", render: (f) => h("div", { class: "cell-main" }, humanize(f.kind), h("span", { class: "muted small" }, KIND_TEXT[f.kind] || "")) },
        { label: "Status", render: (f) => statusPill(f.status) },
        { label: "Evidence", render: evidence },
        { label: "", render: (f) => (f.status === "dismissed" ? null : button("Dismiss", { kind: "ghost", size: "sm", onClick: async () => {
          if (await dismissDialog(f)) {
            notify("Flag dismissed");
            refresh();
          }
        } })) },
      ],
    }),
    card("Canary hits", hits.length
      ? table({ caption: "Canary hits", rows: hits, columns: [
        { label: "When", render: (c) => dateTime(c.at || c.created) },
        { label: "Participant", render: (c) => c.display_name || c.assignment_task_id || "—" },
        { label: "Request", render: (c) => h("span", { class: "mono small" }, `${c.method || "GET"} ${c.path || ""}`) },
        { label: "Client", render: (c) => h("span", { class: "muted small" }, c.ua || "—") },
      ] })
      : h("p", { class: "muted" }, "No requests to canary URLs.")));
}

async function refresh() {
  try {
    await load();
  } catch (err) {
    page.fail(err, start);
  }
}

function start() {
  const kind = select([["", "All kinds"], ["canary", "Canary"], ["injection", "Injection"], ["tamper", "Tamper"]], filters.kind, { "aria-label": "Filter by kind" });
  const status = select([["", "Any status"], ["suspected", "Suspected"], ["confirmed", "Confirmed"], ["dismissed", "Dismissed"]], filters.status, { "aria-label": "Filter by status" });
  kind.addEventListener("change", () => { filters.kind = kind.value; refresh(); });
  status.addEventListener("change", () => { filters.status = status.value; refresh(); });
  page.render(h("div", { class: "toolbar" }, kind, status, h("span", { class: "toolbar-end muted small" }, icon("info"), "Dismissing a confirmed flag re-scores the task.")), results);
  refresh();
}

start();
