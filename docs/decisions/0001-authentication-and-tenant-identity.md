# ADR 0001: Authentication and tenant identity

- Status: Accepted
- Date: 2026-12-14
- Scope: Netcore Community

## Context

Netcore serves ISPs, WISPs, network operators, MSPs, and organizations. A single installation may contain multiple organizations. Device inventory and network topology are sensitive, so identity and tenant boundaries must exist before inventory APIs become generally accessible.

The initial schema models users, organization memberships, roles, sites, and devices. It does not yet provide complete authentication or authorization.

## Decisions

1. Use server-side sessions for browser authentication in the Community control plane.
2. Generate high-entropy opaque session tokens with a cryptographically secure random generator.
3. Store only SHA-256 token hashes in PostgreSQL. Return the raw token once to the browser in a secure cookie and never log it.
4. Support server-side revocation and expiry; do not rely only on client-side logout.
5. Model organization invitations as expiring, revocable, single-use credentials. Store only token hashes.
6. Resolve the active user and organization membership in trusted server middleware. Never accept a client-supplied organization ID as proof of access.
7. Enforce role permissions in application services and add database-level tenant isolation before production exposure.
8. Do not implement password storage until password hashing, email verification, reset, throttling, and recovery can be tested as a complete feature. Evaluate OIDC as an additional option without requiring a third-party identity provider for self-hosting.

## Consequences

- The database can represent sessions and invitations before HTTP authentication routes are introduced.
- Logout, forced revocation, and invitation expiry can be enforced server-side.
- Authentication and authorization remain distinct: a valid session identifies a user; membership and role determine what the user may do.
- Inventory endpoints remain out of scope until middleware and cross-tenant tests are implemented.

## Security requirements

- Cookies must be HttpOnly, Secure in HTTPS deployments, use appropriate SameSite settings, a narrow path, and bounded lifetime.
- State-changing browser requests need CSRF protection.
- Generate tokens with crypto/rand, hash before persistence, and redact from logs.
- Rate-limit login, invitation acceptance, and recovery endpoints.
- Revoke sessions on logout, account disablement, and relevant credential changes.
- Invitation acceptance must be atomic and single-use.
- Audit authentication and membership changes without recording secrets.