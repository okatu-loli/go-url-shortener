# go-url-shortener Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build a production-quality URL shortener REST API in Go with Gin, Postgres (pgx), and Redis, plus tests, Docker, Swagger, and a polished README.

**Architecture:** Clean three-layer design (handler → service → repository) with the service depending on `LinkRepository` and `Cache` interfaces. Redirects increment a Redis counter that an async flusher batches into Postgres for concurrency-safe click counting.

**Tech Stack:** Go 1.26, Gin, pgx/v5 + pgxpool, redis/go-redis/v9, log/slog, testcontainers-go.

**Module path:** `github.com/okatu-loli/go-url-shortener`

**Conventions for every commit:** end the commit message body with:
```
Co-Authored-By: Claude Opus 4.8 <noreply@anthropic.com>
```

---

## File Structure

```
cmd/server/main.go            wiring + graceful shutdown
internal/config/config.go     env-var config
internal/domain/link.go       Link entity + sentinel errors
internal/repository/postgres.go   pgxpool LinkRepository
internal/repository/redis.go      Redis Cache + counters
internal/repository/schema.sql    embedded DDL
internal/service/service.go       business logic + interfaces
internal/service/shortcode.go     random base62
internal/service/mocks/mocks.go   generated mocks (mockgen)
internal/service/service_test.go  unit tests
internal/service/shortcode_test.go
internal/handler/handler.go       Gin handlers
internal/handler/router.go        routes + swagger
internal/handler/middleware.go    slog request logging
internal/handler/errors.go        JSON error helper
internal/handler/swagger.go       embedded swagger UI html
test/integration_test.go      testcontainers end-to-end
api/openapi.yaml
Dockerfile
docker-compose.yml
Makefile
.env.example
LICENSE
README.md
```

---

## Task 1: Module init and dependencies

**Files:**
- Modify: `go.mod`
- Delete: `main.go` (GoLand scaffold)

- [ ] **Step 1: Reset module path and remove scaffold**

```bash
rm -f main.go
rm -f go.mod go.sum
go mod init github.com/okatu-loli/go-url-shortener
```

- [ ] **Step 2: Add dependencies**

```bash
go get github.com/gin-gonic/gin@latest
go get github.com/jackc/pgx/v5@latest
go get github.com/redis/go-redis/v9@latest
```

- [ ] **Step 3: Verify go.mod has module path and go 1.26**

Run: `head -5 go.mod`
Expected: `module github.com/okatu-loli/go-url-shortener` and a `go 1.26` line.

- [ ] **Step 4: Commit**

```bash
git add go.mod go.sum
git rm --cached main.go 2>/dev/null || true
git commit -m "chore: initialize module and add core dependencies

Co-Authored-By: Claude Opus 4.8 <noreply@anthropic.com>"
```

---

## Task 2: Config package

**Files:**
- Create: `internal/config/config.go`

- [ ] **Step 1: Write config.go**

```go
// Package config loads service configuration from environment variables
// following the 12-factor methodology, applying sane defaults.
package config

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"time"
)

// Config holds all runtime configuration.
type Config struct {
	Port            string
	DatabaseURL     string
	RedisAddr       string
	RedisPassword   string
	BaseURL         string
	ShortCodeLength int
	FlushInterval   time.Duration
	LogLevel        slog.Level
	ShutdownTimeout time.Duration
}

// Load reads configuration from the environment.
func Load() (*Config, error) {
	cfg := &Config{
		Port:            getEnv("PORT", "8080"),
		DatabaseURL:     getEnv("DATABASE_URL", "postgres://postgres:postgres@localhost:5432/shortener?sslmode=disable"),
		RedisAddr:       getEnv("REDIS_ADDR", "localhost:6379"),
		RedisPassword:   getEnv("REDIS_PASSWORD", ""),
		BaseURL:         getEnv("BASE_URL", "http://localhost:8080"),
		ShortCodeLength: getEnvInt("SHORTCODE_LENGTH", 7),
		FlushInterval:   getEnvDuration("FLUSH_INTERVAL", 5*time.Second),
		LogLevel:        parseLevel(getEnv("LOG_LEVEL", "info")),
		ShutdownTimeout: getEnvDuration("SHUTDOWN_TIMEOUT", 10*time.Second),
	}
	if cfg.ShortCodeLength < 4 || cfg.ShortCodeLength > 16 {
		return nil, fmt.Errorf("SHORTCODE_LENGTH must be between 4 and 16, got %d", cfg.ShortCodeLength)
	}
	return cfg, nil
}

func getEnv(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func getEnvInt(key string, def int) int {
	if v, ok := os.LookupEnv(key); ok {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func getEnvDuration(key string, def time.Duration) time.Duration {
	if v, ok := os.LookupEnv(key); ok {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	}
	return def
}

func parseLevel(s string) slog.Level {
	switch s {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
```

- [ ] **Step 2: Verify it compiles**

Run: `go build ./internal/config/`
Expected: no output (success).

- [ ] **Step 3: Commit**

```bash
git add internal/config/config.go
git commit -m "feat: add 12-factor env config loader

Co-Authored-By: Claude Opus 4.8 <noreply@anthropic.com>"
```

---

## Task 3: Domain package

**Files:**
- Create: `internal/domain/link.go`

- [ ] **Step 1: Write link.go**

```go
// Package domain holds core entities and errors shared across layers.
package domain

import (
	"errors"
	"time"
)

// Link is a shortened URL record.
type Link struct {
	ID        int64     `json:"-"`
	Code      string    `json:"code"`
	LongURL   string    `json:"long_url"`
	Clicks    int64     `json:"clicks"`
	CreatedAt time.Time `json:"created_at"`
}

// Sentinel errors used across layers to signal well-known conditions.
var (
	// ErrNotFound indicates the requested code does not exist.
	ErrNotFound = errors.New("link not found")
	// ErrAliasTaken indicates a requested custom alias is already in use.
	ErrAliasTaken = errors.New("alias already taken")
)
```

- [ ] **Step 2: Verify it compiles**

Run: `go build ./internal/domain/`
Expected: no output.

- [ ] **Step 3: Commit**

```bash
git add internal/domain/link.go
git commit -m "feat: add domain entity and sentinel errors

Co-Authored-By: Claude Opus 4.8 <noreply@anthropic.com>"
```

---

## Task 4: Short code generator (TDD)

**Files:**
- Create: `internal/service/shortcode.go`
- Test: `internal/service/shortcode_test.go`

- [ ] **Step 1: Write the failing test**

```go
package service

import (
	"regexp"
	"testing"
)

func TestGenerateCode_LengthAndCharset(t *testing.T) {
	re := regexp.MustCompile(`^[0-9A-Za-z]+$`)
	for i := 0; i < 100; i++ {
		code, err := generateCode(7)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(code) != 7 {
			t.Fatalf("expected length 7, got %d (%q)", len(code), code)
		}
		if !re.MatchString(code) {
			t.Fatalf("code %q contains non-base62 chars", code)
		}
	}
}

func TestGenerateCode_Unique(t *testing.T) {
	seen := make(map[string]bool)
	for i := 0; i < 1000; i++ {
		code, err := generateCode(8)
		if err != nil {
			t.Fatal(err)
		}
		if seen[code] {
			t.Fatalf("duplicate code generated: %q", code)
		}
		seen[code] = true
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/service/ -run TestGenerateCode -v`
Expected: FAIL — `undefined: generateCode`.

- [ ] **Step 3: Write minimal implementation**

```go
package service

import (
	"crypto/rand"
	"math/big"
)

const base62Alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// generateCode returns a cryptographically-random base62 string of length n.
func generateCode(n int) (string, error) {
	b := make([]byte, n)
	max := big.NewInt(int64(len(base62Alphabet)))
	for i := range b {
		idx, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b[i] = base62Alphabet[idx.Int64()]
	}
	return string(b), nil
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/service/ -run TestGenerateCode -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/service/shortcode.go internal/service/shortcode_test.go
git commit -m "feat: add random base62 short code generator

Co-Authored-By: Claude Opus 4.8 <noreply@anthropic.com>"
```

---

## Task 5: Service interfaces, generated mocks, and logic (TDD)

**Files:**
- Create: `internal/service/service.go`
- Generate: `internal/service/mocks/mocks.go` (via mockgen)
- Test: `internal/service/service_test.go`

This task defines the interfaces the service depends on, auto-generates mocks
with mockgen, implements the service, and adds unit tests. Build incrementally:
interfaces first, generate mocks, then make tests pass.

- [ ] **Step 1: Write service.go (interfaces + struct + methods)**

```go
// Package service holds the business logic for the URL shortener, depending
// only on the LinkRepository and Cache interfaces so it can be unit-tested
// against mocks.
package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/okatu-loli/go-url-shortener/internal/domain"
)

//go:generate go run go.uber.org/mock/mockgen -source=service.go -destination=mocks/mocks.go -package=mocks

// LinkRepository is the persistence port for links.
type LinkRepository interface {
	Create(ctx context.Context, code, longURL string) (*domain.Link, error)
	GetByCode(ctx context.Context, code string) (*domain.Link, error)
	Delete(ctx context.Context, code string) error
	IncrementClicks(ctx context.Context, code string, delta int64) error
}

// Cache is the caching/counter port backed by Redis in production.
type Cache interface {
	GetURL(ctx context.Context, code string) (string, bool, error)
	SetURL(ctx context.Context, code, longURL string) error
	DeleteURL(ctx context.Context, code string) error
	IncrClick(ctx context.Context, code string) error
	PendingClicks(ctx context.Context, code string) (int64, error)
}

// ErrAliasAlreadyExists is returned by Create when the unique constraint fires.
// Repositories must translate driver-specific unique-violation errors into this
// so the service can react (retry random codes, or 409 for custom aliases).
var ErrAliasAlreadyExists = errors.New("code already exists")

var aliasRe = regexp.MustCompile(`^[A-Za-z0-9_-]{3,32}$`)

var reservedWords = map[string]bool{
	"api":          true,
	"swagger":      true,
	"openapi.yaml": true,
	"healthz":      true,
}

// ValidationError signals invalid user input (mapped to HTTP 400 by the handler).
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

// Service implements the URL shortener business logic.
type Service struct {
	repo      LinkRepository
	cache     Cache
	codeLen   int
	maxRetries int
}

// New builds a Service.
func New(repo LinkRepository, cache Cache, codeLen int) *Service {
	return &Service{repo: repo, cache: cache, codeLen: codeLen, maxRetries: 5}
}

// Create stores a new link, optionally with a custom alias.
func (s *Service) Create(ctx context.Context, rawURL, customAlias string) (*domain.Link, error) {
	if err := validateURL(rawURL); err != nil {
		return nil, err
	}

	if customAlias != "" {
		if !aliasRe.MatchString(customAlias) {
			return nil, &ValidationError{Msg: "custom_alias must match ^[A-Za-z0-9_-]{3,32}$"}
		}
		if reservedWords[strings.ToLower(customAlias)] {
			return nil, &ValidationError{Msg: "custom_alias is reserved"}
		}
		link, err := s.repo.Create(ctx, customAlias, rawURL)
		if errors.Is(err, ErrAliasAlreadyExists) {
			return nil, domain.ErrAliasTaken
		}
		if err != nil {
			return nil, err
		}
		_ = s.cache.SetURL(ctx, link.Code, link.LongURL)
		return link, nil
	}

	for i := 0; i < s.maxRetries; i++ {
		code, err := generateCode(s.codeLen)
		if err != nil {
			return nil, err
		}
		link, err := s.repo.Create(ctx, code, rawURL)
		if errors.Is(err, ErrAliasAlreadyExists) {
			continue
		}
		if err != nil {
			return nil, err
		}
		_ = s.cache.SetURL(ctx, link.Code, link.LongURL)
		return link, nil
	}
	return nil, fmt.Errorf("failed to generate unique code after %d attempts", s.maxRetries)
}

// Resolve returns the long URL for a code (cache-first) and records a click.
func (s *Service) Resolve(ctx context.Context, code string) (string, error) {
	if longURL, ok, err := s.cache.GetURL(ctx, code); err == nil && ok {
		_ = s.cache.IncrClick(ctx, code)
		return longURL, nil
	}

	link, err := s.repo.GetByCode(ctx, code)
	if err != nil {
		return "", err
	}
	_ = s.cache.SetURL(ctx, link.Code, link.LongURL)
	_ = s.cache.IncrClick(ctx, code)
	return link.LongURL, nil
}

// Stats returns the link with clicks = persisted + pending Redis delta.
func (s *Service) Stats(ctx context.Context, code string) (*domain.Link, error) {
	link, err := s.repo.GetByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	if pending, err := s.cache.PendingClicks(ctx, code); err == nil {
		link.Clicks += pending
	}
	return link, nil
}

// Delete removes a link and evicts its cache entry.
func (s *Service) Delete(ctx context.Context, code string) error {
	if err := s.repo.Delete(ctx, code); err != nil {
		return err
	}
	_ = s.cache.DeleteURL(ctx, code)
	return nil
}

func validateURL(raw string) error {
	if raw == "" {
		return &ValidationError{Msg: "url is required"}
	}
	if len(raw) > 2048 {
		return &ValidationError{Msg: "url exceeds 2048 characters"}
	}
	u, err := url.ParseRequestURI(raw)
	if err != nil {
		return &ValidationError{Msg: "url is not a valid URI"}
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return &ValidationError{Msg: "url scheme must be http or https"}
	}
	if u.Host == "" {
		return &ValidationError{Msg: "url must include a host"}
	}
	return nil
}
```

- [ ] **Step 2: Add mock-generation tooling and generate mocks**

Mocks are auto-generated with `mockgen` (`go.uber.org/mock` — the maintained
gomock fork), not hand-written. A `//go:generate` directive was added above the
`LinkRepository` interface in Step 1:

```go
//go:generate go run go.uber.org/mock/mockgen -source=service.go -destination=mocks/mocks.go -package=mocks
```

Add the dependency and generate the mocks:

```bash
go get go.uber.org/mock@latest
go generate ./internal/service/...
```

This creates `internal/service/mocks/mocks.go` containing `MockLinkRepository`
and `MockCache`, with constructors `mocks.NewMockLinkRepository(ctrl)` and
`mocks.NewMockCache(ctrl)`. Do not edit the generated file by hand; regenerate
with `go generate` when the interfaces change.

Run: `ls internal/service/mocks/mocks.go`
Expected: the file exists. (`mocks` imports only `domain` + `context`, so there
is no import cycle with the `service` package.)

- [ ] **Step 3: Write service_test.go (gomock expectation-based)**

```go
package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"go.uber.org/mock/gomock"

	"github.com/okatu-loli/go-url-shortener/internal/domain"
	"github.com/okatu-loli/go-url-shortener/internal/service/mocks"
)

func TestCreate_RandomCode(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := mocks.NewMockLinkRepository(ctrl)
	cache := mocks.NewMockCache(ctrl)

	repo.EXPECT().Create(gomock.Any(), gomock.Len(7), "https://example.com").
		DoAndReturn(func(_ context.Context, code, url string) (*domain.Link, error) {
			return &domain.Link{Code: code, LongURL: url}, nil
		})
	cache.EXPECT().SetURL(gomock.Any(), gomock.Any(), "https://example.com").Return(nil)

	svc := New(repo, cache, 7)
	link, err := svc.Create(context.Background(), "https://example.com", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(link.Code) != 7 {
		t.Fatalf("expected 7-char code, got %q", link.Code)
	}
}

func TestCreate_CustomAlias(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := mocks.NewMockLinkRepository(ctrl)
	cache := mocks.NewMockCache(ctrl)

	repo.EXPECT().Create(gomock.Any(), "my-link", "https://example.com").
		Return(&domain.Link{Code: "my-link", LongURL: "https://example.com"}, nil)
	cache.EXPECT().SetURL(gomock.Any(), "my-link", "https://example.com").Return(nil)

	svc := New(repo, cache, 7)
	link, err := svc.Create(context.Background(), "https://example.com", "my-link")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if link.Code != "my-link" {
		t.Fatalf("expected alias used, got %q", link.Code)
	}
}

func TestCreate_AliasTaken(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := mocks.NewMockLinkRepository(ctrl)
	cache := mocks.NewMockCache(ctrl)

	repo.EXPECT().Create(gomock.Any(), "dup", gomock.Any()).Return(nil, ErrAliasAlreadyExists)

	svc := New(repo, cache, 7)
	_, err := svc.Create(context.Background(), "https://other.com", "dup")
	if !errors.Is(err, domain.ErrAliasTaken) {
		t.Fatalf("expected ErrAliasTaken, got %v", err)
	}
}

func TestCreate_InvalidURL(t *testing.T) {
	ctrl := gomock.NewController(t)
	// No repo/cache calls expected: validation fails before reaching them.
	svc := New(mocks.NewMockLinkRepository(ctrl), mocks.NewMockCache(ctrl), 7)
	cases := []string{"", "ftp://example.com", "not-a-url", "javascript:alert(1)"}
	for _, c := range cases {
		_, err := svc.Create(context.Background(), c, "")
		var ve *ValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("url %q: expected ValidationError, got %v", c, err)
		}
	}
}

func TestCreate_InvalidAlias(t *testing.T) {
	ctrl := gomock.NewController(t)
	svc := New(mocks.NewMockLinkRepository(ctrl), mocks.NewMockCache(ctrl), 7)
	var ve *ValidationError
	if _, err := svc.Create(context.Background(), "https://example.com", "no"); !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError for short alias, got %v", err)
	}
	if _, err := svc.Create(context.Background(), "https://example.com", "api"); !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError for reserved alias, got %v", err)
	}
}

func TestCreate_CollisionRetry(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := mocks.NewMockLinkRepository(ctrl)
	cache := mocks.NewMockCache(ctrl)

	gomock.InOrder(
		repo.EXPECT().Create(gomock.Any(), gomock.Len(7), "https://example.com").
			Return(nil, ErrAliasAlreadyExists),
		repo.EXPECT().Create(gomock.Any(), gomock.Len(7), "https://example.com").
			DoAndReturn(func(_ context.Context, code, url string) (*domain.Link, error) {
				return &domain.Link{Code: code, LongURL: url}, nil
			}),
	)
	cache.EXPECT().SetURL(gomock.Any(), gomock.Any(), "https://example.com").Return(nil)

	svc := New(repo, cache, 7)
	link, err := svc.Create(context.Background(), "https://example.com", "")
	if err != nil {
		t.Fatalf("expected retry to succeed, got %v", err)
	}
	if link == nil {
		t.Fatal("expected a link after retry")
	}
}

func TestResolve_CacheHit(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := mocks.NewMockLinkRepository(ctrl)
	cache := mocks.NewMockCache(ctrl)

	cache.EXPECT().GetURL(gomock.Any(), "abc").Return("https://cached.com", true, nil)
	cache.EXPECT().IncrClick(gomock.Any(), "abc").Return(nil)

	svc := New(repo, cache, 7)
	got, err := svc.Resolve(context.Background(), "abc")
	if err != nil || got != "https://cached.com" {
		t.Fatalf("expected cached url, got %q err=%v", got, err)
	}
}

func TestResolve_CacheMissReadsRepo(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := mocks.NewMockLinkRepository(ctrl)
	cache := mocks.NewMockCache(ctrl)

	cache.EXPECT().GetURL(gomock.Any(), "abc").Return("", false, nil)
	repo.EXPECT().GetByCode(gomock.Any(), "abc").
		Return(&domain.Link{Code: "abc", LongURL: "https://db.com"}, nil)
	cache.EXPECT().SetURL(gomock.Any(), "abc", "https://db.com").Return(nil)
	cache.EXPECT().IncrClick(gomock.Any(), "abc").Return(nil)

	svc := New(repo, cache, 7)
	got, err := svc.Resolve(context.Background(), "abc")
	if err != nil || got != "https://db.com" {
		t.Fatalf("expected db url, got %q err=%v", got, err)
	}
}

func TestResolve_NotFound(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := mocks.NewMockLinkRepository(ctrl)
	cache := mocks.NewMockCache(ctrl)

	cache.EXPECT().GetURL(gomock.Any(), "missing").Return("", false, nil)
	repo.EXPECT().GetByCode(gomock.Any(), "missing").Return(nil, domain.ErrNotFound)

	svc := New(repo, cache, 7)
	if _, err := svc.Resolve(context.Background(), "missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestStats_SumsPending(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := mocks.NewMockLinkRepository(ctrl)
	cache := mocks.NewMockCache(ctrl)

	repo.EXPECT().GetByCode(gomock.Any(), "abc").
		Return(&domain.Link{Code: "abc", Clicks: 10, CreatedAt: time.Now()}, nil)
	cache.EXPECT().PendingClicks(gomock.Any(), "abc").Return(int64(2), nil)

	svc := New(repo, cache, 7)
	link, err := svc.Stats(context.Background(), "abc")
	if err != nil {
		t.Fatal(err)
	}
	if link.Clicks != 12 {
		t.Fatalf("expected 12 clicks (10 db + 2 pending), got %d", link.Clicks)
	}
}

func TestDelete_EvictsCache(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := mocks.NewMockLinkRepository(ctrl)
	cache := mocks.NewMockCache(ctrl)

	repo.EXPECT().Delete(gomock.Any(), "abc").Return(nil)
	cache.EXPECT().DeleteURL(gomock.Any(), "abc").Return(nil)

	svc := New(repo, cache, 7)
	if err := svc.Delete(context.Background(), "abc"); err != nil {
		t.Fatal(err)
	}
}

func TestDelete_NotFound(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := mocks.NewMockLinkRepository(ctrl)
	cache := mocks.NewMockCache(ctrl)

	repo.EXPECT().Delete(gomock.Any(), "abc").Return(domain.ErrNotFound)

	svc := New(repo, cache, 7)
	if err := svc.Delete(context.Background(), "abc"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}
```

- [ ] **Step 4: Run the unit tests**

Run: `go test ./internal/service/ -v`
Expected: all PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/service/service.go internal/service/mocks/ internal/service/service_test.go go.mod go.sum
git commit -m "feat: add service layer with interfaces, generated mocks, and unit tests

Co-Authored-By: Claude Opus 4.8 <noreply@anthropic.com>"
```

---

## Task 6: Postgres repository

**Files:**
- Create: `internal/repository/schema.sql`
- Create: `internal/repository/postgres.go`

- [ ] **Step 1: Write schema.sql**

```sql
CREATE TABLE IF NOT EXISTS links (
    id          BIGSERIAL PRIMARY KEY,
    code        TEXT        NOT NULL UNIQUE,
    long_url    TEXT        NOT NULL,
    clicks      BIGINT      NOT NULL DEFAULT 0,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

- [ ] **Step 2: Write postgres.go**

```go
// Package repository contains the Postgres and Redis adapters.
package repository

import (
	"context"
	_ "embed"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/okatu-loli/go-url-shortener/internal/domain"
	"github.com/okatu-loli/go-url-shortener/internal/service"
)

//go:embed schema.sql
var schemaSQL string

// PostgresRepo implements service.LinkRepository using a pgx pool.
type PostgresRepo struct {
	pool *pgxpool.Pool
}

// NewPostgresRepo connects to Postgres, verifies connectivity, and applies schema.
func NewPostgresRepo(ctx context.Context, dsn string) (*PostgresRepo, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("connect postgres: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	if _, err := pool.Exec(ctx, schemaSQL); err != nil {
		pool.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}
	return &PostgresRepo{pool: pool}, nil
}

// Pool exposes the underlying pool (for health checks and shutdown).
func (r *PostgresRepo) Pool() *pgxpool.Pool { return r.pool }

// Close releases the connection pool.
func (r *PostgresRepo) Close() { r.pool.Close() }

func (r *PostgresRepo) Create(ctx context.Context, code, longURL string) (*domain.Link, error) {
	const q = `INSERT INTO links (code, long_url) VALUES ($1, $2)
	           RETURNING id, code, long_url, clicks, created_at`
	link := &domain.Link{}
	err := r.pool.QueryRow(ctx, q, code, longURL).
		Scan(&link.ID, &link.Code, &link.LongURL, &link.Clicks, &link.CreatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" { // unique_violation
			return nil, service.ErrAliasAlreadyExists
		}
		return nil, fmt.Errorf("insert link: %w", err)
	}
	return link, nil
}

func (r *PostgresRepo) GetByCode(ctx context.Context, code string) (*domain.Link, error) {
	const q = `SELECT id, code, long_url, clicks, created_at FROM links WHERE code = $1`
	link := &domain.Link{}
	err := r.pool.QueryRow(ctx, q, code).
		Scan(&link.ID, &link.Code, &link.LongURL, &link.Clicks, &link.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get link: %w", err)
	}
	return link, nil
}

func (r *PostgresRepo) Delete(ctx context.Context, code string) error {
	const q = `DELETE FROM links WHERE code = $1`
	tag, err := r.pool.Exec(ctx, q, code)
	if err != nil {
		return fmt.Errorf("delete link: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *PostgresRepo) IncrementClicks(ctx context.Context, code string, delta int64) error {
	const q = `UPDATE links SET clicks = clicks + $1 WHERE code = $2`
	if _, err := r.pool.Exec(ctx, q, delta, code); err != nil {
		return fmt.Errorf("increment clicks: %w", err)
	}
	return nil
}
```

- [ ] **Step 3: Verify it compiles**

Run: `go build ./internal/repository/`
Expected: no output. (Add missing modules with `go mod tidy` if prompted.)

- [ ] **Step 4: Commit**

```bash
git add internal/repository/postgres.go internal/repository/schema.sql go.mod go.sum
git commit -m "feat: add postgres repository with embedded schema

Co-Authored-By: Claude Opus 4.8 <noreply@anthropic.com>"
```

---

## Task 7: Redis cache + click counter

**Files:**
- Create: `internal/repository/redis.go`

- [ ] **Step 1: Write redis.go**

```go
package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	urlKeyPrefix   = "url:"
	clickKeyPrefix = "clicks:"
	dirtySetKey    = "clicks:dirty"
	urlCacheTTL    = 24 * time.Hour
)

// RedisCache implements service.Cache and provides the click-counter flush loop.
type RedisCache struct {
	client *redis.Client
}

// NewRedisCache connects to Redis and verifies connectivity.
func NewRedisCache(ctx context.Context, addr, password string) (*RedisCache, error) {
	client := redis.NewClient(&redis.Options{Addr: addr, Password: password})
	if err := client.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("ping redis: %w", err)
	}
	return &RedisCache{client: client}, nil
}

// Client exposes the underlying client (for health checks).
func (c *RedisCache) Client() *redis.Client { return c.client }

// Close closes the Redis client.
func (c *RedisCache) Close() error { return c.client.Close() }

func (c *RedisCache) GetURL(ctx context.Context, code string) (string, bool, error) {
	v, err := c.client.Get(ctx, urlKeyPrefix+code).Result()
	if errors.Is(err, redis.Nil) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return v, true, nil
}

func (c *RedisCache) SetURL(ctx context.Context, code, longURL string) error {
	return c.client.Set(ctx, urlKeyPrefix+code, longURL, urlCacheTTL).Err()
}

func (c *RedisCache) DeleteURL(ctx context.Context, code string) error {
	return c.client.Del(ctx, urlKeyPrefix+code).Err()
}

// IncrClick increments the pending counter and marks the code dirty atomically.
func (c *RedisCache) IncrClick(ctx context.Context, code string) error {
	pipe := c.client.TxPipeline()
	pipe.Incr(ctx, clickKeyPrefix+code)
	pipe.SAdd(ctx, dirtySetKey, code)
	_, err := pipe.Exec(ctx)
	return err
}

// PendingClicks returns the current un-flushed click delta for a code.
func (c *RedisCache) PendingClicks(ctx context.Context, code string) (int64, error) {
	v, err := c.client.Get(ctx, clickKeyPrefix+code).Int64()
	if errors.Is(err, redis.Nil) {
		return 0, nil
	}
	return v, err
}

// FlushFunc applies a click delta for a code to durable storage.
type FlushFunc func(ctx context.Context, code string, delta int64) error

// FlushDirty drains the dirty set, atomically claiming each code's delta via
// GETSET and applying it through flush. Codes are re-marked dirty on failure.
func (c *RedisCache) FlushDirty(ctx context.Context, flush FlushFunc) error {
	codes, err := c.client.SMembers(ctx, dirtySetKey).Result()
	if err != nil {
		return err
	}
	for _, code := range codes {
		// Atomically claim the accumulated delta and reset to 0.
		prev, err := c.client.GetSet(ctx, clickKeyPrefix+code, 0).Int64()
		if errors.Is(err, redis.Nil) {
			prev = 0
		} else if err != nil {
			return err
		}
		// Remove from dirty set; if a concurrent INCR re-adds it, that's fine.
		c.client.SRem(ctx, dirtySetKey, code)
		if prev == 0 {
			continue
		}
		if err := flush(ctx, code, prev); err != nil {
			// Put the delta back so it isn't lost.
			c.client.IncrBy(ctx, clickKeyPrefix+code, prev)
			c.client.SAdd(ctx, dirtySetKey, code)
			return err
		}
	}
	return nil
}
```

- [ ] **Step 2: Verify it compiles**

Run: `go build ./internal/repository/`
Expected: no output.

- [ ] **Step 3: Commit**

```bash
git add internal/repository/redis.go go.mod go.sum
git commit -m "feat: add redis cache and dirty-set click counter

Co-Authored-By: Claude Opus 4.8 <noreply@anthropic.com>"
```

---

## Task 8: HTTP handlers, errors, middleware, router

**Files:**
- Create: `internal/handler/errors.go`
- Create: `internal/handler/handler.go`
- Create: `internal/handler/middleware.go`
- Create: `internal/handler/swagger.go`
- Create: `internal/handler/router.go`

- [ ] **Step 1: Write errors.go**

```go
// Package handler contains the Gin HTTP layer: routing, validation, and JSON
// responses. It depends on the service layer only.
package handler

import "github.com/gin-gonic/gin"

// errorBody is the consistent JSON error envelope.
type errorBody struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

func respondError(c *gin.Context, status int, code, msg string) {
	c.JSON(status, errorBody{Error: msg, Code: code})
}
```

- [ ] **Step 2: Write handler.go**

```go
package handler

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/okatu-loli/go-url-shortener/internal/domain"
	"github.com/okatu-loli/go-url-shortener/internal/service"
)

// Handler holds dependencies for HTTP handlers.
type Handler struct {
	svc     *service.Service
	baseURL string
}

// New builds a Handler.
func New(svc *service.Service, baseURL string) *Handler {
	return &Handler{svc: svc, baseURL: baseURL}
}

type createRequest struct {
	URL         string `json:"url"`
	CustomAlias string `json:"custom_alias"`
}

type createResponse struct {
	Code      string `json:"code"`
	ShortURL  string `json:"short_url"`
	LongURL   string `json:"long_url"`
	Clicks    int64  `json:"clicks"`
	CreatedAt string `json:"created_at"`
}

// CreateLink handles POST /api/v1/links.
func (h *Handler) CreateLink(c *gin.Context) {
	var req createRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, "invalid_body", "request body must be valid JSON")
		return
	}
	link, err := h.svc.Create(c.Request.Context(), req.URL, req.CustomAlias)
	if err != nil {
		h.mapError(c, err)
		return
	}
	c.JSON(http.StatusCreated, createResponse{
		Code:      link.Code,
		ShortURL:  h.baseURL + "/" + link.Code,
		LongURL:   link.LongURL,
		Clicks:    link.Clicks,
		CreatedAt: link.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
	})
}

// Redirect handles GET /:code.
func (h *Handler) Redirect(c *gin.Context) {
	code := c.Param("code")
	longURL, err := h.svc.Resolve(c.Request.Context(), code)
	if err != nil {
		h.mapError(c, err)
		return
	}
	// 302 (not 301) so browsers don't cache the redirect and every click counts.
	c.Redirect(http.StatusFound, longURL)
}

// Stats handles GET /api/v1/links/:code.
func (h *Handler) Stats(c *gin.Context) {
	code := c.Param("code")
	link, err := h.svc.Stats(c.Request.Context(), code)
	if err != nil {
		h.mapError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"code":       link.Code,
		"long_url":   link.LongURL,
		"clicks":     link.Clicks,
		"created_at": link.CreatedAt,
	})
}

// DeleteLink handles DELETE /api/v1/links/:code.
func (h *Handler) DeleteLink(c *gin.Context) {
	code := c.Param("code")
	if err := h.svc.Delete(c.Request.Context(), code); err != nil {
		h.mapError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) mapError(c *gin.Context, err error) {
	var ve *service.ValidationError
	switch {
	case errors.As(err, &ve):
		respondError(c, http.StatusBadRequest, "validation_error", ve.Error())
	case errors.Is(err, domain.ErrNotFound):
		respondError(c, http.StatusNotFound, "not_found", "link not found")
	case errors.Is(err, domain.ErrAliasTaken):
		respondError(c, http.StatusConflict, "alias_taken", "custom alias already in use")
	default:
		respondError(c, http.StatusInternalServerError, "internal_error", "something went wrong")
	}
}

// HealthChecker is satisfied by anything that can report readiness.
type HealthChecker func(ctx context.Context) error

// Health handles GET /healthz.
func (h *Handler) Health(check HealthChecker) gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := check(c.Request.Context()); err != nil {
			respondError(c, http.StatusServiceUnavailable, "unhealthy", err.Error())
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	}
}
```

- [ ] **Step 3: Write middleware.go**

```go
package handler

import (
	"log/slog"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// RequestLogger logs each request with method, path, status, latency, and a
// generated request id, using the provided slog logger.
func RequestLogger(logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		reqID := uuid.NewString()
		c.Header("X-Request-ID", reqID)
		c.Next()
		logger.Info("http_request",
			slog.String("request_id", reqID),
			slog.String("method", c.Request.Method),
			slog.String("path", c.Request.URL.Path),
			slog.Int("status", c.Writer.Status()),
			slog.Duration("latency", time.Since(start)),
			slog.String("client_ip", c.ClientIP()),
		)
	}
}

// Recovery converts panics into a 500 JSON error and logs them.
func Recovery(logger *slog.Logger) gin.HandlerFunc {
	return gin.CustomRecovery(func(c *gin.Context, recovered any) {
		logger.Error("panic_recovered", slog.Any("error", recovered))
		respondError(c, 500, "internal_error", "something went wrong")
	})
}
```

This uses `github.com/google/uuid`; add it:

```bash
go get github.com/google/uuid@latest
```

- [ ] **Step 4: Write swagger.go**

```go
package handler

// swaggerHTML serves a minimal Swagger UI that loads the spec from /openapi.yaml.
// UI assets are loaded from a CDN to keep the repository lean.
const swaggerHTML = `<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="UTF-8">
  <title>go-url-shortener API</title>
  <link rel="stylesheet" href="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5/swagger-ui.css">
</head>
<body>
  <div id="swagger-ui"></div>
  <script src="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5/swagger-ui-bundle.js"></script>
  <script>
    window.onload = () => {
      window.ui = SwaggerUIBundle({ url: '/openapi.yaml', dom_id: '#swagger-ui' });
    };
  </script>
</body>
</html>`
```

- [ ] **Step 5: Write router.go**

```go
package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// RouterDeps bundles what the router needs.
type RouterDeps struct {
	Handler     *Handler
	Logger      *slog.Logger
	Health      HealthChecker
	OpenAPIPath string
}

// NewRouter builds the Gin engine with all routes and middleware.
func NewRouter(d RouterDeps) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(Recovery(d.Logger), RequestLogger(d.Logger))

	r.GET("/healthz", d.Handler.Health(d.Health))
	r.GET("/swagger", func(c *gin.Context) {
		c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(swaggerHTML))
	})
	r.StaticFile("/openapi.yaml", d.OpenAPIPath)

	api := r.Group("/api/v1")
	{
		api.POST("/links", d.Handler.CreateLink)
		api.GET("/links/:code", d.Handler.Stats)
		api.DELETE("/links/:code", d.Handler.DeleteLink)
	}

	r.GET("/:code", d.Handler.Redirect)
	return r
}
```

Add the missing `slog` import to router.go (it is referenced in `RouterDeps`):

```go
import (
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
)
```

- [ ] **Step 6: Verify it compiles**

Run: `go build ./internal/handler/`
Expected: no output. If Gin panics later about route conflict between `/:code` and `/healthz`, that is a runtime check verified in Task 11.

- [ ] **Step 7: Commit**

```bash
git add internal/handler/ go.mod go.sum
git commit -m "feat: add gin handlers, middleware, router, and swagger UI

Co-Authored-By: Claude Opus 4.8 <noreply@anthropic.com>"
```

---

## Task 9: main.go wiring + graceful shutdown + flusher

**Files:**
- Create: `cmd/server/main.go`

- [ ] **Step 1: Write main.go**

```go
// Command server wires together config, repositories, the service, the HTTP
// router, the background click flusher, and graceful shutdown.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/okatu-loli/go-url-shortener/internal/config"
	"github.com/okatu-loli/go-url-shortener/internal/handler"
	"github.com/okatu-loli/go-url-shortener/internal/repository"
	"github.com/okatu-loli/go-url-shortener/internal/service"
)

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", slog.Any("error", err))
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	startCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	repo, err := repository.NewPostgresRepo(startCtx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer repo.Close()

	cache, err := repository.NewRedisCache(startCtx, cfg.RedisAddr, cfg.RedisPassword)
	if err != nil {
		return err
	}
	defer cache.Close()

	svc := service.New(repo, cache, cfg.ShortCodeLength)
	h := handler.New(svc, cfg.BaseURL)

	health := func(ctx context.Context) error {
		if err := repo.Pool().Ping(ctx); err != nil {
			return err
		}
		return cache.Client().Ping(ctx).Err()
	}

	router := handler.NewRouter(handler.RouterDeps{
		Handler:     h,
		Logger:      logger,
		Health:      health,
		OpenAPIPath: "api/openapi.yaml",
	})

	srv := &http.Server{Addr: ":" + cfg.Port, Handler: router}

	// Background click flusher.
	flushDone := make(chan struct{})
	go func() {
		defer close(flushDone)
		ticker := time.NewTicker(cfg.FlushInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := cache.FlushDirty(context.Background(), repo.IncrementClicks); err != nil {
					logger.Warn("flush_clicks_failed", slog.Any("error", err))
				}
			}
		}
	}()

	// Start server.
	serverErr := make(chan error, 1)
	go func() {
		logger.Info("server_starting", slog.String("addr", srv.Addr))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	select {
	case err := <-serverErr:
		return err
	case <-ctx.Done():
		logger.Info("shutdown_initiated")
	}

	// Graceful shutdown.
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer shutdownCancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Warn("http_shutdown_error", slog.Any("error", err))
	}

	<-flushDone // wait for the flusher goroutine to exit

	// Final flush so no counts are lost.
	if err := cache.FlushDirty(context.Background(), repo.IncrementClicks); err != nil {
		logger.Warn("final_flush_failed", slog.Any("error", err))
	}

	logger.Info("shutdown_complete")
	return nil
}
```

- [ ] **Step 2: Tidy and build the whole module**

Run: `go mod tidy && go build ./...`
Expected: no output.

- [ ] **Step 3: Run the full unit test suite**

Run: `go test ./...`
Expected: PASS (integration test excluded — it has a build tag).

- [ ] **Step 4: Commit**

```bash
git add cmd/server/main.go go.mod go.sum
git commit -m "feat: wire server with graceful shutdown and click flusher

Co-Authored-By: Claude Opus 4.8 <noreply@anthropic.com>"
```

---

## Task 10: OpenAPI spec

**Files:**
- Create: `api/openapi.yaml`

- [ ] **Step 1: Write openapi.yaml**

```yaml
openapi: 3.0.3
info:
  title: go-url-shortener API
  description: A production-quality URL shortener REST API.
  version: 1.0.0
  license:
    name: MIT
servers:
  - url: http://localhost:8080
paths:
  /api/v1/links:
    post:
      summary: Create a short link
      requestBody:
        required: true
        content:
          application/json:
            schema:
              type: object
              required: [url]
              properties:
                url:
                  type: string
                  example: https://example.com/some/very/long/path
                custom_alias:
                  type: string
                  example: my-link
      responses:
        '201':
          description: Created
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/LinkResponse'
        '400':
          description: Validation error
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Error' }
        '409':
          description: Custom alias already taken
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Error' }
  /api/v1/links/{code}:
    get:
      summary: Get link stats
      parameters:
        - name: code
          in: path
          required: true
          schema: { type: string }
      responses:
        '200':
          description: Stats
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Stats' }
        '404':
          description: Not found
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Error' }
    delete:
      summary: Delete a link
      parameters:
        - name: code
          in: path
          required: true
          schema: { type: string }
      responses:
        '204':
          description: Deleted
        '404':
          description: Not found
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Error' }
  /{code}:
    get:
      summary: Redirect to the long URL
      parameters:
        - name: code
          in: path
          required: true
          schema: { type: string }
      responses:
        '302':
          description: Redirect to the target URL
        '404':
          description: Not found
  /healthz:
    get:
      summary: Health check
      responses:
        '200':
          description: Service healthy
components:
  schemas:
    LinkResponse:
      type: object
      properties:
        code: { type: string }
        short_url: { type: string }
        long_url: { type: string }
        clicks: { type: integer, format: int64 }
        created_at: { type: string, format: date-time }
    Stats:
      type: object
      properties:
        code: { type: string }
        long_url: { type: string }
        clicks: { type: integer, format: int64 }
        created_at: { type: string, format: date-time }
    Error:
      type: object
      properties:
        error: { type: string }
        code: { type: string }
```

- [ ] **Step 2: Commit**

```bash
git add api/openapi.yaml
git commit -m "docs: add OpenAPI 3 specification

Co-Authored-By: Claude Opus 4.8 <noreply@anthropic.com>"
```

---

## Task 11: Integration test (testcontainers)

**Files:**
- Create: `test/integration_test.go`

- [ ] **Step 1: Add testcontainers modules**

```bash
go get github.com/testcontainers/testcontainers-go@latest
go get github.com/testcontainers/testcontainers-go/modules/postgres@latest
go get github.com/testcontainers/testcontainers-go/modules/redis@latest
```

- [ ] **Step 2: Write integration_test.go**

```go
//go:build integration

// Package integration exercises the full stack against real Postgres and Redis
// containers. Run with: go test -tags=integration ./test/...
package integration

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	tcredis "github.com/testcontainers/testcontainers-go/modules/redis"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/okatu-loli/go-url-shortener/internal/handler"
	"github.com/okatu-loli/go-url-shortener/internal/repository"
	"github.com/okatu-loli/go-url-shortener/internal/service"
	"log/slog"
	"io"
)

func TestEndToEnd(t *testing.T) {
	ctx := context.Background()

	pgC, err := tcpostgres.Run(ctx, "postgres:16-alpine",
		tcpostgres.WithDatabase("shortener"),
		tcpostgres.WithUsername("postgres"),
		tcpostgres.WithPassword("postgres"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).WithStartupTimeout(60*time.Second)),
	)
	if err != nil {
		t.Fatalf("start postgres: %v", err)
	}
	defer pgC.Terminate(ctx)

	dsn, err := pgC.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}

	redisC, err := tcredis.Run(ctx, "redis:7-alpine")
	if err != nil {
		t.Fatalf("start redis: %v", err)
	}
	defer redisC.Terminate(ctx)

	redisAddr, err := redisC.Endpoint(ctx, "")
	if err != nil {
		t.Fatal(err)
	}

	repo, err := repository.NewPostgresRepo(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()

	cache, err := repository.NewRedisCache(ctx, redisAddr, "")
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Close()

	svc := service.New(repo, cache, 7)
	h := handler.New(svc, "http://localhost:8080")
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	router := handler.NewRouter(handler.RouterDeps{
		Handler: h, Logger: logger,
		Health:      func(ctx context.Context) error { return nil },
		OpenAPIPath: "../api/openapi.yaml",
	})

	srv := httptest.NewServer(router)
	defer srv.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}

	// Create
	resp, err := client.Post(srv.URL+"/api/v1/links", "application/json",
		strings.NewReader(`{"url":"https://example.com","custom_alias":"e2e"}`))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create: expected 201, got %d", resp.StatusCode)
	}
	resp.Body.Close()

	// Redirect (counts a click)
	resp, err = client.Get(srv.URL + "/e2e")
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("redirect: expected 302, got %d", resp.StatusCode)
	}
	if loc := resp.Header.Get("Location"); loc != "https://example.com" {
		t.Fatalf("redirect: expected location https://example.com, got %q", loc)
	}
	resp.Body.Close()

	// Stats should reflect the pending click immediately (sums Redis delta)
	resp, err = client.Get(srv.URL + "/api/v1/links/e2e")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(body), `"clicks":1`) {
		t.Fatalf("stats: expected clicks:1, got %s", string(body))
	}

	// Delete
	req, _ := http.NewRequest(http.MethodDelete, srv.URL+"/api/v1/links/e2e", nil)
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete: expected 204, got %d", resp.StatusCode)
	}
	resp.Body.Close()

	// Now resolving should 404
	resp, err = client.Get(srv.URL + "/e2e")
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("after delete: expected 404, got %d", resp.StatusCode)
	}
	resp.Body.Close()
}
```

- [ ] **Step 3: Run the integration test (requires Docker)**

Run: `go test -tags=integration ./test/... -v`
Expected: PASS. This also confirms the Gin router accepts `/:code` alongside `/healthz`, `/swagger`, and `/api/v1/...` without conflict.

- [ ] **Step 4: Tidy and commit**

```bash
go mod tidy
git add test/integration_test.go go.mod go.sum
git commit -m "test: add end-to-end integration test with testcontainers

Co-Authored-By: Claude Opus 4.8 <noreply@anthropic.com>"
```

---

## Task 12: Dockerfile, docker-compose, .env.example

**Files:**
- Create: `Dockerfile`
- Create: `docker-compose.yml`
- Create: `.env.example`

- [ ] **Step 1: Write Dockerfile**

```dockerfile
# syntax=docker/dockerfile:1

FROM golang:1.26-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /server ./cmd/server

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=builder /server /server
COPY api/openapi.yaml /app/api/openapi.yaml
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/server"]
```

- [ ] **Step 2: Write docker-compose.yml**

```yaml
services:
  postgres:
    image: postgres:16-alpine
    environment:
      POSTGRES_USER: postgres
      POSTGRES_PASSWORD: postgres
      POSTGRES_DB: shortener
    ports:
      - "5432:5432"
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U postgres"]
      interval: 5s
      timeout: 3s
      retries: 5
    volumes:
      - pgdata:/var/lib/postgresql/data

  redis:
    image: redis:7-alpine
    ports:
      - "6379:6379"
    healthcheck:
      test: ["CMD", "redis-cli", "ping"]
      interval: 5s
      timeout: 3s
      retries: 5

  api:
    build: .
    ports:
      - "8080:8080"
    environment:
      PORT: "8080"
      DATABASE_URL: "postgres://postgres:postgres@postgres:5432/shortener?sslmode=disable"
      REDIS_ADDR: "redis:6379"
      BASE_URL: "http://localhost:8080"
      LOG_LEVEL: "info"
    depends_on:
      postgres:
        condition: service_healthy
      redis:
        condition: service_healthy

volumes:
  pgdata:
```

- [ ] **Step 3: Write .env.example**

```bash
PORT=8080
DATABASE_URL=postgres://postgres:postgres@localhost:5432/shortener?sslmode=disable
REDIS_ADDR=localhost:6379
REDIS_PASSWORD=
BASE_URL=http://localhost:8080
SHORTCODE_LENGTH=7
FLUSH_INTERVAL=5s
LOG_LEVEL=info
SHUTDOWN_TIMEOUT=10s
```

- [ ] **Step 4: Verify compose builds and boots**

Run: `docker compose up --build -d && sleep 5 && curl -s localhost:8080/healthz`
Expected: `{"status":"ok"}`. Then `docker compose down`.

- [ ] **Step 5: Commit**

```bash
git add Dockerfile docker-compose.yml .env.example
git commit -m "build: add multi-stage Dockerfile and docker-compose

Co-Authored-By: Claude Opus 4.8 <noreply@anthropic.com>"
```

---

## Task 13: Makefile

**Files:**
- Create: `Makefile`

- [ ] **Step 1: Write Makefile**

```makefile
.PHONY: run test test-integration lint docker-up docker-down tidy

run:
	go run ./cmd/server

test:
	go test ./...

test-integration:
	go test -tags=integration ./test/... -v

lint:
	go vet ./...
	gofmt -l .

docker-up:
	docker compose up --build

docker-down:
	docker compose down

tidy:
	go mod tidy
```

- [ ] **Step 2: Verify targets**

Run: `make lint && make test`
Expected: vet clean, gofmt lists no files, tests PASS.

- [ ] **Step 3: Commit**

```bash
git add Makefile
git commit -m "build: add Makefile with run/test/lint/docker targets

Co-Authored-By: Claude Opus 4.8 <noreply@anthropic.com>"
```

---

## Task 14: LICENSE + README

**Files:**
- Create: `LICENSE`
- Create: `README.md`

- [ ] **Step 1: Write MIT LICENSE**

Use the standard MIT license text with `Copyright (c) 2026 okatu-loli`.

- [ ] **Step 2: Write README.md**

Include these sections (full content, not placeholders):
- Title + one-paragraph description.
- Tech stack list.
- Architecture mermaid diagram:

```mermaid
flowchart TD
    Client -->|HTTP| Gin[Handler layer - Gin]
    Gin --> Service[Service layer]
    Service --> Repo[(LinkRepository)]
    Service --> Cache[(Cache)]
    Repo --> Postgres[(PostgreSQL)]
    Cache --> Redis[(Redis)]
    Flusher[Background flusher] -->|batched UPDATE| Postgres
    Redis -->|GETSET delta| Flusher
```

- Local run instructions (start Postgres+Redis via compose deps, `make run`).
- Docker run instructions (`make docker-up`, one command).
- Full API reference with curl examples for each endpoint:

```bash
# Create
curl -X POST localhost:8080/api/v1/links -H 'Content-Type: application/json' \
  -d '{"url":"https://example.com","custom_alias":"demo"}'

# Redirect (follow)
curl -iL localhost:8080/demo

# Stats
curl localhost:8080/api/v1/links/demo

# Delete
curl -X DELETE localhost:8080/api/v1/links/demo
```

- Swagger UI note: visit `http://localhost:8080/swagger`.
- "Design decisions" section covering: layering (interfaces enable mocked unit
  tests + swappable backends), caching (Redis read cache with TTL + backfill on
  miss), and the concurrency approach (Redis INCR + dirty-set + GETSET atomic
  claim + async/shutdown flush; 302 over 301 so clicks always count).

- [ ] **Step 3: Verify README renders (no broken mermaid fences) and commit**

```bash
git add LICENSE README.md
git commit -m "docs: add MIT license and professional README

Co-Authored-By: Claude Opus 4.8 <noreply@anthropic.com>"
```

---

## Task 15: Final verification and publish

**Files:** none (verification + git/remote).

- [ ] **Step 1: Full clean verification**

Run:
```bash
go mod tidy
go vet ./...
gofmt -l .
go test ./...
```
Expected: vet clean, gofmt prints nothing, all unit tests PASS.

- [ ] **Step 2: Confirm data/ is not tracked**

Run: `git status --porcelain | grep -c '^?? data/' || true`
Expected: `0` (data/ ignored).

- [ ] **Step 3: Review commit history**

Run: `git log --oneline`
Expected: ~14 logical commits telling a clear story.

- [ ] **Step 4: Create public repo and push (gh is authenticated as okatu-loli)**

```bash
git branch -M main
gh repo create go-url-shortener --public --source=. --remote=origin --push
```

If `gh` is not authenticated, print these exact commands instead:
```bash
git branch -M main
git remote add origin https://github.com/okatu-loli/go-url-shortener.git
git push -u origin main
```

- [ ] **Step 5: Verify the repo is live**

Run: `gh repo view okatu-loli/go-url-shortener --web` (or print the URL).

---

## Self-Review Notes

- **Spec coverage:** Gin ✓, Postgres pgx ✓, Redis cache ✓, three layers ✓, all four
  endpoints ✓ (Task 8), concurrency-safe counting ✓ (Tasks 7+9), validation ✓,
  status codes + JSON errors ✓, slog ✓, env config ✓, graceful shutdown ✓, unit
  tests w/ mocked repo ✓ (Task 5), integration test ✓ (Task 11), OpenAPI+Swagger
  UI ✓ (Tasks 8+10), multi-stage Dockerfile + compose ✓ (Task 12), Makefile ✓
  (Task 13), README w/ mermaid + curl + design decisions ✓ (Task 14), .gitignore
  + MIT + logical commits + gh publish ✓ (Tasks 1–15).
- **Type consistency:** `LinkRepository` and `Cache` method sets are identical
  across service.go, mocks.go, postgres.go, and redis.go. `service.ErrAliasAlreadyExists`
  is produced by the Postgres repo and consumed by the service. `FlushFunc`
  signature matches `repo.IncrementClicks`.
- **Reserved-word note:** the redirect route `/:code` coexists with `/healthz`,
  `/swagger`, `/openapi.yaml`, and the `/api/v1` group; modern Gin supports static
  + param routes at the same level. Verified at runtime in Task 11.
```
