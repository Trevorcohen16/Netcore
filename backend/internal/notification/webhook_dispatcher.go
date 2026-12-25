package notification

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// WebhookDispatcher fans an outbox event out to subscribed endpoints and owns
// a separate durable lease/retry lifecycle for each endpoint delivery.
type WebhookDispatcher struct {
	pool *pgxpool.Pool
	keyring *SecretKeyring
	sender *WebhookSender
	workerID string
	maxAttempts int
	lease time.Duration
}

func NewWebhookDispatcher(pool *pgxpool.Pool, keyring *SecretKeyring, sender *WebhookSender, workerID string) (*WebhookDispatcher, error) {
	if pool == nil || keyring == nil || sender == nil || workerID == "" {
		return nil, errors.New("database, webhook keyring, sender, and worker ID are required")
	}
	return &WebhookDispatcher{pool: pool, keyring: keyring, sender: sender, workerID: workerID, maxAttempts: 8, lease: 45*time.Second}, nil
}

func (d *WebhookDispatcher) Dispatch(ctx context.Context, event Event) error {
	if event.Type != "incident.created" && event.Type != "incident.recovered" {
		return PermanentError{Err: errors.New("unsupported webhook event type")}
	}
	var incident struct {
		Title string `json:"title"`
		Severity string `json:"severity"`
		Status string `json:"status"`
	}
	if len(event.Payload) == 0 || len(event.Payload) > 32*1024 || json.Unmarshal(event.Payload, &incident) != nil || incident.Title == "" {
		return PermanentError{Err: errors.New("invalid incident event payload")}
	}
	payload, err := json.Marshal(struct {
		ID string `json:"id"`
		Type string `json:"type"`
		OrganizationID string `json:"organization_id"`
		IncidentID string `json:"incident_id"`
		Data struct {
			Title string `json:"title"`
			Severity string `json:"severity"`
			Status string `json:"status"`
		} `json:"data"`
	}{ID:event.ID, Type:event.Type, OrganizationID:event.OrganizationID, IncidentID:event.AggregateID,
		Data:struct { Title string `json:"title"`; Severity string `json:"severity"`; Status string `json:"status"` }{incident.Title, incident.Severity, incident.Status}})
	if err != nil { return PermanentError{Err: errors.New("webhook payload encoding failed")} }
	if len(payload) > maxWebhookBody { return PermanentError{Err: errors.New("webhook payload exceeds size limit")} }

	rows, err := d.pool.Query(ctx, `SELECT id::text FROM notification_webhook_endpoints
		WHERE organization_id=$1 AND enabled=TRUE AND $2=ANY(subscribed_events) ORDER BY id`, event.OrganizationID, event.Type)
	if err != nil { return fmt.Errorf("load webhook endpoints: %w", err) }
	ids := make([]string, 0)
	for rows.Next() { var id string; if err := rows.Scan(&id); err != nil { rows.Close(); return err }; ids=append(ids,id) }
	if err := rows.Err(); err != nil { rows.Close(); return err }; rows.Close()

	for _, endpointID := range ids {
		if err := d.pool.QueryRow(ctx, `INSERT INTO notification_webhook_deliveries(organization_id,outbox_id,endpoint_id)
			VALUES($1,$2,$3) ON CONFLICT(organization_id,outbox_id,endpoint_id) DO NOTHING RETURNING endpoint_id::text`,
			event.OrganizationID,event.ID,endpointID).Scan(new(string)); err != nil && !errors.Is(err,pgx.ErrNoRows) {
			return fmt.Errorf("create webhook delivery: %w",err)
		}
		if err := d.deliverOne(ctx,event,endpointID,payload); err != nil {
			// Network failures are persisted and return nil. Database failures
			// must escape so the outbox worker retries rather than losing work.
			return fmt.Errorf("process webhook delivery: %w",err)
		}
	}
	return nil
}

func (d *WebhookDispatcher) deliverOne(ctx context.Context,event Event,endpointID string,payload []byte) error {
	tx,err:=d.pool.Begin(ctx); if err!=nil{return err}; defer func(){_=tx.Rollback(ctx)}()
	// Lock endpoint first, matching revocation's lock order. This prevents
	// revocation and delivery claims from deadlocking or claiming a disabled row.
	var url,keyID string
	var envelope []byte
	err=tx.QueryRow(ctx,`SELECT url,encryption_key_id,encrypted_secret FROM notification_webhook_endpoints
		WHERE organization_id=$1 AND id=$2 AND enabled=TRUE FOR UPDATE`,event.OrganizationID,endpointID).Scan(&url,&keyID,&envelope)
	if errors.Is(err,pgx.ErrNoRows) {
		// The endpoint may have been revoked between fan-out and this claim.
		// Close the newly-created delivery row instead of leaving it pending.
		_, updateErr := tx.Exec(ctx,`UPDATE notification_webhook_deliveries SET status='permanent_failed',
			failed_at=now(),last_error_code='invalid_endpoint',lease_owner=NULL,lease_token=NULL,lease_expires_at=NULL
			WHERE organization_id=$1 AND outbox_id=$2 AND endpoint_id=$3 AND status='pending'`,
			event.OrganizationID,event.ID,endpointID)
		if updateErr!=nil{return updateErr}
		return tx.Commit(ctx)
	}
	if err!=nil{return err}
	var token string
	err=tx.QueryRow(ctx,`UPDATE notification_webhook_deliveries
		SET status='processing',attempts=attempts+1,lease_owner=$4,lease_token=gen_random_uuid(),
		    lease_expires_at=now()+$5 * interval '1 millisecond',last_attempt_at=now(),
		    last_error_code=NULL,failed_at=NULL
		WHERE organization_id=$1 AND outbox_id=$2 AND endpoint_id=$3
		  AND ((status='pending' AND available_at<=now()) OR (status='processing' AND lease_expires_at<=now()))
		RETURNING lease_token::text`,event.OrganizationID,event.ID,endpointID,d.workerID,d.lease.Milliseconds()).Scan(&token)
	if errors.Is(err,pgx.ErrNoRows){return tx.Commit(ctx)}
	if err!=nil{return err}
	if err=tx.Commit(ctx);err!=nil{return err}

	secret,err:=d.keyring.Decrypt(envelope,keyID,event.OrganizationID+":"+endpointID)
	if err==nil { err=d.sender.Send(ctx,url,secret,event.ID,payload) }
	if err==nil {
		_,err=d.pool.Exec(ctx,`UPDATE notification_webhook_deliveries SET status='delivered',delivered_at=now(),
			lease_owner=NULL,lease_token=NULL,lease_expires_at=NULL,last_error_code=NULL
			WHERE organization_id=$1 AND outbox_id=$2 AND endpoint_id=$3 AND status='processing'
			  AND lease_owner=$4 AND lease_token=$5::uuid`,event.OrganizationID,event.ID,endpointID,d.workerID,token)
		return err
	}
	permanent:=false
	var p PermanentError; var pp *PermanentError
	if errors.As(err,&p)||errors.As(err,&pp){permanent=true}
	var attempts int
	_ = d.pool.QueryRow(ctx,`SELECT attempts FROM notification_webhook_deliveries
		WHERE organization_id=$1 AND outbox_id=$2 AND endpoint_id=$3 AND lease_token=$4::uuid`,
		event.OrganizationID,event.ID,endpointID,token).Scan(&attempts)
	if attempts>=d.maxAttempts { permanent=true }
	status:="pending"; code:="endpoint_unavailable"; failedAt:=any(nil); next:=time.Now().Add(webhookBackoff(attempts))
	if permanent { status="permanent_failed"; code="delivery_rejected"; failedAt=time.Now(); if attempts>=d.maxAttempts {code="retry_exhausted"} }
	_,updateErr:=d.pool.Exec(ctx,`UPDATE notification_webhook_deliveries SET status=$1,available_at=$2,failed_at=$3,
		last_error_code=$4,lease_owner=NULL,lease_token=NULL,lease_expires_at=NULL
		WHERE organization_id=$5 AND outbox_id=$6 AND endpoint_id=$7 AND status='processing'
		  AND lease_owner=$8 AND lease_token=$9::uuid`,
		status,next,failedAt,code,event.OrganizationID,event.ID,endpointID,d.workerID,token)
	return updateErr
}

func webhookBackoff(attempt int) time.Duration {
	if attempt<1 {attempt=1}; delay:=5*time.Second
	for i:=1;i<attempt&&delay<30*time.Minute;i++ {delay*=2}
	if delay>30*time.Minute {delay=30*time.Minute}
	return time.Duration(float64(delay)*(0.8+rand.Float64()*0.4))
}

 
// Run polls durable endpoint deliveries independently from the primary outbox.
// The outbox event is acknowledged after fan-out; this loop is therefore
// responsible for retrying endpoint-level failures until they become terminal.
func (d *WebhookDispatcher) Run(ctx context.Context, pollInterval time.Duration) error {
	if pollInterval < time.Second {
		return errors.New("webhook delivery poll interval must be at least one second")
	}
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		if err := d.dispatchDue(ctx, 50); err != nil && ctx.Err() == nil {
			slog.Error("webhook delivery poll failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func buildWebhookPayload(event Event) ([]byte, error) {
	if event.Type != "incident.created" && event.Type != "incident.recovered" {
		return nil, PermanentError{Err: errors.New("unsupported webhook event type")}
	}
	var incident struct {
		Title string `json:"title"`
		Severity string `json:"severity"`
		Status string `json:"status"`
	}
	if len(event.Payload) == 0 || len(event.Payload) > 32*1024 ||
		json.Unmarshal(event.Payload, &incident) != nil || incident.Title == "" {
		return nil, PermanentError{Err: errors.New("invalid incident event payload")}
	}
	payload, err := json.Marshal(struct {
		ID string `json:"id"`
		Type string `json:"type"`
		OrganizationID string `json:"organization_id"`
		IncidentID string `json:"incident_id"`
		Data struct {
			Title string `json:"title"`
			Severity string `json:"severity"`
			Status string `json:"status"`
		} `json:"data"`
	}{ID: event.ID, Type: event.Type, OrganizationID: event.OrganizationID, IncidentID: event.AggregateID,
		Data: struct {
			Title string `json:"title"`
			Severity string `json:"severity"`
			Status string `json:"status"`
		}{incident.Title, incident.Severity, incident.Status}})
	if err != nil {
		return nil, PermanentError{Err: errors.New("webhook payload encoding failed")}
	}
	if len(payload) > maxWebhookBody {
		return nil, PermanentError{Err: errors.New("webhook payload exceeds size limit")}
	}
	return payload, nil
}

func (d *WebhookDispatcher) dispatchDue(ctx context.Context, limit int) error {
	rows, err := d.pool.Query(ctx, `SELECT d.organization_id::text,d.outbox_id::text,d.endpoint_id::text,
		o.event_type,o.aggregate_id::text,o.payload
		FROM notification_webhook_deliveries d
		JOIN notification_outbox o ON o.organization_id=d.organization_id AND o.id=d.outbox_id
		WHERE (d.status='pending' AND d.available_at<=now())
		   OR (d.status='processing' AND d.lease_expires_at<=now())
		ORDER BY d.available_at,d.created_at
		LIMIT $1`, limit)
	if err != nil { return err }
	type dueDelivery struct {
		organizationID string
		outboxID string
		endpointID string
		eventType string
		aggregateID string
		payload json.RawMessage
	}
	due := make([]dueDelivery,0,limit)
	for rows.Next() {
		var item dueDelivery
		if err := rows.Scan(&item.organizationID,&item.outboxID,&item.endpointID,&item.eventType,&item.aggregateID,&item.payload); err != nil {
			rows.Close()
			return err
		}
		due = append(due,item)
	}
	if err := rows.Err(); err != nil { rows.Close(); return err }
	rows.Close()
	for _, item := range due {
		event := Event{ID:item.outboxID,OrganizationID:item.organizationID,Type:item.eventType,AggregateID:item.aggregateID,Payload:item.payload}
		webhookPayload, err := buildWebhookPayload(event)
		if err != nil {
			return err
		}
		if err := d.deliverOne(ctx,event,item.endpointID,webhookPayload); err != nil {
			return err
		}
	}
	return nil
}
