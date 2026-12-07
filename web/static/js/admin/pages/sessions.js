import { h } from "../../lib/dom.js";
import { statusPill, emptyState } from "../../lib/ui.js";
import { dateTime, plural } from "../../lib/format.js";
import { initAdmin, get, post, listOf, table, dialog, field, input, button } from "../admin.js";

const page = initAdmin();

function newSession() {
  const title = input({ name: "title", required: true, maxlength: 120, placeholder: "Brno AI Engineering Workshop" });
  const code = input({ name: "code", required: true, maxlength: 16, placeholder: "BRNO-7K2Q", mono: true, autocapitalize: "characters", spellcheck: "false" });
  dialog({
    title: "New session",
    confirmLabel: "Create session",
    body: h("div", { class: "form" },
      field("Title", title),
      field("Join code", code, "Participants type this to join. Letters, digits and dashes.")),
    validate: () => title.value.trim() && /^[A-Za-z0-9-]{4,16}$/.test(code.value.trim()),
    submit: () => post("/sessions", { title: title.value.trim(), code: code.value.trim().toUpperCase() }),
  }).then((created) => {
    if (created && created.id) location.assign(`/admin/s/${created.id}`);
  });
}

page.setActions(button("New session", { kind: "primary", icon: "plus", onClick: newSession }));

function counts(s) {
  const c = s.counts || {};
  if (c.participants === undefined) return "—";
  return `${c.participants} · ${c.started || 0} · ${c.finished || 0}`;
}

async function load() {
  try {
    const sessions = listOf(await get("/sessions"), "sessions");
    page.render(table({
      caption: "Sessions",
      rows: sessions,
      empty: emptyState({ title: "No sessions yet", text: "Create a session, add a roster and open it when the room is ready.", action: button("New session", { kind: "primary", icon: "plus", onClick: newSession }) }),
      columns: [
        { label: "Session", render: (s) => h("div", { class: "cell-main" }, h("a", { class: "row-link", href: `/admin/s/${s.id}` }, s.title || s.code), h("span", { class: "mono muted" }, s.code)) },
        { label: "Status", render: (s) => statusPill(s.status) },
        { label: "Tasks", num: true, render: (s) => h("span", { class: "nowrap" }, `${s.n_tasks} · ${s.time_box_min} min`) },
        { label: "Joined · started · done", num: true, render: counts },
        { label: "Opens", render: (s) => h("span", { class: "nowrap" }, s.opens_at ? dateTime(s.opens_at) : "—") },
        { label: "Board", render: (s) => (s.public_board ? h("a", { href: `/s/${s.code}` }, "Public") : h("span", { class: "muted" }, "Private")) },
        { label: "", render: (s) => h("div", { class: "row-actions" },
          h("a", { class: "btn btn-ghost btn-sm", href: `/admin/s/${s.id}/monitor` }, "Monitor"),
          h("a", { class: "btn btn-ghost btn-sm", href: `/admin/s/${s.id}/roster` }, "Roster")) },
      ],
    }), h("p", { class: "table-foot muted" }, plural(sessions.length, "session", "sessions")));
  } catch (err) {
    page.fail(err, load);
  }
}

load();
