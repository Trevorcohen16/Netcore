# Netcore
### Network Operations & Intelligence Platform

**Monitor infrastructure. Understand service quality. Resolve incidents faster.**

Netcore is an open-source foundation for network operations teams at internet service providers (ISPs), wireless ISPs (WISPs), managed service providers (MSPs), and organizations with distributed networks.

It is designed to bring infrastructure visibility, service-quality monitoring, diagnostics, and incident workflows into one operator-focused platform.

> **Status:** Early development. The Go API includes PostgreSQL migrations, account/session authentication, organization RBAC, organization-scoped site/device inventory, and an initial collector lifecycle (one-time enrollment, machine credentials, replay-resistant heartbeat authentication, and revocation). The web dashboard remains a prototype; live device polling, telemetry ingestion, alert delivery, and production hardening are not yet complete.

## Why Netcore?

Network operators often rely on disconnected tools and manual processes to answer:
- Which sites, links, and devices are unhealthy?
- When did an outage begin, and what else may be affected?
- Is a complaint caused by the access network, an upstream link, DNS, or customer equipment?
- Where are bandwidth bottlenecks developing?
- Which incidents remain unresolved, and who owns them?

Netcore aims to make these workflows observable and actionable, especially for small and growing operators.

## Who it serves

| Audience | Operational needs |
| --- | --- |
| ISPs and WISPs | Core/access network, towers, backhaul, routers, and service availability |
| MSPs | Secure monitoring across multiple customer environments |
| Enterprise IT | Branch, campus, server, switch, firewall, and Wi-Fi operations |
| Schools, hotels, multi-site businesses | Connectivity reliability and faster fault isolation |

## Product modules

1. Infrastructure inventory and monitoring.
2. ISP/WISP site, tower, backhaul, and access-network visibility.
3. Traffic, interface utilization, and capacity analytics.
4. Network topology and geographic site maps.
5. Diagnostics: reachability, latency, packet loss, DNS, and route checks.
6. Alerts and incident lifecycle management.
7. IPv4/IPv6 address and subnet management.
8. Multi-organization operations for MSPs.
9. Integrations with SNMP, syslog, RADIUS, billing, and vendor APIs.
10. Reporting and evidence-grounded troubleshooting assistance.

**MVP focus:** inventory, site/device health, availability and latency checks, incident workflows, and an operator dashboard. Billing and payment processing are intentionally deferred; Netcore should integrate with established ISP billing/RADIUS platforms before attempting to replace them.

## Editions

Netcore follows an open-core model: **Netcore Community** is developed in this public MIT-licensed repository and remains useful as a self-hosted product. **Netcore Business** will be developed separately in a private repository for proprietary commercial capabilities and managed services. We will not place private business logic, customer data, secrets, or paid deployment configuration in this public repository. See [Editions and repository strategy](docs/EDITIONS.md).

## Technology direction

- API and collectors: Go
- Web application: Next.js + TypeScript
- Database: PostgreSQL
- Metrics: PostgreSQL initially; evaluate TimescaleDB when scale justifies it
- Device protocols: ICMP, SNMPv3, syslog, vendor APIs
- Deployment: Docker Compose

See [Product requirements](docs/PRODUCT.md), [Architecture](docs/ARCHITECTURE.md), [Roadmap](docs/ROADMAP.md), [Site inventory API](docs/SITES.md), [Device inventory API](docs/DEVICES.md), [Collector protocol and threat model](docs/COLLECTOR.md), [Collector API](docs/COLLECTOR_API.md), [Collector desired-state contract](docs/COLLECTOR_DESIRED_STATE.md), [Go collector agent](docs/COLLECTOR_AGENT.md), [Authorization](docs/AUTHORIZATION.md), and [Security](docs/SECURITY.md).

## Quick start

Requirements: Go 1.23+, Docker, Docker Compose.

```bash
git clone https://github.com/Trevorcohen16/Netcore.git
cd Netcore
cp .env.example .env
docker compose up --build
```

The API listens on port 8080:
- `GET /healthz` — process liveness
- `GET /readyz` — PostgreSQL readiness
- `GET /api/v1/version` — API metadata
- `POST /api/v1/auth/register` and `POST /api/v1/auth/login` — initial account authentication
- `GET /api/v1/auth/me` and `POST /api/v1/auth/logout` — session inspection and revocation
- `GET/PATCH /api/v1/organizations/{organizationID}` — organization details and owner-only name update
- `GET/POST /api/v1/organizations/{organizationID}/sites` — list and create sites
- `GET/PATCH /api/v1/organizations/{organizationID}/sites/{siteID}` — read and rename a site
- `GET/POST /api/v1/organizations/{organizationID}/devices` — list and register devices
- `GET/PATCH /api/v1/organizations/{organizationID}/devices/{deviceID}` — read and update a device
- `GET/POST /api/v1/organizations/{organizationID}/collectors` — list and register collectors (owner/admin)
- `POST /api/v1/collector/enroll` — exchange a single-use enrollment token
- `POST /api/v1/collector/heartbeat` — authenticated collector heartbeat
- `GET /api/v1/collector/desired-state` — authenticated, assignment-scoped monitoring configuration
- `POST /api/v1/organizations/{organizationID}/collectors/{collectorID}/rotate` — rotate collector credentials
- `POST /api/v1/organizations/{organizationID}/collectors/{collectorID}/revoke` — revoke collector credentials

Protected routes require a session cookie and membership in the organization. See the API guides for request examples.

To run the web dashboard separately:

```bash
cd web
npm install
npm run dev
```

Open `http://localhost:3000`. The dashboard is currently a responsive UI prototype with illustrative sample data; it is not connected to live network telemetry yet.

## Repository layout

```text
backend/
  cmd/netcore-api/       API entry point
  internal/config/       Environment configuration
  internal/httpapi/      HTTP routes and handlers
  internal/store/        PostgreSQL connection
  migrations/            Database schema
docs/                    Product, architecture, roadmap, security
docker-compose.yml
Dockerfile
```

## Development principles

- Secure by default: tenant isolation, least privilege, encrypted transport, auditable changes.
- Read-only monitoring before remote configuration or remediation.
- Vendor-neutral interfaces and documented integrations.
- Distinguish missing telemetry from healthy status.
- Testable, observable services and reproducible deployments.

## Current limitations

Netcore is not production-ready and must not be the sole monitoring system for a live network. Authentication and the first organization authorization paths are implemented as an early slice, but they still need rate limiting, email verification/recovery, CSRF/origin protections, session management, and broader security testing. Device polling, telemetry ingestion, rate limiting, request-signature binding, alert delivery, retention policies, and production hardening are still planned. Do not expose this development API to the public internet.

## Contributing

Read [CONTRIBUTING.md](CONTRIBUTING.md) and [Security](docs/SECURITY.md) before contributing.

## License

MIT. See [LICENSE](LICENSE).
