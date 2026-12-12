# OPS-318 · Orders list is unreliable on the floor tablets and unusable from the keyboard

**Reporter:** Hannah Cole (Operations) · **Priority:** High · **Sprint:** 49

## What's going on

The back-office **Orders** page is the first thing the warehouse floor and Finance open every morning, and right now nobody trusts it:

- Sorting by **Total** puts a $9.99 order above a $1,000 order, and the old ERP orders end up in random places.
- Searching for a customer or an order number only works if you type it exactly as stored.
- If you're on a later page and change the filter, you get an empty table and people think the orders are gone.
- The last few orders never show up at all: you can't page to them.
- Tablets show far more rows than the floor team can read at arm's length.

On top of that, our accessibility audit failed this page: Finance has a colleague who works keyboard-only with a screen reader, and they can't sort the table, can't change pages, and get no feedback when a search narrows the list.

## What we need

Make the Orders page behave the way Design, Accessibility and Backend agreed in the comments on tracker ticket **OPS-318**. The comments are the source of truth for the exact behaviour (page size, how sorting works, what gets announced, known data quirks).

## Acceptance

- Floor staff can find any order by customer or order number, however they type it.
- Sorting by any sortable column gives the order a person would expect, every time, including the imported ERP orders, and they can always get back to the default view.
- Changing what's shown never leaves someone looking at an empty page when matching orders exist, and every matching order can be reached.
- Everything on the page that a mouse user can do, a keyboard-only user can do too, and a screen-reader user hears how many orders match and how the table is sorted.
- Nothing that works today breaks: status filter, money and date formatting, the "no orders" message.

The app is a React + TypeScript project (`npm test` runs the test suite).
