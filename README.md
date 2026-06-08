# go-url-shortener

A production-quality URL shortener REST API written in Go. It turns long URLs into short, non-enumerable base62 codes, redirects visitors to the original destination, and tracks click counts in a concurrency-safe way. The service follows a clean three-layer architecture (handler → service → repository), persists links in PostgreSQL, serves a Redis read-cache to keep redirects fast, and batches click counters from Redis into Postgres with an async background flusher. It ships with unit and integration tests, structured logging, graceful shutdown, a Swagger UI, a multi-stage Dockerfile, and Docker Compose for one-command local startup.

## Tech Stack

- **Go 1.26** — application language.
- **[Gin](https://github.com/gin-gonic/gin)** — HTTP routing and middleware.
- **PostgreSQL** via **[pgx/v5](https://github.com/jackc/pgx)** + **pgxpool** — persistent link storage with a connection pool.
- **Redis** via **[go-redis/v9](https://github.com/redis/go-redis)** — read-cache and atomic click counters.
- **`log/slog`** — structured JSON logging.
- **[testcontainers-go](https://github.com/testcontainers/testcontainers-go)** — real Postgres + Redis containers for integration tests.
- **[go.uber.org/mock](https://github.com/uber-go/mock) (mockgen)** — generated interface mocks for unit tests.

## Architecture

The service is organized into three layers. Handlers translate HTTP to/from the service, the service holds all business logic and depends only on the `LinkRepository` and `Cache` interfaces, and the repository implementations talk to Postgres and Redis. A background flusher periodically drains buffered click deltas from Redis into Postgres.

```mermaid
flowchart TD
    Client -->|HTTP| Gin[Handler layer - Gin]
    Gin --> Service[Service layer]
    Service --> Repo[(LinkRepository)]
    Service --> Cache[(Cache)]
    Repo --> Postgres[(PostgreSQL)]
    Cache --> Redis[(Redis)]
    Flusher[Background flusher] -->|batched UPDATE| Postgres
    Redis -->|GETDEL delta| Flusher
```

## Configuration

All configuration comes from environment variables (12-factor). Copy `.env.example` and adjust as needed. Defaults are applied when a variable is unset or empty.

| Variable | Default | Description |
| --- | --- | --- |
| `PORT` | `8080` | HTTP listen port. |
| `DATABASE_URL` | `postgres://postgres:postgres@localhost:5432/shortener?sslmode=disable` | PostgreSQL connection string (pgx DSN). |
| `REDIS_ADDR` | `localhost:6379` | Redis host:port. |
| `REDIS_PASSWORD` | _(empty)_ | Redis password, if required. |
| `BASE_URL` | `http://localhost:8080` | Base URL used to build returned `short_url` values. |
| `SHORTCODE_LENGTH` | `7` | Length of generated base62 codes (must be 4–16). |
| `FLUSH_INTERVAL` | `5s` | How often the background flusher writes buffered clicks to Postgres. |
| `LOG_LEVEL` | `info` | Log level: `debug`, `info`, `warn`, or `error`. |
| `SHUTDOWN_TIMEOUT` | `10s` | Grace period for in-flight requests on shutdown. |

## Local Development

You need Go 1.26+, a running PostgreSQL, and a running Redis.

1. Start the Postgres and Redis dependencies. The simplest way is to use the Compose services:

   ```bash
   docker compose up -d postgres redis
   ```

   (Or point `DATABASE_URL` / `REDIS_ADDR` at your own instances.)

2. Set the environment. The defaults already match the Compose services above, but you can copy the example file and export it:

   ```bash
   cp .env.example .env
   # export the values, e.g. with:  export $(grep -v '^#' .env | xargs)
   ```

   At minimum the service reads `DATABASE_URL`, `REDIS_ADDR`, and `BASE_URL` (see the [Configuration](#configuration) table for all variables and defaults).

3. Run the API (this runs `go run ./cmd/server`):

   ```bash
   make run
   ```

The server starts on `http://localhost:8080`. The database schema is created automatically on startup.

## Running with Docker

Bring up the entire stack — API, PostgreSQL, and Redis — with a single command:

```bash
make docker-up
```

This runs `docker compose up --build`, which builds the API image (multi-stage Dockerfile) and starts all three services. The API waits for Postgres and Redis to become healthy before accepting traffic. Once it is up, the API is available at **http://localhost:8080**.

Tear everything down with:

```bash
make docker-down
```

## API Reference

Base URL: `http://localhost:8080`. All request and response bodies are JSON. Errors use a consistent envelope:

```json
{ "error": "human readable message", "code": "machine_code" }
```

### Create a short link

`POST /api/v1/links`

Creates a short link for the given URL. Optionally accepts a `custom_alias`; if omitted, a random base62 code is generated.

- **201 Created** — link created.
- **400 Bad Request** — missing/invalid body or invalid URL.
- **409 Conflict** — the requested `custom_alias` is already taken.

Request body:

```json
{ "url": "https://example.com", "custom_alias": "demo" }
```

Response body:

```json
{
  "code": "demo",
  "short_url": "http://localhost:8080/demo",
  "long_url": "https://example.com",
  "clicks": 0,
  "created_at": "2026-06-08T12:00:00Z"
}
```

```bash
curl -X POST localhost:8080/api/v1/links -H 'Content-Type: application/json' \
  -d '{"url":"https://example.com","custom_alias":"demo"}'
```

### Redirect

`GET /:code`

Redirects to the original long URL and records a click.

- **302 Found** — redirect to the target URL (302, not 301, so browsers don't cache it and every click is counted).
- **404 Not Found** — no link exists for the code.

```bash
curl -iL localhost:8080/demo
```

### Get link stats

`GET /api/v1/links/:code`

Returns metadata and the current click count for a link.

- **200 OK** — stats returned.
- **404 Not Found** — no link exists for the code.

Response body:

```json
{
  "code": "demo",
  "long_url": "https://example.com",
  "clicks": 42,
  "created_at": "2026-06-08T12:00:00Z"
}
```

```bash
curl localhost:8080/api/v1/links/demo
```

### Delete a link

`DELETE /api/v1/links/:code`

Deletes a link.

- **204 No Content** — deleted.
- **404 Not Found** — no link exists for the code.

```bash
curl -X DELETE localhost:8080/api/v1/links/demo
```

### Health check

`GET /healthz`

Reports service readiness, verifying connectivity to Postgres and Redis.

- **200 OK** — `{ "status": "ok" }`.
- **503 Service Unavailable** — a dependency is unreachable.

```bash
curl localhost:8080/healthz
```

## Swagger / OpenAPI

Interactive API docs are served by a Swagger UI at **http://localhost:8080/swagger**. The raw OpenAPI 3 spec is available at **http://localhost:8080/openapi.yaml** (source: [`api/openapi.yaml`](api/openapi.yaml)).

## Testing

Unit tests run against generated mocks and require no external services:

```bash
make test
```

Integration tests exercise the full stack against real Postgres and Redis containers via testcontainers-go. **Docker must be running:**

```bash
make test-integration
```

## Design Decisions

- **Clean layering.** The codebase is split into `handler`, `service`, and `repository` layers. The service depends only on the `LinkRepository` and `Cache` interfaces, never on concrete Postgres/Redis types. This makes the business logic trivially unit-testable with mockgen-generated mocks and lets the storage and cache backends be swapped without touching business logic.

- **Read-cache with backfill.** Redirects are the hot path, so resolved links are cached in Redis with a TTL. On a cache miss, the service reads from Postgres and backfills the cache, so subsequent redirects for the same code avoid the database entirely.

- **Concurrency-safe click counting.** Counting a click on every redirect under load would hammer Postgres with row updates and risk lost updates. Instead, each redirect does a Redis `INCR` on a per-code counter and adds the code to a "dirty set". A background flusher wakes on `FLUSH_INTERVAL`, and for each dirty code first removes the code from the dirty set, then uses an atomic `GETDEL` to claim the accumulated delta (reading and deleting the counter key in one operation), then applies the batched delta to Postgres in a single `UPDATE`. The ordering is deliberate: removing the dirty mark *before* claiming the counter means any concurrent `INCR` re-adds the code to the dirty set, so its increment is captured by the next flush cycle rather than stranded — no clicks are lost or double-counted, and counter keys don't accumulate. A final flush runs during graceful shutdown so no in-flight counts are dropped.

- **302 over 301.** Redirects use HTTP 302 (Found) rather than 301 (Moved Permanently). A 301 is cached aggressively by browsers, which would let later visits skip the server and silently undercount clicks. 302 ensures every visit hits the service and is counted.

- **Random base62 codes.** Generated codes are random base62 strings rather than sequential IDs, so links are non-enumerable — you can't guess or scrape other users' links by incrementing a number.

## License

This project is licensed under the MIT License. See [LICENSE](LICENSE) for the full text.
