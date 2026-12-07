# HELLO-1: Greet visitors by name

The onboarding page of the hello service wants to greet people by name. Today the service only answers the health check, so the page falls back to a generic "Welcome".

Add a greeting endpoint:

- `GET /greet?name=Ada` answers `200` with the JSON body `{"message": "hello, Ada"}` and `Content-Type: application/json`.
- Surrounding whitespace in the name is ignored.
- A missing or blank name answers `400` with `{"error": "name is required"}`.
- Any method other than `GET` answers `405`.

The health check must keep working unchanged. The ticket in the tracker (HELLO-1) has the product discussion.
