package main

import (
	"context"
	"encoding/json"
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
	hostname,_:=os.Hostname()
	workerID:=hostname+"-"+time.Now().UTC().Format("20060102T150405")+"-"+strconv.Itoa(os.Getpid())
	activeKeyID:=strings.TrimSpace(os.Getenv("NETCORE_WEBHOOK_ENCRYPTION_KEY_ID"))
	if activeKeyID=="" { activeKeyID="primary" }
	var webhookKeys map[string]string
	if encoded:=strings.TrimSpace(os.Getenv("NETCORE_WEBHOOK_ENCRYPTION_KEYS")); encoded!="" {
		if configErr:=json.Unmarshal([]byte(encoded),&webhookKeys); configErr!=nil {
			logger.Error("webhook encryption keyring configuration is invalid","error","expected a JSON object")
			webhookKeys=nil
		}
	} else if legacy:=strings.TrimSpace(os.Getenv("NETCORE_WEBHOOK_ENCRYPTION_KEY")); legacy!="" {
		webhookKeys=map[string]string{activeKeyID:legacy}
	}
	if len(webhookKeys)>0 {
		keyring,keyErr:=notification.NewSecretKeyring(activeKeyID,webhookKeys)
		if keyErr!=nil {
			logger.Error("webhook delivery disabled: encryption keyring is invalid","error",keyErr)
		} else {
			webhookDispatcher,dispatchErr:=notification.NewWebhookDispatcher(pool,keyring,notification.NewWebhookSender(nil),workerID)
			if dispatchErr!=nil { logger.Error("webhook dispatcher initialization failed","error",dispatchErr); os.Exit(1) }
			dispatchers=append(dispatchers,webhookDispatcher)
			go func() {
				if runErr := webhookDispatcher.Run(ctx, 5*time.Second); runErr != nil {
					logger.Error("webhook delivery poller stopped", "error", runErr)
				}
			}()
			logger.Info("signed webhook delivery enabled")
		}
	} else {
		logger.Info("signed webhook delivery disabled: encryption keyring is not configured")
	}
	// Construct the composite only after optional dispatchers have been registered.
	dispatcher:=notification.CompositeDispatcher{Dispatchers:dispatchers}
	worker,err:=notification.New(pool,dispatcher,notification.Options{WorkerID:workerID,Logger:logger})
	if err!=nil { logger.Error("notification worker initialization failed","error",err); os.Exit(1) }
	logger.Info("Netcore notification worker starting","worker_id",workerID)
	if err:=worker.Run(ctx); err!=nil && !errors.Is(err,context.Canceled) {
		logger.Error("notification worker stopped unexpectedly","error",err); os.Exit(1)
	}
	logger.Info("Netcore notification worker stopped")
}
