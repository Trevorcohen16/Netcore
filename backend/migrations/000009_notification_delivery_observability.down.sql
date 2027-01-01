DROP INDEX IF EXISTS notification_outbox_org_status_idx;
DROP INDEX IF EXISTS notification_delivery_attempts_outbox_idx;
DROP INDEX IF EXISTS notification_delivery_attempts_org_history_idx;
DROP TABLE IF EXISTS notification_delivery_attempts;
ALTER TABLE notification_outbox
    DROP COLUMN IF EXISTS failed_at,
    DROP COLUMN IF EXISTS last_attempt_at;
