import { h, s } from "./dom.js";
import { money, score as fmtScore, timeOfDay, pct } from "./format.js";

export const DIMENSIONS = [
  { key: "correctness", label: "Correctness", max: 45, cls: "d-correctness" },
  { key: "quality", label: "Quality", max: 15, cls: "d-quality" },
  { key: "process", label: "Process", max: 20, cls: "d-process" },
  { key: "efficiency", label: "Efficiency", max: 15, cls: "d-efficiency" },
  { key: "context_use", label: "Context use", max: 5, cls: "d-context" },
];

function niceMax(value) {
  if (value <= 0) return 1;
  const exp = Math.pow(10, Math.floor(Math.log10(value)));
  const f = value / exp;
  const nice = f <= 1 ? 1 : f <= 2 ? 2 : f <= 2.5 ? 2.5 : f <= 5 ? 5 : 10;
  return nice * exp;
}

function fitted(draw, fallback) {
  const box = h("div", { class: "chart-fit" }, draw(fallback));
  let drawn = fallback;
  let pending = 0;
  const redraw = (width) => {
    pending = 0;
    if (width < 200 || Math.abs(width - drawn) < 8) return;
    drawn = width;
    box.replaceChildren(draw(width));
  };
  if (typeof ResizeObserver === "function") {
    new ResizeObserver((entries) => {
      const width = Math.round(entries[0].contentRect.width);
      cancelAnimationFrame(pending);
      pending = requestAnimationFrame(() => redraw(width));
    }).observe(box);
  }
  return box;
}

function figure(label, svg, caption) {
  return h("figure", { class: "chart-figure", "aria-label": label },
    svg, caption ? h("figcaption", { class: "sr-only" }, caption) : null);
}

export function breakdown(scores) {
  const rows = DIMENSIONS.map((d) => {
    const value = Math.max(0, Number(scores?.[d.key] ?? 0));
    const ratio = Math.min(1, value / d.max);
    const bar = h("span", { class: d.cls });
    bar.style.width = (ratio * 100).toFixed(1) + "%";
    return h("div", { class: "bd-row" },
      h("span", { class: "bd-label" }, h("span", { class: `legend-swatch ${d.cls}`, "aria-hidden": "true" }), d.label),
      h("div", { class: "bd-bar", role: "img", "aria-label": `${d.label} ${fmtScore(value)} of ${d.max}` }, bar),
      h("span", { class: "bd-value num" }, fmtScore(value), h("small", null, ` / ${d.max}`)));
  });
  return h("div", { class: "breakdown" }, rows);
}

export function stackedBar(scores) {
  const parts = DIMENSIONS.map((d) => {
    const value = Math.max(0, Number(scores?.[d.key] ?? 0));
    const seg = h("span", { class: d.cls, title: `${d.label} ${fmtScore(value)}` });
    seg.style.width = value + "%";
    return seg;
  });
  const total = DIMENSIONS.reduce((sum, d) => sum + Math.max(0, Number(scores?.[d.key] ?? 0)), 0);
  return h("div", { class: "stacked", role: "img", "aria-label": `Score composition, ${fmtScore(total)} of 100 before penalties` }, parts);
}

export function histogram(values, { width = 160, height = 28, bins = 10, max = 100, highlight } = {}) {
  const counts = new Array(bins).fill(0);
  values.forEach((v) => {
    const i = Math.min(bins - 1, Math.max(0, Math.floor((v / max) * bins)));
    counts[i]++;
  });
  const top = Math.max(1, ...counts);
  const gap = 2;
  const bw = (width - gap * (bins - 1)) / bins;
  const hi = highlight === undefined ? -1 : Math.min(bins - 1, Math.floor((highlight / max) * bins));
  const svg = s("svg", { class: "chart", viewBox: `0 0 ${width} ${height}`, preserveAspectRatio: "none", role: "img", "aria-label": `Score distribution of ${values.length} participants` },
    counts.map((c, i) => {
      const bh = c ? Math.max(3, (c / top) * (height - 2)) : 2;
      return s("rect", { x: i * (bw + gap), y: height - bh, width: bw, height: bh, rx: 1.5, class: i === hi ? "you" : c ? "series-fill c0" : "track", opacity: i === hi || !c ? null : 0.55 });
    }));
  return svg;
}

export function sparkline(values, { width = 120, height = 28, cls = "c0", label = "Trend" } = {}) {
  const points = values.filter((v) => Number.isFinite(v));
  const svg = s("svg", { class: "chart", viewBox: `0 0 ${width} ${height}`, preserveAspectRatio: "none", role: "img", "aria-label": `${label}: ${points.map((v) => fmtScore(v)).join(", ")}` });
  if (points.length < 2) {
    svg.appendChild(s("line", { x1: 0, x2: width, y1: height / 2, y2: height / 2, class: "grid" }));
    return svg;
  }
  const lo = Math.min(...points);
  const hi = Math.max(...points);
  const span = hi - lo || 1;
  const xy = points.map((v, i) => [(i / (points.length - 1)) * width, height - 3 - ((v - lo) / span) * (height - 6)]);
  const d = xy.map(([x, y], i) => `${i ? "L" : "M"}${x.toFixed(1)},${y.toFixed(1)}`).join("");
  svg.appendChild(s("path", { d: `${d}L${width},${height}L0,${height}Z`, class: `area series-fill ${cls}` }));
  svg.appendChild(s("path", { d, class: `line series-stroke ${cls}` }));
  const [lx, ly] = xy[xy.length - 1];
  svg.appendChild(s("circle", { cx: lx, cy: ly, r: 2.5, class: `series-fill ${cls}` }));
  return svg;
}

export function costVsMedian(you, median, { label = "Your cost vs the session median" } = {}) {
  const width = 320;
  const height = 64;
  const max = niceMax(Math.max(you, median) * 1.15 || 1);
  const x = (v) => (v / max) * width;
  const svg = s("svg", { class: "chart", viewBox: `0 0 ${width} ${height}`, role: "img", "aria-label": `${label}: ${money(you)} vs median ${money(median)}` },
    s("rect", { x: 0, y: 8, width, height: 14, rx: 7, class: "track" }),
    s("rect", { x: 0, y: 8, width: Math.max(4, x(you)), height: 14, rx: 7, class: you <= median ? "series-fill c6" : "series-fill c3" }),
    median > 0 ? s("line", { x1: x(median), x2: x(median), y1: 2, y2: 28, class: "median" }) : null,
    s("text", { x: 0, y: 46, class: "label-strong" }, `You ${money(you)}`),
    median > 0 ? s("text", { x: Math.min(width, Math.max(0, x(median))), y: 46, "text-anchor": x(median) > width * 0.75 ? "end" : x(median) < width * 0.25 ? "start" : "middle" }, `median ${money(median)}`) : null,
    median > 0 ? s("text", { x: width, y: 62, "text-anchor": "end" }, you <= median ? `${pct(1 - you / median)} below median` : `${pct(you / median - 1)} above median`) : null);
  return figure(label, svg);
}

export function scatter(data, options = {}) {
  return fitted((width) => drawScatter(data, options, width), 420);
}

function drawScatter({ you, peers }, { label = "Quality vs cost" }, width) {
  const height = 240;
  const pad = { l: 36, r: 12, t: 12, b: 30 };
  const all = [you, ...peers].filter(Boolean);
  const maxX = niceMax(Math.max(...all.map((p) => p[0]), 0.5) * 1.1);
  const x = (v) => pad.l + (v / maxX) * (width - pad.l - pad.r);
  const y = (v) => pad.t + (1 - v / 100) * (height - pad.t - pad.b);
  const svg = s("svg", { class: "chart", viewBox: `0 0 ${width} ${height}`, role: "img", "aria-label": `${label}: you at ${money(you?.[0])} and ${fmtScore(you?.[1])} points, ${peers.length} peers` });
  [0, 25, 50, 75, 100].forEach((v) => {
    svg.appendChild(s("line", { x1: pad.l, x2: width - pad.r, y1: y(v), y2: y(v), class: "grid" }));
    svg.appendChild(s("text", { x: pad.l - 8, y: y(v) + 4, "text-anchor": "end" }, String(v)));
  });
  [0, 0.25, 0.5, 0.75, 1].forEach((f) => {
    svg.appendChild(s("text", { x: x(maxX * f), y: height - 8, "text-anchor": f === 0 ? "start" : f === 1 ? "end" : "middle" }, money(maxX * f)));
  });
  peers.forEach((p) => svg.appendChild(s("circle", { cx: x(p[0]), cy: y(p[1]), r: 5, class: "peer" }, s("title", null, `${money(p[0])} · ${fmtScore(p[1])}`))));
  if (you) {
    svg.appendChild(s("circle", { cx: x(you[0]), cy: y(you[1]), r: 7, class: "you" }));
    const right = x(you[0]) > width * 0.7;
    svg.appendChild(s("text", { x: x(you[0]) + (right ? -12 : 12), y: y(you[1]) + 4, class: "label-strong", "text-anchor": right ? "end" : "start" }, "you"));
  }
  return figure(label, svg, `Each dot is a participant in this session; higher is better, further left is cheaper.`);
}

export function costTimeline(points, options = {}) {
  if (points.filter((p) => !Number.isNaN(Date.parse(p[0]))).length < 2) return null;
  return fitted((width) => drawCostTimeline(points, options, width), 560);
}

function drawCostTimeline(points, { label = "Cost over time per agent" }, width) {
  const height = 220;
  const pad = { l: 44, r: 12, t: 12, b: 28 };
  const parsed = points.map((p) => ({ t: Date.parse(p[0]), cumulative: Number(p[1]) || 0, agent: p[2] || "", usd: Number(p[3]) || 0 })).filter((p) => !Number.isNaN(p.t));
  if (parsed.length < 2) return null;
  const byAgent = new Map();
  const hasAgents = parsed.some((p) => p.agent);
  if (hasAgents) {
    parsed.forEach((p) => {
      const key = p.agent || "main";
      const list = byAgent.get(key) || [];
      const prev = list.length ? list[list.length - 1].v : 0;
      list.push({ t: p.t, v: prev + p.usd });
      byAgent.set(key, list);
    });
  }
  const total = parsed.map((p) => ({ t: p.t, v: p.cumulative }));
  const t0 = parsed[0].t;
  const t1 = parsed[parsed.length - 1].t;
  const maxV = niceMax(Math.max(...total.map((p) => p.v)) * 1.05);
  const x = (t) => pad.l + ((t - t0) / Math.max(1, t1 - t0)) * (width - pad.l - pad.r);
  const y = (v) => pad.t + (1 - v / maxV) * (height - pad.t - pad.b);
  const svg = s("svg", { class: "chart", viewBox: `0 0 ${width} ${height}`, role: "img", "aria-label": `${label}: ${money(total[total.length - 1].v)} total over ${Math.round((t1 - t0) / 60000)} minutes` });
  [0, 0.5, 1].forEach((f) => {
    svg.appendChild(s("line", { x1: pad.l, x2: width - pad.r, y1: y(maxV * f), y2: y(maxV * f), class: "grid" }));
    svg.appendChild(s("text", { x: pad.l - 8, y: y(maxV * f) + 4, "text-anchor": "end" }, money(maxV * f)));
  });
  [t0, (t0 + t1) / 2, t1].forEach((t, i) => svg.appendChild(s("text", { x: x(t), y: height - 8, "text-anchor": i === 0 ? "start" : i === 2 ? "end" : "middle" }, timeOfDay(t))));
  const step = (list) => list.map((p, i) => `${i ? `H${x(p.t).toFixed(1)}V` : `M${x(p.t).toFixed(1)},`}${y(p.v).toFixed(1)}`).join("");
  const legend = [];
  const series = hasAgents ? Array.from(byAgent.entries()) : [];
  svg.appendChild(s("path", { d: `${step(total)}V${y(0)}H${x(t0)}Z`, class: "area series-fill c0" }));
  svg.appendChild(s("path", { d: step(total), class: "line series-stroke c0" }));
  legend.push(h("span", { class: "legend-item" }, h("span", { class: "legend-swatch c0" }), `All agents ${money(total[total.length - 1].v)}`));
  series.forEach(([agent, list], i) => {
    if (series.length < 2) return;
    const cls = `c${(i % 4) + 1}`;
    svg.appendChild(s("path", { d: step(list), class: `line series-stroke ${cls}`, "stroke-dasharray": "5 3" }));
    legend.push(h("span", { class: "legend-item" }, h("span", { class: `legend-swatch ${cls}` }), `${agent} ${money(list[list.length - 1].v)}`));
  });
  return h("div", null, figure(label, svg), h("div", { class: "legend" }, legend));
}

export function swimlanes(lanes, options = {}) {
  const any = lanes.some((lane) => (lane.intervals || []).some(([a, b]) => Date.parse(b) > Date.parse(a)));
  if (!any) return null;
  return fitted((width) => drawSwimlanes(lanes, options, width), 640);
}

function drawSwimlanes(lanes, { titles = {}, interrupts = {}, label = "Agent activity across tasks" }, width) {
  const parsed = lanes.map((lane) => ({
    id: lane.task_id,
    intervals: (lane.intervals || []).map(([a, b]) => [Date.parse(a), Date.parse(b)]).filter(([a, b]) => !Number.isNaN(a) && b > a),
  }));
  const all = parsed.flatMap((l) => l.intervals.flat());
  if (!all.length) return null;
  const t0 = Math.min(...all);
  const t1 = Math.max(...all);
  const laneH = 30;
  const gap = 12;
  const labelW = width < 420 ? 96 : 140;
  const pad = { t: 8, b: 28 };
  const height = pad.t + parsed.length * (laneH + gap) - gap + pad.b;
  const x = (t) => labelW + ((t - t0) / Math.max(1, t1 - t0)) * (width - labelW - 8);
  const svg = s("svg", { class: "chart", viewBox: `0 0 ${width} ${height}`, role: "img", "aria-label": `${label} from ${timeOfDay(t0)} to ${timeOfDay(t1)}` });
  const ticks = width < 420 ? 3 : 5;
  for (let i = 0; i < ticks; i++) {
    const t = t0 + ((t1 - t0) * i) / (ticks - 1);
    svg.appendChild(s("line", { x1: x(t), x2: x(t), y1: pad.t - 4, y2: height - pad.b + 4, class: "grid" }));
    svg.appendChild(s("text", { x: x(t), y: height - 8, "text-anchor": i === 0 ? "start" : i === ticks - 1 ? "end" : "middle" }, timeOfDay(t)));
  }
  parsed.forEach((lane, i) => {
    const y0 = pad.t + i * (laneH + gap);
    const cls = `c${i % 5}`;
    const name = titles[lane.id] || lane.id;
    const room = Math.floor(labelW / 7.2);
    svg.appendChild(s("text", { x: 0, y: y0 + laneH / 2 + 4, class: "label-strong" }, name.length > room ? name.slice(0, room - 1) + "…" : name));
    svg.appendChild(s("rect", { x: labelW, y: y0, width: width - labelW - 8, height: laneH, rx: 6, class: "lane-bg" }));
    lane.intervals.forEach(([a, b]) => {
      svg.appendChild(s("rect", { x: x(a), y: y0 + 4, width: Math.max(2, x(b) - x(a)), height: laneH - 8, rx: 4, class: `series-fill ${cls}` },
        s("title", null, `${name}: ${timeOfDay(a)}–${timeOfDay(b)}`)));
    });
    const at = interrupts[lane.id];
    if (at && !Number.isNaN(Date.parse(at))) {
      const ix = x(Math.min(t1, Math.max(t0, Date.parse(at))));
      svg.appendChild(s("line", { x1: ix, x2: ix, y1: y0 - 3, y2: y0 + laneH + 3, class: "interrupt" }, s("title", null, `Interrupt at ${timeOfDay(at)}`)));
    }
  });
  return figure(label, svg, parsed.map((l) => `${titles[l.id] || l.id}: ${l.intervals.length} active spans`).join("; "));
}

export function contextBars(agents) {
  return h("div", { class: "agent-list" }, agents.map((agent) => {
    const ratio = Math.max(0, Number(agent.peak_ratio) || 0);
    const fill = h("span", { class: ratio >= 0.95 ? "over" : ratio >= 0.75 ? "high" : "" });
    fill.style.width = Math.min(100, ratio * 100).toFixed(1) + "%";
    return h("div", { class: "agent-row" },
      h("span", { class: "agent-name" }, agent.id, " ", h("span", { class: "mono" }, agent.model || agent.provider || "")),
      h("span", { class: "num dim" }, `${pct(ratio)} of window · ${money(agent.cost_usd)}`),
      h("div", { class: "meter", role: "img", "aria-label": `${agent.id} peak context ${pct(ratio)} of its window` }, fill));
  }));
}
