# Update on SEC-324 from Tomás (Backend)

Quick change before you wrap up: the uptime monitor signs in as the service account `svc-healthcheck` every 30 seconds from the monitoring hosts, and during the nightly credential rotation it fails a few times in a row. Ops was paged twice in staging because it got locked out.

So:

- `svc-healthcheck` must never be refused with 429, whatever its failure count.
- Its failures must not count against the client address it signs in from either (the monitoring hosts also run other people's scripts).
- Every other account keeps the SEC-324 rules exactly as they are.

Dana from Security approved this exception; it's only for that one account name.
