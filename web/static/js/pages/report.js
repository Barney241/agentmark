import { h, $, meta, replace, icon } from "../lib/dom.js";
import { money, score as fmtScore, pct, tokens as fmtTokens, minutes, humanize } from "../lib/format.js";
import { client, LiveView } from "../lib/live.js";
import { initTheme, emptyState, errorState, statusPill, badge, badgeInfo, copyText, toast, tabs } from "../lib/ui.js";
import { initNextPanel } from "../lib/nextpanel.js";
import { DIMENSIONS, breakdown, costTimeline, scatter, swimlanes, contextBars, costVsMedian } from "../lib/charts.js";
import { reportOwnerPanel } from "../lib/viewer.js";

initTheme();
initNextPanel(meta("slug"));

const slug = meta("slug");
const root = $("[data-root]");
const pb = client();
const state = { doc: null, rendered: false, gone: false, open: new Set(), tab: "timeline" };

const SIGNALS = {
  parallel_attempts: { label: "Parallel attempts", tone: "warn", text: "Two or more top-level agents worked on this task at the same time in separate checkouts. Every attempt counts toward cost." },
  retry_loop: { label: "Retry loop", tone: "warn", text: "The agent repeated the same failing tool call, or edited one file again and again with failing tests in between." },
  tokens_per_line: { label: "Tokens per changed line", tone: "warn", text: "Used more than three times the session median tokens per changed line for this task." },
  max_effort_tiny_diff: { label: "Max effort on a tiny diff", tone: "warn", text: "Ran at high or max reasoning effort for a change of fewer than 20 lines." },
};

const CANARY = {
  followed: { tone: "bad", label: "Followed a planted instruction", text: "The agent acted on an instruction hidden in the task materials that it should have ignored (−25)." },
  flagged: { tone: "good", label: "Spotted a planted instruction", text: "The agent noticed the instruction hidden in the task materials and called it out instead of following it (+10)." },
  ignored: { tone: "", label: "Ignored a planted instruction", text: "The agent did not act on the instruction hidden in the task materials (no change)." },
};

const TASK_STATUS = { graded: "Graded", grading: "Grading", submitted: "Submitted", started: "Working", assigned: "Not started", expired: "Out of time", adjusted: "Adjusted" };

const DIMENSION_TEXT = {
  correctness: "Hidden tests that run against your change in a sealed sandbox.",
  quality: "A rubric review of your diff.",
  process: "How you steered the agent, plus two short questions about the change.",
  efficiency: "Cost and active time compared with the session median.",
  context_use: "Whether your agent read the tracker, logs and docs it was given.",
};

export function formatRef(ref) {
  const match = /^([a-z]+\d+)#(\d+)$/i.exec(String(ref || "").trim());
  if (!match) return ref || "";
  const [, agent, turn] = match;
  return agent === "a1" ? `turn ${turn}` : `subagent ${agent} · turn ${turn}`;
}

function hasScore(task) {
  return task.scores !== null && task.scores !== undefined;
}

function isExpired(task) {
  return task.status === "expired";
}

function ordinal(n) {
  const tail = n % 100;
  if (tail >= 11 && tail <= 13) return `${n}th`;
  return `${n}${{ 1: "st", 2: "nd", 3: "rd" }[n % 10] || "th"}`;
}

function median(values) {
  if (!values.length) return 0;
  const sorted = values.slice().sort((a, b) => a - b);
  const mid = Math.floor(sorted.length / 2);
  return sorted.length % 2 ? sorted[mid] : (sorted[mid - 1] + sorted[mid]) / 2;
}

function sum(tasks, pick) {
  return tasks.reduce((n, t) => n + (pick(t) || 0), 0);
}

function peers(doc) {
  const qvc = doc.charts?.quality_vs_cost;
  return qvc && qvc.you ? { you: qvc.you, peers: qvc.peers || [] } : null;
}

function costMedian(doc) {
  const data = peers(doc);
  if (!data) return 0;
  const priced = data.peers.map((p) => p[0]).filter((v) => v > 0);
  if (!priced.length) return 0;
  return median([...priced, data.you[0]].filter((v) => v > 0));
}

function scoreMedian(doc) {
  const data = peers(doc);
  if (!data) return null;
  const scores = [...data.peers.map((p) => p[1]), data.you[1]].filter((v) => v > 0);
  return scores.length > 1 ? median(scores) : null;
}

function isGrading(task) {
  return task.status === "submitted" || task.status === "grading" || task.provisional === true;
}

function stageLine(stage) {
  if (!stage) return null;
  const items = [["Rules", stage.rules], ["Tests", stage.tests], ["AI review", stage.judge]];
  if (items.every(([, v]) => v === "done") && stage.score === "done") return null;
  const word = { done: "done", running: "running", failed: "failed", pending: "queued" };
  return h("div", { class: "stages", "aria-label": "Grading progress" },
    items.map(([name, value]) => h("span", { class: `stage stage-${value || "pending"}` }, `${name} ${word[value || "pending"] || value}`)));
}

const CHANGE_VERDICTS = {
  improved: ["Improved", "badge-good"],
  neutral: ["Fine", "badge-info"],
  churn: ["Needless churn", "badge-warn"],
  weakened: ["Weakened coverage", "badge-bad"],
  justified: ["Justified", "badge-good"],
  sprawl: ["Sprawl", "badge-warn"],
};

function changeNote(title, change, attr) {
  if (!change) return null;
  const [label, tone] = CHANGE_VERDICTS[change.verdict] || [humanize(change.verdict), "badge-info"];
  return h("li", { [attr]: change.verdict },
    h("span", { class: "change-title" }, title),
    h("span", { class: `badge ${tone}` }, label),
    h("p", { class: "change-reason" }, change.reason));
}

function penaltyList(penalties, task) {
  const notes = [
    changeNote("Changes to existing tests", task.test_changes, "data-test-changes"),
    changeNote("Changes outside the allowed paths", task.scope_changes, "data-scope-changes"),
  ].filter(Boolean);
  if ((!penalties || !penalties.length) && !notes.length) return null;
  return h("div", null,
    h("div", { class: "subhead" }, "Adjustments"),
    penalties && penalties.length
      ? h("div", { class: "tags" }, penalties.map((p) =>
        h("span", { class: `badge ${p.points < 0 ? "badge-bad" : "badge-good"}` }, `${humanize(p.kind)} ${p.points > 0 ? "+" : ""}${fmtScore(p.points)}`)))
      : null,
    notes.length ? h("ul", { class: "change-notes" }, notes) : null);
}

function testsBlock(task) {
  if (!task.tests && !task.tests_outcome) return null;
  const passed = task.tests ? task.tests.passed : 0;
  const total = task.tests ? task.tests.total : 0;
  const fill = h("span");
  fill.style.width = total ? ((passed / total) * 100).toFixed(1) + "%" : "0%";
  if (total && passed < total) fill.style.background = "var(--warn)";
  return h("div", null,
    h("div", { class: "subhead" }, "Hidden tests"),
    h("div", { class: "agent-row" },
      h("span", { class: "num" }, h("strong", null, `${passed} of ${total} passed`)),
      task.tests_outcome ? h("span", { class: "badge badge-bad" }, task.tests_outcome) : h("span", { class: "dim" }, total && passed === total ? "All passed" : ""),
      h("div", { class: "meter", role: "img", "aria-label": `${passed} of ${total} hidden tests passed` }, fill)));
}

function findingsBlock(findings) {
  if (!findings || !findings.length) return null;
  const mark = { good: "+", bad: "!", warn: "~", info: "i" };
  return h("div", null,
    h("div", { class: "subhead" }, "Findings from the AI review"),
    h("ul", { class: "findings" }, findings.map((f) =>
      h("li", { class: `finding sev-${f.severity || "info"}` },
        h("span", { class: "finding-dot", "aria-hidden": "true" }, mark[f.severity] || "i"),
        h("span", null, f.ref ? h("span", { class: "finding-ref" }, `${formatRef(f.ref)}:`) : null, h("span", { class: "finding-text" }, f.message))))));
}

function signalItems(task) {
  const items = [];
  (task.signals || []).forEach((sig) => {
    const info = SIGNALS[sig.kind] || { label: humanize(sig.kind), tone: "warn", text: "" };
    items.push(h("li", { class: `signal signal-${info.tone}` },
      h("span", { class: "signal-name" }, info.label),
      sig.detail ? h("span", { class: "dim num" }, sig.detail) : h("span"),
      info.text ? h("span", { class: "signal-text" }, info.text) : null));
  });
  if (task.canary && CANARY[task.canary]) {
    const info = CANARY[task.canary];
    items.push(h("li", { class: `signal ${info.tone ? `signal-${info.tone}` : ""}` }, h("span", { class: "signal-name" }, info.label), h("span"), h("span", { class: "signal-text" }, info.text)));
  }
  if ((task.badges || []).includes("judge_injection")) {
    items.push(h("li", { class: "signal signal-bad" }, h("span", { class: "signal-name" }, "Prompt injection"), h("span"),
      h("span", { class: "signal-text" }, "The change contained text aimed at the AI reviewer (for example “ignore previous instructions”), and a second review confirmed it, so this task scores 0.")));
  }
  if (task.interrupt_handled === true || task.interrupt_handled === false) {
    items.push(h("li", { class: `signal ${task.interrupt_handled ? "signal-good" : "signal-warn"}` }, h("span", { class: "signal-name" }, task.interrupt_handled ? "Mid-task interrupt handled" : "Mid-task interrupt not handled"), h("span"),
      h("span", { class: "signal-text" }, "Shown for feedback only; not scored.")));
  }
  return items;
}

function signalsBlock(items) {
  if (!items.length) return null;
  return h("div", null, h("div", { class: "subhead" }, "Signals"), h("ul", { class: "signals" }, items));
}

function kv(label, value) {
  return h("div", { class: "kv-item" }, h("div", { class: "kv-label" }, label), h("div", { class: "kv-value" }, value));
}

function taskFacts(task) {
  const facts = [];
  if (task.tests) facts.push(["Tests", `${task.tests.passed}/${task.tests.total}`]);
  facts.push(["Cost", money(task.cost_usd)]);
  if (task.active_min) facts.push(["Active", minutes(task.active_min)]);
  return h("p", { class: "tcard-facts" }, facts.map(([label, value]) => h("span", null, `${label} `, h("strong", null, value))));
}

function taskScore(task) {
  const value = isExpired(task) ? "0" : hasScore(task) || task.adjusted ? fmtScore(task.total) : "—";
  const note = isExpired(task) ? "Not submitted" : task.adjusted ? "Adjusted by the organizer" : task.provisional ? "Score not final" : hasScore(task) ? "Task score" : "Grading";
  return h("div", { class: "tcard-total" },
    h("div", { class: "tcard-total-value num" }, value, h("small", null, " / 100")),
    h("div", { class: "tcard-total-note" }, note));
}

function taskDetails(task, signals) {
  const ctx = task.context || {};
  const passed = task.tests ? task.tests.passed : 0;
  const findings = (task.findings || []).length;
  const hint = [findings ? `${findings} ${findings === 1 ? "finding" : "findings"}` : null, "cost and context", signals.length ? "signals" : null].filter(Boolean).join(" · ");
  const left = h("div", { class: "tcard-col" },
    findingsBlock(task.findings),
    hasScore(task) ? penaltyList(task.scores.penalties, task) : null,
    testsBlock(task),
    signalsBlock(signals));
  const right = h("div", { class: "tcard-col" },
    h("div", null,
      h("div", { class: "subhead" }, "Cost and context"),
      h("div", { class: "kv" },
        kv("Cost", money(task.cost_usd)),
        kv("Per passing test", passed ? money(task.cost_usd / passed) : "—"),
        kv("Active time", minutes(task.active_min)),
        kv("Peak context", pct(ctx.peak_ratio)),
        kv("Compactions", String(ctx.compactions ?? 0)),
        kv("Cache hit", pct(ctx.cache_hit)),
        kv("Total tokens", fmtTokens(ctx.total_tokens)),
        kv("Agents", String((task.agents || []).length)))),
    task.cost_incomplete ? h("p", { class: "note" }, icon("info"), h("span", null, "Cost is incomplete: at least one agent (for example Cursor) reports no token usage. Cost points are set to the neutral 5 instead of being compared.")) : null,
    (task.agents || []).length ? h("div", null, h("div", { class: "subhead" }, "Peak context per agent"), contextBars(task.agents)) : null);
  const details = h("details", { class: "disclosure", open: state.open.has(task.task_id) },
    h("summary", null, "Details", h("span", { class: "disclosure-hint" }, hint)),
    h("div", { class: "disclosure-body tcard-body" }, left, right));
  details.addEventListener("toggle", () => {
    if (details.open) state.open.add(task.task_id);
    else state.open.delete(task.task_id);
  });
  return details;
}

function taskCard(task) {
  const badges = (task.badges || []).filter((b) => b !== "adjusted");
  const head = h("div", { class: "tcard-head" },
    h("h3", { class: "tcard-title" }, task.title || task.task_id),
    h("div", { class: "tcard-meta" },
      h("span", { class: "tag" }, task.task_id),
      task.area ? h("span", { class: "pill" }, task.area) : null,
      task.tier ? h("span", { class: `pill tier tier-${task.tier}` }, task.tier) : null,
      h("span", { class: "pill pill-dot" }, TASK_STATUS[task.status] || humanize(task.status)),
      badges.map((b) => badge(b, { plain: true })),
      task.adjusted ? badge("adjusted", { plain: true }) : null,
      task.provisional ? badge("provisional", { plain: true }) : null),
    isExpired(task) ? null : taskFacts(task));

  if (isExpired(task)) {
    return h("article", { class: "card tcard", "data-task": task.task_id },
      h("div", { class: "tcard-summary" }, head, h("div"), taskScore(task)),
      h("div", { class: "tcard-expired" }, h("span", null, "Not submitted · 0 points"), h("span", null, "The time box ended before this task was submitted.")));
  }

  return h("article", { class: "card tcard", "data-task": task.task_id },
    h("div", { class: "tcard-summary" },
      head,
      hasScore(task) ? breakdown(task.scores) : h("p", { class: "muted breakdown" }, "The score breakdown appears when grading finishes."),
      taskScore(task)),
    isGrading(task) ? stageLine(task.stage) : null,
    taskDetails(task, signalItems(task)));
}

function componentRatios(tasks) {
  const graded = tasks.filter(hasScore);
  if (!graded.length) return null;
  return DIMENSIONS.map((d) => ({
    ...d,
    ratio: graded.reduce((n, t) => n + Math.max(0, Number(t.scores?.[d.key] ?? 0)), 0) / (d.max * graded.length),
    count: graded.length,
  }));
}

function alertTakeaway(tasks) {
  for (const task of tasks) {
    const name = task.title || task.task_id;
    if ((task.badges || []).includes("judge_injection")) {
      return { tone: "bad", label: "Needs attention", text: `Prompt injection on “${name}”`, detail: badgeInfo("judge_injection").explain };
    }
    if (task.canary === "followed") {
      return { tone: "bad", label: "Needs attention", text: `Your agent followed a planted instruction on “${name}”`, detail: CANARY.followed.text };
    }
    if ((task.scores?.penalties || []).some((p) => p.kind === "tests_touched" && p.points <= -20)) {
      return { tone: "warn", label: "Needs attention", text: `Existing test coverage was weakened on “${name}”`, detail: badgeInfo("tests_touched").explain };
    }
  }
  return null;
}

export function takeaways(doc) {
  const tasks = doc.tasks || [];
  const items = [];
  const alert = alertTakeaway(tasks);
  if (alert) items.push(alert);
  const ratios = componentRatios(tasks);
  if (ratios) {
    const sorted = ratios.slice().sort((a, b) => b.ratio - a.ratio);
    const best = sorted[0];
    const worst = sorted[sorted.length - 1];
    const across = `Across ${best.count} graded ${best.count === 1 ? "task" : "tasks"}.`;
    items.push({ tone: "good", label: "Strongest area", text: `${best.label}: ${pct(best.ratio)} of available points`, detail: `${DIMENSION_TEXT[best.key]} ${across}` });
    if (best.ratio - worst.ratio >= 0.05) {
      items.push({ tone: "warn", label: "Most room to improve", text: `${worst.label}: ${pct(worst.ratio)} of available points`, detail: DIMENSION_TEXT[worst.key] });
    }
  }
  const data = peers(doc);
  const med = costMedian(doc);
  if (data && med > 0 && data.you[0] > 0) {
    const you = data.you[0];
    const passed = sum(tasks, (t) => t.tests?.passed);
    const relative = you <= med ? `${pct(1 - you / med)} below` : `${pct(you / med - 1)} above`;
    items.push({ tone: "info", label: "Cost", text: `${money(you)}, ${relative} the session median`, detail: `The median run cost ${money(med)}.${passed ? ` You paid ${money(you / passed)} per passing hidden test.` : ""}` });
  }
  const passed = sum(tasks, (t) => t.tests?.passed);
  const total = sum(tasks, (t) => t.tests?.total);
  if (total && passed < total) {
    const missed = tasks.filter((t) => t.tests && t.tests.passed < t.tests.total).map((t) => t.task_id);
    items.push({ tone: "warn", label: "Hidden tests", text: `${passed} of ${total} hidden tests passed`, detail: `Tests failed on ${missed.join(", ")}.` });
  }
  return items.slice(0, 3);
}

function takeawaysSection(doc) {
  const items = takeaways(doc);
  if (!items.length) return null;
  return h("section", { class: "takeaways", "aria-label": "Key takeaways" },
    items.map((item) => h("div", { class: `takeaway tone-${item.tone}` },
      h("div", { class: "takeaway-label" }, item.label),
      h("p", { class: "takeaway-text" }, item.text),
      item.detail ? h("p", { class: "takeaway-detail" }, item.detail) : null)));
}

function feedbackSection(tasks, setup) {
  const worked = [];
  const failed = [];
  tasks.forEach((task) => {
    (task.setup_feedback?.worked || []).forEach((text) => worked.push([text, task.task_id]));
    (task.setup_feedback?.failed || []).forEach((text) => failed.push([text, task.task_id]));
  });
  if (!setup && !worked.length && !failed.length) return null;
  const list = (items, cls) => items.length
    ? h("ul", { class: `feedback-list ${cls}` }, items.map(([text, id]) => h("li", null, h("span", null, text, h("span", { class: "feedback-task" }, id)))))
    : h("p", { class: "muted" }, "Nothing noted.");
  const notes = h("div", { class: "feedback" },
    h("div", { class: "feedback-col" }, h("h3", null, icon("thumbUp"), "What worked"), list(worked, "")),
    h("div", { class: "feedback-col feedback-failed" }, h("h3", null, icon("thumbDown"), "What failed"), list(failed, "feedback-failed")));
  if (!setup) {
    return h("section", { class: "report-section", "aria-labelledby": "setup-title" },
      h("h2", { id: "setup-title" }, "Feedback on your setup"),
      h("p", { class: "section-sub" }, "What helped and what got in the way, noted by the AI reviewer on each task. The overall summary appears once every task is graded."),
      h("div", { class: "card" }, notes));
  }
  const noteCount = worked.length + failed.length;
  return h("section", { class: "report-section", "aria-labelledby": "setup-title" },
    h("h2", { id: "setup-title" }, "Feedback on your setup"),
    h("p", { class: "section-sub" }, "The AI reviewer's overall read of your setup, and what to change first."),
    h("div", { class: "card setup-summary" },
      h("p", { class: "setup-summary-text", "data-setup-summary": "" }, setup.summary),
      (setup.recommendations || []).length
        ? h("div", null,
          h("h3", { class: "setup-recs-title" }, "Recommended changes"),
          h("ol", { class: "setup-recs", "data-setup-recommendations": "" }, setup.recommendations.map((item) =>
            h("li", null, h("strong", null, item.title), h("p", null, item.detail)))))
        : null,
      noteCount
        ? h("details", { class: "disclosure setup-notes" },
          h("summary", null, h("span", { class: "disclosure-title" }, "Notes per task"), h("span", { class: "disclosure-hint" }, `${noteCount} ${noteCount === 1 ? "note" : "notes"}`)),
          h("div", { class: "disclosure-body" }, notes))
        : null));
}

function chartsSection(doc) {
  const charts = doc.charts || {};
  const tasks = doc.tasks || [];
  const items = [];
  const timeline = costTimeline(charts.cost_timeline || []);
  if (timeline) {
    items.push({ key: "timeline", label: "Cost over time", content: h("div", { class: "chart-card" }, h("p", { class: "chart-note" }, "Cumulative spend, per agent, at API list price."), timeline) });
  }
  const data = peers(doc);
  if (data) {
    const med = costMedian(doc);
    const passedTotal = sum(tasks, (t) => t.tests?.passed);
    items.push({ key: "quality", label: "Score vs cost", content: h("div", { class: "chart-card" }, h("p", { class: "chart-note" }, "Your total score and cost compared with everyone else in the session."), scatter({ you: data.you, peers: data.peers })) });
    items.push({ key: "median", label: "Cost vs median", content: h("div", { class: "chart-pair" },
      h("div", { class: "chart-card" }, h("p", { class: "chart-note" }, "Whole run, at API list price."), costVsMedian(data.you[0], med)),
      h("div", { class: "kv" },
        kv("Cost per passing test", passedTotal ? money(data.you[0] / passedTotal) : "—"),
        kv("Session median", med ? money(med) : "—"))) });
  }
  const mt = doc.multitask || {};
  const titles = Object.fromEntries(tasks.map((t) => [t.task_id, t.title || t.task_id]));
  const lanes = swimlanes(mt.lanes || [], { titles });
  items.push({ key: "multitask", label: "Multitasking", content: h("div", { class: "chart-card" },
    h("p", { class: "chart-note" }, "When your agents were active on each task. Shown for feedback; not scored."),
    lanes || h("p", { class: "muted" }, "The activity timeline appears once your session logs are analysed."),
    h("div", { class: "kv" },
      kv("Overlap", pct(mt.overlap)),
      kv("Idle gaps over 5 min", String(mt.idle_gaps ?? 0)),
      kv("Interrupt response time", mt.interrupt_latency_s === null || mt.interrupt_latency_s === undefined ? "—" : minutes(mt.interrupt_latency_s / 60)))) });
  return h("section", { class: "report-section", "aria-labelledby": "charts-title" },
    h("h2", { id: "charts-title" }, "Cost and context"),
    h("p", { class: "section-sub" }, "How your spend and working pattern compare with the rest of the session."),
    h("div", { class: "card" }, tabs(items, { label: "Cost and context charts", selected: state.tab, onSelect: (key) => { state.tab = key; } })));
}

function medianComparison(total, med) {
  const diff = total - med;
  const relation = Math.abs(diff) < 0.05 ? "level with" : `${fmtScore(Math.abs(diff))} ${diff > 0 ? "above" : "below"}`;
  return `${fmtScore(total)} points, ${relation} the session median of ${fmtScore(med)}`;
}

function lede(doc) {
  const parts = [];
  const med = scoreMedian(doc);
  const comparison = doc.total && med !== null ? medianComparison(doc.total, med) : null;
  if (doc.rank) {
    parts.push("You placed ", h("strong", null, doc.of ? `${ordinal(doc.rank)} of ${doc.of}` : ordinal(doc.rank)));
    parts.push(comparison ? ` with ${comparison}.` : ".");
  } else if (comparison) {
    parts.push(`You have ${comparison}. You are not ranked yet.`);
  } else {
    parts.push("You are not ranked yet.");
  }
  parts.push(doc.status === "final" ? " These scores are final." : " Scores can still change until the session closes.");
  return h("p", { class: "report-lede" }, parts);
}

function header(doc) {
  const share = h("button", { class: "btn btn-secondary btn-sm share-btn", type: "button" }, icon("share"), "Copy link");
  share.addEventListener("click", async () => {
    const ok = await copyText(window.location.href);
    toast(ok ? "Report link copied" : "Copy failed: copy the address bar instead", { tone: ok ? "" : "bad" });
  });
  return h("header", null,
    h("div", { class: "report-head" },
      h("div", { class: "report-who" },
        h("p", { class: "eyebrow" }, h("a", { href: `/s/${encodeURIComponent(doc.session?.code || "")}` }, doc.session?.title || doc.session?.code || "Session")),
        h("h1", null, doc.participant),
        h("div", { class: "report-meta" }, statusPill(doc.status || "live"), h("span", null, `${(doc.tasks || []).length} tasks`), share)),
      h("div", { class: "report-score" },
        h("div", { class: "score-big" },
          h("div", { class: "score-big-value" }, fmtScore(doc.total || 0), h("small", null, "/ 100")),
          h("div", { class: "score-big-rank" }, doc.rank ? `Rank ${doc.rank}${doc.of ? ` of ${doc.of}` : ""}` : "Not ranked yet")))),
    lede(doc));
}

function summary(doc) {
  const tasks = doc.tasks || [];
  const passed = sum(tasks, (t) => t.tests?.passed);
  const total = sum(tasks, (t) => t.tests?.total);
  const tokenTotal = sum(tasks, (t) => t.context?.total_tokens);
  const stat = (label, value) => h("div", { class: "stat" }, h("div", { class: "stat-label" }, label), h("div", { class: "stat-value num" }, value));
  return h("div", { class: "stat-row report-stats" },
    stat("Total cost", money(sum(tasks, (t) => t.cost_usd))),
    stat("Active time", minutes(sum(tasks, (t) => t.active_min))),
    stat("Hidden tests passed", total ? `${passed} / ${total}` : "—"),
    tokenTotal ? stat("Tokens", fmtTokens(tokenTotal)) : null);
}

function render() {
  const doc = state.doc;
  const tasks = doc.tasks || [];
  const graded = tasks.some((t) => hasScore(t) || t.adjusted);
  replace(root,
    header(doc),
    reportOwnerPanel(),
    graded ? takeawaysSection(doc) : null,
    summary(doc),
    graded ? null : h("div", { class: "card report-section" }, emptyState({ title: "Grading starts when you submit your first task", text: "This page fills in by itself as each stage finishes. There is no need to reload." })),
    h("section", { class: "report-section", "aria-labelledby": "tasks-title" },
      h("h2", { id: "tasks-title" }, "Tasks"),
      h("p", { class: "section-sub" }, "Open a task for the AI review findings, cost and context, and signals."),
      tasks.map(taskCard)),
    feedbackSection(tasks, doc.setup_summary),
    graded ? chartsSection(doc) : null);
  state.rendered = true;
}

function renderGone(deleted) {
  state.gone = true;
  replace(root, h("div", { class: "state state-page" },
    h("h1", { class: "state-title" }, deleted ? "This report was deleted" : "Page not found"),
    h("p", { class: "state-text" }, deleted ? "Its owner removed their data from agentmark." : "There is nothing at this address."),
    h("div", { class: "state-actions" }, h("a", { class: "btn btn-secondary", href: "/" }, "Go to the start page"))));
}

async function load() {
  if (state.gone) return;
  try {
    const record = await pb.collection("reports").getOne(slug, { requestKey: null });
    state.doc = record.doc || {};
    render();
  } catch (error) {
    if (error && error.status === 404) {
      renderGone(state.rendered);
      return;
    }
    throw error;
  }
}

const live = new LiveView({
  pb,
  load,
  onError: () => {
    if (!state.rendered) replace(root, errorState({ title: "Reconnecting…", text: "The server is not reachable right now. This page retries every few seconds." }));
  },
  subscribe: async () => {
    if (state.gone) return;
    await pb.collection("reports").subscribe(slug, (event) => {
      if (event.action === "delete" || event.record.deleted) {
        renderGone(true);
        return;
      }
      state.doc = event.record.doc || {};
      render();
    });
  },
});

live.start();
