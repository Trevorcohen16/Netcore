# Architecture

## Direction

Begin with a modular control-plane API and a separate edge collector. Keep boundaries explicit so collection can scale independently later. Do not start with microservices.

## Logical design

```text
Operator / NOC / MSP
        |
    Web application
        |
     HTTPS API
        |
  Go control plane
   |      |       |
Identity Inventory Incidents
   |      |       |
      PostgreSQL
          |
   Metrics / event data
          |
 Authenticated ingestion
          |
    Go site collector
      /    |     \
   ICMP  SNMPv3 Syslog
     |     |      |
  Routers switches firewalls APs servers CPE
```

## Deployment models

- **Single operator:** one control plane, PostgreSQL, and collectors at remote sites.
- **MSP:** shared control plane with strict organization-level authorization, scoped technicians, and per-tenant audit history.
- **Hosted (future):** managed control plane with outbound-only collector connections where practical.

## Technology choices

| Layer | Initial choice | Reason |
| --- | --- | --- |
| API and collector | Go | Concurrency and simple deployment |
| Web UI | Next.js + TypeScript | Mature typed frontend ecosystem |
| Database | PostgreSQL | Relational integrity and mature operations |
| Time series | PostgreSQL initially | Avoid premature operational complexity |
| Protocols | ICMP, SNMPv3, syslog, vendor adapters | Standards-first collection |
| Packaging | Docker Compose | Reproducible deployments |

## Initial domain model

- organizations
- users and organization_memberships
- sites
- devices and interfaces
- checks and measurements
- incidents and incident_events
- maintenance_windows
- collector_registrations
- audit_events

Every tenant-owned record must carry an organization identifier or be reachable only through a tenant-scoped parent with database-enforced constraints. Tenant identity must come from authenticated server context, never a client-supplied organization ID alone.

## Collector design

- Collector initiates authenticated communication to the control plane.
- Credentials are unique per collector, scoped, revocable, and rotatable.
- Polling schedules use jitter and bounded concurrency.
- Timeouts and retry budgets are explicit.
- Collection is read-only in the MVP.
- SNMPv3 authPriv is preferred. SNMPv1/v2c are legacy options and must be marked weaker.
- Never store community strings or device credentials in logs.
- Include observed_at, received_at, target identity, check type, result, and collector identity.
- Collector offline state is distinct from target device state.

## API conventions

- Public endpoints under /api/v1.
- JSON bodies and UTC RFC 3339 timestamps.
- Stable machine-readable error codes.
- Pagination for collection endpoints.
- Idempotency for ingestion and incident creation.
- Publish an OpenAPI contract before declaring integrations stable.

## Reliability

- Configurable measurement resolution and retention.
- Aggregate older measurements for long-term trends.
- Bounded queues and backpressure between polling and ingestion.
- Concurrency limits; never launch an unbounded goroutine per target.
- Index by tenant, device, and time.
- Track collector lag, poll duration, failures, ingestion errors, and database pool saturation.
- Define backup, restore, upgrade, and rollback procedures before production use.

See [COLLECTOR.md](COLLECTOR.md) for the collector enrollment protocol, telemetry contract, and threat model. See [SECURITY.md](SECURITY.md) for platform-wide security boundaries.
