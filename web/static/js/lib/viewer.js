import { h, meta } from "./dom.js";

export function viewerName() {
  return meta("viewer-name");
}

export function isViewerRow(row) {
  const name = viewerName();
  return Boolean(name) && row.display_name === name;
}

export function viewerOwnsReport() {
  return meta("report-owner") === "true";
}

export function reportOwnerPanel(...children) {
  if (!viewerOwnsReport()) return null;
  return h("section", { class: "card owner-panel", "data-report-owner-panel": "", "aria-label": "Your report" },
    h("p", { class: "owner-panel-text" }, "This is your report. Your tasks and time left are on your session page."),
    h("a", { class: "btn btn-secondary btn-sm", href: "/me" }, "My session"),
    ...children);
}
