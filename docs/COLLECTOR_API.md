# Collector API

## Current implementation

The Community API now supports the first collector lifecycle slice:

- An owner or admin creates a collector with explicit device assignments.
- The API returns a single-use, 256-bit enrollment token with a 15-minute lifetime.
- Only the SHA-256 token hash is stored.
- The collector exchanges the token once for a random machine credential.
- Only the credential hash is stored.
- Collector requests authenticate with a bearer credential, credential version, timestamp, and unique nonce.
- A replayed nonce is rejected.
- Collectors can send authenticated heartbeats.
- Organization owners/admins can list, rotate, and revoke collectors.
- Collector lifecycle events are stored without secret material.

The collector management permission is `collectors:manage`, granted to organization owners and admins.

## API

### Create collector

`POST /api/v1/organizations/{organizationID}/collectors`

Requires a signed-in owner or admin.

```json
{
  "name": "Kampala POP collector",
  "site_id": "SITE_UUID",
  "device_ids": ["DEVICE_UUID_1", "DEVICE_UUID_2"]
}
```

The site ID may be omitted for organization-wide assignments. Device IDs are mandatory and must refer to monitoring-enabled devices in the same organization and, when supplied, the selected site.

The response includes `collector_id`, `enrollment_token`, and `expires_at`. The raw token is returned once. Treat it like a password.

### Enroll collector

`POST /api/v1/collector/enroll`

```json
{ "token": "ONE_TIME_ENROLLMENT_TOKEN" }
```

The response returns the collector ID, one-time machine credential, and credential version. Store the credential in a protected local secret store. It cannot be retrieved later.

### Heartbeat

`POST /api/v1/collector/heartbeat`

Headers:

- `Authorization: Bearer <credential>`
- `X-Netcore-Credential-Version: 1`
- `X-Netcore-Timestamp: <unix-seconds>`
- `X-Netcore-Nonce: <unique-random-value-at-least-32-characters>`

Body:

```json
{ "agent_version": "0.1.0" }
```

The timestamp must be within five minutes of server time. Each nonce can be used only once per collector.

### List collectors

`GET /api/v1/organizations/{organizationID}/collectors`

Requires owner/admin permission. Returns status, site, agent version, last heartbeat, and lifecycle timestamps. Credentials and token hashes are never returned.

### Rotate collector credential

`POST /api/v1/organizations/{organizationID}/collectors/{collectorID}/rotate`

Rotation immediately invalidates the previous credential, increments the credential version, and returns a new credential once. Store it securely; it cannot be retrieved later.

### Revoke collector

`POST /api/v1/organizations/{organizationID}/collectors/{collectorID}/revoke`

Revocation clears the active credential and enrollment token. Subsequent machine requests are rejected.

## Security and operational limitations

This is an early implementation, not a production-ready collector deployment. Before production use, add distributed rate limiting, bounded nonce cleanup, request-body HMAC/signature binding, desired-state delivery, telemetry ingestion, security event monitoring, and independent review. The current heartbeat endpoint does not yet poll devices or report device health. Do not expose the API over plaintext HTTP or deploy collectors to networks without operator approval.
