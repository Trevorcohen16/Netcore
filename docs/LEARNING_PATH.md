# Netcore Learning Path

This guide helps us understand why each component exists, not just copy code.

## How we will learn

Every milestone should include the operational problem, concepts and vocabulary, architecture and trade-offs, implementation, tests and what they prove, security/failure cases, and a short review exercise.

## Project map

| Component | Responsibility | Why it exists |
| --- | --- | --- |
| Web console (Next.js/TypeScript) | Operator interface | Lets NOC teams inspect and manage network assets |
| Go control plane | API, identity, authorization, orchestration | Central place for trusted business rules |
| PostgreSQL | Durable relational data | Stores organizations, sites, devices, incidents, and audit history |
| Edge collector (Go) | Performs approved checks near customer networks | Reaches devices that are not publicly accessible |
| Metrics pipeline | Stores time-series observations | Makes availability and capacity trends measurable |

## Authentication and authorization

Authentication answers "who is making this request?" Authorization answers "what is this person allowed to do?" Netcore hashes passwords with Argon2id, issues random browser session tokens, and stores only their SHA-256 digests. Every organization route checks membership in PostgreSQL. A URL organization ID is only a selector, never proof of access.

## Site inventory

A site is a physical or logical network location: an ISP point of presence (POP), tower, office, data centre, or customer facility. The site API supports listing, creating, reading, and renaming sites. It validates names, site codes, coordinate pairs/ranges, and IANA timezones (for Uganda, use `Africa/Kampala`). Site codes are unique within an organization. Site deletion is withheld because the schema currently cascades deletion to devices; we need a safe archival policy before exposing destructive behavior.

## Device inventory

A device is a managed asset such as a router, switch, firewall, access point, server, OLT, or ONU. Each device belongs to one site and one organization. A composite foreign key prevents a device from referencing a site in another tenant.

The device API supports listing (optionally by site), creation, detail, renaming, and enabling/disabling monitoring. It validates IPv4/IPv6 management addresses and device types. New devices start with status `unknown`; the browser cannot mark them online. A future authenticated collector will report observations and determine status. Registration does not connect to or scan the supplied management address.

## PostgreSQL integration testing

Unit tests prove validation and permission logic, but cannot prove that PostgreSQL session lookup, membership checks, foreign keys, and HTTP handlers work together. The integration test provisions two tenants, creates a session for a user who belongs only to tenant A, and verifies that tenant A's sites/devices are accessible while tenant B's are concealed with 404.

GitHub Actions provisions PostgreSQL 16 for the backend job and runs this test on every CI execution. Locally, point `NETCORE_TEST_DATABASE_URL` at a dedicated disposable database before running `go test ./...`. Never point it at production.

## Security and next steps

Database queries for resources must always scope by both organization ID and resource ID. Device creation must prove that its selected site belongs to the same organization. Monitoring credentials must not be accepted as arbitrary client fields; they need a separate encrypted secret-management design. Collector telemetry must use a dedicated device/collector identity, not a user's browser session.

Authentication still needs rate limiting, email verification and recovery, CSRF/origin protection, session management, audit events, and independent security review before production use.

## Review questions

1. Why is a device inserted using an organization-scoped `INSERT ... SELECT`?
2. Why is `status` not accepted from the device creation request?
3. Why should the API not automatically probe a management IP at registration time?
4. What should happen to incident history when a device is decommissioned?
