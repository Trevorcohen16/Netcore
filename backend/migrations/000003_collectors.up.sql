-- Collector machine identities and narrowly scoped device assignments.
-- Raw enrollment tokens and collector credentials are never stored.
CREATE TABLE collectors (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    site_id UUID,
    name TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 120),
    status TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'active', 'revoked')),
    enrollment_token_hash BYTEA UNIQUE
        CHECK (enrollment_token_hash IS NULL OR octet_length(enrollment_token_hash) = 32),
    enrollment_expires_at TIMESTAMPTZ,
    enrolled_at TIMESTAMPTZ,
    credential_hash BYTEA UNIQUE
        CHECK (credential_hash IS NULL OR octet_length(credential_hash) = 32),
    credential_version BIGINT NOT NULL DEFAULT 0 CHECK (credential_version >= 0),
    last_seen_at TIMESTAMPTZ,
    agent_version TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    revoked_at TIMESTAMPTZ,
    FOREIGN KEY (organization_id, site_id)
        REFERENCES sites(organization_id, id) ON DELETE RESTRICT,
    UNIQUE (organization_id, id),
    CHECK (
        (status = 'pending' AND enrollment_token_hash IS NOT NULL
            AND enrollment_expires_at IS NOT NULL AND credential_hash IS NULL
            AND enrolled_at IS NULL AND revoked_at IS NULL)
        OR
        (status = 'active' AND enrollment_token_hash IS NULL
            AND credential_hash IS NOT NULL AND enrolled_at IS NOT NULL
            AND revoked_at IS NULL)
        OR
        (status = 'revoked' AND enrollment_token_hash IS NULL
            AND credential_hash IS NULL AND revoked_at IS NOT NULL)
    )
);
CREATE INDEX collectors_org_created_idx ON collectors (organization_id, created_at DESC);
CREATE INDEX collectors_active_idx ON collectors (organization_id, last_seen_at DESC)
    WHERE status = 'active';

CREATE TABLE collector_device_assignments (
    organization_id UUID NOT NULL,
    collector_id UUID NOT NULL,
    device_id UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (collector_id, device_id),
    FOREIGN KEY (organization_id, collector_id)
        REFERENCES collectors(organization_id, id) ON DELETE CASCADE,
    FOREIGN KEY (organization_id, device_id)
        REFERENCES devices(organization_id, id) ON DELETE CASCADE
);
CREATE INDEX collector_device_assignments_device_idx
    ON collector_device_assignments (organization_id, device_id);

-- Short-lived nonce records support replay rejection for authenticated requests.
CREATE TABLE collector_request_nonces (
    collector_id UUID NOT NULL REFERENCES collectors(id) ON DELETE CASCADE,
    nonce_hash BYTEA NOT NULL CHECK (octet_length(nonce_hash) = 32),
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (collector_id, nonce_hash),
    CHECK (expires_at > created_at)
);
CREATE INDEX collector_request_nonces_expiry_idx
    ON collector_request_nonces (expires_at);

-- Dedicated raw check results keep idempotency and collector provenance explicit.
CREATE TABLE collector_measurements (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    organization_id UUID NOT NULL,
    collector_id UUID NOT NULL,
    device_id UUID NOT NULL,
    measurement_id UUID NOT NULL,
    check_type TEXT NOT NULL CHECK (check_type IN ('icmp')),
    result TEXT NOT NULL CHECK (result IN ('success', 'timeout', 'error')),
    observed_at TIMESTAMPTZ NOT NULL,
    received_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    latency_ms DOUBLE PRECISION,
    packets_sent SMALLINT NOT NULL DEFAULT 1 CHECK (packets_sent BETWEEN 1 AND 20),
    packets_received SMALLINT NOT NULL DEFAULT 0 CHECK (packets_received BETWEEN 0 AND packets_sent),
    config_version BIGINT NOT NULL CHECK (config_version >= 0),
    FOREIGN KEY (organization_id, collector_id)
        REFERENCES collectors(organization_id, id) ON DELETE CASCADE,
    FOREIGN KEY (organization_id, device_id)
        REFERENCES devices(organization_id, id) ON DELETE CASCADE,
    UNIQUE (collector_id, measurement_id),
    CHECK (latency_ms IS NULL OR (latency_ms >= 0 AND latency_ms <= 600000)),
    CHECK ((result = 'success' AND packets_received > 0)
        OR (result IN ('timeout', 'error') AND packets_received = 0))
);
CREATE INDEX collector_measurements_device_time_idx
    ON collector_measurements (organization_id, device_id, observed_at DESC);
CREATE INDEX collector_measurements_collector_time_idx
    ON collector_measurements (collector_id, received_at DESC);
