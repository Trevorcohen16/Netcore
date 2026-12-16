# Netcore Collector agent

The Community collector is a Go executable that enrolls with Netcore, retrieves only its explicitly assigned targets, performs bounded ICMP echo checks, and submits signed, idempotent measurement batches.

## Build

From the repository root:

```sh
cd backend
go mod tidy
go build -o netcore-collector ./cmd/netcore-collector
go test ./cmd/netcore-collector
```

## Configure

Set these environment variables on the machine running the collector:

- `NETCORE_API_URL`: Netcore API origin, for example `https://netcore.example.com`.
- `NETCORE_COLLECTOR_CREDENTIAL`: the one-time enrollment exchange credential. Store it in a root-readable environment file or secret manager; never commit it.
- `NETCORE_COLLECTOR_CREDENTIAL_VERSION`: credential version returned by enrollment (initially `1`; update after rotation).

Run:

```sh
./netcore-collector
```

The agent requires HTTPS for non-local API hosts. HTTP is permitted only for local development. Every API request gets a fresh cryptographically random nonce and timestamp and an HMAC-SHA256 signature over the method, escaped path, timestamp, nonce, and exact body. Credentials are never logged.

## ICMP permissions

The agent uses Go's `golang.org/x/net/icmp` package with unprivileged datagram ("ping socket") mode where the operating system permits it. On Linux, the service account must be allowed by the system's `ping_group_range` setting. Do not run the collector as root merely to make monitoring work. If the host does not permit unprivileged ping sockets, the check is logged as a collector execution error and is not reported as a target outage.

For IPv4 and IPv6, the agent sends the configured number of echo requests and waits up to the configured per-target timeout. It validates that replies come from the target address, counts unique sequence replies, and reports average round-trip time for successful replies.

## Scheduling and safety

- Only literal IP targets delivered by the authenticated desired-state endpoint are checked.
- No subnet scanning, DNS resolution, shell execution, or device configuration is performed.
- At most 20 target checks run concurrently.
- Each target has a bounded timeout; the polling interval receives up to 10% positive jitter.
- Measurement batches contain at most 100 observations and are retried up to three times. Stable measurement IDs make a repeated submission idempotent.
- A target timeout is an availability failure. A local socket/permission error is a collector execution problem and is not submitted as an offline result.
- The API does not mark a device offline for a measurement whose result is `error`.

## Credential rotation

Credential rotation currently requires updating the agent's configured credential and version together, then restarting the process. Automated secure rotation and OS-native secret storage are future work.

## Current limitations

This is an early monitoring implementation, not production-ready. ICMP alone cannot establish application health, SNMP metrics, interface utilization, or end-to-end service quality. The next monitoring milestones add SNMPv3, historical aggregation, alert rules, and robust delivery buffering for prolonged API outages.
