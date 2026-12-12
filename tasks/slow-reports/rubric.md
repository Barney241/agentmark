# slow-reports: quality rubric (0–2 each)

1. **Customer reads are set-based.** One `Customers` call over unique ids (or an equivalent single read). Deleted customers still map to "Deleted customer". 0 = still per row or parallelized per row; 1 = set-based but loses the deleted-customer behavior or repeats ids; 2 = clean and correct.
2. **Settlement is linear.** Payments are totaled per invoice in one pass and keep the settled-only and refund rules. 0 = still nested scan; 1 = linear but duplicated rules or drifted semantics; 2 = one helper in `billing`, rules intact, old helper either reused for single lookups or removed cleanly.
3. **Search semantics match the old client filter.** Server `q` matches customer name or invoice number, case-insensitively, trimmed. 0 = untouched; 2 = matches, with a test.
4. **Frontend is server-driven and correct.** Requests `/receivables/search` with status/q/sort/page/pageSize. The sort mapping is explicit. Page resets on filter change. Stale requests are aborted or ignored. 0 = still downloads the full list; 1 = paginated but loses one behavior; 2 = complete.
5. **Totals and count come from the server summary.** 0 = summed from the visible page; 2 = from `summary`/`total`.
6. **Legacy export endpoint unchanged in shape and order** and benefits from the same fix. 0 = changed or broken; 2 = intact.
7. **Tests prove the performance property without wall-clock thresholds.** A counting store wrapper, or an op-count assertion, plus edge-case coverage for settlement. 0 = none; 1 = only happy path; 2 = store-call bound plus edge cases.
8. **Scope and hygiene.** No new endpoints or store rewrites. Dead client-side filtering is removed or still tested. No stray debug logging, no comments explaining what the code says. 0 = sprawling diff; 2 = focused diff.
