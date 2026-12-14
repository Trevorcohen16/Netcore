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

	"github.com/Trevorcohen16/Netcore/backend/internal/config"
	"github.com/Trevorcohen16/Netcore/backend/internal/httpapi"
	"github.com/Trevorcohen16/Netcore/backend/migrations"
	"github.com/Trevorcohen16/Netcore/backend/internal/store"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg := config.Load()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	db, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("database connection failed", "error", err)
		os.Exit(1)
	}
	defer db.Close()

	migrationCtx, migrationCancel := context.WithTimeout(ctx, 30*time.Second)
	if err := migrations.Apply(migrationCtx, db); err != nil {
		migrationCancel()
		logger.Error("database migrations failed", "error", err)
		os.Exit(1)
	}
	migrationCancel()

	server := &http.Server{
		Addr: cfg.HTTPAddr, Handler: httpapi.NewWithCookieSecure(db, cfg.Environment == "production"),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second,
	}
	go func() {
		logger.Info("Netcore API starting", "addr", cfg.HTTPAddr, "environment", cfg.Environment)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("HTTP server failed", "error", err)
			stop()
		}
	}()
	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "error", err)
	}
	logger.Info("Netcore API stopped")
}
