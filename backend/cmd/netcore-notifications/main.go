package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
    "strings"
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

	inboxDispatcher,err:=notification.NewInboxDispatcher(pool)
	if err!=nil { logger.Error("notification dispatcher initialization failed","error",err); os.Exit(1) }
	dispatchers:=[]notification.Dispatcher{inboxDispatcher}
	smtpHost:=strings.TrimSpace(os.Getenv("NETCORE_SMTP_HOST"))
	if smtpHost!="" {
		sender,configErr:=notification.NewSMTPSender(notification.SMTPConfig{
			Host:smtpHost,Port:os.Getenv("NETCORE_SMTP_PORT"),Username:os.Getenv("NETCORE_SMTP_USERNAME"),
			Password:os.Getenv("NETCORE_SMTP_PASSWORD"),From:os.Getenv("NETCORE_SMTP_FROM"),
		})
		if configErr!=nil { logger.Error("SMTP configuration is invalid","error",configErr); os.Exit(1) }
		emailDispatcher,dispatchErr:=notification.NewEmailDispatcher(pool,sender)
		if dispatchErr!=nil { logger.Error("email dispatcher initialization failed","error",dispatchErr); os.Exit(1) }
		dispatchers=append(dispatchers,emailDispatcher)
		logger.Info("notification email delivery enabled")
	} else {
		logger.Info("notification email delivery disabled; NETCORE_SMTP_HOST is not configured")
	}
	dispatcher:=notification.CompositeDispatcher{Dispatchers:dispatchers}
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
