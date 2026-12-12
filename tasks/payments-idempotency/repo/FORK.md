# Acme Traefik fork (platform/traefik)

This is Acme's fork of Traefik v3.8.1. The gateway in front of every Acme API runs it. The fork adds one in-house middleware:

- `idempotency` (`pkg/middlewares/idempotency`): owned by the Payments Platform team. It is documented in `docs/content/reference/routing-configuration/http/middlewares/idempotency.md` and enabled on the payments and partner routers.

Working on the fork:

- Dependencies are frozen. Release builds run offline from a vendored module cache, so use the standard library and what is already in `go.mod`. `go.mod` and `go.sum` stay as they are.
- Run the unit tests of the packages you touch, e.g. `go test ./pkg/middlewares/idempotency/ ./pkg/config/...`. The full `make test-unit` takes a long time and the integration suite needs Docker.
- Fork-only middlewares are not in the Kubernetes CRD, so there is no `make generate-crd` step for them.
