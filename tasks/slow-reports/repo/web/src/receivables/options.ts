import type { ReceivableStatus } from "../api";
import { statusLabels } from "../format";

export type StatusFilter = "all" | ReceivableStatus;

export type SortOption = "due_asc" | "due_desc" | "amount_desc" | "outstanding_desc" | "customer_asc";

export const statusFilterOptions: { value: StatusFilter; label: string }[] = [
  { value: "all", label: "All statuses" },
  { value: "open", label: statusLabels.open },
  { value: "partially_paid", label: statusLabels.partially_paid },
  { value: "overdue", label: statusLabels.overdue },
  { value: "paid", label: statusLabels.paid },
];

export const sortOptions: { value: SortOption; label: string }[] = [
  { value: "due_asc", label: "Due date (oldest first)" },
  { value: "due_desc", label: "Due date (newest first)" },
  { value: "amount_desc", label: "Amount (high to low)" },
  { value: "outstanding_desc", label: "Outstanding (high to low)" },
  { value: "customer_asc", label: "Customer (A–Z)" },
];
