CREATE TABLE notification_email_deliveries (
    organization_id UUID NOT NULL,
    outbox_id UUID NOT NULL,
    user_id UUID NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('delivered')),
    delivered_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id, outbox_id, user_id),
    FOREIGN KEY (organization_id, outbox_id)
        REFERENCES notification_outbox(organization_id, id) ON DELETE CASCADE,
    FOREIGN KEY (organization_id, user_id)
        REFERENCES organization_memberships(organization_id, user_id) ON DELETE CASCADE
);

CREATE INDEX notification_email_deliveries_history_idx
    ON notification_email_deliveries (organization_id, delivered_at DESC);
