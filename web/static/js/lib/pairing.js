import { getJSON } from "./live.js";

const PAIRING_URL = "/api/am/web/pairing";
const POLL_MS = 2000;
const HANDOFF_MS = 1200;
const RETRY_MS = 15000;

async function requestPairCode() {
  const response = await fetch(PAIRING_URL, { method: "POST", headers: { Accept: "application/json" }, credentials: "same-origin" });
  if (!response.ok) throw new Error(`HTTP ${response.status}`);
  return response.json();
}

export function browserPairing({ status, onCode, destination = "/me" }) {
  const state = { code: "", wanted: false, minting: null, timer: null, done: false };

  function show(text, done = false) {
    if (!status) return;
    status.hidden = !text;
    status.textContent = text;
    status.classList.toggle("pair-done", done);
  }

  async function mint() {
    if (state.minting) return state.minting;
    state.minting = requestPairCode()
      .then((body) => {
        state.code = body.pair_code || "";
      })
      .catch(() => {
        state.code = "";
        clearTimeout(state.timer);
        state.timer = setTimeout(() => state.wanted && mint().then(schedule), RETRY_MS);
      })
      .finally(() => {
        state.minting = null;
        show(state.code ? "Waiting for your terminal…" : "");
        onCode(state.code);
      });
    return state.minting;
  }

  function schedule() {
    if (!state.code || state.done || document.visibilityState !== "visible") return;
    clearTimeout(state.timer);
    state.timer = setTimeout(poll, POLL_MS);
  }

  async function poll() {
    if (!state.code || state.done) return;
    try {
      const body = await getJSON(PAIRING_URL);
      if (body.status === "signed_in") {
        state.done = true;
        show(body.name ? `You’re in, ${body.name}. Opening your session…` : "You’re in. Opening your session…", true);
        setTimeout(() => window.location.assign(destination), HANDOFF_MS);
        return;
      }
      if (body.status === "expired") await mint();
    } catch (error) {}
    schedule();
  }

  document.addEventListener("visibilitychange", () => {
    if (document.visibilityState === "visible") poll();
    else clearTimeout(state.timer);
  });

  return {
    get code() {
      return state.code;
    },
    want() {
      if (state.wanted) return;
      state.wanted = true;
      mint().then(schedule);
    },
  };
}
