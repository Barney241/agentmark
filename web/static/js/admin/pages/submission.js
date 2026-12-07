import { h, icon } from "../../lib/dom.js";
import { badge, emptyState } from "../../lib/ui.js";
import { score, money, minutes, dateTime, humanize, pct } from "../../lib/format.js";
import { breakdown } from "../../lib/charts.js";
import { initAdmin, get, post, put, del, card, field, input, textarea, button, dialog, notify, errorMessage } from "../admin.js";

const page = initAdmin();
const STAGES = ["rules", "tests", "metrics", "judge", "score"];

function stageList(stage) {
  const s = stage || {};
  return h("ol", { class: "stage-list" }, STAGES.map((k) => h("li", { class: `stage-item stage-${s[k] || "pending"}` }, h("span", { class: `sdot sdot-${s[k] || "pending"}`, "aria-hidden": "true" }), k, h("span", { class: "sr-only" }, `: ${s[k] || "pending"}`))));
}

function diffView(text) {
  if (!text) return h("p", { class: "muted" }, "No diff stored. It may have been purged after retention.");
  const lines = text.split("\n");
  return h("pre", { class: "pre diff", tabindex: "0", "aria-label": "Submitted diff" }, lines.map((line) => {
    let cls = "diff-line";
    if (line.startsWith("diff --git") || line.startsWith("+++ ") || line.startsWith("--- ")) cls += " diff-file";
    else if (line.startsWith("@@")) cls += " diff-hunk";
    else if (line.startsWith("+")) cls += " diff-add";
    else if (line.startsWith("-")) cls += " diff-del";
    return h("span", { class: cls }, line || " ");
  }));
}

function testsCard(tests) {
  if (!tests) return card("Hidden tests", h("p", { class: "muted" }, "Tests have not run yet."));
  const cases = tests.cases || [];
  return card(`Hidden tests · ${tests.passed}/${tests.total} passed`,
    h("div", { class: "pills" },
      h("span", { class: `pill ${tests.build_ok === false ? "pill-bad" : "pill-good"}` }, tests.build_ok === false ? "build failed" : "build ok"),
      tests.applied === false ? h("span", { class: "pill pill-bad" }, "patch did not apply") : null,
      tests.timed_out ? h("span", { class: "pill pill-warn" }, "timed out") : null),
    cases.length ? h("ul", { class: "case-list" }, cases.map((c) => h("li", { class: ["case", c.passed ? "case-pass" : "case-fail"] }, icon(c.passed ? "check" : "x"), h("span", { class: "sr-only" }, c.passed ? "passed: " : "failed: "), c.name))) : null,
    tests.log_tail ? h("details", { class: "details" }, h("summary", null, "Log tail"), h("pre", { class: "pre pre-wrap" }, tests.log_tail)) : null);
}

function findingsCard(findings) {
  if (!findings || !findings.length) return card("Findings", h("p", { class: "muted" }, "No findings."));
  const mark = { good: "+", bad: "!", warn: "~", info: "i" };
  return card("Findings", h("ul", { class: "findings plain-list" }, findings.map((f) => h("li", { class: `finding sev-${f.severity}` },
    h("span", { class: "finding-dot", "aria-hidden": "true" }, mark[f.severity] || "i"),
    h("div", null, h("p", { class: "finding-text" }, h("span", { class: "sr-only" }, `${f.severity}: `), f.message), h("p", { class: "finding-meta muted" }, [f.source, f.kind, f.ref].filter(Boolean).join(" · "), f.public === false ? " · admin only" : ""))))));
}

function answersCard(answers) {
  if (!answers || !answers.length) return null;
  return card("Answers", h("dl", { class: "qa" }, answers.map((a) => [h("dt", { class: "qa-q" }, a.q), h("dd", { class: "qa-a" }, a.a)])));
}

function kvCard(title, entries) {
  const items = entries.filter(([, v]) => v !== undefined && v !== null && v !== "");
  if (!items.length) return null;
  return card(title, h("dl", { class: "kv" }, items.map(([k, v]) => h("div", { class: "kv-item" }, h("dt", { class: "kv-label" }, k), h("dd", { class: "kv-value" }, v)))));
}

function trajectoryCard(t) {
  if (!t) return null;
  return card("Trajectory", h("p", { class: "card-sub" }, `${t.turns ?? "?"} turns · ${t.events ?? "?"} events`),
    h("ul", { class: "plain-list" }, (t.agents || []).map((a) => h("li", null, h("span", { class: "mono" }, a.id), ` ${a.harness || a.provider} · ${a.kind}${a.parent ? ` of ${a.parent}` : ""}`))));
}

function auditCard(audit) {
  if (!audit || !audit.length) return null;
  return card("History", h("ol", { class: "timeline" }, audit.map((a) => h("li", null,
    h("span", { class: "muted" }, dateTime(a.created)), " ", h("strong", null, a.actor || "system"), " ", h("span", { class: "mono" }, a.action), a.reason ? h("p", { class: "muted" }, a.reason) : null))));
}

function regradeDialog(id, reload) {
  const boxes = ["rules", "tests", "metrics"].map((stage) => {
    const box = h("input", { type: "checkbox", value: stage, id: `rg-${stage}` });
    box.checked = true;
    return h("label", { class: "check", for: `rg-${stage}` }, box, h("span", null, humanize(stage)));
  });
  const reason = textarea({ rows: 2, placeholder: "Why re-run these stages?" });
  dialog({
    title: "Re-run grading",
    confirmLabel: "Queue regrade",
    body: h("div", { class: "form" }, h("fieldset", { class: "fieldset" }, h("legend", { class: "field-label" }, "Stages"), h("div", { class: "check-row" }, boxes)), field("Reason", reason)),
    validate: () => boxes.some((b) => b.querySelector("input").checked),
    submit: () => post(`/results/${id}/regrade`, { stages: boxes.map((b) => b.querySelector("input")).filter((b) => b.checked).map((b) => b.value), reason: reason.value.trim() }),
  }).then((res) => {
    if (res) {
      notify(`Queued ${(res.jobs || []).length || "the"} job${(res.jobs || []).length === 1 ? "" : "s"}`);
      reload();
    }
  });
}

function rejudgeDialog(id, reload) {
  const model = input({ mono: true, placeholder: "Session default" });
  dialog({
    title: "Re-run the judge",
    confirmLabel: "Queue judge",
    body: h("div", { class: "form" }, field("Model", model, "Leave empty to use the session's judge model.")),
    submit: () => post(`/results/${id}/rejudge`, model.value.trim() ? { model: model.value.trim() } : {}),
  }).then((res) => {
    if (res) {
      notify("Judge queued");
      reload();
    }
  });
}

function overrideDialog(sub, reload) {
  const total = input({ type: "number", min: 0, max: 100, step: "0.1", value: sub.override ? sub.override.total : sub.total, inputmode: "decimal" });
  const reason = textarea({ rows: 3, placeholder: "At least 10 characters. Shown in the audit log." });
  const count = h("span", { class: "field-hint" }, "0 / 10");
  reason.addEventListener("input", () => { count.textContent = `${reason.value.trim().length} / 10`; });
  dialog({
    title: "Override score",
    confirmLabel: "Save override",
    body: h("div", { class: "form" },
      h("p", { class: "muted" }, "The board shows this task as adjusted. The original score stays in the audit log."),
      field("New total (0–100)", total),
      field("Reason", reason), count),
    validate: () => total.value !== "" && Number(total.value) >= 0 && Number(total.value) <= 100 && reason.value.trim().length >= 10,
    submit: () => put(`/results/${sub.assignment_task_id}/override`, { total: Number(total.value), reason: reason.value.trim() }),
  }).then((res) => {
    if (res) {
      notify("Score overridden");
      reload();
    }
  });
}

function clearOverride(sub, reload) {
  dialog({ title: "Remove the override?", body: h("p", { class: "muted" }, "The computed score comes back and the adjusted badge is removed."), confirmLabel: "Remove override", danger: true,
    submit: () => del(`/results/${sub.assignment_task_id}/override`) }).then((res) => {
    if (res) {
      notify("Override removed");
      reload();
    }
  });
}

async function render() {
  const sub = await get(`/submissions/${encodeURIComponent(page.id)}`);
  const reload = () => render().catch((err) => notify(errorMessage(err), "bad"));
  page.setTitle(`${sub.display_name || "Participant"} · ${sub.task_id}`);
  page.setCrumb(h("a", { href: "/admin" }, "Sessions"), " / ", sub.session_id ? h("a", { href: `/admin/s/${sub.session_id}/submissions` }, "Submissions") : "Submissions");
  page.setActions(
    button("Regrade", { icon: "refresh", onClick: () => regradeDialog(sub.assignment_task_id, reload) }),
    button("Re-judge", { onClick: () => rejudgeDialog(sub.assignment_task_id, reload) }),
    sub.override || sub.adjusted ? button("Remove override", { kind: "ghost", onClick: () => clearOverride(sub, reload) }) : null,
    button("Override score", { kind: "primary", onClick: () => overrideDialog(sub, reload) }));
  const metrics = sub.metrics || {};
  const rules = sub.rules || {};
  const stats = sub.diff_stats || {};
  const head = h("section", { class: "card sub-head" },
    h("div", { class: "sub-score" }, h("span", { class: "score-big-value" }, score(sub.total)), h("span", { class: "muted" }, "/100"),
      sub.adjusted ? badge("adjusted") : null, sub.provisional ? badge("provisional") : null),
    h("div", { class: "sub-meta" }, stageList(sub.stage), h("div", { class: "badges" }, (sub.badges || []).filter((b) => b !== "adjusted").map(badge), (sub.flags || []).map((f) => h("span", { class: `badge badge-${f.status === "dismissed" ? "neutral" : "bad"}` }, `${f.kind} ${f.status}`))),
      h("p", { class: "muted" }, `Received ${sub.received_at ? dateTime(sub.received_at) : "—"}`)),
    sub.override ? h("div", { class: "note" }, icon("info"), h("p", null, `Overridden to ${score(sub.override.total)}: ${sub.override.reason}`)) : null);
  const left = h("div", { class: "stack-4" },
    sub.scores ? card("Score breakdown", breakdown(sub.scores)) : null,
    testsCard(sub.tests),
    card(`Diff · ${stats.files ?? "?"} files · +${stats.added ?? 0} −${stats.removed ?? 0}`, diffView(sub.diff)),
    answersCard(sub.answers),
    sub.judge ? card("Judge output", h("details", { class: "details" }, h("summary", null, `Raw JSON${sub.judge.model ? ` · ${sub.judge.model}` : ""}`), h("pre", { class: "pre pre-wrap" }, JSON.stringify(sub.judge, null, 2)))) : null);
  const right = h("div", { class: "stack-4" },
    findingsCard(sub.findings),
    kvCard("Cost and effort", [
      ["Cost", metrics.cost_usd !== undefined ? money(metrics.cost_usd, { precise: true }) + (metrics.cost_incomplete ? " (incomplete)" : "") : null],
      ["Active time", metrics.active_s !== undefined ? minutes(metrics.active_s / 60) : null],
      ["Models", (metrics.models || []).join(", ")],
      ["Tokens per line", metrics.tokens_per_line ? Math.round(metrics.tokens_per_line).toLocaleString() : null],
    ]),
    kvCard("Rules", [
      ["Lines changed", rules.lines_changed !== undefined ? `${rules.lines_changed} (reference ${rules.reference_lines ?? "?"})` : null],
      ["Tests touched", rules.tests_touched ? (rules.tests_touched.length ? rules.tests_touched.join(", ") : "none") : null],
      ["Scope creep", rules.scope_creep ? (rules.scope_creep.length ? rules.scope_creep.join(", ") : "none") : null],
      ["Provenance", rules.provenance ? `${pct(rules.provenance.share)} of added lines seen in the transcript` : null],
      ["Canary", sub.canary ? humanize(sub.canary.outcome) : null],
    ]),
    trajectoryCard(sub.trajectory),
    auditCard(sub.audit));
  page.render(head, h("div", { class: "split" }, left, right));
}

render().catch((err) => {
  if (err && err.status === 404) {
    page.render(emptyState({ title: "Submission not found", text: "It may have been deleted with its participant.", action: h("a", { class: "btn btn-secondary", href: "/admin" }, "Back to sessions") }));
    return;
  }
  page.fail(err, () => location.reload());
});
