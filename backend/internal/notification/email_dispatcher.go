package notification

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// CompositeDispatcher runs configured channels in order. Each channel must be
// idempotent because the outbox retries the complete event after any failure.
type CompositeDispatcher struct { Dispatchers []Dispatcher }

func (d CompositeDispatcher) Dispatch(ctx context.Context, event Event) error {
	for _, dispatcher := range d.Dispatchers {
		if err := dispatcher.Dispatch(ctx, event); err != nil { return err }
	}
	return nil
}

// EmailDispatcher sends incident notifications only to members who explicitly
// enabled email delivery. It never sends arbitrary event payload fields as HTML.
type EmailDispatcher struct {
	pool *pgxpool.Pool
	sender EmailSender
}

func NewEmailDispatcher(pool *pgxpool.Pool, sender EmailSender) (*EmailDispatcher, error) {
	if pool == nil || sender == nil { return nil, errors.New("database pool and email sender are required") }
	return &EmailDispatcher{pool: pool, sender: sender}, nil
}

func (d *EmailDispatcher) Dispatch(ctx context.Context, event Event) error {
	if event.Type != "incident.created" && event.Type != "incident.recovered" { return PermanentError{Err: errors.New("unsupported email event type")} }
	var payload struct {
		Title string `json:"title"`
		Severity string `json:"severity"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(event.Payload, &payload); err != nil { return PermanentError{Err: errors.New("invalid incident event payload")} }
	payload.Title = strings.TrimSpace(payload.Title)
	if payload.Title == "" || len(payload.Title) > 300 { return PermanentError{Err: errors.New("invalid incident title")} }

	rows, err := d.pool.Query(ctx, `SELECT m.user_id::text,u.email
		FROM organization_memberships m
		JOIN users u ON u.id=m.user_id
		JOIN notification_preferences p ON p.organization_id=m.organization_id AND p.user_id=m.user_id
		WHERE m.organization_id=$1 AND p.email_enabled=TRUE
		  AND CASE p.minimum_severity WHEN 'info' THEN 1 WHEN 'warning' THEN 2 WHEN 'major' THEN 3 WHEN 'critical' THEN 4 ELSE 1 END
		      <= CASE $2 WHEN 'info' THEN 1 WHEN 'warning' THEN 2 WHEN 'major' THEN 3 WHEN 'critical' THEN 4 ELSE 1 END
		ORDER BY u.email`, event.OrganizationID, payload.Severity)
	if err != nil { return fmt.Errorf("load email notification recipients: %w", err) }
	defer rows.Close()
	type recipient struct { userID string; address string }
	recipients := make([]recipient, 0)
	for rows.Next() {
		var item recipient
		if err := rows.Scan(&item.userID, &item.address); err != nil { return fmt.Errorf("read email recipient: %w", err) }
		recipients = append(recipients, item)
	}
	if err := rows.Err(); err != nil { return fmt.Errorf("read email recipients: %w", err) }

	action := "Network incident opened"
	if event.Type == "incident.recovered" { action = "Network incident recovered" }
	subject := fmt.Sprintf("[Netcore] %s: %s", action, payload.Title)
	body := fmt.Sprintf("%s\n\nIncident: %s\nSeverity: %s\nStatus: %s\nOrganization event: %s\n\nOpen Netcore to review the incident and its timeline.\n",
		action, payload.Title, payload.Severity, payload.Status, event.ID)
	for _, recipient := range recipients {
		var alreadyFinal bool
		err := d.pool.QueryRow(ctx, `SELECT EXISTS (
			SELECT 1 FROM notification_email_deliveries
			WHERE organization_id=$1 AND outbox_id=$2 AND user_id=$3
			  AND status IN ('delivered','permanent_failed')
		)`, event.OrganizationID, event.ID, recipient.userID).Scan(&alreadyFinal)
		if err != nil { return fmt.Errorf("check prior email delivery: %w", err) }
		if alreadyFinal { continue }

		idempotencyKey := "netcore-email:" + event.ID + ":" + recipient.userID
		sendErr := d.sender.Send(ctx, EmailMessage{To: recipient.address, Subject: subject, Text: body, IdempotencyKey: idempotencyKey})
		if sendErr != nil {
			var permanent PermanentError
			var permanentPtr *PermanentError
			if errors.As(sendErr, &permanent) || errors.As(sendErr, &permanentPtr) {
				errorCode := "recipient_rejected"
				if strings.Contains(sendErr.Error(), "invalid recipient") { errorCode = "invalid_recipient" }
				if err := d.recordRecipientOutcome(ctx, event, recipient.userID, "permanent_failed", errorCode); err != nil {
					return fmt.Errorf("record permanent email failure: %w", err)
				}
				continue
			}
			// A transient transport error retries the event; already-final recipients are skipped next time.
			return fmt.Errorf("send incident email: %w", sendErr)
		}
		if err := d.recordRecipientOutcome(ctx, event, recipient.userID, "delivered", ""); err != nil {
			return fmt.Errorf("record email delivery: %w", err)
		}
	}
	return nil
}

func (d *EmailDispatcher) recordRecipientOutcome(ctx context.Context, event Event, userID, status, errorCode string) error {
	var deliveredAt any
	if status == "delivered" { deliveredAt = "now()" }
	_, err := d.pool.Exec(ctx, `INSERT INTO notification_email_deliveries
		(organization_id,outbox_id,user_id,status,error_code,delivered_at)
		VALUES($1,$2,$3,$4,NULLIF($5,''),CASE WHEN $4='delivered' THEN now() ELSE NULL END)
		ON CONFLICT (organization_id,outbox_id,user_id)
		DO UPDATE SET status=EXCLUDED.status,error_code=EXCLUDED.error_code,delivered_at=EXCLUDED.delivered_at`,
		event.OrganizationID, event.ID, userID, status, errorCode)
	_ = deliveredAt
	return err
}
