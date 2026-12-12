---
title: "Traefik Idempotency Documentation"
description: "Acme fork: replay the stored response when a client repeats a state-changing request with the same Idempotency-Key."
---

!!! info "Acme fork"

    `idempotency` exists only in Acme's Traefik fork (`platform/traefik`). It is owned by the Payments Platform team. It is available for the file, Docker, ECS, Nomad, Consul Catalog and KV providers. It is not in the Kubernetes CRD.

The `idempotency` middleware lets clients retry `POST` and `PATCH` requests safely. The first response for a given `Idempotency-Key` is stored. A repeat of the request with the same key gets the stored response back, without reaching the service. Replayed responses carry `Idempotent-Replayed: true`.

## Configuration Examples

```yaml tab="Structured (YAML)"
http:
  middlewares:
    payments-idempotency:
      idempotency:
        lifetime: 24h
```

```toml tab="Structured (TOML)"
[http.middlewares]
  [http.middlewares.payments-idempotency.idempotency]
    lifetime = "24h"
```

```yaml tab="Labels"
labels:
  - "traefik.http.middlewares.payments-idempotency.idempotency.lifetime=24h"
```

## Configuration Options

| Field | Description | Default | Required |
|:------|:------------|:--------|:---------|
| `headerName` | Request header holding the client's key. | `Idempotency-Key` | No |
| `lifetime` | How long a stored response is replayed. | `24h` | No |
| `maxEntries` | Maximum number of stored responses per middleware instance; the oldest is evicted first. | `10000` | No |

Requests without the header, and methods other than `POST` and `PATCH`, pass through untouched. Responses are kept in memory per Traefik instance; the payments routers use sticky sessions so a client's retries land on the same instance.
