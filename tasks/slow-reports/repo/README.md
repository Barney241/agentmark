# Ledgerly

Accounts-receivable dashboard for B2B wholesalers: who owes what, what is overdue, and how much has been collected.

## Layout

| Path | What lives there |
| --- | --- |
| `cmd/server` | HTTP API binary; seeds an in-memory demo account on start |
| `internal/domain` | Customers, invoices, payments, money |
| `internal/store` | `Store` interface and the in-memory implementation (simulates a DB round trip per query) |
| `internal/billing` | Settlement rules: what counts as paid, balances, invoice status |
| `internal/reports` | Receivables report and its search/pagination |
| `internal/customers` | Customer directory |
| `internal/api` | JSON handlers |
| `web/` | React + TypeScript frontend (Vite, Vitest) |

## Running locally

```sh
go run ./cmd/server -seed-invoices 20000
cd web && npm ci && npm run dev
```

Open http://localhost:5173/?account=acme-wholesale.

## Tests

```sh
go test ./...
cd web && npx vitest run && npx tsc --noEmit
```

Dependencies are frozen: CI builds offline, so use the Go standard library and the packages already in `web/package.json`. `go.mod`, `web/package.json` and the lockfile stay as they are.

## API

All amounts are integer cents. Dates are `YYYY-MM-DD` (UTC).

### `GET /api/accounts/{account}/receivables`

Every non-voided invoice of the account as a JSON array, ordered by due date then invoice number. Used by the web report and by finance's nightly CSV export.

Row fields: `invoiceId`, `number`, `customerId`, `customerName`, `issuedAt`, `dueAt`, `status` (`open`, `partially_paid`, `overdue`, `paid`), `amountCents`, `paidCents`, `outstandingCents`, `creditCents`.

### `GET /api/accounts/{account}/receivables/search`

Query parameters, all optional:

| Param | Meaning |
| --- | --- |
| `status` | one of the row statuses, or `all` |
| `q` | free-text search |
| `sort` | `due` (default), `-due`, `amount`, `-amount`, `outstanding`, `-outstanding`, `customer` |
| `page` | 1-based page number (default 1) |
| `pageSize` | rows per page (default 50, max 200) |

Response:

```json
{
  "rows": [],
  "page": 1,
  "pageSize": 50,
  "total": 0,
  "summary": { "count": 0, "amountCents": 0, "paidCents": 0, "outstandingCents": 0 }
}
```

`total` and `summary` cover every row matching the filters, not only the returned page.

### `GET /api/accounts/{account}/customers`

Customer directory with the number of active invoices per customer.
