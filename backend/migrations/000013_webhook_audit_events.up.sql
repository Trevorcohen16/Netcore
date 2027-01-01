CREATE TABLE notification_webhook_audit_events (
 organization_id UUID NOT NULL,
 endpoint_id UUID NOT NULL,
 actor_user_id UUID NOT NULL,
 event_type TEXT NOT NULL CHECK(event_type IN ('created','secret_rotated','revoked')),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 FOREIGN KEY(organization_id,endpoint_id) REFERENCES notification_webhook_endpoints(organization_id,id) ON DELETE CASCADE,
 FOREIGN KEY(organization_id,actor_user_id) REFERENCES organization_memberships(organization_id,user_id) ON DELETE CASCADE
);
CREATE INDEX notification_webhook_audit_history_idx ON notification_webhook_audit_events(organization_id,endpoint_id,created_at DESC);
