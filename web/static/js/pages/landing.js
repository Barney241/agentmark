import { $$ } from "../lib/dom.js";
import { initTheme } from "../lib/ui.js";

initTheme();

$$("[data-code-jump]").forEach((form) => {
  form.addEventListener("submit", (event) => {
    event.preventDefault();
    const value = String(new FormData(form).get("code") || "").trim().toUpperCase();
    if (!value) {
      form.querySelector("input").focus();
      return;
    }
    window.location.assign(form.dataset.codeJump + encodeURIComponent(value));
  });
});
