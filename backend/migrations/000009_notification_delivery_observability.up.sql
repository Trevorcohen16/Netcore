ALTER TABLE notification_outbox
    ADD COLUMN last_attempt_at TIMESTAMPTZ,
    ADD COLUMN failed_at TIMESTAMPTZ;

CREATE TABLE notification_delivery_attempts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL,
    outbox_id UUID NOT NULL,
    attempt_number INTEGER NOT NULL CHECK (attempt_number > 0),
    worker_id TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('started','delivered','retryable_failed','permanent_failed','exhausted','abandoned')),
    started_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    completed_at TIMESTAMPTZ,
    duration_ms BIGINT CHECK (duration_ms IS NULL OR duration_ms >= 0),
    error_code TEXT,
    UNIQUE (organization_id, outbox_id, attempt_number),
    FOREIGN KEY (organization_id, outbox_id)
        REFERENCES notification_outbox(organization_id, id) ON DELETE CASCADE,
    CHECK (
        (status = 'started' AND completed_at IS NULL)
        OR (status <> 'started' AND completed_at IS NOT NULL)
    )
);

CREATE INDEX notification_delivery_attempts_org_history_idx
    ON notification_delivery_attempts (organization_id, started_at DESC);

CREATE INDEX notification_delivery_attempts_outbox_idx
    ON notification_delivery_attempts (organization_id, outbox_id, attempt_number DESC);

CREATE INDEX notification_outbox_org_status_idx
    ON notification_outbox (organization_id, status, created_at DESC);
