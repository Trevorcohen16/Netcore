# Collector desired state

The authenticated collector can request its current configuration:

`GET /api/v1/collector/desired-state`

The request uses the same machine-authentication headers as the heartbeat endpoint:
- `Authorization: Bearer <credential>`
- `X-Netcore-Credential-Version`
- `X-Netcore-Timestamp` (Unix seconds)
- `X-Netcore-Nonce` (unique random value)

The response is versioned and currently contains:
- `config_version`: configuration contract version (currently 1)
- `poll_interval_seconds`: 30
- `check_timeout_seconds`: 2
- `icmp_packets`: 3
- `targets`: only devices explicitly assigned to this collector and currently enabled for monitoring

Each target contains its device ID, display name, management address, and device type. The API does not return subnets, inferred targets, or arbitrary scan ranges. Disabling monitoring or revoking a collector removes the target from its next desired-state response.

## Current limitations

This is the server-side configuration contract only. The Go collector executable, ICMP polling, telemetry ingestion, request-body signature binding, and config-change notification are not implemented yet. The current configuration values are fixed defaults, not administrator-configurable settings. Deploy only behind HTTPS and only after the remaining collector security work is complete.
