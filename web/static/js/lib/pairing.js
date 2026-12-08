import { getJSON } from "./live.js";

const PAIRING_URL = "/api/am/web/pairing";
const POLL_MS = 2000;
const HANDOFF_MS = 1200;
const RETRY_MS = 15000;
const WAITING = "Waiting for your terminal…";
const RECONNECTING = "Waiting for your terminal… (reconnecting)";
export const FOCUS_AFTER_PAIRING = "am:focus-main";

async function requestPairCode() {
  const response = await fetch(PAIRING_URL, { method: "POST", headers: { Accept: "application/json" }, credentials: "same-origin" });
  if (!response.ok) throw new Error(`HTTP ${response.status}`);
  return response.json();
}

function rememberFocus() {
  try {
    sessionStorage.setItem(FOCUS_AFTER_PAIRING, "1");
  } catch (error) {
    return false;
  }
  return true;
}

export function browserPairing({ status, onCode, destination = "/me" }) {
  const state = { code: "", expires: 0, wanted: false, minting: null, timer: null, done: false };

  function show(text, done = false) {
    if (!status) return;
    status.hidden = !text;
    status.textContent = text;
    status.classList.toggle("pair-done", done);
  }

  function later(fn, ms) {
    clearTimeout(state.timer);
    state.timer = setTimeout(fn, ms);
  }

  function finish(name) {
    state.done = true;
    clearTimeout(state.timer);
    show(name ? `You’re in, ${name}. Opening your session…` : "You’re in. Opening your session…", true);
    rememberFocus();
    setTimeout(() => window.location.assign(destination), HANDOFF_MS);
  }

  function mint() {
    if (state.done) return Promise.resolve();
    if (state.minting) return state.minting;
    state.minting = requestPairCode()
      .then((body) => {
        state.code = body.pair_code || "";
        state.expires = Date.parse(body.expires) || 0;
      })
      .catch(() => {
        state.code = "";
        state.expires = 0;
        later(() => state.wanted && mint().then(schedule), RETRY_MS);
      })
      .finally(() => {
        state.minting = null;
        if (state.done) return;
        show(state.code ? WAITING : "");
        onCode(state.code);
      });
    return state.minting;
  }

  function codeExpired() {
    return !state.code || (state.expires && Date.now() >= state.expires);
  }

  function schedule() {
    if (!state.code || state.done || document.visibilityState !== "visible") return;
    later(poll, POLL_MS);
  }

  async function check() {
    try {
      return await getJSON(PAIRING_URL);
    } catch (error) {
      show(state.code ? RECONNECTING : "");
      return { status: "unreachable" };
    }
  }

  async function poll() {
    if (state.done) return;
    const body = await check();
    if (state.done) return;
    if (body.status === "signed_in") return finish(body.name);
    if (body.status === "expired") await mint();
    else if (body.status === "waiting" && state.code) show(WAITING);
    schedule();
  }

  async function start() {
    const body = await check();
    if (body.status === "signed_in") return finish(body.name);
    await mint();
    schedule();
  }

  document.addEventListener("visibilitychange", () => {
    if (!state.wanted || state.done) return;
    if (document.visibilityState !== "visible") {
      clearTimeout(state.timer);
      return;
    }
    if (codeExpired()) mint().then(schedule);
    else poll();
  });

  return {
    get code() {
      return state.code;
    },
    want() {
      if (state.wanted) return;
      state.wanted = true;
      start();
    },
  };
}
