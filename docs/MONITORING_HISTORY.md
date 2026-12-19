# Device monitoring history

The Community API exposes historical ICMP outcomes for a device:

`GET /api/v1/organizations/{organizationID}/devices/{deviceID}/history?range=24h`

The endpoint requires an authenticated organization member with `organization:read`. Device lookups and all measurement queries are scoped by both organization and device ID. A device outside the caller's organization is returned as not found.

## Supported ranges

| Range | Window | Bucket |
|---|---:|---:|
| `1h` | 1 hour | 1 minute |
| `24h` (default) | 24 hours | 5 minutes |
| `7d` | 7 days | 1 hour |
| `30d` | 30 days | 6 hours |

Only fixed, server-defined interval values are accepted. Arbitrary SQL interval strings are rejected.

## Response

The response contains:

- `summary.checks`: successful plus timed-out network checks.
- `summary.availability_percent`: successful checks divided by eligible checks.
- `summary.packet_loss_percent`: lost ICMP packets divided by sent packets.
- `summary.average_latency_ms` and `summary.p95_latency_ms`: successful checks with a recorded latency.
- `series`: time buckets with check counts, packet counts, packet loss, and average latency.

Collector-side `error` results are deliberately excluded from availability, packet-loss, and latency calculations. An agent unable to execute a check has not established that the target is unreachable.

An empty history returns zero counts and percentages with null latency values. Percentages describe recorded observations, not an SLA guarantee; missing observations are not silently counted as uptime or downtime.

## Current limitations

This endpoint provides historical aggregation only. It does not yet calculate a continuous uptime SLA, infer a degraded state, fill gaps between observations, or provide organization-wide dashboards. Retention and downsampling policies are still to be designed.
