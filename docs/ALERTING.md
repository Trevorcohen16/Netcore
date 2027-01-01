# Alerting and incident management

Netcore Community includes organization-scoped alert rules and an incident workflow.

## Alert rules

- `device_unreachable`: opens an incident after three consecutive fresh ICMP timeouts within the collector freshness window (90 seconds).
- `packet_loss`: opens an incident when packet loss reaches the configured percentage over a rolling five-minute window.
- `latency`: opens an incident when average successful-check latency reaches the configured millisecond threshold over a rolling five-minute window.

Rules have a name, severity (`info`, `warning`, `major`, or `critical`), and enabled state. Rules are evaluated when new successful or timed-out collector measurements are ingested. Collector execution errors are excluded because they do not establish target reachability.

Each rule/device pair has a deterministic deduplication key. Only one active incident is created for that pair. When a later measurement shows the rule is no longer breached, Netcore resolves the active incident and records a recovery event. A later breach can create a new incident.

## Incident workflow

Incidents can be listed by status, acknowledged, moved to investigation, manually resolved, assigned to an organization member, and annotated with comments. Each action/comment is recorded in the incident timeline. Tenant scope is enforced in every query; assignees must be members of the same organization.

## API

All routes are under `/api/v1/organizations/{organizationID}` and require a valid user session plus organization membership.

| Method | Route | Permission |
|---|---|---|
| GET | `/alert-rules` | organization:read |
| POST | `/alert-rules` | operations:write |
| PATCH | `/alert-rules/{ruleID}` | operations:write |
| GET | `/incidents` | organization:read |
| POST | `/incidents/{incidentID}/acknowledge` | incidents:write |
| POST | `/incidents/{incidentID}/investigate` | incidents:write |
| POST | `/incidents/{incidentID}/resolve` | incidents:write |
| POST | `/incidents/{incidentID}/assign` | incidents:write |
| POST | `/incidents/{incidentID}/comments` | incidents:write |
| GET | `/incidents/{incidentID}/timeline` | organization:read |

## Operational limitations

- Alert evaluation is synchronous with telemetry ingestion so measurements and resulting incident state commit atomically. A failed evaluation rejects that measurement batch rather than silently losing an alert transition.
- Rules currently apply organization-wide to each monitored device; per-site/per-device rule scoping and maintenance windows are future work.
- The unreachable rule requires fresh measurements. A collector that stops reporting entirely is not yet independently detected by a collector-heartbeat alert.
- Email, SMS, Telegram and webhook delivery are not implemented yet. This milestone creates and tracks incidents in the application only.
- Thresholds are initial operational defaults and must be validated against real networks before production use.
- Alert history and incident actions are retained in PostgreSQL; retention policies and export are future work.
