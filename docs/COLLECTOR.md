# Collector Protocol and Threat Model

## Status

Design specification for the first Community collector milestone. This document defines trust boundaries and protocol before collector credentials or telemetry ingestion are implemented. It is not evidence that collectors can currently enroll or send telemetry.

## Goals and non-goals

The collector runs inside an operator-controlled network and makes outbound HTTPS connections to the Netcore control plane. It monitors only devices explicitly registered and enabled in the operator's Netcore inventory.

The first release is read-only:
- Poll approved device addresses for ICMP reachability, latency, and packet loss.
- Later, collect read-only SNMPv3 metrics using credentials provisioned through a dedicated secret-management path.
- Send measurements and collector health to the control plane.
- Continue local polling during temporary control-plane outages using a bounded queue.

It must not:
- Discover arbitrary address ranges or scan networks.
- Accept arbitrary probe targets from an unauthenticated or tenant-unscoped request.
- Configure devices, change routing, execute commands, or remediate outages.
- Store plaintext enrollment tokens or expose device secrets in logs.
- Treat a collector heartbeat as proof that every monitored device is healthy.

## Trust boundaries

1. Operator browser to API: normal user authentication and organization RBAC.
2. API to database: server-derived organization scope; every query must enforce tenant ownership.
3. Collector to API: independent machine identity, TLS-protected transport, narrow collector scope.
4. Collector to monitored device: outbound read-only probes to an explicit allowlist of inventory targets.
5. API to dashboard: tenant-scoped data only; telemetry is untrusted input until validated.

The collector is an untrusted network client even when installed by an operator. Assume its host can be compromised.

## Enrollment lifecycle

### 1. Create enrollment

An organization owner or administrator creates a collector registration associated with one organization and optionally one site. The API generates:
- A public collector ID (UUID).
- A cryptographically random, single-use enrollment token with at least 256 bits of entropy.
- An expiry time (recommended default: 15 minutes; hard maximum: 60 minutes).

Only a cryptographic hash of the token is stored. The raw token is returned once and never retrievable again. The token is shown only to an authorized administrator and must not be written to application logs, analytics, or audit-event payloads.

The enrollment token grants only permission to exchange itself for a collector identity. It does not authorize telemetry ingestion or inventory access.

### 2. Exchange token

The collector submits the token to an HTTPS enrollment endpoint. The API atomically verifies that the token hash matches, it has not expired, and it has not been used or revoked. The API consumes it exactly once and issues a collector credential.

A successful exchange returns the collector ID, credential, credential version, and control-plane endpoint. The collector stores the credential in an OS-protected secret store where available, or in a dedicated file readable only by its service account (0600 on Unix). Never place credentials in command-line arguments, container image layers, source control, or environment-dump logs.

### 3. Authenticate

Initial implementation may use a random 256-bit bearer credential over TLS, stored server-side only as a SHA-256 hash. Every request must be authenticated, timestamped, bounded in size, and scoped to the registered collector. A later protocol revision may add mutual TLS without changing the collector identity model.

Requests include:
- Collector ID.
- Credential version.
- UTC timestamp.
- Unique request nonce.
- Request body digest.

The API rejects timestamps outside a small configured clock-skew window (initial target: ±5 minutes) and rejects replayed nonces within that window. Nonces require a bounded, expiring replay store. Credential comparison must be constant-time where applicable. TLS certificate validation must never be disabled.

### 4. Rotate and revoke

An authorized organization administrator can rotate or revoke a collector credential. Rotation issues a new credential version and invalidates the old one according to a documented overlap policy; the initial implementation should favor immediate invalidation and an explicit re-enrollment path over a long overlap. Revocation takes effect on the next authenticated request. Deleted or revoked collectors cannot submit data.

Store lifecycle events (created, enrolled, rotated, revoked, last-seen) in an audit trail without storing token or credential material.

## Authorization and target assignment

- A collector belongs to exactly one organization.
- A site-scoped collector can receive only enabled devices in that site. An organization-scoped collector can receive only explicitly assigned devices in that organization.
- Device assignments are determined by the control plane, never by trusting an organization ID supplied by the collector.
- The collector fetches a versioned desired-state document over its authenticated channel.
- Each target includes an inventory device ID, approved IP address, permitted check types, interval, timeout, and configuration version.
- The collector must reject malformed or unsupported targets and must not resolve arbitrary hostnames or follow redirects as a side effect of probing.
- The control plane validates every submitted device ID against the collector's organization/site assignment before accepting telemetry.
- Reassignment or disabling a device must remove it from the next desired-state response. A collector must stop polling targets no longer present.

## Telemetry contract

Each measurement contains:
- Measurement ID (UUID generated by collector for idempotency).
- Collector ID.
- Inventory device ID.
- Check type: icmp.
- Observed timestamp in UTC.
- Result: success, timeout, or error.
- Latency in milliseconds when available.
- Packet counts sent and received.
- Collector configuration version.

The API adds its own received_at timestamp. Collector-provided timestamps are untrusted and validated for reasonable skew and range. The API derives organization scope from the collector registration and device relationship, not from a client-provided organization field.

Ingestion is idempotent on collector ID plus measurement ID. Payload size, batch count, field lengths, numeric ranges, and timestamp age are bounded. Unknown device IDs and cross-tenant references are rejected without leaking another tenant's resource existence.

## Polling and resilience

- Use bounded worker pools and per-target timeouts.
- Add randomized jitter to polling schedules to avoid synchronized bursts.
- Apply exponential backoff with a cap for control-plane reconnects.
- Keep a bounded local queue; define overflow behavior (drop oldest or newest) and expose a dropped-measurement counter.
- Never let a queue grow without limit.
- Separate collector connectivity (online, offline, stale) from target health (healthy, degraded, unreachable, unknown).
- A target with no recent valid measurement is unknown, not healthy.
- The API calculates freshness using server receive time as well as observed time.
- Polling intervals and concurrency are capped server-side and revalidated by the collector.

## Threat model

| Threat | Impact | Required mitigation |
| --- | --- | --- |
| Enrollment token theft | Unauthorized collector registration | 256-bit one-time token, short expiry, hash at rest, single-use atomic exchange, TLS |
| Credential theft / collector compromise | Forged telemetry, unauthorized data access | Narrow collector scope, hashed credentials, rotation/revocation, minimal response data, OS secret storage |
| Replay of captured request | Duplicate or stale telemetry | Timestamp window, unique nonce replay cache, idempotency key |
| Cross-tenant identifier substitution | Tenant data corruption or disclosure | Server-derived tenant scope, membership/assignment checks on every request, integration tests |
| Malicious target injection | Internal network scanning or probing | Inventory allowlist, explicit check types, no arbitrary ranges, target validation, no redirects/DNS expansion |
| Resource exhaustion | API or collector denial of service | Body/batch limits, rate limits, bounded queues/workers, timeouts, backpressure |
| Malicious telemetry values | False status or storage/query abuse | Strict schemas, numeric bounds, timestamp validation, parameterized SQL |
| Credential leakage in logs | Persistent unauthorized access | Redaction, no secrets in errors/audit payloads, log tests |
| Collector clock drift | Rejected or misleading telemetry | NTP guidance, bounded skew, server receive time, clear health diagnostics |
| Control-plane outage | Monitoring gaps and queue growth | Bounded offline queue, reconnect backoff, explicit stale/offline state |

## Operational security requirements

- HTTPS only; reject plaintext collector endpoints.
- Rate-limit enrollment, authentication failures, heartbeat, desired-state, and ingestion independently.
- Use structured logs with credential/token redaction.
- Do not log SNMP auth/privacy keys or full enrollment requests.
- Keep collector and API dependencies patched; publish signed release artifacts and checksums before production use.
- Provide a documented uninstall and credential-revocation procedure.
- Make collector version and supported protocol version visible to administrators.
- Keep a security audit event for privileged lifecycle changes.
- Provide a documented retention policy and data export path.

## Planned API shape

These routes are proposed and are not implemented yet:

| Method | Route | Purpose |
| --- | --- | --- |
| POST | /api/v1/organizations/{organizationID}/collectors/enrollments | Create one-time enrollment token (human session + admin permission) |
| POST | /api/v1/collector/enroll | Exchange token for collector credential |
| POST | /api/v1/collector/heartbeat | Report collector health and version |
| GET | /api/v1/collector/desired-state | Fetch assigned targets and polling configuration |
| POST | /api/v1/collector/measurements | Submit bounded, idempotent measurement batches |
| POST | /api/v1/organizations/{organizationID}/collectors/{collectorID}/rotate | Rotate credential (human session + admin permission) |
| POST | /api/v1/organizations/{organizationID}/collectors/{collectorID}/revoke | Revoke collector (human session + admin permission) |

The exact permission mapping, request/response schemas, database constraints, rate limits, and OpenAPI definitions must be finalized alongside implementation.

## Implemented first slice

Collector registration, single-use enrollment, hashed machine credentials, timestamp-and-nonce authenticated heartbeats, owner/admin listing and revocation, and lifecycle audit events are now implemented in the Community API. See [COLLECTOR_API.md](COLLECTOR_API.md) for request examples and the current limitations. Desired-state delivery and telemetry ingestion remain planned.

## Implementation sequence

1. Add collector registration, enrollment-token, credential, assignment, and audit schema.
2. Implement administrator create/list/revoke/rotate operations with tenant-scoped authorization.
3. Implement one-time token exchange and collector authentication middleware.
4. Add heartbeat and desired-state endpoints.
5. Add collector binary with secure local configuration and bounded scheduling.
6. Add ICMP checks and idempotent ingestion.
7. Add PostgreSQL integration tests for replay, revocation, tenant isolation, invalid assignments, and ingestion idempotency.
8. Add operator documentation, Docker packaging, and security tests.

## Release gate

Do not deploy collectors into production networks until credential lifecycle, replay protection, tenant isolation, target allowlisting, rate limiting, audit logging, and failure behavior are implemented and tested. Begin with a lab network and explicitly approved test devices.
