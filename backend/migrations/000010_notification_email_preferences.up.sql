ALTER TABLE notification_preferences
    ADD COLUMN email_enabled BOOLEAN NOT NULL DEFAULT FALSE;

COMMENT ON COLUMN notification_preferences.email_enabled IS
    'Explicit opt-in for incident notification email delivery.';
