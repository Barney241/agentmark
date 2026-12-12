# accounts

Sign-in service for the ACME back-office tools (dispatch console, billing admin, warehouse app).
The tools call it through the internal API gateway; nothing talks to it directly.

## Run

```sh
ACCOUNTS_SEED_DEMO=1 go run ./cmd/accounts
curl -s localhost:8080/api/login -d '{"username":"alice","password":"wonderland-42"}'
```

## API

| Method | Path          | Notes                                              |
|--------|---------------|----------------------------------------------------|
| GET    | `/healthz`    | liveness                                           |
| POST   | `/api/login`  | `{"username","password"}` → `{token, expires_at, user}` |
| POST   | `/api/device/sign-in` | warehouse handhelds; form-encoded `username`, `password` → same body as `/api/login` |
| POST   | `/api/logout` | `Authorization: Bearer <token>`                    |
| GET    | `/api/me`     | `Authorization: Bearer <token>`                    |

Errors are always `{"error": "<message>"}`.

## Conventions

- All time comes from `internal/clock`, so tests can move time with `clock.Fake`.
- Usernames are case-insensitive and stored lower-cased (`users.NormalizeUsername`).
- `httpapi.New` wires everything the handlers need; `cmd/accounts` and the tests only pass `Users`, `Sessions` and `Clock`, so new behaviour has to work without extra configuration.
- Dependencies are frozen: builds run offline, so stick to the standard library and what is already in `go.mod`.
- `go test ./...` must stay green; there is no CI for this repo yet.

## Tickets

Work is tracked in the ACME tracker under the `SEC` (security) and `ACC` (accounts) projects.
