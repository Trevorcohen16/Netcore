package notification

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Trevorcohen16/Netcore/backend/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/netip"
)

type webhookTestResolver struct{}
func (webhookTestResolver) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
}

type webhookRoundTripper func(*http.Request) (*http.Response, error)
func (f webhookRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func webhookResponse(status int) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("")), Request: nil}
}

func TestPostgresWebhookRetryAndLeaseRecovery(t *testing.T) {
	databaseURL := os.Getenv("NETCORE_TEST_DATABASE_URL")
	if databaseURL == "" { t.Skip("NETCORE_TEST_DATABASE_URL is not set") }
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil { t.Fatalf("connect database: %v", err) }
	defer pool.Close()
	if err := migrations.Apply(ctx, pool); err != nil { t.Fatalf("apply migrations: %v", err) }

	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil { t.Fatal(err) }
	suffix := hex.EncodeToString(random[:])
	var orgID, incidentID string
	if err := pool.QueryRow(ctx, "INSERT INTO organizations(name,slug) VALUES($1,$2) RETURNING id::text", "Webhook retry test", "webhook-retry-"+suffix).Scan(&orgID); err != nil {
		t.Fatalf("create organization: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO incidents(organization_id,title,severity,deduplication_key)
		VALUES($1,'Webhook retry incident','critical',$2) RETURNING id::text`, orgID, "webhook-retry-incident-"+suffix).Scan(&incidentID); err != nil {
		t.Fatalf("create incident: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		// This test dispatches webhook deliveries directly rather than through the
		// general outbox worker. Mark fixture events terminal so later worker tests
		// cannot claim these unrelated events.
		_, _ = pool.Exec(cleanupCtx, "UPDATE notification_outbox SET status='delivered', processed_at=now(), lease_owner=NULL, lease_expires_at=NULL WHERE organization_id=$1", orgID)
		_, _ = pool.Exec(cleanupCtx, "DELETE FROM organizations WHERE id=$1", orgID)
	})

	keyBytes := make([]byte, 32)
	for i := range keyBytes { keyBytes[i] = byte(i + 11) }
	encodedKey := base64.StdEncoding.EncodeToString(keyBytes)
	keyring, err := NewSecretKeyring("integration", map[string]string{"integration": encodedKey})
	if err != nil { t.Fatalf("create keyring: %v", err) }

	var endpointID string
	envelope, keyID, err := keyring.Encrypt(strings.Repeat("s", 48), orgID+":pending-endpoint")
	if err != nil { t.Fatal(err) }
	_ = envelope
	_ = keyID
	// The endpoint ID is part of the authenticated encryption context, so
	// create it first and then encrypt using its stable identifier.
	if err := pool.QueryRow(ctx, `INSERT INTO notification_webhook_endpoints
		(organization_id,label,url,encrypted_secret,encryption_key_id,subscribed_events)
		VALUES($1,'Retry test','https://hooks.example.com/netcore',$2,$3,ARRAY['incident.created'])
		RETURNING id::text`, orgID, []byte(make([]byte, 29)), "integration").Scan(&endpointID); err != nil {
		t.Fatalf("create endpoint: %v", err)
	}
	envelope, keyID, err = keyring.Encrypt(strings.Repeat("s", 48), orgID+":"+endpointID)
	if err != nil { t.Fatal(err) }
	if _, err := pool.Exec(ctx, "UPDATE notification_webhook_endpoints SET encrypted_secret=$3,encryption_key_id=$4 WHERE organization_id=$1 AND id=$2", orgID, endpointID, envelope, keyID); err != nil {
		t.Fatalf("store encrypted endpoint secret: %v", err)
	}

	var outboxID string
	if err := pool.QueryRow(ctx, `INSERT INTO notification_outbox(organization_id,event_type,aggregate_id,payload,deduplication_key)
		VALUES($1,'incident.created',$2,$3::jsonb,$4) RETURNING id::text`, orgID, incidentID,
		`{"title":"Webhook retry incident","severity":"critical","status":"open"}`, "webhook-retry-outbox-"+suffix).Scan(&outboxID); err != nil {
		t.Fatalf("create outbox event: %v", err)
	}

	var sends atomic.Int32
	sender := &WebhookSender{resolver:webhookTestResolver{}, timeout:time.Second}
	sender.client = &http.Client{Transport:webhookRoundTripper(func(*http.Request) (*http.Response,error) {
		if sends.Add(1) == 1 { return webhookResponse(http.StatusServiceUnavailable), nil }
		return webhookResponse(http.StatusNoContent), nil
	})}
	dispatcher, err := NewWebhookDispatcher(pool,keyring,sender,"integration-worker")
	if err != nil { t.Fatal(err) }
	event := Event{ID:outboxID,OrganizationID:orgID,Type:"incident.created",AggregateID:incidentID,
		Payload:[]byte(`{"title":"Webhook retry incident","severity":"critical","status":"open"}`)}
	if err := dispatcher.Dispatch(ctx,event); err != nil { t.Fatalf("initial dispatch should persist retryable failure: %v",err) }
	var status string
	var attempts int
	if err := pool.QueryRow(ctx,"SELECT status,attempts FROM notification_webhook_deliveries WHERE organization_id=$1 AND outbox_id=$2 AND endpoint_id=$3",orgID,outboxID,endpointID).Scan(&status,&attempts); err != nil { t.Fatal(err) }
	if status!="pending" || attempts!=1 { t.Fatalf("expected pending first attempt, got status=%s attempts=%d",status,attempts) }

	if _,err:=pool.Exec(ctx,"UPDATE notification_webhook_deliveries SET available_at=now() WHERE organization_id=$1 AND outbox_id=$2 AND endpoint_id=$3",orgID,outboxID,endpointID);err!=nil {t.Fatal(err)}
	if err:=dispatcher.dispatchDue(ctx,50);err!=nil {t.Fatalf("retry poll should recover pending delivery: %v",err)}
	if err:=pool.QueryRow(ctx,"SELECT status,attempts FROM notification_webhook_deliveries WHERE organization_id=$1 AND outbox_id=$2 AND endpoint_id=$3",orgID,outboxID,endpointID).Scan(&status,&attempts);err!=nil {t.Fatal(err)}
	if status!="delivered" || attempts!=2 {t.Fatalf("expected delivered second attempt, got status=%s attempts=%d",status,attempts)}

	// An expired processing lease must be reclaimable by another worker.
	var expiredOutboxID string
	if err:=pool.QueryRow(ctx,`INSERT INTO notification_outbox(organization_id,event_type,aggregate_id,payload,deduplication_key)
		VALUES($1,'incident.created',$2,$3::jsonb,$4) RETURNING id::text`,orgID,incidentID,
		`{"title":"Webhook retry incident","severity":"critical","status":"open"}`,"webhook-expired-outbox-"+suffix).Scan(&expiredOutboxID);err!=nil {t.Fatal(err)}
	if _,err:=pool.Exec(ctx,`INSERT INTO notification_webhook_deliveries(organization_id,outbox_id,endpoint_id,status,attempts,lease_owner,lease_token,lease_expires_at)
		VALUES($1,$2,$3,'processing',1,'dead-worker',gen_random_uuid(),now()-interval '1 minute')`,orgID,expiredOutboxID,endpointID);err!=nil {t.Fatal(err)}
	if err:=dispatcher.dispatchDue(ctx,50);err!=nil {t.Fatalf("expired lease should be recovered: %v",err)}
	if err:=pool.QueryRow(ctx,"SELECT status,attempts FROM notification_webhook_deliveries WHERE organization_id=$1 AND outbox_id=$2 AND endpoint_id=$3",orgID,expiredOutboxID,endpointID).Scan(&status,&attempts);err!=nil {t.Fatal(err)}
	if status!="delivered" || attempts!=2 {t.Fatalf("expired lease should be reclaimed and delivered, got status=%s attempts=%d",status,attempts)}
	// Two workers racing the same due row must produce one active claim.
	var concurrentOutboxID string
	if err := pool.QueryRow(ctx, `INSERT INTO notification_outbox(organization_id,event_type,aggregate_id,payload,deduplication_key)
		VALUES($1,'incident.created',$2,$3::jsonb,$4) RETURNING id::text`, orgID, incidentID,
		`{"title":"Webhook retry incident","severity":"critical","status":"open"}`, "webhook-concurrent-outbox-"+suffix).Scan(&concurrentOutboxID); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var concurrentSends atomic.Int32
	sender.client = &http.Client{Transport:webhookRoundTripper(func(*http.Request) (*http.Response,error) {
		if concurrentSends.Add(1) == 1 {
			started <- struct{}{}
			<-release
		}
		return webhookResponse(http.StatusNoContent), nil
	})}
	firstWorker, err := NewWebhookDispatcher(pool,keyring,sender,"worker-one")
	if err != nil { t.Fatal(err) }
	secondWorker, err := NewWebhookDispatcher(pool,keyring,sender,"worker-two")
	if err != nil { t.Fatal(err) }
	concurrentEvent := Event{ID:concurrentOutboxID,OrganizationID:orgID,Type:"incident.created",AggregateID:incidentID,
		Payload:[]byte(`{"title":"Webhook retry incident","severity":"critical","status":"open"}`)}
	firstDone := make(chan error,1)
	go func() { firstDone <- firstWorker.Dispatch(ctx,concurrentEvent) }()
	select {
	case <-started:
	case <-ctx.Done(): t.Fatal("first worker did not begin webhook send")
	case <-time.After(5*time.Second): t.Fatal("first worker did not begin webhook send")
	}
	// Dispatching the same event from a second worker sees the live lease and
	// must not issue another HTTP request.
	if err := secondWorker.Dispatch(ctx,concurrentEvent); err != nil {
		t.Fatalf("second worker should safely skip an active lease: %v",err)
	}
	close(release)
	if err := <-firstDone; err != nil { t.Fatalf("first worker dispatch: %v",err) }
	if got:=concurrentSends.Load(); got!=1 { t.Fatalf("expected exactly one concurrent HTTP send, got %d",got) }
	if err := pool.QueryRow(ctx,"SELECT status,attempts FROM notification_webhook_deliveries WHERE organization_id=$1 AND outbox_id=$2 AND endpoint_id=$3",orgID,concurrentOutboxID,endpointID).Scan(&status,&attempts); err != nil { t.Fatal(err) }
	if status!="delivered" || attempts!=1 { t.Fatalf("concurrent claim should finish once, got status=%s attempts=%d",status,attempts) }

}
