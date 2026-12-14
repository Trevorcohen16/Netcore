# Netcore Learning Path

This guide helps us understand why each component exists, not just copy code.

## How we will learn

Every milestone should include: the operational problem, concepts and vocabulary, architecture and trade-offs, a small implementation, tests and what they prove, security and failure cases, and a short review exercise.

## Project map

| Component | Responsibility | Why it exists |
| --- | --- | --- |
| Web console (Next.js/TypeScript) | Operator interface | Lets NOC teams inspect and manage network assets |
| Go control plane | API, identity, authorization, orchestration | Central place for trusted business rules |
| PostgreSQL | Durable relational data | Stores organizations, sites, devices, incidents, and audit history |
| Edge collector (Go) | Performs approved checks near customer networks | Reaches devices that are not publicly accessible |
| Metrics pipeline | Stores time-series observations | Makes availability and capacity trends measurable |

## Core concepts

- Control plane: the central service that defines desired configuration and coordinates work.
- Edge collector: a process deployed at a site that performs monitoring and reports results to the control plane.
- Multi-tenancy: one installation serves multiple organizations while preventing one organization from seeing another's data.
- RBAC: role-based access control; permissions are derived from a user's role in an organization.
- Session token: a random secret proving that a browser has authenticated. The raw token is sensitive and must not be stored in the database.
- Token hash: a one-way digest used to look up or revoke a session without storing its bearer secret.
- Migration: a versioned database change applied consistently to development, test, and production databases.
- Audit event: a durable record of who attempted an important action, what resource it affected, and whether it succeeded.

## Database migrations

The Go API embeds numbered SQL migrations into its binary and applies pending migrations before opening its HTTP listener. PostgreSQL stores applied versions in `schema_migrations`. Each migration runs in a transaction, and an advisory lock prevents two API replicas from applying the same migration simultaneously. Automatic rollback is intentionally not performed at startup because dropping data is dangerous.

## Authentication and authorization

Authentication answers "who is making this request?" Authorization answers "what is this person allowed to do?" Netcore uses a random browser session token, stores only its SHA-256 digest in PostgreSQL, and verifies it server-side. Passwords are hashed with Argon2id, a deliberately expensive password-hashing algorithm.

Organization authorization adds a second check: the API queries `organization_memberships` for the authenticated user and the exact organization in the route. A URL organization ID is only a selector, never proof of access. Missing membership returns 404, insufficient role returns 403, and database verification failure returns 500.

## Site inventory API: what we just built

A site represents a physical or logical network location: an ISP point of presence (POP), tower, office, data centre, or customer facility. Operators need sites because devices belong to locations, outages often affect a whole location, and capacity planning needs a geographic hierarchy.

The initial API supports:
- List an organization's sites, with a bounded result limit.
- Create a site with a name, optional internal code, address, coordinates, and timezone.
- Read one site scoped to the organization.
- Rename a site.

Site codes are unique per organization. Coordinates are validated as a pair and checked against latitude/longitude ranges. Timezones are checked against the IANA database; for example, Uganda uses `Africa/Kampala`. We deliberately have not exposed site deletion because the current foreign key cascades deletion to devices. A destructive API needs an explicit archival and dependency policy first.

### Why every query includes organization scope

Imagine a technician belongs to ISP A and guesses the ID of a POP belonging to ISP B. The middleware first checks membership in ISP B. Even if the user can read sites in ISP A, the membership check fails and the API returns 404. Site detail and update SQL also include both the organization ID and site ID as defence in depth.

## PostgreSQL integration testing

Unit tests can prove input validation and permission matrices, but they cannot prove that PostgreSQL foreign keys, session lookups, membership queries, and handlers work together. The opt-in integration test uses a dedicated disposable database, creates two tenants and a real session, then verifies allowed and denied HTTP requests. GitHub Actions provisions PostgreSQL 16 and runs this test on every backend CI run.

To run it locally, create a disposable PostgreSQL database and set:

```bash
export NETCORE_TEST_DATABASE_URL='postgres://netcore:netcore@localhost:5432/netcore_test?sslmode=disable'
cd backend
go test ./...
```

Never point this test variable at a production database. The test applies migrations and inserts temporary records; it cleans up its own test rows.

## Important production hardening still required

This is an early authentication and authorization slice, not a production-ready identity service. Add login and registration rate limits, email verification and recovery flows, security event auditing, configurable session lifetime and cleanup, CSRF/origin protection for cookie-authenticated write endpoints, and broader PostgreSQL integration tests for every resource. Never trust proxy-supplied client IP headers unless the deployment explicitly configures trusted proxies.

## Review questions

1. Why does the API check membership even after a user has signed in?
2. Why does a site detail query filter by both `organization_id` and `id`?
3. Why is site deletion withheld until we define what happens to attached devices?
4. What additional tests would prove that a device in one organization cannot reference another organization's site?
