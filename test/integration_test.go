//go:build integration

// Package integration exercises the full stack against real Postgres and Redis
// containers. Run with: go test -tags=integration ./test/...
package integration

import (
	"context"
	"io"
	"log/slog"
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
