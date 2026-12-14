# Roadmap

> Edition policy: implement the broadly useful, self-hostable capabilities in **Netcore Community** (this public repository). Proprietary hosted operations and advanced commercial services belong in the separate private **Netcore Business** repository. See [EDITIONS.md](EDITIONS.md).

Features are complete only when tests, documentation, and safe failure behavior are included.

## Milestone 0 — Foundation
- [x] Product definition and target users
- [x] Architecture and security principles
- [x] Go API runtime and PostgreSQL health check
- [x] Initial tenant-aware database schema
- [ ] CI and linting verification
- [x] Versioned PostgreSQL migration runner (startup application, migration ledger, transaction, advisory lock)
- [x] Authentication data model (sessions and invitations)
- [x] Registration, login, logout, and session verification endpoint
- [x] Reusable authentication middleware and organization permission policy (unit-tested)\n- [ ] PostgreSQL cross-tenant integration tests and resource-level authorization

## Milestone 1 — Inventory and sites
- [ ] Organization, site, and device APIs
- [ ] Role-based authorization and tenant isolation tests
- [ ] Device lifecycle, labels, and import/export
- [ ] Basic operator web interface

## Milestone 2 — First collector
- [ ] Collector enrollment, revocation, and key rotation
- [ ] ICMP availability and latency checks
- [ ] Poll scheduling, timeouts, jitter, and concurrency limits
- [ ] Authenticated ingestion
- [ ] Online / degraded / unreachable / unknown states

## Milestone 3 — Incidents and notifications
- [ ] Alert rules and deduplication
- [ ] Incident acknowledge, assign, annotate, resolve
- [ ] Maintenance windows
- [ ] Email and webhook notifications
- [ ] Incident timeline and audit history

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
- [ ] Threat model and independent security review
- [ ] Backup/restore and upgrade testing
- [ ] Load and soak tests
- [ ] Observability and SLOs
- [ ] Signed releases and software bill of materials
- [ ] Deployment guides and operator runbooks

## Release gate

Do not call a release production-ready until authentication, authorization, tenant isolation, collector authentication, secret handling, retention, backups, monitoring, and security testing are implemented and verified.
