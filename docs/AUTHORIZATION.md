# Authorization and tenant isolation

## Request flow

1. `requireAuth` validates the opaque session cookie against `user_sessions`.
2. The authenticated user identity is placed in request context. Client-supplied user IDs are never trusted.
3. `requireOrganizationPermission` reads and validates `organizationID` from the route.
4. PostgreSQL is queried for that user's membership in that exact organization.
5. The membership role is checked against the requested permission.
6. The organization scope and role are placed in request context for the handler.

An organization ID in a URL is not proof of access. A missing membership returns 404 to avoid disclosing whether another organization's identifier exists. Database failures return 500 rather than being misreported as missing organizations or invalid credentials. An authenticated member lacking a permission receives 403.

## Organization endpoints

| Method | Endpoint | Permission |
|---|---|---|
| GET | `/api/v1/organizations/{organizationID}` | `organization:read` |
| PATCH | `/api/v1/organizations/{organizationID}` | `organization:manage` (owner-only) |

## Site endpoints

| Method | Endpoint | Permission |
|---|---|---|
| GET | `/api/v1/organizations/{organizationID}/sites` | `organization:read` |
| POST | `/api/v1/organizations/{organizationID}/sites` | `operations:write` |
| GET | `/api/v1/organizations/{organizationID}/sites/{siteID}` | `organization:read` |
| PATCH | `/api/v1/organizations/{organizationID}/sites/{siteID}` | `operations:write` |

## Device endpoints

| Method | Endpoint | Permission |
|---|---|---|
| GET | `/api/v1/organizations/{organizationID}/devices` | `organization:read` |
| POST | `/api/v1/organizations/{organizationID}/devices` | `operations:write` |
| GET | `/api/v1/organizations/{organizationID}/devices/{deviceID}` | `organization:read` |
| PATCH | `/api/v1/organizations/{organizationID}/devices/{deviceID}` | `operations:write` |

Device creation requires a site ID belonging to the same organization. The API uses an organization-scoped `INSERT ... SELECT`, and a composite foreign key independently enforces the relationship. Management addresses are parsed as unicast IPv4/IPv6 addresses and stored as PostgreSQL `INET`. Device status is system-owned and starts as `unknown`; clients cannot mark a device healthy. PATCH requires a name and may also change `monitoring_enabled`.

## Collector management endpoints

| Method | Endpoint | Permission |
|---|---|---|
| GET | `/api/v1/organizations/{organizationID}/collectors` | `collectors:manage` |
| POST | `/api/v1/organizations/{organizationID}/collectors` | `collectors:manage` |
| POST | `/api/v1/organizations/{organizationID}/collectors/{collectorID}/rotate` | `collectors:manage` |
| POST | `/api/v1/organizations/{organizationID}/collectors/{collectorID}/revoke` | `collectors:manage` |

`collectors:manage` is granted to owners and admins only. Collector machine endpoints use a separate credential identity and do not accept organization IDs from the machine client. See [Collector API](COLLECTOR_API.md).

## Community role policy

| Role | Read inventory | Manage sites/devices | Manage incidents | Manage members | Organization settings |
|---|---:|---:|---:|---:|---:|
| Owner | Yes | Yes | Yes | Yes | Yes |
| Admin | Yes | Yes | Yes | Yes | No |
| Operator | Yes | Yes | Yes | No | No |
| Technician | Yes | No | Yes | No | No |
| Viewer | Yes | No | No | No | No |

## Tenant-isolation verification

`backend/internal/httpapi/tenant_integration_test.go` uses a disposable PostgreSQL database. It creates two organizations, gives a user membership only in organization A, creates sites and devices in both, then verifies that the user can read A's resources but receives 404 when attempting to read or update B's resources.

GitHub Actions provisions PostgreSQL 16 and sets `NETCORE_TEST_DATABASE_URL`, so the integration test runs as part of `go test ./...`. The test currently covers site and device reads/updates; extend it for every future resource endpoint.

## Important limits

The current API does not expose device deletion, site deletion, or network polling. Site deletion is withheld because the schema cascades deletion to devices. Device status and telemetry must only be updated by authenticated collector ingestion once that subsystem exists.
