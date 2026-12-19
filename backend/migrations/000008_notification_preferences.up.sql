CREATE TABLE notification_preferences (
    organization_id UUID NOT NULL,
    user_id UUID NOT NULL,
    in_app_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    minimum_severity TEXT NOT NULL DEFAULT 'info'
        CHECK (minimum_severity IN ('info','warning','major','critical')),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id,user_id),
    FOREIGN KEY (organization_id,user_id)
        REFERENCES organization_memberships(organization_id,user_id) ON DELETE CASCADE
);

CREATE INDEX notification_preferences_enabled_idx
    ON notification_preferences (organization_id,user_id)
    WHERE in_app_enabled = TRUE;
