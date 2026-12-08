import { h, icon } from "../../lib/dom.js";
import { statusPill } from "../../lib/ui.js";
import { dateTime, parsePBDate } from "../../lib/format.js";
import { initAdmin, get, patch, del, listOf, card, table, field, input, select, textarea, button, busy, notify, errorMessage, dialog } from "../admin.js";

const page = initAdmin();

function purgeDate(s) {
  const closes = parsePBDate(s.closes_at);
  if (Number.isNaN(closes) || (s.status !== "closed" && s.status !== "archived")) return null;
  return new Date(closes + (s.retention_days || 30) * 86400000);
}

function retentionCell(s, reload) {
  const days = input({ type: "number", min: 1, max: 365, value: s.retention_days || 30, class: "input input-sm input-num", "aria-label": `Retention days for ${s.code}`, inputmode: "numeric" });
  const save = button("Save", { size: "sm", kind: "ghost", onClick: async (ev) => busy(ev.currentTarget, async () => {
    try {
      await patch(`/sessions/${s.id}`, { retention_days: Number(days.value) });
      notify(`${s.code} keeps data for ${days.value} days after close`);
      reload();
    } catch (err) {
      notify(errorMessage(err), "bad");
    }
  }) });
  return h("div", { class: "inline-edit" }, days, save);
}

function defaultsCard(settings, reload) {
  const days = input({ type: "number", min: 1, max: 365, value: settings.default_retention_days || 30, inputmode: "numeric" });
  const save = button("Save default", { kind: "primary", type: "submit" });
  const form = h("form", { class: "form", novalidate: true }, h("div", { class: "form-grid" }, field("Default retention (days)", days, "New sessions start with this value.")), h("div", { class: "form-actions" }, save));
  form.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    await busy(save, async () => {
      try {
        await patch("/settings", { default_retention_days: Number(days.value) });
        notify("Default retention saved");
        reload();
      } catch (err) {
        notify(errorMessage(err), "bad");
      }
    });
  });
  return card("Retention", h("p", { class: "card-sub" }, "After a session closes and its retention passes, diffs, transcripts, raw judge output and live data are purged. Scores and board rows stay."), form);
}

function deleteCard(sessions) {
  const sessionSel = select([["", "Choose a session"], ...sessions.map((s) => [s.id, `${s.code} · ${s.title || ""}`])], "", {});
  const personSel = select([["", "Choose a session first"]], "", { disabled: true });
  let people = [];
  sessionSel.addEventListener("change", async () => {
    personSel.disabled = true;
    personSel.replaceChildren(h("option", { value: "" }, "Loading…"));
    if (!sessionSel.value) return personSel.replaceChildren(h("option", { value: "" }, "Choose a session first"));
    try {
      people = listOf(await get(`/sessions/${sessionSel.value}/roster`), "participants", "roster").filter((p) => !p.deleted);
      personSel.replaceChildren(h("option", { value: "" }, people.length ? "Choose a participant" : "Nobody on this roster"), ...people.map((p) => h("option", { value: p.id }, [p.display_name, p.email].filter(Boolean).join(" · "))));
      personSel.disabled = !people.length;
    } catch (err) {
      notify(errorMessage(err), "bad");
    }
  });
  const go = button("Delete participant…", { kind: "danger", onClick: () => {
    const person = people.find((p) => p.id === personSel.value);
    if (!person) return notify("Choose a participant first", "bad");
    const name = person.display_name || person.email;
    const confirm = input({ autocomplete: "off", spellcheck: "false" });
    const reason = textarea({ rows: 2, placeholder: "Request from the participant, by email" });
    dialog({
      title: `Delete ${name}?`,
      confirmLabel: "Delete everything",
      danger: true,
      body: h("div", { class: "form" },
        h("p", null, "This removes their devices, submissions, results, findings, report and board row within an hour. It cannot be undone."),
        field(`Type ${name} to confirm`, confirm),
        field("Reason", reason, "Kept in the audit log.")),
      validate: () => confirm.value === name && reason.value.trim().length > 0,
      submit: () => del(`/participants/${person.id}`, { confirm: confirm.value, reason: reason.value.trim() }),
    }).then((res) => {
      if (res) {
        notify(`Deletion queued for ${name}`);
        sessionSel.dispatchEvent(new Event("change"));
      }
    });
  } });
  return h("section", { class: "card danger-zone" },
    h("div", { class: "card-head" }, h("h2", { class: "card-title" }, "Delete a participant")),
    h("p", { class: "card-sub" }, "For data requests. Participants can also run agentmark delete themselves."),
    h("div", { class: "form-grid" }, field("Session", sessionSel), field("Participant", personSel)),
    h("div", { class: "form-actions" }, go));
}

async function load() {
  try {
    const [sessions, settings] = await Promise.all([get("/sessions").then((d) => listOf(d, "sessions")), get("/settings").catch(() => ({}))]);
    page.render(h("div", { class: "stack-4" },
      defaultsCard(settings, load),
      card("Sessions", table({
        caption: "Session retention",
        rows: sessions,
        columns: [
          { label: "Session", render: (s) => h("div", { class: "cell-main" }, s.title || s.code, h("span", { class: "mono muted small" }, s.code)) },
          { label: "Status", render: (s) => statusPill(s.status) },
          { label: "Closed", render: (s) => (s.status === "closed" && s.closes_at ? dateTime(s.closes_at) : "—") },
          { label: "Retention", render: (s) => retentionCell(s, load) },
          { label: "Purge on", render: (s) => {
            const date = purgeDate(s);
            return date ? h("span", { class: date < new Date() ? "bad-text" : null }, dateTime(date)) : h("span", { class: "muted" }, "after close");
          } },
        ],
      })),
      deleteCard(sessions)));
  } catch (err) {
    page.fail(err, load);
  }
}

load();
