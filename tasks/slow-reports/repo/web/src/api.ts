export type ReceivableStatus = "open" | "partially_paid" | "overdue" | "paid";

export interface ReceivableRow {
  invoiceId: string;
  number: string;
  customerId: string;
  customerName: string;
  issuedAt: string;
  dueAt: string;
  status: ReceivableStatus;
  amountCents: number;
  paidCents: number;
  outstandingCents: number;
  creditCents: number;
}

export class ApiError extends Error {
  constructor(
    readonly status: number,
    message: string,
  ) {
    super(message);
    this.name = "ApiError";
  }
}

export const accountPath = (account: string) => `/api/accounts/${encodeURIComponent(account)}`;

export async function getJSON<T>(path: string, signal?: AbortSignal): Promise<T> {
  const response = await fetch(path, { signal, headers: { Accept: "application/json" } });
  if (!response.ok) {
    throw new ApiError(response.status, `GET ${path} failed with ${response.status}`);
  }
  return (await response.json()) as T;
}

export function fetchReceivables(account: string, signal?: AbortSignal): Promise<ReceivableRow[]> {
  return getJSON<ReceivableRow[]>(`${accountPath(account)}/receivables`, signal);
}
