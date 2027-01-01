# Roadmap

> Edition policy: implement broadly useful, self-hostable capabilities in **Netcore Community** (this public repository). Proprietary hosted operations and advanced commercial services belong in the separate private **Netcore Business** repository. See [EDITIONS.md](EDITIONS.md).

Features are complete only when tests, documentation, and safe failure behavior are included.

## Milestone 0 — Foundation
- [x] Product definition, architecture, and security principles
- [x] Go API runtime, PostgreSQL readiness, and versioned migrations
- [x] Initial tenant-aware database schema
- [x] Registration, login, logout, session verification, and organization RBAC

## Milestone 1 — Inventory and sites
- [x] Organization detail and owner-only organization name update APIs
- [x] Site listing, creation, detail, and rename APIs (organization-scoped)
- [x] Device listing, creation, detail, rename, and monitoring toggle APIs (organization-scoped)
- [x] Site/device input validation and organization/site relationship enforcement
- [x] PostgreSQL integration tests proving cross-tenant site and device reads/updates are denied
- [x] GitHub Actions PostgreSQL 16 service runs the integration suite
- [ ] Site archival/deletion and complete site editing
- [ ] Device decommissioning, metadata editing, labels, and bulk import/export
- [ ] Inventory search, filters, and cursor pagination
- [x] Collector protocol and threat model documented (implementation pending)
- [x] Collector registration, one-time enrollment, hashed credentials, heartbeat authentication, replay protection, and revocation
- [x] Desired-state delivery and authenticated device telemetry
- [~] Basic operator web interface — authenticated Next.js shell, live site/device inventory, derived health, history, site/device creation, monitoring toggles, and collector list/create/rotate/revoke workflows are connected; other operational modules remain pending

## Milestone 2 — First collector
- [x] Collector enrollment and revocation
- [x] Credential rotation
- [x] ICMP availability and latency checks
- [x] Poll scheduling, timeouts, jitter, and concurrency limits
- [x] Authenticated telemetry ingestion
- [x] Derived online / degraded / unreachable / unknown health endpoint with stale-data handling and conservative thresholds
- [x] Tenant-scoped device monitoring history API with availability, packet-loss, average latency, p95 latency, and bounded time-series buckets

## Milestone 3 — Incidents and notifications
- [x] Alert rules for unreachable devices, packet loss and latency with active-incident deduplication and recovery transitions
- [x] Incident acknowledge, investigate, assign, annotate, resolve, and activity timeline
- [ ] Maintenance windows
- [x] Durable notification outbox with transactional incident enqueue, leased Go worker, retry handling, idempotent in-app fan-out, tenant/user-scoped inbox API, per-user severity preferences, attempt ledger, tenant-scoped delivery history API, and PostgreSQL worker lifecycle integration tests
- [~] Opt-in incident email delivery through a provider-neutral EmailSender interface and STARTTLS SMTP adapter; email preferences are exposed in the API and dashboard. Live SMTP provider testing and idempotent provider delivery remain pending.
- [x] Incident timeline and audit history
- [ ] SMS, Telegram and signed webhook notification delivery

## Milestone 4 — ISP/WISP visibility
- [ ] SNMPv3 polling and traps
- [ ] Interface utilization and error counters
- [ ] Site and tower hierarchy
- [ ] Wireless vendor/API adapters tested against real supported hardware
- [ ] Topology and dependency mapping

## Milestone 5 — Operations intelligence
- [ ] Capacity trends and utilization reports
- [ ] Availability/SLA reporting
- [ ] IPAM foundations
- [ ] RADIUS and billing integrations
- [ ] MSP multi-customer workflows

## Milestone 6 — Production readiness
- [x] Initial collector threat model documented
- [ ] Independent security review
- [ ] Backup/restore and upgrade testing
- [ ] Load and soak tests
- [ ] Observability and SLOs
- [ ] Signed releases and software bill of materials
- [ ] Deployment guides and operator runbooks

## Release gate

Do not call a release production-ready until authentication, authorization, tenant isolation, collector authentication, secret handling, retention, backups, monitoring, and security testing are implemented and verified.
