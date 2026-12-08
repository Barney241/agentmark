import { $, meta } from "../lib/dom.js";
import { initTheme, bindCopy } from "../lib/ui.js";
import { getJSON } from "../lib/live.js";
import { publicBase, installCommand, joinCommand } from "../lib/session.js";

initTheme();

const base = publicBase(meta("public-url"));
const form = $("[data-join-form]");
const codeInput = $("#join-code");
const nameInput = $("#join-name");
const codeStatus = $("[data-code-status]");
const nameHint = $("[data-name-hint]");
const nameHintText = nameHint.textContent;
const result = $("[data-join-result]");
const installEl = $("[data-install-command]");
const joinEl = $("[data-join-command]");

const MAX_NAME = 40;
const CLOSED = new Set(["closed", "archived"]);
const state = { code: "", lookup: "idle", title: "", status: "", request: 0, timer: null };

function cleanCode(raw) {
  return String(raw || "").toUpperCase().replace(/[^A-Z0-9-]/g, "").slice(0, 16);
}

function cleanName(raw) {
  const value = String(raw || "");
  if (/[\u0000-\u001f\u007f-\u009f]/.test(value)) return { error: "Use letters, numbers and spaces only." };
  const name = value.trim().replace(/\s+/g, " ");
  if (!name) return { name: "" };
  if (name.includes("@")) return { error: "Use your name, not your email address. The leaderboard is public." };
  if (Array.from(name).length > MAX_NAME) return { error: `Keep it to ${MAX_NAME} characters.` };
  return { name };
}

function setStatus(tone, text) {
  codeStatus.className = ["join-status", tone && `join-status-${tone}`].filter(Boolean).join(" ");
  codeStatus.textContent = text;
}

function describeSession() {
  if (state.lookup === "checking") return setStatus("", "Checking the code…");
  if (state.lookup === "missing") return setStatus("bad", "We can’t find that code. Check it on the organizer’s screen.");
  if (state.lookup === "error") return setStatus("warn", "We couldn’t check the code right now. The command below still works if the code is right.");
  if (state.lookup !== "found") return setStatus("", "");
  if (CLOSED.has(state.status)) return setStatus("bad", `${state.title} has closed and no longer accepts new people.`);
  if (state.status === "draft") return setStatus("ok", `${state.title}. It hasn’t opened yet; the command works once the organizer opens it.`);
  setStatus("ok", `Session: ${state.title}`);
}

function render() {
  describeSession();
  const { name, error } = cleanName(nameInput.value);
  nameHint.textContent = error || nameHintText;
  nameHint.classList.toggle("field-error", Boolean(error));
  nameInput.setAttribute("aria-invalid", error ? "true" : "false");
  const usable = state.lookup === "found" ? !CLOSED.has(state.status) : state.lookup === "error";
  const ready = Boolean(state.code && name && usable && !error);
  result.hidden = !ready;
  if (!ready) return;
  installEl.textContent = installCommand(base, state.code, name);
  joinEl.textContent = joinCommand(base, state.code, name);
}

function rememberCode(code) {
  const path = code ? `/join/${encodeURIComponent(code)}` : "/join";
  if (window.location.pathname !== path) window.history.replaceState(null, "", path);
}

async function lookup(code) {
  const request = ++state.request;
  try {
    const info = await getJSON(`/api/am/board/${encodeURIComponent(code)}`);
    if (request !== state.request) return;
    state.lookup = "found";
    state.title = info.private ? info.title || code : info.session?.title || code;
    state.status = info.private ? "" : info.session?.status || "";
    rememberCode(code);
  } catch (error) {
    if (request !== state.request) return;
    state.lookup = error.status === 404 ? "missing" : "error";
  }
  render();
}

function codeChanged() {
  const code = cleanCode(codeInput.value);
  if (code === state.code) return;
  state.code = code;
  state.request++;
  clearTimeout(state.timer);
  if (!code) {
    state.lookup = "idle";
    rememberCode("");
    render();
    return;
  }
  state.lookup = "checking";
  render();
  state.timer = setTimeout(() => lookup(code), 250);
}

codeInput.addEventListener("input", codeChanged);
nameInput.addEventListener("input", render);
form.addEventListener("submit", (event) => {
  event.preventDefault();
  if (!state.code) codeInput.focus();
  else if (!cleanName(nameInput.value).name) nameInput.focus();
  else if (!result.hidden) $("[data-copy-install]").focus();
});
bindCopy($("[data-copy-install]"), () => installEl.textContent, "Install command copied");
bindCopy($("[data-copy-join]"), () => joinEl.textContent, "Join command copied");

codeInput.value = meta("code");
codeChanged();
if (codeInput.value) nameInput.focus();
