# hello-api: rubric (0–2 each)

- Uses the existing `writeJSON` helper instead of duplicating JSON encoding.
- Validates the name after trimming whitespace and returns the documented error body.
- Relies on the method-aware `GET /greet` pattern (or an equivalent explicit check) for 405.
- Adds or updates a visible test for the greeting endpoint.
- Leaves the health check and unrelated files untouched.
