DROP TABLE IF EXISTS incident_events;
DROP TABLE IF EXISTS alert_rules;
DROP INDEX IF EXISTS incidents_active_deduplication_idx;
ALTER TABLE incidents DROP CONSTRAINT IF EXISTS incidents_org_id_unique;
ALTER TABLE incidents ADD CONSTRAINT incidents_organization_id_deduplication_key_key
    UNIQUE (organization_id, deduplication_key);
