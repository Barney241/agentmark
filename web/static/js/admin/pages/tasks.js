import { h, icon } from "../../lib/dom.js";
import { emptyState } from "../../lib/ui.js";
import { money, pct, minutes } from "../../lib/format.js";
import { initAdmin, get, post, patch, listOf, table, toggle, button, busy, notify, errorMessage } from "../admin.js";

const page = initAdmin();

const CALIBRATION = {
  ok: ["pill-good", "calibrated"],
  stale: ["pill-warn", "stale"],
  mismatch: ["pill-bad", "tier mismatch"],
  missing: ["", "not calibrated"],
};

function calibration(t) {
  const [tone, label] = CALIBRATION[t.calibration_status] || CALIBRATION.missing;
  const m = (t.calibration && t.calibration.medians) || {};
  return h("div", { class: "cell-main" }, h("span", { class: `pill pill-dot ${tone}` }, label),
    m.minutes !== undefined ? h("span", { class: "muted small" }, `${minutes(m.minutes)} · ${money(m.cost_usd)} · ${pct(m.one_shot_pass_rate)} one-shot`) : null);
}

function flagToggle(t, key, label) {
  return toggle(`${label}: ${t.task_id}`, t[key], async (checked, box) => {
    box.disabled = true;
    try {
      await patch(`/tasks/${t.id}`, { [key]: checked });
      notify(`${t.task_id} ${checked ? "is now" : "is no longer"} ${key}`);
    } catch (err) {
      box.checked = !checked;
      notify(errorMessage(err), "bad");
    } finally {
      box.disabled = false;
    }
  });
}

async function sync(ev) {
  await busy(ev.currentTarget, async () => {
    try {
      const res = await post("/tasks/sync");
      const count = (key) => (res[key] || []).length;
      kept = (res.rejected || []).filter((r) => r.kept);
      notify(`Synced: ${count("added")} added, ${count("updated")} updated, ${count("deactivated")} deactivated${kept.length ? `, ${kept.length} kept on the last good version` : ""}`, kept.length ? "bad" : "");
      load();
    } catch (err) {
      notify(errorMessage(err), "bad");
    }
  });
}

let kept = [];

function keptNote() {
  if (!kept.length) return null;
  return h("div", { class: "note", role: "status" }, icon("info"),
    h("ul", { class: "plain-list" }, kept.map((r) => h("li", null, h("span", { class: "mono" }, r.task_id), ` kept on its last good version: ${(r.reasons || []).join("; ")}. Fix the image and sync again.`))));
}

page.setActions(button("Sync from pack", { kind: "primary", icon: "refresh", onClick: sync }));

async function load() {
  try {
    const tasks = listOf(await get("/tasks"), "tasks");
    page.render(keptNote(), table({
      caption: "Task registry",
      rows: tasks,
      empty: emptyState({ title: "No tasks loaded", text: "Clone the task pack next to the server and sync. The example task loads on its own.", action: button("Sync from pack", { kind: "primary", icon: "refresh", onClick: sync }) }),
      columns: [
        { label: "Task", render: (t) => h("div", { class: "cell-main" }, t.title || t.task_id, h("span", { class: "mono muted small" }, t.task_id)) },
        { label: "Tier", render: (t) => h("span", { class: `pill tier-${t.tier}` }, t.tier) },
        { label: "Area", render: (t) => h("div", { class: "cell-main" }, t.area, h("span", { class: "muted small" }, (t.stack || []).join(", "))) },
        { label: "Time box", num: true, render: (t) => minutes(t.minutes) },
        { label: "Calibration", render: calibration },
        { label: "Active", render: (t) => (t.available ? flagToggle(t, "active", "Active") : h("span", { class: "muted small" }, "Unavailable: fix it in the pack and sync")) },
        { label: "Public card", render: (t) => flagToggle(t, "public", "Public") },
      ],
    }), h("p", { class: "table-foot muted small" }, icon("info"), "Inactive tasks are never assigned, and a sync never re-enables a task you turned off. Public tasks get a card on /tasks."));
  } catch (err) {
    page.fail(err, load);
  }
}

load();
