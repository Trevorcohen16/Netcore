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

## Current milestone: identity data foundations

The first authentication migration adds server-side sessions with token hashes, expiry, revocation, and basic client metadata. It also adds organization invitations with a role, expiry, acceptance/revocation state, and one pending invitation per organization/email.

The migration runner applies this schema at API startup. It does not implement login, password hashing, cookies, invitation delivery, or authorization yet. The API must not treat the presence of these tables as proof that authentication is complete.

## Authentication implementation: request lifecycle

The public Community API now exposes these initial endpoints:

| Method | Endpoint | Purpose |
| --- | --- | --- |
| POST | `/api/v1/auth/register` | Creates a user, a first organization, and an owner membership in one database transaction; then starts a session |
| POST | `/api/v1/auth/login` | Verifies an Argon2id password hash and starts a session |
| POST | `/api/v1/auth/logout` | Revokes the current session and expires its browser cookie |
| GET | `/api/v1/auth/me` | Validates the session and returns the user plus organization memberships |

### Password hashing

A password should never be stored directly. Argon2id is a deliberately expensive password-hashing algorithm: each guess costs meaningful CPU and memory, making large-scale password guessing more expensive if a database is stolen. Netcore uses a random salt per password and stores the encoded algorithm parameters, salt, and derived hash. During login, it recalculates the hash and compares the result in constant time. This is different from ordinary SHA-256: SHA-256 is designed to be fast, while password hashing should be intentionally slow.

### Browser sessions

After a successful login, the server creates 32 random bytes for a bearer token. The browser receives the token in an HttpOnly, SameSite=Lax cookie; JavaScript cannot read an HttpOnly cookie. PostgreSQL stores only the SHA-256 digest of the token. On later requests, the API hashes the cookie value and looks up an unexpired, non-revoked session. Production cookies are marked Secure and are sent only over HTTPS. Development cookies remain usable over localhost HTTP.

### Registration transaction

Creating an account involves three related rows: the user, the organization, and the owner membership. These writes must succeed or fail together. A PostgreSQL transaction ensures we do not leave an account without its first organization or owner membership if one insert fails.

### Important production hardening still required

This is the first authentication slice, not a production-ready identity service. Before exposing it publicly, add login and registration rate limits, email verification and recovery flows, security event auditing, configurable session lifetime and cleanup, CSRF/origin protection for future cookie-authenticated write endpoints, and integration tests against PostgreSQL. Never trust proxy-supplied client IP headers unless the deployment explicitly configures trusted proxies.

## Security rules

- Never store plaintext passwords or raw session/invitation tokens.
- Derive organization scope from authenticated server-side identity and membership, never trust a browser-supplied organization ID by itself.
- Check permissions on the server for every protected operation.
- Use short-lived, revocable sessions and secure cookie settings in browser flows.
- Add tests proving a user from organization A cannot read or modify organization B's resources.
- Keep read-only network monitoring as the initial device interaction model.

## How to review a change

Ask: What operator problem does this solve? What is the trust boundary? What happens with malformed input, dependency failure, or repeated requests? Which tests prove the behavior? Does this belong in Community or Business, and why?

## Authorization middleware and role-based access control

Netcore now has reusable middleware for session authentication and organization permission checks. The authenticated identity is injected into request context after the server validates the session. Organization access is then looked up from `organization_memberships` for the exact organization ID in the route. A URL parameter selects the organization; it never grants access by itself.

The Community role matrix is explicit: owners can manage the organization; admins can manage operations and members but cannot perform owner-only organization changes; operators can manage sites/devices and incidents; technicians can read inventory and manage incidents; viewers are read-only. Route handlers should request the narrowest permission they need.

Unit tests verify the role matrix and that unauthenticated requests are rejected. These are not a substitute for PostgreSQL integration tests: before calling tenant isolation complete, test real requests with users from two separate organizations against every resource endpoint.
