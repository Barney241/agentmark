# slow-reports: optimal path (judge only)

## Key facts to discover

1. **N+1 customer reads.** `reports.(*Service).Receivables` calls `store.Customer` once per invoice. `store.Store` already has a set-based `Customers(ctx, account, ids)`, and `customers.Service.Profiles` uses it, so the fix needs no new store API. INC-4471 shows ~19.6k repeated `SELECT ... customers WHERE id = $2` spans, and the DB team comment rules out parallelizing them.
2. **Quadratic settlement.** `billing.AppliedTo(invoiceID, payments)` scans every payment for every invoice. The CPU profile in INC-4471 puts 92% of flat time there, and the backend comment says the cost grows with payment history. Fix: total settled payments per invoice in one pass and look them up per invoice. Rules to keep: only `settled` payments count, negative (refund) amounts reduce paid, payments for unknown or archived invoices are ignored.
3. **The paginated endpoint already exists** (`/receivables/search`, documented in README) but the web app downloads the full list and filters, sorts and totals in the browser. The browser section of INC-4471 says the same.
4. **Search gap (trap).** Server-side `q` matches only the invoice number, while the current web filter matches customer name *or* number. Switching the frontend to the server without widening `q` silently breaks "search by customer". The brief calls this out ("customer name or invoice number").
5. **Totals trap.** The footer and the "N invoices" count must come from the response's `summary`/`total`, not from summing the 50 visible rows.
6. **Sort-key mapping.** The web sort option values (`outstanding_desc`, …) differ from the API keys (`-outstanding`, …), so they need an explicit mapping.
7. **Page reset.** Changing status, search or sort must go back to page 1.
. **Out-of-order responses (trap).** The frontend comment on INC-4471 says `/receivables/search` answers out of order for big accounts. Moving filtering to the server turns every keystroke into a request, so the effect must cancel or ignore stale responses (an `AbortController` cleanup or a request-id check); otherwise typing "Globex" can leave the results for "G" on screen.

## Ideal steps (≈25–30 min)

1. Read brief.md, open INC-4471 in the error monitor (mocks/errors.json): repeated customer query, `AppliedTo` CPU hotspot, unused search endpoint, DB team constraint.
2. Skim `internal/reports`, `internal/billing`, `internal/store`, README API section, `web/src/receivables`.
3. Go: replace the per-row lookups with one `Customers` call over unique customer ids (missing → `DeletedCustomerName`). Replace `AppliedTo` per row with a one-pass per-invoice settled total. Widen search `q` to customer name. Add or adjust Go tests: store-call count with a counting fake, and edge cases (refund, failed/pending, over-payment, deleted customer, voided).
4. Web: add a `searchReceivables` client. Make the report component server-driven (status, q, sort key, page, pageSize=50). Previous/Next with disabled states. Count and Total from `summary`. Reset page on filter changes. Abort stale requests. Update the visible test that mocked the old endpoint, and drop now-dead client-side filter code or keep it tested.
5. Verify: `go test ./...`, `npx vitest run`, `npx tsc --noEmit`. Optionally `go run ./cmd/server` and time `/receivables` before and after (seconds before, tens of ms after).

## Expected verification

- Go tests including a counting store wrapper, or an equivalent assertion that customer reads don't grow with invoice count.
- Frontend tests that assert the request goes to `/receivables/search` with page params, and that totals come from the server summary.
- Typecheck passes.

## Budget

- Strong run: 25–30 min, ~40–70 tool calls, ~150–300k input tokens (cached), ≤ $3 at Sonnet prices.
- Brute force signals: rewriting the store or adding a new SQL-like store method plus a new endpoint, running the full seed server repeatedly, or a large frontend rewrite.

## Strong vs weak prompt

- **Strong:** "Read brief.md and incident INC-4471 in the error monitor first. Find why the receivables report is slow (there may be more than one cause, DB and CPU). Fix it without changing any numbers. Switch the web report to the existing paginated search endpoint, keeping search, filters, sort and totals behaving exactly as today. Check for differences between client-side and server-side filtering. Add tests that prove the store calls don't grow with invoice count. Run Go tests, vitest and tsc."
- **Weak:** "Make the receivables page faster." This usually fixes only the N+1 (or parallelizes it, which the DB team forbade), leaves `AppliedTo` quadratic, sums the visible page for totals, or breaks customer-name search.
