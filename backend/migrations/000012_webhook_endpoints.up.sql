CREATE TABLE notification_webhook_endpoints (
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    id UUID NOT NULL DEFAULT gen_random_uuid(),
    label TEXT NOT NULL CHECK (length(trim(label)) BETWEEN 1 AND 100),
    url TEXT NOT NULL CHECK (length(url) BETWEEN 1 AND 2048),
    encrypted_secret BYTEA NOT NULL CHECK (octet_length(encrypted_secret) >= 29 OR (enabled = FALSE AND octet_length(encrypted_secret) = 0)),
    encryption_key_id TEXT NOT NULL CHECK (length(trim(encryption_key_id)) BETWEEN 1 AND 100),
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    subscribed_events TEXT[] NOT NULL DEFAULT ARRAY['incident.created', 'incident.recovered']::TEXT[],
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id, id),
    CHECK (cardinality(subscribed_events) > 0),
    CHECK (subscribed_events <@ ARRAY['incident.created', 'incident.recovered']::TEXT[])
);

CREATE INDEX notification_webhook_endpoints_active_idx
    ON notification_webhook_endpoints (organization_id, id)
    WHERE enabled = TRUE;

CREATE TABLE notification_webhook_deliveries (
    organization_id UUID NOT NULL,
    outbox_id UUID NOT NULL,
    endpoint_id UUID NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'processing', 'delivered', 'permanent_failed')),
    attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    available_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    lease_owner TEXT,
    lease_token UUID,
    lease_expires_at TIMESTAMPTZ,
    last_attempt_at TIMESTAMPTZ,
    delivered_at TIMESTAMPTZ,
    failed_at TIMESTAMPTZ,
    last_error_code TEXT CHECK (
        last_error_code IS NULL OR last_error_code IN (
            'endpoint_unavailable', 'invalid_endpoint', 'delivery_rejected',
            'worker_lease_expired', 'retry_exhausted'
        )
    ),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id, outbox_id, endpoint_id),
    FOREIGN KEY (organization_id, outbox_id)
        REFERENCES notification_outbox (organization_id, id) ON DELETE CASCADE,
    FOREIGN KEY (organization_id, endpoint_id)
        REFERENCES notification_webhook_endpoints (organization_id, id) ON DELETE CASCADE,
    CHECK (
        (status = 'processing' AND lease_owner IS NOT NULL AND lease_token IS NOT NULL AND lease_expires_at IS NOT NULL)
        OR (status <> 'processing' AND lease_owner IS NULL AND lease_token IS NULL AND lease_expires_at IS NULL)
    ),
    CHECK ((status = 'delivered') = (delivered_at IS NOT NULL)),
    CHECK ((status = 'permanent_failed') = (failed_at IS NOT NULL))
);

CREATE INDEX notification_webhook_deliveries_due_idx
    ON notification_webhook_deliveries (available_at, created_at)
    WHERE status = 'pending';

CREATE INDEX notification_webhook_deliveries_lease_idx
    ON notification_webhook_deliveries (lease_expires_at)
    WHERE status = 'processing';

CREATE INDEX notification_webhook_deliveries_history_idx
    ON notification_webhook_deliveries (organization_id, endpoint_id, created_at DESC);
