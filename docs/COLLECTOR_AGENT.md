# Netcore Collector agent

The first Community agent release is a small Go executable that securely connects an enrolled collector to the Netcore API, retrieves its assignment-scoped desired state, validates the response, and sends periodic heartbeats.

## Build

From the repository root:

```sh
cd backend
go build -o netcore-collector ./cmd/netcore-collector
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

The agent requires HTTPS for non-local API hosts. HTTP is permitted only for local development. It generates a fresh cryptographically random nonce and timestamp for each authenticated request and never prints the credential.

## Current scope and safety

This milestone is a connectivity and configuration-sync agent, not yet a complete monitoring agent. It retrieves only targets explicitly assigned by an organization administrator and validates that each target is a literal IP address. It does **not** scan subnets, probe devices, execute shell commands, or send measurements.

ICMP polling is deliberately disabled until Netcore implements authenticated, bounded, idempotent telemetry ingestion and request-body signature binding. This prevents an agent from producing measurements that the server cannot safely validate or attribute. The API's current timestamp/nonce mechanism does not cryptographically bind a request body to its authentication proof; use HTTPS and do not treat this prototype as production-ready.

Credential rotation currently requires updating the agent's configured credential and version together, then restarting the process. Automated secure rotation and OS-native secret storage are future work.
