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

## Current milestone: identity data foundations

The first authentication migration adds server-side sessions with token hashes, expiry, revocation, and basic client metadata. It also adds organization invitations with a role, expiry, acceptance/revocation state, and one pending invitation per organization/email.

It does not implement login, password hashing, cookies, invitation delivery, or authorization yet. The API must not treat the presence of these tables as proof that authentication is complete.

## Security rules

- Never store plaintext passwords or raw session/invitation tokens.
- Derive organization scope from authenticated server-side identity and membership, never trust a browser-supplied organization ID by itself.
- Check permissions on the server for every protected operation.
- Use short-lived, revocable sessions and secure cookie settings in browser flows.
- Add tests proving a user from organization A cannot read or modify organization B's resources.
- Keep read-only network monitoring as the initial device interaction model.

## How to review a change

Ask: What operator problem does this solve? What is the trust boundary? What happens with malformed input, dependency failure, or repeated requests? Which tests prove the behavior? Does this belong in Community or Business, and why?