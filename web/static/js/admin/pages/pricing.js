import { h, icon } from "../../lib/dom.js";
import { emptyState } from "../../lib/ui.js";
import { initAdmin, get, post, patch, listOf, card, table, field, input, button, busy, notify, errorMessage, dialog } from "../admin.js";

const page = initAdmin();
const view = { query: "", open: null };
const RATES = [
  ["input", "Input"],
  ["output", "Output"],
  ["cache_write_5m", "Cache write 5m"],
  ["cache_write_1h", "Cache write 1h"],
  ["cache_read", "Cache read"],
];

function rateInput(price, key, label) {
  return input({ type: "number", min: 0, step: "0.01", value: price[key] ?? 0, class: "input input-sm input-num", "aria-label": `${label} for ${price.model}`, inputmode: "decimal", dataset: { key } });
}

function priceRow(price, reload) {
  const inputs = RATES.map(([key, label]) => rateInput(price, key, label));
  const save = button("Save", { size: "sm", onClick: async (ev) => {
    const body = Object.fromEntries(inputs.map((i) => [i.dataset.key, Number(i.value)]));
    await busy(ev.currentTarget, async () => {
      try {
        const res = await patch(`/prices/${price.id}`, body);
        notify(`${price.model} saved. ${res.affected ?? 0} task${res.affected === 1 ? "" : "s"} use it: recompute to apply.`);
        reload();
      } catch (err) {
        notify(errorMessage(err), "bad");
      }
    });
  } });
  return { price, inputs, save };
}

function addPrice(reload) {
  const model = input({ mono: true, required: true, placeholder: "claude-sonnet-5-5" });
  const provider = input({ placeholder: "anthropic" });
  const rates = RATES.map(([key, label]) => [key, input({ type: "number", min: 0, step: "0.01", value: 0, inputmode: "decimal" }), label]);
  dialog({
    title: "Add a model price",
    confirmLabel: "Add price",
    body: h("div", { class: "form" }, h("div", { class: "form-grid" }, field("Model", model), field("Provider", provider)),
      h("p", { class: "field-hint" }, "USD per million tokens."),
      h("div", { class: "form-grid" }, rates.map(([, el, label]) => field(label, el)))),
    validate: () => model.value.trim().length > 0,
    submit: () => post("/prices", { model: model.value.trim(), provider: provider.value.trim(), ...Object.fromEntries(rates.map(([key, el]) => [key, Number(el.value)])) }),
  }).then((res) => {
    if (res) {
      notify("Price added");
      reload();
    }
  });
}

async function recompute(ev) {
  await busy(ev.currentTarget, async () => {
    try {
      const res = await post("/prices/recompute", {});
      notify(`Recompute queued for ${res.queued ?? 0} of ${res.affected ?? 0} tasks`);
    } catch (err) {
      notify(errorMessage(err), "bad");
    }
  });
}

function priceColumns() {
  return [
    { label: "Model", render: (r) => h("div", { class: "cell-main" }, h("span", { class: "mono" }, r.price.model), h("span", { class: "muted small" }, r.price.origin === "admin" ? "edited" : "seed")) },
    ...RATES.map(([, label], i) => ({ label, num: true, render: (r) => r.inputs[i] })),
    { label: "", render: (r) => r.save },
  ];
}

function groupByProvider(rows) {
  const groups = new Map();
  for (const row of rows) {
    const name = row.price.provider || "other";
    if (!groups.has(name)) groups.set(name, []);
    groups.get(name).push(row);
  }
  return [...groups.entries()].sort(([a], [b]) => a.localeCompare(b));
}

function providerGroup(name, rows) {
  const edited = rows.filter((r) => r.price.origin === "admin").length;
  const group = h("details", { class: "disclosure price-group", open: view.open.has(name) },
    h("summary", null,
      h("span", { class: "disclosure-title" }, name),
      h("span", { class: "disclosure-hint" }, [`${rows.length} model${rows.length === 1 ? "" : "s"}`, edited ? `${edited} edited` : null].filter(Boolean).join(" · "))),
    h("div", { class: "disclosure-body" }, table({ caption: `${name} model prices`, rows, columns: priceColumns() })));
  group.addEventListener("toggle", () => {
    if (view.query) return;
    if (group.open) view.open.add(name);
    else view.open.delete(name);
  });
  return { name, rows, group };
}

function applyFilter(groups, query, counter, total) {
  const q = query.trim().toLowerCase();
  let shown = 0;
  groups.forEach((g) => {
    let matches = 0;
    for (const r of g.rows) {
      const hit = !q || r.price.model.toLowerCase().includes(q) || g.name.toLowerCase().includes(q);
      r.inputs[0].closest("tr").hidden = !hit;
      if (hit) matches++;
    }
    shown += matches;
    g.group.hidden = matches === 0;
    g.group.open = q ? matches > 0 : view.open.has(g.name);
  });
  counter.textContent = q ? `${shown} of ${total} models` : `${total} models`;
}

function pricesCard(prices, reload) {
  const rows = prices.map((p) => priceRow(p, reload));
  if (!rows.length) {
    return card("Model prices", emptyState({ title: "No prices", text: "Add a price row so costs can be computed." }),
      h("div", { class: "toolbar" }, button("Add price", { icon: "plus", onClick: () => addPrice(reload) })));
  }
  const grouped = groupByProvider(rows);
  if (!view.open) view.open = new Set(grouped.slice(0, 1).map(([name]) => name));
  const groups = grouped.map(([name, list]) => providerGroup(name, list));
  const counter = h("span", { class: "toolbar-end muted small", "aria-live": "polite" }, `${prices.length} models`);
  const search = input({ type: "search", placeholder: "Filter models", "aria-label": "Filter models", class: "input input-sm toolbar-search" });
  search.value = view.query;
  search.addEventListener("input", () => {
    view.query = search.value;
    applyFilter(groups, search.value, counter, prices.length);
  });
  if (view.query) applyFilter(groups, view.query, counter, prices.length);
  return card("Model prices",
    h("p", { class: "card-sub" }, "USD per million tokens. The default row prices any model without its own row. Edits only change new costs until you recompute."),
    h("div", { class: "toolbar" }, search, button("Add price", { icon: "plus", onClick: () => addPrice(reload) }), button("Recompute all costs", { onClick: recompute }), counter),
    h("div", { class: "price-groups" }, groups.map((g) => g.group)));
}

function judgeCard(settings, reload) {
  const f = {
    judge_model: input({ mono: true, value: settings.judge_model, placeholder: "claude-sonnet-5-5" }),
    judge_confirm_model: input({ mono: true, value: settings.judge_confirm_model, placeholder: "Same as judge" }),
    judge_temperature: input({ type: "number", min: 0, max: 1, step: "0.1", value: typeof settings.judge_temperature === "number" ? settings.judge_temperature : "", placeholder: "Provider default", inputmode: "decimal" }),
    workers_tests: input({ type: "number", min: 1, max: 32, value: settings.workers_tests, inputmode: "numeric" }),
    workers_judge: input({ type: "number", min: 1, max: 32, value: settings.workers_judge, inputmode: "numeric" }),
  };
  const save = button("Save settings", { kind: "primary", type: "submit" });
  const form = h("form", { class: "form", novalidate: true },
    h("div", { class: "form-grid" },
      field("Judge model", f.judge_model, "Sessions can override this."),
      field("Confirmation model", f.judge_confirm_model, "Second opinion before an injection is confirmed."),
      field("Temperature", f.judge_temperature),
      h("div"),
      field("Test workers", f.workers_tests, "Parallel Docker test runs."),
      field("Judge workers", f.workers_judge, "Parallel judge calls.")),
    h("div", { class: "form-actions" }, save));
  form.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const body = {
      judge_model: f.judge_model.value.trim(),
      judge_confirm_model: f.judge_confirm_model.value.trim(),
      judge_temperature: f.judge_temperature.value === "" ? null : Number(f.judge_temperature.value),
      workers_tests: Number(f.workers_tests.value),
      workers_judge: Number(f.workers_judge.value),
    };
    await busy(save, async () => {
      try {
        await patch("/settings", body);
        notify("Settings saved");
        reload();
      } catch (err) {
        notify(errorMessage(err), "bad");
      }
    });
  });
  return card("Judge and workers", form);
}

async function load() {
  try {
    const [prices, settings] = await Promise.all([get("/prices").then((d) => listOf(d, "prices")), get("/settings").catch((err) => ({ error: err }))]);
    page.render(h("div", { class: "stack-4" },
      settings.error ? card("Judge and workers", h("p", { class: "muted" }, icon("info"), " ", errorMessage(settings.error))) : judgeCard(settings, load),
      pricesCard(prices, load)));
  } catch (err) {
    page.fail(err, load);
  }
}

load();
