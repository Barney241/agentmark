import { h } from "../../lib/dom.js";
import { emptyState } from "../../lib/ui.js";
import { dateTime } from "../../lib/format.js";
import { initAdmin, get, listOf, table, input, button, busy, errorMessage, notify } from "../admin.js";

const page = initAdmin();
const filters = { target: "", action: "" };
let rows = [];
let exhausted = false;
const results = h("div");
const more = button("Load older", { onClick: (ev) => busy(ev.currentTarget, () => fetchPage(true)) });

function compact(value) {
  if (value === null || value === undefined) return "";
  if (typeof value !== "object") return String(value);
  return Object.entries(value).map(([k, v]) => `${k}: ${typeof v === "object" ? JSON.stringify(v) : v}`).join(", ");
}

function change(row) {
  const before = compact(row.before);
  const after = compact(row.after);
  if (!before && !after) return h("span", { class: "muted" }, "—");
  return h("div", { class: "change mono small" }, before ? h("span", { class: "change-before" }, before) : null, before && after ? " → " : null, after ? h("span", { class: "change-after" }, after) : null);
}

function paint() {
  results.replaceChildren(table({
    caption: "Audit log",
    rows,
    empty: emptyState({ title: filters.target || filters.action ? "No entries match" : "No audit entries yet", text: "Every admin action and sign-in is recorded here." }),
    columns: [
      { label: "When", render: (r) => h("span", { class: "nowrap" }, dateTime(r.created)) },
      { label: "Actor", render: (r) => r.actor || "system" },
      { label: "Action", render: (r) => h("span", { class: "mono" }, r.action) },
      { label: "Target", render: (r) => h("span", { class: "mono small break" }, r.target || "—") },
      { label: "Change", render: change },
      { label: "Reason", render: (r) => r.reason || h("span", { class: "muted" }, "—") },
    ],
  }));
  more.hidden = exhausted || !rows.length;
}

async function fetchPage(older) {
  const params = new URLSearchParams(Object.entries(filters).filter(([, v]) => v));
  if (older && rows.length) params.set("before", rows[rows.length - 1].created);
  try {
    const page100 = listOf(await get(`/audit${params.toString() ? `?${params}` : ""}`), "rows", "entries", "audit");
    rows = older ? rows.concat(page100) : page100;
    exhausted = page100.length < 100;
    paint();
  } catch (err) {
    if (older) notify(errorMessage(err), "bad");
    else page.fail(err, () => start());
  }
}

function start() {
  const target = input({ type: "search", placeholder: "Filter by target", "aria-label": "Filter by target", value: filters.target });
  const action = input({ type: "search", placeholder: "Filter by action", "aria-label": "Filter by action", value: filters.action });
  let timer;
  const onInput = () => {
    clearTimeout(timer);
    timer = setTimeout(() => {
      filters.target = target.value.trim();
      filters.action = action.value.trim();
      fetchPage(false);
    }, 300);
  };
  target.addEventListener("input", onInput);
  action.addEventListener("input", onInput);
  page.render(h("div", { class: "toolbar" }, target, action), results, h("div", { class: "form-actions center table-foot" }, more));
  fetchPage(false);
}

start();
