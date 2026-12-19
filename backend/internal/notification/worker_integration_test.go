package notification

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/Trevorcohen16/Netcore/backend/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPostgresDeliveryAttemptLifecycle(t *testing.T) {
	databaseURL := os.Getenv("NETCORE_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("NETCORE_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil { t.Fatalf("connect database: %v", err) }
	defer pool.Close()
	if err := migrations.Apply(ctx, pool); err != nil { t.Fatalf("apply migrations: %v", err) }

	var suffixBytes [8]byte
	if _, err := rand.Read(suffixBytes[:]); err != nil { t.Fatal(err) }
	suffix := hex.EncodeToString(suffixBytes[:])
	var orgID, incidentID string
	if err := pool.QueryRow(ctx, "INSERT INTO organizations(name,slug) VALUES ($1,$2) RETURNING id::text", "Notification worker test", "notification-worker-"+suffix).Scan(&orgID); err != nil {
		t.Fatalf("create organization: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = pool.Exec(cleanupCtx, "DELETE FROM organizations WHERE id=$1", orgID)
	})
	if err := pool.QueryRow(ctx, `INSERT INTO incidents(organization_id,title,severity,deduplication_key)
		VALUES ($1,'Worker test incident','warning',$2) RETURNING id::text`, orgID, "worker-test-"+suffix).Scan(&incidentID); err != nil {
		t.Fatalf("create incident: %v", err)
	}

	insertEvent := func(key string) string {
		t.Helper()
		var id string
		err := pool.QueryRow(ctx, `INSERT INTO notification_outbox(organization_id,event_type,aggregate_id,payload,deduplication_key)
			VALUES ($1,'incident.created',$2,'{}'::jsonb,$3) RETURNING id::text`, orgID, incidentID, key).Scan(&id)
		if err != nil { t.Fatalf("insert outbox event: %v", err) }
		return id
	}
	store := pgStore{pool: pool}

	t.Run("concurrent claims are exclusive", func(t *testing.T) {
		eventID := insertEvent("claim-"+suffix)
		start := make(chan struct{})
		var wg sync.WaitGroup
		var mu sync.Mutex
		claimed := 0
		errs := make(chan error, 2)
		for _, workerID := range []string{"worker-a-"+suffix, "worker-b-"+suffix} {
			wg.Add(1)
			go func(id string) {
				defer wg.Done()
				<-start
				events, err := store.Claim(ctx, id, 1, time.Minute)
				if err != nil { errs <- err; return }
				if len(events) == 1 && events[0].ID == eventID {
					mu.Lock(); claimed++; mu.Unlock()
				}
			}(workerID)
		}
		close(start)
		wg.Wait()
		close(errs)
		for err := range errs { t.Errorf("claim failed: %v", err) }
		if claimed != 1 { t.Fatalf("exactly one worker must claim the event; got %d", claimed) }
		var attempts int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM notification_delivery_attempts WHERE organization_id=$1 AND outbox_id=$2", orgID, eventID).Scan(&attempts); err != nil || attempts != 1 {
			t.Fatalf("one started attempt expected, got %d (err=%v)", attempts, err)
		}
		var owner string
		if err := pool.QueryRow(ctx, "SELECT lease_owner FROM notification_outbox WHERE id=$1", eventID).Scan(&owner); err != nil { t.Fatal(err) }
		if err := store.Complete(ctx, eventID, owner); err != nil { t.Fatalf("complete claimed event: %v", err) }
		var status string
		var duration *int64
		if err := pool.QueryRow(ctx, "SELECT status,duration_ms FROM notification_delivery_attempts WHERE organization_id=$1 AND outbox_id=$2", orgID, eventID).Scan(&status, &duration); err != nil { t.Fatal(err) }
		if status != "delivered" || duration == nil || *duration < 0 { t.Fatalf("unexpected completed attempt: status=%s duration=%v", status, duration) }
	})

	t.Run("retry and permanent failure are recorded", func(t *testing.T) {
		retryID := insertEvent("retry-"+suffix)
		events, err := store.Claim(ctx, "retry-worker-"+suffix, 1, time.Minute)
		if err != nil || len(events) != 1 || events[0].ID != retryID { t.Fatalf("claim retry event: events=%v err=%v", events, err) }
		if err := store.Retry(ctx, retryID, "retry-worker-"+suffix, time.Now().Add(time.Minute), "delivery_failed", false); err != nil { t.Fatalf("record retryable failure: %v", err) }
		var outboxStatus, attemptStatus, errorCode string
		if err := pool.QueryRow(ctx, `SELECT o.status,a.status,a.error_code FROM notification_outbox o
			JOIN notification_delivery_attempts a ON a.organization_id=o.organization_id AND a.outbox_id=o.id
			WHERE o.id=$1`, retryID).Scan(&outboxStatus,&attemptStatus,&errorCode); err != nil { t.Fatal(err) }
		if outboxStatus != "pending" || attemptStatus != "retryable_failed" || errorCode != "delivery_failed" {
			t.Fatalf("unexpected retry state: outbox=%s attempt=%s error=%s",outboxStatus,attemptStatus,errorCode)
		}

		// Make the retry immediately due, then terminate it as a permanent provider rejection.
		if _, err := pool.Exec(ctx, "UPDATE notification_outbox SET available_at=now() WHERE id=$1", retryID); err != nil { t.Fatal(err) }
		events, err = store.Claim(ctx, "permanent-worker-"+suffix, 1, time.Minute)
		if err != nil || len(events) != 1 || events[0].ID != retryID { t.Fatalf("reclaim retry event: events=%v err=%v",events,err) }
		if err := store.Retry(ctx,retryID,"permanent-worker-"+suffix,time.Now(),"permanent_delivery_failure",true); err != nil { t.Fatalf("record permanent failure: %v",err) }
		if err := pool.QueryRow(ctx, `SELECT o.status,a.status FROM notification_outbox o
			JOIN notification_delivery_attempts a ON a.organization_id=o.organization_id AND a.outbox_id=o.id
			WHERE o.id=$1 AND a.attempt_number=2`,retryID).Scan(&outboxStatus,&attemptStatus); err != nil { t.Fatal(err) }
		if outboxStatus != "failed" || attemptStatus != "permanent_failed" { t.Fatalf("unexpected permanent state: outbox=%s attempt=%s",outboxStatus,attemptStatus) }
	})

	t.Run("expired lease is abandoned before re-claim", func(t *testing.T) {
		eventID := insertEvent("lease-"+suffix)
		events, err := store.Claim(ctx,"crashed-worker-"+suffix,1,10*time.Second)
		if err != nil || len(events)!=1 || events[0].ID!=eventID { t.Fatalf("initial claim: events=%v err=%v",events,err) }
		if _, err := pool.Exec(ctx,"UPDATE notification_outbox SET lease_expires_at=now()-interval '1 second' WHERE id=$1",eventID); err != nil { t.Fatal(err) }
		events, err = store.Claim(ctx,"replacement-worker-"+suffix,1,time.Minute)
		if err != nil || len(events)!=1 || events[0].ID!=eventID { t.Fatalf("reclaim expired event: events=%v err=%v",events,err) }
		var abandoned, started int
		if err := pool.QueryRow(ctx,`SELECT count(*) FILTER (WHERE status='abandoned'),count(*) FILTER (WHERE status='started')
			FROM notification_delivery_attempts WHERE organization_id=$1 AND outbox_id=$2`,orgID,eventID).Scan(&abandoned,&started); err != nil { t.Fatal(err) }
		if abandoned!=1 || started!=1 { t.Fatalf("expected one abandoned and one active attempt, got abandoned=%d started=%d",abandoned,started) }
		if err := store.Complete(ctx,eventID,"replacement-worker-"+suffix); err != nil { t.Fatalf("complete recovered event: %v",err) }
	})

	_ = fmt.Sprintf("%s", suffix)
}
