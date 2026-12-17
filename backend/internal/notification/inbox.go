package notification

import (
    "context"
    "errors"

    "github.com/jackc/pgx/v5/pgxpool"
)

// InboxDispatcher fans each incident event out to members whose preferences
// permit in-app delivery. The unique constraint makes retries idempotent.
type InboxDispatcher struct { pool *pgxpool.Pool }

func NewInboxDispatcher(pool *pgxpool.Pool) (*InboxDispatcher,error) {
    if pool==nil { return nil,errors.New("database pool is required") }
    return &InboxDispatcher{pool:pool},nil
}

func (d *InboxDispatcher) Dispatch(ctx context.Context,event Event) error {
    tx,err:=d.pool.Begin(ctx)
    if err!=nil{return err}
    defer func(){_ = tx.Rollback(ctx)}()
    _,err=tx.Exec(ctx,`INSERT INTO notification_inbox
        (organization_id,user_id,outbox_id,event_type,payload)
        SELECT $1,m.user_id,$2,$3,$4::jsonb
        FROM organization_memberships m
        LEFT JOIN notification_preferences p
          ON p.organization_id=m.organization_id AND p.user_id=m.user_id
        WHERE m.organization_id=$1
          AND COALESCE(p.in_app_enabled,TRUE)=TRUE
          AND CASE COALESCE(p.minimum_severity,'info')
              WHEN 'info' THEN 1 WHEN 'warning' THEN 2 WHEN 'major' THEN 3 WHEN 'critical' THEN 4
              ELSE 1 END
            <= CASE COALESCE($4::jsonb->>'severity','info')
              WHEN 'info' THEN 1 WHEN 'warning' THEN 2 WHEN 'major' THEN 3 WHEN 'critical' THEN 4
              ELSE 1 END
        ON CONFLICT (organization_id,outbox_id,user_id) DO NOTHING`,
        event.OrganizationID,event.ID,event.Type,string(event.Payload))
    if err!=nil{return err}
    return tx.Commit(ctx)
}
