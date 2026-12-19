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

	rows, err := d.pool.Query(ctx, `SELECT u.email
		FROM organization_memberships m
		JOIN users u ON u.id=m.user_id
		JOIN notification_preferences p ON p.organization_id=m.organization_id AND p.user_id=m.user_id
		WHERE m.organization_id=$1 AND p.email_enabled=TRUE
		  AND CASE p.minimum_severity WHEN 'info' THEN 1 WHEN 'warning' THEN 2 WHEN 'major' THEN 3 WHEN 'critical' THEN 4 ELSE 1 END
		      <= CASE $2 WHEN 'info' THEN 1 WHEN 'warning' THEN 2 WHEN 'major' THEN 3 WHEN 'critical' THEN 4 ELSE 1 END
		ORDER BY u.email`, event.OrganizationID, payload.Severity)
	if err != nil { return fmt.Errorf("load email notification recipients: %w", err) }
	defer rows.Close()
	recipients := make([]string, 0)
	for rows.Next() {
		var address string
		if err := rows.Scan(&address); err != nil { return fmt.Errorf("read email recipient: %w", err) }
		recipients = append(recipients, address)
	}
	if err := rows.Err(); err != nil { return fmt.Errorf("read email recipients: %w", err) }

	action := "Network incident opened"
	if event.Type == "incident.recovered" { action = "Network incident recovered" }
	subject := fmt.Sprintf("[Netcore] %s: %s", action, payload.Title)
	body := fmt.Sprintf("%s\n\nIncident: %s\nSeverity: %s\nStatus: %s\nOrganization event: %s\n\nOpen Netcore to review the incident and its timeline.\n",
		action, payload.Title, payload.Severity, payload.Status, event.ID)
	for _, recipient := range recipients {
		if err := d.sender.Send(ctx, EmailMessage{To: recipient, Subject: subject, Text: body}); err != nil {
			// Do not include the recipient address or provider response in persisted errors.
			return fmt.Errorf("send incident email: %w", err)
		}
	}
	return nil
}
