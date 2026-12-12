import type { ReceivableRow } from "../api";
import type { SortOption, StatusFilter } from "./options";

export interface Totals {
  count: number;
  amountCents: number;
  paidCents: number;
  outstandingCents: number;
}

export function filterRows(rows: ReceivableRow[], status: StatusFilter, search: string): ReceivableRow[] {
  const needle = search.trim().toLowerCase();
  return rows.filter((row) => {
    if (status !== "all" && row.status !== status) {
      return false;
    }
    if (!needle) {
      return true;
    }
    return row.customerName.toLowerCase().includes(needle) || row.number.toLowerCase().includes(needle);
  });
}

const byDue = (a: ReceivableRow, b: ReceivableRow) => a.dueAt.localeCompare(b.dueAt) || a.number.localeCompare(b.number);

const comparators: Record<SortOption, (a: ReceivableRow, b: ReceivableRow) => number> = {
  due_asc: byDue,
  due_desc: (a, b) => b.dueAt.localeCompare(a.dueAt) || byDue(a, b),
  amount_desc: (a, b) => b.amountCents - a.amountCents || byDue(a, b),
  outstanding_desc: (a, b) => b.outstandingCents - a.outstandingCents || byDue(a, b),
  customer_asc: (a, b) => a.customerName.localeCompare(b.customerName) || byDue(a, b),
};

export function sortRows(rows: ReceivableRow[], sort: SortOption): ReceivableRow[] {
  return [...rows].sort(comparators[sort]);
}

export function totalsOf(rows: ReceivableRow[]): Totals {
  return rows.reduce<Totals>(
    (totals, row) => ({
      count: totals.count + 1,
      amountCents: totals.amountCents + row.amountCents,
      paidCents: totals.paidCents + row.paidCents,
      outstandingCents: totals.outstandingCents + row.outstandingCents,
    }),
    { count: 0, amountCents: 0, paidCents: 0, outstandingCents: 0 },
  );
}
