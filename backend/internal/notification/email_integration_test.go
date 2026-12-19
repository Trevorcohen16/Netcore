package notification

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/Trevorcohen16/Netcore/backend/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPostgresEmailDispatcherHonorsOptInAndSeverity(t *testing.T) {
	databaseURL := os.Getenv("NETCORE_TEST_DATABASE_URL")
	if databaseURL == "" { t.Skip("NETCORE_TEST_DATABASE_URL is not set") }
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil { t.Fatalf("connect database: %v", err) }
	defer pool.Close()
	if err := migrations.Apply(ctx, pool); err != nil { t.Fatalf("apply migrations: %v", err) }

	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil { t.Fatal(err) }
	suffix := hex.EncodeToString(random[:])
	var orgID, userID string
	if err := pool.QueryRow(ctx, "INSERT INTO organizations(name,slug) VALUES($1,$2) RETURNING id::text", "Email dispatcher test", "email-dispatch-"+suffix).Scan(&orgID); err != nil {
		t.Fatalf("create organization: %v", err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO users(email,display_name) VALUES($1,$2) RETURNING id::text", "email-"+suffix+"@example.invalid", "Email Test").Scan(&userID); err != nil {
		t.Fatalf("create user: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = pool.Exec(cleanupCtx, "DELETE FROM organizations WHERE id=$1", orgID)
		_, _ = pool.Exec(cleanupCtx, "DELETE FROM users WHERE id=$1", userID)
	})
	if _, err := pool.Exec(ctx, "INSERT INTO organization_memberships(organization_id,user_id,role) VALUES($1,$2,'owner')", orgID, userID); err != nil {
		t.Fatalf("create membership: %v", err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO notification_preferences(organization_id,user_id,in_app_enabled,email_enabled,minimum_severity) VALUES($1,$2,true,true,'major')", orgID, userID); err != nil {
		t.Fatalf("enable email preference: %v", err)
	}

var incidentID string
	if err := pool.QueryRow(ctx, `INSERT INTO incidents(organization_id,title,severity,deduplication_key)
		VALUES($1,'Email dispatcher incident','critical',$2) RETURNING id::text`,orgID,"email-dispatch-incident-"+suffix).Scan(&incidentID); err != nil {
		t.Fatalf("create incident: %v",err)
	}
	var outboxID string
	if err := pool.QueryRow(ctx, `INSERT INTO notification_outbox(organization_id,event_type,aggregate_id,payload,deduplication_key)
		VALUES($1,'incident.created',$2,$3::jsonb,$4) RETURNING id::text`,orgID,incidentID,`{"title":"Core router unreachable","severity":"critical","status":"open"}`,"email-dispatch-outbox-"+suffix).Scan(&outboxID); err != nil {
		t.Fatalf("create notification outbox event: %v",err)
	}

	sender := &recordingEmailSender{}
	dispatcher, err := NewEmailDispatcher(pool, sender)
	if err != nil { t.Fatalf("create email dispatcher: %v", err) }
	payload, _ := json.Marshal(map[string]string{"title":"Core router unreachable","severity":"warning","status":"open"})
	event := Event{OrganizationID:orgID,Type:"incident.created",ID:"event-warning",Payload:payload}
	if err := dispatcher.Dispatch(ctx,event); err != nil { t.Fatalf("dispatch below preference threshold: %v", err) }
	if len(sender.messages) != 0 { t.Fatalf("warning event must not reach major-only recipient: %+v",sender.messages) }

	payload, _ = json.Marshal(map[string]string{"title":"Core router unreachable","severity":"critical","status":"open"})
	event.ID = outboxID
	event.Payload = payload
	if err := dispatcher.Dispatch(ctx,event); err != nil { t.Fatalf("dispatch critical event: %v", err) }
	if len(sender.messages) != 1 { t.Fatalf("critical event should send one email, got %d",len(sender.messages)) }
	message := sender.messages[0]
	if message.To != "email-"+suffix+"@example.invalid" || message.Subject == "" || message.Text == "" {
		t.Fatalf("email message is missing expected fields: %+v",message)
	}

	// A retried outbox event must not resend to recipients already recorded as delivered.
	if err := dispatcher.Dispatch(ctx,event); err != nil { t.Fatalf("repeat successful dispatch: %v",err) }
	if len(sender.messages) != 1 { t.Fatalf("successful recipient should not receive duplicate on retry; got %d messages",len(sender.messages)) }
	if sender.messages[0].IdempotencyKey != "netcore-email:"+event.ID+":"+userID {
		t.Fatalf("stable provider idempotency key missing: %q",sender.messages[0].IdempotencyKey)
	}
}
