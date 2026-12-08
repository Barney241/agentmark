import { h, icon } from "../../lib/dom.js";
import { emptyState } from "../../lib/ui.js";
import { relTime, parsePBDate } from "../../lib/format.js";
import { initAdmin, get, post, listOf, loadSession, sessionNav, sessionCrumb, card, table, textarea, field, button, busy, notify, errorMessage, dialog } from "../admin.js";

const page = initAdmin();
let session = null;


function devices(p, reload) {
  const list = p.devices || [];
  if (!list.length) return h("span", { class: "muted" }, "none");
  return h("div", null, list.map((d) => d.revoked
    ? h("span", { class: "device revoked", title: "Revoked" }, d.name || "device")
    : h("span", { class: "device", title: d.last_seen ? `Last seen ${relTime(parsePBDate(d.last_seen))}` : null }, d.name || "device",
      h("button", { type: "button", class: "icon-btn icon-btn-xs", "aria-label": `Revoke ${d.name || "device"} for ${p.display_name}`, onclick: async () => {
        const ok = await dialog({ title: "Revoke this device?", body: h("p", { class: "muted" }, `${p.display_name} will need to link ${d.name || "it"} again before it can submit.`), confirmLabel: "Revoke", danger: true, submit: () => post(`/devices/${d.id}/revoke`) });
        if (ok) {
          notify("Device revoked");
          reload();
        }
      } }, icon("x")))));
}

function actions(p, reload) {
  const reset = button("Reset run", { kind: "ghost", size: "sm", onClick: async () => {
    const ok = await dialog({ title: `Reset ${p.display_name}'s run?`, body: h("p", { class: "muted" }, "Their current run is set aside and they can start again with fresh tasks."), confirmLabel: "Reset run", danger: true, submit: () => post(`/participants/${p.id}/reset`) });
    if (ok) {
      notify("Run reset");
      reload();
    }
  } });
  const approve = p.claimed ? button("Allow new device", { kind: "ghost", size: "sm", onClick: async (ev) => busy(ev.currentTarget, async () => {
    try {
      await post(`/participants/${p.id}/approve-device`);
      notify("Device approved");
      reload();
    } catch (err) {
      notify(errorMessage(err), "bad");
    }
  }) }) : null;
  return h("div", { class: "row-actions" }, p.deleted ? null : approve, p.claimed && !p.deleted ? reset : null);
}

function participantName(p) {
  if (!p.deleted) return h("span", null, p.display_name || "—");
  if (!p.display_name) return h("span", { class: "muted" }, "Deleted participant");
  return h("span", { class: "strike" }, p.display_name);
}

function importCard(reload) {
  const area = textarea({ rows: 6, name: "paste", spellcheck: "false", class: "textarea mono", placeholder: "email,display_name\nada@example.com,Ada L.\n,Bob K." });
  const result = h("div", { "aria-live": "polite" });
  const go = button("Import", { kind: "primary", onClick: async (ev) => {
    if (!area.value.trim()) return notify("Paste at least one row", "bad");
    await busy(ev.currentTarget, async () => {
      try {
        const res = await post(`/sessions/${session.id}/roster`, { paste: area.value });
        const rejected = (res && res.rejected) || [];
        result.replaceChildren(h("div", { class: ["banner", rejected.length ? "banner-warn" : "banner-info"] }, icon(rejected.length ? "alert" : "check"),
          h("div", null, h("p", null, `${res.added || 0} added, ${res.updated || 0} updated, ${rejected.length} rejected.`),
            rejected.length ? h("ul", { class: "plain-list" }, rejected.map((r) => h("li", null, `Line ${r.line}: ${r.reason}`))) : null)));
        if (!rejected.length) area.value = "";
        reload();
      } catch (err) {
        notify(errorMessage(err), "bad");
      }
    });
  } });
  return card("Add participants", h("p", { class: "card-sub" }, "Paste CSV with email and display_name columns. Leave the email empty to pre-load a name; people then join with that name. Existing emails and names are updated."), field("Roster CSV", area), h("div", { class: "form-actions" }, go), result);
}

async function load() {
  const data = await get(`/sessions/${session.id}/roster`);
  const people = listOf(data, "participants", "roster");
  const claimed = people.filter((p) => p.claimed_at).length;
  return h("div", { class: "stack-4" },
    h("div", { class: "stat-row stat-row-compact" },
      h("div", { class: "stat" }, h("div", { class: "stat-label" }, "On roster"), h("div", { class: "stat-value" }, String(people.length))),
      h("div", { class: "stat" }, h("div", { class: "stat-label" }, "Joined"), h("div", { class: "stat-value" }, String(claimed))),
      h("div", { class: "stat" }, h("div", { class: "stat-label" }, "Waiting"), h("div", { class: "stat-value" }, String(people.length - claimed)))),
    table({
      caption: "Roster",
      rows: people,
      empty: emptyState({ title: "Nobody on the roster yet", text: "People who join with a name appear here. Paste a CSV below to pre-load names or emails." }),
      columns: [
        { label: "Participant", render: (p) => h("div", { class: "cell-main" }, participantName(p), p.email ? h("span", { class: "muted" }, p.email) : null) },
        { label: "Joined", render: (p) => (p.claimed_at ? relTime(parsePBDate(p.claimed_at)) : h("span", { class: "muted" }, "not yet")) },
        { label: "Devices", render: (p) => devices(p, refresh) },
        { label: "Last seen", render: (p) => (p.last_seen ? relTime(parsePBDate(p.last_seen)) : h("span", { class: "muted" }, "—")) },
        { label: "", render: (p) => actions(p, refresh) },
      ],
    }),
    importCard(refresh));
}

async function refresh() {
  try {
    page.render(sessionNav(session.id, "roster"), await load());
  } catch (err) {
    page.fail(err, refresh);
  }
}

async function start() {
  try {
    session = await loadSession(page.id);
    page.setTitle("Roster");
    page.setCrumb(...sessionCrumb(session));
    await refresh();
  } catch (err) {
    page.fail(err, start);
  }
}

start();
