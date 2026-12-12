import { describe, expect, it } from "vitest";
import type { ReceivableRow } from "../api";
import { filterRows, sortRows, totalsOf } from "./filters";

const row = (overrides: Partial<ReceivableRow>): ReceivableRow => ({
  invoiceId: "inv_1",
  number: "INV-0001",
  customerId: "cus_1",
  customerName: "Globex Supply",
  issuedAt: "2026-01-01",
  dueAt: "2026-02-01",
  status: "open",
  amountCents: 10_000,
  paidCents: 0,
  outstandingCents: 10_000,
  creditCents: 0,
  ...overrides,
});

const rows = [
  row({ invoiceId: "a", number: "INV-0001", customerName: "Globex Supply", dueAt: "2026-02-01", status: "overdue" }),
  row({ invoiceId: "b", number: "INV-0002", customerName: "Acme Wholesale", dueAt: "2026-01-15", outstandingCents: 4_000 }),
  row({ invoiceId: "c", number: "INV-0003", customerName: "Initech Logistics", dueAt: "2026-03-01", status: "paid", outstandingCents: 0 }),
];

describe("filterRows", () => {
  it("matches the customer name or the invoice number, ignoring case", () => {
    expect(filterRows(rows, "all", "acme").map((r) => r.invoiceId)).toEqual(["b"]);
    expect(filterRows(rows, "all", "inv-0003").map((r) => r.invoiceId)).toEqual(["c"]);
  });

  it("filters by status", () => {
    expect(filterRows(rows, "overdue", "").map((r) => r.invoiceId)).toEqual(["a"]);
  });
});

describe("sortRows", () => {
  it("sorts by outstanding balance, largest first", () => {
    expect(sortRows(rows, "outstanding_desc").map((r) => r.invoiceId)).toEqual(["a", "b", "c"]);
  });
});

describe("totalsOf", () => {
  it("adds up every row", () => {
    expect(totalsOf(rows)).toEqual({ count: 3, amountCents: 30_000, paidCents: 0, outstandingCents: 14_000 });
  });
});
