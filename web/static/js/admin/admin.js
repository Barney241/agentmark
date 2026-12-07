import { h, $, clear, replace, meta, icon } from "../lib/dom.js";
import { initTheme, toast, errorState, emptyState } from "../lib/ui.js";
import { relTime } from "../lib/format.js";

export const API = "/api/am/admin";

export class ApiError extends Error {
  constructor(status, body) {
    super((body && body.message) || `Request failed (${status})`);
    this.status = status;
    this.code = (body && body.error) || "";
    this.body = body;
  }
}

function toLogin() {
  const next = location.pathname + location.search;
  location.assign(`/admin/login?next=${encodeURIComponent(next)}`);
}

export async function api(method, path, body) {
  const init = { method, credentials: "same-origin", headers: { Accept: "application/json" } };
  if (body !== undefined) {
    init.headers["Content-Type"] = "application/json";
    init.body = JSON.stringify(body);
  }
  const res = await fetch(API + path, init);
  const text = await res.text();
  let data = null;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch (e) {
      data = { message: text };
    }
  }
  if (res.status === 401) {
    toLogin();
    throw new ApiError(401, data);
  }
  if (!res.ok) throw new ApiError(res.status, data);
  return data;
}

export const get = (path) => api("GET", path);
export const post = (path, body) => api("POST", path, body === undefined ? {} : body);
export const patch = (path, body) => api("PATCH", path, body);
export const put = (path, body) => api("PUT", path, body);
export const del = (path, body) => api("DELETE", path, body);

export function listOf(data, ...keys) {
  if (Array.isArray(data)) return data;
  if (!data) return [];
  for (const key of [...keys, "items", "rows"]) if (Array.isArray(data[key])) return data[key];
  return [];
}

export function errorMessage(err) {
  if (err && err.status === 501) return "This action is not available on this server yet.";
  if (err && err.status === 404 && err.code === "admin_disabled") return "The admin view is disabled on this server.";
  return (err && err.message) || "Something went wrong.";
}

export function initAdmin() {
  initTheme();
  const root = $("[data-root]");
  const actions = $("[data-actions]");
  const banner = $("[data-banner]");
  const crumb = $("[data-crumb]");
  const title = $("[data-title]");
  const actor = $("[data-actor]");
  get("/me").then((me) => {
    if (actor && me && me.actor) actor.textContent = `Signed in as ${me.actor}`;
  }).catch(() => {});
  const logout = $("[data-logout]");
  if (logout) {
    logout.addEventListener("click", async () => {
      try {
        await post("/logout");
      } catch (e) {}
      location.assign("/admin/login");
    });
  }
  return {
    id: meta("id"),
    root,
    render(...children) {
      replace(root, ...children);
    },
    setTitle(text) {
      title.textContent = text;
      document.title = `${text} · agentmark admin`;
    },
    setCrumb(...children) {
      replace(crumb, ...children);
    },
    setActions(...children) {
      replace(actions, ...children);
    },
    banner(text, tone = "info") {
      if (!text) {
        banner.hidden = true;
        clear(banner);
        return;
      }
      banner.className = `banner banner-${tone}`;
      replace(banner, icon(tone === "bad" ? "alert" : "info"), h("span", null, text));
      banner.hidden = false;
    },
    fail(err, retry) {
      if (err && err.status === 401) return;
      replace(root, errorState({ title: "Could not load this page", text: errorMessage(err), onRetry: retry }));
    },
  };
}

export function sessionNav(id, current) {
  const links = [
    ["edit", "Overview", `/admin/s/${id}`],
    ["roster", "Roster", `/admin/s/${id}/roster`],
    ["monitor", "Live monitor", `/admin/s/${id}/monitor`],
    ["submissions", "Submissions", `/admin/s/${id}/submissions`],
  ];
  return h("nav", { class: "subnav", "aria-label": "Session" },
    links.map(([key, label, href]) => h("a", { href, "aria-current": key === current ? "page" : null }, label)));
}

export function sessionCrumb(session) {
  return [h("a", { href: "/admin" }, "Sessions"), " / ", session ? session.code : "…"];
}

export async function loadSession(id) {
  return get(`/sessions/${encodeURIComponent(id)}`);
}

export function table({ columns, rows, empty, caption, rowAttrs }) {
  if (!rows.length) return empty || emptyState({ title: "Nothing here yet" });
  return h("div", { class: "table-wrap" },
    h("table", { class: "table table-stack" },
      caption ? h("caption", { class: "sr-only" }, caption) : null,
      h("thead", null, h("tr", null, columns.map((c) => h("th", { scope: "col", class: c.num ? "num" : null }, c.label || h("span", { class: "sr-only" }, "Actions"))))),
      h("tbody", null, rows.map((row) => h("tr", rowAttrs ? rowAttrs(row) : null,
        columns.map((c) => h("td", { class: c.num ? "num" : null, "data-label": c.label }, c.render ? c.render(row) : row[c.key])))))));
}

let fieldSeq = 0;

export function field(label, control, hint) {
  const id = control.id || `f${++fieldSeq}`;
  control.id = id;
  const hintId = hint ? `${id}-hint` : null;
  if (hintId) control.setAttribute("aria-describedby", hintId);
  return h("div", { class: "field" },
    h("label", { for: id }, label),
    control,
    hint ? h("p", { class: "field-hint", id: hintId }, hint) : null);
}

export function input(attrs = {}) {
  const el = h("input", { class: ["input", attrs.mono && "input-mono"], ...attrs, mono: null });
  if (attrs.value !== undefined && attrs.value !== null) el.value = attrs.value;
  return el;
}

export function select(options, value, attrs = {}) {
  const el = h("select", { class: "select", ...attrs },
    options.map((o) => {
      const [val, label] = Array.isArray(o) ? o : [o, o];
      return h("option", { value: val }, label);
    }));
  if (value !== undefined && value !== null) el.value = String(value);
  return el;
}

export function textarea(attrs = {}) {
  const el = h("textarea", { class: "textarea", rows: 4, ...attrs });
  if (attrs.value) el.value = attrs.value;
  return el;
}

export function toggle(label, checked, onChange, attrs = {}) {
  const box = h("input", { type: "checkbox", class: "switch-input", role: "switch", "aria-label": label, ...attrs });
  box.checked = Boolean(checked);
  if (onChange) box.addEventListener("change", () => onChange(box.checked, box));
  return h("label", { class: "switch" }, box, h("span", { class: "switch-track", "aria-hidden": "true" }), attrs.visibleLabel ? h("span", null, label) : null);
}

export function button(label, { kind = "secondary", size, icon: iconName, onClick, type = "button", attrs = {} } = {}) {
  return h("button", { type, class: ["btn", `btn-${kind}`, size && `btn-${size}`], onclick: onClick, ...attrs }, iconName ? icon(iconName) : null, label);
}

export async function busy(btn, work) {
  btn.disabled = true;
  btn.setAttribute("aria-busy", "true");
  try {
    return await work();
  } finally {
    btn.disabled = false;
    btn.removeAttribute("aria-busy");
  }
}

export function dialog({ title, body, confirmLabel = "Confirm", danger = false, validate, submit }) {
  return new Promise((resolve) => {
    const error = h("p", { class: "form-error", role: "alert", hidden: true });
    const confirm = h("button", { type: "submit", class: ["btn", danger ? "btn-danger" : "btn-primary"] }, confirmLabel);
    const cancel = h("button", { type: "button", class: "btn btn-secondary" }, "Cancel");
    const form = h("form", { class: "dialog-body", method: "dialog", novalidate: true },
      h("div", { class: "dialog-head" }, h("h2", { class: "dialog-title" }, title)),
      body,
      error,
      h("div", { class: "form-actions" }, cancel, confirm));
    const el = h("dialog", { class: "dialog", "aria-label": title }, form);
    document.body.appendChild(el);
    const close = (value) => {
      el.close();
      el.remove();
      resolve(value);
    };
    const refresh = () => {
      if (validate) confirm.disabled = !validate();
    };
    form.addEventListener("input", refresh);
    cancel.addEventListener("click", () => close(null));
    el.addEventListener("cancel", (ev) => {
      ev.preventDefault();
      close(null);
    });
    form.addEventListener("submit", async (ev) => {
      ev.preventDefault();
      if (validate && !validate()) return;
      if (!submit) return close(true);
      error.hidden = true;
      try {
        const result = await busy(confirm, submit);
        close(result === undefined ? true : result);
      } catch (err) {
        error.textContent = errorMessage(err);
        error.hidden = false;
      }
    });
    refresh();
    el.showModal();
    const first = form.querySelector("input, select, textarea");
    if (first) first.focus();
  });
}

export function poller(fn, { interval = 5000, indicator } = {}) {
  let timer = null;
  let last = 0;
  let failing = false;
  const paint = () => {
    if (!indicator) return;
    indicator.classList.toggle("stale", failing || Date.now() - last > interval * 3);
    indicator.textContent = last ? (failing ? `Retrying · updated ${relTime(new Date(last))}` : `Updated ${relTime(new Date(last))}`) : "Loading…";
  };
  const tick = async () => {
    clearTimeout(timer);
    try {
      await fn();
      last = Date.now();
      failing = false;
    } catch (err) {
      failing = true;
    }
    paint();
    if (!document.hidden) timer = setTimeout(tick, interval);
  };
  document.addEventListener("visibilitychange", () => {
    if (document.hidden) clearTimeout(timer);
    else tick();
  });
  setInterval(paint, 1000);
  return { start: tick, refresh: tick };
}

export function card(title, ...children) {
  return h("section", { class: "card" }, title ? h("div", { class: "card-head" }, h("h2", { class: "card-title" }, title)) : null, ...children);
}

export function notify(message, tone) {
  toast(message, { tone });
}

export function toLocalInput(value) {
  if (!value) return "";
  const date = new Date(String(value).replace(" ", "T"));
  if (Number.isNaN(date.getTime())) return "";
  const pad = (n) => String(n).padStart(2, "0");
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

export function fromLocalInput(value) {
  if (!value) return "";
  return new Date(value).toISOString().replace("T", " ");
}
