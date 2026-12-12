import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { ReceivablesReport } from "../receivables/ReceivablesReport";

type Status = "open" | "partially_paid" | "overdue" | "paid";

interface MockRow {
  invoiceId: string;
  number: string;
  customerId: string;
  customerName: string;
  issuedAt: string;
  dueAt: string;
  status: Status;
  amountCents: number;
  paidCents: number;
  outstandingCents: number;
  creditCents: number;
}

const customers = ["Acme Wholesale", "Globex Supply", "Initech Logistics", "Umbrella Foods", "Vandelay Imports"];
const statuses: Status[] = ["open", "partially_paid", "overdue", "paid"];

const isoDay = (offset: number) => new Date(Date.UTC(2026, 0, 1 + offset)).toISOString().slice(0, 10);

const dataset: MockRow[] = Array.from({ length: 120 }, (_, index) => {
  const amountCents = 10_000 + ((index * 7_919) % 90_000);
  const status = statuses[index % statuses.length];
  const paidCents = status === "paid" ? amountCents : status === "open" ? 0 : Math.floor(amountCents / 3);
  return {
    invoiceId: `inv_${index}`,
    number: `INV-${1000 + index}`,
    customerId: `cus_${index % customers.length}`,
    customerName: customers[index % customers.length],
    issuedAt: isoDay(((index * 7) % 120) - 30),
    dueAt: isoDay((index * 7) % 120),
    status,
    amountCents,
    paidCents,
    outstandingCents: amountCents - paidCents,
    creditCents: 0,
  };
});

const byDue = (a: MockRow, b: MockRow) => a.dueAt.localeCompare(b.dueAt) || a.number.localeCompare(b.number);

const serverSorts: Record<string, (a: MockRow, b: MockRow) => number> = {
  due: byDue,
  "-due": (a, b) => b.dueAt.localeCompare(a.dueAt) || byDue(a, b),
  amount: (a, b) => a.amountCents - b.amountCents || byDue(a, b),
  "-amount": (a, b) => b.amountCents - a.amountCents || byDue(a, b),
  outstanding: (a, b) => a.outstandingCents - b.outstandingCents || byDue(a, b),
  "-outstanding": (a, b) => b.outstandingCents - a.outstandingCents || byDue(a, b),
  customer: (a, b) => (a.customerName < b.customerName ? -1 : a.customerName > b.customerName ? 1 : byDue(a, b)),
};

interface SearchParams {
  status: string;
  q: string;
  sort: string;
  page: number;
  pageSize: number;
}

const readParams = (url: URL): SearchParams => ({
  status: url.searchParams.get("status") || "all",
  q: (url.searchParams.get("q") ?? "").trim().toLowerCase(),
  sort: url.searchParams.get("sort") || "due",
  page: Number(url.searchParams.get("page") || "1"),
  pageSize: Number(url.searchParams.get("pageSize") || "50"),
});

function matching(params: SearchParams): MockRow[] {
  return dataset
    .filter((row) => params.status === "all" || row.status === params.status)
    .filter((row) => !params.q || row.customerName.toLowerCase().includes(params.q) || row.number.toLowerCase().includes(params.q))
    .sort(serverSorts[params.sort] ?? byDue);
}

function searchResponse(params: SearchParams) {
  const rows = matching(params);
  const start = (params.page - 1) * params.pageSize;
  return {
    rows: rows.slice(start, start + params.pageSize),
    page: params.page,
    pageSize: params.pageSize,
    total: rows.length,
    summary: {
      count: rows.length,
      amountCents: rows.reduce((sum, row) => sum + row.amountCents, 0),
      paidCents: rows.reduce((sum, row) => sum + row.paidCents, 0),
      outstandingCents: rows.reduce((sum, row) => sum + row.outstandingCents, 0),
    },
  };
}

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });

let requests: URL[] = [];
let searchDelayMs: (params: SearchParams) => number = () => 0;

const isSearch = (url: URL) => url.pathname === "/api/accounts/acme-wholesale/receivables/search";
const isLegacy = (url: URL) => url.pathname === "/api/accounts/acme-wholesale/receivables";
const searchRequests = () => requests.filter(isSearch);
const lastSearch = () => {
  const searches = searchRequests();
  return searches.length ? readParams(searches[searches.length - 1]) : undefined;
};

function respondAfter(delayMs: number, respond: () => Response, signal?: AbortSignal | null): Promise<Response> {
  if (signal?.aborted) {
    return Promise.reject(new DOMException("The operation was aborted.", "AbortError"));
  }
  if (delayMs <= 0) {
    return Promise.resolve(respond());
  }
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => resolve(respond()), delayMs);
    signal?.addEventListener("abort", () => {
      clearTimeout(timer);
      reject(new DOMException("The operation was aborted.", "AbortError"));
    });
  });
}

function installServer() {
  requests = [];
  searchDelayMs = () => 0;
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const raw = typeof input === "string" ? input : input instanceof URL ? input.href : input.url;
      const url = new URL(raw, "http://localhost");
      requests.push(url);
      if (isSearch(url)) {
        const params = readParams(url);
        const signal = init?.signal ?? (input instanceof Request ? input.signal : undefined);
        return respondAfter(searchDelayMs(params), () => json(searchResponse(params)), signal);
      }
      if (isLegacy(url)) {
        return json([...dataset].sort(byDue));
      }
      return json({ error: "not found" }, 404);
    }),
  );
}

const money = (cents: number) => new Intl.NumberFormat("en-US", { style: "currency", currency: "USD" }).format(cents / 100);

const invoiceRows = () => screen.queryAllByRole("row").filter((row) => /INV-\d{4}/.test(row.textContent ?? ""));
const totalRow = () => screen.getAllByRole("row").find((row) => /^\s*Total/i.test(row.textContent ?? ""));
const statusSelect = () => screen.getByRole("combobox", { name: /^status/i });
const sortSelect = () => screen.getByRole("combobox", { name: /^sort/i });
const searchBox = () => screen.getByRole("searchbox", { name: /^search/i });
const nextButton = () => screen.getAllByRole("button", { name: /next/i })[0];
const previousButton = () => screen.getAllByRole("button", { name: /previous/i })[0];
const isDisabled = (element: HTMLElement) => element.hasAttribute("disabled") || element.getAttribute("aria-disabled") === "true";

async function renderFirstPage() {
  render(<ReceivablesReport account="acme-wholesale" />);
  await waitFor(() => expect(invoiceRows().length).toBeGreaterThan(0));
}

async function expectPageShows(params: Partial<SearchParams>) {
  const expected = { ...readParams(new URL("http://localhost/")), ...params };
  const wantNumbers = searchResponse(expected).rows.map((row) => row.number);
  await waitFor(() => {
    const shown = invoiceRows().map((row) => row.textContent?.match(/INV-\d{4}/)?.[0]);
    expect(shown).toEqual(wantNumbers);
  });
}

beforeEach(() => {
  installServer();
});

describe("receivables report on large accounts", () => {
  it("loads one page of 50 invoices from the paginated endpoint instead of the full list", async () => {
    await renderFirstPage();
    await expectPageShows({});
    expect(requests.some(isLegacy)).toBe(false);
    expect(lastSearch()).toMatchObject({ page: 1, pageSize: 50 });
  });

  it("shows the count and totals of every matching invoice, not only the visible page", async () => {
    await renderFirstPage();
    const summary = searchResponse(readParams(new URL("http://localhost/"))).summary;
    await waitFor(() => expect(screen.getAllByText(/120 invoices/).length).toBeGreaterThan(0));
    const footer = totalRow();
    expect(footer).toBeDefined();
    const footerText = footer?.textContent ?? "";
    expect(footerText).toContain(money(summary.amountCents));
    expect(footerText).toContain(money(summary.paidCents));
    expect(footerText).toContain(money(summary.outstandingCents));
  });

  it("moves between pages with Next and Previous", async () => {
    const user = userEvent.setup();
    await renderFirstPage();
    await expectPageShows({});
    expect(isDisabled(previousButton())).toBe(true);
    await user.click(nextButton());
    await expectPageShows({ page: 2 });
    await user.click(nextButton());
    await expectPageShows({ page: 3 });
    expect(invoiceRows()).toHaveLength(20);
    expect(isDisabled(nextButton())).toBe(true);
    await user.click(previousButton());
    await expectPageShows({ page: 2 });
    expect(requests.some(isLegacy)).toBe(false);
  });

  it("filters by status on the server and starts again from the first page", async () => {
    const user = userEvent.setup();
    await renderFirstPage();
    await user.click(nextButton());
    await expectPageShows({ page: 2 });
    await user.selectOptions(statusSelect(), "overdue");
    await expectPageShows({ status: "overdue" });
    expect(lastSearch()).toMatchObject({ status: "overdue", page: 1 });
    await waitFor(() => expect(screen.getByText(/30 invoices/)).toBeInTheDocument());
    for (const row of invoiceRows()) {
      expect(within(row).getByText("Overdue")).toBeInTheDocument();
    }
  });

  it("searches by customer name on the server", async () => {
    const user = userEvent.setup();
    await renderFirstPage();
    await user.type(searchBox(), "Globex");
    await expectPageShows({ q: "globex" });
    expect(lastSearch()).toMatchObject({ q: "globex", page: 1 });
    expect(invoiceRows().every((row) => row.textContent?.includes("Globex Supply"))).toBe(true);
  });

  it("shows the results for what is in the search box even when older searches answer last", async () => {
    searchDelayMs = (params) => (params.q && params.q !== "globex" ? 300 - params.q.length * 40 : 0);
    const user = userEvent.setup();
    await renderFirstPage();
    await user.type(searchBox(), "Globex");
    await expectPageShows({ q: "globex" });
    await new Promise((resolve) => setTimeout(resolve, 400));
    await expectPageShows({ q: "globex" });
    expect(invoiceRows().every((row) => row.textContent?.includes("Globex Supply"))).toBe(true);
    await waitFor(() => expect(screen.getAllByText(/24 invoices/).length).toBeGreaterThan(0));
  });

  it("sorts on the server using the existing sort choices", async () => {
    const user = userEvent.setup();
    await renderFirstPage();
    const choices: [string, string][] = [
      ["Outstanding (high to low)", "-outstanding"],
      ["Amount (high to low)", "-amount"],
      ["Due date (newest first)", "-due"],
      ["Customer (A–Z)", "customer"],
      ["Due date (oldest first)", "due"],
    ];
    for (const [label, key] of choices) {
      await user.selectOptions(sortSelect(), screen.getByRole("option", { name: label }));
      await expectPageShows({ sort: key });
      expect(lastSearch()?.sort).toBe(key);
    }
  });

  it("still tells the user when the report cannot be loaded", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => json({ error: "boom" }, 500)));
    vi.spyOn(console, "error").mockImplementation(() => {});
    render(<ReceivablesReport account="acme-wholesale" />);
    expect(await screen.findByRole("alert")).toHaveTextContent(/could not load/i);
  });

  it("keeps the status, search and sort controls", async () => {
    await renderFirstPage();
    expect(statusSelect()).toBeInTheDocument();
    expect(searchBox()).toBeInTheDocument();
    expect(sortSelect()).toBeInTheDocument();
    expect(within(statusSelect()).getAllByRole("option").map((option) => option.textContent)).toEqual([
      "All statuses",
      "Open",
      "Partially paid",
      "Overdue",
      "Paid",
    ]);
  });
});
