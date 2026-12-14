# Security Model

Network monitoring exposes sensitive infrastructure topology and operational data. Security is a core product requirement.

## Principles

1. **Authorized scope only.** Operators must own or have permission to monitor targets. Discovery is limited to explicitly approved CIDRs.
2. **Read-only first.** The initial collector does not change router, firewall, switch, or endpoint configuration.
3. **Tenant isolation.** Requests and queries are scoped to authenticated organization membership. Client-supplied tenant IDs are not authorization.
4. **Least privilege.** Separate platform admin, organization admin, operator, technician, and read-only roles.
5. **Protect credentials.** Encrypt secrets at rest, never log credentials, support revocation and rotation, and prefer SNMPv3 authPriv.
6. **Secure transport.** Use TLS for control-plane and collector communication.
7. **Audit sensitive actions.** Record actor, tenant, action, target, timestamp, and outcome.
8. **Safe diagnostics.** Rate-limit checks, constrain destinations and ports, prevent SSRF, and block cloud metadata/control-plane destinations.
9. **No arbitrary command execution.** Do not expose unrestricted shell, SSH command, or configuration write capabilities through the web UI.
10. **Resilience.** Use request limits, bounded queues, timeouts, retries, and safe defaults.

## Threats

- Cross-tenant data leakage.
- Stolen or over-privileged collector credentials.
- Malicious or misconfigured monitoring targets.
- SSRF through user-defined addresses, URLs, or diagnostics.
- SNMP secrets or API tokens leaking into logs.
- Polling storms and denial of service against monitored devices.
- Unauthorized topology or subscriber data disclosure.
- Compromised dependencies, images, or release artifacts.

## Required before production

Authentication (with MFA option), organization-scoped RBAC, isolation tests, collector enrollment and key rotation, secret encryption, log redaction, TLS, rate limiting, dependency scanning, static analysis, signed releases, encrypted backups, and tested restore procedures.

## Vulnerability reporting

Do not publish exploit details in public issues. Use GitHub's private vulnerability reporting feature if enabled.
