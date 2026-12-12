# LED-311 · Receivables report times out for large accounts

**Reporter:** Dana Whitfield (Customer Success) · **Priority:** High · **Component:** Reports (API + web)

## What is happening

Our biggest customers can no longer use the Receivables page. Acme Wholesale has about 20,000 invoices on file. For them the page spins for 20+ seconds and often fails with a gateway timeout. Smaller accounts are fine. The error monitor has been tracking this as **INC-4471** since release 2026.11.3. The incident has the slow traces, and the database team has added notes to it.

Two of our larger customers have escalated, and finance says the nightly CSV export (which uses the same full receivables list) is close to its time limit too.

## What we need

Make the Receivables report fast for large accounts without changing any of the numbers it shows.

## Acceptance criteria

- The Receivables page loads quickly for an account the size of Acme Wholesale. Showing **50 invoices at a time** with **Previous** and **Next** buttons is fine, and that is what the product team wants.
- Every number stays exactly as it is today: amount, paid, outstanding and status per invoice. Pending and failed payments still don't count, refunds still reduce what was paid, voided invoices stay out, and invoices whose customer was deleted still show up.
- The invoice count and the **Total** row at the bottom of the page reflect *all* invoices that match the current filters, not just the 50 on screen.
- The status filter, the search box (customer name or invoice number) and every existing sort option keep working the way they do today. Changing any of them takes you back to the first page.
- Finance's export endpoint (the full list) keeps returning every invoice in the same shape and order, and it should get faster too.
- Don't make it "fast" by putting more load on the database. The DB team has already flagged this page in the incident.
- Existing behaviour keeps working and the test suite stays green. Add tests where they help the next person.
