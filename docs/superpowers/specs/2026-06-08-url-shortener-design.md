# Design: go-url-shortener

A production-quality URL shortener REST API in Go, built as a portfolio piece.
Priority: clean, idiomatic, well-documented code.

## Goals

- Clean architecture with separated handler / service / repository layers.
- Concurrency-safe click counting.
- 12-factor configuration, structured logging, graceful shutdown.
- Unit tests (mocked repository) + one integration test.
- OpenAPI spec + served Swagger UI.
- One-command Docker bring-up (API + Postgres + Redis).
- Professional README and clean repo hygiene.

## Tech stack

- **Language:** Go 1.26
- **HTTP framework:** Gin
- **Database:** PostgreSQL via `pgx/v5` + `pgxpool`
- **Cache / counters:** Redis (`redis/go-redis/v9`)
- **Logging:** `log/slog` (JSON handler)
- **Testing:** standard `testing` + hand-written mocks; `testcontainers-go` for integration
- **Module path:** `github.com/okatu-loli/go-url-shortener`

## Architecture & layering

Three-layer separation, dependencies pointing inward through interfaces:

```
cmd/server        wiring, config load, graceful shutdown
  └─ handler (Gin)   HTTP concerns: routing, validation, JSON errors, status codes
       └─ service     business logic: code generation, orchestration, cache policy
            └─ repository  data access behind interfaces
                 ├─ Postgres (pgx/v5 + pgxpool)
                 └─ Redis    (cache + click counters)
```

The service depends on `LinkRepository` and `Cache` **interfaces**. This is what
makes the service layer unit-testable with hand-written mocks (no real DB needed).

## Package layout

```
go-url-shortener/
  cmd/server/main.go            compose everything, signal-based shutdown
  internal/
    config/config.go            env-var config (12-factor) + defaults
    domain/link.go              Link entity + sentinel errors (ErrNotFound, ErrAliasTaken)
    repository/
      postgres.go               pgxpool implementation of LinkRepository
      redis.go                  Redis cache + click counter (Cache interface)
      schema.sql                embedded DDL, run on startup
    service/
      service.go                business logic, orchestration
      shortcode.go              random base62 generation
      service_test.go           unit tests with mocked repo + cache
      mocks.go                  hand-written mocks
    handler/
      handler.go                Gin handlers
      router.go                 route registration + Swagger
      middleware.go             slog request-logging middleware, request id
      errors.go                 JSON error helpers
  api/openapi.yaml              hand-written OpenAPI 3 spec
  Dockerfile                    multi-stage build
  docker-compose.yml            api + postgres + redis
  Makefile                      run / test / lint / docker-up
  .env.example
  .gitignore
  LICENSE                       MIT
  README.md
```

## Data model

Table `links`:

| column      | type        | notes                                  |
|-------------|-------------|----------------------------------------|
| id          | bigserial   | primary key                            |
| code        | text        | unique, indexed (the short code/alias) |
| long_url    | text        | not null                               |
| clicks      | bigint      | not null default 0                     |
| created_at  | timestamptz | not null default now()                 |

Unique constraint on `code` drives collision-retry on random generation and the
409 response for taken custom aliases.

## API

Base path `/api/v1` for management; root for redirects.

### POST /api/v1/links
Request: `{"url": "https://...", "custom_alias": "optional"}`
- Validate `url` is http/https and within length cap.
- `custom_alias` (if present): regex `^[A-Za-z0-9_-]{3,32}$`, not a reserved word.
- Service generates a random 7-char base62 code, retrying on unique violation;
  custom alias is used verbatim, returning 409 if taken.
- Response `201`: `{code, short_url, long_url, clicks, created_at}`.

### GET /:code  (redirect)
- Cache lookup `url:{code}`; on miss read Postgres and populate cache (404 if absent).
- `INCR clicks:{code}` + `SADD clicks:dirty {code}` (non-blocking).
- `302 Found` redirect to the long URL.

### GET /api/v1/links/:code  (stats)
- Read Postgres row + live Redis pending delta, summed for accurate clicks.
- Response `200`: `{code, long_url, clicks, created_at}`.

### DELETE /api/v1/links/:code
- Delete row + evict cache key. `204 No Content`. 404 if absent.

### Operational
- `GET /healthz` — liveness/readiness (pings Postgres + Redis).
- `GET /openapi.yaml` — the spec.
- `GET /swagger` — Swagger UI (embedded HTML loading swagger-ui assets from CDN).

## Concurrency-safe click counting (the showcase)

Redirects perform a non-blocking Redis `INCR clicks:{code}` and `SADD clicks:dirty {code}`.
A background flusher (ticker, interval = `FLUSH_INTERVAL`) drains the dirty set:
for each code it does `GETSET clicks:{code} 0` to atomically claim the accumulated
delta, then `UPDATE links SET clicks = clicks + $delta WHERE code = $code`.

Properties:
- The redirect path never blocks on Postgres for counting.
- `GETSET` makes claiming a delta atomic; no double counting.
- Safe across many concurrent requests and multiple API instances.
- Graceful shutdown triggers a final flush so no counts are lost.
- Stats endpoint sums persisted clicks + current Redis delta for accuracy.

## Cross-cutting concerns

- **Validation:** http/https URL + length cap; alias regex `^[A-Za-z0-9_-]{3,32}$`;
  reserved words (`api`, `swagger`, `openapi.yaml`, `healthz`) rejected so they
  cannot shadow real routes.
- **Errors:** consistent JSON `{"error": "message", "code": "machine_code"}` with
  correct status codes (400 / 404 / 409 / 500).
- **Logging:** `slog` JSON handler + request-logging middleware
  (method, path, status, latency, request id).
- **Config (env vars):** `PORT` (8080), `DATABASE_URL`, `REDIS_ADDR`, `BASE_URL`,
  `SHORTCODE_LENGTH` (7), `FLUSH_INTERVAL` (5s), `LOG_LEVEL` (info),
  `SHUTDOWN_TIMEOUT` (10s). Defaults provided; `.env.example` documents them.
- **Shutdown:** `signal.NotifyContext` (SIGINT/SIGTERM) → stop accepting →
  `server.Shutdown(ctx)` → final counter flush → close pools.
- **Schema:** embedded `schema.sql` run with `CREATE TABLE IF NOT EXISTS` on startup.

## Design decisions (for README)

- **Why 302 not 301:** 301 is cached by browsers, which would prevent counting
  repeat clicks. 302 keeps every click flowing through the service.
- **Why Redis counters + async flush:** decouples the hot redirect path from
  Postgres write latency; batches writes; remains correct under concurrency and
  across instances.
- **Why random base62 codes:** non-sequential codes are not enumerable/guessable,
  unlike encoding an auto-increment id.
- **Why interface-based layering:** the service depends on repo/cache interfaces,
  enabling fast unit tests with mocks and swappable backends.

## Testing

- **Unit (`service_test.go`):** mocked repo + cache. Covers create, collision
  retry, alias conflict (409), cache hit/miss + counter increment, stats summing,
  delete, not-found.
- **Integration (`//go:build integration`):** `testcontainers-go` spins real
  Postgres + Redis; exercises create → redirect → stats → delete end-to-end.
  Requires Docker.

## Delivery

- **Dockerfile:** multi-stage (golang builder → minimal runtime image, static binary).
- **docker-compose.yml:** api + postgres + redis with healthchecks; one
  `docker compose up` brings everything online with the API wired to both.
- **Makefile:** `run`, `test`, `lint`, `docker-up` targets.
- **Repo hygiene:** `.gitignore`, MIT `LICENSE`, `.env.example`, professional
  `README.md` (description, mermaid architecture diagram, tech stack, local +
  Docker run instructions, full API reference with curl examples, Design
  decisions section).
- The existing GoLand scaffold `main.go` is replaced. The unrelated `data/`
  directory is gitignored and never committed.
- **Commit history (~11 logical commits):** scaffold → config/logging →
  domain/repository/schema → redis cache/counter → service/shortcode →
  handlers/router/middleware → main/shutdown → tests → openapi/swagger →
  docker/make → README. Then create the public repo via `gh` and push (fallback:
  print exact remote/push commands).
