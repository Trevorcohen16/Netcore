CREATE TABLE collector_audit_events (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    collector_id UUID NOT NULL,
    actor_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
    event_type TEXT NOT NULL CHECK (event_type IN ('created','enrolled','rotated','revoked')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (organization_id, collector_id)
        REFERENCES collectors(organization_id, id) ON DELETE CASCADE
);
CREATE INDEX collector_audit_events_org_time_idx
    ON collector_audit_events (organization_id, created_at DESC);
