# Netcore Editions and Repository Strategy

Netcore will have two editions with a deliberate open-core boundary.

## 1. Netcore Community — public repository

Repository: `Trevorcohen16/Netcore`

Purpose: a useful, self-hostable open-source network operations platform that earns adoption, trust, contributors, integrations, and community feedback.

The public edition should remain genuinely useful without requiring a paid license.

### Community capabilities
- Self-hosted control plane and web console.
- Organization, site, and device inventory.
- Core availability, latency, and packet-loss monitoring.
- Go edge collector with authenticated outbound reporting.
- SNMPv3 read-only monitoring.
- Basic dashboards, alert rules, and incident lifecycle.
- Basic topology and interface utilization.
- REST API, documented integration interfaces, and data export.
- Docker-based deployment, upgrade documentation, and backups.
- Community support through public discussions/issues.

### Community license
Use MIT for the public community code, as currently declared in this repository. Keep copyright notices and third-party license obligations intact. Revisit the license only through an explicit project-wide decision; do not quietly change it.

## 2. Netcore Business — private commercial repository

Purpose: proprietary product capabilities, hosted operations, customer-specific integrations, enterprise administration, and paid service delivery.

This repository must be private and access-controlled. It is not created or populated by this public repository.

### Candidate commercial capabilities
These are candidates, not a promise that every feature will be paywalled:
- Managed multi-tenant cloud control plane and operations tooling.
- Advanced MSP delegation, white-labeling, and customer portals.
- Advanced reporting, SLA packs, scheduled exports, and executive summaries.
- Enterprise identity integrations (SAML/OIDC SSO), SCIM, and advanced policy controls.
- Advanced audit retention, compliance exports, and governance workflows.
- Premium integrations and maintained vendor-specific adapters.
- Centralized fleet management for large collector deployments.
- Commercial support tooling, onboarding, migration, and managed operations.

Security essentials must not be paywalled. MFA support, encryption, tenant isolation, vulnerability fixes, safe defaults, and data export are baseline requirements.

## 3. Repository boundary

The public repository owns the stable community core and public contracts. The private repository may depend on released public packages or documented APIs.

Do not copy private business code into this repository. Do not put secrets, customer data, private deployment manifests, signing keys, paid license keys, or proprietary vendor credentials in public commits.

Recommended future layout:

```text
Netcore/                    # public MIT community core
  backend/
  web/
  collector/
  docs/
  api/

Netcore-Business/           # separate private repository
  control-plane/
  enterprise-web/
  integrations-private/
  deployment/
  ops/
  commercial-entitlements/
```

Keep the public core usable on its own. Avoid artificial feature flags that disable basic monitoring in Community. Commercial features should extend the core through well-defined APIs, plugins, or separate services rather than deeply forking core files.

## 4. Technical boundaries

- Public API contracts and event schemas belong in Community.
- Public collector protocol and basic collector belong in Community.
- Generic integrations that benefit the ecosystem should be upstreamed.
- Proprietary hosted orchestration and customer-specific deployment automation belong in Business.
- Business services must not bypass Community authorization or tenant boundaries.
- License/entitlement checks must be server-side and fail safely.
- Do not add a license check until there is a real commercial feature requiring it.

## 5. Development workflow

1. Build and test the Community capability first where it is broadly useful.
2. Define and version the API/event contract.
3. Add proprietary Business integrations as independent consumers.
4. Contribute generic fixes back to Community.
5. Keep CI, dependency scanning, release signing, and security response for both editions.
6. Maintain a compatibility matrix between Business releases and Community API versions.

## 6. Branding and release naming

- Netcore Community — open-source, self-hosted.
- Netcore Business — private commercial edition.
- Netcore Cloud — possible hosted service built from the Business edition; decide after operational and market validation.

## 7. Immediate decision

For the current development phase, build only Community in this public repository. Keep the code modular and document extension points. Create the private Business repository when the first genuinely proprietary service is ready to implement, rather than creating an empty duplicate today.
