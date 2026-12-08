import { h, icon } from "../../lib/dom.js";
import { statusPill } from "../../lib/ui.js";
import {
  initAdmin, get, post, patch, listOf, loadSession, sessionNav, sessionCrumb, card, field, input, select, toggle, button, busy,
  notify, errorMessage, toLocalInput, fromLocalInput, dialog,
} from "../admin.js";

const page = initAdmin();
const LOCKED = ["n_tasks", "seed", "tier_mix", "task_pool", "tag_filter", "track_choice", "tracks"];

function statusActions(session, reload) {
  const act = (verb, label, kind, confirmText) => button(label, {
    kind,
    onClick: async (ev) => {
      const target = ev.currentTarget;
      if (confirmText && !(await dialog({ title: `${label}?`, body: h("p", { class: "muted" }, confirmText), confirmLabel: label, danger: verb === "close" }))) return;
      await busy(target, async () => {
        try {
          await post(`/sessions/${session.id}/${verb}`);
          notify(`Session ${verb === "stop" ? "paused" : verb === "open" ? "opened" : "closed"}`);
          reload();
        } catch (err) {
          notify(errorMessage(err), "bad");
        }
      });
    },
  });
  const list = [];
  if (session.status === "draft" || session.status === "stopped") list.push(act("open", "Open session", "primary"));
  if (session.status === "open") list.push(act("stop", "Pause joins", "secondary", "New joins and starts are blocked. Running clocks keep going."));
  if (session.code) list.push(h("a", { class: "btn btn-ghost", href: `/s/${session.code}`, target: "_blank", rel: "noopener" }, "Board", icon("external")));
  if (session.code) list.push(h("a", { class: "btn btn-ghost", href: `/s/${session.code}/projector`, target: "_blank", rel: "noopener" }, "Projector", icon("external")));
  return list;
}

function closeCard(session, reload) {
  if (session.status !== "open" && session.status !== "stopped") return null;
  const close = button("Close session", {
    kind: "danger",
    onClick: async (ev) => {
      const target = ev.currentTarget;
      if (!(await dialog({ title: "Close session?", body: h("p", { class: "muted" }, "Closing ends every run, finalizes scores and publishes report links on the board."), confirmLabel: "Close session", danger: true }))) return;
      await busy(target, async () => {
        try {
          await post(`/sessions/${session.id}/close`);
          notify("Session closed");
          reload();
        } catch (err) {
          notify(errorMessage(err), "bad");
        }
      });
    },
  });
  return h("section", { class: "card danger-zone" },
    h("div", { class: "card-head" }, h("h2", { class: "card-title" }, "Close session")),
    h("p", { class: "card-sub" }, "Ends every run, finalizes scores and publishes report links on the board. This cannot be undone."),
    h("div", { class: "form-actions" }, close));
}

function lockedSection(title, summary, ...children) {
  return card(title,
    h("details", { class: "disclosure" },
      h("summary", null, h("span", { class: "disclosure-title" }, "Locked"), h("span", { class: "disclosure-hint" }, summary)),
      h("div", { class: "disclosure-body" }, ...children)));
}

function tierMix(session, locked) {
  const mix = session.tier_mix || {};
  const inputs = ["easy", "medium", "hard"].map((tier) => input({ type: "number", min: 0, max: 5, name: `tier_${tier}`, value: mix[tier] ?? 0, disabled: locked, inputmode: "numeric" }));
  return {
    node: h("fieldset", { class: "field fieldset" }, h("legend", { class: "field-label" }, "Tier mix"),
      h("div", { class: "grid-3" }, ["easy", "medium", "hard"].map((tier, i) => field(tier[0].toUpperCase() + tier.slice(1), inputs[i])))),
    value: () => Object.fromEntries(["easy", "medium", "hard"].map((tier, i) => [tier, Number(inputs[i].value) || 0])),
  };
}

function poolEntries(session, tasks) {
  const listed = new Set(tasks.map((t) => t.id));
  const unlisted = (session.task_pool || []).filter((id) => !listed.has(id))
    .map((id) => ({ id, title: "Not in the active task list", task_id: id, tier: "inactive" }));
  return [...tasks, ...unlisted];
}

function taskPool(session, tasks, locked, available) {
  const chosen = new Set(session.task_pool || []);
  const entries = poolEntries(session, tasks);
  const boxes = entries.map((t) => {
    const box = h("input", { type: "checkbox", value: t.id, disabled: locked || !available, id: `pool-${t.id}` });
    box.checked = chosen.has(t.id);
    return h("label", { class: "check", for: `pool-${t.id}` }, box, h("span", null, h("span", { class: "check-title" }, t.title || t.task_id), h("span", { class: "check-sub mono" }, `${t.task_id} · ${t.tier}`)));
  });
  const note = available ? "No active tasks. Sync the task registry first." : "The task list is unavailable, so the pool is left unchanged.";
  return {
    node: h("fieldset", { class: "field fieldset" }, h("legend", { class: "field-label" }, "Task pool"),
      available ? null : h("p", { class: "muted" }, note),
      entries.length ? h("div", { class: "check-grid" }, boxes) : available ? h("p", { class: "muted" }, note) : null),
    value: () => boxes.map((b) => b.querySelector("input")).filter((b) => b.checked).map((b) => b.value),
  };
}

function interruptsEditor(session, tasks) {
  const list = h("div", { class: "stack-2" });
  const known = [...new Set([...tasks.map((t) => t.task_id), ...(session.interrupts || []).map((i) => i.task_id)])];
  const options = [["", "Choose a task"], ...known.map((id) => [id, id])];
  const addRow = (item = {}) => {
    const task = select(options, item.task_id || "", { "aria-label": "Interrupted task" });
    const after = input({ type: "number", min: 1, max: 240, value: item.after_min ?? 20, "aria-label": "Minutes after start", inputmode: "numeric" });
    const remove = button("Remove", { kind: "ghost", size: "sm", icon: "x", onClick: () => row.remove() });
    const row = h("div", { class: "interrupt-row" }, task, h("div", { class: "input-suffix" }, after, h("span", null, "min")), remove);
    list.appendChild(row);
  };
  (session.interrupts || []).forEach(addRow);
  return {
    node: h("div", { class: "field" }, h("span", { class: "field-label" }, "Scheduled interrupts"), list,
      h("div", null, button("Add interrupt", { kind: "ghost", size: "sm", icon: "plus", onClick: () => addRow() }))),
    value: () => [...list.children].map((row) => {
      const [task, after] = row.querySelectorAll("select, input");
      return { task_id: task.value, after_min: Number(after.value) };
    }).filter((i) => i.task_id),
  };
}

function interruptNow(session, tasks) {
  const task = select([["", "Choose a task"], ...tasks.map((t) => [t.task_id, t.title || t.task_id])], "", { "aria-label": "Task to interrupt" });
  const send = button("Send to everyone", {
    onClick: async (ev) => {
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
    },
  });
  return card("Interrupt now", h("p", { class: "card-sub" }, "Sends the task's interrupt immediately to every running participant."), h("div", { class: "toolbar" }, task, send));
}

function taskSummary(session) {
  const mix = session.tier_mix || {};
  const tiers = ["easy", "medium", "hard"].filter((t) => mix[t]).map((t) => `${mix[t]} ${t}`).join(", ");
  const pool = Array.isArray(session.task_pool) ? session.task_pool.length : 0;
  return [`seed ${session.seed || "—"}`, tiers, pool ? `${pool} in pool` : null].filter(Boolean).join(" · ");
}

async function render() {
  const session = await loadSession(page.id);
  const catalog = await get("/tasks").then((res) => ({ ok: true, tasks: listOf(res, "tasks").filter((t) => t.active !== false) }), () => ({ ok: false, tasks: [] }));
  const tasks = catalog.tasks;
  page.setTitle(session.title || session.code);
  page.setCrumb(...sessionCrumb(session));
  page.setActions(statusPill(session.status), ...statusActions(session, () => render().catch((err) => page.fail(err, render))));
  const locked = Number(session.runs) > 0;
  const f = {
    title: input({ value: session.title, maxlength: 120, required: true }),
    code: input({ value: session.code, maxlength: 16, mono: true, class: "input input-mono input-code", required: true }),
    n_tasks: input({ type: "number", min: 1, max: 5, value: session.n_tasks, disabled: locked, inputmode: "numeric" }),
    time_box_min: input({ type: "number", min: 5, max: 480, value: session.time_box_min, inputmode: "numeric" }),
    seed: input({ value: session.seed, mono: true, disabled: locked }),
    opens_at: input({ type: "datetime-local", value: toLocalInput(session.opens_at) }),
    closes_at: input({ type: "datetime-local", value: toLocalInput(session.closes_at) }),
    judge_model: input({ value: session.judge_model, mono: true, placeholder: "Server default" }),
    retention_days: input({ type: "number", min: 1, max: 365, value: session.retention_days, inputmode: "numeric" }),
  };
  const publicBoard = toggle("Public leaderboard", session.public_board, null, { visibleLabel: true });
  const trackChoice = toggle("Participants choose a track", session.track_choice, null, { visibleLabel: true });
  trackChoice.querySelector("input").disabled = locked;
  const mix = tierMix(session, locked);
  const pool = taskPool(session, tasks, locked, catalog.ok);
  const interrupts = interruptsEditor(session, tasks);
  const save = button("Save changes", { kind: "primary", type: "submit" });
  const form = h("form", { class: "form", novalidate: true },
    locked ? h("div", { class: "banner banner-info" }, icon("lock"), h("span", null, "Runs have started, so task count, seed, tier mix, task pool and tracks are locked.")) : null,
    card("Basics",
      h("div", { class: "form-grid" },
        field("Title", f.title), field("Join code", f.code),
        field("Opens", f.opens_at), field("Closes", f.closes_at),
        field("Tasks per participant", f.n_tasks), field("Time box", f.time_box_min, "Minutes per participant from their start."),
      ),
      h("div", { class: "switch-row" }, publicBoard, trackChoice)),
    locked
      ? lockedSection("Task selection", taskSummary(session), h("div", { class: "form-grid" }, field("Seed", f.seed, "Same seed, same assignments."), h("div")), mix.node, pool.node)
      : card("Task selection", h("div", { class: "form-grid" }, field("Seed", f.seed, "Same seed, same assignments."), h("div")), mix.node, pool.node),
    card("Grading and data", h("div", { class: "form-grid" }, field("Judge model", f.judge_model, "Leave empty to use the server setting."), field("Retention (days)", f.retention_days, "Transcripts and diffs are purged this long after close.")), interrupts.node),
    h("div", { class: "form-actions sticky-actions" }, save));
  form.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const body = {
      title: f.title.value.trim(), code: f.code.value.trim().toUpperCase(), time_box_min: Number(f.time_box_min.value),
      opens_at: fromLocalInput(f.opens_at.value), closes_at: fromLocalInput(f.closes_at.value), judge_model: f.judge_model.value.trim(),
      retention_days: Number(f.retention_days.value), public_board: publicBoard.querySelector("input").checked,
      interrupts: interrupts.value(),
    };
    if (!locked) Object.assign(body, { n_tasks: Number(f.n_tasks.value), seed: f.seed.value.trim(), tier_mix: mix.value(), track_choice: trackChoice.querySelector("input").checked });
    if (!locked && catalog.ok) body.task_pool = pool.value();
    await busy(save, async () => {
      try {
        await patch(`/sessions/${session.id}`, body);
        notify("Session saved");
      } catch (err) {
        notify(err.code === "locked_after_start" ? `Locked after start: ${LOCKED.join(", ")}` : errorMessage(err), "bad");
      }
    });
  });
  const reload = () => render().catch((err) => page.fail(err, render));
  page.render(sessionNav(session.id, "edit"), h("div", { class: "stack-4" }, form, interruptNow(session, tasks), closeCard(session, reload)));
}

render().catch((err) => page.fail(err, () => render().catch((e) => page.fail(e))));
