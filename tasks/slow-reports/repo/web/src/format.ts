import type { ReceivableStatus } from "./api";

const currency = new Intl.NumberFormat("en-US", { style: "currency", currency: "USD" });
const dateFormat = new Intl.DateTimeFormat("en-US", { dateStyle: "medium", timeZone: "UTC" });

export const formatMoney = (cents: number) => currency.format(cents / 100);

export const formatDate = (isoDate: string) => (isoDate ? dateFormat.format(new Date(`${isoDate}T00:00:00Z`)) : "—");

export const statusLabels: Record<ReceivableStatus, string> = {
  open: "Open",
  partially_paid: "Partially paid",
  overdue: "Overdue",
  paid: "Paid",
};

export const formatCount = (count: number, noun: string) => `${count} ${noun}${count === 1 ? "" : "s"}`;
