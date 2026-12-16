CREATE TABLE notification_inbox (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL,
    user_id UUID NOT NULL,
    outbox_id UUID NOT NULL,
    event_type TEXT NOT NULL CHECK (event_type IN ('incident.created', 'incident.recovered')),
    payload JSONB NOT NULL CHECK (jsonb_typeof(payload) = 'object'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    read_at TIMESTAMPTZ,
    FOREIGN KEY (organization_id, user_id)
        REFERENCES organization_memberships(organization_id, user_id) ON DELETE CASCADE,
    FOREIGN KEY (organization_id, outbox_id)
        REFERENCES notification_outbox(organization_id, id) ON DELETE CASCADE,
    UNIQUE (organization_id, outbox_id, user_id)
);

CREATE INDEX notification_inbox_user_unread_idx
    ON notification_inbox (organization_id, user_id, created_at DESC)
    WHERE read_at IS NULL;

CREATE INDEX notification_inbox_user_history_idx
    ON notification_inbox (organization_id, user_id, created_at DESC);
