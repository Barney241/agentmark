# SEC-324: Stop brute-force sign-in attempts

**From:** Marta Kowalski, Product Manager, Back-office
**Priority:** High

Over the weekend of 22-23 November our billing admin received about 41,000 failed sign-ins in 36 hours. A handful of addresses cycled through employee usernames. Nobody got in, but finance staff couldn't work through the noise and on-call had to block addresses at the gateway by hand at 3 a.m.

We want the accounts service (this repository) to shut that kind of attack down on its own.

## What we need

- Repeated failed sign-ins against one account, or from one client, get refused for a while instead of being checked again and again.
- People and tools that are refused are told so clearly, including when they can try again.
- Normal sign-in, sign-out and session behavior stays exactly as it is today for everyone else.
- We must not reveal which usernames exist.

## Acceptance

Security (Dana Whitfield) and I agreed the exact rules: limits, timing, how clients are identified and what the refusal looks like. They are in the comments on **SEC-324** in the ACME tracker. Treat that comment thread as the spec. The comments also carry two constraints from Tomás (backend) and me that you need to respect.

Done means the rules in SEC-324 hold, nothing that works today breaks, and the change comes with tests.
