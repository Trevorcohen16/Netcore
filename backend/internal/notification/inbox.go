package notification

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
)

// InboxDispatcher fans each incident event out to the organization's current
// members. The unique constraint makes retries safe and prevents duplicate inbox items.
type InboxDispatcher struct { pool *pgxpool.Pool }

func NewInboxDispatcher(pool *pgxpool.Pool) (*InboxDispatcher, error) {
	if pool == nil { return nil, errors.New("database pool is required") }
	return &InboxDispatcher{pool: pool}, nil
}

func (d *InboxDispatcher) Dispatch(ctx context.Context, event Event) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil { return err }
	defer func(){ _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `INSERT INTO notification_inbox
		(organization_id,user_id,outbox_id,event_type,payload)
		SELECT $1,m.user_id,$2,$3,$4::jsonb
		FROM organization_memberships m
		WHERE m.organization_id=$1
		ON CONFLICT (organization_id,outbox_id,user_id) DO NOTHING`,
		event.OrganizationID,event.ID,event.Type,string(event.Payload))
	if err != nil { return err }
	return tx.Commit(ctx)
}
