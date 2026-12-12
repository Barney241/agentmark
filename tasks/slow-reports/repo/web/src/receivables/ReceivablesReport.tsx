import { useEffect, useMemo, useState } from "react";
import { fetchReceivables, type ReceivableRow } from "../api";
import { formatCount, formatDate, formatMoney, statusLabels } from "../format";
import { filterRows, sortRows, totalsOf } from "./filters";
import { sortOptions, statusFilterOptions, type SortOption, type StatusFilter } from "./options";

type LoadState = "loading" | "ready" | "failed";

export function ReceivablesReport({ account }: { account: string }) {
  const [rows, setRows] = useState<ReceivableRow[]>([]);
  const [loadState, setLoadState] = useState<LoadState>("loading");
  const [status, setStatus] = useState<StatusFilter>("all");
  const [search, setSearch] = useState("");
  const [sort, setSort] = useState<SortOption>("due_asc");

  useEffect(() => {
    const controller = new AbortController();
    setLoadState("loading");
    fetchReceivables(account, controller.signal)
      .then((loaded) => {
        setRows(loaded);
        setLoadState("ready");
      })
      .catch((error: unknown) => {
        if (!controller.signal.aborted) {
          console.error(error);
          setLoadState("failed");
        }
      });
    return () => controller.abort();
  }, [account]);

  const visibleRows = useMemo(() => sortRows(filterRows(rows, status, search), sort), [rows, status, search, sort]);
  const totals = useMemo(() => totalsOf(visibleRows), [visibleRows]);

  return (
    <section aria-labelledby="receivables-heading" className="report">
      <h1 id="receivables-heading">Receivables</h1>
      <div className="filters">
        <label>
          Status
          <select value={status} onChange={(event) => setStatus(event.target.value as StatusFilter)}>
            {statusFilterOptions.map((option) => (
              <option key={option.value} value={option.value}>
                {option.label}
              </option>
            ))}
          </select>
        </label>
        <label>
          Search
          <input
            type="search"
            value={search}
            placeholder="Customer or invoice number"
            onChange={(event) => setSearch(event.target.value)}
          />
        </label>
        <label>
          Sort by
          <select value={sort} onChange={(event) => setSort(event.target.value as SortOption)}>
            {sortOptions.map((option) => (
              <option key={option.value} value={option.value}>
                {option.label}
              </option>
            ))}
          </select>
        </label>
      </div>

      <p aria-live="polite" className="result-count">
        {formatCount(totals.count, "invoice")}
      </p>

      {loadState === "loading" && <p role="status">Loading receivables…</p>}
      {loadState === "failed" && <p role="alert">We could not load receivables. Please try again.</p>}

      <table aria-labelledby="receivables-heading">
        <thead>
          <tr>
            <th scope="col">Invoice</th>
            <th scope="col">Customer</th>
            <th scope="col">Due</th>
            <th scope="col">Status</th>
            <th scope="col" className="money">
              Amount
            </th>
            <th scope="col" className="money">
              Paid
            </th>
            <th scope="col" className="money">
              Outstanding
            </th>
          </tr>
        </thead>
        <tbody>
          {visibleRows.map((row) => (
            <tr key={row.invoiceId}>
              <td>{row.number}</td>
              <td>{row.customerName}</td>
              <td>{formatDate(row.dueAt)}</td>
              <td>
                <span className={`status status-${row.status}`}>{statusLabels[row.status]}</span>
              </td>
              <td className="money">{formatMoney(row.amountCents)}</td>
              <td className="money">{formatMoney(row.paidCents)}</td>
              <td className="money">{formatMoney(row.outstandingCents)}</td>
            </tr>
          ))}
          {loadState === "ready" && visibleRows.length === 0 && (
            <tr>
              <td colSpan={7}>No invoices match these filters.</td>
            </tr>
          )}
        </tbody>
        <tfoot>
          <tr>
            <th scope="row" colSpan={4}>
              Total
            </th>
            <td className="money">{formatMoney(totals.amountCents)}</td>
            <td className="money">{formatMoney(totals.paidCents)}</td>
            <td className="money">{formatMoney(totals.outstandingCents)}</td>
          </tr>
        </tfoot>
      </table>
    </section>
  );
}
