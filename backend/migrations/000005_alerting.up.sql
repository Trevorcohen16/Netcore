ALTER TABLE incidents DROP CONSTRAINT IF EXISTS incidents_organization_id_deduplication_key_key;
ALTER TABLE incidents ADD CONSTRAINT incidents_org_id_unique UNIQUE (organization_id,id);
CREATE UNIQUE INDEX incidents_active_deduplication_idx
    ON incidents (organization_id, deduplication_key)
    WHERE status <> 'resolved';

CREATE TABLE alert_rules (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    name TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 2 AND 120),
    metric TEXT NOT NULL CHECK (metric IN ('device_unreachable', 'packet_loss', 'latency')),
    threshold DOUBLE PRECISION,
    severity TEXT NOT NULL CHECK (severity IN ('info', 'warning', 'major', 'critical')),
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((metric = 'device_unreachable' AND threshold IS NULL) OR
           (metric = 'packet_loss' AND threshold > 0 AND threshold <= 100) OR
           (metric = 'latency' AND threshold > 0 AND threshold <= 600000)),
    UNIQUE (organization_id, id)
);
CREATE INDEX alert_rules_org_enabled_idx ON alert_rules (organization_id, enabled);

CREATE TABLE incident_events (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    organization_id UUID NOT NULL,
    incident_id UUID NOT NULL,
    actor_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
    event_type TEXT NOT NULL CHECK (event_type IN ('created', 'acknowledged', 'investigating', 'assigned', 'commented', 'resolved', 'reopened', 'recovered')),
    message TEXT,
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (organization_id, incident_id)
        REFERENCES incidents(organization_id, id) ON DELETE CASCADE
);
CREATE INDEX incident_events_timeline_idx ON incident_events (organization_id, incident_id, created_at ASC);
