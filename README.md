# Shopfront

A small online shop: a web storefront, an orders API backed by Postgres, and a
shopper that sends steady traffic for smoke and capacity checks.

| Component | Image | What it does |
|---|---|---|
| `web` | `ghcr.io/jaimegago/shopfront-web` | Serves the storefront and forwards `/api` to the API. |
| `api` | `ghcr.io/jaimegago/shopfront-api` | Product catalog and order placement. Also runs `migrate` and `import-catalog`. |
| `shopper` | `ghcr.io/jaimegago/shopfront-shopper` | Browses products and places orders at a fixed rate. |
| `postgres` | `public.ecr.aws/docker/library/postgres` | Products, orders and order lines. |

## API

| Method | Path | |
|---|---|---|
| `GET` | `/api/products?after=&limit=` | Page of active products, ordered by SKU. |
| `GET` | `/api/products/{sku}` | One product. |
| `POST` | `/api/orders` | Place an order: `{"customer_email": "...", "items": [{"sku": "...", "quantity": 1}]}` |
| `GET` | `/api/orders/{id}` | One order with its lines. |
| `GET` | `/healthz`, `/readyz` | Liveness and readiness. |

## Configuration

Everything is read from the environment.

### API

| Variable | Default | |
|---|---|---|
| `PORT` | `8080` | Listen port. |
| `SERVICE_NAME` | `shopfront-api` | Name used in logs and telemetry. `OTEL_SERVICE_NAME` takes precedence. |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error`. |
| `DB_HOST`, `DB_PORT` | `localhost`, `5432` | Postgres address. |
| `DB_NAME`, `DB_USER`, `DB_PASSWORD` | `shopfront`, `shopfront`, empty | Credentials. |
| `DB_SSLMODE` | `disable` | Postgres `sslmode`. |
| `DB_POOL_MAX` | `10` | Maximum open connections. |
| `DB_ACQUIRE_TIMEOUT` | `3s` | How long a request may wait for a free connection. |
| `DB_QUERY_TIMEOUT` | `5s` | How long a request's queries may run. |
| `SMTP_HOST` | empty | Mail server for order confirmations. Mail is off when empty. |
| `SMTP_PORT` | none | Required when `SMTP_HOST` is set. |
| `SMTP_FROM` | `orders@shopfront.example` | Sender address. |
| `CACHE_MAX_ENTRIES` | `1024` | Products held in memory. `0` disables the limit. |
| `CATALOG_SYNC_INTERVAL` | `250ms` | How often the catalog sync reads the next page. |
| `CATALOG_SYNC_PAGE_SIZE` | `200` | Products per sync page. |

`import-catalog` also reads `CATALOG_PRODUCTS` (`20000`),
`CATALOG_DESCRIPTION_BYTES` (`6144`) and `CATALOG_SEED` (`1`). The catalog is
generated from the seed, so every import is identical. It imports nothing into a
database that already has products.

### Web

| Variable | Default | |
|---|---|---|
| `PORT` | `3000` | Listen port. |
| `API_URL` | `http://localhost:8080` | Where `/api` requests go. |

### Shopper

| Variable | Default | |
|---|---|---|
| `SHOPPER_TARGET` | `http://localhost:3000` | Storefront base URL. |
| `SHOPPER_HOST` | empty | Host header to send, for routing through an ingress. |
| `SHOPPER_RATE` | `5` | Requests per second. |
| `SHOPPER_ORDER_RATIO` | `0.25` | Share of requests that place an order. |
| `SHOPPER_LIST_RATIO` | `0.05` | Share that list a catalog page. The rest view a product. |
| `SHOPPER_CATALOG_SIZE` | `20000` | Number of SKUs to pick from. |
| `SHOPPER_SEED` | `1` | Random seed; the same seed sends the same requests. |
| `SHOPPER_CONCURRENCY` | `64` | Requests in flight before new ones are skipped. |

### Telemetry

Traces and metrics are exported over OTLP/HTTP when
`OTEL_EXPORTER_OTLP_ENDPOINT` is set, using the standard `OTEL_*` variables.
Logs are JSON on stdout and carry `trace_id` and `span_id` when a request is
traced. The API reports `http.server.request.duration` and the
`db.client.connection.*` pool metrics.

## Running locally

```bash
docker run -d --name shopfront-db -p 5432:5432 \
  -e POSTGRES_USER=shopfront -e POSTGRES_PASSWORD=shopfront -e POSTGRES_DB=shopfront \
  public.ecr.aws/docker/library/postgres:17.12-alpine3.24
export DB_PASSWORD=shopfront
go run ./cmd/api migrate
go run ./cmd/api import-catalog
go run ./cmd/api &
go run ./cmd/web
```

Then open http://localhost:3000.

## Kubernetes

`deploy/kubernetes` is a Kustomize base with Postgres, the API (with its
`db-migrate` and `catalog-import` init containers), the storefront, an Ingress
and the shopper.

```bash
kubectl apply -k deploy/kubernetes
```

The Ingress uses the `nginx` class and routes `/api` to the API and everything
else to the storefront.

## Releasing

Pushing a `v*` tag builds every image for `linux/amd64` and `linux/arm64` and
publishes it to `ghcr.io` tagged with the version.

## License

Apache 2.0.
