CREATE TABLE notification_email_deliveries (
    organization_id UUID NOT NULL,
    outbox_id UUID NOT NULL,
    user_id UUID NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('delivered', 'permanent_failed')),
    error_code TEXT CHECK (error_code IS NULL OR error_code IN ('invalid_recipient', 'recipient_rejected')),
    delivered_at TIMESTAMPTZ,
    PRIMARY KEY (organization_id, outbox_id, user_id),
    FOREIGN KEY (organization_id, outbox_id)
        REFERENCES notification_outbox(organization_id, id) ON DELETE CASCADE,
    FOREIGN KEY (organization_id, user_id)
        REFERENCES organization_memberships(organization_id, user_id) ON DELETE CASCADE,
    CHECK (
        (status = 'delivered' AND delivered_at IS NOT NULL AND error_code IS NULL)
        OR (status = 'permanent_failed' AND delivered_at IS NULL AND error_code IS NOT NULL)
    )
);

CREATE INDEX notification_email_deliveries_history_idx
    ON notification_email_deliveries (organization_id, status);
