import { $ } from "../../lib/dom.js";
import { initTheme } from "../../lib/ui.js";

initTheme();

const form = $("[data-login]");
const error = $("[data-error]");
const button = form.querySelector("button[type=submit]");

function safeNext() {
  const next = new URLSearchParams(location.search).get("next") || "";
  return next.startsWith("/admin") && !next.startsWith("//") ? next : "/admin";
}

function showError(text) {
  error.textContent = text;
  error.hidden = false;
}

form.addEventListener("submit", async (ev) => {
  ev.preventDefault();
  error.hidden = true;
  const name = form.elements.name.value.trim();
  const secret = form.elements.secret.value;
  if (!name || !secret) {
    showError("Enter your name and the admin secret.");
    (name ? form.elements.secret : form.elements.name).focus();
    return;
  }
  button.disabled = true;
  button.textContent = "Signing in…";
  try {
    const res = await fetch("/api/am/admin/login", {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json", Accept: "application/json" },
      body: JSON.stringify({ name, secret }),
    });
    if (res.ok) {
      location.assign(safeNext());
      return;
    }
    const body = await res.json().catch(() => ({}));
    if (res.status === 429) showError("Too many attempts. Wait a minute and try again.");
    else if (res.status === 404) showError("The admin view is disabled on this server.");
    else if (res.status === 501) showError("Admin sign-in is not available on this server yet.");
    else showError(body.message || "That secret is not right.");
    form.elements.secret.select();
  } catch (e) {
    showError("Could not reach the server. Check your connection and try again.");
  } finally {
    button.disabled = false;
    button.textContent = "Sign in";
  }
});
