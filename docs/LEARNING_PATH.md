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

## Database migrations: how schema changes are applied

The Go API embeds the numbered SQL migration files into its binary and applies pending migrations before opening its HTTP listener. PostgreSQL stores applied versions in `schema_migrations`. Each migration runs in a transaction, and a PostgreSQL advisory lock prevents two API replicas from applying the same migration simultaneously. The runner also recognizes the original development database created by the former Docker init script and records migration 1 as its baseline.

Why this matters: a database schema is part of the application. If one developer has a new column while production does not, the application can fail in confusing ways. Versioned migrations make database changes repeatable and reviewable. The `.up.sql` file moves the schema forward; the `.down.sql` file documents a rollback, but automatic rollback is intentionally not performed at startup because dropping data is dangerous.

## Authentication implementation: request lifecycle

The API exposes registration, login, logout, and session inspection. Registration creates the user, first organization, and owner membership in one database transaction. Login verifies an Argon2id password hash and creates a random session token. The browser receives that token in an HttpOnly cookie while PostgreSQL stores only its SHA-256 digest. Logout revokes the server-side session.

### Password hashing

A password should never be stored directly. Argon2id is deliberately expensive: each guess costs meaningful CPU and memory, making large-scale password guessing more expensive if a database is stolen. Netcore uses a random salt per password and stores the encoded algorithm parameters, salt, and derived hash. During login, it recalculates the hash and compares the result in constant time. This is different from ordinary SHA-256: SHA-256 is designed to be fast, while password hashing should be intentionally slow.

### Browser sessions

The session cookie is HttpOnly, SameSite=Lax, and Secure in production. JavaScript cannot read an HttpOnly cookie. The server hashes the presented token and looks up an unexpired, non-revoked session. This makes server-side revocation possible without storing the raw bearer token.

## Authorization and organization scope

Authentication answers "who is making this request?" Authorization answers "what is this person allowed to do?" Netcore uses both a session and an organization membership lookup. A route such as `/api/v1/organizations/{organizationID}` only identifies the requested organization; the API must still query PostgreSQL to prove that the authenticated user is a member.

The current organization endpoints demonstrate this pattern:
- `GET /api/v1/organizations/{organizationID}` requires `organization:read`.
- `PATCH /api/v1/organizations/{organizationID}` requires `organization:manage`, currently owner-only.

The middleware returns 404 for a missing membership to avoid revealing another tenant's existence, 403 when a member lacks the requested permission, and 500 when the database cannot verify membership. Distinguishing these cases matters: an outage must not be disguised as an authorization denial.

### Role-based access control

Owners can manage the organization. Admins can manage operations and members but cannot perform owner-only organization changes. Operators can manage sites/devices and incidents. Technicians can read inventory and manage incidents. Viewers are read-only. Permissions are selected by server-side route registration; clients never submit their own role.

## Important production hardening still required

This is an early authentication and authorization slice, not a production-ready identity service. Add login and registration rate limits, email verification and recovery flows, security event auditing, configurable session lifetime and cleanup, CSRF/origin protection for cookie-authenticated write endpoints, and PostgreSQL integration tests. Never trust proxy-supplied client IP headers unless the deployment explicitly configures trusted proxies.

## Security rules

- Never store plaintext passwords or raw session/invitation tokens.
- Derive organization scope from authenticated server-side identity and membership, never trust a browser-supplied organization ID by itself.
- Check permissions on the server for every protected operation.
- Add tests proving a user from organization A cannot read or modify organization B's resources.
- Keep read-only network monitoring as the initial device interaction model.

## How to review a change

Ask: What operator problem does this solve? What is the trust boundary? What happens with malformed input, dependency failure, or repeated requests? Which tests prove the behavior? Does this belong in Community or Business, and why?
