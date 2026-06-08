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
