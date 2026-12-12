# Update on PAY-418 from Sam (SRE)

One more thing before you wrap up. During the incident we couldn't tell from the logs which requests the middleware answered by itself, so we had to reconstruct it from durations.

- Whenever the middleware answers a request without forwarding it (a replay, the 409 for an in-flight duplicate, the 422 for a reused key), log it at info level with the middleware's logger. Include the outcome and the router-facing method and path.
- Never log the raw Idempotency-Key or the scope value (they are customer identifiers). A short SHA-256 prefix of the key is fine so we can correlate.
- Nothing about the responses themselves changes.
