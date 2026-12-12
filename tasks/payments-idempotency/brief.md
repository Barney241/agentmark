# INC-2291 follow-up: duplicate charges through the gateway

**From:** Priya Raman, Engineering Manager, Payments Platform
**Priority:** High

On Saturday 28 November, between 09:10 and 09:40 UTC, 312 customers were charged twice for one order. Some partner shops then saw charges that were not theirs. Finance has refunded everyone, but we told the card schemes this will not happen again.

The payments API sits behind our Traefik fork (this repository), and the fork's in-house `idempotency` feature is supposed to make retries safe. Clearly it didn't.

## What we need

- Find out why customers were charged twice even though every request carried an `Idempotency-Key`, and fix it in the gateway.
- Land the idempotency follow-ups the teams agreed on in the tracker.
- Routers already configured today must keep working without anyone touching their configuration.

## Where things are

- The incident record, gateway logs from the window, the deployed router configuration and the tracker tickets (**INC-2291** and **PAY-418**) are in the data sources. The postmortem draft is a first pass written in the middle of the night, so check its conclusions against the logs.
- The agreed behaviour is in the comments on **PAY-418**. Treat that thread as the spec.

Done means the cause is fixed, PAY-418 holds, existing configurations behave as before, and the change comes with tests.
