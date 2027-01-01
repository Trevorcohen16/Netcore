package notification

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Event is the immutable, tenant-scoped event claimed from the transactional outbox.
type Event struct {
	ID             string          `json:"id"`
	OrganizationID string          `json:"organization_id"`
	Type           string          `json:"event_type"`
	AggregateID    string          `json:"aggregate_id"`
	Payload        json.RawMessage `json:"payload"`
	Attempts       int             `json:"attempts"`
}

// Dispatcher performs delivery outside the database transaction.
type Dispatcher interface {
	Dispatch(context.Context, Event) error
}

// PermanentError marks a delivery error that should not be retried.
type PermanentError struct{ Err error }
func (e PermanentError) Error() string { return e.Err.Error() }
func (e PermanentError) Unwrap() error { return e.Err }

type store interface {
	Claim(context.Context, string, int, time.Duration) ([]Event, error)
	Complete(context.Context, string, string) error
	Retry(context.Context, string, string, time.Time, string, bool) error
}

// Worker claims bounded batches, dispatches without holding DB locks, and
// acknowledges only while it still owns the lease.
type Worker struct {
	store store
	dispatcher Dispatcher
	logger *slog.Logger
	workerID string
	batchSize int
	concurrency int
	lease time.Duration
	poll time.Duration
	maxAttempts int
	baseBackoff time.Duration
	maxBackoff time.Duration
}

type Options struct {
	WorkerID string
	BatchSize int
	Concurrency int
	Lease time.Duration
	PollInterval time.Duration
	MaxAttempts int
	BaseBackoff time.Duration
	MaxBackoff time.Duration
	Logger *slog.Logger
}

func New(pool *pgxpool.Pool, dispatcher Dispatcher, options Options) (*Worker, error) {
	if pool == nil || dispatcher == nil { return nil, errors.New("database pool and dispatcher are required") }
	if options.WorkerID == "" { return nil, errors.New("worker ID is required") }
	if options.BatchSize == 0 { options.BatchSize = 20 }
	if options.Concurrency == 0 { options.Concurrency = 4 }
	if options.Lease == 0 { options.Lease = 2 * time.Minute }
	if options.PollInterval == 0 { options.PollInterval = 5 * time.Second }
	if options.MaxAttempts == 0 { options.MaxAttempts = 8 }
	if options.BaseBackoff == 0 { options.BaseBackoff = 5 * time.Second }
	if options.MaxBackoff == 0 { options.MaxBackoff = 30 * time.Minute }
	if options.BatchSize < 1 || options.BatchSize > 100 || options.Concurrency < 1 || options.Concurrency > 20 ||
		options.Lease < 10*time.Second || options.PollInterval < time.Second || options.MaxAttempts < 1 ||
		options.BaseBackoff < time.Second || options.MaxBackoff < options.BaseBackoff {
		return nil, errors.New("invalid notification worker options")
	}
	if options.Logger == nil { options.Logger = slog.Default() }
	return &Worker{store: pgStore{pool}, dispatcher: dispatcher, logger: options.Logger, workerID: options.WorkerID,
		batchSize: options.BatchSize, concurrency: options.Concurrency, lease: options.Lease,
		poll: options.PollInterval, maxAttempts: options.MaxAttempts, baseBackoff: options.BaseBackoff,
		maxBackoff: options.MaxBackoff}, nil
}

// Run polls until ctx is cancelled. It waits for active deliveries before returning.
func (w *Worker) Run(ctx context.Context) error {
	ticker := time.NewTicker(w.poll)
	defer ticker.Stop()
	for {
		if err := w.runBatch(ctx); err != nil && ctx.Err() == nil {
			w.logger.Error("notification batch failed", "error", err)
		}
		select {
		case <-ctx.Done(): return nil
		case <-ticker.C:
		}
	}
}

func (w *Worker) runBatch(ctx context.Context) error {
	events, err := w.store.Claim(ctx, w.workerID, w.batchSize, w.lease)
	if err != nil { return err }
	sem := make(chan struct{}, w.concurrency)
	var wg sync.WaitGroup
	for _, event := range events {
		if ctx.Err() != nil { break }
		sem <- struct{}{}
		wg.Add(1)
		go func(item Event) {
			defer wg.Done()
			defer func(){ <-sem }()
			w.process(ctx, item)
		}(event)
	}
	wg.Wait()
	return nil
}

func (w *Worker) process(ctx context.Context, event Event) {
	deliveryCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	err := w.dispatcher.Dispatch(deliveryCtx, event)
	if err == nil {
		if err := w.store.Complete(ctx, event.ID, w.workerID); err != nil {
			w.logger.Error("notification acknowledgement failed", "event_id", event.ID, "error", err)
		}
		return
	}
	permanent := false
	var permanentErr PermanentError
	var permanentPtr *PermanentError
	if errors.As(err, &permanentErr) || errors.As(err, &permanentPtr) { permanent = true }
	terminal := permanent || event.Attempts >= w.maxAttempts
	next := time.Now().Add(w.backoff(event.Attempts))
	// Do not persist provider error strings: they can contain recipient or secret data.
	safeError := "delivery_failed"
	if permanent { safeError = "permanent_delivery_failure" }
	if terminal && !permanent { safeError = "maximum_attempts_exceeded" }
	if err := w.store.Retry(ctx, event.ID, w.workerID, next, safeError, terminal); err != nil {
		w.logger.Error("notification retry update failed", "event_id", event.ID, "error", err)
	}
}

func (w *Worker) backoff(attempt int) time.Duration {
	if attempt < 1 { attempt = 1 }
	d := w.baseBackoff
	for i:=1; i<attempt && d<w.maxBackoff; i++ {
		if d > w.maxBackoff/2 { d=w.maxBackoff; break }
		d *= 2
	}
	if d > w.maxBackoff { d=w.maxBackoff }
	// Bounded +/- 20% jitter prevents synchronized retry storms.
	factor := 0.8 + rand.Float64()*0.4
	return time.Duration(float64(d)*factor)
}

type pgStore struct{ pool *pgxpool.Pool }

func (s pgStore) Claim(ctx context.Context, owner string, limit int, lease time.Duration) ([]Event, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil { return nil, err }
	defer func(){ _ = tx.Rollback(ctx) }()
	rows, err := tx.Query(ctx, `WITH due AS MATERIALIZED (
		SELECT id, organization_id, status FROM notification_outbox
		WHERE (status='pending' AND available_at<=now())
		   OR (status='processing' AND lease_expires_at<=now())
		ORDER BY available_at,created_at
		LIMIT $1 FOR UPDATE SKIP LOCKED
	), abandoned AS (
		UPDATE notification_delivery_attempts a
		SET status='abandoned', completed_at=now(),
		    duration_ms=GREATEST(0, (EXTRACT(EPOCH FROM (now()-a.started_at)) * 1000)::bigint),
		    error_code='worker_lease_expired'
		FROM due
		WHERE due.status='processing' AND a.organization_id=due.organization_id
		  AND a.outbox_id=due.id AND a.status='started'
		RETURNING a.id
	), claimed AS (
		UPDATE notification_outbox o
		SET status='processing', lease_owner=$2, lease_expires_at=now()+$3 * interval '1 millisecond',
		    attempts=o.attempts+1, last_attempt_at=now(), failed_at=NULL, last_error=NULL
		FROM due WHERE o.id=due.id AND o.organization_id=due.organization_id
		RETURNING o.id,o.organization_id,o.event_type,o.aggregate_id,o.payload,o.attempts
	), logged AS (
		INSERT INTO notification_delivery_attempts (organization_id,outbox_id,attempt_number,worker_id,status)
		SELECT organization_id,id,attempts,$2,'started' FROM claimed
		RETURNING outbox_id,organization_id
	)
	SELECT c.id::text,c.organization_id::text,c.event_type,c.aggregate_id::text,c.payload,c.attempts
	FROM claimed c JOIN logged l ON l.organization_id=c.organization_id AND l.outbox_id=c.id`,
		limit, owner, lease.Milliseconds())
	if err != nil { return nil, err }
	defer rows.Close()
	items:=make([]Event,0)
	for rows.Next() {
		var item Event
		if err:=rows.Scan(&item.ID,&item.OrganizationID,&item.Type,&item.AggregateID,&item.Payload,&item.Attempts); err!=nil { return nil,err }
		items=append(items,item)
	}
	if err:=rows.Err(); err!=nil { return nil,err }
	rows.Close()
	if err:=tx.Commit(ctx); err!=nil { return nil,err }
	return items,nil
}

func (s pgStore) Complete(ctx context.Context, id, owner string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil { return err }
	defer func(){ _ = tx.Rollback(ctx) }()
	var organizationID string
	var attempt int
	err = tx.QueryRow(ctx,`UPDATE notification_outbox
		SET status='delivered',lease_owner=NULL,lease_expires_at=NULL,processed_at=now(),failed_at=NULL,last_error=NULL
		WHERE id=$1 AND status='processing' AND lease_owner=$2
		RETURNING organization_id::text,attempts`,id,owner).Scan(&organizationID,&attempt)
	if err != nil { return err }
	tag, err := tx.Exec(ctx,`UPDATE notification_delivery_attempts
		SET status='delivered',completed_at=now(),
		    duration_ms=GREATEST(0,(EXTRACT(EPOCH FROM (now()-started_at))*1000)::bigint),error_code=NULL
		WHERE organization_id=$1 AND outbox_id=$2 AND attempt_number=$3 AND status='started'`,organizationID,id,attempt)
	if err != nil { return err }
	if tag.RowsAffected()!=1 { return fmt.Errorf("notification attempt record missing for event %s",id) }
	return tx.Commit(ctx)
}

func (s pgStore) Retry(ctx context.Context, id, owner string, next time.Time, safeError string, terminal bool) error {
	status:="pending"; attemptStatus:="retryable_failed"
	if terminal { status="failed"; attemptStatus="exhausted" }
	if safeError=="permanent_delivery_failure" { attemptStatus="permanent_failed" }
	tx,err:=s.pool.Begin(ctx)
	if err!=nil{return err}
	defer func(){ _ = tx.Rollback(ctx) }()
	var organizationID string
	var attempt int
	err=tx.QueryRow(ctx,`UPDATE notification_outbox
		SET status=$1,available_at=$2,lease_owner=NULL,lease_expires_at=NULL,last_error=$3,
		    processed_at=CASE WHEN $1='failed' THEN now() ELSE NULL END,
		    failed_at=CASE WHEN $1='failed' THEN now() ELSE NULL END
		WHERE id=$4 AND status='processing' AND lease_owner=$5
		RETURNING organization_id::text,attempts`,status,next,safeError,id,owner).Scan(&organizationID,&attempt)
	if err!=nil { if errors.Is(err,pgx.ErrNoRows){return pgx.ErrNoRows}; return err }
	tag,err:=tx.Exec(ctx,`UPDATE notification_delivery_attempts
		SET status=$1,completed_at=now(),
		    duration_ms=GREATEST(0,(EXTRACT(EPOCH FROM (now()-started_at))*1000)::bigint),error_code=$2
		WHERE organization_id=$3 AND outbox_id=$4 AND attempt_number=$5 AND status='started'`,
		attemptStatus,safeError,organizationID,id,attempt)
	if err!=nil{return err}
	if tag.RowsAffected()!=1{return fmt.Errorf("notification attempt record missing for event %s",id)}
	return tx.Commit(ctx)
}
