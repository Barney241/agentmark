import { $, $$, h, meta, replace } from "../lib/dom.js";
import { initTheme, bindCopy } from "../lib/ui.js";
import { getJSON } from "../lib/live.js";
import { publicBase, installCommand, joinCommand } from "../lib/session.js";
import { browserPairing } from "../lib/pairing.js";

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
const waiting = $("[data-join-waiting]");
const requirementList = $("[data-requirements]");
const requirementIntro = $("[data-requirements-intro]");
const nixSetup = $("[data-requirements-nix]");
const osButtons = $$("[data-os]");
const SYSTEMS = new Set(["macos", "linux", "nixos"]);
const OS_KEY = "am:join-os";
const requirements = { key: null, hints: [], nixos: {}, forSession: false, request: 0 };

const MAX_NAME = 40;
const CLOSED = new Set(["closed", "archived"]);
const NOT_OPEN = new Set(["draft", "stopped"]);
const RECHECK_MS = 15000;
const state = { code: "", lookup: "idle", title: "", status: "", request: 0, timer: null };
const pairing = browserPairing({ status: $("[data-pair-status]"), onCode: () => render() });

function cleanCode(raw) {
  return String(raw || "").toUpperCase().replace(/[^A-Z0-9-]/g, "").slice(0, 16);
}

function cleanName(raw) {
  const value = String(raw || "");
  if (/[\u0000-\u001f\u007f-\u009f]/.test(value)) return { error: "Remove tabs, line breaks and other invisible characters." };
  const name = value.trim().replace(/\s+/g, " ");
  if (!name) return { name: "" };
  if (name.includes("@") && !name.includes(" ")) return { error: "Use your name, not your email address. The leaderboard is public." };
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
  if (NOT_OPEN.has(state.status)) return setStatus("warn", `${state.title} isn’t open right now. Keep this page open: your command appears when the organizer opens the session.`);
  if (!state.status) return setStatus("ok", `Session: ${state.title}. If it isn’t open yet, the command tells you so.`);
  setStatus("ok", `Session: ${state.title}`);
}

function usableSession() {
  if (state.lookup === "error") return true;
  return state.lookup === "found" && !CLOSED.has(state.status) && !NOT_OPEN.has(state.status);
}

function render() {
  describeSession();
  const { name, error } = cleanName(nameInput.value);
  nameHint.textContent = error || nameHintText;
  nameHint.classList.toggle("field-error", Boolean(error));
  nameInput.setAttribute("aria-invalid", error ? "true" : "false");
  const ready = Boolean(state.code && name && usableSession() && !error);
  result.hidden = !ready;
  waiting.hidden = ready;
  loadRequirements(state.lookup === "found" ? state.code : "");
  if (!ready) return;
  pairing.want();
  installEl.textContent = installCommand(base, state.code, name, pairing.code);
  joinEl.textContent = joinCommand(base, state.code, name, pairing.code);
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
    if (NOT_OPEN.has(state.status)) state.timer = setTimeout(() => lookup(code), RECHECK_MS);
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

function guessOS() {
  try {
    const saved = window.localStorage.getItem(OS_KEY);
    if (SYSTEMS.has(saved)) return saved;
  } catch {}
  const platform = navigator.userAgentData?.platform || navigator.platform || navigator.userAgent || "";
  return /mac|iphone|ipad/i.test(platform) ? "macos" : "linux";
}

let os = guessOS();

function chooseOS(next, remember) {
  os = next;
  osButtons.forEach((button) => button.setAttribute("aria-pressed", String(button.dataset.os === os)));
  if (remember) {
    try { window.localStorage.setItem(OS_KEY, os); } catch {}
  }
  renderRequirements();
}

function commandLine(command) {
  const button = h("button", { type: "button", class: "btn btn-secondary btn-sm", "aria-label": `Copy ${command}` }, "Copy");
  bindCopy(button, () => command, "Command copied");
  return h("div", { class: "codeline" }, h("code", {}, command), button);
}

function requirementItem(hint) {
  const steps = hint[os] || hint.linux || [];
  return h("li", { class: "req-item", dataset: { tool: hint.tool } },
    h("div", { class: "req-head" }, h("span", { class: "req-name" }, hint.name), h("span", { class: "req-wanted" }, hint.wanted)),
    steps.map((step) => [h("p", { class: "req-step" }, step.text), step.command ? commandLine(step.command) : null]));
}

function renderNixSetup() {
  const setup = requirements.nixos || {};
  const show = os === "nixos" && Boolean(setup.shell);
  nixSetup.hidden = !show;
  replace(nixSetup, show ? [
    h("p", { class: "req-step" }, "Everything for this terminal:"),
    commandLine(setup.shell),
    h("p", { class: "req-step" }, "To keep them, add them to environment.systemPackages or home.packages and rebuild:"),
    commandLine(setup.packages),
  ] : []);
}

function renderRequirements() {
  requirementIntro.textContent = requirements.forSession ? "This session needs:" : "The tools agentmark tasks usually need:";
  renderNixSetup();
  replace(requirementList, requirements.hints.map(requirementItem));
}

const SESSION_GONE = 410;

async function fetchRequirements(code) {
  let retry = false;
  if (code) {
    try {
      return { body: await getJSON(`/api/am/requirements/${encodeURIComponent(code)}`), forSession: true };
    } catch (error) {
      retry = error.status !== SESSION_GONE;
    }
  }
  try {
    return { body: await getJSON("/api/am/requirements"), forSession: false, retry };
  } catch {
    return { body: null, retry: true };
  }
}

async function loadRequirements(code) {
  if (requirements.key === code) return;
  requirements.key = code;
  const request = ++requirements.request;
  const loaded = await fetchRequirements(code);
  if (request !== requirements.request) return;
  if (loaded.retry) requirements.key = null;
  if (!loaded.body) return;
  requirements.hints = loaded.body.requirements || [];
  requirements.nixos = loaded.body.nixos || {};
  requirements.forSession = loaded.forSession;
  renderRequirements();
}

osButtons.forEach((button) => button.addEventListener("click", () => chooseOS(button.dataset.os, true)));
$$("[data-copy]").forEach((button) => bindCopy(button, () => button.dataset.copy, "Command copied"));
chooseOS(os, false);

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
render();
if (codeInput.value) nameInput.focus();
