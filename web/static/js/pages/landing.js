import { $, meta } from "../lib/dom.js";
import { initTheme, bindCopy } from "../lib/ui.js";

initTheme();

const base = meta("public-url") || window.location.origin;
const command = `curl -fsSL ${base}/install.sh | sh -s ABCD-1234`;
const code = $("[data-install]");
code.textContent = command;
bindCopy($("[data-copy-install]"), () => code.textContent, "Install command copied");

const form = $("[data-code-jump]");
form.addEventListener("submit", (event) => {
  event.preventDefault();
  const value = String(new FormData(form).get("code") || "").trim().toUpperCase();
  if (!value) {
    form.querySelector("input").focus();
    return;
  }
  window.location.assign(`/s/${encodeURIComponent(value)}`);
});
