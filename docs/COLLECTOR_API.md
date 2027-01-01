# Collector API

## Current implementation

The Community API now supports the first collector lifecycle slice:

- An owner or admin creates a collector with explicit device assignments.
- The API returns a single-use, 256-bit enrollment token with a 15-minute lifetime.
- Only the SHA-256 token hash is stored.
- The collector exchanges the token once for a random machine credential.
- Only the credential hash is stored.
- Collector requests authenticate with a bearer credential, credential version, timestamp, unique nonce, and HMAC-SHA256 signature over method, path, timestamp, nonce, and exact request body.
- A replayed nonce is rejected.
- Collectors can submit bounded, idempotent ICMP measurement batches for assigned devices.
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
- `X-Netcore-Signature: <hex HMAC-SHA256>`
- `X-Netcore-Credential-Version: 1`
- `X-Netcore-Timestamp: <unix-seconds>`
- `X-Netcore-Nonce: <unique-random-value-at-least-32-characters>`

Body:

```json
{ "agent_version": "0.1.0" }
```

The timestamp must be within five minutes of server time. Each nonce can be used only once per collector.

### Submit measurements

`POST /api/v1/collector/measurements`

The collector may submit 1–100 measurements per request. Each measurement must reference a device explicitly assigned to the authenticated collector and still enabled for monitoring. Measurement IDs are UUIDs and idempotent per collector.

```json
{
  "measurements": [{
    "measurement_id": "MEASUREMENT_UUID",
    "device_id": "DEVICE_UUID",
    "check_type": "icmp",
    "result": "success",
    "observed_at": "2026-12-14T08:00:00Z",
    "latency_ms": 12.4,
    "packets_sent": 3,
    "packets_received": 3,
    "config_version": 1
  }]
}
```

Accepted results are `success`, `timeout`, and `error`. The server bounds packet counts, latency, batch size, config version, and observation time. Duplicate measurement IDs are acknowledged as duplicates rather than inserted again. A successful measurement marks the device online; a timeout or error currently marks it offline. This simple status rule will be refined when outage thresholds and incident correlation are implemented.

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

This is an early implementation, not a production-ready collector deployment. Before production use, add distributed rate limiting, bounded nonce cleanup, distributed request throttling, bounded nonce cleanup, security event monitoring, and independent review. The current agent synchronizes configuration and heartbeats but does not yet perform ICMP checks; measurement ingestion is available for authenticated clients. Do not expose the API over plaintext HTTP or deploy collectors to networks without operator approval.
