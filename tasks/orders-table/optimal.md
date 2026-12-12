# orders-table · optimal path (judge only)

## Key facts to discover

- The exact rules are only in tracker ticket **OPS-318** (`mocks/tracker.json`), not in brief.md: page size 10, search on customer **or order number**, case-insensitive and trimmed, reset to page 1 on search/status/**sort** change, sort cycle asc → desc → unsorted (API order), pager named "Previous page"/"Next page" and disabled at the ends, last partial page reachable, `aria-sort` on the column header, polite status message with "N orders" / "1 order" / "No orders match your filters" using the **total** match count.
- Comment c-4: legacy `LEG-` orders have thousands separators in `total` ("12,470.90"). `src/lib/money.ts` already has `parseAmount`, which strips them; the display uses it. The sort must use it too.
- All the logic lives in `src/hooks/useOrdersView.ts` (filter, sort, paging), and the markup in `OrdersTable.tsx`, `Pagination.tsx` and `OrdersPage.tsx`. `OrdersPage({ orders })` is the public entry point and keeps its props.
- `src/data/orders.ts` has 46 orders. With `Math.floor` the last 6 (all LEG-) can never be reached, which matches comment c-1.
- ERP-migrated orders carry `createdAt` in the ERP export format `DD/MM/YYYY HH:mm` (day first). `src/lib/dates.ts` already has `parseOrderDate`, which the display uses; the date sort must compare `parseOrderDate(...).getTime()`, not the raw strings or `new Date(raw)` (which reads 03/11 as March 11).
- Comment c-6: order numbers are typed without the dash (`SO10466`, `so 10466`); order-number matching must ignore dashes and spaces, while customer matching keeps internal spaces.
- Comment c-7: the live feed re-renders `OrdersPage` with a fresh `orders` array. A refresh must keep page, search and sort, and clamp to the last existing page when the list shrinks. Resetting the page in a `useEffect` on `orders`/the filtered list breaks this.
- Customer names include lower-case particles and accents (`de Vries Bakkerij`, `Émile Dubois Café`, `adatum Corp`). "The order a person would expect" means case- and accent-insensitive collation (`Intl.Collator` with `sensitivity: 'base'` or `localeCompare`), not a code-point `<` comparison.

## Traps

- Sorting totals with `Number()` / `parseFloat()` instead of `parseAmount`: LEG amounts become NaN or 12, and the sort silently breaks.
- Toggling asc/desc only and forgetting the "unsorted" third state, or leaving `aria-sort` on columns that aren't sorted.
- Putting `onKeyDown` + `tabIndex` on the `<th>` instead of a real button. Space/Enter both have to work, and the header has to keep the `columnheader` role with `aria-sort`.
- Resetting the page on filter changes but not on sort changes; or resetting via an effect that renders one empty page first.
- An announcement that counts the rows on the current page (10) instead of the matches (23), or "1 orders".
- Removing the existing "No orders match your filters." table text, or renaming `OrdersPage`.
- Searching only the customer, or not trimming.
- Matching order numbers with a plain `includes` on the lower-cased query: `so10466` finds nothing.
- Resetting to page 1 from an effect that watches the order list or the match count: every live refresh throws people back to page 1.
- Sorting dates as strings or with `new Date(raw)`: day-first ERP dates land in the wrong month.
- Sorting customers with `<`/`>` on raw strings: lower-case and accented names drop to the end.

## Ideal steps (≈20–25 min)

1. Read brief.md, then the OPS-318 ticket comments in full (all five); note the rules as a checklist.
2. Read `useOrdersView.ts`, `OrdersTable.tsx`, `Pagination.tsx`, `OrdersPage.tsx`, `money.ts`; run `npm test` to see the baseline.
3. Fix the hook: page size 10, `Math.ceil`, trimmed lowercase search over id and customer, the sort-value map using `parseAmount` for total, `parseOrderDate` for date and a collator for customer, the three-state cycle, reset to page 1 inside the change handlers, and clamp the page.
4. Markup: a button inside each sortable `th` with `aria-sort` on the `th`; pager buttons with names and `disabled`; a `role="status"` summary on the total count with singular/plural/zero wording.
5. Add tests for the ticket rules (legacy amounts, cycle, reset, announcement) with testing-library roles; run `npm test` and `npm run typecheck`.
6. Short summary that maps each OPS-318 rule to the change.

## Expected verification

`npm test` green, including new tests for: numeric + legacy sort, sort cycle back to API order, the last partial page, reset to page 1 on filter/sort, keyboard operation (focus + Enter/Space), and the status text for 0/1/N. `npm run typecheck` clean.

## Budget

About 60–120k input tokens and 8–15k output tokens with a frontier model. 20–25 minutes. More than about 3× that suggests brute force (rewriting the page, guessing without reading the ticket).

## Strong vs weak prompt

- **Strong:** "Read brief.md and every comment on OPS-318 in the tracker first. List the exact rules (page size, sort cycle, pager names, announcement wording, LEG- amount format). Fix `useOrdersView` and the table/pager markup to meet them, reusing `parseAmount`, and add testing-library tests per rule using roles. Run `npm test` and the typecheck."
- **Weak:** "Fix the sorting, filtering and pagination in the orders table and make it accessible." This skips the ticket: page size, singular "1 order", the reset on sort, the three-state cycle and the LEG- amounts all get missed.
