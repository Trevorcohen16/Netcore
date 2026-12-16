package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/Trevorcohen16/Netcore/backend/internal/notification"
	"github.com/Trevorcohen16/Netcore/backend/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout,nil))
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" { logger.Error("DATABASE_URL is required"); os.Exit(1) }

	ctx, stop := signal.NotifyContext(context.Background(),syscall.SIGINT,syscall.SIGTERM)
	defer stop()
	pool, err := pgxpool.New(ctx,databaseURL)
	if err != nil { logger.Error("database pool initialization failed","error",err); os.Exit(1) }
	defer pool.Close()
	migrationCtx,cancelMigrations := context.WithTimeout(ctx,30*time.Second)
	if err:=migrations.Apply(migrationCtx,pool); err!=nil {
		cancelMigrations(); logger.Error("database migrations failed","error",err); os.Exit(1)
	}
	cancelMigrations()

	dispatcher,err:=notification.NewInboxDispatcher(pool)
	if err!=nil { logger.Error("notification dispatcher initialization failed","error",err); os.Exit(1) }
	hostname,_:=os.Hostname()
	workerID:=hostname+"-"+time.Now().UTC().Format("20060102T150405")+"-"+strconv.Itoa(os.Getpid())
	worker,err:=notification.New(pool,dispatcher,notification.Options{WorkerID:workerID,Logger:logger})
	if err!=nil { logger.Error("notification worker initialization failed","error",err); os.Exit(1) }
	logger.Info("Netcore notification worker starting","worker_id",workerID)
	if err:=worker.Run(ctx); err!=nil && !errors.Is(err,context.Canceled) {
		logger.Error("notification worker stopped unexpectedly","error",err); os.Exit(1)
	}
	logger.Info("Netcore notification worker stopped")
}
